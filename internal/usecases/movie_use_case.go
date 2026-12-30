package usecases

import (
	"cinerdle-back/internal/domain"
	apperrors "cinerdle-back/pkg/errors"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

const (
	maxSearchResults = 10
	movieCacheTTL    = 30 * 24 * time.Hour

	startPoolPages   = 30 // по 20 фильмов
	startPoolRefresh = 7 * 24 * time.Hour
	startPoolPause   = 50 * time.Millisecond // чтобы не упереться в лимит TMDb
)

type MovieSource interface {
	SearchMovie(ctx context.Context, query string) ([]domain.Movie, error)
	FamousMovies(ctx context.Context, page int) ([]domain.Movie, error)
	GetMovie(ctx context.Context, id int) (*domain.MovieDetails, error)
	// Ping проверяет, что источник вообще отвечает.
	Ping(ctx context.Context) error
}

type MovieRepository interface {
	FindByID(ctx context.Context, id int) (*domain.MovieDetails, error)
	Save(ctx context.Context, movie *domain.MovieDetails) error
	AddStartMovie(ctx context.Context, id int) error
	StartPool(ctx context.Context) (count int, lastAdded time.Time, err error)
	GetRandomMovie(ctx context.Context) (*domain.MovieDetails, error)
	Catalog(ctx context.Context) (data []byte, updated time.Time, err error)
	SaveCatalog(ctx context.Context, data []byte) error
	Posters(ctx context.Context, ids []int) (map[int]string, error)
}

type MovieUseCase struct {
	source          MovieSource
	movieRepository MovieRepository
	searches        searchCache
	catalog         atomic.Pointer[[]byte]
}

func NewMovieUseCase(source MovieSource, movieRepository MovieRepository) *MovieUseCase {
	return &MovieUseCase{source: source, movieRepository: movieRepository}
}

func (muc *MovieUseCase) SearchMovie(ctx context.Context, query string) ([]domain.Movie, error) {
	query = strings.TrimSpace(query)
	if n := utf8.RuneCountInString(query); !utf8.ValidString(query) || n < 2 || n > 100 {
		return nil, apperrors.InvalidInput("Введите от 2 до 100 символов")
	}
	key := strings.ToLower(query)
	if movies, ok := muc.searches.get(key); ok {
		return movies, nil
	}
	movies, err := muc.source.SearchMovie(ctx, query)
	if err != nil {
		if ctx.Err() == nil { // иначе клиент просто ушёл
			slog.Error("поиск фильмов не удался", "error", err)
		}
		return nil, apperrors.ErrTMDbUnavailable
	}
	movies = movies[:min(len(movies), maxSearchResults)]
	// Тот же постер, что встанет в цепочку: в списках TMDb он с именами актёров.
	ids := make([]int, len(movies))
	for i, m := range movies {
		ids[i] = m.ID
	}
	if posters, err := muc.movieRepository.Posters(ctx, ids); err != nil {
		slog.Warn("постеры для поиска не прочитаны", "error", err)
	} else {
		for i := range movies {
			movies[i].PosterPath = cmp.Or(posters[movies[i].ID], movies[i].PosterPath)
		}
	}
	muc.searches.put(key, movies)
	return movies, nil
}

// GetMovie возвращает фильм с людьми из базы, а если его там нет или данные
// старые, то из TMDb. Нет такого фильма: domain.ErrMovieNotFound.
func (muc *MovieUseCase) GetMovie(ctx context.Context, id int) (*domain.MovieDetails, error) {
	if id <= 0 || id > 1<<31-1 {
		return nil, domain.ErrMovieNotFound
	}
	cached, err := muc.movieRepository.FindByID(ctx, id)
	if err != nil && !errors.Is(err, domain.ErrMovieNotFound) {
		return nil, fmt.Errorf("чтение фильма из базы: %w", err)
	}
	if err == nil && time.Since(cached.UpdatedAt) < movieCacheTTL {
		return cached, nil
	}
	fresh, err := muc.fetchMovie(ctx, id)
	if err != nil {
		if cached != nil {
			slog.Warn("фильм не обновлён, взят из кэша", "movie_id", id, "error", err)
			return cached, nil
		}
		return nil, err
	}
	if err := muc.movieRepository.Save(ctx, fresh); err != nil && ctx.Err() == nil {
		slog.Error("фильм не сохранён в кэш", "movie_id", id, "error", err)
	}
	return fresh, nil
}

// fetchMovie отличает сбой источника от поломки одного фильма. Это важно
// для игры: сбой источника отменяет её, а сломанный фильм нет, иначе игрок мог
// бы называть его нарочно, чтобы не проиграть.
func (muc *MovieUseCase) fetchMovie(ctx context.Context, id int) (*domain.MovieDetails, error) {
	movie, err := muc.source.GetMovie(ctx, id)
	if err == nil || errors.Is(err, domain.ErrMovieNotFound) {
		return movie, err
	}
	if muc.source.Ping(ctx) != nil {
		return nil, err
	}
	// Источник жив: либо сбой был кратким, либо дело в самом фильме.
	movie, err = muc.source.GetMovie(ctx, id)
	if err == nil || errors.Is(err, domain.ErrMovieNotFound) || ctx.Err() != nil {
		return movie, err
	}
	return nil, fmt.Errorf("%w: %w", domain.ErrMovieUncheckable, err)
}

// GetRandomMovie выбирает стартовый фильм.
func (muc *MovieUseCase) GetRandomMovie(ctx context.Context) (*domain.MovieDetails, error) {
	return muc.movieRepository.GetRandomMovie(ctx)
}

// MaintainStartPool держит пул стартовых фильмов наполненным, пока жив ctx.
func (muc *MovieUseCase) MaintainStartPool(ctx context.Context) {
	const minDelay, maxDelay = 10 * time.Second, 10 * time.Minute
	retry := minDelay
	for {
		delay := 24 * time.Hour
		if err := muc.fillStartPool(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Error("пул стартовых фильмов не наполнен", "error", err, "retry_in", retry.String())
			delay = retry
			retry = min(retry*2, maxDelay)
		} else {
			retry = minDelay
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func (muc *MovieUseCase) fillStartPool(ctx context.Context) error {
	count, last, err := muc.movieRepository.StartPool(ctx)
	if err != nil {
		return fmt.Errorf("чтение пула: %w", err)
	}
	// Меньше половины ожидаемого значит, что прошлое наполнение прервалось.
	if count >= startPoolPages*20/2 && time.Since(last) < startPoolRefresh {
		return nil
	}
	added, failed := 0, 0
	var lastErr error
	for page := 1; page <= startPoolPages; page++ {
		movies, err := muc.source.FamousMovies(ctx, page)
		if err != nil {
			return fmt.Errorf("список известных фильмов: %w", err)
		}
		if len(movies) == 0 {
			break
		}
		for _, m := range movies {
			details, err := muc.GetMovie(ctx, m.ID)
			if err == nil && details.HasCast() {
				err = muc.movieRepository.AddStartMovie(ctx, m.ID)
				if err == nil {
					added++
				}
			}
			if err != nil {
				failed++
				lastErr = err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(startPoolPause):
			}
		}
	}
	slog.Info("пул стартовых фильмов обновлён", "added", added, "failed", failed)
	if failed > 0 && added < failed {
		return fmt.Errorf("большинство фильмов не загрузилось: %w", lastErr)
	}
	return nil
}
