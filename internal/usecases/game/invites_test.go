package game

import (
	"cinerdle-back/internal/domain"
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func invited(t *testing.T, e *Engine, name string) (*client, string) {
	t.Helper()
	c := connect(t, e, newUser(name))
	c.CreateInvite()
	return c, expect[InviteCreated](c).Invite.Code
}

func expectGame(t *testing.T, clients ...*client) {
	t.Helper()
	for _, c := range clients {
		g := expect[GameStarted](c).Game
		for i, p := range []*client{clients[0], clients[1]} {
			if g.Players[i].ID != p.userID || !g.Players[i].Connected || g.Players[i].SkipsLeft != 1 {
				t.Fatalf("неверные игроки %+v", g.Players)
			}
		}
	}
}

// bubble запускает тест с поддельными часами и проверяет, что таймеры не мешают остановке.
func bubble(t *testing.T, test func(t *testing.T, e *Engine, movies *fakeMovies, store *fakeStore)) {
	synctest.Test(t, func(t *testing.T) {
		e, movies, store := setup(time.Hour)
		test(t, e, movies, store)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := e.Shutdown(ctx); err != nil {
			t.Error(err)
		}
		if len(e.invites) != 0 || len(e.inviteOf) != 0 {
			t.Error("приглашения остались после остановки")
		}
	})
}

func TestInviteStartsOrdinaryGame(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, store *fakeStore) {
		a, code := invited(t, e, "Аня")
		if len(code) != 12 || code != strings.ToLower(code) {
			t.Fatalf("код %q", code)
		}
		if info, ok := e.LookupInvite(code); !ok || info.Nickname != "Аня" || !info.Online {
			t.Fatal(info, ok)
		}
		a.CreateInvite() // повтор возвращает то же
		if again := expect[InviteCreated](a).Invite; again.Code != code || again.ExpiresIn != inviteTTL {
			t.Fatal(again)
		}
		b := connect(t, e, newUser("Боря"))
		b.JoinInvite(" " + strings.ToUpper(code))
		expectGame(t, a, b)
		if _, ok := e.LookupInvite(code); ok {
			t.Fatal("приглашение не одноразовое")
		}
		c := connect(t, e, newUser("Вова"))
		c.JoinInvite(code)
		c.expectError(CodeInviteNotFound)
		for _, busy := range []*client{a, b} {
			busy.CreateInvite()
			busy.expectError(CodeAlreadyInGame)
			busy.CancelInvite()
			busy.expectError(CodeAlreadyInGame)
			busy.JoinInvite(code)
			busy.expectError(CodeAlreadyInGame)
		}
		b.LeaveGame()
		if end := expect[GameEnded](a); end.WinnerID.UUID != a.userID {
			t.Fatalf("%+v", end)
		}
		if res := store.finished(); len(res) != 1 || res[0].LoserID.UUID != b.userID {
			t.Fatalf("%+v", res)
		}
	})
}

func TestInviteRefusals(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, _ *fakeStore) {
		a, code := invited(t, e, "Аня")
		a.JoinInvite(code)
		a.expectError(CodeOwnInvite)

		// Неудачный вход не прерывает ни поиск, ни своё приглашение.
		b := connect(t, e, newUser("Боря"))
		b.FindMatch()
		expect[SearchStarted](b)
		b.JoinInvite("нет такого")
		b.expectError(CodeInviteNotFound)
		b.CancelSearch()
		expect[SearchCancelled](b)

		a.CancelInvite()
		if r := expect[InviteCancelled](a); r.Reason != InviteWithdrawn {
			t.Fatal(r)
		}
		a.CancelInvite() // безопасно
		expect[InviteCancelled](a)
		b.JoinInvite(code)
		b.expectError(CodeInviteNotFound)
		a.CreateInvite()
		if fresh := expect[InviteCreated](a).Invite.Code; fresh == code {
			t.Fatal("новое приглашение со старым кодом")
		}
	})
}

