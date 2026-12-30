package app_test

import (
	"cinerdle-back/internal/app"
	"cinerdle-back/pkg/config"
	"testing"
	"time"
)

func TestLeavingPageOverSocket(t *testing.T) {
	s := newSite(t, func(c *config.Config, _ *app.Options) { c.PageReturn = time.Second })
	active, waiting, game, browsers := startMatch(t, s)
	if v, ok := game["page_return_in_ms"]; !ok || v != nil || game["page_warnings_left"] != 1.0 {
		t.Fatal(game)
	}
	page := func(c *socket, visible any) { c.send("page_state", object{"visible": visible}) }
	page(active, "да")
	if e := active.expect("error"); e["code"] != "bad_message" {
		t.Fatal(e)
	}
	active.send("page_state", object{})
	active.expect("error")

	// Частые переключения не упираются в общий лимит сообщений.
	for range 60 {
		page(active, true)
	}
	page(active, false)
	page(active, true)
	if w := active.expect("page_warning"); w["warnings_left"] != 0.0 || len(w) != 1 {
		t.Fatal(w)
	}

	page(waiting, true)
	page(waiting, false)
	waiting.ws.Close()
	active.expect("player_status")
	back, hello := browsers[waiting.id].connect()
	active.expect("player_status")
	if left, ok := hello["game"].(object)["page_return_in_ms"].(float64); !ok || left <= 0 || left > 1000 {
		t.Fatal(hello["game"])
	}
	for _, c := range []*socket{active, back} {
		if end := c.expect("game_ended"); end["reason"] != "left_page" || end["winner_id"] != active.id {
			t.Fatal(end)
		}
	}
	if u := browsers[waiting.id].want(200, "", "GET", "/me", nil)["user"].(object); u["losses"] != 1.0 {
		t.Fatal(u)
	}
	var reason, status string
	if err := s.db.QueryRow("SELECT end_reason, status FROM game_sessions").Scan(&reason, &status); err != nil || reason != "left_page" || status != "finished" {
		t.Fatal(reason, status, err)
	}
}
