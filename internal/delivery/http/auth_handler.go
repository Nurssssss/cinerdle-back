package http

import (
	"cinerdle-back/internal/delivery/dto"
	"cinerdle-back/internal/domain"
	"cinerdle-back/internal/usecases"
	apperrors "cinerdle-back/pkg/errors"
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gofrs/uuid"
)

const (
	sessionCookie = "session"
	// Связывает код из письма с браузером, где начата регистрация. Иначе чужая
	// заявка на ту же почту могла бы подменить пароль будущего аккаунта.
	registrationCookie     = "registration"
	registrationCookiePath = "/api/v1/auth"
	registrationCookieTTL  = 24 * time.Hour

	logoutTimeout = 5 * time.Second
)

type AuthUseCase interface {
	CreateGuest(ctx context.Context, nickname string) (*domain.User, error)
	Register(ctx context.Context, in usecases.RegisterInput) (*domain.Registration, error)
	ResendCode(ctx context.Context, registrationID uuid.UUID, email string) (string, error)
	VerifyEmail(ctx context.Context, registrationID uuid.UUID, email, code string) (*domain.User, error)
	Login(ctx context.Context, email, password string) (*domain.User, error)
	GetProfile(ctx context.Context, userID uuid.UUID) (*domain.User, error)
	ChangeNickname(ctx context.Context, userID uuid.UUID, nickname string) (*domain.User, error)
}

type nicknameRequest struct {
	Nickname string `json:"nickname"`
}

func (rt *Router) createGuest(w http.ResponseWriter, r *http.Request) {
	var req nicknameRequest
	if !rt.allow(w, rt.cfg.Limits.Guest, rt.clientIP(r)) || !readJSON(w, r, &req) {
		return
	}
	user, err := rt.auth.CreateGuest(r.Context(), req.Nickname)
	if err != nil {
		rt.fail(w, r, err)
		return
	}
	rt.signIn(w, r, http.StatusCreated, user)
}

func (rt *Router) register(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Nickname string `json:"nickname"`
	}
	if !rt.allow(w, rt.cfg.Limits.Register, rt.clientIP(r)) || !readJSON(w, r, &req) {
		return
	}
	session, err := rt.session(r) // без сессии регистрироваться тоже можно
	if err != nil && !errors.Is(err, apperrors.ErrUnauthorized) {
		rt.fail(w, r, err)
		return
	}
	reg, err := rt.auth.Register(r.Context(), usecases.RegisterInput{
		Email: req.Email, Password: req.Password, Nickname: req.Nickname,
		UserID: session.UserID, Previous: registrationID(r),
	})
	if err != nil {
		rt.fail(w, r, err)
		return
	}
	rt.setCookie(w, registrationCookie, reg.ID.String(), registrationCookiePath, registrationCookieTTL)
	dto.WriteJSON(w, http.StatusAccepted, map[string]string{"email": reg.Email})
}

func (rt *Router) resendCode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if !rt.allow(w, rt.cfg.Limits.Register, rt.clientIP(r)) || !readJSON(w, r, &req) {
		return
	}
	email, err := rt.auth.ResendCode(r.Context(), registrationID(r), req.Email)
	if err != nil {
		rt.fail(w, r, err)
		return
	}
	dto.WriteJSON(w, http.StatusAccepted, map[string]string{"email": email})
}

func (rt *Router) verifyEmail(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if !rt.allow(w, rt.cfg.Limits.Verify, rt.clientIP(r)) || !readJSON(w, r, &req) {
		return
	}
	user, err := rt.auth.VerifyEmail(r.Context(), registrationID(r), req.Email, req.Code)
	if err != nil {
		rt.fail(w, r, err)
		return
	}
	rt.setCookie(w, registrationCookie, "", registrationCookiePath, -time.Second)
	rt.signIn(w, r, http.StatusOK, user)
}

