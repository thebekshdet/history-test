package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
)

// ---------- данные ----------

type Event struct {
	ID        string  `json:"id"`
	Year      int     `json:"year"`
	Start     int     `json:"start"`
	End       int     `json:"end"`
	DateLabel string  `json:"date_label"`
	Title     string  `json:"title"`
	Text      string  `json:"text"`
	Kind      string  `json:"kind"`
	Subject   string  `json:"subject"`
	Place     string  `json:"place"`
	Lat       float64 `json:"lat"`
	Lng       float64 `json:"lng"`
	Topics    []int   `json:"ent_topics"`
	Ent100    bool    `json:"in_ent_100"`
}

type State struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	NameKK    string   `json:"name_kk"`
	Start     int      `json:"start"`
	End       int      `json:"end"`
	DateLabel string   `json:"date_label"`
	Type      string   `json:"type"`
	Subject   string   `json:"subject"`
	Capitals  []string `json:"capitals"`
	Lat       float64  `json:"lat"`
	Lng       float64  `json:"lng"`
	Topics    []int    `json:"ent_topics"`
	Ent100    bool     `json:"in_ent_100"`
}

type Reign struct {
	PersonID  string `json:"person_id"`
	Person    string `json:"person"`
	StateID   string `json:"state_id"`
	State     string `json:"state"`
	Title     string `json:"title"`
	Start     int    `json:"start"`
	End       int    `json:"end"`
	DateLabel string `json:"date_label"`
}

var (
	kzStates  []State // государства Казахстана: для страницы эпох
	kzEvents  []Event // все события Казахстана: для эпох и карты
	allReigns []Reign
	byID     = map[string]Event{}
	dated    []Event // события Казахстана с точным годом
	placed   []Event // события Казахстана с местом для карты
	kzReigns []Reign // правления в государствах Казахстана
)

func loadJSON(dir, name string, v any) {
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		log.Fatalf("не нашёл %s/%s. Скачай history-data.zip со страницы хакатона и распакуй в папку data: %v", dir, name, err)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		log.Fatalf("не смог прочитать %s: %v", name, err)
	}
}

func loadData(dir string) {
	var events []Event
	var states []State
	var reigns []Reign
	loadJSON(dir, "events.json", &events)
	loadJSON(dir, "states.json", &states)
	loadJSON(dir, "reigns.json", &reigns)

	for _, e := range events {
		byID[e.ID] = e
		if e.Subject != "kz" {
			continue
		}
		if e.Start == e.End {
			dated = append(dated, e)
		}
		if e.Place != "" && e.Kind != "Государство" && !notOnMap[e.ID] {
			placed = append(placed, e)
		}
	}
	kzState := map[string]bool{}
	for _, s := range states {
		if s.Subject == "kz" {
			kzState[s.ID] = true
			kzStates = append(kzStates, s)
		}
	}
	for _, e := range events {
		if e.Subject == "kz" {
			kzEvents = append(kzEvents, e)
		}
	}
	allReigns = reigns
	for _, r := range reigns {
		if kzState[r.StateID] {
			kzReigns = append(kzReigns, r)
		}
	}
	log.Printf("событий: %d, с точным годом: %d, для карты: %d, правлений: %d",
		len(events), len(dated), len(placed), len(kzReigns))
	if len(dated) < 10 || len(placed) < 5 {
		log.Fatal("в наборе слишком мало событий Казахстана для квиза")
	}
}

// ---------- вопросы ----------

// Option — вариант ответа. ID случайный для каждого вопроса,
// поэтому по ID нельзя узнать событие и подсмотреть его дату в данных.
type Option struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Question хранится в базе целиком; клиенту уходит только Public().
type Question struct {
	Type    string   `json:"type"` // order, year, ruler, map, ent (банк ЕНТ)
	Prompt  string   `json:"prompt"`
	Hint    string   `json:"hint,omitempty"`
	Options []Option `json:"options,omitempty"`
	Answer  string   `json:"answer,omitempty"` // ID верного варианта
	Lat     float64  `json:"lat,omitempty"`    // для map
	Lng     float64  `json:"lng,omitempty"`
	Source  string   `json:"source"`  // id события/правления: для разбора после квиза
	Explain string   `json:"explain"` // что показать после ответа
	Limit   int      `json:"limit_sec"`
	Level   int      `json:"level,omitempty"`   // 1..4 = A..D, только у ЕНТ
	Section string   `json:"section,omitempty"` // ancient, medieval, modern
}

type PublicQuestion struct {
	Index   int      `json:"index"`
	Total   int      `json:"total"`
	Type    string   `json:"type"`
	Prompt  string   `json:"prompt"`
	Hint    string   `json:"hint,omitempty"`
	Options []Option `json:"options,omitempty"`
	Limit   int      `json:"limit_sec"`
	Level   int      `json:"level,omitempty"`
	Section string   `json:"section,omitempty"`
}

func (q Question) Public(idx, total int) PublicQuestion {
	return PublicQuestion{Index: idx, Total: total, Type: q.Type, Prompt: q.Prompt, Hint: q.Hint, Options: q.Options,
		Limit: q.Limit, Level: q.Level, Section: q.Section}
}

func optID() string { return strconv.FormatUint(rand.Uint64()>>16, 36) }

func shuffle[T any](s []T) { rand.Shuffle(len(s), func(i, j int) { s[i], s[j] = s[j], s[i] }) }

func yearLabel(y int) string {
	if y < 0 {
		return fmt.Sprintf("%d до н. э.", -y)
	}
	return strconv.Itoa(y)
}

