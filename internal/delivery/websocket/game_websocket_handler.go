package websocket

import (
	"cinerdle-back/internal/delivery/dto"
	"cinerdle-back/internal/domain"
	"cinerdle-back/internal/usecases"
	"cinerdle-back/internal/usecases/game"
	apperrors "cinerdle-back/pkg/errors"
	"cinerdle-back/pkg/ratelimit"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/gofrs/uuid"
	"github.com/gorilla/websocket"
)

const (
	maxMessageSize = 4096
	maxViolations  = 100 // после стольких превышений частоты соединение рвётся
)

type Users interface {
	GetProfile(ctx context.Context, userID uuid.UUID) (*domain.User, error)
}

type Sessions interface {
	CheckActive(ctx context.Context, session usecases.Session) error
}

type GameWebsocketHandler struct {
	sessions Sessions
	users    Users
	engine   *game.Engine
	limiter  *ratelimit.Limiter
	pages    *ratelimit.Limiter // page_state: превышение рвёт соединение, но не теряет сообщение
	invites  *ratelimit.Limiter // создание приглашений, по пользователю
	codes    *ratelimit.Limiter // ввод кодов, по IP; общий с REST
	upgrader websocket.Upgrader
	active   sync.WaitGroup

	mu   sync.Mutex
	open map[*connection]usecases.Session // чьё соединение
}

func NewWebsocketHandler(sessions Sessions, users Users, engine *game.Engine, codes *ratelimit.Limiter) *GameWebsocketHandler {
	return &GameWebsocketHandler{
		sessions: sessions,
		open:     map[*connection]usecases.Session{},
		users:    users,
		engine:   engine,
		limiter:  ratelimit.New(20, 200*time.Millisecond),
		pages:    ratelimit.New(20, 200*time.Millisecond),
		invites:  ratelimit.New(10, 6*time.Second),
		codes:    codes,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 4096,
			// Origin уже проверен общим для всех маршрутов middleware.
			CheckOrigin: func(*http.Request) bool { return true },
		},
	}
}

func (weh *GameWebsocketHandler) HandleConnection(w http.ResponseWriter, r *http.Request, login usecases.Session, clientIP string) {
	weh.active.Add(1)
	defer weh.active.Done()

	user, err := weh.users.GetProfile(r.Context(), login.UserID)
	if err != nil {
		var appErr *apperrors.AppError
		if !errors.As(err, &appErr) {
			slog.Error("websocket: чтение пользователя", "error", err)
			appErr = apperrors.ErrInternal
		}
		dto.WriteError(w, appErr)
		return
	}
	ws, err := weh.upgrader.Upgrade(w, r, nil)
	if err != nil {
		slog.Debug("websocket: переход не удался", "error", err) // ответ уже отправлен
		return
	}
	conn := newConnection(ws)
	go conn.writeLoop()
	defer func() {
		close(conn.done)
		ws.Close()
	}()
	// Выход мог случиться, пока открывалось соединение. Сначала учёт, потом
	// повторная проверка: так либо её увидит CloseSession, либо отзыв увидим мы.
	weh.track(login, conn)
	defer weh.untrack(conn)
	if err := weh.sessions.CheckActive(r.Context(), login); err != nil {
		slog.Info("websocket: сессия закончилась при подключении", "error", err)
		return
	}
	session := weh.engine.Connect(*user, conn)
	defer session.Disconnect()
	weh.readLoop(conn, session, login.UserID.String(), clientIP)
}

func (weh *GameWebsocketHandler) track(login usecases.Session, conn *connection) {
	weh.mu.Lock()
	defer weh.mu.Unlock()
	weh.open[conn] = login
}

func (weh *GameWebsocketHandler) untrack(conn *connection) {
	weh.mu.Lock()
	defer weh.mu.Unlock()
	delete(weh.open, conn)
}

// CloseSession закрывает соединения завершённой сессии. Для игры это обычный
// обрыв связи: таймер идёт, вернуться можно с новым входом.
func (weh *GameWebsocketHandler) CloseSession(sessionID uuid.UUID) {
	weh.closeWhere(func(login usecases.Session) bool { return login.ID == sessionID })
}

