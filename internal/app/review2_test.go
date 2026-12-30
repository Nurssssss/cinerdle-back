package app_test

import (
	"bytes"
	"cinerdle-back/internal/app"
	"cinerdle-back/pkg/config"
	"cinerdle-back/pkg/ratelimit"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func captureLogs(t *testing.T) *logBuffer {
	old, l := slog.Default(), &logBuffer{}
	slog.SetDefault(slog.New(slog.NewTextHandler(l, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return l
}

// Письма на разные адреса с разных IP упираются в общий предел.
func TestTotalMailLimit(t *testing.T) {
	logs := captureLogs(t)
	s := newSite(t, func(c *config.Config, _ *app.Options) {
		c.AppBaseURL, c.MailPerHour, c.MailPerDay = "https://kino.example", 3, 100
	})
	s.account(t, owner, "Владелец")
	b := s.secureBrowser(t)
	reg := func(n int) object {
		return object{"email": fmt.Sprintf("p%d@example.com", n), "password": "password1", "nickname": fmt.Sprintf("Ник%d", n)}
	}
	// Неотправленное письмо предел не тратит.
	s.mail.setFail(true)
	b.want(503, "email_unavailable", "POST", "/auth/register", reg(0))
	s.mail.setFail(false)
	b.want(202, "", "POST", "/auth/register", reg(1))
	b.want(202, "", "POST", "/auth/register", reg(2))
	last := s.mail.last(t, 3)

	b.want(503, "email_unavailable", "POST", "/auth/register", reg(3))
	b.want(503, "email_unavailable", "POST", "/auth/resend", object{"email": "p2@example.com"})
	s.browser(t).want(503, "email_unavailable", "POST", "/auth/resend", object{"email": "p2@example.com"}) // заявки нет, ответ тот же
	for _, email := range []string{owner, "nobody@example.com"} {
		b.want(503, "email_unavailable", "POST", "/auth/password/forgot", object{"email": email})
	}
	if s.mail.count() != 3 || s.mail.linkCount() != 0 {
		t.Fatal("писем больше предела")
	}
	if text := logs.String(); !strings.Contains(text, "предел писем") || strings.Contains(text, "@example.com") {
		t.Fatal(text)
	}
	b.want(200, "", "POST", "/auth/verify", object{"email": "p2@example.com", "code": last}) // отказ не испортил заявку
}

// Пользователь закрыл страницу, пока уходило повторное письмо: код из него верен.
func TestResendSurvivesCancelledRequest(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser(t)
	b.want(202, "", "POST", "/auth/register", object{"email": owner, "password": "password1", "nickname": "Первый"})
	s.mail.setDelay(300 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", s.url+"/api/v1/auth/resend", strings.NewReader(`{"email":"`+owner+`"}`))
	if _, err := b.http.Do(req); err == nil {
		t.Fatal("запрос не отменён")
	}
	time.Sleep(600 * time.Millisecond)
	s.mail.setDelay(0)
	b.want(200, "", "POST", "/auth/verify", object{"email": owner, "code": s.mail.last(t, 2)})
}

// Письмо быстрее базы: к его приходу код уже должен быть сохранён.
func TestResendCodeIsSavedBeforeLetter(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser(t)
	b.want(202, "", "POST", "/auth/register", object{"email": owner, "password": "password1", "nickname": "Первый"})
	var before, during []byte
	read := func(out *[]byte) {
		if err := s.db.QueryRow("SELECT code_hash FROM registrations").Scan(out); err != nil {
			t.Error(err)
		}
	}
	read(&before)
	s.mail.onCode(func() { read(&during) })
	b.want(202, "", "POST", "/auth/resend", object{"email": owner})
	if bytes.Equal(before, during) {
		t.Fatal("письмо ушло раньше, чем сохранён код")
	}
}

func TestFailedLoginBurstIsLogged(t *testing.T) {
	logs := captureLogs(t)
	s := newSite(t, nil)
	b := s.browser(t)
	fail := func() {
		b.want(401, "invalid_credentials", "POST", "/auth/login", object{"email": owner, "password": "secret-guess"})
	}
	for range 10 {
		fail()
	}
	if strings.Contains(logs.String(), "неудачных входов") {
		t.Fatal("обычные ошибки приняты за всплеск")
	}
	for range 15 {
		fail()
	}
	text := logs.String()
	if strings.Count(text, "неудачных входов") != 1 || strings.Contains(text, owner) || strings.Contains(text, "secret-guess") {
		t.Fatal(text)
	}
}

func TestNicknameChangesAreLimited(t *testing.T) {
	s := newSite(t, func(_ *config.Config, o *app.Options) { o.Limits.Profile = ratelimit.New(2, time.Hour) })
	b, other := s.browser(t), s.browser(t)
	b.guest("Гость")
	other.guest("Другой")
	for _, name := range []string{"Раз", "Два"} {
		b.want(200, "", "PATCH", "/me", object{"nickname": name})
	}
	b.want(429, "rate_limited", "PATCH", "/me", object{"nickname": "Три"})
	b.want(200, "", "GET", "/me", nil)
	other.want(200, "", "PATCH", "/me", object{"nickname": "Три"})
}
