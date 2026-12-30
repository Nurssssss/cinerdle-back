package game

import (
	"cinerdle-back/internal/domain"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func (c *client) page(visible bool) { c.PageState(visible, time.Now()) }

// watched начинает партию, в которой обоих игроков уже видели на странице.
func watched(t *testing.T, e *Engine) (active, waiting *client) {
	t.Helper()
	a, b := startGame(t, e)
	a.page(true)
	b.page(true)
	return a, b
}

// expectLeft проверяет, что партия кончилась ровно один раз уходом loser.
func expectLeft(t *testing.T, store *fakeStore, winner, loser *client, connected bool) {
	t.Helper()
	time.Sleep(time.Second) // срок ухода чуть длиннее, чем ждёт expect
	for _, c := range []*client{winner, loser} {
		if c == loser && !connected {
			continue
		}
		end := expect[GameEnded](c)
		if end.Reason != domain.EndLeftPage || end.WinnerID.UUID != winner.userID || end.Game.PageReturnIn != nil {
			t.Fatalf("%+v", end)
		}
		c.expectNothing(5 * time.Second)
	}
	if res := store.finished(); len(res) != 1 || res[0].LoserID.UUID != loser.userID || res[0].Reason != domain.EndLeftPage {
		t.Fatalf("%+v", res)
	}
}

func TestLeavingPageLoses(t *testing.T) {
	for name, pick := range map[string]func(a, b *client) (loser, winner *client){
		"в свой ход":  func(a, b *client) (*client, *client) { return a, b },
		"в чужой ход": func(a, b *client) (*client, *client) { return b, a },
	} {
		t.Run(name, func(t *testing.T) {
			bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, store *fakeStore) {
				loser, winner := pick(watched(t, e))
				loser.page(false)
				time.Sleep(time.Second)
				loser.page(false) // повтор не продлевает срок
				winner.expectNothing(1900 * time.Millisecond)
				started := time.Now()
				expectLeft(t, store, winner, loser, true)
				if d := time.Since(started); d > 11*time.Second {
					t.Fatal(d)
				}
			})
		})
	}
}

func TestShortLeaveWarnsOnce(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, store *fakeStore) {
		a, b := watched(t, e)
		b.page(false)
		time.Sleep(time.Second)
		a.SkipTurn(time.Now())
		mine, theirs := expect[TurnUpdate](b).Game, expect[TurnUpdate](a).Game
		if mine.PageWarningsLeft != 1 || mine.PageReturnIn == nil || *mine.PageReturnIn != 2*time.Second {
			t.Fatalf("%+v", mine)
		}
		if theirs.PageWarningsLeft != 1 || theirs.PageReturnIn != nil {
			t.Fatal("соперник видит чужой уход")
		}
		time.Sleep(1900 * time.Millisecond)
		b.page(true)
		if w := expect[PageWarning](b); w.WarningsLeft != 0 {
			t.Fatal(w)
		}
		b.page(true) // повтор
		b.expectNothing(5 * time.Second)
		a.expectNothing(0)
		b.SkipTurn(time.Now())
		if g := expect[TurnUpdate](b).Game; g.PageWarningsLeft != 0 || g.PageReturnIn != nil {
			t.Fatalf("%+v", g)
		}
		if g := expect[TurnUpdate](a).Game; g.PageWarningsLeft != 1 {
			t.Fatal("предупреждение досталось сопернику")
		}
		b.page(false) // второй уход: сразу
		started := time.Now()
		expect[GameEnded](a)
		if time.Since(started) != 0 {
			t.Fatal("второй уход прощён на", time.Since(started))
		}
		if res := store.finished(); len(res) != 1 || res[0].LoserID.UUID != b.userID || res[0].Reason != domain.EndLeftPage {
			t.Fatalf("%+v", res)
		}

		// Новая партия начинается с чистого листа.
		expect[GameEnded](b)
		for _, c := range []*client{a, b} {
			c.FindMatch()
			expect[SearchStarted](c)
		}
		if g := expect[GameStarted](b).Game; g.PageWarningsLeft != 1 {
			t.Fatal("предупреждение перешло в новую партию")
		}
	})
}

// Пока игрока не видели на странице, уйти с неё он не может.
func TestNotSeenPlayerIsNotPunished(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, _ *fakeStore) {
		a, b := connect(t, e, newUser("а")), connect(t, e, newUser("б"))
		a.page(true) // вне партии не считается и не ломает ничего
		a.page(false)
		for _, c := range []*client{a, b} {
			c.FindMatch()
			expect[SearchStarted](c)
		}
		expect[GameStarted](a)
		expect[GameStarted](b)
		a.page(false)
		a.page(false)
		a.expectNothing(10 * time.Second)
		b.expectNothing(0) // не присылает ничего и играет как раньше
		a.page(true)       // пришёл: с этого момента правило действует
		a.expectNothing(0)
		a.page(false)
		time.Sleep(4 * time.Second)
		if end := expect[GameEnded](b); end.Reason != domain.EndLeftPage {
			t.Fatal(end.Reason)
		}
	})
}

