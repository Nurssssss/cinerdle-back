package repository

import (
	"cinerdle-back/internal/domain"
	"cinerdle-back/internal/migrations"
	"cinerdle-back/internal/testutil/testdb"
	"context"
	"testing"
	"time"

	"github.com/gofrs/uuid"
)

// Игры не начинаются с одного и того же, пока есть другие фильмы.
func TestStartMoviesDoNotRepeat(t *testing.T) {
	_, db := testdb.New(t)
	ctx := context.Background()
	if err := migrations.Run(ctx, db); err != nil {
		t.Fatal(err)
	}
	movies, games := NewPostgresMovieRepository(db), NewPostgressGameSessionRepository(db)
	const pool = 8
	for id := 1; id <= pool; id++ {
		if err := movies.Save(ctx, &domain.MovieDetails{
			Movie:  domain.Movie{ID: id, Title: "Фильм", OriginalTitle: "Movie"},
			People: []domain.Person{{ID: 1, Name: "Актёр", Role: domain.RoleActor}},
		}); err != nil {
			t.Fatal(err)
		}
		if err := movies.AddStartMovie(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	var players [2]uuid.UUID
	for i, nickname := range []string{"один", "два"} {
		user, err := NewPostgresUserRepository(db).CreateGuest(ctx, nickname)
		if err != nil {
			t.Fatal(err)
		}
		players[i] = user.ID
	}
	seen := map[int]bool{}
	for i := range pool + 1 {
		movie, err := movies.GetRandomMovie(ctx)
		if err != nil {
			t.Fatal(err) // девятая игра: свежих нет, но фильм всё равно находится
		}
		if i < pool && seen[movie.ID] {
			t.Fatalf("игра %d: фильм %d уже был", i+1, movie.ID)
		}
		seen[movie.ID] = true
		if _, _, err := games.CreateSession(ctx, &domain.GameSession{
			ID: uuid.Must(uuid.NewV4()), FirstPlayerID: players[0], SecondPlayerID: players[1],
			FirstTurnUserID: players[0], StartMovieID: movie.ID, StartedAt: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
	}
}
