package main

import (
	"math"
	"net/http"
)

// Rank — ступень рангового режима.
type Rank struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Min  int    `json:"min"`
	Icon string `json:"icon"`
}

// Ранги по возрастанию рейтинга. Старт — 1000 (Бронза).
var ranks = []Rank{
	{"bronze", "Бронза", 0, "🥉"},
	{"silver", "Серебро", 1100, "🥈"},
	{"gold", "Золото", 1300, "🥇"},
	{"platinum", "Платина", 1500, "💠"},
	{"diamond", "Алмаз", 1700, "💎"},
	{"batyr", "Батыр", 1900, "⚔️"},
	{"khan", "Хан", 2100, "👑"},
}

func rankFor(rating int) Rank {
	r := ranks[0]
	for _, x := range ranks {
		if rating >= x.Min {
			r = x
		}
	}
	return r
}

// GET /api/ranks — список рангов для фронта
func ranksList(w http.ResponseWriter, r *http.Request) { writeJSON(w, http.StatusOK, ranks) }

const (
	rankedQuestions = 10
	ratingK         = 60 // наибольшее изменение рейтинга за матч
)

// expectedPerf — какую долю верных ответов ждём от игрока с таким рейтингом.
// 1000 → 40%, 1500 → 60%, 2000+ → 80%. Чем выше рейтинг, тем строже требование.
func expectedPerf(rating int) float64 {
	e := 0.4 + float64(rating-1000)/2500
	return math.Max(0.3, math.Min(0.85, e))
}

// ratingDelta — изменение рейтинга после рангового матча.
// perf — доля набранного от максимума (0..1). Выше ожидаемого — рост, ниже — падение.
// Победа = perf ≥ ожидаемого.
func ratingDelta(rating int, perf float64) (delta int, win bool) {
	exp := expectedPerf(rating)
	delta = int(math.Round(ratingK * (perf - exp) / math.Max(exp, 1-exp)))
	if rating+delta < 0 {
		delta = -rating
	}
	return delta, perf >= exp
}
