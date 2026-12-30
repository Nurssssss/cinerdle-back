package http

import (
	"bytes"
	"cinerdle-back/internal/delivery/dto"
	"cinerdle-back/internal/domain"
	"cinerdle-back/internal/usecases"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
)

type MovieUseCase interface {
	SearchMovie(ctx context.Context, query string) ([]domain.Movie, error)
	Catalog() []byte
}

func (rt *Router) searchMovie(w http.ResponseWriter, r *http.Request, session usecases.Session) {
	if !rt.allow(w, rt.cfg.Limits.Search, session.UserID.String()) || !rt.allow(w, rt.cfg.Limits.SearchIP, rt.clientIP(r)) {
		return
	}
	movies, err := rt.movies.SearchMovie(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		rt.fail(w, r, err)
		return
	}
	dto.WriteJSON(w, http.StatusOK, map[string][]dto.Movie{"movies": dto.FromMovies(movies)})
}

// packedCatalog помнит сжатый список, чтобы не сжимать его на каждый запрос.
type packedCatalog struct {
	mu     sync.Mutex
	source []byte
	packed []byte
	etag   string
}

func (c *packedCatalog) get(source []byte) (packed []byte, etag string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(source) != len(c.source) || &source[0] != &c.source[0] {
		var buf bytes.Buffer
		zip := gzip.NewWriter(&buf)
		_, _ = zip.Write(source) // запись в память не ошибается
		_ = zip.Close()
		sum := sha256.Sum256(source)
		c.source, c.packed, c.etag = source, buf.Bytes(), `"`+hex.EncodeToString(sum[:8])+`"`
	}
	return c.packed, c.etag
}

// movieCatalog отдаёт известные фильмы для поиска прямо в браузере. Данные публичные.
func (rt *Router) movieCatalog(w http.ResponseWriter, r *http.Request) {
	source := rt.movies.Catalog()
	if len(source) == 0 {
		w.Header().Set("Cache-Control", "no-store")
		dto.WriteJSON(w, http.StatusOK, []int{}) // ещё собирается: ищем через сервер
		return
	}
	packed, etag := rt.catalog.get(source)
	h := w.Header()
	h.Set("Cache-Control", "public, no-cache")
	h.Set("Vary", "Accept-Encoding")
	h.Set("ETag", etag)
	h.Set("Content-Type", "application/json; charset=utf-8")
	if strings.Contains(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		_, _ = w.Write(source)
		return
	}
	h.Set("Content-Encoding", "gzip")
	_, _ = w.Write(packed)
}
