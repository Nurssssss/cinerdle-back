package usecases

import (
	"cinerdle-back/internal/domain"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

const (
	catalogPages   = 250 // по 20 фильмов
	catalogRefresh = 7 * 24 * time.Hour
	catalogRetry   = 5 * time.Minute
	catalogWorkers = 4
	warmWorkers    = 4
	warmPause      = 100 * time.Millisecond // на каждого работника: TMDb нужен и живым игрокам
)

// Catalog возвращает известные фильмы в JSON: [[id, название, оригинальное, год, постер], ...]
// от самых известных. nil: список ещё не собран.
func (muc *MovieUseCase) Catalog() []byte {
	if data := muc.catalog.Load(); data != nil {
		return *data
	}
	return nil
}

// MaintainCatalog держит список свежим и заранее загружает составы его фильмов,
// чтобы ход не ждал TMDb. Работает до отмены ctx.
func (muc *MovieUseCase) MaintainCatalog(ctx context.Context) {
	for {
		delay := 24 * time.Hour
		if err := muc.refreshCatalog(ctx); err != nil && ctx.Err() == nil {
			slog.Error("список фильмов для поиска не обновлён", "error", err)
			delay = catalogRetry
		} else {
			muc.useSavedPosters(ctx)
			muc.warmMovies(ctx)
			muc.useSavedPosters(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func (muc *MovieUseCase) refreshCatalog(ctx context.Context) error {
	data, updated, err := muc.movieRepository.Catalog(ctx)
	if err != nil {
		return fmt.Errorf("чтение списка: %w", err)
	}
	if data != nil {
		muc.catalog.Store(&data)
		if time.Since(updated) < catalogRefresh {
			return nil
		}
	}
	pages := make([][]domain.Movie, catalogPages)
	err = eachInParallel(ctx, catalogPages, catalogWorkers, func(ctx context.Context, i int) error {
		var err error
		pages[i], err = muc.source.FamousMovies(ctx, i+1)
		return err
	})
	if err != nil {
		return fmt.Errorf("известные фильмы: %w", err)
	}
	rows, seen := [][5]any{}, map[int]bool{}
	for _, page := range pages {
		for _, m := range page {
			if seen[m.ID] { // порядок мог сдвинуться, пока листали
				continue
			}
			seen[m.ID] = true
			year := 0
			if !m.ReleaseDate.IsZero() {
				year = m.ReleaseDate.Year()
			}
			rows = append(rows, [5]any{m.ID, m.Title, m.OriginalTitle, year, m.PosterPath})
		}
	}
	if data, err = json.Marshal(rows); err != nil {
		return err
	}
	if err := muc.movieRepository.SaveCatalog(ctx, data); err != nil {
		return fmt.Errorf("запись списка: %w", err)
	}
	muc.catalog.Store(&data)
	slog.Info("список фильмов для поиска обновлён", "movies", len(rows))
	return nil
}

// useSavedPosters ставит в список постеры из базы: они без имён актёров и такие же,
// как в цепочке. В базу список не пишет, иначе он всегда казался бы свежим.
func (muc *MovieUseCase) useSavedPosters(ctx context.Context) {
	var rows [][5]any
	if err := json.Unmarshal(muc.Catalog(), &rows); err != nil {
		return
	}
	ids := make([]int, len(rows))
	for i, row := range rows {
		id, _ := row[0].(float64)
		ids[i] = int(id)
	}
	posters, err := muc.movieRepository.Posters(ctx, ids)
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("постеры списка не прочитаны", "error", err)
		}
		return
	}
	changed := 0
	for i, id := range ids {
		if path := posters[id]; path != "" && path != rows[i][4] {
			rows[i][4] = path
			changed++
		}
	}
	data, err := json.Marshal(rows)
	if err != nil {
		return
	}
	muc.catalog.Store(&data)
	slog.Info("постеры без надписей поставлены в список", "changed", changed, "movies", len(rows))
}

// warmMovies загружает в базу составы фильмов списка. Свежие GetMovie не перезагружает.
func (muc *MovieUseCase) warmMovies(ctx context.Context) {
	var rows [][5]any
	if err := json.Unmarshal(muc.Catalog(), &rows); err != nil {
		return
	}
	var mu sync.Mutex
	failed := 0
	_ = eachInParallel(ctx, len(rows), warmWorkers, func(ctx context.Context, i int) error {
		id, _ := rows[i][0].(float64)
		started := time.Now()
		if _, err := muc.GetMovie(ctx, int(id)); err != nil {
			mu.Lock()
			failed++
			mu.Unlock()
		}
		if time.Since(started) > 20*time.Millisecond { // ходили в TMDb, а не только в базу
			select {
			case <-ctx.Done():
			case <-time.After(warmPause):
			}
		}
		return nil
	})
	if ctx.Err() == nil {
		slog.Info("составы фильмов загружены", "movies", len(rows), "failed", failed)
	}
}

// eachInParallel вызывает do для 0..n-1 и останавливается на первой ошибке.
func eachInParallel(ctx context.Context, n, workers int, do func(context.Context, int) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	next := make(chan int)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for i := range next {
				if err := do(ctx, i); err != nil {
					cancel(err)
					return
				}
			}
		})
	}
feed:
	for i := range n {
		select {
		case next <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(next)
	wg.Wait()
	return context.Cause(ctx)
}
