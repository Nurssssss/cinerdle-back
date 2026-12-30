package usecases

import (
	"log/slog"
	"sync"
	"time"

	apperrors "cinerdle-back/pkg/errors"
)

const (
	mailTimeout  = 30 * time.Second // отправка одного письма вместе с базой
	budgetLogGap = 10 * time.Minute // чаще о достигнутом пределе не пишем
	mailHour     = time.Hour
	mailDay      = 24 * time.Hour
)

// MailBudget ограничивает число писем со всего сайта, чтобы рассылка на чужие
// адреса не исчерпала квоту почтового сервиса. Счёт живёт в памяти процесса.
type MailBudget struct {
	mu       sync.Mutex
	perHour  int // 0: без предела
	perDay   int
	sent     []time.Time // за последние сутки, по возрастанию
	loggedAt time.Time
	now      func() time.Time
}

func NewMailBudget(perHour, perDay int) *MailBudget {
	return &MailBudget{perHour: perHour, perDay: perDay, now: time.Now}
}

// Exhausted сообщает, что письмо сейчас не уйдёт никому.
func (b *MailBudget) Exhausted() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.exhausted(b.now())
}

// Take тратит одно письмо и сообщает, можно ли его отправить.
func (b *MailBudget) Take() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	if b.exhausted(now) {
		return false
	}
	if b.perHour > 0 || b.perDay > 0 {
		b.sent = append(b.sent, now)
		b.exhausted(now) // запишет в журнал, если это письмо последнее
	}
	return true
}

// Refund возвращает письмо, которое не ушло.
func (b *MailBudget) Refund() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n := len(b.sent); n > 0 {
		b.sent = b.sent[:n-1]
	}
}

func (b *MailBudget) exhausted(now time.Time) bool {
	old := 0
	for old < len(b.sent) && now.Sub(b.sent[old]) >= mailDay {
		old++
	}
	b.sent = b.sent[old:]
	lastHour := 0
	for i := len(b.sent) - 1; i >= 0 && now.Sub(b.sent[i]) < mailHour; i-- {
		lastHour++
	}
	full := b.perHour > 0 && lastHour >= b.perHour || b.perDay > 0 && len(b.sent) >= b.perDay
	if full && (b.loggedAt.IsZero() || now.Sub(b.loggedAt) >= budgetLogGap) {
		b.loggedAt = now
		slog.Error("достигнут общий предел писем, новые не отправляются",
			"last_hour", lastHour, "per_hour", b.perHour, "last_day", len(b.sent), "per_day", b.perDay)
	}
	return full
}

// MailLimits это пределы на одно письмо: на адрес и на весь сайт.
type MailLimits struct {
	Address EmailLimiter
	Total   *MailBudget
}

func (l MailLimits) take(email string) error {
	if !l.Address.Allow(email) {
		return apperrors.ErrRateLimited
	}
	if !l.Total.Take() {
		l.Address.Refund(email)
		return apperrors.ErrEmailUnavailable
	}
	return nil
}

func (l MailLimits) refund(email string) {
	l.Address.Refund(email)
	l.Total.Refund()
}
