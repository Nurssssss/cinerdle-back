package game

import (
	"cinerdle-back/internal/domain"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gofrs/uuid"
)

// Фильмы: 1-2-3 связаны актёром 10; 4 ни с чем не связан.
type fakeMovies struct {
	mu       sync.Mutex
	startErr error
	checkErr error
	block    chan struct{} // если задан, GetMovie ждёт закрытия
	blockRnd chan struct{} // то же для GetRandomMovie
	asked    int           // сколько раз просили стартовый фильм
}

func movie(id int) *domain.MovieDetails {
	person := 10
	if id == 4 {
		person = 40
	}
	return &domain.MovieDetails{
		Movie:  domain.Movie{ID: id, Title: "Фильм"},
		People: []domain.Person{{ID: person, Name: "Актёр", Role: domain.RoleActor}},
	}
}

func (f *fakeMovies) GetRandomMovie(context.Context) (*domain.MovieDetails, error) {
	f.mu.Lock()
	f.asked++
	block, err := f.blockRnd, f.startErr
	f.mu.Unlock()
	if block != nil {
		<-block
	}
	if err != nil {
		return nil, err
	}
	return movie(1), nil
}

func (f *fakeMovies) GetMovie(_ context.Context, id int) (*domain.MovieDetails, error) {
	f.mu.Lock()
	block, err := f.block, f.checkErr
	f.mu.Unlock()
	if block != nil {
		<-block
	}
	if err != nil {
		return nil, err
	}
	if id > 4 {
		return nil, domain.ErrMovieNotFound
	}
	return movie(id), nil
}

type fakeStore struct {
	mu       sync.Mutex
	created  int
	failures int // столько раз FinishSession вернёт ошибку
	down     bool
	calls    int
	results  []domain.GameResult
	ratings  map[uuid.UUID]int // кого нет, у того начальный
}

func (f *fakeStore) CreateSession(_ context.Context, s *domain.GameSession) (int, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created++
	return f.ratingOf(s.FirstPlayerID), f.ratingOf(s.SecondPlayerID), nil
}

func (f *fakeStore) ratingOf(id uuid.UUID) int {
	if r, ok := f.ratings[id]; ok {
		return r
	}
	return 1000
}

func (f *fakeStore) rating(id uuid.UUID) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ratingOf(id)
}

func (f *fakeStore) setRating(id uuid.UUID, rating int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ratings == nil {
		f.ratings = map[uuid.UUID]int{}
	}
	f.ratings[id] = rating
}

func (f *fakeStore) FinishSession(_ context.Context, r domain.GameResult) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.down {
		return errors.New("база недоступна")
	}
	if f.failures > 0 {
		f.failures--
		return errors.New("база недоступна")
	}
	f.results = append(f.results, r)
	for _, c := range r.Ratings {
		if f.ratings == nil {
			f.ratings = map[uuid.UUID]int{}
		}
		f.ratings[c.UserID] = c.After
	}
	return nil
}

func (f *fakeStore) setDown(down bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down, f.calls = down, 0
}

func (f *fakeStore) attempts() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeStore) finished() []domain.GameResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]domain.GameResult{}, f.results...)
}

type fakeConn struct {
	events chan Event
	closed chan CloseReason
	frozen atomic.Bool // телефон свёрнут: соединение открыто, но не отвечает
}

func (c *fakeConn) Probe() <-chan struct{} {
	answer := make(chan struct{})
	if !c.frozen.Load() {
		close(answer)
	}
	return answer
}

func (c *fakeConn) Send(e Event)        { c.events <- e }
func (c *fakeConn) Close(r CloseReason) { c.closed <- r }

type client struct {
	t *testing.T
	*Session
	conn  *fakeConn
	hello Hello
}

func connect(t *testing.T, e *Engine, user domain.User) *client {
	t.Helper()
	conn := &fakeConn{events: make(chan Event, 100), closed: make(chan CloseReason, 10)}
	c := &client{t: t, conn: conn, Session: e.Connect(user, conn)}
	c.hello = expect[Hello](c)
	return c
}

