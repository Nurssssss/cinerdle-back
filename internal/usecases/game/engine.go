// Package game содержит матчмейкинг и правила игры. Всё состояние живёт в
// памяти одного процесса под одним мьютексом Engine.mu. Под ним нельзя
// обращаться к базе и сети: такие действия вынесены в отдельные горутины.
package game

import (
	"cinerdle-back/internal/domain"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gofrs/uuid"
)

const (
	skipsPerGame  = 1
	hintsPerGame  = 2
	timesPerGame  = 1
	blocksPerGame = 1

	extraTime   = 15 * time.Second // прибавка к ходу
	blockWindow = 10 * time.Second // сколько от начала хода соперника можно поставить блок

	// Таймер срабатывает чуть позже дедлайна, чтобы ход, полученный в последний
	// момент, успел дойти до проверки. Сам дедлайн от этого не сдвигается.
	timerGrace = 50 * time.Millisecond

	// Свёрнутый на телефоне браузер выглядит подключённым, пока не пропустит
	// обычный ping. Перед игрой ждать так долго нельзя, поэтому проверяем сразу.
	probeTimeout = 3 * time.Second
	startTimeout = 10 * time.Second
	checkTimeout = 25 * time.Second // с запасом на повторы внутри Movies

	// После неудачного старта find_match недолго получает тот же отказ. Клиент
	// повторяет его из очереди как проверку связи, и запоздавший повтор не
	// должен вернуть в очередь игрока, который уже видит главный экран.
	startFailCooldown = 3 * time.Second

	persistTimeout  = 5 * time.Second
	persistWindow   = 5 * time.Minute // сколько пытаемся записать итог
	persistMinPause = 200 * time.Millisecond
	persistMaxPause = 10 * time.Second
	shutdownPause   = 500 * time.Millisecond // пауза между попытками при остановке
	announceAfter   = time.Second            // дольше игроки записи не ждут

	maxHintActors    = 15
	lastResultTTL    = 10 * time.Minute
	maxInvalidMoves  = 500 // больше неверных ходов за игру в базу не пишем
	startFailMessage = "Не удалось начать игру, попробуйте ещё раз через минуту"
)

type Movies interface {
	// GetRandomMovie выбирает стартовый фильм с непустым составом.
	GetRandomMovie(ctx context.Context) (*domain.MovieDetails, error)
	// GetMovie возвращает domain.ErrMovieNotFound, если такого фильма нет.
	// domain.ErrMovieUncheckable: источник жив, но этот фильм получить нельзя.
	// Любая другая ошибка означает сбой источника или базы.
	GetMovie(ctx context.Context, id int) (*domain.MovieDetails, error)
}

type Store interface {
	// CreateSession возвращает рейтинги первого и второго игрока на начало игры.
	CreateSession(ctx context.Context, session *domain.GameSession) (first, second int, err error)
	// FinishSession должен быть безопасен при повторном вызове.
	FinishSession(ctx context.Context, result domain.GameResult) error
}

type CloseReason int

const (
	CloseReplaced CloseReason = iota // вход с другой вкладки
	CloseShutdown
	CloseUnresponsive // не ответил на проверку связи
)

// Conn это соединение игрока. Методы вызываются под мьютексом и не должны ждать.
type Conn interface {
	Send(Event)
	Close(CloseReason) // после отправки уже принятых событий
	// Probe просит клиента отозваться. Канал закроется, когда от него придёт
	// хоть что-то; если клиента нет, не закроется никогда.
	Probe() <-chan struct{}
}

type Engine struct {
	movies       Movies
	store        Store
	turnDuration time.Duration
	pageReturn   time.Duration // за сколько надо вернуться на страницу
	countdown    time.Duration // отсчёт перед первым ходом

	mu      sync.Mutex
	closed  bool
	players map[uuid.UUID]*player // подключён, ищет или играет
	queue   []uuid.UUID
	results map[uuid.UUID]missedResult // итоги, доставка которых не подтверждена
	tasks   sync.WaitGroup
	// saving: итог прошлой игры этих игроков ещё пишется в базу. Канал закроется, когда допишется.
	saving map[uuid.UUID]<-chan struct{}

	invites  map[string]*invite    // по коду
	inviteOf map[uuid.UUID]*invite // по создателю

	stopping chan struct{}      // закрывается в начале Shutdown
	life     context.Context    // отменяется, когда Shutdown перестал ждать
	abandon  context.CancelFunc // отменяет life
}

// MaxLinkUses это сколько раз за партию фильмы может связать один и тот же человек.
const MaxLinkUses = 4

type missedResult struct {
	result GameEnded
	at     time.Time
}

type player struct {
	user      domain.User
	conn      Conn // nil, если отключён
	searching bool // в очереди или игра ещё создаётся
	match     *match

	startFailedAt time.Time
}