func (rt *Router) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	ip := rt.clientIP(r)
	if !rt.allow(w, rt.cfg.Limits.Login, ip) {
		rt.loginFailures.add()
		return
	}
	if !readJSON(w, r, &req) {
		return
	}
	if !rt.allow(w, rt.cfg.Limits.LoginEmail, emailKey(req.Email)+" "+ip) {
		rt.loginFailures.add()
		return
	}
	user, err := rt.auth.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		if errors.Is(err, apperrors.ErrInvalidCredentials) {
			rt.loginFailures.add()
		}
		rt.fail(w, r, err)
		return
	}
	rt.signIn(w, r, http.StatusOK, user)
}

// logout отзывает сессию на сервере и закрывает её WebSocket: игра при этом
// идёт дальше, как при обычном обрыве связи. Если отозвать не удалось, cookie
// остаётся, чтобы выход можно было повторить.
func (rt *Router) logout(w http.ResponseWriter, r *http.Request) {
	// Клиент мог уйти со страницы, отзыв всё равно надо довести до конца.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), logoutTimeout)
	defer cancel()
	session, err := rt.session(r.WithContext(ctx))
	if err == nil {
		err = rt.sessions.Revoke(ctx, session)
	}
	if err != nil && !errors.Is(err, apperrors.ErrUnauthorized) {
		rt.fail(w, r, err)
		return
	}
	rt.ws.CloseSession(session.ID)
	rt.setCookie(w, sessionCookie, "", "/", -time.Second)
	w.WriteHeader(http.StatusNoContent)
}

func (rt *Router) getProfile(w http.ResponseWriter, r *http.Request, session usecases.Session) {
	user, err := rt.auth.GetProfile(r.Context(), session.UserID)
	if err != nil {
		rt.fail(w, r, err)
		return
	}
	token, err := rt.sessions.Renew(session)
	if err != nil {
		rt.fail(w, r, err)
		return
	}
	if token != "" {
		rt.setCookie(w, sessionCookie, token, "/", rt.cfg.SessionTTL)
	}
	writeUser(w, http.StatusOK, user)
}

func (rt *Router) updateProfile(w http.ResponseWriter, r *http.Request, session usecases.Session) {
	var req nicknameRequest
	if !rt.allow(w, rt.cfg.Limits.Profile, session.UserID.String()) || !readJSON(w, r, &req) {
		return
	}
	user, err := rt.auth.ChangeNickname(r.Context(), session.UserID, req.Nickname)
	if err != nil {
		rt.fail(w, r, err)
		return
	}
	rt.games.Rename(user.ID, user.Nickname)
	writeUser(w, http.StatusOK, user)
}

func (rt *Router) signIn(w http.ResponseWriter, r *http.Request, status int, user *domain.User) {
	token, err := rt.sessions.Start(user)
	if err != nil {
		rt.fail(w, r, err)
		return
	}
	rt.setCookie(w, sessionCookie, token, "/", rt.cfg.SessionTTL)
	writeUser(w, status, user)
}

func writeUser(w http.ResponseWriter, status int, user *domain.User) {
	dto.WriteJSON(w, status, map[string]dto.User{"user": dto.FromUser(*user)})
}

func (rt *Router) setCookie(w http.ResponseWriter, name, value, path string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: path, MaxAge: int(ttl.Seconds()),
		HttpOnly: true, Secure: rt.cfg.SecureCookies, SameSite: http.SameSiteLaxMode,
	})
}

// session возвращает вход из cookie или ErrUnauthorized.
func (rt *Router) session(r *http.Request) (usecases.Session, error) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return usecases.Session{}, apperrors.ErrUnauthorized
	}
	return rt.sessions.Authenticate(r.Context(), cookie.Value)
}

func registrationID(r *http.Request) uuid.UUID {
	cookie, err := r.Cookie(registrationCookie)
	if err != nil {
		return uuid.Nil
	}
	return uuid.FromStringOrNil(cookie.Value)
}

func emailKey(email string) string { return strings.ToLower(strings.TrimSpace(email)) }
