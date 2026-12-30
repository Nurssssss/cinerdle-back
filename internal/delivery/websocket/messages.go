package websocket

import (
	"cinerdle-back/internal/delivery/dto"
	"cinerdle-back/internal/domain"
	"cinerdle-back/internal/usecases/game"
	"encoding/json"
	"fmt"

	"github.com/gofrs/uuid"
)

type clientMessage struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

type serverMessage struct {
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

type playerJSON struct {
	ID         string `json:"id"`
	Nickname   string `json:"nickname"`
	Rating     int    `json:"rating"`
	HintsLeft  int    `json:"hints_left"`
	TimeLeft   int    `json:"time_left"`
	SkipsLeft  int    `json:"skips_left"`
	BlocksLeft int    `json:"blocks_left"`
	Connected  bool   `json:"connected"`
}

type chainItemJSON struct {
	Movie    dto.Movie  `json:"movie"`
	PlayerID *string    `json:"player_id"`
	Links    []linkJSON `json:"links"`
}

type linkJSON struct {
	dto.Person
	Uses int `json:"uses"`
}

type gameJSON struct {
	SessionID         string          `json:"session_id"`
	Players           [2]playerJSON   `json:"players"`
	CurrentTurnUserID string          `json:"current_turn_user_id"`
	StartsInMS        int64           `json:"starts_in_ms"`
	TurnRemainingMS   int64           `json:"turn_remaining_ms"`
	TurnDurationMS    int64           `json:"turn_duration_ms"`
	LinkLimit         int             `json:"link_limit"`
	Chain             []chainItemJSON `json:"chain"`
	MoveChecking      bool            `json:"move_checking"`
	Blocked           *dto.Person     `json:"blocked"`
	BlockRemainingMS  int64           `json:"block_remaining_ms"`
	PageWarningsLeft  int             `json:"page_warnings_left"`
	PageReturnInMS    *int64          `json:"page_return_in_ms"`
	Hint              *hintJSON       `json:"hint"`
}

type hintJSON struct {
	MovieID int          `json:"movie_id"`
	Persons []dto.Person `json:"persons"`
}

type resultJSON struct {
	WinnerID *string          `json:"winner_id"`
	Reason   domain.EndReason `json:"reason"`
	Game     gameJSON         `json:"game"`
	Ratings  []ratingJSON     `json:"ratings"` // null, если рейтинг не менялся
}

type ratingJSON struct {
	PlayerID string `json:"player_id"`
	Before   int    `json:"before"`
	After    int    `json:"after"`
}

type inviteJSON struct {
	Code        string `json:"code"`
	ExpiresInMS int64  `json:"expires_in_ms"`
}

func toInvite(i game.Invite) inviteJSON { return inviteJSON{i.Code, i.ExpiresIn.Milliseconds()} }

func toResult(e game.GameEnded) resultJSON {
	r := resultJSON{WinnerID: optionalID(e.WinnerID), Reason: e.Reason, Game: toGame(e.Game)}
	for _, c := range e.Ratings {
		r.Ratings = append(r.Ratings, ratingJSON{c.UserID.String(), c.Before, c.After})
	}
	return r
}

func toGame(s game.Snapshot) gameJSON {
	g := gameJSON{
		SessionID:         s.SessionID.String(),
		CurrentTurnUserID: s.CurrentTurn.String(),
		StartsInMS:        s.StartsIn.Milliseconds(),
		TurnRemainingMS:   s.TurnRemaining.Milliseconds(),
		TurnDurationMS:    s.TurnDuration.Milliseconds(),
		LinkLimit:         game.MaxLinkUses,
		MoveChecking:      s.MoveChecking,
		BlockRemainingMS:  s.BlockRemaining.Milliseconds(),
		PageWarningsLeft:  s.PageWarningsLeft,
		Chain:             make([]chainItemJSON, len(s.Chain)),
	}
	for i, p := range s.Players {
		g.Players[i] = playerJSON{
			ID: p.ID.String(), Nickname: p.Nickname, Rating: p.Rating, HintsLeft: p.HintsLeft, TimeLeft: p.TimeLeft,
			SkipsLeft: p.SkipsLeft, BlocksLeft: p.BlocksLeft, Connected: p.Connected,
		}
	}
	for i, item := range s.Chain {
		g.Chain[i] = chainItemJSON{dto.FromMovie(item.Movie), optionalID(item.PlayerID), toLinks(item.Links)}
	}
	if s.Blocked != nil {
		blocked := dto.FromPerson(*s.Blocked)
		g.Blocked = &blocked
	}
	if s.PageReturnIn != nil {
		left := s.PageReturnIn.Milliseconds()
		g.PageReturnInMS = &left
	}
	if s.Hint != nil {
		g.Hint = &hintJSON{s.Hint.MovieID, dto.FromPersons(s.Hint.Persons)}
	}
	return g
}

func toLinks(links []game.Link) []linkJSON {
	out := make([]linkJSON, len(links))
	for i, l := range links {
		out[i] = linkJSON{dto.FromPerson(l.Person), l.Uses}
	}
	return out
}

func optionalID(id uuid.NullUUID) *string {
	if !id.Valid {
		return nil
	}
	s := id.UUID.String()
	return &s
}

// resultID возвращает id игры, если событие несёт её итог, иначе uuid.Nil.
func resultID(event game.Event) uuid.UUID {
	switch e := event.(type) {
	case game.GameEnded:
		return e.Game.SessionID
	case game.Hello:
		if e.LastResult != nil {
			return e.LastResult.Game.SessionID
		}
	}
	return uuid.Nil
}

func encode(event game.Event) ([]byte, error) {
	type object = map[string]any
	var msg serverMessage
	switch e := event.(type) {
	case game.Hello:
		payload := object{"user": dto.FromUser(e.User), "searching": e.Searching, "game": nil, "last_result": nil, "invite": nil}
		if e.Game != nil {
			payload["game"] = toGame(*e.Game)
		}
		if e.LastResult != nil {
			payload["last_result"] = toResult(*e.LastResult)
		}
		if e.Invite != nil {
			payload["invite"] = toInvite(*e.Invite)
		}
		msg = serverMessage{"hello", payload}
	case game.SearchStarted:
		msg = serverMessage{"search_started", object{}}
	case game.SearchCancelled:
		msg = serverMessage{"search_cancelled", object{}}
	case game.InviteCreated:
		msg = serverMessage{"invite_created", object{"invite": toInvite(e.Invite)}}
	case game.InviteCancelled:
		msg = serverMessage{"invite_cancelled", object{"reason": e.Reason}}
	case game.GameStarted:
		msg = serverMessage{"game_started", object{"game": toGame(e.Game)}}
	case game.TurnUpdate:
		msg = serverMessage{"turn_update", object{"game": toGame(e.Game), "event": e.Kind}}
	case game.MoveRejected:
		payload := object{"reason": e.Reason, "movie": nil, "message": e.Message}
		if e.Movie != nil {
			payload["movie"] = dto.FromMovie(*e.Movie)
		}
		msg = serverMessage{"move_rejected", payload}
	case game.HintRevealed:
		msg = serverMessage{"hint_revealed", object{
			"movie_id": e.MovieID, "persons": dto.FromPersons(e.Persons), "hints_left": e.HintsLeft,
		}}
	case game.PageWarning:
		msg = serverMessage{"page_warning", object{"warnings_left": e.WarningsLeft}}
	case game.PlayerStatus:
		msg = serverMessage{"player_status", object{"player_id": e.PlayerID.String(), "connected": e.Connected}}
	case game.GameEnded:
		msg = serverMessage{"game_ended", toResult(e)}
	case game.Error:
		msg = serverMessage{"error", object{"code": e.Code, "message": e.Message}}
	default:
		return nil, fmt.Errorf("неизвестное событие %T", event)
	}
	return json.Marshal(msg)
}