type phase int

const (
	phaseStarting  phase = iota // пара найдена, выбирается фильм
	phaseActive                 // идёт игра
	phaseFinishing              // исход решён, записывается в базу
	phaseAborted                // не началась
)

type seat struct {
	id       uuid.UUID
	nickname string
	rating   int // на начало партии
	hints    int
	times    int
	skips    int
	blocks   int
	hinted   int // фильм, к которому взята последняя подсказка
	page     presence
}

type match struct {
	id        uuid.UUID
	phase     phase
	seats     [2]seat
	turn      int       // индекс в seats
	turnSeq   int       // растёт с каждым ходом и продлением, отличает устаревшие таймеры и проверки
	startsAt  time.Time // до этого идёт отсчёт перед началом, ходить нельзя
	turnStart time.Time
	deadline  time.Time
	timer     *time.Timer
	blocked   *domain.Person // кого нельзя назвать связью в этом ходе
	blockedAt time.Time      // когда получен блок
	checking  bool           // фильм текущего игрока проверяется
	invite    *invite        // приглашение, по которому создаётся игра

	current *domain.MovieDetails
	chain   []ChainItem // только дополняется, поэтому снимки делят один массив
	used    map[int]bool
	links   map[int]int // сколько раз человек уже связывал фильмы
	moves   []domain.GameMove
	invalid int
}

// NewEngine создаёт движок. startCountdown это время приготовиться перед первым ходом.
func NewEngine(movies Movies, store Store, turnDuration, pageReturn, startCountdown time.Duration) *Engine {
	life, abandon := context.WithCancel(context.Background())
	return &Engine{
		stopping:     make(chan struct{}),
		life:         life,
		abandon:      abandon,
		movies:       movies,
		store:        store,
		turnDuration: turnDuration,
		pageReturn:   pageReturn,
		countdown:    startCountdown,
		players:      map[uuid.UUID]*player{},
		results:      map[uuid.UUID]missedResult{},
		saving:       map[uuid.UUID]<-chan struct{}{},
		invites:      map[string]*invite{},
		inviteOf:     map[uuid.UUID]*invite{},
	}
}

// Session это команды одного соединения. После вытеснения или отключения
// они ничего не делают.
type Session struct {
	engine *Engine
	userID uuid.UUID
	conn   Conn
}

// Connect регистрирует соединение, вытесняя прежнее, и отправляет Hello.
func (e *Engine) Connect(user domain.User, conn Conn) *Session {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := &Session{engine: e, userID: user.ID, conn: conn}
	if e.closed {
		conn.Close(CloseShutdown)
		return s
	}
	p := e.players[user.ID]
	if p == nil {
		p = &player{}
		e.players[user.ID] = p
	}
	wasConnected := p.conn != nil
	if wasConnected {
		p.conn.Close(CloseReplaced)
	}
	p.user, p.conn = user, conn

	hello := Hello{User: user, Searching: p.searching}
	if m := p.match; m != nil && m.phase != phaseStarting {
		snapshot := e.snapshot(m, user.ID)
		hello.Game = &snapshot
		if !wasConnected {
			e.send(m.opponentOf(user.ID), PlayerStatus{PlayerID: user.ID, Connected: true})
		}
	}
	if missed, ok := e.results[user.ID]; ok {
		if time.Since(missed.at) < lastResultTTL {
			hello.LastResult = &missed.result
		} else {
			delete(e.results, user.ID)
		}
	}
	if inv := e.inviteOf[user.ID]; inv != nil && inv.alive() {
		if !inv.away.IsZero() {
			inv.away = time.Time{}
			e.armInvite(inv)
		}
		view := inv.view()
		hello.Invite = &view
	}
	conn.Send(hello)
	return s
}

// Disconnect вызывается, когда соединение закрылось.
func (s *Session) Disconnect() {
	e := s.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	if p := s.player(); p != nil {
		e.disconnect(p)
	}
}

// disconnect отмечает, что игрок без связи. Вызывается под мьютексом.
func (e *Engine) disconnect(p *player) {
	userID := p.user.ID
	p.conn = nil
	if p.searching {
		e.stopSearch(p)
	}
	if inv := e.inviteOf[userID]; inv != nil {
		inv.away = time.Now().Add(inviteGrace)
		e.armInvite(inv)
	}
	if m := p.match; m != nil && m.phase == phaseStarting { // игра по приглашению
		opponent := m.opponentOf(userID)
		e.abortInviteMatch(m)
		if m.invite.owner == userID {
			e.send(opponent, Error{Code: CodeInviteAway, Message: "Пригласивший пропал со связи, попробуйте чуть позже"})
		}
	}
	if p.match == nil {
		delete(e.players, userID)
		return
	}
	e.send(p.match.opponentOf(userID), PlayerStatus{PlayerID: userID, Connected: false})
}