func TestLastDecisionWins(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, _ *fakeStore) {
		a := connect(t, e, newUser("Аня"))
		a.FindMatch()
		expect[SearchStarted](a)
		a.CreateInvite()
		expect[SearchCancelled](a)
		first := expect[InviteCreated](a).Invite.Code
		a.FindMatch()
		expect[InviteCancelled](a)
		expect[SearchStarted](a)
		if _, ok := e.LookupInvite(first); ok {
			t.Fatal("приглашение осталось во время поиска")
		}
		a.CreateInvite()
		expect[SearchCancelled](a)
		code := expect[InviteCreated](a).Invite.Code

		b, own := invited(t, e, "Боря") // у друга есть своё приглашение
		b.JoinInvite(code)
		expect[InviteCancelled](b)
		expectGame(t, a, b)
		if _, ok := e.LookupInvite(own); ok {
			t.Fatal("приглашение игрока осталось после начала игры")
		}

		c, code := invited(t, e, "Вова")
		d := connect(t, e, newUser("Гена")) // друг стоит в очереди
		d.FindMatch()
		expect[SearchStarted](d)
		d.JoinInvite(code)
		expect[SearchCancelled](d)
		expectGame(t, c, d)
		if len(e.queue) != 0 {
			t.Fatal("игрок остался в очереди")
		}
	})
}

// Пока создаётся игра с незнакомцем, игрок уходит по приглашению.
func TestJoinWhileRandomGameIsStarting(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, movies *fakeMovies, _ *fakeStore) {
		a, code := invited(t, e, "Аня")
		movies.blockRnd = make(chan struct{})
		b, stranger := connect(t, e, newUser("Боря")), connect(t, e, newUser("Незнакомец"))
		for _, c := range []*client{b, stranger} {
			c.FindMatch()
			expect[SearchStarted](c)
		}
		b.JoinInvite(code)
		expect[SearchCancelled](b)
		close(movies.blockRnd)
		expectGame(t, a, b)
		stranger.expectNothing(time.Second)
		if len(e.queue) != 1 || e.queue[0] != stranger.userID {
			t.Fatal("незнакомец потерял место в очереди")
		}
	})
}

func TestTwoFriendsAtOnce(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, movies *fakeMovies, store *fakeStore) {
		movies.blockRnd = make(chan struct{})
		a, code := invited(t, e, "Аня")
		b, c := connect(t, e, newUser("Боря")), connect(t, e, newUser("Вова"))
		b.JoinInvite(code)
		c.JoinInvite(code)
		c.expectError(CodeInviteBusy)
		a.FindMatch() // игра уже создаётся
		a.expectError(CodeAlreadyInGame)
		close(movies.blockRnd)
		expectGame(t, a, b)
		c.JoinInvite(code)
		c.expectError(CodeInviteNotFound)
		if store.created != 1 {
			t.Fatal(store.created)
		}
	})
}

func TestInviteCancelledWhileFriendEnters(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, movies *fakeMovies, store *fakeStore) {
		movies.blockRnd = make(chan struct{})
		a, code := invited(t, e, "Аня")
		b := connect(t, e, newUser("Боря"))
		b.JoinInvite(code)
		synctest.Wait() // проверка связи прошла, выбирается фильм
		a.CancelInvite()
		expect[InviteCancelled](a)
		b.expectError(CodeInviteNotFound)
		close(movies.blockRnd)
		a.expectNothing(time.Second)
		b.expectNothing(time.Second)
		if res := store.finished(); len(res) != 1 || res[0].Reason != domain.EndCancelled {
			t.Fatalf("созданная игра не отменена %+v", res)
		}
		for _, c := range []*client{a, b} { // оба свободны
			c.FindMatch()
			expect[SearchStarted](c)
		}
		expect[GameStarted](a)
		expect[GameStarted](b)
	})
}

