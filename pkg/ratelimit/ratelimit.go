// Package ratelimit ограничивает частоту действий по ключу (IP, пользователь).
package ratelimit

import (
	"sync"
	"time"
)

type bucket struct {
	tokens float64
	last   time.Time
}

// Limiter хранит по «ведру» на ключ: burst действий сразу, дальше по одному
// за каждый interval. Состояние живёт в памяти процесса.
type Limiter struct {
	mu        sync.Mutex
	burst     float64
	interval  time.Duration
	buckets   map[string]bucket
	lastSweep time.Time
	now       func() time.Time
}

func New(burst int, interval time.Duration) *Limiter {
	return &Limiter{
		burst:    float64(burst),
		interval: interval,
		buckets:  map[string]bucket{},
		now:      time.Now,
	}
}

// Allow тратит одно действие и сообщает, разрешено ли оно.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)

	b, ok := l.buckets[key]
	if !ok {
		b = bucket{tokens: l.burst, last: now}
	}
	b.tokens = min(l.burst, b.tokens+float64(now.Sub(b.last))/float64(l.interval))
	b.last = now
	allowed := b.tokens >= 1
	if allowed {
		b.tokens--
	}
	l.buckets[key] = b
	return allowed
}

// Refund возвращает действие, которое было разрешено, но не состоялось.
func (l *Limiter) Refund(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if b, ok := l.buckets[key]; ok {
		b.tokens = min(l.burst, b.tokens+1)
		l.buckets[key] = b
	}
}

// sweep забывает ключи, чьи вёдра уже наполнились.
func (l *Limiter) sweep(now time.Time) {
	full := time.Duration(l.burst) * l.interval
	if now.Sub(l.lastSweep) < max(full, time.Minute) {
		return
	}
	l.lastSweep = now
	for key, b := range l.buckets {
		if now.Sub(b.last) >= full {
			delete(l.buckets, key)
		}
	}
}
