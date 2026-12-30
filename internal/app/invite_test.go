package app_test

import (
	"cinerdle-back/internal/app"
	"cinerdle-back/pkg/config"
	"cinerdle-back/pkg/ratelimit"
	"strings"
	"testing"
	"time"
)

func TestPlayWithFriendByLink(t *testing.T) {
	s := newSite(t, nil)
	s.waitStartPool(t)
	a, b := s.browser(t), s.browser(t)
	a.guest("Аня")
	creator, hello := a.connect()
	if v, ok := hello["invite"]; !ok || v != nil {
		t.Fatal(hello)
	}
	creator.send("create_invite", nil)
	invite := creator.expect("invite_created")["invite"].(object)
	code := invite["code"].(string)
	if left := invite["expires_in_ms"].(float64); left < 1790_000 || left > 1800_000 {
		t.Fatal(invite)
	}
	a.want(200, "", "PATCH", "/me", object{"nickname": "Анна"})

	// Друг ещё не вошёл.
	info := b.want(200, "", "GET", "/invites/"+strings.ToUpper(code), nil)["invite"].(object)
	if info["nickname"] != "Анна" || info["online"] != true || len(info) != 2 {
		t.Fatal(info)
	}
	b.want(404, "invite_not_found", "GET", "/invites/abcdefghijkl", nil)
	b.guest("Боря")
	friend, _ := b.connect()
	friend.send("join_invite", object{"code": "abcdefghijkl"})
	if e := friend.expect("error"); e["code"] != "invite_not_found" || e["message"] == "" {
		t.Fatal(e)
	}
	friend.send("join_invite", object{})
	if e := friend.expect("error"); e["code"] != "bad_message" {
		t.Fatal(e)
	}
	friend.send("join_invite", object{"code": code})
	creator.expect("game_started")
	friend.expect("game_started")
	b.want(404, "invite_not_found", "GET", "/invites/"+code, nil)

	friend.send("leave_game", nil)
	if end := creator.expect("game_ended"); end["winner_id"] != creator.id {
		t.Fatal(end)
	}
	if u := a.want(200, "", "GET", "/me", nil)["user"].(object); u["wins"] != 1.0 {
		t.Fatal(u)
	}
}

func TestInviteMessages(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser(t)
	b.guest("Аня")
	c, _ := b.connect()
	c.send("create_invite", nil)
	code := c.expect("invite_created")["invite"].(object)["code"]
	again, hello := b.connect()
	if inv, ok := hello["invite"].(object); !ok || inv["code"] != code {
		t.Fatal(hello)
	}
	again.send("join_invite", object{"code": code})
	if e := again.expect("error"); e["code"] != "own_invite" {
		t.Fatal(e)
	}
	again.send("cancel_invite", nil)
	if r := again.expect("invite_cancelled"); r["reason"] != "cancelled" {
		t.Fatal(r)
	}
	limited := false
	for range 12 {
		again.send("create_invite", nil)
		var msg struct {
			Type    string
			Payload object
		}
		if err := again.read(&msg); err != nil {
			t.Fatal(err)
		}
		limited = limited || msg.Payload["code"] == "rate_limited"
	}
	if !limited {
		t.Fatal("создание приглашений не ограничено")
	}
}

func TestInviteGuessingIsLimited(t *testing.T) {
	s := newSite(t, func(_ *config.Config, o *app.Options) { o.Limits.Invite = ratelimit.New(3, time.Hour) })
	b := s.browser(t)
	b.want(404, "invite_not_found", "GET", "/invites/a", nil)
	b.want(404, "invite_not_found", "GET", "/invites/b", nil)
	b.guest("Боря")
	c, _ := b.connect()
	c.send("join_invite", object{"code": "c"}) // лимит общий для REST и WebSocket
	if e := c.expect("error"); e["code"] != "invite_not_found" {
		t.Fatal(e)
	}
	c.send("join_invite", object{"code": "d"})
	if e := c.expect("error"); e["code"] != "rate_limited" {
		t.Fatal(e)
	}
	b.want(429, "rate_limited", "GET", "/invites/e", nil)
}

func TestFriendWaitsForFrozenPhone(t *testing.T) {
	s := newSite(t, nil)
	s.waitStartPool(t)
	a, b := s.browser(t), s.browser(t)
	a.guest("Аня")
	b.guest("Боря")
	creator, _ := a.connect()
	creator.send("create_invite", nil)
	code := creator.expect("invite_created")["invite"].(object)["code"].(string)
	friend, _ := b.connect()
	creator.frozen.Store(true)
	friend.send("join_invite", object{"code": code})
	if e := friend.expect("error"); e["code"] != "invite_away" {
		t.Fatal(e)
	}
	if info := b.want(200, "", "GET", "/invites/"+code, nil)["invite"].(object); info["online"] != false {
		t.Fatal(info)
	}
	back, hello := a.connect() // создатель развернул браузер
	if inv, ok := hello["invite"].(object); !ok || inv["code"] != code {
		t.Fatal(hello)
	}
	friend.send("join_invite", object{"code": code})
	friend.expect("game_started")
	back.expect("game_started")
}
