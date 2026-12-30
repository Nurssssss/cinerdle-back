package http

import (
	"cinerdle-back/internal/delivery/dto"
	apperrors "cinerdle-back/pkg/errors"
	"net/http"
)

type inviteResponse struct {
	Nickname string `json:"nickname"`
	Online   bool   `json:"online"`
}

// lookupInvite показывает приглашение тому, кто ещё не вошёл.
func (rt *Router) lookupInvite(w http.ResponseWriter, r *http.Request) {
	if !rt.allow(w, rt.cfg.Limits.Invite, rt.clientIP(r)) {
		return
	}
	info, ok := rt.games.LookupInvite(r.PathValue("code"))
	if !ok {
		dto.WriteError(w, apperrors.ErrInviteNotFound)
		return
	}
	dto.WriteJSON(w, http.StatusOK, map[string]inviteResponse{"invite": {info.Nickname, info.Online}})
}
