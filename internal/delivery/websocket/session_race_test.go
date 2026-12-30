package websocket

import (
	"cinerdle-back/internal/domain"
	"cinerdle-back/internal/usecases"
	"cinerdle-back/internal/usecases/game"
	apperrors "cinerdle-back/pkg/errors"
	"cinerdle-back/pkg/ratelimit"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid"
	"github.com/gorilla/websocket"
)

type revokedMeanwhile struct{}

func (revokedMeanwhile) CheckActive(context.Context, usecases.Session) error {
	return apperrors.ErrUnauthorized
}

type oneUser struct{}

func (oneUser) GetProfile(_ context.Context, id uuid.UUID) (*domain.User, error) {
	return &domain.User{ID: id}, nil
}

// Выход случился между проверкой cookie и открытием соединения.
func TestLogoutDuringHandshake(t *testing.T) {
	h := NewWebsocketHandler(revokedMeanwhile{}, oneUser{}, game.NewEngine(nil, nil, time.Minute, time.Second, 0), ratelimit.New(1, time.Minute))
	login := usecases.Session{ID: uuid.Must(uuid.NewV4()), UserID: uuid.Must(uuid.NewV4())}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.HandleConnection(w, r, login, "ip") }))
	defer srv.Close()
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, data, err := ws.ReadMessage(); err == nil {
		t.Fatalf("отозванная сессия получила %s", data)
	}
	h.Wait(t.Context())
	if len(h.open) != 0 {
		t.Fatal("соединение осталось в учёте")
	}
}

type alwaysActive struct{}

func (alwaysActive) CheckActive(context.Context, usecases.Session) error { return nil }

// Команда, пришедшая после отзыва сессии, но до закрытия сокета, не действует.
func TestRevokedSocketIgnoresCommands(t *testing.T) {
	h := NewWebsocketHandler(alwaysActive{}, oneUser{}, game.NewEngine(nil, nil, time.Minute, time.Second, 0), ratelimit.New(1, time.Minute))
	login := usecases.Session{ID: uuid.Must(uuid.NewV4()), UserID: uuid.Must(uuid.NewV4())}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.HandleConnection(w, r, login, "ip") }))
	defer srv.Close()
	dial := func() (*websocket.Conn, string) {
		ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ws.Close() })
		ws.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, hello, err := ws.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		return ws, string(hello)
	}
	ws, _ := dial()
	h.CloseSession(login.ID)
	if err := ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"create_invite","payload":{}}`)); err != nil {
		t.Fatal(err)
	}
	if _, data, err := ws.ReadMessage(); !websocket.IsCloseError(err, closeCodeSignedOut) {
		t.Fatalf("ожидалось закрытие 4002: %s %v", data, err)
	}
	h.Wait(t.Context())
	if _, hello := dial(); !strings.Contains(hello, `"invite":null`) {
		t.Fatal("команда после отзыва выполнена", hello)
	}
}
