// Package dto содержит JSON-типы из docs/API.md, общие для REST и WebSocket.
package dto

import (
	"cinerdle-back/internal/domain"
	apperrors "cinerdle-back/pkg/errors"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

type User struct {
	ID        string    `json:"id"`
	Nickname  string    `json:"nickname"`
	IsGuest   bool      `json:"is_guest"`
	Email     *string   `json:"email"`
	Wins      int       `json:"wins"`
	Losses    int       `json:"losses"`
	Rating    int       `json:"rating"`
	CreatedAt time.Time `json:"created_at"`
}

type Movie struct {
	ID            int     `json:"id"`
	Title         string  `json:"title"`
	OriginalTitle string  `json:"original_title"`
	Year          *int    `json:"year"`
	PosterPath    *string `json:"poster_path"`
}

type Person struct {
	ID          int     `json:"id"`
	Name        string  `json:"name"`
	Role        string  `json:"role"`
	ProfilePath *string `json:"profile_path"`
}

func FromUser(u domain.User) User {
	return User{
		ID: u.ID.String(), Nickname: u.Nickname, IsGuest: u.IsGuest, Email: optional(u.Email),
		Wins: u.Wins, Losses: u.Losses, Rating: u.Rating, CreatedAt: u.CreatedAt.UTC(),
	}
}

func FromMovie(m domain.Movie) Movie {
	movie := Movie{ID: m.ID, Title: m.Title, OriginalTitle: m.OriginalTitle, PosterPath: optional(m.PosterPath)}
	if !m.ReleaseDate.IsZero() {
		year := m.ReleaseDate.Year()
		movie.Year = &year
	}
	return movie
}

func FromMovies(movies []domain.Movie) []Movie {
	out := make([]Movie, len(movies))
	for i, m := range movies {
		out[i] = FromMovie(m)
	}
	return out
}

func FromPersons(people []domain.Person) []Person {
	out := make([]Person, len(people))
	for i, p := range people {
		out[i] = FromPerson(p)
	}
	return out
}

func FromPerson(p domain.Person) Person {
	return Person{ID: p.ID, Name: p.Name, Role: string(p.Role), ProfilePath: optional(p.ProfilePath)}
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

var statuses = map[string]int{
	"invalid_input":       http.StatusBadRequest,
	"code_invalid":        http.StatusBadRequest,
	"code_expired":        http.StatusBadRequest,
	"reset_invalid":       http.StatusBadRequest,
	"invite_not_found":    http.StatusNotFound,
	"unauthorized":        http.StatusUnauthorized,
	"invalid_credentials": http.StatusUnauthorized,
	"not_found":           http.StatusNotFound,
	"email_taken":         http.StatusConflict,
	"nickname_taken":      http.StatusConflict,
	"rate_limited":        http.StatusTooManyRequests,
	"internal":            http.StatusInternalServerError,
	"tmdb_unavailable":    http.StatusBadGateway,
	"email_unavailable":   http.StatusServiceUnavailable,
}

// WriteJSON отправляет ответ в формате JSON.
func WriteJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Debug("ответ не отправлен", "error", err)
	}
}

// WriteError отправляет ошибку из контракта.
func WriteError(w http.ResponseWriter, e *apperrors.AppError) {
	type body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	WriteJSON(w, statuses[e.Code], map[string]body{"error": {e.Code, e.Message}})
}
