package tmdb

import (
	"cinerdle-back/internal/domain"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	language       = "ru-RU"
	requestTimeout = 5 * time.Second
	retryDelay     = 300 * time.Millisecond
	// Обычно TMDb отвечает за 0,2-0,4 с, но соединение иногда зависает на секунды.
	// Поэтому молчащий запрос не ждём, а дублируем по другому соединению.
	hedgeDelay      = 700 * time.Millisecond
	maxAttempts     = 3
	maxResponseSize = 8 << 20
)

type TMDbClient struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

func NewTMDbClient(baseURL, apiKey string) *TMDbClient {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// В HTTP/2 дубль ушёл бы в то же зависшее соединение.
	transport.Protocols = new(http.Protocols)
	transport.Protocols.SetHTTP1(true)
	transport.TLSClientConfig = &tls.Config{NextProtos: []string{"http/1.1"}}
	transport.MaxIdleConnsPerHost = 16
	return &TMDbClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		httpClient: &http.Client{
			Timeout:   requestTimeout,
			Transport: transport,
			// Ключ лежит в адресе, поэтому за перенаправлениями не ходим.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

type movieJSON struct {
	ID            int     `json:"id"`
	Title         string  `json:"title"`
	OriginalTitle string  `json:"original_title"`
	PosterPath    string  `json:"poster_path"`
	ReleaseDate   string  `json:"release_date"`
	Overview      string  `json:"overview"`
	Popularity    float64 `json:"popularity"`
	VoteAverage   float64 `json:"vote_average"`
	Adult         bool    `json:"adult"`
}

type listResponse struct {
	Results []movieJSON `json:"results"`
}

type castMember struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	ProfilePath string `json:"profile_path"`
	Order       int    `json:"order"`
}

type crewMember struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	ProfilePath string `json:"profile_path"`
	Job         string `json:"job"`
}

type detailsResponse struct {
	movieJSON
	Credits struct {
		Cast []castMember `json:"cast"`
		Crew []crewMember `json:"crew"`
	} `json:"credits"`
	Images struct {
		Posters []poster `json:"posters"`
	} `json:"images"`
}

type poster struct {
	FilePath    string  `json:"file_path"`
	Language    *string `json:"iso_639_1"`
	AspectRatio float64 `json:"aspect_ratio"`
}

// cleanPoster возвращает лучший постер без надписей или "". На обычных постерах
// напечатаны имена актёров, а в игре это готовый ответ.
func cleanPoster(posters []poster) string {
	for _, p := range posters { // TMDb ставит лучшие первыми
		if p.Language == nil && p.FilePath != "" && p.AspectRatio > 0.6 && p.AspectRatio < 0.75 {
			return p.FilePath
		}
	}
	return ""
}

func (m movieJSON) toDomain() domain.Movie {
	release, _ := time.Parse(time.DateOnly, m.ReleaseDate) // неизвестная дата: нулевое время
	return domain.Movie{
		ID:            m.ID,
		Title:         cmp.Or(m.Title, m.OriginalTitle),
		OriginalTitle: cmp.Or(m.OriginalTitle, m.Title),
		PosterPath:    m.PosterPath,
		ReleaseDate:   release,
		Overview:      m.Overview,
		Popularity:    m.Popularity,
		VoteAverage:   m.VoteAverage,
	}
}

func toMovies(items []movieJSON) []domain.Movie {
	movies := make([]domain.Movie, 0, len(items))
	for _, item := range items {
		if m := item.toDomain(); m.ID > 0 && m.Title != "" && !item.Adult {
			movies = append(movies, m)
		}
	}
	return movies
}

func (tm *TMDbClient) SearchMovie(ctx context.Context, query string) ([]domain.Movie, error) {
	var resp listResponse
	err := tm.get(ctx, "/search/movie", url.Values{"query": {query}, "include_adult": {"false"}}, &resp)
	if err != nil {
		return nil, err
	}
	return toMovies(resp.Results), nil
}

// FamousMovies возвращает страницу самых известных фильмов (по числу оценок).
func (tm *TMDbClient) FamousMovies(ctx context.Context, page int) ([]domain.Movie, error) {
	var resp listResponse
	err := tm.get(ctx, "/discover/movie", url.Values{
		"sort_by": {"vote_count.desc"}, "include_adult": {"false"}, "page": {strconv.Itoa(page)},
	}, &resp)
	if err != nil {
		return nil, err
	}
	return toMovies(resp.Results), nil
}

