package tmdb

import (
	"cinerdle-back/internal/domain"
	"context"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const secretKey = "very-secret-key"

func TestSearchEscapesQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/3/search/movie" || q.Get("query") != "Тор & Локи? #1" || q.Get("language") != "ru-RU" || q.Get("api_key") != secretKey {
			t.Errorf("неверный запрос %s", r.URL)
		}
		w.Write([]byte(`{"results":[
			{"id":1,"title":"Тор","original_title":"Thor","release_date":"2011-04-21","poster_path":"/t.jpg"},
			{"id":2,"title":"Без даты","original_title":"No date","release_date":"","poster_path":null},
			{"id":3,"title":"Взрослый","adult":true}]}`))
	}))
	defer srv.Close()
	movies, err := NewTMDbClient(srv.URL+"/3/", secretKey).SearchMovie(context.Background(), "Тор & Локи? #1")
	if err != nil || len(movies) != 2 {
		t.Fatalf("%v %v", movies, err)
	}
	if movies[0].ReleaseDate.Year() != 2011 || movies[0].PosterPath != "/t.jpg" || !movies[1].ReleaseDate.IsZero() || movies[1].PosterPath != "" {
		t.Fatalf("%+v", movies)
	}
}

func TestGetMovieRoles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/movie/7" || r.URL.Query().Get("append_to_response") != "credits,images" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"id":7,"title":"Семь","credits":{
			"cast":[{"id":2,"name":"Второй","order":1},{"id":1,"name":"Первый","order":0},{"id":1,"name":"Первый","order":5}],
			"crew":[{"id":3,"name":"Режиссёр","job":"Director"},{"id":4,"name":"Композитор","job":"Original Music Composer"},
				{"id":5,"name":"Монтажёр","job":"Editor"},{"id":6,"name":"Песни","job":"Songs"}]}}`))
	}))
	defer srv.Close()
	client := NewTMDbClient(srv.URL, secretKey)
	m, err := client.GetMovie(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range m.People {
		got = append(got, p.Name+":"+string(p.Role))
	}
	if s := strings.Join(got, " "); s != "Режиссёр:director Первый:actor Второй:actor Композитор:composer" {
		t.Fatal(s)
	}
	if _, err := client.GetMovie(context.Background(), 8); !errors.Is(err, domain.ErrMovieNotFound) {
		t.Fatal(err)
	}
}

// На обычном постере напечатаны имена актёров, поэтому нужен постер без языка.
func TestGetMoviePrefersPosterWithoutText(t *testing.T) {
	images := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("include_image_language") != "null" {
			t.Errorf("постеры без языка не запрошены: %s", r.URL.RawQuery)
		}
		w.Write([]byte(`{"id":7,"title":"Семь","poster_path":"/names.jpg","images":{"posters":[` + images + `]}}`))
	}))
	defer srv.Close()
	for images_, want := range map[string]string{
		`{"file_path":"/ru.jpg","iso_639_1":"ru","aspect_ratio":0.667},{"file_path":"/wide.jpg","iso_639_1":null,"aspect_ratio":1.5},{"file_path":"/clean.jpg","iso_639_1":null,"aspect_ratio":0.667}`: "/clean.jpg",
		`{"file_path":"/ru.jpg","iso_639_1":"ru","aspect_ratio":0.667}`: "/names.jpg",
		``: "/names.jpg",
	} {
		images = images_
		m, err := NewTMDbClient(srv.URL, secretKey).GetMovie(context.Background(), 7)
		if err != nil || m.PosterPath != want {
			t.Errorf("%q: %v %v", images_, m, err)
		}
	}
}

func TestRetryAndStatus(t *testing.T) {
	var calls atomic.Int32
	status := http.StatusServiceUnavailable
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 || status == http.StatusUnauthorized {
			w.WriteHeader(status)
		}
		w.Write([]byte(`{"results":[]}`))
	}))
	defer srv.Close()
	client := NewTMDbClient(srv.URL, secretKey)
	if _, err := client.SearchMovie(context.Background(), "x"); err != nil || calls.Load() != 2 {
		t.Fatalf("временная ошибка должна повториться один раз: %v, запросов %d", err, calls.Load())
	}
	calls.Store(0)
	status = http.StatusUnauthorized
	if _, err := client.SearchMovie(context.Background(), "x"); err == nil || calls.Load() != 1 {
		t.Fatalf("ошибка ключа повторяться не должна: %v, запросов %d", err, calls.Load())
	}
}

func TestErrorsDoNotContainKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/search") {
			http.Redirect(w, r, "/elsewhere?"+r.URL.RawQuery, http.StatusFound)
			return
		}
		w.Write([]byte("not json"))
	}))
	client := NewTMDbClient(srv.URL, secretKey)
	_, redirected := client.SearchMovie(context.Background(), "x")
	_, broken := client.GetMovie(context.Background(), 1)
	srv.Close()
	_, refused := client.GetMovie(context.Background(), 1)
	_, badURL := NewTMDbClient("http://bad host", secretKey).GetMovie(context.Background(), 1)
	for _, err := range []error{redirected, broken, refused, badURL} {
		if err == nil || strings.Contains(err.Error(), secretKey) {
			t.Fatalf("ошибка отсутствует или содержит ключ: %v", err)
		}
	}
}

// Соединение зависло: ответ даёт второе, а не таймаут первого.
func TestHungRequestIsHedged(t *testing.T) {
	var calls atomic.Int32
	hung, release := make(chan string, 1), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			hung <- r.RemoteAddr
			<-release
			return
		}
		if r.RemoteAddr == <-hung {
			t.Error("дубль ушёл по зависшему соединению")
		}
		w.Write([]byte(`{"results":[{"id":1,"title":"Тор"}]}`))
	}))
	defer srv.Close()
	defer close(release)
	began := time.Now()
	movies, err := NewTMDbClient(srv.URL, secretKey).SearchMovie(context.Background(), "тор")
	if took := time.Since(began); err != nil || len(movies) != 1 || took > 2*time.Second {
		t.Fatalf("%v %v за %v", movies, err, took)
	}
}

// TMDb сам предлагает HTTP/2, а клиент должен договориться о HTTP/1.1.
func TestSpeaksHTTP1OverTLS(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 1 {
			t.Errorf("протокол %s", r.Proto)
		}
		w.Write([]byte(`{"results":[{"id":1,"title":"Тор"}]}`))
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	http.Get(srv.URL) // общий транспорт уже настроил себя на HTTP/2, как в работающем сервере
	client := NewTMDbClient(srv.URL, secretKey)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	client.httpClient.Transport.(*http.Transport).TLSClientConfig.RootCAs = roots
	if movies, err := client.SearchMovie(context.Background(), "тор"); err != nil || len(movies) != 1 {
		t.Fatalf("%v %v", movies, err)
	}
}