func TestSomeoneLeavesWhileInviteGameStarts(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, movies *fakeMovies, _ *fakeStore) {
		movies.blockRnd = make(chan struct{})
		a, code := invited(t, e, "Аня")
		b := connect(t, e, newUser("Боря"))
		b.JoinInvite(code)
		b.Disconnect() // друг пропал: приглашение снова свободно
		c := connect(t, e, newUser("Вова"))
		c.JoinInvite(code)
		a.Disconnect() // пропал создатель
		c.expectError(CodeInviteAway)
		close(movies.blockRnd)
		c.expectNothing(time.Second)

		a2 := connect(t, e, a.user())
		if a2.hello.Invite == nil || a2.hello.Invite.Code != code || a2.hello.Game != nil {
			t.Fatalf("%+v", a2.hello)
		}
		c.JoinInvite(code)
		expectGame(t, a2, c)
	})
}

func TestInviteSurvivesFailedStart(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, movies *fakeMovies, _ *fakeStore) {
		movies.startErr = domain.ErrNoStartMovie
		a, code := invited(t, e, "Аня")
		b := connect(t, e, newUser("Боря"))
		b.JoinInvite(code)
		a.expectError(CodeNoGame)
		b.expectError(CodeNoGame)
		movies.mu.Lock()
		movies.startErr = nil
		movies.mu.Unlock()
		b.JoinInvite(code)
		expectGame(t, a, b)
	})
}

func TestInviteReconnectAndExpiry(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, _ *fakeStore) {
		a, code := invited(t, e, "Аня")
		b := connect(t, e, newUser("Боря"))

		second := connect(t, e, a.user()) // вторая вкладка: обрыва нет
		if second.hello.Invite == nil || second.hello.Invite.Code != code {
			t.Fatalf("%+v", second.hello)
		}
		a.Disconnect()
		time.Sleep(10 * time.Minute)
		if info, ok := e.LookupInvite(code); !ok || !info.Online {
			t.Fatal("приглашение пропало при смене вкладки")
		}

		second.Disconnect()
		time.Sleep(14 * time.Minute) // создатель ищет друга в мессенджере
		if info, ok := e.LookupInvite(code); !ok || info.Online {
			t.Fatal(info, ok)
		}
		b.JoinInvite(code)
		b.expectError(CodeInviteAway)
		third := connect(t, e, a.user())
		if inv := third.hello.Invite; inv == nil || inv.ExpiresIn != 6*time.Minute {
			t.Fatalf("возвращение не должно продлевать срок: %+v", inv)
		}
		time.Sleep(5 * time.Minute) // прежняя отсрочка больше не действует
		if _, ok := e.LookupInvite(code); !ok {
			t.Fatal("приглашение пропало, хотя создатель вернулся")
		}
		time.Sleep(2 * time.Minute)
		if r := expect[InviteCancelled](third); r.Reason != InviteExpired {
			t.Fatal(r)
		}
		b.JoinInvite(code)
		b.expectError(CodeInviteNotFound)

		third.CreateInvite()
		code = expect[InviteCreated](third).Invite.Code
		third.Disconnect()
		time.Sleep(inviteGrace)
		if _, ok := e.LookupInvite(code); ok {
			t.Fatal("приглашение пережило отсрочку")
		}
		if again := connect(t, e, a.user()); again.hello.Invite != nil {
			t.Fatal("истёкшее приглашение в hello")
		}
	})
}

func TestRename(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, _ *fakeStore) {
		a, code := invited(t, e, "Аня")
		e.Rename(a.userID, "Анна")
		if info, _ := e.LookupInvite(code); info.Nickname != "Анна" {
			t.Fatal(info)
		}
		b := connect(t, e, newUser("Боря"))
		b.JoinInvite(code)
		if g := expect[GameStarted](b).Game; g.Players[0].Nickname != "Анна" {
			t.Fatal(g.Players)
		}
	})
}

