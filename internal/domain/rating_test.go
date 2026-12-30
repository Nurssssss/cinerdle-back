package domain

import "testing"

func TestElo(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		winner, loser           int
		winnerAfter, loserAfter int
	}{
		{"равные", 1000, 1000, 1016, 984},
		{"сильный обыграл слабого", 1400, 1000, 1403, 997},
		{"слабый обыграл сильного", 1000, 1400, 1029, 1371},
		{"небольшая разница", 1100, 1000, 1112, 988},
		{"победитель получает хотя бы 1", 3000, 1000, 3001, 999},
		{"проигравший не ниже границы", 105, 105, 121, 100},
		{"на границе терять нечего", 100, 100, 116, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if w, l := Elo(tc.winner, tc.loser); w != tc.winnerAfter || l != tc.loserAfter {
				t.Fatalf("%d и %d, нужно %d и %d", w, l, tc.winnerAfter, tc.loserAfter)
			}
		})
	}
}
