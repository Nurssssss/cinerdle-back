package app_test

import (
	"bytes"
	"cinerdle-back/internal/app"
	delivery "cinerdle-back/internal/delivery/http"
	"cinerdle-back/internal/testutil/faketmdb"
	"cinerdle-back/internal/testutil/testdb"
	"cinerdle-back/pkg/config"
	"cinerdle-back/pkg/ratelimit"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/bcrypt"
)

type mailbox struct {
	mu    sync.Mutex
	codes []string
	links []string // ссылки для сброса пароля
	fail  bool
	delay time.Duration
	hook  func() // вызывается перед отправкой кода
}

func (m *mailbox) onCode(hook func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hook = hook
}

func (m *mailbox) SendPasswordReset(_ context.Context, _, _, link string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	time.Sleep(m.delay)
	if m.fail {
		return errors.New("smtp лежит")
	}
	m.links = append(m.links, link)
	return nil
}

func (m *mailbox) setDelay(d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.delay = d
}

func (m *mailbox) SendVerificationCode(ctx context.Context, _, _, code string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	time.Sleep(m.delay)
	if m.hook != nil {
		m.hook()
	}
	if err := ctx.Err(); err != nil && m.delay > 0 {
		m.codes = append(m.codes, code) // письмо ушло, но отправитель этого не узнал
		return err
	}
	if m.fail {
		return errors.New("smtp лежит")
	}
	m.codes = append(m.codes, code)
	return nil
}

func (m *mailbox) last(t *testing.T, wantCount int) string {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.codes) != wantCount {
		t.Fatalf("писем %d, ожидалось %d", len(m.codes), wantCount)
	}
	return m.codes[len(m.codes)-1]
}

func (m *mailbox) setFail(fail bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fail = fail
}

func (m *mailbox) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.codes)
}

type site struct {
	url    string
	dsn    string
	db     *sql.DB
	tmdb   *faketmdb.Server
	mail   *mailbox
	cfg    *config.Config
	server *httptest.Server
	app    *app.App
}

func freeLimits() *delivery.Limits {
	free := func() *ratelimit.Limiter { return ratelimit.New(100000, time.Nanosecond) }
	return &delivery.Limits{Guest: free(), Register: free(), RegisterEmail: free(), Verify: free(), Login: free(), LoginEmail: free(), Search: free(), SearchIP: free(),
		Forgot: free(), Reset: free(), ResetEmail: free(), Invite: free(), Profile: free()}
}

func newSite(t *testing.T, change func(*config.Config, *app.Options)) *site {
	t.Helper()
	s := &site{tmdb: faketmdb.New(), mail: &mailbox{}}
	s.dsn, s.db = testdb.New(t)
	tmdb := httptest.NewServer(s.tmdb)
	t.Cleanup(tmdb.Close)
	s.cfg = &config.Config{
		DatabaseURL: s.dsn, JWTSecret: strings.Repeat("s", 32), TMDbAPIKey: "fake", TMDbBaseURL: tmdb.URL + "/3",
		TurnDuration: 30 * time.Second, PageReturn: 3 * time.Second,
	}
	opts := app.Options{EmailSender: s.mail, BcryptCost: bcrypt.MinCost, Limits: freeLimits()}
	if change != nil {
		change(s.cfg, &opts)
	}
	a, err := app.New(context.Background(), s.cfg, opts)
	if err != nil {
		t.Fatal(err)
	}
	s.app = a
	s.server = httptest.NewServer(a.Handler)
	s.url = s.server.URL
	t.Cleanup(func() { s.stop(t) })
	return s
}

func (s *site) stop(t *testing.T) {
	if s.app == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.app.Shutdown(ctx, s.server.Config.Shutdown); err != nil {
		t.Errorf("остановка: %v", err)
	}
	s.server.Close()
	s.app = nil
}

func (s *site) waitStartPool(t *testing.T) {
	t.Helper()
	for range 200 {
		var n int
		if err := s.db.QueryRow("SELECT count(*) FROM start_movies").Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("пул стартовых фильмов пуст")
}

type browser struct {
	t    *testing.T
	site *site
	http *http.Client
}

type object = map[string]any

func (s *site) browser(t *testing.T) *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{t, s, &http.Client{Jar: jar}}
}

