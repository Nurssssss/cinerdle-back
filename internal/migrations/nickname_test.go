package migrations

import (
	"cinerdle-back/internal/testutil/testdb"
	"context"
	"regexp"
	"testing"
	"testing/fstest"
)

// Ники с недопустимыми символами заменяются, остальное в базе не меняется.
func TestBadNicknamesAreRenamed(t *testing.T) {
	t.Parallel()
	_, db := testdb.New(t)
	previous := fstest.MapFS{}
	entries, err := files.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() >= "0007" {
			continue
		}
		data, err := files.ReadFile(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		previous[entry.Name()] = &fstest.MapFile{Data: data}
	}
	ctx := context.Background()
	if err := run(ctx, db, previous); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO users (id, email, password_hash, nickname, nickname_key, is_guest, wins, losses) VALUES
			('11111111-0000-4000-8000-000000000001', 'a@b.ru', 'h', '卐卐', '卐卐', FALSE, 5, 3),
			('11111111-0000-4000-8000-000000000002', 'b@b.ru', 'h', 'a.b', 'a.b', FALSE, 0, 0),
			('11111111-0000-4000-8000-000000000003', 'c@b.ru', 'h', 'Игрок 11111111', 'игрок 11111111', FALSE, 1, 0),
			('14880000-0000-4000-8000-000000000004', NULL, NULL, '卍卍', '卍卍', TRUE, 2, 0),
			('22222222-0000-4000-8000-000000000005', NULL, NULL, '_ -', '_ -', TRUE, 0, 0),
			('33333333-0000-4000-8000-000000000006', NULL, NULL, 'Әлия Ёж-Yz_09', 'әлия ёж-yz_09', TRUE, 7, 0),
			('33333333-0000-4000-8000-000000000007', NULL, NULL, 'ӘҒҚҢӨҰҮҺІ', 'әғқңөұүһі', TRUE, 0, 0);
		INSERT INTO registrations (id, email, nickname, password_hash, code_hash, expires_at) VALUES
			('44444444-0000-4000-8000-000000000001', 'd@b.ru', '卐卐', 'h', '\x00', now()),
			('44444444-0000-4000-8000-000000000002', 'e@b.ru', 'Аня', 'h', '\x00', now())`); err != nil {
		t.Fatal(err)
	}
	if err := Run(ctx, db); err != nil {
		t.Fatal(err)
	}

	rows, err := db.Query("SELECT nickname, nickname_key, wins, losses, COALESCE(email, '') FROM users ORDER BY id::text")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type user struct {
		nick, key    string
		wins, losses int
		email        string
	}
	var got []user
	for rows.Next() {
		var u user
		if err := rows.Scan(&u.nick, &u.key, &u.wins, &u.losses, &u.email); err != nil {
			t.Fatal(err)
		}
		got = append(got, u)
	}
	if err := rows.Err(); err != nil || len(got) != 7 {
		t.Fatal(got, err)
	}
	// Порядок по id: три аккаунта, 1488..., 2222..., две 3333...
	for i, want := range []user{
		{wins: 5, losses: 3, email: "a@b.ru"}, {email: "b@b.ru"}, {nick: "Игрок 11111111", key: "игрок 11111111", wins: 1, email: "c@b.ru"},
		{wins: 2}, {nick: "Игрок 22222222", key: "игрок 22222222"},
		{nick: "Әлия Ёж-Yz_09", key: "әлия ёж-yz_09", wins: 7}, {nick: "ӘҒҚҢӨҰҮҺІ", key: "әғқңөұүһі"},
	} {
		u := got[i]
		if want.nick == "" { // точный вид зависит от занятых ников
			if !regexp.MustCompile(`^Игрок [0-9a-f]{8}$`).MatchString(u.nick) || u.key != "и"+u.nick[len("И"):] ||
				regexp.MustCompile("1488").MatchString(u.nick) {
				t.Errorf("%d: %+v", i, u)
			}
			want.nick, want.key = u.nick, u.key
		}
		if u != want {
			t.Errorf("%d: %+v, нужно %+v", i, u, want)
		}
	}

	var bad, good string
	if err := db.QueryRow(`SELECT min(nickname) FILTER (WHERE email = 'd@b.ru'), min(nickname) FILTER (WHERE email = 'e@b.ru')
		FROM registrations`).Scan(&bad, &good); err != nil || bad != "Игрок 44444444" || good != "Аня" {
		t.Fatal(bad, good, err)
	}
}
