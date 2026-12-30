package domain

import (
	"time"

	"github.com/gofrs/uuid"
)

type GameSession struct {
	ID              uuid.UUID
	FirstPlayerID   uuid.UUID
	SecondPlayerID  uuid.UUID
	FirstTurnUserID uuid.UUID
	StartMovieID    int
	StartedAt       time.Time
}

type MoveType string

const (
	MoveGuess MoveType = "movie_guess"
	MoveSkip  MoveType = "skip"
	MoveHint  MoveType = "hint"
	MoveTime  MoveType = "time"  // +15 секунд к своему ходу
	MoveBlock MoveType = "block" // сопернику закрыт человек
)

type GameMove struct {
	UserID    uuid.UUID
	MovieID   int // 0, если к ходу не относится фильм
	Type      MoveType
	IsValid   bool // имеет смысл только для MoveGuess
	CreatedAt time.Time
}

type EndReason string

const (
	EndTimeout   EndReason = "timeout"
	EndSurrender EndReason = "surrender"
	EndLeftPage  EndReason = "left_page" // свернул игру или ушёл на другую вкладку
	EndCancelled EndReason = "cancelled"
)

// GameResult это всё, что записывается в базу по окончании игры.
type GameResult struct {
	SessionID   uuid.UUID
	WinnerID    uuid.NullUUID // пусто у отменённой игры
	LoserID     uuid.NullUUID
	Ratings     []RatingChange // победитель и проигравший; пусто у отменённой игры
	Reason      EndReason
	LastMovieID int
	EndedAt     time.Time
	Moves       []GameMove
}
