package game

import (
	"cinerdle-back/internal/domain"
	"context"
	"strings"
	"testing"
	"time"
)

// endlessMovies: во всех фильмах есть актёр 10, в третьем и четвёртом он второй, в пятом и сотом рядом с ним
// ещё и 20, а в двухсотом только 20.
type endlessMovies struct{ fakeMovies }

func (*endlessMovies) GetMovie(_ context.Context, id int) (*domain.MovieDetails, error) {
	m := &domain.MovieDetails{
		Movie:  domain.Movie{ID: id, Title: "Фильм"},
		People: []domain.Person{{ID: 10, Name: "Киану Ривз", Role: domain.RoleActor}},
	}
	second := domain.Person{ID: 20, Name: "Второй", Role: domain.RoleActor}
	switch id {
	case 5, 100:
		m.People = append(m.People, second)
	case 3, 4:
		m.People = []domain.Person{second, m.People[0]}
	case 200:
		m.People = []domain.Person{second}
	}
	return m, nil
}

func TestPersonLinksOnlyFourTimes(t *testing.T) {
	e := NewEngine(&endlessMovies{}, &fakeStore{}, time.Minute, 3*time.Second, 0)
	a, b := startGame(t, e)
	for i, id := range []int{2, 3, 4, 5} {
		a.MakeMove(id, time.Now())
		g := expect[TurnUpdate](a).Game
		expect[TurnUpdate](b)
		if links := g.Chain[len(g.Chain)-1].Links; len(links) == 0 || links[0].ID != 10 || links[0].Uses != i+1 {
			t.Fatalf("ход %d: связи %+v", i+1, links)
		}
		a, b = b, a
	}
	// Во втором фильме есть и другой общий актёр, но главный по-прежнему Киану.
	for _, id := range []int{6, 100} {
		a.MakeMove(id, time.Now())
		if r := expect[MoveRejected](a); r.Reason != RejectLinksUsedUp || r.Movie == nil || !strings.Contains(r.Message, "Киану Ривз") {
			t.Fatalf("фильм %d, пятый раз подряд: %+v", id, r)
		}
	}
	a.RequestHint(time.Now())
	if h := expect[HintRevealed](a); len(h.Persons) != 1 || h.Persons[0].ID != 20 {
		t.Fatalf("в подсказке не должно быть исчерпанных: %+v", h.Persons)
	}
	a.MakeMove(200, time.Now()) // фильм без Киану, связан вторым актёром
	g := expect[TurnUpdate](a).Game
	if links := g.Chain[len(g.Chain)-1].Links; len(links) != 1 || links[0].ID != 20 || links[0].Uses != 3 { // два прошлых раза рядом с Киану
		t.Fatalf("засчитан не тот: %+v", links)
	}
}

// Ход засчитывается каждому общему человеку, а исчерпанный закрывает фильм даже
// при свежем втором.
func TestEveryoneSharedIsCounted(t *testing.T) {
	e := NewEngine(&endlessMovies{}, &fakeStore{}, time.Minute, 3*time.Second, 0)
	a, b := startGame(t, e)
	for _, id := range []int{3, 4, 5} { // 3, 4 и 5: везде Киану и второй
		a.MakeMove(id, time.Now())
		g := expect[TurnUpdate](a).Game
		expect[TurnUpdate](b)
		links := g.Chain[len(g.Chain)-1].Links
		if id == 5 && (len(links) != 2 || links[0].ID != 10 || links[0].Uses != 3 || links[1].ID != 20 || links[1].Uses != 2) {
			t.Fatalf("засчитаны не все: %+v", links)
		}
		a, b = b, a
	}
}
