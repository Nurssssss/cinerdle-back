package http

import (
	"cinerdle-back/internal/delivery/dto"
	"cinerdle-back/internal/domain"
	"context"
	"net/http"
)

type PasswordUseCase interface {
	Forgot(email string) (string, error)
	Reset(ctx context.Context, token, password string) (*domain.User, error)
}

func (rt *Router) forgotPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if !rt.allow(w, rt.cfg.Limits.Forgot, rt.clientIP(r)) || !readJSON(w, r, &req) {
		return
	}
	email, err := rt.passwords.Forgot(req.Email)
	if err != nil {
		rt.fail(w, r, err)
		return
	}
	dto.WriteJSON(w, http.StatusAccepted, map[string]string{"email": email})
}

func (rt *Router) resetPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !rt.allow(w, rt.cfg.Limits.Reset, rt.clientIP(r)) || !readJSON(w, r, &req) {
		return
	}
	user, err := rt.passwords.Reset(r.Context(), req.Token, req.Password)
	if err != nil {
		rt.fail(w, r, err)
		return
	}
	// Пароль уже сменён, новые подключения прежних входов отклоняет проверка сессии.
	rt.ws.CloseOutdated(user.ID, user.SessionVersion)
	rt.signIn(w, r, http.StatusOK, user)
}
