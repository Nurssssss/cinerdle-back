package app_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestMovieCatalog(t *testing.T) {
	s := newSite(t, nil)
	get := func(etag string) *http.Response {
		req, _ := http.NewRequest("GET", s.url+"/api/v1/movies/catalog", nil)
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		resp, err := http.DefaultClient.Do(req) // gzip клиент распакует сам
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	var rows [][5]any
	var etag string
	for deadline := time.Now().Add(10 * time.Second); len(rows) == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("список не собрался")
		}
		resp := get("")
		if err := json.NewDecoder(resp.Body).Decode(&rows); err != nil || resp.StatusCode != 200 {
			t.Fatal(resp.StatusCode, err)
		}
		resp.Body.Close()
		etag = resp.Header.Get("ETag")
	}
	seen := map[any]bool{}
	for _, row := range rows {
		if seen[row[0]] || row[1] == "" {
			t.Fatalf("повтор или пустое название: %v", row)
		}
		seen[row[0]] = true
	}
	resp := get(etag)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotModified {
		t.Fatalf("тот же список скачивается заново: %d", resp.StatusCode)
	}
}
