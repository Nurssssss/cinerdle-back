package game

import (
	"cinerdle-back/internal/domain"
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func (c *client) view(s Snapshot) PlayerView {
	for _, p := range s.Players {
		if p.ID == c.userID {
			return p
		}
	}
	c.t.Fatal("игрока нет в снимке")
	return PlayerView{}
}

// linked начинает партию и делает первый ход фильмом 5: его связал с начальным
// актёр 10, а рядом с ним есть ещё 20. Первым возвращает того, чей теперь ход.
func linked(t *testing.T, e *Engine) (active, waiting *client) {
	t.Helper()
	a, b := startGame(t, e)
	a.MakeMove(5, time.Now())
	if g := expect[TurnUpdate](a).Game; g.BlockRemaining <= 9*time.Second || g.BlockRemaining > blockWindow {
		t.Fatalf("на блок осталось %v", g.BlockRemaining)
	}
	if g := expect[TurnUpdate](b).Game; g.BlockRemaining != 0 {
		t.Fatal("в свой ход блок поставить нельзя")
	}
	return b, a
}

func helpEngine() *Engine {
	return NewEngine(&endlessMovies{}, &fakeStore{}, 30*time.Second, 3*time.Second, 0)
}

func TestHelpStock(t *testing.T) {
	e, _, _ := setup(time.Minute)
	a, _ := startGame(t, e)
	g := connect(t, e, a.user()).hello.Game
	for _, p := range g.Players {
		if p.HintsLeft != 2 || p.TimeLeft != 1 || p.SkipsLeft != 1 || p.BlocksLeft != 1 {
			t.Fatalf("%+v", p)
		}
	}
}

func TestUseTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, _, store := setup(30 * time.Second)
		a, b := startGame(t, e)
		b.UseTime(time.Now())
		b.expectError(CodeNotYourTurn)

		time.Sleep(10 * time.Second)
		a.UseTime(time.Now())
		for _, c := range []*client{a, b} {
			u := expect[TurnUpdate](c)
			if u.Kind != TurnTime || u.Game.CurrentTurn != a.userID || u.Game.TurnRemaining != 35*time.Second ||
				len(u.Game.Chain) != 1 || a.view(u.Game).TimeLeft != 0 || b.view(u.Game).TimeLeft != 1 {
				t.Fatalf("%+v", u)
			}
		}
		a.UseTime(time.Now())
		a.expectError(CodeNoTime)

		time.Sleep(34 * time.Second) // прежний дедлайн давно прошёл
		if left := connect(t, e, a.user()).hello.Game.TurnRemaining; left != time.Second {
			t.Fatalf("осталось %v", left)
		}
		time.Sleep(time.Second)
		if end := expect[GameEnded](b); end.Reason != domain.EndTimeout || end.WinnerID.UUID != b.userID {
			t.Fatalf("%+v", end)
		}
		synctest.Wait()
		if moves := store.finished()[0].Moves; len(moves) != 1 || moves[0].Type != domain.MoveTime {
			t.Fatalf("%+v", moves)
		}
	})
}

// Добавленное время действует только на свой ход.
func TestExtraTimeEndsWithTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, _, _ := setup(30 * time.Second)
		a, b := startGame(t, e)
		a.UseTime(time.Now())
		if left := expect[TurnUpdate](a).Game.TurnRemaining; left != 45*time.Second {
			t.Fatal(left)
		}
		expect[TurnUpdate](b)
		a.MakeMove(2, time.Now())
		if left := expect[TurnUpdate](a).Game.TurnRemaining; left != 30*time.Second {
			t.Fatal(left)
		}
		b.LeaveGame()
		expect[GameEnded](a)
		synctest.Wait()
	})
}

// Таймер прежнего дедлайна уже сработал и ждёт мьютекс, а ход в это время продлён.
func TestFiredTimerDoesNotEndExtendedTurn(t *testing.T) {
	e, _, _ := setup(60 * time.Millisecond)
	a, _ := startGame(t, e)
	e.mu.Lock()
	m := e.players[a.userID].match
	time.Sleep(time.Until(m.deadline) + timerGrace + 50*time.Millisecond)
	e.armTimer(m, m.deadline.Add(extraTime))
	e.mu.Unlock()
	a.expectNothing(100 * time.Millisecond)
	a.LeaveGame()
	expect[GameEnded](a)
}