func (b *browser) do(method, path string, body any, headers ...string) (*http.Response, object) {
	b.t.Helper()
	data, _ := json.Marshal(body)
	req, err := http.NewRequest(method, b.site.url+path, bytes.NewReader(data))
	if err != nil {
		b.t.Fatal(err)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := b.http.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out object
	_ = json.Unmarshal(raw, &out)
	return resp, out
}

// want выполняет запрос и проверяет статус и код ошибки ("" если её нет).
func (b *browser) want(status int, code, method, path string, body any) object {
	b.t.Helper()
	resp, out := b.do(method, "/api/v1"+path, body)
	got := ""
	if e, ok := out["error"].(object); ok {
		got, _ = e["code"].(string)
		if e["message"] == "" {
			b.t.Error("ошибка без текста")
		}
	}
	if resp.StatusCode != status || got != code {
		b.t.Fatalf("%s %s: %d %q, ожидалось %d %q (%v)", method, path, resp.StatusCode, got, status, code, out)
	}
	return out
}

func (b *browser) guest(nickname string) object {
	b.t.Helper()
	return b.want(201, "", "POST", "/auth/guest", object{"nickname": nickname})["user"].(object)
}

func TestGuestAndProfile(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser(t)
	b.want(401, "unauthorized", "GET", "/me", nil)
	b.want(400, "invalid_input", "POST", "/auth/guest", object{"nickname": " я "})
	b.want(400, "invalid_input", "POST", "/auth/guest", object{"nickname": strings.Repeat("я", 21)})
	b.want(400, "invalid_input", "POST", "/auth/guest", "не объект")

	resp, out := b.do("POST", "/api/v1/auth/guest", object{"nickname": "  Вася   Пупкин "})
	user := out["user"].(object)
	if user["nickname"] != "Вася Пупкин" || user["is_guest"] != true || user["email"] != nil || user["wins"] != 0.0 || user["rating"] != 1000.0 {
		t.Fatal(user)
	}
	cookie := resp.Cookies()[0]
	if cookie.Name != "session" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.Secure {
		t.Fatalf("%+v", cookie)
	}
	s.browser(t).guest("вася пупкин") // среди гостей ник не уникален
	if me := b.want(200, "", "PATCH", "/me", object{"nickname": "Петя"})["user"].(object); me["nickname"] != "Петя" || me["id"] != user["id"] {
		t.Fatal(me)
	}
	b.want(204, "", "POST", "/auth/logout", nil)
	b.want(401, "unauthorized", "GET", "/me", nil)
	b.want(404, "not_found", "GET", "/nope", nil)
	b.want(200, "", "GET", "/healthz", nil)
}

func TestRegistrationKeepsGuest(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser(t)
	guest := b.guest("Гость")
	if _, err := s.db.Exec("UPDATE users SET wins = 3, losses = 2, rating = 1234 WHERE id = $1", guest["id"]); err != nil {
		t.Fatal(err)
	}
	reg := object{"email": " User@Example.com ", "password": "password1", "nickname": "Киноман"}
	if out := b.want(202, "", "POST", "/auth/register", reg); out["email"] != "user@example.com" {
		t.Fatal(out)
	}
	code := s.mail.last(t, 1)
	b.want(401, "invalid_credentials", "POST", "/auth/login", reg) // аккаунта ещё нет
	var stored string
	if err := s.db.QueryRow("SELECT encode(code_hash, 'escape') FROM registrations").Scan(&stored); err != nil || strings.Contains(stored, code) {
		t.Fatal("код хранится открыто", err)
	}
	// Код из письма бесполезен без браузера, где начата регистрация.
	verify := object{"email": "user@example.com", "code": code}
	s.browser(t).want(400, "code_invalid", "POST", "/auth/verify", verify)

	user := b.want(200, "", "POST", "/auth/verify", verify)["user"].(object)
	if user["id"] != guest["id"] || user["wins"] != 3.0 || user["losses"] != 2.0 || user["rating"] != 1234.0 || user["is_guest"] != false ||
		user["email"] != "user@example.com" || user["nickname"] != "Киноман" {
		t.Fatal(user)
	}
	b.want(400, "code_invalid", "POST", "/auth/verify", verify) // код одноразовый

	other := s.browser(t)
	other.want(409, "email_taken", "POST", "/auth/register", reg)
	other.want(409, "nickname_taken", "POST", "/auth/register", object{"email": "b@example.com", "password": "password1", "nickname": "КИНОМАН"})
	other.want(400, "invalid_input", "POST", "/auth/register", object{"email": "b@example.com", "password": "short", "nickname": "Другой"})
	other.want(400, "invalid_input", "POST", "/auth/register", object{"email": "не почта", "password": "password1", "nickname": "Другой"})
	other.want(401, "invalid_credentials", "POST", "/auth/login", object{"email": "user@example.com", "password": "password2"})
	if u := other.want(200, "", "POST", "/auth/login", reg)["user"].(object); u["id"] != guest["id"] {
		t.Fatal(u)
	}
}

func TestVerificationLimits(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser(t)
	reg := object{"email": "a@example.com", "password": "password1", "nickname": "Первый"}
	b.want(202, "", "POST", "/auth/register", reg)
	first := s.mail.last(t, 1)
	wrong := object{"email": "a@example.com", "code": "нет"}
	for range 5 {
		b.want(400, "code_invalid", "POST", "/auth/verify", wrong)
	}
	b.want(400, "code_expired", "POST", "/auth/verify", object{"email": "a@example.com", "code": first})

	b.want(202, "", "POST", "/auth/register", reg)
	second := s.mail.last(t, 2)
	if _, err := s.db.Exec("UPDATE registrations SET expires_at = now() - interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	b.want(400, "code_expired", "POST", "/auth/verify", object{"email": "a@example.com", "code": second})

	// Две заявки на один ник: второй успевший получает понятный отказ.
	b.want(202, "", "POST", "/auth/register", reg)
	third := s.mail.last(t, 3)
	c := s.browser(t)
	c.want(202, "", "POST", "/auth/register", object{"email": "c@example.com", "password": "password1", "nickname": "первый"})
	fourth := s.mail.last(t, 4)
	b.want(200, "", "POST", "/auth/verify", object{"email": "a@example.com", "code": third})
	c.want(409, "nickname_taken", "POST", "/auth/verify", object{"email": "c@example.com", "code": fourth})
}

func TestResend(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser(t)
	email := object{"email": "a@example.com"}
	before, noReg := b.do("POST", "/api/v1/auth/resend", email)
	if s.mail.count() != 0 {
		t.Fatal("письмо ушло без заявки")
	}

	b.want(202, "", "POST", "/auth/register", object{"email": "a@example.com", "password": "password1", "nickname": "Первый"})
	old := s.mail.last(t, 1)
	for range 5 {
		b.want(400, "code_invalid", "POST", "/auth/verify", object{"email": "a@example.com", "code": "нет"})
	}
	after, withReg := b.do("POST", "/api/v1/auth/resend", email)
	if before.StatusCode != 202 || after.StatusCode != 202 || noReg["email"] != "a@example.com" || withReg["email"] != noReg["email"] || len(noReg) != len(withReg) {
		t.Fatalf("ответы различаются: %d %v, %d %v", before.StatusCode, noReg, after.StatusCode, withReg)
	}
	fresh := s.mail.last(t, 2)

	// Письмо не ушло: ответ тот же, прежний код действует.
	s.mail.mu.Lock()
	s.mail.fail = true
	s.mail.mu.Unlock()
	b.want(202, "", "POST", "/auth/resend", email)
	if old != fresh {
		b.want(400, "code_invalid", "POST", "/auth/verify", object{"email": "a@example.com", "code": old})
	}
	b.want(200, "", "POST", "/auth/verify", object{"email": "a@example.com", "code": fresh})
	b.want(400, "invalid_input", "POST", "/auth/resend", object{"email": "x"})
}

func TestEmailUnavailable(t *testing.T) {
	reg := object{"email": "a@example.com", "password": "password1", "nickname": "Первый"}
	s := newSite(t, func(_ *config.Config, o *app.Options) { o.EmailSender = nil })
	b := s.browser(t)
	b.guest("Гость")
	b.want(503, "email_unavailable", "POST", "/auth/register", reg)
	b.want(503, "email_unavailable", "POST", "/auth/resend", object{"email": "a@example.com"})

	s = newSite(t, nil)
	s.mail.fail = true
	s.browser(t).want(503, "email_unavailable", "POST", "/auth/register", reg)
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM registrations").Scan(&n); err != nil || n != 0 {
		t.Fatal("осталась заявка без письма", n, err)
	}
}

func TestOriginAndProxy(t *testing.T) {
	s := newSite(t, func(c *config.Config, o *app.Options) {
		c.AppBaseURL = "https://kino.example"
		c.TrustProxy = true
		o.Limits.Guest = ratelimit.New(1, time.Hour)
	})
	b := s.browser(t)
	guest := object{"nickname": "Гость"}
	for _, tc := range []struct {
		origin, forwarded string
		status            int
	}{
		{"https://evil.example", "1.1.1.1", 400},
		{"null", "1.1.1.1", 400},
		{"https://kino.example", "1.1.1.1", 201},
		{s.url, "9.9.9.9, 1.1.1.1", 429}, // подделанное начало списка не помогает
		{s.url, "2.2.2.2", 201},
		{s.url, "2001:db8:1:2::1", 201},
		{s.url, "2001:db8:1:2::2", 429}, // тот же абонент
	} {
		resp, out := b.do("POST", "/api/v1/auth/guest", guest, "Origin", tc.origin, "X-Forwarded-For", tc.forwarded)
		if resp.StatusCode != tc.status {
			t.Fatalf("%+v: %d %v", tc, resp.StatusCode, out)
		}
		for _, c := range resp.Cookies() {
			if !c.Secure {
				t.Fatal("на https cookie должна быть Secure")
			}
		}
	}

	s = newSite(t, func(_ *config.Config, o *app.Options) { o.Limits.Guest = ratelimit.New(1, time.Hour) })
	b = s.browser(t)
	b.do("POST", "/api/v1/auth/guest", guest, "X-Forwarded-For", "1.1.1.1")
	if resp, _ := b.do("POST", "/api/v1/auth/guest", guest, "X-Forwarded-For", "2.2.2.2"); resp.StatusCode != 429 {
		t.Fatal("X-Forwarded-For учтён без доверенного прокси")
	}
}

func TestSearch(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser(t)
	b.want(401, "unauthorized", "GET", "/movies/search?q=xx", nil)
	b.guest("Гость")
	b.want(400, "invalid_input", "GET", "/movies/search?q=a", nil)
	movies := b.want(200, "", "GET", "/movies/search?q=%D1%82%D1%91%D0%BC%D0%BD%D1%8B%D0%B9", nil)["movies"].([]any)
	if len(movies) != 2 || movies[0].(object)["year"] != 2008.0 || movies[0].(object)["poster_path"] != nil {
		t.Fatal(movies)
	}
	if empty := b.want(200, "", "GET", "/movies/search?q=zzzz", nil)["movies"].([]any); len(empty) != 0 {
		t.Fatal(empty)
	}
	s.tmdb.Down.Store(true)
	b.want(502, "tmdb_unavailable", "GET", "/movies/search?q=xx", nil)
}

func TestWebFiles(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("ГЛАВНАЯ"), 0o644)
	os.WriteFile(filepath.Join(dir, "assets", "a.js"), []byte("код"), 0o644)
	s := newSite(t, func(c *config.Config, _ *app.Options) { c.WebDir = dir })
	for path, want := range map[string]string{
		"/": "200 ГЛАВНАЯ no-cache", "/game/123": "200 ГЛАВНАЯ no-cache", "/index.html": "200 ГЛАВНАЯ no-cache",
		"/assets/a.js": "200 код public, max-age=31536000, immutable", "/assets/": "404", "/assets/old.js": "404",
		"/../../etc/passwd": "200 ГЛАВНАЯ no-cache",
	} {
		resp, err := http.Get(s.url + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		got := "404"
		if resp.StatusCode == 200 {
			got = "200 " + string(body) + " " + resp.Header.Get("Cache-Control")
		}
		if got != want {
			t.Errorf("%s: %q, ожидалось %q", path, got, want)
		}
	}
}

// --- WebSocket ---

// socket читает в фоне, поэтому, как браузер, сразу отвечает на ping.
type socket struct {
	t        *testing.T
	ws       *websocket.Conn
	id       string
	frozen   atomic.Bool // телефон свёрнут: на ping не отвечает
	incoming chan incoming
}

type incoming struct {
	data []byte
	err  error
}

func (c *socket) readLoop() {
	pong := c.ws.PingHandler()
	c.ws.SetPingHandler(func(data string) error {
		if c.frozen.Load() {
			return nil
		}
		return pong(data)
	})
	for {
		_, data, err := c.ws.ReadMessage()
		c.incoming <- incoming{data, err}
		if err != nil {
			return
		}
	}
}

func (c *socket) read(out any) error {
	select {
	case in := <-c.incoming:
		if in.err != nil {
			return in.err
		}
		return json.Unmarshal(in.data, out)
	case <-time.After(5 * time.Second):
		return errors.New("сообщение не пришло")
	}
}

func (b *browser) dial(origin string) (*websocket.Conn, *http.Response, error) {
	dialer := websocket.Dialer{Jar: b.http.Jar, HandshakeTimeout: 5 * time.Second}
	return dialer.Dial("ws"+strings.TrimPrefix(b.site.url, "http")+"/api/v1/ws", http.Header{"Origin": {origin}})
}

func (b *browser) connect() (*socket, object) { return b.open(false) }

func (b *browser) open(frozen bool) (*socket, object) {
	b.t.Helper()
	ws, _, err := b.dial(b.site.url)
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { ws.Close() })
	c := &socket{t: b.t, ws: ws, incoming: make(chan incoming, 1000)}
	c.frozen.Store(frozen)
	go c.readLoop()
	hello := c.expect("hello")
	c.id = hello["user"].(object)["id"].(string)
	return c, hello
}