func (s *Session) FindMatch() {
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
	if time.Since(p.startFailedAt) < startFailCooldown {
		s.conn.Send(SearchCancelled{})
		s.fail(CodeNoGame, startFailMessage)
		return
	}
	e.withdrawInvite(s.userID)
	s.conn.Send(SearchStarted{})
	if p.searching {
		return
	}
	p.searching = true
	e.queue = append(e.queue, s.userID)
	e.pairUp()
}

func (s *Session) CancelSearch() {
	e := s.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	p := s.player()
	if p == nil {
		return
	}
	if p.match != nil && !p.searching {
		s.fail(CodeAlreadyInGame, "Игра уже началась")
		return
	}
	if p.searching {
		e.stopSearch(p)
	}
	s.conn.Send(SearchCancelled{})
}

// MakeMove принимает фильм. receivedAt это время получения сообщения:
// именно оно решает, успел ли игрок.
func (s *Session) MakeMove(movieID int, receivedAt time.Time) {
	e := s.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	m := s.myTurn(receivedAt)
	if m == nil {
		return
	}
	if m.used[movieID] {
		var movie *domain.Movie
		for i := range m.chain {
			if m.chain[i].Movie.ID == movieID {
				movie = &m.chain[i].Movie
			}
		}
		e.reject(m, movieID, RejectAlreadyUsed, movie, "Этот фильм уже был в игре")
		return
	}
	if e.closed {
		return
	}
	m.checking = true
	seq := m.turnSeq
	blocked := m.blocked
	if receivedAt.Before(m.blockedAt) {
		blocked = nil // ход получен раньше блока, хотя обработан позже
	}
	e.tasks.Go(func() { e.checkMove(m, seq, movieID, blocked) })
}

// checkMove выполняется без мьютекса, пока не готов ответ базы или TMDb.
func (e *Engine) checkMove(m *match, seq, movieID int, blocked *domain.Person) {
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	next, err := e.movies.GetMovie(ctx, movieID)

	e.mu.Lock()
	defer e.mu.Unlock()
	if m.phase != phaseActive || m.turnSeq != seq {
		return // игра закончилась, пока шла проверка
	}
	m.checking = false
	switch {
	case errors.Is(err, domain.ErrMovieNotFound):
		e.reject(m, movieID, RejectNotFound, nil, "Такой фильм не найден")
	case err != nil:
		slog.Error("проверка хода не удалась", "session_id", m.id, "movie_id", movieID, "error", err)
		// Ход принят вовремя, а проверить его не смогли мы: наказывать некого.
		// Сломанный отдельный фильм сюда не относится, его можно назвать нарочно.
		switch {
		case errors.Is(err, domain.ErrMovieUncheckable):
			e.reject(m, movieID, RejectCheckFailed, nil, "Этот фильм проверить не получается, назовите другой")
		case time.Now().Before(m.deadline):
			e.notifyRejected(m, movieID, RejectCheckFailed, nil, "Не удалось проверить фильм, попробуйте ещё раз")
		default:
			e.notifyRejected(m, movieID, RejectCheckFailed, nil, "Не удалось проверить фильм, игра отменена")
			e.finish(m, -1, domain.EndCancelled)
		}
	default:
		shared := domain.Links(m.current, next, m.lastLink())
		if len(shared) == 0 {
			e.reject(m, movieID, RejectNotConnected, &next.Movie, "Фильм не связан с предыдущим")
			return
		}
		if blocked != nil && slices.ContainsFunc(shared, func(p domain.Person) bool { return p.ID == blocked.ID }) {
			e.reject(m, movieID, RejectBlocked, &next.Movie, fmt.Sprintf(
				"%s: соперник закрыл этого человека до конца хода. Фильм, где он есть, не подойдёт.", blocked.Name))
			return
		}
		// Ход засчитывается всем общим людям, поэтому хватает одного исчерпанного.
		if out := m.usedUp(shared); len(out) > 0 {
			e.reject(m, movieID, RejectLinksUsedUp, &next.Movie, usedUpMessage(out, m.current.Title))
			return
		}
		links := make([]Link, len(shared))
		for i, p := range shared {
			m.links[p.ID]++
			links[i] = Link{Person: p, Uses: m.links[p.ID]}
		}
		player := m.seats[m.turn].id
		m.record(domain.GameMove{UserID: player, MovieID: movieID, Type: domain.MoveGuess, IsValid: true})
		m.current = next
		m.used[movieID] = true
		m.chain = append(m.chain, ChainItem{
			Movie: next.Movie, PlayerID: uuid.NullUUID{UUID: player, Valid: true}, Links: links,
		})
		e.nextTurn(m, TurnMove)
	}
}

