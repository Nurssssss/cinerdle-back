package ratelimit

import (
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	now := time.Unix(1000, 0)
	l := New(2, time.Second)
	l.now = func() time.Time { return now }

	if !l.Allow("a") || !l.Allow("a") {
		t.Fatal("первые два действия должны пройти")
	}
	if l.Allow("a") {
		t.Fatal("третье действие должно быть отклонено")
	}
	if !l.Allow("b") {
		t.Fatal("другой ключ не должен зависеть от первого")
	}
	now = now.Add(time.Second)
	if !l.Allow("a") || l.Allow("a") {
		t.Fatal("через интервал должно пройти ровно одно действие")
	}
	l.Refund("a")
	if !l.Allow("a") || l.Allow("a") {
		t.Fatal("возвращённое действие должно быть доступно ровно один раз")
	}
	now = now.Add(time.Hour)
	l.Refund("a") // не больше запаса
	if !l.Allow("a") || !l.Allow("a") || l.Allow("a") {
		t.Fatal("возврат превысил запас")
	}
	now = now.Add(time.Hour)
	l.Allow("c")
	if len(l.buckets) != 1 {
		t.Fatalf("старые ключи не забыты: %d", len(l.buckets))
	}
}