func (c *socket) send(kind string, payload object) {
	c.t.Helper()
	if err := c.ws.WriteJSON(object{"type": kind, "payload": payload}); err != nil {
		c.t.Fatal(err)
	}
}

func (c *socket) expect(kind string) object {
	c.t.Helper()
	var msg struct {
		Type    string
		Payload object
	}
	if err := c.read(&msg); err != nil {
		c.t.Fatalf("ожидалось %s: %v", kind, err)
	}
	if msg.Type != kind {
		c.t.Fatalf("ожидалось %s, пришло %s %v", kind, msg.Type, msg.Payload)
	}
	return msg.Payload
}

// confirm даёт клиенту время ответить на ping сервера.
func (c *socket) confirm() { time.Sleep(300 * time.Millisecond) }

func (c *socket) expectClose(code int) {
	c.t.Helper()
	var msg any
	if err := c.read(&msg); !websocket.IsCloseError(err, code) {
		c.t.Fatalf("ожидалось закрытие %d, получено %v %v", code, msg, err)
	}
}

func currentMovie(game object) int {
	chain := game["chain"].([]any)
	return int(chain[len(chain)-1].(object)["movie"].(object)["id"].(float64))
}

// startMatch возвращает сначала того, кто ходит.
func startMatch(t *testing.T, s *site) (active, waiting *socket, game object, browsers map[string]*browser) {
	t.Helper()
	s.waitStartPool(t)
	b1, b2 := s.browser(t), s.browser(t)
	b1.guest("Аня")
	b2.guest("Боря")
	c1, hello := b1.connect()
	if hello["game"] != nil || hello["last_result"] != nil || hello["searching"] != false {
		t.Fatal(hello)
	}
	c2, _ := b2.connect()
	c1.send("find_match", object{})
	c1.expect("search_started")
	c2.send("find_match", object{})
	c2.expect("search_started")
	game = c1.expect("game_started")["game"].(object)
	c2.expect("game_started")
	browsers = map[string]*browser{c1.id: b1, c2.id: b2}
	if game["current_turn_user_id"] == c1.id {
		return c1, c2, game, browsers
	}
	return c2, c1, game, browsers
}