// Продление, пришедшее вместе с таймером: партия либо продолжается, либо закончена.
func TestUseTimeDeadlineRace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for range 100 {
			e, _, store := setup(30 * time.Second)
			a, _ := startGame(t, e)
			received := time.Now().Add(30*time.Second - time.Millisecond)
			time.Sleep(30*time.Second + timerGrace)
			a.UseTime(received)
			synctest.Wait()
			extended := false
			switch first := a.next().(type) {
			case TurnUpdate:
				extended = true
				a.expectNothing(10 * time.Second)
				a.LeaveGame()
				expect[GameEnded](a)
			case Error:
				if first.Code != CodeNoGame {
					t.Fatalf("%+v", first)
				}
				expect[GameEnded](a)
			case GameEnded:
				a.expectError(CodeNoGame)
			}
			synctest.Wait()
			if res := store.finished(); len(res) != 1 || (res[0].Reason == domain.EndSurrender) != extended {
				t.Fatalf("%+v", res)
			}
		}
	})
}

func TestBlock(t *testing.T) {
	e := helpEngine()
	b, a := linked(t, e) // ходит b, блокирует a
	b.RequestHint(time.Now())
	if h := expect[HintRevealed](b); len(h.Persons) != 2 || h.HintsLeft != 1 {
		t.Fatalf("%+v", h)
	}
	b.UseBlock(time.Now())
	b.expectError(CodeBlockUnavailable) // свой ход

	a.UseBlock(time.Now())
	for _, c := range []*client{a, b} {
		u := expect[TurnUpdate](c)
		g := u.Game
		if u.Kind != TurnBlock || g.CurrentTurn != b.userID || g.Blocked == nil || g.Blocked.ID != 10 ||
			g.BlockRemaining != 0 || a.view(g).BlocksLeft != 0 || b.view(g).BlocksLeft != 1 {
			t.Fatalf("%+v", u)
		}
		if c == b && (g.Hint == nil || len(g.Hint.Persons) != 1 || g.Hint.Persons[0].ID != 20) {
			t.Fatalf("закрытый остался в открытой подсказке: %+v", g.Hint)
		}
	}
	a.UseBlock(time.Now())
	a.expectError(CodeNoBlocks)
	if g := connect(t, e, b.user()).hello.Game; g.Blocked == nil || g.Blocked.ID != 10 {
		t.Fatal("блок забыт при переподключении")
	}
}

func TestBlockedPersonCannotLink(t *testing.T) {
	e := helpEngine()
	b, a := linked(t, e)
	a.UseBlock(time.Now())
	expect[TurnUpdate](a)
	expect[TurnUpdate](b)
	for _, id := range []int{2, 100} { // во втором фильме он не единственный общий
		b.MakeMove(id, time.Now())
		if r := expect[MoveRejected](b); r.Reason != RejectBlocked || r.Movie == nil || !strings.Contains(r.Message, "Киану Ривз") {
			t.Fatalf("фильм %d: %+v", id, r)
		}
	}
	b.RequestHint(time.Now())
	if h := expect[HintRevealed](b); len(h.Persons) != 1 || h.Persons[0].ID != 20 {
		t.Fatalf("%+v", h)
	}
	b.UseTime(time.Now())
	if g := expect[TurnUpdate](b).Game; g.Blocked == nil {
		t.Fatal("продление сняло блок")
	}
	expect[TurnUpdate](a)
	b.MakeMove(200, time.Now())
	if g := expect[TurnUpdate](b).Game; g.Blocked != nil {
		t.Fatal("блок не снят со сменой хода")
	}
}

func TestSkipLiftsBlock(t *testing.T) {
	e := helpEngine()
	b, a := linked(t, e)
	b.RequestHint(time.Now())
	expect[HintRevealed](b)
	a.UseBlock(time.Now())
	expect[TurnUpdate](a)
	expect[TurnUpdate](b)
	b.SkipTurn(time.Now())
	expect[TurnUpdate](a)
	g := expect[TurnUpdate](b).Game
	if g.Blocked != nil || g.BlockRemaining <= 0 {
		t.Fatalf("после пропуска: закрыт %+v, на блок %v", g.Blocked, g.BlockRemaining)
	}
	if g.Hint == nil || len(g.Hint.Persons) != 2 {
		t.Fatalf("снятый блок не вернул человека в подсказку: %+v", g.Hint)
	}
	a.MakeMove(2, time.Now())
	expect[TurnUpdate](a)
}

func TestBlockWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := helpEngine()
		b, a := linked(t, e)
		time.Sleep(4 * time.Second)
		a = connect(t, e, a.user())
		if left := a.hello.Game.BlockRemaining; left != 6*time.Second {
			t.Fatal(left)
		}
		b.UseTime(time.Now()) // продление хода окно блока не продлевает
		expect[TurnUpdate](a)
		time.Sleep(6 * time.Second)
		a.UseBlock(time.Now())
		a.expectError(CodeBlockUnavailable)
		a.UseBlock(time.Now().Add(-time.Millisecond)) // решает время получения
		if u := expect[TurnUpdate](a); u.Kind != TurnBlock {
			t.Fatalf("%+v", u)
		}
		a.LeaveGame()
		expect[GameEnded](a)
		synctest.Wait()
	})
}

