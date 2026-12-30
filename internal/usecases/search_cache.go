package usecases

import (
	"cinerdle-back/internal/domain"
	"sync"
	"time"
)

const (
	searchCacheTTL  = 30 * time.Minute
	searchCacheSize = 5000
)

// searchCache помнит недавние ответы поиска: игроки ищут одни и те же фильмы,
// а стирание буквы возвращает к прошлому запросу.
type searchCache struct {
	mu      sync.Mutex
	entries map[string]searchEntry
}

type searchEntry struct {
	movies []domain.Movie // только для чтения
	until  time.Time
}

func (c *searchCache) get(key string) ([]domain.Movie, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	return entry.movies, ok && time.Now().Before(entry.until)
}

func (c *searchCache) put(key string, movies []domain.Movie) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil || len(c.entries) >= searchCacheSize {
		c.entries = map[string]searchEntry{} // проще, чем вытеснять по одному
	}
	c.entries[key] = searchEntry{movies, time.Now().Add(searchCacheTTL)}
}