func (c *client) next() Event {
	c.t.Helper()
	select {
	case e := <-c.conn.events:
		return e
	case <-time.After(3 * time.Second):
		c.t.Fatal("событие не пришло")
		return nil
	}
}

// expect ждёт именно это событие следующим.
func expect[E Event](c *client) E {
	c.t.Helper()
	e := c.next()
	got, ok := e.(E)
	if !ok {
		c.t.Fatalf("ожидалось %T, пришло %T %+v", *new(E), e, e)
	}
	return got
}

func (c *client) expectError(code ErrorCode) {
	c.t.Helper()
	if e := expect[Error](c); e.Code != code {
		c.t.Fatalf("ожидалась ошибка %s, пришла %s", code, e.Code)
	}
}

func (c *client) expectNothing(d time.Duration) {
	c.t.Helper()
	select {
	case e := <-c.conn.events:
		c.t.Fatalf("лишнее событие %T %+v", e, e)
	case <-time.After(d):
	}
}

func newUser(name string) domain.User {
	return domain.User{ID: uuid.Must(uuid.NewV4()), Nickname: name}
}

// startGame начинает игру и возвращает сначала того, чей ход.
func startGame(t *testing.T, e *Engine) (active, waiting *client) {
	t.Helper()
	a, b := connect(t, e, newUser("а")), connect(t, e, newUser("б"))
	a.FindMatch()
	expect[SearchStarted](a)
	b.FindMatch()
	expect[SearchStarted](b)
	g := expect[GameStarted](a).Game
	expect[GameStarted](b)
	if len(g.Chain) != 1 || g.Chain[0].PlayerID.Valid {
		t.Fatalf("неверная начальная цепочка %+v", g.Chain)
	}
	if g.CurrentTurn == a.userID {
		return a, b
	}
	return b, a
}

func setup(turn time.Duration) (*Engine, *fakeMovies, *fakeStore) {
	movies, store := &fakeMovies{}, &fakeStore{}
	return NewEngine(movies, store, turn, 3*time.Second, 0), movies, store
}

func TestMovesAndRejections(t *testing.T) {
	e, _, store := setup(time.Minute)
	a, b := startGame(t, e)

	b.MakeMove(2, time.Now())
	b.expectError(CodeNotYourTurn)

	for _, tc := range []struct {
		movie  int
		reason RejectReason
		shown  bool
	}{{4, RejectNotConnected, true}, {1, RejectAlreadyUsed, true}, {99, RejectNotFound, false}} {
		a.MakeMove(tc.movie, time.Now())
		r := expect[MoveRejected](a)
		if r.Reason != tc.reason || (r.Movie != nil) != tc.shown {
			t.Fatalf("фильм %d: %+v", tc.movie, r)
		}
	}
	b.expectNothing(10 * time.Millisecond) // отказы видит только ходивший

	a.MakeMove(2, time.Now())
	for _, c := range []*client{a, b} {
		u := expect[TurnUpdate](c)
		last := u.Game.Chain[len(u.Game.Chain)-1]
		if u.Kind != TurnMove || u.Game.CurrentTurn != b.userID || last.Movie.ID != 2 ||
			last.PlayerID.UUID != a.userID || len(last.Links) != 1 {
			t.Fatalf("неверный ход %+v", u)
		}
	}
	b.LeaveGame()
	for _, c := range []*client{a, b} {
		if end := expect[GameEnded](c); end.Reason != domain.EndSurrender || end.WinnerID.UUID != a.userID {
			t.Fatalf("неверный итог %+v", end)
		}
	}
	res := store.finished()
	if len(res) != 1 || len(res[0].Moves) != 4 || !res[0].Moves[3].IsValid || res[0].LastMovieID != 2 || res[0].LoserID.UUID != b.userID {
		t.Fatalf("неверная запись %+v", res)
	}
	b.LeaveGame()
	b.expectError(CodeNoGame)
}