// reject сообщает об отказе. Если время уже вышло, это поражение.
func (e *Engine) reject(m *match, movieID int, reason RejectReason, movie *domain.Movie, message string) {
	e.notifyRejected(m, movieID, reason, movie, message)
	if !time.Now().Before(m.deadline) {
		e.finish(m, 1-m.turn, domain.EndTimeout)
	}
}

func (e *Engine) notifyRejected(m *match, movieID int, reason RejectReason, movie *domain.Movie, message string) {
	player := m.seats[m.turn].id
	if m.invalid++; m.invalid <= maxInvalidMoves {
		m.record(domain.GameMove{UserID: player, MovieID: movieID, Type: domain.MoveGuess})
	}
	e.send(player, MoveRejected{Reason: reason, Movie: movie, Message: message})
}

func (s *Session) SkipTurn(receivedAt time.Time) {
	e := s.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	m := s.myTurn(receivedAt)
	if m == nil {
		return
	}
	seat := &m.seats[m.turn]
	if seat.skips == 0 {
		s.fail(CodeNoSkips, "Пропусков больше нет")
		return
	}
	seat.skips--
	m.record(domain.GameMove{UserID: s.userID, Type: domain.MoveSkip})
	e.nextTurn(m, TurnSkip)
}

func (s *Session) RequestHint(receivedAt time.Time) {
	e := s.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	m := s.myTurn(receivedAt)
	if m == nil {
		return
	}
	seat := &m.seats[m.turn]
	if seat.hinted != m.current.ID { // повтор на том же фильме ничего не тратит
		if seat.hints == 0 {
			s.fail(CodeNoHints, "Подсказок больше нет")
			return
		}
		seat.hints--
		seat.hinted = m.current.ID
		m.record(domain.GameMove{UserID: s.userID, MovieID: m.current.ID, Type: domain.MoveHint})
	}
	s.conn.Send(HintRevealed{Hint: *m.hint(seat), HintsLeft: seat.hints})
}

// UseTime продлевает свой ход на extraTime.
func (s *Session) UseTime(receivedAt time.Time) {
	e := s.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	m := s.myTurn(receivedAt)
	if m == nil {
		return
	}
	seat := &m.seats[m.turn]
	if seat.times == 0 {
		s.fail(CodeNoTime, "Дополнительного времени больше нет")
		return
	}
	seat.times--
	m.record(domain.GameMove{UserID: s.userID, Type: domain.MoveTime})
	e.armTimer(m, m.deadline.Add(extraTime))
	e.broadcastTurn(m, TurnTime)
}

// UseBlock закрывает сопернику на его ход главного из неисчерпанных людей последней связи.
func (s *Session) UseBlock(receivedAt time.Time) {
	e := s.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	p := s.player()
	if p == nil {
		return
	}
	m := p.match
	if m == nil || m.phase != phaseActive {
		s.fail(CodeNoGame, "Вы сейчас не в игре")
		return
	}
	seat := &m.seats[m.seatOf(s.userID)]
	switch {
	case receivedAt.Before(m.startsAt):
		s.fail(CodeBadMessage, "Игра ещё не началась")
	case m.seats[m.turn].id == s.userID:
		s.fail(CodeBlockUnavailable, "Блок ставят в ход соперника")
	case m.checking:
		s.fail(CodeBadMessage, "Соперник уже назвал фильм")
	case seat.blocks == 0:
		s.fail(CodeNoBlocks, "Блоков больше нет")
	case m.blockTarget() == nil:
		s.fail(CodeBlockUnavailable, "Закрывать некого: последнюю пару фильмов не связал никто, кого ещё можно использовать")
	case !receivedAt.Before(m.turnStart.Add(blockWindow)):
		s.fail(CodeBlockUnavailable, "Блок можно поставить только в начале хода соперника")
	default:
		seat.blocks--
		m.blocked = m.blockTarget()
		m.blockedAt = receivedAt
		m.record(domain.GameMove{UserID: s.userID, MovieID: m.current.ID, Type: domain.MoveBlock})
		e.broadcastTurn(m, TurnBlock)
	}
}

// LeaveGame это сдача: побеждает соперник.
func (s *Session) LeaveGame() {
	e := s.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	p := s.player()
	if p == nil {
		return
	}
	if p.match == nil || p.match.phase != phaseActive {
		s.fail(CodeNoGame, "Вы сейчас не в игре")
		return
	}
	e.finish(p.match, p.match.seatOf(p.match.opponentOf(s.userID)), domain.EndSurrender)
}

// ResultDelivered подтверждает, что итог этой игры дошёл до клиента.
// До этого, но не дольше lastResultTTL, итог повторяется в Hello.
func (s *Session) ResultDelivered(sessionID uuid.UUID) {
	e := s.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	if missed, ok := e.results[s.userID]; ok && missed.result.Game.SessionID == sessionID {
		delete(e.results, s.userID)
	}
}