// CloseOutdated закрывает соединения, открытые до смены пароля.
func (weh *GameWebsocketHandler) CloseOutdated(userID uuid.UUID, version int) {
	weh.closeWhere(func(login usecases.Session) bool { return login.UserID == userID && login.Version < version })
}

func (weh *GameWebsocketHandler) closeWhere(ended func(usecases.Session) bool) {
	weh.mu.Lock()
	defer weh.mu.Unlock()
	for conn, login := range weh.open {
		if ended(login) {
			conn.endSession()
		}
	}
}

// Wait ждёт, пока закроются все соединения.
func (weh *GameWebsocketHandler) Wait(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		weh.active.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (weh *GameWebsocketHandler) readLoop(conn *connection, session *game.Session, limitKey, clientIP string) {
	conn.ws.SetReadLimit(maxMessageSize)
	extend := func() error { return conn.ws.SetReadDeadline(time.Now().Add(pongTimeout)) }
	_ = extend()
	conn.ws.SetPongHandler(func(payload string) error {
		if conn.ended.Load() {
			return nil
		}
		conn.heard()
		if id, err := uuid.FromString(payload); err == nil {
			session.ResultDelivered(id)
		}
		return extend()
	})

	violations := 0
	for {
		_, data, err := conn.ws.ReadMessage()
		if err != nil {
			return
		}
		receivedAt := time.Now()
		if conn.ended.Load() {
			continue // дочитываем до закрытия, чтобы клиент успел получить его код
		}
		conn.heard()
		var msg clientMessage
		valid := json.Unmarshal(data, &msg) == nil
		// Потерянное сообщение о возвращении стоило бы игроку партии, поэтому
		// page_state выполняется всегда.
		isPage := valid && msg.Type == "page_state"
		limiter := weh.limiter
		if isPage {
			limiter = weh.pages
		}
		allowed := limiter.Allow(limitKey)
		if !allowed {
			if violations++; violations > maxViolations {
				return
			}
		}
		if !allowed && !isPage {
			conn.Send(game.Error{Code: game.CodeRateLimited, Message: "Слишком много сообщений, подождите немного"})
			continue
		}
		if !weh.allowInvite(msg.Type, limitKey, clientIP) {
			conn.Send(game.Error{Code: game.CodeRateLimited, Message: "Слишком много попыток, подождите немного"})
			continue
		}
		if !valid || !dispatch(session, msg, receivedAt) {
			conn.Send(game.Error{Code: game.CodeBadMessage, Message: "Непонятное сообщение"})
		}
	}
}

// allowInvite ограничивает команды приглашений. Остальные сообщения пропускает.
func (weh *GameWebsocketHandler) allowInvite(kind, userKey, clientIP string) bool {
	switch kind {
	case "create_invite":
		return weh.invites.Allow(userKey)
	case "join_invite":
		return weh.codes.Allow(clientIP)
	}
	return true
}

// dispatch передаёт команду игре. false: сообщение не по контракту.
func dispatch(session *game.Session, msg clientMessage, receivedAt time.Time) bool {
	switch msg.Type {
	case "find_match":
		session.FindMatch()
	case "cancel_search":
		session.CancelSearch()
	case "make_move":
		var payload struct {
			MovieID *int `json:"movie_id"`
		}
		if err := json.Unmarshal(msg.Payload, &payload); err != nil || payload.MovieID == nil {
			return false
		}
		session.MakeMove(*payload.MovieID, receivedAt)
	case "skip_turn":
		session.SkipTurn(receivedAt)
	case "request_hint":
		session.RequestHint(receivedAt)
	case "use_time":
		session.UseTime(receivedAt)
	case "use_block":
		session.UseBlock(receivedAt)
	case "leave_game":
		session.LeaveGame()
	case "page_state":
		var payload struct {
			Visible *bool `json:"visible"`
		}
		if err := json.Unmarshal(msg.Payload, &payload); err != nil || payload.Visible == nil {
			return false
		}
		session.PageState(*payload.Visible, receivedAt)
	case "create_invite":
		session.CreateInvite()
	case "cancel_invite":
		session.CancelInvite()
	case "join_invite":
		var payload struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(msg.Payload, &payload); err != nil || payload.Code == "" {
			return false
		}
		session.JoinInvite(payload.Code)
	default:
		return false
	}
	return true
}