func TestSkip(t *testing.T) {
	e, _, _ := setup(time.Minute)
	a, b := startGame(t, e)
	a.SkipTurn(time.Now())
	u := expect[TurnUpdate](a)
	expect[TurnUpdate](b)
	if u.Kind != TurnSkip || u.Game.CurrentTurn != b.userID || len(u.Game.Chain) != 1 || u.Game.TurnRemaining < 59*time.Second {
		t.Fatalf("неверный пропуск %+v", u)
	}
	b.SkipTurn(time.Now())
	expect[TurnUpdate](a)
	expect[TurnUpdate](b)
	a.SkipTurn(time.Now())
	a.expectError(CodeNoSkips)
}

func TestHintIsPrivate(t *testing.T) {
	e, _, _ := setup(time.Minute)
	a, b := startGame(t, e)
	b.RequestHint(time.Now())
	b.expectError(CodeNotYourTurn)

	a.RequestHint(time.Now())
	h := expect[HintRevealed](a)
	if h.MovieID != 1 || len(h.Persons) != 1 || h.HintsLeft != 1 {
		t.Fatalf("неверная подсказка %+v", h)
	}
	b.expectNothing(10 * time.Millisecond)
	a.RequestHint(time.Now()) // повтор на том же фильме ничего не тратит
	if again := expect[HintRevealed](a); again.HintsLeft != 1 || len(again.Persons) != 1 {
		t.Fatalf("неверный повтор подсказки %+v", again)
	}

	// После пропуска фильм тот же: владелец подсказку видит, соперник нет.
	a.SkipTurn(time.Now())
	if g := expect[TurnUpdate](a).Game; g.Hint == nil || g.Hint.MovieID != 1 {
		t.Fatal("владелец потерял подсказку к текущему фильму")
	}
	if g := expect[TurnUpdate](b).Game; g.Hint != nil {
		t.Fatal("подсказка утекла сопернику")
	}
	// Переподключение: то же правило.
	a2 := connect(t, e, a.engine.players[a.userID].user)
	if a2.hello.Game == nil || a2.hello.Game.Hint == nil {
		t.Fatal("подсказка не восстановлена")
	}
	b2 := connect(t, e, domain.User{ID: b.userID})
	if b2.hello.Game == nil || b2.hello.Game.Hint != nil {
		t.Fatal("подсказка утекла сопернику при переподключении")
	}
	// Фильм сменился: подсказка больше не к текущему.
	b2.MakeMove(2, time.Now())
	if g := expect[TurnUpdate](a2).Game; g.Hint != nil {
		t.Fatal("подсказка к прежнему фильму осталась")
	}
	a2.RequestHint(time.Now())
	if h := expect[HintRevealed](a2); h.MovieID != 2 || h.HintsLeft != 0 {
		t.Fatalf("неверная вторая подсказка %+v", h)
	}
	a2.MakeMove(3, time.Now())
	expect[TurnUpdate](a2)
	expect[TurnUpdate](b2)
	b2.SkipTurn(time.Now())
	expect[TurnUpdate](a2)
	a2.RequestHint(time.Now())
	a2.expectError(CodeNoHints)
}

func TestTimeout(t *testing.T) {
	e, _, store := setup(80 * time.Millisecond)
	a, b := startGame(t, e)
	for _, c := range []*client{a, b} {
		if end := expect[GameEnded](c); end.Reason != domain.EndTimeout || end.WinnerID.UUID != b.userID {
			t.Fatalf("неверный итог %+v", end)
		}
	}
	if len(store.finished()) != 1 {
		t.Fatal("итог должен быть записан один раз")
	}
	// Игроки свободны и могут играть снова.
	a.FindMatch()
	expect[SearchStarted](a)
}