func TestFullGame(t *testing.T) {
	s := newSite(t, nil)
	active, waiting, game, browsers := startMatch(t, s)
	first := game["chain"].([]any)[0].(object)
	if first["player_id"] != nil || len(first["links"].([]any)) != 0 || game["hint"] != nil || game["move_checking"] != false || game["turn_duration_ms"] != 30000.0 {
		t.Fatal(game)
	}
	if left := game["turn_remaining_ms"].(float64); left < 28000 || left > 30000 {
		t.Fatal(left)
	}

	active.send("request_hint", object{})
	hint := active.expect("hint_revealed")
	if len(hint["persons"].([]any)) == 0 || hint["hints_left"] != 1.0 || int(hint["movie_id"].(float64)) != currentMovie(game) {
		t.Fatal(hint)
	}
	_, unrelated := s.tmdb.Neighbours(currentMovie(game))
	active.send("make_move", object{"movie_id": unrelated[0]})
	if r := active.expect("move_rejected"); r["reason"] != "not_connected" || r["movie"].(object)["title"] == "" || r["message"] == "" {
		t.Fatal(r)
	}
	active.send("make_move", object{"movie_id": 424242})
	if r := active.expect("move_rejected"); r["reason"] != "movie_not_found" || r["movie"] != nil {
		t.Fatal(r)
	}
	active.send("skip_turn", object{})
	mine, theirs := active.expect("turn_update"), waiting.expect("turn_update")
	if mine["event"] != "skip" || mine["game"].(object)["hint"] == nil || theirs["game"].(object)["hint"] != nil {
		t.Fatal("подсказка должна быть только у владельца")
	}
	active, waiting = waiting, active

	used := map[int]bool{currentMovie(game): true}
	moves := 0
	for range int(game["link_limit"].(float64)) { // дальше один и тот же человек связать уже не сможет
		next := 0
		connected, _ := s.tmdb.Neighbours(currentMovie(game))
		for _, id := range connected {
			if !used[id] {
				next = id
				break
			}
		}
		if next == 0 {
			break
		}
		used[next] = true
		active.send("make_move", object{"movie_id": next})
		update := active.expect("turn_update")
		waiting.expect("turn_update")
		game = update["game"].(object)
		last := game["chain"].([]any)[moves+1].(object)
		if update["event"] != "move" || currentMovie(game) != next || last["player_id"] != active.id || len(last["links"].([]any)) == 0 || game["current_turn_user_id"] != waiting.id {
			t.Fatal(update)
		}
		moves++
		active, waiting = waiting, active
	}
	if moves == 0 {
		t.Fatal("не сделано ни одного хода")
	}

	active.send("leave_game", object{})
	for _, c := range []*socket{active, waiting} {
		if end := c.expect("game_ended"); end["winner_id"] != waiting.id || end["reason"] != "surrender" || end["game"] == nil {
			t.Fatal(end)
		}
	}
	// К моменту game_ended статистика уже в базе.
	if u := browsers[waiting.id].want(200, "", "GET", "/me", nil)["user"].(object); u["wins"] != 1.0 || u["losses"] != 0.0 {
		t.Fatal(u)
	}
	if u := browsers[active.id].want(200, "", "GET", "/me", nil)["user"].(object); u["wins"] != 0.0 || u["losses"] != 1.0 {
		t.Fatal(u)
	}
	var status, winner string
	var saved, valid int
	err := s.db.QueryRow(`SELECT status, winner_id, (SELECT count(*) FROM game_moves), (SELECT count(*) FROM game_moves WHERE is_valid)
		FROM game_sessions`).Scan(&status, &winner, &saved, &valid)
	if err != nil || status != "finished" || winner != waiting.id || saved != moves+4 || valid != moves {
		t.Fatal(status, winner, saved, valid, err)
	}
}

