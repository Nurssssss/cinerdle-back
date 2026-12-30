package usecases

import (
	"cinerdle-back/internal/domain"
	apperrors "cinerdle-back/pkg/errors"
	"cinerdle-back/pkg/jwt"
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gofrs/uuid"
)

type memoryRevoked map[uuid.UUID]time.Time

func (m memoryRevoked) Revoke(_ context.Context, id uuid.UUID, _, expiresAt time.Time) error {
	m[id] = expiresAt
	return nil
}

func (m memoryRevoked) IsActive(_ context.Context, _, id uuid.UUID, _ int) (bool, error) {
	_, revoked := m[id]
	return !revoked, nil
}

// Запрос прошёл проверку, затем случился выход, и только потом выпущена новая
// cookie. Она должна быть отозвана и не жить дольше записи об отзыве.
func TestRenewAfterRevoke(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		tokens, revoked := jwt.NewJwtManagerImpl("секрет"), memoryRevoked{}
		sessions := NewSessionUseCase(tokens, revoked, 30*24*time.Hour)
		first, err := sessions.Start(&domain.User{ID: uuid.Must(uuid.NewV4())})
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * 24 * time.Hour)
		session, err := sessions.Authenticate(ctx, first)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		if err := sessions.Revoke(ctx, session); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Second)
		late, err := sessions.Renew(session)
		if err != nil || late == "" {
			t.Fatal(late, err)
		}
		if _, err := sessions.Authenticate(ctx, late); !errors.Is(err, apperrors.ErrUnauthorized) {
			t.Fatal("запоздавший токен принят", err)
		}
		claims, err := tokens.Verify(late)
		if err != nil || claims.SessionID != session.ID || claims.Expires.After(revoked[session.ID]) {
			t.Fatalf("токен до %v переживёт запись до %v (%v)", claims.Expires, revoked[session.ID], err)
		}
	})
}
