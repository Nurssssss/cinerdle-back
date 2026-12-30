package jwt

import (
	"testing"
	"time"

	"github.com/gofrs/uuid"
	jwtlib "github.com/golang-jwt/jwt/v5"
)

func TestTokens(t *testing.T) {
	m := NewJwtManagerImpl("секрет")
	user, session := uuid.Must(uuid.NewV4()), uuid.Must(uuid.NewV4())
	soon := time.Now().Add(time.Hour).Truncate(time.Second)
	good := Claims{UserID: user, SessionID: session, Version: 3, Expires: soon}
	token, err := m.Generate(good)
	if err != nil {
		t.Fatal(err)
	}
	got, err := m.Verify(token)
	if err != nil || !got.Expires.Equal(soon) || got.UserID != user || got.SessionID != session || got.Version != 3 {
		t.Fatal(got, err)
	}
	old := good
	old.Expires = time.Now().Add(-time.Hour)
	expired, _ := m.Generate(old)
	foreign, _ := NewJwtManagerImpl("другой").Generate(good)
	sign := func(method jwtlib.SigningMethod, key any, claims jwtlib.RegisteredClaims) string {
		token, err := jwtlib.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	full := jwtlib.RegisteredClaims{Subject: user.String(), ID: session.String(), ExpiresAt: jwtlib.NewNumericDate(soon)}
	eternal, anonymous := full, full
	eternal.ExpiresAt = nil
	anonymous.ID = ""
	for name, bad := range map[string]string{
		"просрочен": expired, "чужой ключ": foreign, "мусор": "x",
		"без подписи":   sign(jwtlib.SigningMethodNone, jwtlib.UnsafeAllowNoneSignatureType, full),
		"без срока":     sign(jwtlib.SigningMethodHS256, []byte("секрет"), eternal),
		"без id сессии": sign(jwtlib.SigningMethodHS256, []byte("секрет"), anonymous),
	} {
		if _, err := m.Verify(bad); err == nil {
			t.Errorf("%s: токен принят", name)
		}
	}
}