func TestRejectDoesNotResetTimer(t *testing.T) {
	e, _, _ := setup(200 * time.Millisecond)
	a, _ := startGame(t, e)
	started := time.Now()
	time.Sleep(120 * time.Millisecond)
	a.MakeMove(4, time.Now())
	expect[MoveRejected](a)
	expect[GameEnded](a)
	if d := time.Since(started); d > 320*time.Millisecond {
		t.Fatalf("таймер сброшен отказом: %v", d)
	}
}

func TestSlowCheckAroundDeadline(t *testing.T) {
	for _, tc := range []struct {
		name  string
		movie int
		valid bool
	}{{"верный засчитан", 2, true}, {"неверный проигрывает", 4, false}} {
		t.Run(tc.name, func(t *testing.T) {
			e, movies, store := setup(80 * time.Millisecond)
			movies.block = make(chan struct{})
			a, b := startGame(t, e)
			a.MakeMove(tc.movie, time.Now())
			a.MakeMove(3, time.Now())
			a.expectError(CodeBadMessage)           // пока идёт проверка, второй ход не принимается
			a.expectNothing(200 * time.Millisecond) // дедлайн прошёл, но исход ещё не решён
			close(movies.block)
			if tc.valid {
				if u := expect[TurnUpdate](a); u.Game.CurrentTurn != b.userID {
					t.Fatalf("неверный ход %+v", u)
				}
				return
			}
			expect[MoveRejected](a)
			if end := expect[GameEnded](a); end.WinnerID.UUID != b.userID || end.Reason != domain.EndTimeout {
				t.Fatalf("неверный итог %+v", end)
			}
			if len(store.finished()) != 1 {
				t.Fatal("итог должен быть записан один раз")
			}
		})
	}
}

func TestReceiveTimeDecides(t *testing.T) {
	e, _, _ := setup(80 * time.Millisecond)
	a, b := startGame(t, e)
	e.mu.Lock()
	deadline := e.players[a.userID].match.deadline
	e.mu.Unlock()
	time.Sleep(time.Until(deadline) + 10*time.Millisecond) // дедлайн прошёл, таймер ещё нет
	a.MakeMove(2, deadline.Add(-time.Millisecond))         // получен вовремя
	if u := expect[TurnUpdate](a); u.Kind != TurnMove {
		t.Fatalf("ход, полученный вовремя, не засчитан: %+v", u)
	}
	expect[TurnUpdate](b)
	b.MakeMove(3, time.Now().Add(time.Hour)) // получен поздно
	if end := expect[GameEnded](b); end.WinnerID.UUID != a.userID {
		t.Fatalf("поздний ход не привёл к поражению: %+v", end)
	}
}

// Много игр, где верный ход приходит ровно на дедлайне: каждая должна
// продолжиться или закончиться, но не то и другое сразу.
func TestMoveDeadlineRace(t *testing.T) {
	e, _, store := setup(60 * time.Millisecond)
	const games = 60
	var wg sync.WaitGroup
	var pairMu sync.Mutex
	for range games {
		wg.Go(func() {
			pairMu.Lock()
			a, b := startGame(t, e)
			pairMu.Unlock()
			e.mu.Lock()
			deadline := e.players[a.userID].match.deadline
			e.mu.Unlock()
			time.Sleep(time.Until(deadline))
			a.MakeMove(2, time.Now())
			winner := b.userID
			event := a.next()
			if _, moved := event.(TurnUpdate); moved {
				winner = a.userID // дальше время кончится у соперника
				event = a.next()
			}
			end, ok := event.(GameEnded)
			if !ok || end.WinnerID.UUID != winner {
				t.Errorf("неверный исход %T %+v", event, event)
			}
			a.expectNothing(100 * time.Millisecond)
		})
	}
	wg.Wait()
	if n := len(store.finished()); n != games {
		t.Fatalf("записано итогов: %d, игр: %d", n, games)
	}
}