func TestLeavingAndDisconnect(t *testing.T) {
	t.Run("обрыв не уход", func(t *testing.T) {
		bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, _ *fakeStore) {
			a, b := watched(t, e)
			a.Disconnect()
			expect[PlayerStatus](b)
			b.expectNothing(10 * time.Second)
			a2 := connect(t, e, a.user())
			expect[PlayerStatus](b)
			a2.page(true)
			a2.expectNothing(time.Second)
			if a2.hello.Game.PageWarningsLeft != 1 || a2.hello.Game.PageReturnIn != nil {
				t.Fatalf("%+v", a2.hello.Game)
			}
		})
	})
	t.Run("телефон заморожен", func(t *testing.T) {
		bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, store *fakeStore) {
			a, b := watched(t, e)
			a.page(false)
			a.Disconnect()
			expect[PlayerStatus](b)
			expectLeft(t, store, b, a, false)
			if back := connect(t, e, a.user()); back.hello.LastResult == nil || back.hello.LastResult.Reason != domain.EndLeftPage {
				t.Fatal("вернувшийся не узнал причину")
			}
		})
	})
	t.Run("быстрая перезагрузка", func(t *testing.T) {
		bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, _ *fakeStore) {
			a, b := watched(t, e)
			a.page(false)
			a.Disconnect()
			expect[PlayerStatus](b)
			time.Sleep(time.Second)
			a2 := connect(t, e, a.user())
			expect[PlayerStatus](b)
			if left := a2.hello.Game.PageReturnIn; left == nil || *left != 2*time.Second {
				t.Fatal("нет остатка времени")
			}
			a.page(true) // старое соединение не считается
			a2.expectNothing(time.Second)
			a2.page(true)
			expect[PageWarning](a2)
			b.expectNothing(10 * time.Second)
		})
	})
	t.Run("подключился, но не показался", func(t *testing.T) {
		bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, store *fakeStore) {
			a, b := watched(t, e)
			a.page(false)
			a2 := connect(t, e, a.user())
			expectLeft(t, store, b, a2, true)
		})
	})
	t.Run("вторая вкладка", func(t *testing.T) {
		bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, _ *fakeStore) {
			a, b := watched(t, e)
			a2 := connect(t, e, a.user())
			a.page(false) // вытесненная вкладка скрыта
			a2.page(true)
			a2.expectNothing(5 * time.Second)
			b.expectNothing(0)
		})
	})
}

func TestLateReturnLoses(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, store *fakeStore) {
		a, b := watched(t, e)
		left := time.Now()
		a.PageState(false, left)
		a.PageState(true, left.Add(3*time.Second)) // раньше таймера, но уже поздно
		expectLeft(t, store, b, a, true)
	})
}

func TestBothLeave(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, store *fakeStore) {
		a, b := watched(t, e)
		a.page(false)
		time.Sleep(10 * time.Millisecond)
		b.page(false)
		expectLeft(t, store, b, a, true) // проиграл ушедший первым
	})
}

func TestLeavingWhileMoveIsChecked(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, movies *fakeMovies, store *fakeStore) {
		movies.block = make(chan struct{})
		a, b := watched(t, e)
		a.MakeMove(2, time.Now())
		synctest.Wait()
		a.page(false)
		expectLeft(t, store, b, a, true)
		close(movies.block)
		a.expectNothing(time.Second)
	})
}

// Все способы закончить партию сразу: итог один.
func TestLeavingRaces(t *testing.T) {
	for range 200 {
		e, _, store := setup(3 * time.Millisecond)
		e.pageReturn = time.Millisecond
		a, b := startGame(t, e)
		var wg sync.WaitGroup
		for _, c := range []*client{a, b} {
			wg.Go(func() {
				for range 3 {
					c.PageState(true, time.Now())
					c.PageState(false, time.Now())
				}
			})
			wg.Go(func() { c.PageState(true, time.Now()); c.LeaveGame() })
			wg.Go(func() { c.MakeMove(2, time.Now()); c.Disconnect() })
		}
		wg.Go(func() { e.Shutdown(t.Context()) })
		wg.Wait()
		e.Shutdown(t.Context())
		if n := len(store.finished()); n != 1 {
			t.Fatalf("партия закончилась %d раз", n)
		}
	}
}
