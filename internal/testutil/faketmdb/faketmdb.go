// Package faketmdb это поддельный TMDb с небольшим набором связанных фильмов.
// Нужен для тестов и ручной проверки без интернета. Номера фильмов и людей
// выдуманы и с настоящим TMDb не совпадают. Рабочий код его не импортирует.
package faketmdb

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

//go:embed movies.txt
var source string

const (
	firstMovieID  = 1001
	firstPersonID = 5001
	pageSize      = 20
)

type person struct {
	ID          int     `json:"id"`
	Name        string  `json:"name"`
	ProfilePath *string `json:"profile_path"`
	Job         string  `json:"job,omitempty"`
	Order       int     `json:"order"`
}

type credits struct {
	Cast []person `json:"cast"`
	Crew []person `json:"crew"`
}

type movie struct {
	ID            int      `json:"id"`
	Title         string   `json:"title"`
	OriginalTitle string   `json:"original_title"`
	ReleaseDate   string   `json:"release_date"`
	PosterPath    *string  `json:"poster_path"`
	Overview      string   `json:"overview"`
	Popularity    float64  `json:"popularity"`
	VoteAverage   float64  `json:"vote_average"`
	Adult         bool     `json:"adult"`
	Credits       *credits `json:"credits,omitempty"`
}

// Server отвечает как TMDb v3. Базовый адрес: http://host/3.
type Server struct {
	movies []movie

	Down     atomic.Bool  // отвечать 503 на всё
	Delay    atomic.Int64 // задержка ответа о фильме, наносекунды
	Requests atomic.Int64 // сколько запросов о фильмах пришло
}

func New() *Server {
	s := &Server{}
	ids := map[string]int{}
	lookup := func(name string) int {
		if ids[name] == 0 {
			ids[name] = firstPersonID + len(ids)
		}
		return ids[name]
	}
	for _, line := range strings.Split(strings.TrimSpace(source), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "|")
		if len(f) != 6 {
			panic(fmt.Sprintf("faketmdb: неверная строка %q", line))
		}
		c := &credits{Crew: []person{{ID: lookup(f[3]), Name: f[3], Job: "Director"}}}
		if f[4] != "" {
			c.Crew = append(c.Crew, person{ID: lookup(f[4]), Name: f[4], Job: "Original Music Composer"})
		}
		for i, name := range strings.Split(f[5], ", ") {
			c.Cast = append(c.Cast, person{ID: lookup(name), Name: name, Order: i})
		}
		s.movies = append(s.movies, movie{
			ID: firstMovieID + len(s.movies), Title: f[0], OriginalTitle: f[1], ReleaseDate: f[2] + "-01-01",
			Popularity: 10, VoteAverage: 8, Credits: c,
		})
	}
	return s
}

// Neighbours делит остальные фильмы на связанные с данным и не связанные.
func (s *Server) Neighbours(id int) (connected, unrelated []int) {
	people := map[int]bool{}
	for _, m := range s.movies {
		if m.ID == id {
			for _, p := range m.people() {
				people[p.ID] = true
			}
		}
	}
next:
	for _, m := range s.movies {
		if m.ID == id {
			continue
		}
		for _, p := range m.people() {
			if people[p.ID] {
				connected = append(connected, m.ID)
				continue next
			}
		}
		unrelated = append(unrelated, m.ID)
	}
	return connected, unrelated
}

func (m movie) people() []person {
	return append(append([]person{}, m.Credits.Cast...), m.Credits.Crew...)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case s.Down.Load():
		reply(w, http.StatusServiceUnavailable, map[string]any{"status_message": "faketmdb: выключен"})
	case r.URL.Query().Get("api_key") == "":
		reply(w, http.StatusUnauthorized, map[string]any{"status_code": 7, "status_message": "Invalid API key"})
	case r.URL.Path == "/3/configuration":
		reply(w, http.StatusOK, map[string]any{"images": map[string]any{}})
	case r.URL.Path == "/3/search/movie":
		query := normalize(r.URL.Query().Get("query"))
		var found []movie
		for _, m := range s.movies {
			if query != "" && (strings.Contains(normalize(m.Title), query) || strings.Contains(normalize(m.OriginalTitle), query)) {
				found = append(found, m)
			}
		}
		s.list(w, r, found)
	case r.URL.Path == "/3/discover/movie":
		s.list(w, r, s.movies)
	case strings.HasPrefix(r.URL.Path, "/3/movie/"):
		s.Requests.Add(1)
		time.Sleep(time.Duration(s.Delay.Load()))
		id, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/3/movie/"))
		for _, m := range s.movies {
			if m.ID == id {
				reply(w, http.StatusOK, m)
				return
			}
		}
		notFound(w)
	default:
		notFound(w)
	}
}

func (s *Server) list(w http.ResponseWriter, r *http.Request, all []movie) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	start := min((page-1)*pageSize, len(all))
	results := []movie{}
	for _, m := range all[start:min(start+pageSize, len(all))] {
		m.Credits = nil
		results = append(results, m)
	}
	reply(w, http.StatusOK, map[string]any{
		"page": page, "results": results, "total_results": len(all), "total_pages": (len(all) + pageSize - 1) / pageSize,
	})
}

func normalize(s string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), "ё", "е")
}

func notFound(w http.ResponseWriter) {
	reply(w, http.StatusNotFound, map[string]any{"status_code": 34, "status_message": "The resource you requested could not be found."})
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
