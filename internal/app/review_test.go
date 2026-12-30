package app_test

import (
	"cinerdle-back/internal/adapters/repository"
	"cinerdle-back/internal/app"
	delivery "cinerdle-back/internal/delivery/http"
	"cinerdle-back/internal/domain"
	"cinerdle-back/pkg/config"
	"cinerdle-back/pkg/ratelimit"
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid"
)

func (s *site) account(t *testing.T, email, nickname string) {
	t.Helper()
	b := s.secureBrowser(t)
	b.want(202, "", "POST", "/auth/register", object{"email": email, "password": "password1", "nickname": nickname})
	b.want(200, "", "POST", "/auth/verify", object{"email": email, "code": s.mail.last(t, s.mail.count())})
}

func TestStrangersCannotLockOwnerOut(t *testing.T) {
	s := newSite(t, func(c *config.Config, o *app.Options) {
		c.TrustProxy = true
		limits := delivery.DefaultLimits()
		o.Limits.Login, o.Limits.LoginEmail = limits.Login, limits.LoginEmail
	})
	s.account(t, "owner@example.com", "Владелец")
	login := func(ip, password string) int {
		resp, _ := s.browser(t).do("POST", "/api/v1/auth/login",
			object{"email": "owner@example.com", "password": password}, "X-Forwarded-For", ip)
		return resp.StatusCode
	}
	for i := range 5 { // пять чужих адресов
		limited := false
		for range 15 {
			limited = login(fmt.Sprintf("10.0.0.%d", i), "wrong-password") == 429 || limited
		}
		if !limited {
			t.Fatal("перебор с одного адреса не ограничен")
		}
	}
	if got := login("10.0.0.1", "password1"); got != 429 {
		t.Fatalf("адрес перебора не заблокирован: %d", got)
	}
	if got := login("20.0.0.1", "password1"); got != 200 {
		t.Fatalf("владелец не может войти: %d", got)
	}
}

func TestEmailBudgetIsSpentOnlyOnLetters(t *testing.T) {
	s := newSite(t, func(_ *config.Config, o *app.Options) { o.Limits.RegisterEmail = ratelimit.New(1, time.Hour) })
	s.account(t, "taken@example.com", "Занятый")
	b := s.browser(t)
	reg := func(nickname, password string) object {
		return object{"email": "new@example.com", "password": password, "nickname": nickname}
	}
	for range 3 {
		b.want(409, "nickname_taken", "POST", "/auth/register", reg("Занятый", "password1"))
		b.want(400, "invalid_input", "POST", "/auth/register", reg("Новый", "x"))
		b.want(202, "", "POST", "/auth/resend", object{"email": "new@example.com"}) // заявки нет
	}
	s.mail.setFail(true)
	b.want(503, "email_unavailable", "POST", "/auth/register", reg("Новый", "password1"))
	s.mail.setFail(false)
	b.want(202, "", "POST", "/auth/register", reg("Новый", "password1"))
	b.want(429, "rate_limited", "POST", "/auth/register", reg("Новый", "password1"))
	b.want(429, "rate_limited", "POST", "/auth/resend", object{"email": "new@example.com"})
	// Отказ по частоте не портит уже отправленный код.
	b.want(200, "", "POST", "/auth/verify", object{"email": "new@example.com", "code": s.mail.last(t, 2)})
}

func TestRegisterIsLimitedByIP(t *testing.T) {
	s := newSite(t, func(_ *config.Config, o *app.Options) { o.Limits.Register = ratelimit.New(2, time.Hour) })
	b := s.browser(t)
	bad := object{"email": "x"}
	b.want(400, "invalid_input", "POST", "/auth/register", bad)
	b.want(400, "invalid_input", "POST", "/auth/register", bad)
	b.want(429, "rate_limited", "POST", "/auth/register", bad)
}

func TestSessionIsRenewedOnlyInSecondHalf(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser(t)
	user := b.guest("Гость")
	if resp, _ := b.do("GET", "/api/v1/me", nil); resp.StatusCode != 200 || len(resp.Cookies()) != 0 {
		t.Fatal("свежая сессия не должна продлеваться", resp.Cookies())
	}
	b.setSession(s.token(t, user["id"].(string), uuid.Must(uuid.NewV4()).String(), 14*24*time.Hour))
	resp, _ := b.do("GET", "/api/v1/me", nil)
	if resp.StatusCode != 200 || len(resp.Cookies()) != 1 || resp.Cookies()[0].MaxAge != 30*24*3600 {
		t.Fatal("сессия во второй половине срока должна продлеваться", resp.Cookies())
	}
}

func TestFinishSessionIsIdempotent(t *testing.T) {
	s := newSite(t, nil)
	s.waitStartPool(t)
	a, b := s.browser(t).guest("Аня"), s.browser(t).guest("Боря")
	first, second := uuid.FromStringOrNil(a["id"].(string)), uuid.FromStringOrNil(b["id"].(string))
	repo := repository.NewPostgressGameSessionRepository(s.db)
	id := uuid.Must(uuid.NewV4())
	ctx := context.Background()
	before1, before2, err := repo.CreateSession(ctx, &domain.GameSession{ID: id, FirstPlayerID: first, SecondPlayerID: second,
		FirstTurnUserID: first, StartMovieID: 1001, StartedAt: time.Now()})
	if err != nil || before1 != 1000 || before2 != 1000 {
		t.Fatal(before1, before2, err)
	}
	result := domain.GameResult{SessionID: id, Reason: domain.EndTimeout, EndedAt: time.Now(), LastMovieID: 1001,
		WinnerID: uuid.NullUUID{UUID: first, Valid: true}, LoserID: uuid.NullUUID{UUID: second, Valid: true},
		Ratings: []domain.RatingChange{{UserID: first, Before: 1000, After: 1016}, {UserID: second, Before: 1000, After: 984}},
		Moves:   []domain.GameMove{{UserID: first, Type: domain.MoveSkip, CreatedAt: time.Now()}}}
	for range 3 {
		if err := repo.FinishSession(ctx, result); err != nil {
			t.Fatal(err)
		}
	}
	var wins, losses, moves int
	err = s.db.QueryRow("SELECT sum(wins), sum(losses), (SELECT count(*) FROM game_moves) FROM users").Scan(&wins, &losses, &moves)
	if err != nil || wins != 1 || losses != 1 || moves != 1 {
		t.Fatal(wins, losses, moves, err)
	}
	var now, history [2]int
	var historyBefore [2]int
	err = s.db.QueryRow(`SELECT a.rating, b.rating, player1_rating_before, player1_rating_after, player2_rating_before, player2_rating_after
		FROM game_sessions JOIN users a ON a.id = player1_id JOIN users b ON b.id = player2_id`).
		Scan(&now[0], &now[1], &historyBefore[0], &history[0], &historyBefore[1], &history[1])
	if err != nil || now != [2]int{1016, 984} || history != now || historyBefore != [2]int{1000, 1000} {
		t.Fatal(now, historyBefore, history, err)
	}
}

// Клиент повторяет find_match как проверку связи: лимит сообщений ему не мешает.
func TestFindMatchKeepaliveIsNotLimited(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser(t)
	b.guest("Гость")
	c, _ := b.connect()
	for range 15 { // намного чаще, чем раз в 10 секунд
		c.send("find_match", nil)
		c.expect("search_started")
	}
	c.send("cancel_search", nil)
	c.expect("search_cancelled")
}
