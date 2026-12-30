package game

import (
	"crypto/rand"
	"strings"
	"time"

	"github.com/gofrs/uuid"
)

const (
	inviteTTL = 30 * time.Minute
	// Сколько приглашение ждёт создателя после обрыва: он ушёл в мессенджер
	// отправить ссылку, и телефон заморозил вкладку.
	inviteGrace = 15 * time.Minute
	// 12 знаков base32 это 60 бит: подобрать нельзя даже без лимита попыток.
	inviteCodeLength = 12
)

// invite это приглашение сыграть. Пока оно есть, создатель не ищет соперника
// и не играет: любое такое действие сначала убирает приглашение.
type invite struct {
	code     string
	owner    uuid.UUID
	nickname string
	expires  time.Time
	away     time.Time // до какого времени ждём создателя; ноль, если он на связи
	timer    *time.Timer
	match    *match // создаваемая сейчас игра
}

// deadline возвращает время, когда приглашение перестанет действовать.
func (inv *invite) deadline() time.Time {
	if !inv.away.IsZero() && inv.away.Before(inv.expires) {
		return inv.away
	}
	return inv.expires
}

func (inv *invite) alive() bool { return time.Now().Before(inv.deadline()) }

func (inv *invite) view() Invite {
	return Invite{Code: inv.code, ExpiresIn: max(0, time.Until(inv.expires))}
}

// InviteInfo это то, что можно узнать о приглашении, зная код.
type InviteInfo struct {
	Nickname string
	Online   bool
}

// LookupInvite перед ответом проверяет, что создатель отзывается, поэтому
// может занять до probeTimeout.
func (e *Engine) LookupInvite(code string) (InviteInfo, bool) {
	e.mu.Lock()
	inv := e.findInvite(code)
	e.mu.Unlock()
	if inv == nil {
		return InviteInfo{}, false
	}
	e.dropFrozen(inv.owner)

	e.mu.Lock()
	defer e.mu.Unlock()
	inv = e.findInvite(code)
	if inv == nil {
		return InviteInfo{}, false
	}
	return InviteInfo{Nickname: inv.nickname, Online: inv.away.IsZero()}, true
}

// Rename обновляет ник для приглашения и будущих игр. Идущую игру не меняет.
func (e *Engine) Rename(userID uuid.UUID, nickname string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if p := e.players[userID]; p != nil {
		p.user.Nickname = nickname
	}
	if inv := e.inviteOf[userID]; inv != nil {
		inv.nickname = nickname
	}
}

func (s *Session) CreateInvite() {
	e := s.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	p := s.player()
	if p == nil || e.closed {
		return
	}
	if p.match != nil && !p.searching {
		s.fail(CodeAlreadyInGame, "Вы уже в игре")
		return
	}
	if p.searching {
		e.stopSearch(p)
		s.conn.Send(SearchCancelled{})
	}
	inv := e.inviteOf[s.userID]
	if inv == nil || !inv.alive() {
		e.dropInvite(inv)
		inv = &invite{
			code:     strings.ToLower(rand.Text()[:inviteCodeLength]),
			owner:    s.userID,
			nickname: p.user.Nickname,
			expires:  time.Now().Add(inviteTTL),
		}
		e.invites[inv.code] = inv
		e.inviteOf[inv.owner] = inv
		e.armInvite(inv)
	}
	s.conn.Send(InviteCreated{Invite: inv.view()})
}

func (s *Session) CancelInvite() {
	e := s.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	p := s.player()
	if p == nil {
		return
	}
	inv := e.inviteOf[s.userID]
	if inv == nil && p.match != nil && !p.searching {
		s.fail(CodeAlreadyInGame, "Игра уже началась")
		return
	}
	if inv != nil && inv.match != nil { // друг как раз входит
		friend := inv.match.opponentOf(inv.owner)
		e.abortInviteMatch(inv.match)
		e.send(friend, Error{Code: CodeInviteNotFound, Message: "Приглашение отменили"})
	}
	e.dropInvite(inv)
	s.conn.Send(InviteCancelled{Reason: InviteWithdrawn})
}

func (s *Session) JoinInvite(code string) {
	e := s.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	p := s.player()
	if p == nil || e.closed {
		return
	}
	if p.match != nil && !p.searching {
		s.fail(CodeAlreadyInGame, "Вы уже в игре")
		return
	}
	inv := e.findInvite(code)
	switch {
	case inv == nil:
		s.fail(CodeInviteNotFound, "Приглашение не найдено, истекло или уже использовано")
		return
	case inv.owner == s.userID:
		s.fail(CodeOwnInvite, "Это ваше приглашение, отправьте ссылку другу")
		return
	case inv.match != nil:
		s.fail(CodeInviteBusy, "По этому приглашению уже входит другой игрок")
		return
	case !inv.away.IsZero():
		s.fail(CodeInviteAway, "Пригласивший сейчас не на связи, попробуйте чуть позже")
		return
	}

	if p.searching {
		e.stopSearch(p)
		s.conn.Send(SearchCancelled{})
	}
	e.withdrawInvite(s.userID)
	m, err := e.newMatch(inv.owner, s.userID)
	if err != nil {
		s.fail(CodeNoGame, startFailMessage)
		return
	}
	m.invite, inv.match = inv, m
	e.tasks.Go(func() { e.start(m) })
}

// Ниже методы, которые вызываются только под мьютексом.

func (e *Engine) findInvite(code string) *invite {
	inv := e.invites[strings.ToLower(strings.TrimSpace(code))]
	if inv == nil || !inv.alive() {
		return nil
	}
	return inv
}

// armInvite заводит таймер на срок приглашения, заменяя прежний.
func (e *Engine) armInvite(inv *invite) {
	if inv.timer != nil {
		inv.timer.Stop()
	}
	inv.timer = time.AfterFunc(time.Until(inv.deadline()), func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		// Если по нему создаётся игра, таймер заведёт заново abortInviteMatch.
		if inv.match == nil {
			e.expireInvite(inv)
		}
	})
}

// expireInvite убирает приглашение, если его срок вышел.
func (e *Engine) expireInvite(inv *invite) {
	if e.invites[inv.code] == inv && !inv.alive() {
		e.dropInvite(inv)
		e.send(inv.owner, InviteCancelled{Reason: InviteExpired})
	}
}

// withdrawInvite отменяет приглашение игрока, занявшегося другим делом.
func (e *Engine) withdrawInvite(userID uuid.UUID) {
	if inv := e.inviteOf[userID]; inv != nil {
		e.dropInvite(inv)
		e.send(userID, InviteCancelled{Reason: InviteWithdrawn})
	}
}

func (e *Engine) dropInvite(inv *invite) {
	if inv == nil {
		return
	}
	inv.timer.Stop()
	delete(e.invites, inv.code)
	delete(e.inviteOf, inv.owner)
}

// abortInviteMatch прекращает создание игры и освобождает обоих игроков.
// Приглашение остаётся, что с ним делать, решает вызывающий.
func (e *Engine) abortInviteMatch(m *match) {
	m.phase = phaseAborted
	m.invite.match = nil
	if e.invites[m.invite.code] == m.invite {
		e.armInvite(m.invite) // срок мог выйти, пока создавалась игра
	}
	for _, s := range m.seats {
		e.players[s.id].match = nil
	}
}
