package usecases

import (
	"cinerdle-back/internal/domain"
	apperrors "cinerdle-back/pkg/errors"
	"cinerdle-back/pkg/jwt"
	"context"
	"fmt"
	"time"

	"github.com/gofrs/uuid"
)

type TokenManager interface {
	Generate(jwt.Claims) (string, error)
	Verify(token string) (jwt.Claims, error)
}

type RevokedSessionRepository interface {
	Revoke(ctx context.Context, sessionID uuid.UUID, now, expiresAt time.Time) error
	// IsActive: сессию не завершили ни выходом, ни сменой пароля.
	IsActive(ctx context.Context, userID, sessionID uuid.UUID, version int) (bool, error)
}

// Session это проверенный вход пользователя.
type Session struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Version   int
	expires   time.Time
	checkedAt time.Time // не позже момента, когда проверили, что она не отозвана
}

type SessionUseCase struct {
	tokens  TokenManager
	revoked RevokedSessionRepository
	ttl     time.Duration
}

func NewSessionUseCase(tokens TokenManager, revoked RevokedSessionRepository, ttl time.Duration) *SessionUseCase {
	return &SessionUseCase{tokens: tokens, revoked: revoked, ttl: ttl}
}

// Start выпускает токен новой сессии. Версия берётся из того же чтения
// пользователя, что и проверенный пароль: если пароль успели сменить, такой
// вход уже недействителен.
func (s *SessionUseCase) Start(user *domain.User) (string, error) {
	id, err := uuid.NewV4()
	if err != nil {
		return "", err
	}
	return s.tokens.Generate(jwt.Claims{
		UserID: user.ID, SessionID: id, Version: user.SessionVersion, Expires: time.Now().Add(s.ttl),
	})
}

// Authenticate проверяет токен. ErrUnauthorized: сессии нет или она отозвана.
// Другая ошибка: проверить не удалось, пускать нельзя.
func (s *SessionUseCase) Authenticate(ctx context.Context, token string) (Session, error) {
	checkedAt := time.Now()
	claims, err := s.tokens.Verify(token)
	if err != nil {
		return Session{}, apperrors.ErrUnauthorized
	}
	session := Session{
		ID: claims.SessionID, UserID: claims.UserID, Version: claims.Version, expires: claims.Expires, checkedAt: checkedAt,
	}
	if err := s.CheckActive(ctx, session); err != nil {
		return Session{}, err
	}
	return session, nil
}

// CheckActive проверяет, что сессию не успели отозвать.
func (s *SessionUseCase) CheckActive(ctx context.Context, session Session) error {
	active, err := s.revoked.IsActive(ctx, session.UserID, session.ID, session.Version)
	if err != nil {
		return fmt.Errorf("проверка сессии: %w", err)
	}
	if !active {
		return apperrors.ErrUnauthorized
	}
	return nil
}

// Renew возвращает новый токен той же сессии, если прошло больше половины
// срока, иначе пустую строку. Срок считается от момента проверки: она была до
// отзыва, поэтому такой токен не переживёт запись об отзыве.
func (s *SessionUseCase) Renew(session Session) (string, error) {
	if session.expires.Sub(session.checkedAt) >= s.ttl/2 {
		return "", nil
	}
	return s.tokens.Generate(jwt.Claims{
		UserID: session.UserID, SessionID: session.ID, Version: session.Version, Expires: session.checkedAt.Add(s.ttl),
	})
}

// Revoke отзывает сессию вместе со всеми её продлёнными токенами.
func (s *SessionUseCase) Revoke(ctx context.Context, session Session) error {
	now := time.Now()
	if err := s.revoked.Revoke(ctx, session.ID, now, now.Add(s.ttl)); err != nil {
		return fmt.Errorf("отзыв сессии: %w", err)
	}
	return nil
}
