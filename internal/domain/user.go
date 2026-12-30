package domain

import (
	"strings"
	"time"

	"github.com/gofrs/uuid"
)

// User это либо гость (без почты и пароля), либо аккаунт.
type User struct {
	ID           uuid.UUID
	Email        string // пусто у гостя
	PasswordHash string // пусто у гостя
	Nickname     string
	IsGuest      bool
	// SessionVersion растёт при смене пароля: входы с прежней версией недействительны.
	SessionVersion int
	Wins           int
	Losses         int
	Rating         int
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Registration это заявка, ещё не ставшая аккаунтом.
type Registration struct {
	ID           uuid.UUID
	Email        string
	Nickname     string
	PasswordHash string
	CodeHash     []byte
	Attempts     int
	ExpiresAt    time.Time
	GuestID      uuid.NullUUID // гость, который превратится в аккаунт
}

// NicknameKey приводит ник к виду для проверки уникальности. Делается в Go,
// потому что lower() в Postgres при локали C не понимает кириллицу.
func NicknameKey(nickname string) string { return strings.ToLower(nickname) }
