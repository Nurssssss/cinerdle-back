package migrations

import (
	"cinerdle-back/internal/testutil/testdb"
	"context"
	"testing"
	"testing/fstest"
)

// База, созданная прежней версией (первые две миграции), обновляется без потерь.
func TestUpgradeFromPreviousSchema(t *testing.T) {
	_, db := testdb.New(t)
	previous := fstest.MapFS{}
	for _, name := range []string{"0001_init.sql", "0002_revoked_sessions.sql"} {
		data, err := files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		previous[name] = &fstest.MapFile{Data: data}
	}
	ctx := context.Background()
	if err := run(ctx, db, previous); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO users (nickname, nickname_key, is_guest, wins) VALUES ('Аня', 'аня', TRUE, 7)"); err != nil {
		t.Fatal(err)
	}
	if err := Run(ctx, db); err != nil {
		t.Fatal(err)
	}
	var wins, version, resets, rating int
	if err := db.QueryRow("SELECT wins, session_version, rating, (SELECT count(*) FROM password_resets) FROM users").Scan(&wins, &version, &rating, &resets); err != nil || wins != 7 || version != 0 || rating != 1000 {
		t.Fatal(wins, version, rating, err)
	}
}
