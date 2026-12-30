package domain

import (
	"cmp"
	"errors"
	"slices"
	"time"
)

var (
	ErrMovieNotFound = errors.New("movie not found")
	// ErrMovieUncheckable: источник фильмов работает, но именно этот фильм не отдаёт.
	ErrMovieUncheckable = errors.New("movie cannot be checked")
	ErrNoStartMovie     = errors.New("start movie pool is empty")
)

type Movie struct {
	ID            int
	Title         string
	OriginalTitle string
	PosterPath    string
	ReleaseDate   time.Time // нулевое время, если дата неизвестна
	Overview      string
	Popularity    float64
	VoteAverage   float64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// MovieDetails это фильм вместе с людьми. Один человек может встретиться
// несколько раз, если у него несколько ролей.
type MovieDetails struct {
	Movie
	People []Person
}

func (m *MovieDetails) HasCast() bool {
	for _, p := range m.People {
		if p.Role == RoleActor {
			return true
		}
	}
	return false
}

// SharedPeople возвращает людей, связывающих два фильма, без повторов.
// Если роль у человека в фильмах разная, берётся роль из next.
func SharedPeople(prev, next *MovieDetails) []Person {
	type personRole struct {
		id   int
		role Role
	}
	ids := map[int]bool{}
	roles := map[personRole]bool{}
	for _, p := range prev.People {
		ids[p.ID] = true
		roles[personRole{p.ID, p.Role}] = true
	}
	links := []Person{}
	index := map[int]int{}
	for _, p := range next.People {
		if !ids[p.ID] {
			continue
		}
		i, seen := index[p.ID]
		if !seen {
			index[p.ID] = len(links)
			links = append(links, p)
			continue
		}
		sameNow := roles[personRole{p.ID, p.Role}]
		sameBefore := roles[personRole{p.ID, links[i].Role}]
		if sameNow && !sameBefore {
			links[i] = p
		}
	}
	return links
}

// Чем меньше, тем заметнее человек в фильме. У актёра это место в титрах, а
// режиссёр и композитор стоят наравне с актёром на этом месте.
const (
	directorBilling = 2
	composerBilling = 8
)

func billing(m *MovieDetails) map[int]int {
	places := map[int]int{}
	actors := 0
	for _, p := range m.People {
		place := directorBilling
		switch p.Role {
		case RoleActor:
			place = actors
			actors++
		case RoleComposer:
			place = composerBilling
		}
		if known, ok := places[p.ID]; !ok || place < known {
			places[p.ID] = place
		}
	}
	return places
}

// starBilling: актёр с местом в титрах до этого считается заметным.
const starBilling = 10

// Links возвращает всех, кто связывает два фильма, от самого заметного. Первый и есть
// лицо связи: «Джона Уика» и «Матрицу» связывает Киану Ривз, а не каскадёр из титров.
// Если заметный актёр last связал прошлую пару, первым остаётся он. last = 0: связи не было.
func Links(prev, next *MovieDetails, last int) []Person {
	links := SharedPeople(prev, next)
	before, after := billing(prev), billing(next)
	// Места перемножаются, а не складываются: звезда с эпизодом в другом фильме
	// заметнее того, кто в обоих фильмах в середине титров.
	weight := func(p Person) int {
		if p.ID == last && p.Role == RoleActor && before[p.ID] < starBilling && after[p.ID] < starBilling {
			return 0
		}
		return (before[p.ID] + 1) * (after[p.ID] + 1)
	}
	slices.SortFunc(links, func(a, b Person) int {
		return cmp.Or(cmp.Compare(weight(a), weight(b)), cmp.Compare(a.ID, b.ID))
	})
	return links
}