func TestSocketTimeoutReconnectAndEviction(t *testing.T) {
	s := newSite(t, func(c *config.Config, _ *app.Options) { c.TurnDuration = 1500 * time.Millisecond })
	active, waiting, game, browsers := startMatch(t, s)

	second, hello := browsers[active.id].connect() // вторая вкладка
	active.expectClose(4001)
	if g, ok := hello["game"].(object); !ok || g["session_id"] != game["session_id"] {
		t.Fatal(hello)
	}
	second.ws.Close()
	if st := waiting.expect("player_status"); st["player_id"] != active.id || st["connected"] != false {
		t.Fatal(st)
	}
	if end := waiting.expect("game_ended"); end["winner_id"] != waiting.id || end["reason"] != "timeout" {
		t.Fatal(end)
	}
	third, hello := browsers[active.id].open(true)
	result, ok := hello["last_result"].(object)
	if !ok || hello["game"] != nil || result["winner_id"] != waiting.id || result["reason"] != "timeout" || hello["user"].(object)["losses"] != 1.0 {
		t.Fatal(hello)
	}
	third.ws.Close() // клиент не подтвердил получение: итог остаётся
	fourth, hello := browsers[active.id].connect()
	if hello["last_result"] == nil {
		t.Fatal("итог забыт без подтверждения")
	}
	fourth.confirm()
	fourth.ws.Close()
	if _, hello := browsers[active.id].connect(); hello["last_result"] != nil {
		t.Fatal("итог отдан дважды")
	}
}