// Shutdown отменяет все игры, дожидается записи в базу и закрывает соединения.
// Если ctx истёк раньше, незаписанные итоги теряются и возвращается ошибка.
func (e *Engine) Shutdown(ctx context.Context) error {
	defer e.abandon()
	e.mu.Lock()
	if !e.closed {
		e.closed = true
		close(e.stopping)
	}
	e.queue = nil
	for _, inv := range e.invites {
		e.dropInvite(inv)
	}
	for _, p := range e.players {
		if p.match != nil && p.match.phase == phaseActive {
			e.finish(p.match, -1, domain.EndCancelled)
		}
	}
	e.mu.Unlock()

	done := make(chan struct{})
	go func() {
		e.tasks.Wait()
		close(done)
	}()
	var err error
	select {
	case <-done:
	case <-ctx.Done():
		err = ctx.Err()
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range e.players {
		if p.conn != nil {
			p.conn.Close(CloseShutdown)
		}
	}
	return err
}

// Ниже методы, которые вызываются только под мьютексом (кроме start и persist).

// player возвращает игрока, если это соединение всё ещё его текущее.
func (s *Session) player() *player {
	if p := s.engine.players[s.userID]; p != nil && p.conn == s.conn {
		return p
	}
	return nil
}

func (s *Session) fail(code ErrorCode, message string) {
	s.conn.Send(Error{Code: code, Message: message})
}

// myTurn возвращает игру, если игрок сейчас вправе действовать, иначе отвечает ошибкой.
func (s *Session) myTurn(receivedAt time.Time) *match {
	p := s.player()
	if p == nil {
		return nil
	}
	m := p.match
	switch {
	case m == nil || m.phase != phaseActive:
		s.fail(CodeNoGame, "Вы сейчас не в игре")
	case m.seats[m.turn].id != s.userID:
		s.fail(CodeNotYourTurn, "Сейчас ход соперника")
	case receivedAt.Before(m.startsAt):
		s.fail(CodeBadMessage, "Игра ещё не началась")
	case m.checking:
		s.fail(CodeBadMessage, "Предыдущий ход ещё проверяется")
	case !receivedAt.Before(m.deadline):
		s.engine.finish(m, 1-m.turn, domain.EndTimeout)
	default:
		return m
	}
	return nil
}

func (e *Engine) send(userID uuid.UUID, event Event) {
	if p := e.players[userID]; p != nil && p.conn != nil {
		p.conn.Send(event)
	}
}

// broadcast отправляет каждому игроку событие с его собственным снимком игры:
// подсказка соперника в него не попадает.
func (e *Engine) broadcast(m *match, event func(Snapshot) Event) {
	for _, s := range m.seats {
		e.send(s.id, event(e.snapshot(m, s.id)))
	}
}

// pairUp составляет пары из очереди.
func (e *Engine) pairUp() {
	for len(e.queue) >= 2 && !e.closed {
		m, err := e.newMatch(e.queue[0], e.queue[1])
		if err != nil {
			return
		}
		e.queue = slices.Clone(e.queue[2:])
		e.tasks.Go(func() { e.start(m) })
	}
}

// newMatch занимает двух свободных игроков под новую игру.
func (e *Engine) newMatch(first, second uuid.UUID) (*match, error) {
	id, err := uuid.NewV4()
	if err != nil {
		slog.Error("не создан id игры", "error", err)
		return nil, err
	}
	m := &match{id: id, turn: rand.IntN(2), used: map[int]bool{}, links: map[int]int{}}
	for i, userID := range []uuid.UUID{first, second} {
		p := e.players[userID]
		p.match = m
		m.seats[i] = seat{
			id: userID, nickname: p.user.Nickname,
			hints: hintsPerGame, times: timesPerGame, skips: skipsPerGame, blocks: blocksPerGame,
		}
	}
	return m, nil
}

// stopSearch убирает игрока из очереди. Если для него уже создаётся игра,
// соперник возвращается в начало очереди.
func (e *Engine) stopSearch(p *player) {
	p.searching = false
	e.queue = slices.DeleteFunc(e.queue, func(id uuid.UUID) bool { return id == p.user.ID })
	m := p.match
	if m == nil {
		return
	}
	m.phase = phaseAborted
	p.match = nil
	opponent := m.opponentOf(p.user.ID)
	e.players[opponent].match = nil
	e.queue = append([]uuid.UUID{opponent}, e.queue...)
	e.pairUp()
}

// dropFrozen проверяет, что игроки отзываются, и отключает тех, кто молчит
// дольше probeTimeout. Работает без мьютекса.
func (e *Engine) dropFrozen(userIDs ...uuid.UUID) {
	conns := make([]Conn, len(userIDs))
	answers := make([]<-chan struct{}, len(userIDs))
	e.mu.Lock()
	for i, id := range userIDs {
		if p := e.players[id]; p != nil && p.conn != nil {
			conns[i], answers[i] = p.conn, p.conn.Probe()
		}
	}
	e.mu.Unlock()

	timeout := time.NewTimer(probeTimeout)
	defer timeout.Stop()
	expired := false
	for i, id := range userIDs {
		if conns[i] == nil {
			continue
		}
		if !expired {
			select {
			case <-answers[i]:
				continue
			case <-e.stopping:
				return
			case <-timeout.C:
				expired = true
			}
		}
		select {
		case <-answers[i]:
			continue
		default:
		}
		e.mu.Lock()
		// За это время игрок мог открыть сайт заново: новое соединение живое.
		if p := e.players[id]; p != nil && p.conn == conns[i] {
			conns[i].Close(CloseUnresponsive)
			e.disconnect(p)
		}
		e.mu.Unlock()
	}
}

// start проверяет игроков, выбирает фильм и создаёт запись об игре. Работает
// без мьютекса.
func (e *Engine) start(m *match) {
	e.dropFrozen(m.seats[0].id, m.seats[1].id)
	e.mu.Lock()
	aborted := m.phase == phaseAborted
	e.mu.Unlock()
	if aborted {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), startTimeout)
	defer cancel()
	err := e.waitSaved(ctx, m)
	var movie *domain.MovieDetails
	if err == nil {
		movie, err = e.movies.GetRandomMovie(ctx)
	}
	created := false
	var ratings [2]int
	if err == nil {
		ratings[0], ratings[1], err = e.store.CreateSession(ctx, &domain.GameSession{
			ID: m.id, FirstPlayerID: m.seats[0].id, SecondPlayerID: m.seats[1].id,
			FirstTurnUserID: m.seats[m.turn].id, StartMovieID: movie.ID, StartedAt: time.Now(),
		})
		created = err == nil
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if m.phase == phaseStarting && err == nil && !e.closed {
		m.phase = phaseActive
		m.current = movie
		m.used[movie.ID] = true
		m.chain = []ChainItem{{Movie: movie.Movie}}
		for i, s := range m.seats {
			m.seats[i].rating = ratings[i]
			e.players[s.id].searching = false
			delete(e.results, s.id) // итог прошлой игры больше не важен
		}
		e.dropInvite(m.invite)
		m.startsAt = time.Now().Add(e.countdown)
		e.beginTurn(m, m.startsAt)
		e.broadcast(m, func(s Snapshot) Event { return GameStarted{Game: s} })
		return
	}

	if created {
		result := domain.GameResult{SessionID: m.id, Reason: domain.EndCancelled, EndedAt: time.Now()}
		e.tasks.Go(func() { e.persist(result) })
	}
	if m.phase == phaseAborted {
		return // игроки уже свободны
	}
	if err != nil {
		slog.Error("игра не началась", "session_id", m.id, "error", err)
	}
	if m.invite != nil {
		// Приглашение остаётся: друг может попробовать ещё раз.
		e.abortInviteMatch(m)
		for _, s := range m.seats {
			e.send(s.id, Error{Code: CodeNoGame, Message: startFailMessage})
		}
		return
	}
	m.phase = phaseAborted
	for _, s := range m.seats {
		p := e.players[s.id]
		p.match, p.searching, p.startFailedAt = nil, false, time.Now()
		e.send(s.id, SearchCancelled{})
		e.send(s.id, Error{Code: CodeNoGame, Message: startFailMessage})
	}
}

func (e *Engine) nextTurn(m *match, kind TurnKind) {
	m.turn = 1 - m.turn
	e.beginTurn(m, time.Now())
	e.broadcastTurn(m, kind)
}

func (e *Engine) broadcastTurn(m *match, kind TurnKind) {
	e.broadcast(m, func(s Snapshot) Event { return TurnUpdate{Game: s, Kind: kind} })
}

// beginTurn отводит время на ход, который начнётся в start, и снимает блок.
func (e *Engine) beginTurn(m *match, start time.Time) {
	m.turnStart = start
	m.blocked = nil
	e.armTimer(m, start.Add(e.turnDuration))
}

// armTimer ставит дедлайн хода. Прежний таймер мог уже сработать и ждать
// мьютекса: новый turnSeq не даст ему закончить игру.
func (e *Engine) armTimer(m *match, deadline time.Time) {
	if m.timer != nil {
		m.timer.Stop()
	}
	m.turnSeq++
	seq := m.turnSeq
	m.deadline = deadline
	m.timer = time.AfterFunc(time.Until(deadline)+timerGrace, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		// Если фильм ещё проверяется, исход решит checkMove.
		if m.phase == phaseActive && m.turnSeq == seq && !m.checking {
			e.finish(m, 1-m.turn, domain.EndTimeout)
		}
	})
}

