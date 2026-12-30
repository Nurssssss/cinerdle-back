package game

import (
	"cinerdle-back/internal/domain"
	"testing"
	"testing/synctest"
	"time"
)

func TestCountdownBeforeFirstTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := NewEngine(&fakeMovies{}, &fakeStore{}, 30*time.Second, 3*time.Second, 5*time.Second)
		a, b := startGame(t, e)
		a.MakeMove(2, time.Now())
		a.expectError(CodeBadMessage)

		time.Sleep(4 * time.Second)
		again := connect(t, e, domain.User{ID: b.userID})
		if g := again.hello.Game; g.StartsIn != time.Second || g.TurnRemaining != 30*time.Second {
			t.Fatalf("во время отсчёта: до начала %v, на ход %v", g.StartsIn, g.TurnRemaining)
		}

		time.Sleep(30 * time.Second) // 34-я секунда: первый ход ещё не кончился
		a.MakeMove(2, time.Now())
		if g := expect[TurnUpdate](a).Game; g.StartsIn != 0 || g.TurnRemaining != 30*time.Second {
			t.Fatalf("второй ход: до начала %v, на ход %v", g.StartsIn, g.TurnRemaining)
		}
		again.LeaveGame()
		expect[GameEnded](a)
		synctest.Wait()
	})
}

func TestCountdownThenTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := NewEngine(&fakeMovies{}, &fakeStore{}, 30*time.Second, 3*time.Second, 5*time.Second)
		began := time.Now()
		a, _ := startGame(t, e)
		time.Sleep(34 * time.Second)
		if end := expect[GameEnded](a); end.Reason != domain.EndTimeout || time.Since(began) < 35*time.Second {
			t.Fatalf("итог %v через %v", end.Reason, time.Since(began))
		}
	})
}