func TestBlockNeedsLink(t *testing.T) {
	e := helpEngine()
	a, b := startGame(t, e)
	b.UseBlock(time.Now())
	b.expectError(CodeBlockUnavailable)
	a.SkipTurn(time.Now()) // фильм прежний, связи по-прежнему нет
	if g := expect[TurnUpdate](a).Game; g.BlockRemaining != 0 {
		t.Fatal(g.BlockRemaining)
	}
	a.UseBlock(time.Now())
	a.expectError(CodeBlockUnavailable)
}

// Блок получен позже хода, но обработан раньше: ход он не задевает.
func TestBlockDoesNotHitEarlierMove(t *testing.T) {
	e := helpEngine()
	b, a := linked(t, e)
	received := time.Now()
	a.UseBlock(received.Add(time.Millisecond))
	expect[TurnUpdate](a)
	expect[TurnUpdate](b)
	b.MakeMove(2, received)
	if u := expect[TurnUpdate](b); u.Kind != TurnMove {
		t.Fatalf("%+v", u)
	}
}

type slowMovies struct {
	endlessMovies
	gate chan struct{}
}

func (s *slowMovies) GetMovie(ctx context.Context, id int) (*domain.MovieDetails, error) {
	if id != 5 {
		<-s.gate
	}
	return s.endlessMovies.GetMovie(ctx, id)
}

func TestHelpWhileMoveIsChecked(t *testing.T) {
	movies := &slowMovies{gate: make(chan struct{})}
	e := NewEngine(movies, &fakeStore{}, 30*time.Second, 3*time.Second, 0)
	b, a := linked(t, e)
	b.MakeMove(2, time.Now())
	b.UseTime(time.Now())
	b.expectError(CodeBadMessage)
	a.UseBlock(time.Now())
	a.expectError(CodeBadMessage)
	again := connect(t, e, a.user())
	if g := again.hello.Game; g.BlockRemaining != 0 || g.MoveChecking || again.view(*g).BlocksLeft != 1 {
		t.Fatalf("%+v", g)
	}
	close(movies.gate)
	if g := expect[TurnUpdate](b).Game; b.view(g).TimeLeft != 1 || len(g.Chain) != 3 {
		t.Fatalf("%+v", g)
	}
}

func TestHelpDuringCountdown(t *testing.T) {
	e := NewEngine(&fakeMovies{}, &fakeStore{}, 30*time.Second, 3*time.Second, 5*time.Second)
	a, b := startGame(t, e)
	a.UseTime(time.Now())
	a.expectError(CodeBadMessage)
	b.UseBlock(time.Now())
	b.expectError(CodeBadMessage)
	a.RequestHint(time.Now())
	a.expectError(CodeBadMessage)
	a.LeaveGame()
	expect[GameEnded](a)
	a.UseBlock(time.Now())
	a.expectError(CodeNoGame)
}

// play делает ходы по очереди и возвращает сначала того, чей теперь ход.
func play(t *testing.T, a, b *client, movies ...int) (active, waiting *client) {
	t.Helper()
	for _, id := range movies {
		a.MakeMove(id, time.Now())
		expect[TurnUpdate](a)
		expect[TurnUpdate](b)
		a, b = b, a
	}
	return a, b
}

// Главный уже связал фильмы 4 раза и закрыт пределом: блок достаётся следующему.
func TestBlockSkipsUsedUpPerson(t *testing.T) {
	e := helpEngine()
	a, b := startGame(t, e)
	a, b = play(t, a, b, 2, 3, 4, 5)
	g := connect(t, e, a.user()).hello.Game
	if links := g.Chain[len(g.Chain)-1].Links; len(links) != 2 || links[0].ID != 10 || links[0].Uses != MaxLinkUses || links[1].Uses >= MaxLinkUses {
		t.Fatalf("не та расстановка: %+v", links)
	}
	b.UseBlock(time.Now())
	if u := expect[TurnUpdate](b); u.Kind != TurnBlock || u.Game.Blocked == nil || u.Game.Blocked.ID != 20 {
		t.Fatalf("закрыт не тот: %+v", u.Game.Blocked)
	}
}

func TestBlockUnavailableWhenEveryoneUsedUp(t *testing.T) {
	e := helpEngine()
	a, b := startGame(t, e)
	_, b = play(t, a, b, 2, 6, 7, 8) // везде только Киану
	b.UseBlock(time.Now())
	b.expectError(CodeBlockUnavailable)
	b2 := connect(t, e, b.user())
	if g := b2.hello.Game; g.BlockRemaining != 0 || g.Blocked != nil || b2.view(*g).BlocksLeft != 1 {
		t.Fatalf("на блок %v, закрыт %+v, блоков %d", g.BlockRemaining, g.Blocked, b2.view(*g).BlocksLeft)
	}
}
