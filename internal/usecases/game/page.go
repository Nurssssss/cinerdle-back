package game

import (
	"cinerdle-back/internal/domain"
	"time"
)

// presence следит, что игрок не уходит со страницы во время партии: первый
// короткий уход прощается, долгий или второй означает поражение. Признак
// присылает сам браузер, поэтому подделанный клиент так не поймать.
type presence struct {
	seen     bool // игрока уже видели на странице; до этого уйти с неё нельзя
	warned   bool
	returnBy time.Time // до какого времени надо вернуться; ноль, если не уходил
	timer    *time.Timer
}

func (p *presence) away() bool { return !p.returnBy.IsZero() }

func (p *presence) stop() {
	if p.timer != nil {
		p.timer.Stop()
	}
}

// PageState принимает от клиента, видна ли страница игры. Обрыв связи отсчёт
// не останавливает: телефон замораживает вкладку сразу после ухода.
func (s *Session) PageState(visible bool, receivedAt time.Time) {
	e := s.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	p := s.player()
	if p == nil || p.match == nil || p.match.phase != phaseActive {
		return
	}
	m := p.match
	index := m.seatOf(s.userID)
	page := &m.seats[index].page
	switch {
	case visible && !page.away():
		page.seen = true
	case visible && receivedAt.Before(page.returnBy):
		page.stop()
		page.returnBy = time.Time{}
		page.warned = true
		s.conn.Send(PageWarning{WarningsLeft: 0})
	case visible: // вернулся поздно, таймер ещё не успел сработать
		e.finish(m, 1-index, domain.EndLeftPage)
	case !page.seen || page.away():
	case page.warned:
		e.finish(m, 1-index, domain.EndLeftPage)
	default:
		returnBy := receivedAt.Add(e.pageReturn)
		page.returnBy = returnBy
		page.timer = time.AfterFunc(time.Until(returnBy)+timerGrace, func() {
			e.mu.Lock()
			defer e.mu.Unlock()
			if page.returnBy.Equal(returnBy) { // не вернулся; finish проверит, что партия идёт
				e.finish(m, 1-index, domain.EndLeftPage)
			}
		})
	}
}