func TestSocketRefusalsAndBadMessages(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser(t)
	if _, resp, err := b.dial(s.url); err == nil || resp == nil || resp.StatusCode != 401 {
		t.Fatal("вход без сессии", err)
	}
	b.guest("Гость")
	if _, resp, err := b.dial("https://evil.example"); err == nil || resp == nil || resp.StatusCode != 400 {
		t.Fatal("вход с чужого сайта", err)
	}
	c, _ := b.connect()
	for _, raw := range []string{"мусор", `{"type":"nope"}`, `{"type":"make_move"}`, `{"type":"make_move","payload":{"movie_id":"1"}}`} {
		c.ws.WriteMessage(websocket.TextMessage, []byte(raw))
		if e := c.expect("error"); e["code"] != "bad_message" {
			t.Fatal(raw, e)
		}
	}
	c.send("skip_turn", nil)
	if e := c.expect("error"); e["code"] != "no_game" {
		t.Fatal(e)
	}
	for range 40 {
		c.send("cancel_search", nil)
	}
	limited := false
	for range 40 {
		var msg struct {
			Type    string
			Payload object
		}
		if err := c.read(&msg); err != nil {
			t.Fatal(err)
		}
		limited = limited || msg.Payload["code"] == "rate_limited"
	}
	if !limited {
		t.Fatal("частота сообщений не ограничена")
	}
}

