package usecases

import (
	"cinerdle-back/internal/domain"
	"context"
	"errors"
	"testing"
	"time"
)

type stubSource struct {
	MovieSource
	errs    []error // ответы GetMovie по очереди, последний повторяется
	calls   int
	pingErr error
}

func (s *stubSource) GetMovie(_ context.Context, id int) (*domain.MovieDetails, error) {
	err := s.errs[min(s.calls, len(s.errs)-1)]
	s.calls++
	if err != nil {
		return nil, err
	}
	return &domain.MovieDetails{Movie: domain.Movie{ID: id}}, nil
}

func (s *stubSource) Ping(context.Context) error { return s.pingErr }

type stubMovieRepo struct {
	MovieRepository
	cached *domain.MovieDetails
	err    error
}

func (r *stubMovieRepo) FindByID(context.Context, int) (*domain.MovieDetails, error) {
	if r.err != nil {
		return nil, r.err
	}
	if r.cached == nil {
		return nil, domain.ErrMovieNotFound
	}
	return r.cached, nil
}

func (r *stubMovieRepo) Save(context.Context, *domain.MovieDetails) error { return nil }

func TestGetMovieTellsOutageFromBrokenMovie(t *testing.T) {
	broken, down := errors.New("HTTP 500"), errors.New("нет связи")
	stale := &domain.MovieDetails{Movie: domain.Movie{UpdatedAt: time.Now().Add(-2 * movieCacheTTL)}}
	for _, tc := range []struct {
		name   string
		source *stubSource
		repo   *stubMovieRepo
		want   error // nil: фильм получен
		broken bool  // ошибка должна означать «сломан только этот фильм»
	}{
		{"источник лежит", &stubSource{errs: []error{down}, pingErr: down}, &stubMovieRepo{}, down, false},
		{"сломан один фильм", &stubSource{errs: []error{broken}}, &stubMovieRepo{}, broken, true},
		{"краткий сбой", &stubSource{errs: []error{broken, nil}}, &stubMovieRepo{}, nil, false},
		{"фильма нет", &stubSource{errs: []error{domain.ErrMovieNotFound}}, &stubMovieRepo{}, domain.ErrMovieNotFound, false},
		{"лежит своя база", &stubSource{errs: []error{nil}}, &stubMovieRepo{err: down}, down, false},
		{"устаревший кэш", &stubSource{errs: []error{down}, pingErr: down}, &stubMovieRepo{cached: stale}, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewMovieUseCase(tc.source, tc.repo).GetMovie(context.Background(), 1)
			if !errors.Is(err, tc.want) || errors.Is(err, domain.ErrMovieUncheckable) != tc.broken {
				t.Fatalf("ошибка %v", err)
			}
		})
	}
}

type countingSearch struct {
	MovieSource
	calls int
	err   error
}

func (s *countingSearch) SearchMovie(context.Context, string) ([]domain.Movie, error) {
	s.calls++
	return []domain.Movie{{ID: 1, Title: "Тор"}}, s.err
}

type posterRepo struct{ MovieRepository }

func (posterRepo) Posters(context.Context, []int) (map[int]string, error) {
	return map[int]string{1: "/clean.jpg"}, nil
}

func TestSearchIsCached(t *testing.T) {
	source := &countingSearch{err: errors.New("нет связи")}
	movies := NewMovieUseCase(source, posterRepo{})
	if _, err := movies.SearchMovie(context.Background(), "тор"); err == nil {
		t.Fatal("ожидалась ошибка")
	}
	source.err = nil // ошибка не запоминается
	for _, query := range []string{"тор", " Тор ", "ТОР"} {
		if found, err := movies.SearchMovie(context.Background(), query); err != nil || len(found) != 1 || found[0].PosterPath != "/clean.jpg" {
			t.Fatalf("%q: %v %v", query, found, err)
		}
	}
	if source.calls != 2 {
		t.Fatalf("запросов к источнику: %d", source.calls)
	}
}