// finish завершает игру. winner это индекс в seats или -1, если победителя нет.
// Срабатывает один раз: после смены фазы игра недоступна для действий.
func (e *Engine) finish(m *match, winner int, reason domain.EndReason) {
	if m.phase != phaseActive {
		return
	}
	m.phase = phaseFinishing
	m.checking = false
	m.timer.Stop()
	for i := range m.seats {
		m.seats[i].page.stop()
	}
	result := domain.GameResult{
		SessionID: m.id, Reason: reason, LastMovieID: m.current.ID, EndedAt: time.Now(), Moves: m.moves,
	}
	if winner >= 0 {
		result.WinnerID = uuid.NullUUID{UUID: m.seats[winner].id, Valid: true}
		result.LoserID = uuid.NullUUID{UUID: m.seats[1-winner].id, Valid: true}
		won, lost := m.seats[winner], m.seats[1-winner]
		wonAfter, lostAfter := domain.Elo(won.rating, lost.rating)
		result.Ratings = []domain.RatingChange{
			{UserID: won.id, Before: won.rating, After: wonAfter},
			{UserID: lost.id, Before: lost.rating, After: lostAfter},
		}
	}
	saved := make(chan struct{})
	for _, s := range m.seats {
		e.saving[s.id] = saved
	}
	e.tasks.Go(func() {
		e.persist(result)
		e.mu.Lock()
		defer e.mu.Unlock()
		for _, s := range m.seats {
			delete(e.saving, s.id) // новая игра до этого не начиналась, запись здесь только наша
		}
		close(saved)
	})
	e.tasks.Go(func() {
		// Обычно сначала запись, потом сообщение: клиент сразу увидит новую
		// статистику. Но если база не отвечает, игроки её не ждут.
		select {
		case <-saved:
		case <-time.After(announceAfter):
		}
		e.announce(m, result)
	})
}