func TestStartWithoutMovies(t *testing.T) {
	s := newSite(t, func(c *config.Config, _ *app.Options) { c.TMDbBaseURL = "http://127.0.0.1:1/3" })
	var sockets []*socket
	for _, name := range []string{"Аня", "Боря"} {
		b := s.browser(t)
		b.guest(name)
		c, _ := b.connect()
		c.send("find_match", nil)
		c.expect("search_started")
		sockets = append(sockets, c)
	}
	for _, c := range sockets {
		c.expect("search_cancelled")
		if e := c.expect("error"); e["message"] == "" {
			t.Fatal(e)
		}
	}
}

func TestShutdownAndCrashRecovery(t *testing.T) {
	s := newSite(t, nil)
	active, waiting, _, _ := startMatch(t, s)
	s.stop(t)
	for _, c := range []*socket{active, waiting} {
		if end := c.expect("game_ended"); end["winner_id"] != nil || end["reason"] != "cancelled" {
			t.Fatal(end)
		}
		c.expectClose(websocket.CloseGoingAway)
	}
	statuses := func() string {
		var out string
		if err := s.db.QueryRow("SELECT string_agg(status::text || ':' || (ended_at IS NOT NULL), ',') FROM game_sessions").Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := statuses(); got != "cancelled:true" {
		t.Fatal(got)
	}
	// Имитация падения: игра осталась незаконченной, новый процесс её закрывает.
	if _, err := s.db.Exec("UPDATE game_sessions SET status = 'in_progress', ended_at = NULL"); err != nil {
		t.Fatal(err)
	}
	a, err := app.New(context.Background(), s.cfg, app.Options{EmailSender: s.mail, BcryptCost: bcrypt.MinCost})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown(context.Background(), func(context.Context) error { return nil })
	if got := statuses(); got != "cancelled:true" {
		t.Fatal(got)
	}
}
