package usecases

import (
	"testing"
	"time"
)

func TestMailBudget(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	b := NewMailBudget(2, 3)
	b.now = func() time.Time { return now }
	take := func(want bool) {
		t.Helper()
		if b.Exhausted() == want || b.Take() != want {
			t.Fatalf("ожидалось %v", want)
		}
	}
	take(true)
	take(true)
	take(false) // часовой предел
	b.Refund()
	take(true)
	now = now.Add(time.Hour)
	take(true)
	take(false) // суточный
	now = now.Add(22 * time.Hour)
	take(false)
	now = now.Add(time.Hour) // первые два письма старше суток
	take(true)
	take(true)
	take(false)

	free := NewMailBudget(0, 0)
	for range 1000 {
		if !free.Take() {
			t.Fatal("предел выключен")
		}
	}
	if len(free.sent) != 0 {
		t.Fatal("без предела считать незачем")
	}
}
