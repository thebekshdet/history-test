package main

import (
	"math/rand/v2"
	"net/http"
)

// Мини-игры стартера оставлены как свободная тренировка: ответ проверяется
// на сервере, но очки и рейтинг не начисляются. Эти адреса можно дёргать
// сколько угодно, поэтому очки за них были бы лёгкой накруткой.
// Очки и рейтинг — только через /api/quiz/*.

// GET /api/order/question
func orderQuestion(w http.ResponseWriter, r *http.Request) {
	a := dated[rand.IntN(len(dated))]
	b := dated[rand.IntN(len(dated))]
	for tries := 0; abs(a.Year-b.Year) < 20 && tries < 100; tries++ {
		b = dated[rand.IntN(len(dated))]
	}
	writeJSON(w, http.StatusOK, map[string]map[string]string{
		"a": {"id": a.ID, "title": a.Title},
		"b": {"id": b.ID, "title": b.Title},
	})
}

// POST /api/order/answer {a, b, pick}
func orderAnswer(w http.ResponseWriter, r *http.Request) {
	var in struct{ A, B, Pick string }
	if !readJSON(w, r, &in) {
		return
	}
	a, okA := byID[in.A]
	b, okB := byID[in.B]
	if !okA || !okB || (in.Pick != in.A && in.Pick != in.B) {
		apiError(w, http.StatusBadRequest, "нужны a, b и pick (id одного из двух событий)")
		return
	}
	earlier := a
	if b.Year < a.Year {
		earlier = b
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"correct": in.Pick == earlier.ID,
		"a":       map[string]string{"title": a.Title, "date": a.DateLabel, "text": a.Text},
		"b":       map[string]string{"title": b.Title, "date": b.DateLabel, "text": b.Text},
	})
}

// GET /api/map/question
func mapQuestion(w http.ResponseWriter, r *http.Request) {
	e := placed[rand.IntN(len(placed))]
	writeJSON(w, http.StatusOK, map[string]string{"id": e.ID, "title": e.Title, "date": e.DateLabel})
}

// POST /api/map/answer {id, lat, lng}
func mapAnswer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID       string
		Lat, Lng float64
	}
	if !readJSON(w, r, &in) {
		return
	}
	e, ok := byID[in.ID]
	if !ok {
		apiError(w, http.StatusBadRequest, "нужны id события, lat и lng")
		return
	}
	km := distanceKm(in.Lat, in.Lng, e.Lat, e.Lng)
	writeJSON(w, http.StatusOK, map[string]any{
		"km": int(km), "lat": e.Lat, "lng": e.Lng, "place": e.Place, "text": e.Text,
	})
}
