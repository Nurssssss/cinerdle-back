package repository

import (
	"cinerdle-back/internal/domain"
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/lib/pq"
)

type PostgresMovieRepository struct {
	db *sql.DB
}

func NewPostgresMovieRepository(db *sql.DB) *PostgresMovieRepository {
	return &PostgresMovieRepository{db: db}
}

// FindByID возвращает фильм с людьми или domain.ErrMovieNotFound.
func (pstm *PostgresMovieRepository) FindByID(ctx context.Context, id int) (*domain.MovieDetails, error) {
	movie := &domain.MovieDetails{}
	var release sql.NullTime
	err := pstm.db.QueryRowContext(ctx, `SELECT id, title, original_title, COALESCE(poster_path, ''), release_date, overview,
		popularity, vote_average, created_at, updated_at FROM movies WHERE id = $1`, id).
		Scan(&movie.ID, &movie.Title, &movie.OriginalTitle, &movie.PosterPath, &release, &movie.Overview,
			&movie.Popularity, &movie.VoteAverage, &movie.CreatedAt, &movie.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrMovieNotFound
	}
	if err != nil {
		return nil, err
	}
	movie.ReleaseDate = release.Time

	rows, err := pstm.db.QueryContext(ctx, `SELECT p.id, p.name, COALESCE(p.profile_path, ''), r.role
		FROM movie_person_roles r JOIN persons p ON p.id = r.person_id
		WHERE r.movie_id = $1 ORDER BY r.position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p domain.Person
		if err := rows.Scan(&p.ID, &p.Name, &p.ProfilePath, &p.Role); err != nil {
			return nil, err
		}
		movie.People = append(movie.People, p)
	}
	return movie, rows.Err()
}

// Save записывает фильм, его людей и роли, заменяя прежние данные.
func (pstm *PostgresMovieRepository) Save(ctx context.Context, movie *domain.MovieDetails) error {
	tx, err := pstm.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `INSERT INTO movies (id, title, original_title, poster_path, release_date, overview, popularity, vote_average)
		VALUES ($1, $2, $3, NULLIF($4, ''), $5, $6, $7, $8)
		ON CONFLICT (id) DO UPDATE SET title = EXCLUDED.title, original_title = EXCLUDED.original_title,
			poster_path = EXCLUDED.poster_path, release_date = EXCLUDED.release_date, overview = EXCLUDED.overview,
			popularity = EXCLUDED.popularity, vote_average = EXCLUDED.vote_average, updated_at = now()`,
		movie.ID, movie.Title, movie.OriginalTitle, movie.PosterPath,
		sql.NullTime{Time: movie.ReleaseDate, Valid: !movie.ReleaseDate.IsZero()},
		movie.Overview, movie.Popularity, movie.VoteAverage)
	if err != nil {
		return err
	}

	// Люди вставляются в порядке id: иначе два фильма с общими актёрами,
	// сохраняемые одновременно, могут заблокировать друг друга.
	unique := slices.Clone(movie.People)
	slices.SortStableFunc(unique, func(a, b domain.Person) int { return a.ID - b.ID })
	unique = slices.CompactFunc(unique, func(a, b domain.Person) bool { return a.ID == b.ID })
	personIDs := make([]int64, len(unique))
	names := make([]string, len(unique))
	photos := make([]string, len(unique))
	for i, p := range unique {
		personIDs[i], names[i], photos[i] = int64(p.ID), p.Name, p.ProfilePath
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO persons (id, name, profile_path)
		SELECT id, name, NULLIF(photo, '') FROM unnest($1::int[], $2::text[], $3::text[]) WITH ORDINALITY AS t(id, name, photo, n) ORDER BY n
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, profile_path = EXCLUDED.profile_path, updated_at = now()`,
		pq.Array(personIDs), pq.Array(names), pq.Array(photos))
	if err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, "DELETE FROM movie_person_roles WHERE movie_id = $1", movie.ID); err != nil {
		return err
	}
	roleIDs := make([]int64, len(movie.People))
	roles := make([]string, len(movie.People))
	for i, p := range movie.People {
		roleIDs[i], roles[i] = int64(p.ID), string(p.Role)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO movie_person_roles (movie_id, person_id, role, position)
		SELECT $1, id, role::person_role, n FROM unnest($2::int[], $3::text[]) WITH ORDINALITY AS t(id, role, n)
		ON CONFLICT DO NOTHING`, movie.ID, pq.Array(roleIDs), pq.Array(roles))
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (pstm *PostgresMovieRepository) AddStartMovie(ctx context.Context, id int) error {
	_, err := pstm.db.ExecContext(ctx, `INSERT INTO start_movies (movie_id) VALUES ($1)
		ON CONFLICT (movie_id) DO UPDATE SET added_at = now()`, id)
	return err
}

// StartPool возвращает размер пула стартовых фильмов и время последнего пополнения.
func (pstm *PostgresMovieRepository) StartPool(ctx context.Context) (int, time.Time, error) {
	var count int
	var last sql.NullTime
	err := pstm.db.QueryRowContext(ctx, "SELECT count(*), max(added_at) FROM start_movies").Scan(&count, &last)
	return count, last.Time, err
}

// GetRandomMovie выбирает стартовый фильм с непустым актёрским составом. Фильмы,
// с которых начинались последние 200 игр, берёт, только если других нет.
func (pstm *PostgresMovieRepository) GetRandomMovie(ctx context.Context) (*domain.MovieDetails, error) {
	var id int
	err := pstm.db.QueryRowContext(ctx, `SELECT s.movie_id FROM start_movies s
		WHERE EXISTS (SELECT 1 FROM movie_person_roles r WHERE r.movie_id = s.movie_id AND r.role = 'actor')
		ORDER BY s.movie_id IN (SELECT start_movie_id FROM game_sessions ORDER BY started_at DESC LIMIT 200), random()
		LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNoStartMovie
	}
	if err != nil {
		return nil, err
	}
	return pstm.FindByID(ctx, id)
}

// Posters возвращает сохранённые постеры фильмов. Чего в базе нет, того нет и в ответе.
func (pstm *PostgresMovieRepository) Posters(ctx context.Context, ids []int) (map[int]string, error) {
	rows, err := pstm.db.QueryContext(ctx,
		"SELECT id, poster_path FROM movies WHERE id = ANY($1) AND poster_path IS NOT NULL", pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	posters := map[int]string{}
	for rows.Next() {
		var id int
		var path string
		if err := rows.Scan(&id, &path); err != nil {
			return nil, err
		}
		posters[id] = path
	}
	return posters, rows.Err()
}

// Catalog возвращает сохранённый список известных фильмов; nil, если его ещё нет.
func (pstm *PostgresMovieRepository) Catalog(ctx context.Context) ([]byte, time.Time, error) {
	var data []byte
	var updated time.Time
	err := pstm.db.QueryRowContext(ctx, "SELECT movies, updated_at FROM movie_catalog").Scan(&data, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, nil
	}
	return data, updated, err
}

func (pstm *PostgresMovieRepository) SaveCatalog(ctx context.Context, data []byte) error {
	_, err := pstm.db.ExecContext(ctx, `INSERT INTO movie_catalog (movies) VALUES ($1)
		ON CONFLICT (id) DO UPDATE SET movies = EXCLUDED.movies, updated_at = now()`, data)
	return err
}
