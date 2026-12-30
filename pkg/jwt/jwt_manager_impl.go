package jwt

import (
	"fmt"
	"time"

	"github.com/gofrs/uuid"
	jwtlib "github.com/golang-jwt/jwt/v5"
)

// Claims это содержимое токена. У продлённого токена те же SessionID и Version.
type Claims struct {
	UserID    uuid.UUID
	SessionID uuid.UUID
	Version   int // версия входов пользователя, растёт при смене пароля
	Expires   time.Time
}

type wireClaims struct {
	jwtlib.RegisteredClaims
	Version int `json:"ver"` // в токенах, выпущенных до смены паролей, поля нет: это версия 0
}

type JwtManagerImpl struct {
	secret []byte
}

func NewJwtManagerImpl(secret string) *JwtManagerImpl {
	return &JwtManagerImpl{secret: []byte(secret)}
}

func (njm *JwtManagerImpl) Generate(c Claims) (string, error) {
	token := jwtlib.NewWithClaims(jwtlib.SigningMethodHS256, wireClaims{
		RegisteredClaims: jwtlib.RegisteredClaims{
			Subject:   c.UserID.String(),
			ID:        c.SessionID.String(),
			ExpiresAt: jwtlib.NewNumericDate(c.Expires),
		},
		Version: c.Version,
	})
	return token.SignedString(njm.secret)
}

// Verify проверяет подпись и срок. Токен без id сессии (такие выпускались
// раньше) отклоняется: его нельзя отозвать.
func (njm *JwtManagerImpl) Verify(token string) (Claims, error) {
	wire := &wireClaims{}
	_, err := jwtlib.ParseWithClaims(token, wire, func(*jwtlib.Token) (any, error) {
		return njm.secret, nil
	}, jwtlib.WithValidMethods([]string{"HS256"}), jwtlib.WithExpirationRequired())
	if err != nil {
		return Claims{}, err
	}
	userID, err := uuid.FromString(wire.Subject)
	if err != nil {
		return Claims{}, fmt.Errorf("владелец токена: %w", err)
	}
	sessionID, err := uuid.FromString(wire.ID)
	if err != nil {
		return Claims{}, fmt.Errorf("id сессии: %w", err)
	}
	return Claims{UserID: userID, SessionID: sessionID, Version: wire.Version, Expires: wire.ExpiresAt.Time}, nil
}
