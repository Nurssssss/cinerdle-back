package app_test

import (
	"cinerdle-back/internal/app"
	"cinerdle-back/pkg/config"
	"cinerdle-back/pkg/ratelimit"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	owner       = "owner@example.com"
	linkPrefix  = "https://kino.example/reset-password#token="
	newPassword = "new-password"
)

func resetSite(t *testing.T, change func(*app.Options)) *site {
	t.Helper()
	s := newSite(t, func(c *config.Config, o *app.Options) {
		c.AppBaseURL = "https://kino.example"
		if change != nil {
			change(o)
		}
	})
	return s
}

// secureBrowser хранит и Secure-cookie, хотя тестовый сервер без https.
func (s *site) secureBrowser(t *testing.T) *browser {
	b := s.browser(t)
	b.http.Jar = plainJar{b.http.Jar}
	return b
}

type plainJar struct{ http.CookieJar }

func (j plainJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	for _, c := range cookies {
		c.Secure = false
	}
	j.CookieJar.SetCookies(u, cookies)
}

func (m *mailbox) linkCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.links)
}

// token ждёт письмо номер n (оно уходит в фоне) и достаёт из него токен.
func (m *mailbox) token(t *testing.T, n int) string {
	t.Helper()
	for range 200 {
		if m.linkCount() >= n {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.links) != n {
		t.Fatalf("писем со ссылкой %d, ожидалось %d", len(m.links), n)
	}
	token, ok := strings.CutPrefix(m.links[n-1], linkPrefix)
	if raw, err := base64.RawURLEncoding.DecodeString(token); !ok || err != nil || len(raw) < 32 {
		t.Fatalf("ссылка %q", m.links[n-1])
	}
	time.Sleep(30 * time.Millisecond) // запись токена идёт сразу за письмом
	return token
}

func (b *browser) forgot(email string) object {
	b.t.Helper()
	return b.want(202, "", "POST", "/auth/password/forgot", object{"email": email})
}

func TestPasswordReset(t *testing.T) {
	s := resetSite(t, nil)
	s.account(t, owner, "Владелец")
	b, stranger := s.secureBrowser(t), s.secureBrowser(t)

	if out := stranger.forgot(" Nobody@Example.com"); out["email"] != "nobody@example.com" || len(out) != 1 {
		t.Fatal(out)
	}
	if out := b.forgot(owner); out["email"] != owner || len(out) != 1 {
		t.Fatal(out)
	}
	token := s.mail.token(t, 1) // на чужую почту письма нет
	var hash []byte
	if err := s.db.QueryRow("SELECT token_hash FROM password_resets").Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if want := sha256.Sum256([]byte(token)); string(hash) != string(want[:]) {
		t.Fatal("в базе должен лежать только хеш")
	}

	reset := func(b *browser, status int, code, token, password string) object {
		t.Helper()
		return b.want(status, code, "POST", "/auth/password/reset", object{"token": token, "password": password})
	}
	reset(b, 400, "invalid_input", token, "short") // ссылку не тратит
	reset(b, 400, "reset_invalid", "мусор", newPassword)
	other := s.secureBrowser(t) // другое устройство
	if user := reset(other, 200, "", token, newPassword)["user"].(object); user["email"] != owner {
		t.Fatal(user)
	}
	other.want(200, "", "GET", "/me", nil)
	reset(b, 400, "reset_invalid", token, newPassword) // одноразовая
	b.want(401, "invalid_credentials", "POST", "/auth/login", object{"email": owner, "password": "password1"})
	b.want(200, "", "POST", "/auth/login", object{"email": owner, "password": newPassword})
	b.want(400, "invalid_input", "POST", "/auth/password/forgot", object{"email": "x"})
}

func TestPasswordResetLinkLifetime(t *testing.T) {
	s := resetSite(t, nil)
	s.account(t, owner, "Владелец")
	b := s.secureBrowser(t)
	b.forgot(owner)
	first := s.mail.token(t, 1)
	b.forgot(owner)
	second := s.mail.token(t, 2)
	b.want(400, "reset_invalid", "POST", "/auth/password/reset", object{"token": first, "password": newPassword})

	// Письмо не ушло: прежняя ссылка действует.
	s.mail.setFail(true)
	b.forgot(owner)
	time.Sleep(100 * time.Millisecond)
	var seconds float64
	if err := s.db.QueryRow("SELECT extract(epoch FROM expires_at - now()) FROM password_resets").Scan(&seconds); err != nil {
		t.Fatal(err)
	}
	if seconds > 30*60 || seconds < 29*60 {
		t.Fatal(seconds)
	}
	if _, err := s.db.Exec("UPDATE password_resets SET expires_at = now() - interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	b.want(400, "reset_invalid", "POST", "/auth/password/reset", object{"token": second, "password": newPassword})
	if _, err := s.db.Exec("UPDATE password_resets SET expires_at = now() + interval '1 minute'"); err != nil {
		t.Fatal(err)
	}
	b.want(200, "", "POST", "/auth/password/reset", object{"token": second, "password": newPassword})
}

func TestPasswordResetEndsAllSessions(t *testing.T) {
	s := resetSite(t, nil)
	s.account(t, owner, "Владелец")
	s.waitStartPool(t)
	login := object{"email": owner, "password": "password1"}
	phone, laptop, rival := s.secureBrowser(t), s.secureBrowser(t), s.secureBrowser(t)
	phone.want(200, "", "POST", "/auth/login", login)
	laptop.want(200, "", "POST", "/auth/login", login)
	rival.guest("Соперник")
	mine, _ := phone.connect()
	theirs, _ := rival.connect()
	for _, c := range []*socket{mine, theirs} {
		c.send("find_match", nil)
		c.expect("search_started")
	}
	game := mine.expect("game_started")["game"].(object)
	theirs.expect("game_started")

	laptop.forgot(owner)
	fresh := s.secureBrowser(t)
	fresh.want(200, "", "POST", "/auth/password/reset", object{"token": s.mail.token(t, 1), "password": newPassword})
	mine.expectClose(4002)
	if st := theirs.expect("player_status"); st["connected"] != false {
		t.Fatal(st)
	}
	for _, old := range []*browser{phone, laptop} {
		old.want(401, "unauthorized", "GET", "/me", nil)
		old.wantSocketStatus(401)
	}
	rival.want(200, "", "GET", "/me", nil)
	_, hello := fresh.connect() // игра не прервалась
	if g, ok := hello["game"].(object); !ok || g["session_id"] != game["session_id"] {
		t.Fatal(hello)
	}
}

// Посторонний засыпает владельца запросами: писем немного, а последняя ссылка живёт.
func TestStrangerCannotBlockPasswordReset(t *testing.T) {
	s := resetSite(t, func(o *app.Options) { o.Limits.ResetEmail = ratelimit.New(2, time.Hour) })
	s.account(t, owner, "Владелец")
	stranger := s.secureBrowser(t)
	stranger.forgot(owner)
	s.mail.token(t, 1)
	stranger.forgot(owner)
	last := s.mail.token(t, 2)
	for range 10 {
		stranger.forgot(owner)
	}
	b := s.secureBrowser(t)
	b.forgot(owner) // ответ владельцу тот же
	time.Sleep(100 * time.Millisecond)
	if n := s.mail.linkCount(); n != 2 {
		t.Fatalf("писем %d", n)
	}
	b.want(200, "", "POST", "/auth/password/reset", object{"token": last, "password": newPassword})
}

func TestPasswordLimitsAndAvailability(t *testing.T) {
	s := resetSite(t, func(o *app.Options) {
		o.Limits.Forgot, o.Limits.Reset = ratelimit.New(1, time.Hour), ratelimit.New(1, time.Hour)
	})
	b := s.secureBrowser(t)
	b.forgot(owner)
	b.want(429, "rate_limited", "POST", "/auth/password/forgot", object{"email": owner})
	b.want(400, "reset_invalid", "POST", "/auth/password/reset", object{"token": "x", "password": newPassword})
	b.want(429, "rate_limited", "POST", "/auth/password/reset", object{"token": "x", "password": newPassword})

	noMail := newSite(t, func(c *config.Config, o *app.Options) { c.AppBaseURL = "http://localhost:8080"; o.EmailSender = nil })
	noMail.browser(t).want(503, "email_unavailable", "POST", "/auth/password/forgot", object{"email": owner})
	noURL := newSite(t, nil)
	noURL.browser(t).want(503, "email_unavailable", "POST", "/auth/password/forgot", object{"email": owner})
}

// Ответ не ждёт ни базы, ни почты: по времени наличие аккаунта не узнать.
func TestForgotDoesNotWaitForMail(t *testing.T) {
	s := resetSite(t, nil)
	s.account(t, owner, "Владелец")
	s.mail.setDelay(time.Second)
	started := time.Now()
	s.secureBrowser(t).forgot(owner)
	if d := time.Since(started); d > 500*time.Millisecond {
		t.Fatalf("ответ ждал письма: %v", d)
	}
	s.stop(t) // остановка дожидается письма
	if s.mail.linkCount() != 1 {
		t.Fatal("письмо потеряно при остановке")
	}
}

// Одну ссылку открыли дважды одновременно, а рядом идут входы и запросы со
// старым паролем: побеждает один сброс, и ни один прежний вход не выживает.
func TestPasswordResetRaces(t *testing.T) {
	s := resetSite(t, nil)
	s.account(t, owner, "Владелец")
	s.secureBrowser(t).forgot(owner)
	token := s.mail.token(t, 1)

	var wg sync.WaitGroup
	var won atomic.Int32
	post := func(b *browser, path, body string) int {
		resp, err := b.http.Post(s.url+"/api/v1"+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Error(err)
			return 0
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	for range 4 {
		b := s.secureBrowser(t)
		wg.Go(func() {
			if post(b, "/auth/password/reset", `{"token":"`+token+`","password":"`+newPassword+`"}`) == 200 {
				won.Add(1)
			}
		})
	}
	olds := make([]*browser, 12)
	for i := range olds {
		b := s.secureBrowser(t)
		olds[i] = b
		wg.Go(func() {
			time.Sleep(time.Duration(i) * time.Millisecond)
			post(b, "/auth/login", `{"email":"`+owner+`","password":"password1"}`)
		})
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("ссылка сработала %d раз", won.Load())
	}
	for _, b := range olds {
		b.want(401, "unauthorized", "GET", "/me", nil)
	}
}
