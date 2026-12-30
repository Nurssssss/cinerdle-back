package migrations

import (
	"cinerdle-back/internal/testutil/testdb"
	"context"
	"database/sql"
	"testing"
	"testing/fstest"
)

// dump возвращает содержимое таблиц без колонок, добавленных в 0008.
func dump(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, table := range []string{"users", "registrations", "movies", "persons", "movie_person_roles", "start_movies",
		"movie_catalog", "game_sessions", "game_moves", "revoked_sessions", "password_resets"} {
		var rows int
		var data string
		err := db.QueryRow(`SELECT count(*), COALESCE(jsonb_agg(j ORDER BY j)::text, '') FROM (SELECT to_jsonb(t) - 'rating'
			- 'player1_rating_before' - 'player1_rating_after' - 'player2_rating_before' - 'player2_rating_after' AS j
			FROM `+table+` AS t) AS s`).Scan(&rows, &data)
		if err != nil || rows == 0 {
			t.Fatal(table, rows, err)
		}
		out[table] = data
	}
	return out
}

// База с игроками и партиями на версии 0007 получает рейтинг без потерь.
func TestRatingMigrationKeepsData(t *testing.T) {
	_, db := testdb.New(t)
	previous := fstest.MapFS{}
	entries, err := files.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() >= "0008" {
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
		INSERT INTO users (id, email, password_hash, nickname, nickname_key, is_guest, session_version, wins, losses) VALUES
			('11111111-0000-4000-8000-000000000001', 'a@b.ru', 'h', 'Аня', 'аня', FALSE, 2, 5, 3),
			('11111111-0000-4000-8000-000000000002', 'b@b.ru', 'h', 'Боря', 'боря', FALSE, 0, 0, 40),
			('11111111-0000-4000-8000-000000000003', NULL, NULL, 'Гость', 'гость', TRUE, 0, 1, 0),
			('11111111-0000-4000-8000-000000000004', NULL, NULL, 'Гость', 'гость', TRUE, 0, 0, 0);
		INSERT INTO registrations (id, email, nickname, password_hash, code_hash, expires_at, guest_id) VALUES
			('44444444-0000-4000-8000-000000000001', 'd@b.ru', 'Дима', 'h', '\x01', now(), '11111111-0000-4000-8000-000000000003');
		INSERT INTO movies (id, title, original_title, poster_path, release_date, overview, popularity, vote_average) VALUES
			(1, 'Матрица', 'The Matrix', '/m.jpg', '1999-03-31', '', 10, 8), (2, 'Джон Уик', 'John Wick', NULL, NULL, '', 9, 7);
		INSERT INTO persons (id, name) VALUES (10, 'Киану Ривз');
		INSERT INTO movie_person_roles (movie_id, person_id, role, position) VALUES (1, 10, 'actor', 0), (2, 10, 'actor', 0);
		INSERT INTO start_movies (movie_id) VALUES (1);
		INSERT INTO movie_catalog (movies) VALUES ('\x5b5d');
		INSERT INTO revoked_sessions VALUES ('55555555-0000-4000-8000-000000000001', now());
		INSERT INTO password_resets VALUES ('11111111-0000-4000-8000-000000000001', '\x02', now());
		INSERT INTO game_sessions (id, player1_id, player2_id, first_turn_user_id, status, end_reason, start_movie_id, last_movie_id, winner_id, started_at, ended_at)
		SELECT ('66666666-0000-4000-8000-00000000000' || n)::uuid, '11111111-0000-4000-8000-000000000001',
			('11111111-0000-4000-8000-00000000000' || other)::uuid, '11111111-0000-4000-8000-000000000001',
			status::game_status, reason::game_end_reason, 1, 2,
			CASE status WHEN 'finished' THEN '11111111-0000-4000-8000-000000000001'::uuid END, now(),
			CASE WHEN status <> 'in_progress' THEN now() END
		FROM (VALUES (1, 2, 'finished', 'timeout'), (2, 3, 'finished', 'surrender'), (3, 2, 'finished', 'left_page'),
			(4, 4, 'cancelled', 'cancelled'), (5, 2, 'in_progress', NULL)) AS g (n, other, status, reason);
		INSERT INTO game_moves (session_id, number, user_id, movie_id, move_type, is_valid, created_at) VALUES
			('66666666-0000-4000-8000-000000000001', 1, '11111111-0000-4000-8000-000000000001', 1, 'hint', NULL, now()),
			('66666666-0000-4000-8000-000000000001', 2, '11111111-0000-4000-8000-000000000001', 2, 'movie_guess', TRUE, now()),
			('66666666-0000-4000-8000-000000000001', 3, '11111111-0000-4000-8000-000000000002', NULL, 'skip', NULL, now())`); err != nil {
		t.Fatal(err)
	}
	before := dump(t, db)
	if err := Run(ctx, db); err != nil {
		t.Fatal(err)
	}
	for table, data := range dump(t, db) {
		if data != before[table] {
			t.Errorf("%s изменилась:\nбыло  %s\nстало %s", table, before[table], data)
		}
	}
	var users, initial, games, noHistory int
	if err := db.QueryRow(`SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM users WHERE rating = 1000), count(*),
		count(*) FILTER (WHERE num_nulls(player1_rating_before, player1_rating_after, player2_rating_before, player2_rating_after) = 4)
		FROM game_sessions`).Scan(&users, &initial, &games, &noHistory); err != nil || users != 4 || initial != 4 || games != 5 || noHistory != 5 {
		t.Fatal(users, initial, games, noHistory, err)
	}
	// Партия, шедшая при обновлении, закрывается при запуске как обычно.
	if _, err := db.Exec(`UPDATE game_sessions SET status = 'cancelled', end_reason = 'cancelled', ended_at = now()
		WHERE status = 'in_progress'`); err != nil {
		t.Fatal(err)
	}
}