// Создатель свернул браузер: соединение ещё открыто, но на той стороне никого.
func TestFrozenCreator(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, store *fakeStore) {
		a, code := invited(t, e, "Аня")
		b := connect(t, e, newUser("Боря"))
		a.conn.frozen.Store(true)
		started := time.Now()
		b.JoinInvite(code)
		b.expectNothing(2900 * time.Millisecond)
		b.expectError(CodeInviteAway)
		if d := time.Since(started); d != 3*time.Second {
			t.Fatal("ждали", d)
		}
		started = time.Now()
		if info, ok := e.LookupInvite(code); !ok || info.Online || time.Since(started) != 0 {
			t.Fatal("после отказа создатель всё ещё в сети", info, ok)
		}
		if store.created != 0 {
			t.Fatal("игра создана")
		}
		if len(a.conn.closed) != 1 {
			t.Fatal("мёртвое соединение не закрыто: вернувшийся создатель не узнает, что его нет")
		}
		a.Disconnect() // запоздалый обрыв ничего не меняет
		a2 := connect(t, e, a.user())
		if a2.hello.Invite == nil || a2.hello.Invite.Code != code {
			t.Fatalf("%+v", a2.hello)
		}
		b.JoinInvite(code)
		expectGame(t, a2, b)
	})
}

func TestLookupNoticesFrozenCreator(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, _ *fakeStore) {
		a, code := invited(t, e, "Аня")
		a.conn.frozen.Store(true)
		started := time.Now()
		if info, ok := e.LookupInvite(code); !ok || info.Online || time.Since(started) != 3*time.Second {
			t.Fatal(info, ok, time.Since(started))
		}
	})
}

// Пока ждём ответа, создатель открыл сайт заново: играть можно сразу.
func TestCreatorReturnsDuringProbe(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, _ *fakeStore) {
		a, code := invited(t, e, "Аня")
		b := connect(t, e, newUser("Боря"))
		a.conn.frozen.Store(true)
		b.JoinInvite(code)
		time.Sleep(time.Second)
		other := connect(t, e, newUser("Вова")) // движок не стоит
		other.FindMatch()
		expect[SearchStarted](other)
		a2 := connect(t, e, a.user())
		expectGame(t, a2, b)
	})
}

func TestFrozenPlayerInQueue(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, _ *fakeMovies, store *fakeStore) {
		frozen, alive, next := connect(t, e, newUser("Спит")), connect(t, e, newUser("Живой")), connect(t, e, newUser("Третий"))
		frozen.conn.frozen.Store(true)
		for _, c := range []*client{frozen, alive} {
			c.FindMatch()
			expect[SearchStarted](c)
		}
		alive.expectNothing(4 * time.Second)
		e.mu.Lock()
		waiting := len(e.queue) == 1 && e.queue[0] == alive.userID
		e.mu.Unlock()
		if !waiting || store.created != 0 {
			t.Fatal("живой игрок потерял место в очереди", store.created)
		}
		next.FindMatch()
		expect[SearchStarted](next)
		expectGame(t, alive, next)
		if len(frozen.conn.events) != 0 || len(frozen.conn.closed) != 1 {
			t.Fatal("мёртвое соединение не закрыто")
		}
	})
}

func TestInviteExpiresWhileGameStarts(t *testing.T) {
	bubble(t, func(t *testing.T, e *Engine, movies *fakeMovies, _ *fakeStore) {
		a, code := invited(t, e, "Аня")
		b := connect(t, e, newUser("Боря"))
		time.Sleep(inviteTTL - time.Second)
		movies.blockRnd = make(chan struct{})
		b.JoinInvite(code)
		time.Sleep(2 * time.Second)
		b.Disconnect() // игры не будет, а срок уже вышел
		if r := expect[InviteCancelled](a); r.Reason != InviteExpired {
			t.Fatal(r)
		}
		if len(e.invites) != 0 || len(e.inviteOf) != 0 {
			t.Fatal("истёкшее приглашение осталось в памяти")
		}
		close(movies.blockRnd)
	})
}
