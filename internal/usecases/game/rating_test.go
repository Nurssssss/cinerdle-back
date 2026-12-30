package game

import (
	"cinerdle-back/internal/domain"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gofrs/uuid"
)

func ratingOf(s Snapshot, id uuid.UUID) int {
	for _, p := range s.Players {
		if p.ID == id {
			return p.Rating
		}
	}
	return 0
}

func TestRatingsInResult(t *testing.T) {
	e, _, store := setup(time.Minute)
	a, b := connect(t, e, newUser("а")), connect(t, e, newUser("б"))
	store.setRating(a.userID, 1000)
	store.setRating(b.userID, 1400)
	a.FindMatch()
	expect[SearchStarted](a)
	b.FindMatch()
	expect[SearchStarted](b)
	if g := expect[GameStarted](a).Game; ratingOf(g, a.userID) != 1000 || ratingOf(g, b.userID) != 1400 {
		t.Fatalf("рейтинг на начало партии: %+v", g.Players)
	}
	expect[GameStarted](b)
	a.Disconnect()
	expect[PlayerStatus](b)
	b.LeaveGame()
	end := expect[GameEnded](b)
	last := connect(t, e, a.user()).hello.LastResult
	if last == nil {
		t.Fatal("итог не сохранён для отключённого")
	}
	for _, got := range [][]domain.RatingChange{end.Ratings, last.Ratings, store.finished()[0].Ratings} {
		if len(got) != 2 || got[0] != (domain.RatingChange{UserID: a.userID, Before: 1000, After: 1029}) ||
			got[1] != (domain.RatingChange{UserID: b.userID, Before: 1400, After: 1371}) {
			t.Fatalf("%+v", got)
		}
	}
}

func TestCancelledGameKeepsRating(t *testing.T) {
	e, _, store := setup(time.Minute)
	a, _ := startGame(t, e)
	if err := e.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	if end := expect[GameEnded](a); end.Reason != domain.EndCancelled || end.Ratings != nil || store.finished()[0].Ratings != nil {
		t.Fatalf("%+v", end)
	}
}

// Итог прошлой партии ещё не в базе: новая ждёт его, иначе считала бы от старого рейтинга.
func TestNextGameWaitsForSavedRating(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, _, store := setup(time.Minute)
		a, b := startGame(t, e)
		store.setDown(true)
		a.LeaveGame()
		expect[GameEnded](a)
		expect[GameEnded](b)
		for _, c := range []*client{a, b} {
			c.FindMatch()
			expect[SearchStarted](c)
		}
		a.expectNothing(time.Second)
		store.setDown(false)
		time.Sleep(2 * time.Second)
		if g := expect[GameStarted](a).Game; ratingOf(g, a.userID) != 984 || ratingOf(g, b.userID) != 1016 {
			t.Fatalf("новая партия начата со старым рейтингом: %+v", g.Players)
		}
		expect[GameStarted](b)
		a.LeaveGame()
		expect[GameEnded](a)
		end := expect[GameEnded](b)
		if end.Ratings[0].After != store.rating(b.userID) || end.Ratings[1].After != store.rating(a.userID) {
			t.Fatalf("в сообщении %+v, в базе %d и %d", end.Ratings, store.rating(b.userID), store.rating(a.userID))
		}
		synctest.Wait()
	})
}
