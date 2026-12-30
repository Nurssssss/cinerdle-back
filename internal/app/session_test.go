package app_test

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/gofrs/uuid"
	jwtlib "github.com/golang-jwt/jwt/v5"
)

// token подписывает сессию напрямую: так тест задаёт любой срок и id.
func (s *site) token(t *testing.T, userID, sessionID string, left time.Duration) string {
	t.Helper()
	token, err := jwtlib.NewWithClaims(jwtlib.SigningMethodHS256, jwtlib.RegisteredClaims{
		Subject: userID, ID: sessionID, ExpiresAt: jwtlib.NewNumericDate(time.Now().Add(left)),
	}).SignedString([]byte(s.cfg.JWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (b *browser) setSession(value string) {
	address, _ := url.Parse(b.site.url)
	b.http.Jar.SetCookies(address, []*http.Cookie{{Name: "session", Value: value, Path: "/"}})
}

func (b *browser) session() string {
	address, _ := url.Parse(b.site.url)
	for _, c := range b.http.Jar.Cookies(address) {
		if c.Name == "session" {
			return c.Value
		}
	}
	return ""
}

func (b *browser) wantSocketStatus(status int) {
	b.t.Helper()
	ws, resp, err := b.dial(b.site.url)
	if err == nil {
		ws.Close()
		b.t.Fatalf("WebSocket открылся, ожидался отказ %d", status)
	}
	if resp == nil || resp.StatusCode != status {
		b.t.Fatalf("WebSocket: %v %v, ожидалось %d", resp, err, status)
	}
}

func TestLateCookieIsUselessAfterLogout(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser(t)
	id := b.guest("Гость")["id"].(string)
	original := s.token(t, id, uuid.Must(uuid.NewV4()).String(), 24*time.Hour) // пора продлевать
	b.setSession(original)

	// Ответ на /me с продлённой cookie «задержался в пути».
	resp, _ := b.do("GET", "/api/v1/me", nil)
	if resp.StatusCode != 200 || len(resp.Cookies()) != 1 || resp.Cookies()[0].Value == original {
		t.Fatal("сессия не продлена", resp.Cookies())
	}
	late := resp.Cookies()[0].Value
	b.setSession(original)
	b.want(204, "", "POST", "/auth/logout", nil)
	if b.session() != "" {
		t.Fatal("cookie не удалена")
	}
	for name, cookie := range map[string]string{"запоздавшая": late, "прежняя": original} {
		b.setSession(cookie)
		b.want(401, "unauthorized", "GET", "/me", nil)
		b.want(401, "unauthorized", "PATCH", "/me", object{"nickname": "Другой"})
		b.want(401, "unauthorized", "GET", "/movies/search?q=xx", nil)
		b.wantSocketStatus(401)
		if t.Failed() {
			t.Fatal(name)
		}
	}
	b.want(204, "", "POST", "/auth/logout", nil) // повторный выход безвреден
	b.guest("Снова")                             // и новый вход работает
	b.want(200, "", "GET", "/me", nil)
}

func TestLogoutEndsOnlyThisSession(t *testing.T) {
	s := newSite(t, nil)
	b, other := s.browser(t), s.browser(t)
	id := b.guest("Гость")["id"].(string)
	other.setSession(s.token(t, id, uuid.Must(uuid.NewV4()).String(), 29*24*time.Hour))
	socket, _ := other.connect()
	b.want(204, "", "POST", "/auth/logout", nil)
	other.want(200, "", "GET", "/me", nil)
	socket.send("find_match", nil)
	socket.expect("search_started")
}

func TestLogoutClosesSocketWithoutEndingGame(t *testing.T) {
	s := newSite(t, nil)
	active, waiting, game, browsers := startMatch(t, s)
	browsers[active.id].want(204, "", "POST", "/auth/logout", nil)
	active.expectClose(4002)
	if st := waiting.expect("player_status"); st["player_id"] != active.id || st["connected"] != false {
		t.Fatal(st)
	}
	// Игра идёт: тот же игрок возвращается с новой сессией и ходит.
	browsers[active.id].setSession(s.token(t, active.id, uuid.Must(uuid.NewV4()).String(), 29*24*time.Hour))
	back, hello := browsers[active.id].connect()
	if g, ok := hello["game"].(object); !ok || g["session_id"] != game["session_id"] {
		t.Fatal(hello)
	}
	waiting.expect("player_status")
	back.send("skip_turn", nil)
	back.expect("turn_update")
	waiting.expect("turn_update")
}

func TestTokenWithoutSessionIDIsRejected(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser(t)
	id := b.guest("Гость")["id"].(string)
	for _, sessionID := range []string{"", "не uuid"} {
		b.setSession(s.token(t, id, sessionID, 29*24*time.Hour))
		b.want(401, "unauthorized", "GET", "/me", nil)
		b.wantSocketStatus(401)
	}
}

// Пока нельзя узнать, отозвана ли сессия, доступа нет, но и выхода «на словах» тоже.
func TestSessionsFailClosedWithoutDatabase(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser(t)
	b.guest("Гость")
	if _, err := s.db.Exec("ALTER TABLE revoked_sessions RENAME TO broken"); err != nil {
		t.Fatal(err)
	}
	b.want(500, "internal", "GET", "/me", nil)
	b.want(500, "internal", "POST", "/auth/register", object{"email": "a@example.com", "password": "password1", "nickname": "Ник"})
	b.wantSocketStatus(500)
	b.want(500, "internal", "POST", "/auth/logout", nil)
	saved := b.session()
	if saved == "" {
		t.Fatal("cookie удалена, хотя сессия не отозвана: повторить выход нечем")
	}
	if _, err := s.db.Exec("ALTER TABLE broken RENAME TO revoked_sessions"); err != nil {
		t.Fatal(err)
	}
	b.want(204, "", "POST", "/auth/logout", nil)
	b.setSession(saved)
	b.want(401, "unauthorized", "GET", "/me", nil)
}

func TestRevokedSessionsArePurged(t *testing.T) {
	s := newSite(t, nil)
	if _, err := s.db.Exec("INSERT INTO revoked_sessions VALUES (gen_random_uuid(), now() - interval '1 minute'), (gen_random_uuid(), now() + interval '1 day')"); err != nil {
		t.Fatal(err)
	}
	b := s.browser(t)
	b.guest("Гость")
	b.want(204, "", "POST", "/auth/logout", nil)
	var total, tooLong int
	err := s.db.QueryRow("SELECT count(*), count(*) FILTER (WHERE expires_at > now() + interval '30 days') FROM revoked_sessions").Scan(&total, &tooLong)
	if err != nil || total != 2 || tooLong != 0 {
		t.Fatal(total, tooLong, err)
	}
}

// Завершённая гостевая сессия не должна превратиться в чей-то аккаунт.
func TestRevokedGuestIsNotUpgraded(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser(t)
	guest := b.guest("Гость")
	revoked := b.session()
	b.want(204, "", "POST", "/auth/logout", nil)
	b.setSession(revoked)
	b.want(202, "", "POST", "/auth/register", object{"email": "a@example.com", "password": "password1", "nickname": "Ник"})
	user := b.want(200, "", "POST", "/auth/verify", object{"email": "a@example.com", "code": s.mail.last(t, 1)})["user"].(object)
	if user["id"] == guest["id"] {
		t.Fatal("гость из отозванной сессии стал аккаунтом")
	}
}