func TestCheckFailedKeepsTurn(t *testing.T) {
	e, movies, _ := setup(time.Minute)
	a, _ := startGame(t, e)
	movies.mu.Lock()
	movies.checkErr = errors.New("tmdb лежит")
	movies.mu.Unlock()
	a.MakeMove(2, time.Now())
	if r := expect[MoveRejected](a); r.Reason != RejectCheckFailed {
		t.Fatalf("%+v", r)
	}
	movies.mu.Lock()
	movies.checkErr = nil
	movies.mu.Unlock()
	a.MakeMove(2, time.Now())
	expect[TurnUpdate](a)
}

func TestSurrenderDuringCheck(t *testing.T) {
	e, movies, store := setup(time.Minute)
	movies.block = make(chan struct{})
	a, b := startGame(t, e)
	a.MakeMove(2, time.Now())
	a.LeaveGame()
	if end := expect[GameEnded](b); end.WinnerID.UUID != b.userID {
		t.Fatalf("%+v", end)
	}
	expect[GameEnded](a)
	close(movies.block)
	a.expectNothing(30 * time.Millisecond)
	if len(store.finished()) != 1 {
		t.Fatal("итог должен быть записан один раз")
	}
}

func TestMatchmaking(t *testing.T) {
	e, _, store := setup(time.Minute)
	a := connect(t, e, newUser("а"))
	a.FindMatch()
	expect[SearchStarted](a)
	a.FindMatch() // повтор не ставит второй раз и не сводит с собой
	expect[SearchStarted](a)
	a.expectNothing(20 * time.Millisecond)

	// Вторая вкладка вытесняет первую, поиск продолжается, себя в соперники не получить.
	a2 := connect(t, e, domain.User{ID: a.userID, Nickname: "а"})
	if r := <-a.conn.closed; r != CloseReplaced || !a2.hello.Searching {
		t.Fatalf("вытеснение: %v, поиск: %v", r, a2.hello.Searching)
	}
	a2.FindMatch()
	expect[SearchStarted](a2)
	a2.expectNothing(20 * time.Millisecond)
	a.CancelSearch() // команды старой вкладки не действуют
	a.Disconnect()

	a2.CancelSearch()
	expect[SearchCancelled](a2)
	b := connect(t, e, newUser("б"))
	b.FindMatch()
	expect[SearchStarted](b)
	b.expectNothing(20 * time.Millisecond)

	b.Disconnect() // отключение прекращает поиск
	a2.FindMatch()
	expect[SearchStarted](a2)
	a2.expectNothing(20 * time.Millisecond)

	c := connect(t, e, newUser("в"))
	c.FindMatch()
	expect[SearchStarted](c)
	expect[GameStarted](c)
	expect[GameStarted](a2)
	a2.FindMatch()
	a2.expectError(CodeAlreadyInGame)
	a2.CancelSearch()
	a2.expectError(CodeAlreadyInGame)
	if store.created != 1 {
		t.Fatalf("создано игр: %d", store.created)
	}
}

func TestStartFailureFreesPlayers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, movies, store := setup(time.Hour)
		movies.startErr = domain.ErrNoStartMovie
		a, b := connect(t, e, newUser("а")), connect(t, e, newUser("б"))
		both := []*client{a, b}
		for _, c := range both {
			c.FindMatch()
			expect[SearchStarted](c)
		}
		for _, c := range both {
			expect[SearchCancelled](c)
			c.expectError(CodeNoGame)
		}
		if store.created != 0 {
			t.Fatal("игра не должна быть создана")
		}
		movies.mu.Lock()
		movies.startErr = nil
		movies.mu.Unlock()

		// find_match, отправленный ещё из очереди, не ставит в неё заново.
		for _, c := range both {
			c.FindMatch()
			expect[SearchCancelled](c)
			c.expectError(CodeNoGame)
		}
		if len(e.queue) != 0 || store.created != 0 {
			t.Fatal("игрок вернулся в очередь без своего ведома")
		}

		time.Sleep(4 * time.Second)
		for _, c := range both {
			c.FindMatch()
			expect[SearchStarted](c)
		}
		expect[GameStarted](a)
		expect[GameStarted](b)
		a.LeaveGame()
		expect[GameEnded](a)
	})
}

