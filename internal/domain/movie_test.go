package domain

import (
	"reflect"
	"testing"
)

func TestSharedPeople(t *testing.T) {
	prev := &MovieDetails{People: []Person{
		{ID: 1, Name: "Режиссёр", Role: RoleDirector},
		{ID: 1, Name: "Режиссёр", Role: RoleActor},
		{ID: 2, Name: "Актёр", Role: RoleActor},
		{ID: 3, Name: "Тёзка", Role: RoleActor},
	}}
	next := &MovieDetails{People: []Person{
		{ID: 2, Name: "Актёр", Role: RoleDirector}, // роль другая, но человек тот же
		{ID: 1, Name: "Режиссёр", Role: RoleComposer},
		{ID: 1, Name: "Режиссёр", Role: RoleActor},
		{ID: 4, Name: "Тёзка", Role: RoleActor}, // имя совпало, человек другой
	}}
	want := []Person{
		{ID: 2, Name: "Актёр", Role: RoleDirector},
		{ID: 1, Name: "Режиссёр", Role: RoleActor},
	}
	if got := SharedPeople(prev, next); !reflect.DeepEqual(got, want) {
		t.Fatalf("получено %v, ожидалось %v", got, want)
	}
	if got := SharedPeople(prev, &MovieDetails{}); got == nil || len(got) != 0 {
		t.Fatalf("без общих людей нужен пустой список, получено %v", got)
	}
}

func TestMainLink(t *testing.T) {
	keanu := Person{ID: 1, Name: "Киану Ривз", Role: RoleActor}
	fishburne := Person{ID: 2, Name: "Лоренс Фишбёрн", Role: RoleActor}
	stunt := Person{ID: 3, Name: "Чад Стахелски", Role: RoleActor}
	director := Person{ID: 3, Name: "Чад Стахелски", Role: RoleDirector}
	extra := func(id int) Person { return Person{ID: id, Role: RoleActor} }

	matrix := &MovieDetails{People: []Person{keanu, fishburne, extra(10), extra(11), extra(12), stunt}}
	wick3 := &MovieDetails{People: []Person{director, keanu, extra(20), fishburne}}
	wick4 := &MovieDetails{People: []Person{director, keanu, extra(21), extra(22), fishburne}}
	constantine := &MovieDetails{People: []Person{keanu, extra(30), stunt}}
	other := &MovieDetails{People: []Person{extra(40), stunt, extra(41)}}
	for name, tc := range map[string]struct {
		prev, next *MovieDetails
		want       int
	}{
		"каскадёр не главнее звезды":             {matrix, constantine, 1},
		"режиссёр не главнее первой роли":        {wick3, wick4, 1},
		"звезды нет, связывает тот, кто остался": {matrix, other, 3},
	} {
		if got, ok := firstLink(tc.prev, tc.next, 0); !ok || got.ID != tc.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// Звезда первого фильма с эпизодом во втором важнее, чем актёр, незаметный в обоих.
	crowd := func(star, minor int) *MovieDetails {
		m := &MovieDetails{}
		for i := range 31 {
			p := extra(1000 + star*100 + i)
			switch i {
			case star:
				p = extra(50)
			case minor:
				p = extra(51)
			}
			m.People = append(m.People, p)
		}
		return m
	}
	if got, _ := firstLink(crowd(0, 14), crowd(29, 14), 0); got.ID != 50 {
		t.Errorf("звезда с эпизодом проиграла незаметному актёру: %+v", got)
	}
	// Порядок фильмов не меняет связь, даже когда люди равны.
	left := &MovieDetails{People: []Person{extra(60), extra(61)}}
	right := &MovieDetails{People: []Person{extra(61), extra(60)}}
	there, _ := firstLink(left, right, 0)
	back, _ := firstLink(right, left, 0)
	if there.ID != back.ID {
		t.Errorf("туда %d, обратно %d", there.ID, back.ID)
	}
	if _, ok := firstLink(matrix, &MovieDetails{People: []Person{extra(99)}}, 0); ok {
		t.Error("общих людей нет, а связь нашлась")
	}
}

func TestNextLinkKeepsCurrentStar(t *testing.T) {
	keanu := Person{ID: 1, Name: "Киану Ривз", Role: RoleActor}
	hanks := Person{ID: 2, Name: "Том Хэнкс", Role: RoleActor}
	stunt := Person{ID: 3, Name: "Чад Стахелски", Role: RoleActor}
	extra := func(id int) Person { return Person{ID: id, Role: RoleActor} }
	toys4 := &MovieDetails{People: []Person{hanks, extra(10), extra(11), keanu}}
	toys5 := &MovieDetails{People: []Person{hanks, extra(12), extra(13), keanu}}
	crowd := []Person{}
	for i := range 20 {
		crowd = append(crowd, extra(100+i))
	}
	matrix := &MovieDetails{People: append([]Person{keanu}, append(crowd, stunt)...)}
	wick := &MovieDetails{People: []Person{keanu, stunt}}
	for name, tc := range map[string]struct {
		prev, next *MovieDetails
		last, want int
	}{
		"цепочка только началась":              {toys4, toys5, 0, 2},
		"шли через Киану, он и остаётся":       {toys4, toys5, 1, 1},
		"прошлой связи в новом фильме нет":     {toys4, toys5, 99, 2},
		"каскадёр из конца титров не остаётся": {wick, matrix, 3, 1},
	} {
		if got, ok := firstLink(tc.prev, tc.next, tc.last); !ok || got.ID != tc.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func firstLink(prev, next *MovieDetails, last int) (Person, bool) {
	links := Links(prev, next, last)
	if len(links) == 0 {
		return Person{}, false
	}
	return links[0], true
}

func TestLinksReturnsEveryone(t *testing.T) {
	a := &MovieDetails{People: []Person{{ID: 9, Role: RoleActor}, {ID: 1, Role: RoleActor}, {ID: 2, Role: RoleActor}}}
	b := &MovieDetails{People: []Person{{ID: 2, Role: RoleActor}, {ID: 1, Role: RoleActor}, {ID: 8, Role: RoleActor}, {ID: 9, Role: RoleActor}}}
	var ids []int
	for _, p := range Links(a, b, 0) {
		ids = append(ids, p.ID)
	}
	if !reflect.DeepEqual(ids, []int{2, 1, 9}) {
		t.Fatalf("нужны все общие, от заметных: %v", ids)
	}
}
