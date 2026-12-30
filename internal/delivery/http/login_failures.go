package http

import (
	"log/slog"
	"sync"
	"time"
)

const (
	failureWindow = time.Minute
	failureBurst  = 20 // столько неудачных входов за окно уже похоже на перебор
)

// loginFailures замечает всплески неудачных входов на весь сайт. В журнал идёт
// только число: ни почты, ни пароля.
type loginFailures struct {
	mu      sync.Mutex
	started time.Time
	count   int
	next    int // при каком числе писать снова
}

func (f *loginFailures) add() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if now := time.Now(); now.Sub(f.started) >= failureWindow {
		f.started, f.count, f.next = now, 0, failureBurst
	}
	f.count++
	if f.count == f.next {
		f.next *= 2 // при большом переборе журнал растёт медленно
		slog.Warn("всплеск неудачных входов", "count", f.count, "seconds", int(time.Since(f.started).Seconds()))
	}
}