// GetMovie возвращает фильм с людьми или domain.ErrMovieNotFound.
func (tm *TMDbClient) GetMovie(ctx context.Context, id int) (*domain.MovieDetails, error) {
	var resp detailsResponse
	err := tm.get(ctx, "/movie/"+strconv.Itoa(id), url.Values{
		"append_to_response": {"credits,images"}, "include_image_language": {"null"},
	}, &resp)
	if err != nil {
		return nil, err
	}
	if resp.Adult {
		return nil, domain.ErrMovieNotFound
	}
	details := &domain.MovieDetails{Movie: resp.toDomain()}
	details.PosterPath = cmp.Or(cleanPoster(resp.Images.Posters), details.PosterPath)
	if details.ID != id || details.Title == "" {
		return nil, errors.New("tmdb: в ответе нет данных фильма")
	}

	type key struct {
		id   int
		role domain.Role
	}
	seen := map[key]bool{}
	add := func(id int, name, photo string, role domain.Role) {
		if id <= 0 || name == "" || seen[key{id, role}] {
			return
		}
		seen[key{id, role}] = true
		details.People = append(details.People, domain.Person{ID: id, Name: name, ProfilePath: photo, Role: role})
	}
	addCrew := func(job string, role domain.Role) {
		for _, c := range resp.Credits.Crew {
			if c.Job == job {
				add(c.ID, c.Name, c.ProfilePath, role)
			}
		}
	}
	addCrew("Director", domain.RoleDirector)
	slices.SortStableFunc(resp.Credits.Cast, func(a, b castMember) int { return a.Order - b.Order })
	for _, c := range resp.Credits.Cast {
		add(c.ID, c.Name, c.ProfilePath, domain.RoleActor)
	}
	addCrew("Original Music Composer", domain.RoleComposer)
	return details, nil
}

// Ping проверяет, что TMDb отвечает и принимает ключ. Без повторов.
func (tm *TMDbClient) Ping(ctx context.Context) error {
	_, err := tm.getOnce(ctx, "/configuration", url.Values{"api_key": {tm.apiKey}})
	return err
}

type statusError struct {
	path   string
	status int
}

func (e *statusError) Error() string { return fmt.Sprintf("tmdb %s: HTTP %d", e.path, e.status) }

// get берёт первый удачный ответ. Если запрос молчит дольше hedgeDelay, рядом
// запускается ещё один. После временной ошибки запрос повторяется один раз.
func (tm *TMDbClient) get(ctx context.Context, path string, params url.Values, out any) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // отставшие запросы больше не нужны
	type answer struct {
		body []byte
		err  error
	}
	answers := make(chan answer, maxAttempts)
	started, failed := 0, 0
	launch := func() {
		started++
		go func() {
			body, err := tm.getOnce(ctx, path, params)
			answers <- answer{body, err}
		}()
	}
	params.Set("api_key", tm.apiKey)
	params.Set("language", language)
	launch()
	next := time.NewTimer(hedgeDelay)
	defer next.Stop()
	for {
		select {
		case <-next.C:
			if started < maxAttempts && failed < 2 {
				launch()
				next.Reset(hedgeDelay)
			}
		case a := <-answers:
			if a.err == nil {
				if a.err = json.Unmarshal(a.body, out); a.err == nil {
					return nil
				}
				a.err = fmt.Errorf("tmdb %s: разбор ответа: %w", path, a.err)
			}
			if !temporary(a.err) || ctx.Err() != nil {
				return a.err
			}
			failed++
			if failed >= 2 && failed == started {
				return a.err
			}
			next.Reset(retryDelay)
		}
	}
}

// temporary сообщает, есть ли смысл повторить запрос.
func temporary(err error) bool {
	if errors.Is(err, domain.ErrMovieNotFound) {
		return false
	}
	var se *statusError
	return !errors.As(err, &se) || se.status == http.StatusTooManyRequests || se.status >= 500
}

func (tm *TMDbClient) getOnce(ctx context.Context, path string, params url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tm.baseURL+path+"?"+params.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("tmdb %s: %w", path, withoutURL(err))
	}
	req.Header.Set("Accept", "application/json")
	resp, err := tm.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("tmdb %s: %w", path, withoutURL(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, domain.ErrMovieNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &statusError{path, resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
	if err != nil {
		return nil, fmt.Errorf("tmdb %s: чтение ответа: %w", path, withoutURL(err))
	}
	return body, nil
}

// withoutURL убирает из ошибки адрес запроса: в нём ключ API.
func withoutURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}