// waitSaved ждёт, пока в базу попадут итоги прошлых игр этих игроков: рейтинг
// новой игры считается от них. Работает без мьютекса.
func (e *Engine) waitSaved(ctx context.Context, m *match) error {
	for _, s := range m.seats {
		e.mu.Lock()
		saved := e.saving[s.id]
		e.mu.Unlock()
		if saved == nil {
			continue
		}
		select {
		case <-saved:
		case <-ctx.Done():
			return fmt.Errorf("итог прошлой игры ещё не записан: %w", ctx.Err())
		}
	}
	return nil
}

// announce сообщает итог и освобождает игроков. Берёт мьютекс сам.
func (e *Engine) announce(m *match, result domain.GameResult) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	for id, missed := range e.results {
		if now.Sub(missed.at) >= lastResultTTL {
			delete(e.results, id)
		}
	}
	for _, s := range m.seats {
		ended := GameEnded{WinnerID: result.WinnerID, Reason: result.Reason, Game: e.snapshot(m, s.id), Ratings: result.Ratings}
		// Соединение может быть уже мертво, поэтому итог хранится до ResultDelivered.
		e.results[s.id] = missedResult{ended, now}
		e.send(s.id, ended)
	}
	for _, s := range m.seats {
		p := e.players[s.id]
		p.match = nil
		if p.conn == nil {
			delete(e.players, s.id)
		}
	}
}

// persist записывает итог, повторяя попытки с растущей паузой. Работает без мьютекса.
func (e *Engine) persist(result domain.GameResult) {
	started := time.Now()
	pause := persistMinPause
	stopping := e.stopping
	for attempt := 1; ; attempt++ {
		ctx, cancel := context.WithTimeout(e.life, persistTimeout)
		err := e.store.FinishSession(ctx, result)
		cancel()
		if err == nil {
			return
		}
		log := slog.With("session_id", result.SessionID, "winner_id", result.WinnerID.UUID,
			"loser_id", result.LoserID.UUID, "attempt", attempt, "error", err)
		if e.life.Err() != nil || time.Since(started) >= persistWindow {
			log.Error("итог игры потерян")
			return
		}
		log.Warn("итог игры не записан, повторим")
		select {
		case <-time.After(pause):
			pause = min(pause*2, persistMaxPause)
		case <-stopping: // остановка: пробуем сразу и дальше чаще
			stopping = nil
			pause = shutdownPause
		case <-e.life.Done():
		}
		if stopping == nil {
			pause = shutdownPause
		}
	}
}

