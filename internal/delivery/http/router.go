package http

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
	"time"

	"github.com/gofrs/uuid"
)

const wsPath = "/api/v1/ws"

type Config struct {
	AllowedOrigin string // адрес сайта; пусто: только тот же домен
	SecureCookies bool
	TrustProxy    bool
	SessionTTL    time.Duration
	WebDir        string // пусто: фронт не раздаётся
	Limits        Limits
}

// Limits это ограничители частоты.
type Limits struct {
	Guest, Register, Verify, Login *ratelimit.Limiter // по IP
	RegisterEmail                  *ratelimit.Limiter // писем на одну почту
	// По паре почта+IP. Общего лимита на почту нет намеренно: иначе посторонний
	// мог бы закрыть вход владельцу.
	LoginEmail    *ratelimit.Limiter
	Search        *ratelimit.Limiter // по пользователю
	Forgot, Reset *ratelimit.Limiter // восстановление пароля, по IP
	ResetEmail    *ratelimit.Limiter // писем со ссылкой на одну почту
	Invite        *ratelimit.Limiter // проверка и ввод кода приглашения, по IP
	Profile       *ratelimit.Limiter // смена ника, по пользователю
	SearchIP      *ratelimit.Limiter // чтобы толпа гостей не исчерпала лимит TMDb
}

func DefaultLimits() Limits {
	return Limits{
		Guest:         ratelimit.New(10, 6*time.Second),
		Register:      ratelimit.New(5, 30*time.Second),
		RegisterEmail: ratelimit.New(5, 12*time.Minute),
		Verify:        ratelimit.New(10, 6*time.Second),
		Login:         ratelimit.New(10, 6*time.Second),
		LoginEmail:    ratelimit.New(10, time.Minute),
		Search:        ratelimit.New(20, 500*time.Millisecond),
		Forgot:        ratelimit.New(5, 30*time.Second),
		Reset:         ratelimit.New(10, 6*time.Second),
		// Пополняется чаще, чем устаревает ссылка (30 минут): даже если посторонний
		// тратит весь запас, у владельца в почте всегда есть действующая.
		ResetEmail: ratelimit.New(2, 20*time.Minute),
		Invite:     ratelimit.New(20, 3*time.Second),
		Profile:    ratelimit.New(10, 10*time.Second),
		SearchIP:   ratelimit.New(60, 100*time.Millisecond),
	}
}

type SessionUseCase interface {
	Start(user *domain.User) (string, error)
	Authenticate(ctx context.Context, token string) (usecases.Session, error)
	Renew(session usecases.Session) (string, error)
	Revoke(ctx context.Context, session usecases.Session) error
}

type WebSocketHandler interface {
	HandleConnection(w http.ResponseWriter, r *http.Request, session usecases.Session, clientIP string)
	CloseSession(sessionID uuid.UUID)
	CloseOutdated(userID uuid.UUID, version int)
}

type Games interface {
	LookupInvite(code string) (game.InviteInfo, bool)
	Rename(userID uuid.UUID, nickname string)
}

// Services это всё, к чему обращаются обработчики.
type Services struct {
	Auth      AuthUseCase
	Passwords PasswordUseCase
	Movies    MovieUseCase
	Sessions  SessionUseCase
	Games     Games
	WebSocket WebSocketHandler
	Ping      func(context.Context) error // проверка базы
}

type Router struct {
	cfg       Config
	auth      AuthUseCase
	passwords PasswordUseCase
	movies    MovieUseCase
	sessions  SessionUseCase
	games     Games
	ws        WebSocketHandler
	ping      func(context.Context) error

	loginFailures loginFailures
	catalog       packedCatalog
}

func NewRouter(cfg Config, s Services) *Router {
	return &Router{
		cfg: cfg, auth: s.Auth, passwords: s.Passwords, movies: s.Movies, sessions: s.Sessions,
		games: s.Games, ws: s.WebSocket, ping: s.Ping,
	}
}

// Handler собирает все маршруты сайта.
func (rt *Router) Handler() (http.Handler, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/guest", rt.createGuest)
	mux.HandleFunc("POST /api/v1/auth/register", rt.register)
	mux.HandleFunc("POST /api/v1/auth/resend", rt.resendCode)
	mux.HandleFunc("POST /api/v1/auth/verify", rt.verifyEmail)
	mux.HandleFunc("POST /api/v1/auth/login", rt.login)
	mux.HandleFunc("POST /api/v1/auth/password/forgot", rt.forgotPassword)
	mux.HandleFunc("POST /api/v1/auth/password/reset", rt.resetPassword)
	mux.HandleFunc("POST /api/v1/auth/logout", rt.logout)
	mux.HandleFunc("GET /api/v1/invites/{code}", rt.lookupInvite)
	mux.HandleFunc("GET /api/v1/me", rt.authenticated(rt.getProfile))
	mux.HandleFunc("PATCH /api/v1/me", rt.authenticated(rt.updateProfile))
	mux.HandleFunc("GET /api/v1/movies/search", rt.authenticated(rt.searchMovie))
	mux.HandleFunc("GET /api/v1/movies/catalog", rt.movieCatalog)
	mux.HandleFunc("GET /api/v1/healthz", rt.health)
	mux.HandleFunc("GET "+wsPath, rt.authenticated(func(w http.ResponseWriter, r *http.Request, session usecases.Session) {
		rt.ws.HandleConnection(w, r, session, rt.clientIP(r))
	}))
	notFound := func(w http.ResponseWriter, _ *http.Request) { dto.WriteError(w, apperrors.ErrNotFound) }
	mux.HandleFunc("/api/", notFound)
	if rt.cfg.WebDir == "" {
		mux.HandleFunc("/", notFound)
	} else {
		web, err := newWebHandler(rt.cfg.WebDir)
		if err != nil {
			return nil, err
		}
		mux.Handle("/", web)
	}
	return withLogging(rt.checkOrigin(mux)), nil
}

func (rt *Router) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := rt.ping(ctx); err != nil {
		rt.fail(w, r, err)
		return
	}
	dto.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type userHandler func(w http.ResponseWriter, r *http.Request, session usecases.Session)

func (rt *Router) authenticated(next userHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, err := rt.session(r)
		if err != nil {
			rt.fail(w, r, err)
			return
		}
		next(w, r, session)
	}
}

// fail отвечает кодом из контракта. Неожиданные ошибки уходят только в журнал.
func (rt *Router) fail(w http.ResponseWriter, r *http.Request, err error) {
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		dto.WriteError(w, appErr)
		return
	}
	if r.Context().Err() == nil {
		slog.Error("ошибка запроса", "method", r.Method, "path", r.URL.Path, "error", err)
	}
	dto.WriteError(w, apperrors.ErrInternal)
}

// allow проверяет ограничение частоты и сам отвечает при превышении.
func (rt *Router) allow(w http.ResponseWriter, limiter *ratelimit.Limiter, key string) bool {
	if limiter.Allow(key) {
		return true
	}
	dto.WriteError(w, apperrors.ErrRateLimited)
	return false
}

func readJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	if err := json.NewDecoder(r.Body).Decode(out); err != nil {
		dto.WriteError(w, apperrors.InvalidInput("Некорректное тело запроса"))
		return false
	}
	return true
}