// «Что было раньше?»: два события, между которыми не меньше 20 лет.
func genOrder() Question {
	a := dated[rand.IntN(len(dated))]
	b := dated[rand.IntN(len(dated))]
	for tries := 0; abs(a.Year-b.Year) < 20 && tries < 100; tries++ {
		b = dated[rand.IntN(len(dated))]
	}
	oa, ob := Option{optID(), a.Title}, Option{optID(), b.Title}
	ans := oa.ID
	if b.Year < a.Year {
		ans = ob.ID
	}
	opts := []Option{oa, ob}
	shuffle(opts)
	return Question{Type: "order", Prompt: "Что было раньше?", Options: opts, Answer: ans,
		Source: a.ID + "+" + b.ID, Limit: 15,
		Explain: fmt.Sprintf("%s — %s; %s — %s", a.Title, a.DateLabel, b.Title, b.DateLabel)}
}

// «В каком году?»: четыре года, неверные рядом с верным, чтобы не угадывалось.
func genYear() Question {
	e := dated[rand.IntN(len(dated))]
	years := map[int]bool{e.Year: true}
	spread := 5 + abs(e.Year)/40 // для древности разброс больше
	for len(years) < 4 {
		d := (rand.IntN(4) + 1) * spread
		if rand.IntN(2) == 0 {
			d = -d
		}
		if y := e.Year + d; y != 0 && y <= 2024 {
			years[y] = true
		}
	}
	var opts []Option
	var ans string
	for y := range years {
		o := Option{optID(), yearLabel(y)}
		if y == e.Year {
			ans = o.ID
		}
		opts = append(opts, o)
	}
	shuffle(opts)
	return Question{Type: "year", Prompt: "В каком году: " + e.Title + "?", Options: opts, Answer: ans,
		Source: e.ID, Limit: 20, Explain: e.DateLabel + ". " + e.Text}
}

// «Кто правил?»: государство и годы, четыре правителя на выбор.
func genRuler() Question {
	if len(kzReigns) < 4 {
		return genYear()
	}
	r := kzReigns[rand.IntN(len(kzReigns))]
	names := map[string]bool{r.Person: true}
	opts := []Option{{optID(), r.Person}}
	ans := opts[0].ID
	for tries := 0; len(opts) < 4 && tries < 200; tries++ {
		o := kzReigns[rand.IntN(len(kzReigns))]
		if !names[o.Person] {
			names[o.Person] = true
			opts = append(opts, Option{optID(), o.Person})
		}
	}
	shuffle(opts)
	return Question{Type: "ruler", Prompt: fmt.Sprintf("Кто правил: %s, %s?", r.State, r.DateLabel),
		Options: opts, Answer: ans, Source: r.PersonID + "@" + r.StateID, Limit: 20,
		Explain: fmt.Sprintf("%s — %s, %s", r.Person, r.Title, r.DateLabel)}
}

// «Угадай где»: точка на карте, очки по расстоянию.
func genMap() Question {
	e := placed[rand.IntN(len(placed))]
	return Question{Type: "map", Prompt: "Где это было: " + e.Title + "?", Hint: e.DateLabel,
		Lat: e.Lat, Lng: e.Lng, Source: e.ID, Limit: 30, Explain: e.Place + ". " + e.Text}
}

// buildQuiz собирает квиз без повторов источника.
func buildQuiz(n int) []Question {
	gens := []func() Question{genOrder, genYear, genYear, genRuler, genMap, genMap}
	seen := map[string]bool{}
	var qs []Question
	for tries := 0; len(qs) < n && tries < n*20; tries++ {
		q := gens[rand.IntN(len(gens))]()
		if !seen[q.Source] {
			seen[q.Source] = true
			qs = append(qs, q)
		}
	}
	return qs
}

// ---------- очки за ответ ----------

// distanceKm — расстояние между точками на Земле (гаверсинусы).
func distanceKm(lat1, lng1, lat2, lng2 float64) float64 {
	const r = 6371
	rad := func(d float64) float64 { return d * math.Pi / 180 }
	dLat, dLng := rad(lat2-lat1), rad(lng2-lng1)
	h := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(rad(lat1))*math.Cos(rad(lat2))*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * r * math.Asin(math.Sqrt(h))
}

const mapCorrectKm = 300 // ближе — ответ засчитан как верный

// scoreAnswer считает очки за один ответ.
//   - верный ответ: 100 (ЕНТ: уровень A 100, B 120, C 150, D 200);
//   - скорость: до +50, линейно от времени (мгновенно = 50, в конце лимита = 0);
//   - серия верных подряд: +10 за каждый, максимум +50;
//   - карта: 0..100 по расстоянию (каждые 20 км минус очко) плюс те же бонусы, если ≤ 300 км.
func scoreAnswer(q Question, correct bool, km float64, ms int, streakBefore int) int {
	if q.Type == "map" {
		base := 100 - int(km/20)
		if base < 0 {
			base = 0
		}
		if !correct {
			return base
		}
		return base + speedBonus(q, ms) + streakBonus(streakBefore)
	}
	if !correct {
		return 0
	}
	return basePoints(q) + speedBonus(q, ms) + streakBonus(streakBefore)
}

func basePoints(q Question) int {
	if q.Type == "ent" && q.Level >= 1 && q.Level <= 4 {
		return []int{0, 100, 120, 150, 200}[q.Level]
	}
	return 100
}

func speedBonus(q Question, ms int) int {
	limit := q.Limit * 1000
	if ms >= limit {
		return 0
	}
	return 50 * (limit - ms) / limit
}

func streakBonus(streak int) int { return 10 * min(streak, 5) }

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