func (e *Engine) snapshot(m *match, viewer uuid.UUID) Snapshot {
	startsIn := max(0, time.Until(m.startsAt))
	s := Snapshot{
		SessionID:     m.id,
		CurrentTurn:   m.seats[m.turn].id,
		StartsIn:      startsIn,
		TurnRemaining: max(0, time.Until(m.deadline)-startsIn),
		TurnDuration:  e.turnDuration,
		// Ждущему не показываем: об отказе он не узнаёт, и признак бы завис.
		MoveChecking: m.checking && m.seats[m.turn].id == viewer,
		Chain:        m.chain[:len(m.chain):len(m.chain)],
		Blocked:      m.blocked,
	}
	for i, seat := range m.seats {
		p := e.players[seat.id]
		s.Players[i] = PlayerView{
			ID: seat.id, Nickname: seat.nickname, Rating: seat.rating,
			HintsLeft: seat.hints, TimeLeft: seat.times, SkipsLeft: seat.skips, BlocksLeft: seat.blocks,
			Connected: p != nil && p.conn != nil,
		}
		if seat.id == viewer {
			if !seat.page.warned {
				s.PageWarningsLeft = 1
			}
			if m.phase == phaseActive && seat.page.away() {
				left := max(0, time.Until(seat.page.returnBy))
				s.PageReturnIn = &left
			}
		}
		if seat.id == viewer {
			s.Hint = m.hint(&seat)
			s.BlockRemaining = m.blockRemaining(i)
		}
	}
	return s
}

// hint возвращает подсказку игрока к текущему фильму или nil, если он её не брал.
// Люди выбираются каждый раз заново: блок убирает человека, снятый блок возвращает.
func (m *match) hint(s *seat) *Hint {
	if s.hinted != m.current.ID {
		return nil
	}
	return &Hint{MovieID: m.current.ID, Persons: hintPeople(m.current, m.links, m.blocked)}
}

// blockTarget возвращает, кого закроет блок: главного в последней связи из тех,
// кто ещё не исчерпан. nil: закрывать некого.
func (m *match) blockTarget() *domain.Person {
	links := m.chain[len(m.chain)-1].Links
	for i := range links {
		if links[i].Uses < MaxLinkUses {
			return &links[i].Person
		}
	}
	return nil
}

// blockRemaining это сколько ещё игрок с этим индексом может поставить блок.
func (m *match) blockRemaining(index int) time.Duration {
	if m.phase != phaseActive || m.turn == index || m.checking || m.seats[index].blocks == 0 || m.blocked != nil || m.blockTarget() == nil {
		return 0
	}
	return max(0, time.Until(m.turnStart.Add(blockWindow)))
}

func (m *match) record(move domain.GameMove) {
	move.CreatedAt = time.Now()
	m.moves = append(m.moves, move)
}

func (m *match) seatOf(userID uuid.UUID) int {
	if m.seats[0].id == userID {
		return 0
	}
	return 1
}

// usedUp возвращает тех, кто уже связал фильмы MaxLinkUses раз.
func (m *match) usedUp(people []domain.Person) []domain.Person {
	out := []domain.Person{}
	for _, p := range people {
		if m.links[p.ID] >= MaxLinkUses {
			out = append(out, p)
		}
	}
	return out
}

func usedUpMessage(out []domain.Person, current string) string {
	if len(out) == 1 {
		return fmt.Sprintf("%s: уже %d раза, больше нельзя. Продолжите через кого-то другого из «%s». Фильм, где есть %s, не подойдёт.",
			out[0].Name, MaxLinkUses, current, out[0].Name)
	}
	const shown = 3
	names := make([]string, 0, shown)
	for _, p := range out[:min(len(out), shown)] {
		names = append(names, p.Name)
	}
	list := strings.Join(names, ", ")
	if rest := len(out) - shown; rest > 0 {
		list += fmt.Sprintf(" и ещё %d", rest)
	}
	return fmt.Sprintf("%s: уже %d раза, больше нельзя. Продолжите через кого-то другого из «%s». Фильм, где есть эти люди, не подойдёт.",
		list, MaxLinkUses, current)
}

// lastLink возвращает главного из тех, кто связал последнюю пару фильмов, или 0.
func (m *match) lastLink() int {
	if links := m.chain[len(m.chain)-1].Links; len(links) > 0 {
		return links[0].ID
	}
	return 0
}

func (m *match) opponentOf(userID uuid.UUID) uuid.UUID {
	return m.seats[1-m.seatOf(userID)].id
}

// hintPeople возвращает режиссёров, главных актёров и композиторов без повторов
// и без тех, кто сейчас не может быть связью.
func hintPeople(movie *domain.MovieDetails, uses map[int]int, blocked *domain.Person) []domain.Person {
	people := []domain.Person{}
	seen := map[int]bool{}
	actors := 0
	for _, p := range movie.People {
		if seen[p.ID] || uses[p.ID] >= MaxLinkUses || (blocked != nil && p.ID == blocked.ID) {
			continue
		}
		if p.Role == domain.RoleActor {
			if actors == maxHintActors {
				continue
			}
			actors++
		}
		seen[p.ID] = true
		people = append(people, p)
	}
	return people
}
