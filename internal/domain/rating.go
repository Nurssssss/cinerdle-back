package domain

import (
	"math"

	"github.com/gofrs/uuid"
)

const (
	minRating = 100
	eloK      = 32 // больше этого за одну партию рейтинг не меняется
)

// RatingChange это изменение рейтинга игрока за партию.
type RatingChange struct {
	UserID uuid.UUID
	Before int
	After  int
}

// Elo возвращает новые рейтинги победителя и проигравшего. Победитель получает
// хотя бы 1, проигравший теряет столько же, но не опускается ниже minRating.
func Elo(winner, loser int) (winnerAfter, loserAfter int) {
	expected := 1 / (1 + math.Pow(10, float64(loser-winner)/400))
	gain := max(1, int(math.Round(eloK*(1-expected))))
	return winner + gain, max(minRating, loser-gain)
}
