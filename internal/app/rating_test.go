package app_test

import "testing"

func ratings(t *testing.T, end object) map[string][2]float64 {
	t.Helper()
	list, _ := end["ratings"].([]any)
	out := map[string][2]float64{}
	for _, item := range list {
		r := item.(object)
		out[r["player_id"].(string)] = [2]float64{r["before"].(float64), r["after"].(float64)}
	}
	if len(out) != 2 {
		t.Fatal("нет изменения рейтинга", end)
	}
	return out
}

// Помощь и рейтинг через настоящие WebSocket и базу.
func TestHelpAndRatingOverSocket(t *testing.T) {
	s := newSite(t, nil)
	active, waiting, game, browsers := startMatch(t, s)
	for _, p := range game["players"].([]any) {
		p := p.(object)
		if p["rating"] != 1000.0 || p["hints_left"] != 2.0 || p["time_left"] != 1.0 || p["skips_left"] != 1.0 || p["blocks_left"] != 1.0 {
			t.Fatal(p)
		}
	}
	if blocked, ok := game["blocked"]; !ok || blocked != nil || game["block_remaining_ms"] != 0.0 {
		t.Fatal(game)
	}

	active.send("use_time", object{})
	update := active.expect("turn_update")
	waiting.expect("turn_update")
	if left := update["game"].(object)["turn_remaining_ms"].(float64); update["event"] != "time" || left < 42000 || left > 45000 {
		t.Fatal(update)
	}
	active.send("use_time", nil)
	if e := active.expect("error"); e["code"] != "no_time" {
		t.Fatal(e)
	}
	waiting.send("use_block", nil)
	if e := waiting.expect("error"); e["code"] != "block_unavailable" {
		t.Fatal(e)
	}

	connected, _ := s.tmdb.Neighbours(currentMovie(game))
	active.send("make_move", object{"movie_id": connected[0]})
	game = active.expect("turn_update")["game"].(object)
	waiting.expect("turn_update")
	if left := game["block_remaining_ms"].(float64); left < 8000 || left > 10000 {
		t.Fatal(left)
	}
	active.send("use_block", nil)
	update = waiting.expect("turn_update")
	active.expect("turn_update")
	chain := update["game"].(object)["chain"].([]any)
	main := chain[len(chain)-1].(object)["links"].([]any)[0].(object)
	blocked, _ := update["game"].(object)["blocked"].(object)
	if update["event"] != "block" || blocked["id"] != main["id"] || blocked["name"] != main["name"] || blocked["role"] == nil {
		t.Fatal(update)
	}
	active.send("use_block", nil)
	if e := active.expect("error"); e["code"] != "no_blocks" {
		t.Fatal(e)
	}

	waiting.send("leave_game", nil)
	var end object
	for _, c := range []*socket{active, waiting} {
		end = c.expect("game_ended")
		got := ratings(t, end)
		if got[active.id] != [2]float64{1000, 1016} || got[waiting.id] != [2]float64{1000, 984} {
			t.Fatal(got)
		}
	}
	for id, after := range ratings(t, end) {
		if u := browsers[id].want(200, "", "GET", "/me", nil)["user"].(object); u["rating"] != after[1] {
			t.Fatal("в базе не то, что в game_ended", u, after)
		}
	}
	var helps int
	if err := s.db.QueryRow("SELECT count(*) FROM game_moves WHERE move_type IN ('time', 'block')").Scan(&helps); err != nil || helps != 2 {
		t.Fatal(helps, err)
	}
	// hello после партии несёт новый рейтинг.
	if _, hello := browsers[active.id].connect(); hello["user"].(object)["rating"] != 1016.0 {
		t.Fatal(hello)
	}
}