// Клиент раз в 10 секунд повторяет find_match как проверку связи.
func TestRepeatedFindMatchKeepsPlace(t *testing.T) {
	e, _, _ := setup(time.Minute)
	a := connect(t, e, newUser("а"))
	a.FindMatch()
	expect[SearchStarted](a)
	other := uuid.Must(uuid.NewV4())
	e.queue = append(e.queue, other) // второй в очереди, чтобы место было видно
	for range 5 {
		a.FindMatch()
		expect[SearchStarted](a)
	}
	if len(e.queue) != 2 || e.queue[0] != a.userID || e.queue[1] != other {
		t.Fatalf("очередь изменилась: %v", e.queue)
	}
	a.expectNothing(10 * time.Millisecond)
}

func TestCancelWhileStarting(t *testing.T) {
	e, movies, store := setup(time.Minute)
	movies.blockRnd = make(chan struct{})
	a, b := connect(t, e, newUser("а")), connect(t, e, newUser("б"))
	for _, c := range []*client{a, b} {
		c.FindMatch()
		expect[SearchStarted](c)
	}
	for asked := 0; asked == 0; time.Sleep(time.Millisecond) {
		movies.mu.Lock()
		asked = movies.asked
		movies.mu.Unlock()
	}
	a.CancelSearch()
	expect[SearchCancelled](a)
	c := connect(t, e, newUser("в")) // соперник вернулся в очередь и играет с третьим
	c.FindMatch()
	expect[SearchStarted](c)
	close(movies.blockRnd)
	expect[GameStarted](b)
	expect[GameStarted](c)
	a.expectNothing(30 * time.Millisecond)
	e.mu.Lock()
	free := e.players[a.userID].match == nil
	e.mu.Unlock()
	if !free {
		t.Fatal("отказавшийся остался в игре")
	}
	deadline := time.Now().Add(time.Second)
	for len(store.finished()) != 1 { // запись о несостоявшейся игре закрыта
		if time.Now().After(deadline) {
			t.Fatal("несостоявшаяся игра не отменена в базе")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestReconnect(t *testing.T) {
	e, _, _ := setup(time.Minute)
	a, b := startGame(t, e)
	a.Disconnect()
	if s := expect[PlayerStatus](b); s.PlayerID != a.userID || s.Connected {
		t.Fatalf("%+v", s)
	}
	a2 := connect(t, e, domain.User{ID: a.userID})
	g := a2.hello.Game
	if g == nil || g.CurrentTurn != a.userID || g.TurnRemaining <= 0 || a2.hello.LastResult != nil {
		t.Fatalf("игра не восстановлена %+v", a2.hello)
	}
	if s := expect[PlayerStatus](b); !s.Connected {
		t.Fatalf("%+v", s)
	}
	a.MakeMove(2, time.Now()) // старое соединение бессильно
	b.expectNothing(20 * time.Millisecond)
	a2.MakeMove(2, time.Now())
	expect[TurnUpdate](b)
}

func TestLastResult(t *testing.T) {
	e, _, _ := setup(80 * time.Millisecond)
	a, b := startGame(t, e)
	a.RequestHint(time.Now())
	expect[HintRevealed](a)
	a.Disconnect()
	expect[PlayerStatus](b)
	expect[GameEnded](b)

	a2 := connect(t, e, domain.User{ID: a.userID})
	r := a2.hello.LastResult
	if a2.hello.Game != nil || r == nil || r.WinnerID.UUID != b.userID || r.Reason != domain.EndTimeout || r.Game.Hint == nil {
		t.Fatalf("итог не отдан: %+v", a2.hello)
	}
	again := connect(t, e, domain.User{ID: a.userID})
	if again.hello.LastResult == nil {
		t.Fatal("итог забыт без подтверждения доставки")
	}
	again.ResultDelivered(r.Game.SessionID)
	if last := connect(t, e, domain.User{ID: a.userID}); last.hello.LastResult != nil {
		t.Fatal("итог отдан после подтверждения")
	}
}

func TestLastResultExpires(t *testing.T) {
	e, _, _ := setup(time.Minute)
	u := newUser("а")
	e.results[u.ID] = missedResult{at: time.Now().Add(-lastResultTTL)}
	if c := connect(t, e, u); c.hello.LastResult != nil {
		t.Fatal("отдан устаревший итог")
	}
}

func TestPersistRetries(t *testing.T) {
	e, _, store := setup(time.Minute)
	a, _ := startGame(t, e)
	store.mu.Lock()
	store.failures = 1
	store.mu.Unlock()
	a.LeaveGame()
	expect[GameEnded](a)
	if len(store.finished()) != 1 {
		t.Fatal("итог не записан после повтора")
	}
}

func TestShutdown(t *testing.T) {
	e, _, store := setup(time.Minute)
	a, b := startGame(t, e)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := e.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*client{a, b} {
		if end := expect[GameEnded](c); end.Reason != domain.EndCancelled || end.WinnerID.Valid {
			t.Fatalf("%+v", end)
		}
		if r := <-c.conn.closed; r != CloseShutdown {
			t.Fatal(r)
		}
	}
	if len(store.finished()) != 1 {
		t.Fatal("отмена не записана")
	}
}

// game_ended ушёл в соединение, которое на деле уже мертво.
func TestResultSurvivesDeadConnection(t *testing.T) {
	e, _, _ := setup(time.Minute)
	a, b := startGame(t, e)
	a.LeaveGame()
	id := expect[GameEnded](a).Game.SessionID
	expect[GameEnded](b)
	b.ResultDelivered(id)

	a2 := connect(t, e, domain.User{ID: a.userID})
	if r := a2.hello.LastResult; r == nil || r.Game.SessionID != id || r.WinnerID.UUID != b.userID {
		t.Fatalf("итог потерян: %+v", a2.hello)
	}
	a2.ResultDelivered(uuid.Must(uuid.NewV4())) // подтверждение другой игры не считается
	if a3 := connect(t, e, domain.User{ID: a.userID}); a3.hello.LastResult == nil {
		t.Fatal("итог забыт по чужому подтверждению")
	}
	if b2 := connect(t, e, domain.User{ID: b.userID}); b2.hello.LastResult != nil {
		t.Fatal("итог отдан после подтверждения")
	}
}

func TestNewGameDropsOldResult(t *testing.T) {
	e, _, _ := setup(time.Minute)
	a, b := startGame(t, e)
	a.LeaveGame()
	expect[GameEnded](a)
	expect[GameEnded](b)
	for _, c := range []*client{a, b} {
		c.FindMatch()
		expect[SearchStarted](c)
	}
	expect[GameStarted](a)
	expect[GameStarted](b)
	if again := connect(t, e, domain.User{ID: a.userID}); again.hello.Game == nil || again.hello.LastResult != nil {
		t.Fatalf("итог прошлой игры отдан во время новой: %+v", again.hello)
	}
}

func TestSourceFailureAfterDeadline(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		reason domain.EndReason
	}{
		{"источник лежит: игра отменена", errors.New("tmdb лежит"), domain.EndCancelled},
		{"сломан только этот фильм: поражение", domain.ErrMovieUncheckable, domain.EndTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, movies, store := setup(80 * time.Millisecond)
			movies.block = make(chan struct{})
			movies.checkErr = tc.err
			a, b := startGame(t, e)
			a.MakeMove(2, time.Now())
			a.expectNothing(200 * time.Millisecond)
			close(movies.block)
			if r := expect[MoveRejected](a); r.Reason != RejectCheckFailed {
				t.Fatalf("%+v", r)
			}
			for _, c := range []*client{a, b} {
				end := expect[GameEnded](c)
				if end.Reason != tc.reason || end.WinnerID.Valid != (tc.reason == domain.EndTimeout) {
					t.Fatalf("неверный итог %+v", end)
				}
			}
			if res := store.finished(); len(res) != 1 || res[0].LoserID.Valid != (tc.reason == domain.EndTimeout) {
				t.Fatalf("неверная запись %+v", res)
			}
		})
	}
}

// Сбой до дедлайна отмены не даёт: игрок ещё мог ходить.
func TestSourceFailureThenSilenceIsTimeout(t *testing.T) {
	e, movies, _ := setup(150 * time.Millisecond)
	movies.checkErr = errors.New("tmdb лежит")
	a, b := startGame(t, e)
	a.MakeMove(2, time.Now())
	expect[MoveRejected](a)
	if end := expect[GameEnded](a); end.Reason != domain.EndTimeout || end.WinnerID.UUID != b.userID {
		t.Fatalf("%+v", end)
	}
}

func TestReconnectDuringCheck(t *testing.T) {
	e, movies, _ := setup(time.Minute)
	movies.block = make(chan struct{})
	a, b := startGame(t, e)
	a.MakeMove(2, time.Now())
	a2 := connect(t, e, domain.User{ID: a.userID})
	if g := a2.hello.Game; g == nil || !g.MoveChecking {
		t.Fatalf("не видно, что ход проверяется: %+v", g)
	}
	// Соперник не узнал бы об отказе, поэтому признак виден только ходящему.
	b2 := connect(t, e, domain.User{ID: b.userID})
	if g := b2.hello.Game; g == nil || g.MoveChecking {
		t.Fatalf("ждущий видит проверку чужого хода: %+v", g)
	}
	close(movies.block)
	if u := expect[TurnUpdate](a2); u.Game.MoveChecking {
		t.Fatal("проверка закончилась, признак остался")
	}
	expect[TurnUpdate](b2)
}

func TestPersistSurvivesMinuteOutage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, _, store := setup(time.Hour)
		a, b := startGame(t, e)
		store.setDown(true)
		started := time.Now()
		a.LeaveGame()
		expect[GameEnded](a) // игроки не ждут базу
		expect[GameEnded](b)
		if d := time.Since(started); d > 2*time.Second {
			t.Fatalf("итог сообщён только через %v", d)
		}
		time.Sleep(time.Minute)
		if n := store.attempts(); n < 5 || n > 30 {
			t.Fatalf("попыток за минуту: %d, пауза должна нарастать", n)
		}
		store.setDown(false)
		time.Sleep(15 * time.Second)
		if len(store.finished()) != 1 {
			t.Fatal("итог потерян")
		}
	})
}

func TestShutdownWaitsForPersist(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, _, store := setup(time.Hour)
		a, _ := startGame(t, e)
		store.setDown(true)
		a.LeaveGame()
		expect[GameEnded](a)
		time.Sleep(40 * time.Second) // пауза между попытками уже большая
		time.AfterFunc(3*time.Second, func() { store.setDown(false) })
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		started := time.Now()
		if err := e.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		if len(store.finished()) != 1 || time.Since(started) > 5*time.Second {
			t.Fatalf("записей %d за %v", len(store.finished()), time.Since(started))
		}
	})
}

func TestShutdownGivesUpWhenDatabaseIsDown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { // заодно проверяет, что горутин не осталось
		e, _, store := setup(time.Hour)
		a, _ := startGame(t, e)
		store.setDown(true)
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		started := time.Now()
		if err := e.Shutdown(ctx); err == nil {
			t.Fatal("потеря итога должна быть видна")
		}
		if d := time.Since(started); d > 16*time.Second {
			t.Fatalf("остановка заняла %v", d)
		}
		expect[GameEnded](a)
		if <-a.conn.closed != CloseShutdown {
			t.Fatal("соединение не закрыто")
		}
	})
}

func (c *client) user() domain.User { return c.hello.User }
