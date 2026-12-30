package migrations_test

import (
	"cinerdle-back/internal/migrations"
	"cinerdle-back/internal/testutil/testdb"
	"context"
	"strings"
	"sync"
	"testing"
)

func TestRunIsRepeatableAndLocked(t *testing.T) {
	_, db := testdb.New(t)
	var wg sync.WaitGroup
	for range 4 { // одновременный запуск нескольких процессов
		wg.Go(func() {
			if err := migrations.Run(context.Background(), db); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	var n int
	if err := db.QueryRow("SELECT count(*) FROM schema_migrations").Scan(&n); err != nil || n != 8 {
		t.Fatal(n, err)
	}
}

func TestRunRefusesOldDatabase(t *testing.T) {
	_, db := testdb.New(t)
	if _, err := db.Exec("CREATE TABLE users (id int); INSERT INTO users VALUES (1)"); err != nil {
		t.Fatal(err)
	}
	err := migrations.Run(context.Background(), db)
	if err == nil || !strings.Contains(err.Error(), "users") {
		t.Fatal(err)
	}
	var rows, tables int
	if err := db.QueryRow("SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM information_schema.tables WHERE table_schema = current_schema())").Scan(&rows, &tables); err != nil || rows != 1 || tables != 1 {
		t.Fatal("старая база изменена", rows, tables, err)
	}
}
