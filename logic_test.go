package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Тесты без базы: пароли, рейтинг, очки, генерация вопросов, ограничитель.
// Запуск: go test ./...

func TestPassword(t *testing.T) {
	h, err := hashPassword("секретный-пароль")
	if err != nil {
		t.Fatal(err)
	}
	if !checkPassword(h, "секретный-пароль") {
		t.Error("верный пароль не принят")
	}
	if checkPassword(h, "другой-пароль") {
		t.Error("неверный пароль принят")
	}
	h2, _ := hashPassword("секретный-пароль")
	if h == h2 {
		t.Error("соль не случайная: одинаковые хеши")
	}
	if checkPassword("мусор", "x") {
		t.Error("битый хеш принят")
	}
}

func TestValidateCredentials(t *testing.T) {
	cases := []struct {
		u, p string
		ok   bool
	}{
		{"aidana", "12345678", true},
		{"Айдана_99", "12345678", true},
		{"ab", "12345678", false},
		{"aidana", "short", false},
		{"<script>", "12345678", false},
		{"a b c", "12345678", false},
	}
	for _, c := range cases {
		if got := validateCredentials(c.u, c.p) == ""; got != c.ok {
			t.Errorf("%q/%q: ok=%v, want %v", c.u, c.p, got, c.ok)
		}
	}
}

func TestRanks(t *testing.T) {
	for rating, want := range map[int]string{0: "bronze", 1000: "bronze", 1100: "silver", 1499: "gold", 1900: "batyr", 2500: "khan"} {
		if got := rankFor(rating).Code; got != want {
			t.Errorf("rankFor(%d) = %s, want %s", rating, got, want)
		}
	}
}

func TestRatingDelta(t *testing.T) {
	// всё верно — рост, всё неверно — падение
	if d, win := ratingDelta(1000, 1); d <= 0 || !win {
		t.Errorf("10/10 на 1000: delta=%d win=%v", d, win)
	}
	if d, win := ratingDelta(1000, 0); d >= 0 || win {
		t.Errorf("0/10 на 1000: delta=%d win=%v", d, win)
	}
	// тот же результат даёт меньше рейтинга сильному игроку
	low, _ := ratingDelta(1000, 0.7)
	high, _ := ratingDelta(2000, 0.7)
	if high >= low {
		t.Errorf("7/10: на 1000 %+d, на 2000 %+d — сильному должно быть меньше", low, high)
	}
	// изменение ограничено K
	for _, r := range []int{0, 1000, 3000} {
		for _, p := range []float64{0, 0.5, 1} {
			if d, _ := ratingDelta(r, p); d > ratingK || d < -ratingK {
				t.Errorf("rating %d perf %.1f: delta %d вне ±%d", r, p, d, ratingK)
			}
		}
	}
	// рейтинг не уходит ниже нуля
	if d, _ := ratingDelta(10, 0); 10+d < 0 {
		t.Error("рейтинг ушёл ниже нуля")
	}
}

func TestScore(t *testing.T) {
	q := Question{Type: "year", Limit: 20}
	if scoreAnswer(q, false, 0, 1000, 3) != 0 {
		t.Error("неверный ответ дал очки")
	}
	fast := scoreAnswer(q, true, 0, 1000, 0)
	slow := scoreAnswer(q, true, 0, 19000, 0)
	if fast <= slow || slow < 100 {
		t.Errorf("скорость: быстро %d, медленно %d", fast, slow)
	}
	if scoreAnswer(q, true, 0, 30000, 0) != 100 {
		t.Error("после лимита бонус за скорость должен быть 0")
	}
	if scoreAnswer(q, true, 0, 20000, 10)-scoreAnswer(q, true, 0, 20000, 0) != 50 {
		t.Error("бонус за серию должен быть ограничен +50")
	}
	m := Question{Type: "map", Limit: 30}
	if scoreAnswer(m, false, 5000, 5000, 0) != 0 {
		t.Error("промах в 5000 км дал очки")
	}
	if near, far := scoreAnswer(m, true, 10, 5000, 0), scoreAnswer(m, true, 250, 5000, 0); near <= far {
		t.Errorf("карта: 10 км %d, 250 км %d", near, far)
	}
}

func TestDistance(t *testing.T) {
	// Алматы — Астана примерно 970 км
	d := distanceKm(43.24, 76.89, 51.17, 71.45)
	if d < 930 || d > 1010 {
		t.Errorf("Алматы—Астана %f км", d)
	}
}

func TestQuestionsHideAnswers(t *testing.T) {
	loadData("data")
	for i := 0; i < 300; i++ {
		qs := buildQuiz(10)
		if len(qs) != 10 {
			t.Fatalf("в квизе %d вопросов", len(qs))
		}
		seen := map[string]bool{}
		for j, q := range qs {
			if seen[q.Source] {
				t.Errorf("повтор вопроса %s", q.Source)
			}
			seen[q.Source] = true

			pub, _ := json.Marshal(q.Public(j, len(qs)))
			s := string(pub)
			for _, leak := range []string{`"answer"`, `"lat"`, `"lng"`, `"explain"`, `"source"`, "e-kz"} {
				if strings.Contains(s, leak) {
					t.Fatalf("клиенту уходит %s: %s", leak, s)
				}
			}
			if q.Type == "map" {
				if q.Lat == 0 && q.Lng == 0 {
					t.Errorf("у вопроса на карте нет координат: %s", q.Source)
				}
				continue
			}
			ids, found := map[string]bool{}, false
			for _, o := range q.Options {
				if ids[o.ID] {
					t.Errorf("повтор id варианта в %s", q.Source)
				}
				ids[o.ID] = true
				found = found || o.ID == q.Answer
			}
			if !found {
				t.Errorf("%s: верного варианта нет среди вариантов", q.Source)
			}
			if want := map[string]int{"order": 2, "year": 4, "ruler": 4}[q.Type]; len(q.Options) != want {
				t.Errorf("%s: %d вариантов, ждали %d", q.Type, len(q.Options), want)
			}
		}
	}
}

func TestLimiter(t *testing.T) {
	l := newLimiter(3, 50*time.Millisecond)
	for i := 0; i < 3; i++ {
		if !l.allow("ip") {
			t.Fatal("отказ раньше лимита")
		}
	}
	if l.allow("ip") {
		t.Error("лимит не сработал")
	}
	if !l.allow("other") {
		t.Error("лимит одного ключа задел другой")
	}
	time.Sleep(60 * time.Millisecond)
	if !l.allow("ip") {
		t.Error("окно не сдвинулось")
	}
}

func TestDayStreaks(t *testing.T) {
	d := func(s string) time.Time { x, _ := time.Parse("2006-01-02", s); return x }
	now := d("2026-12-13")
	cur, best := dayStreaks([]time.Time{d("2026-12-13"), d("2026-12-12"), d("2026-12-11"), d("2026-12-01"), d("2026-11-30")}, now)
	if cur != 3 || best != 3 {
		t.Errorf("cur=%d best=%d", cur, best)
	}
	cur, _ = dayStreaks([]time.Time{d("2026-12-12")}, now)
	if cur != 1 {
		t.Errorf("вчера считается: %d", cur)
	}
	cur, best = dayStreaks([]time.Time{d("2026-12-10"), d("2026-12-09")}, now)
	if cur != 0 || best != 2 {
		t.Errorf("прервана: cur=%d best=%d", cur, best)
	}
}

func TestEras(t *testing.T) {
	loadData("data")
	if len(kzStates) < 20 {
		t.Fatalf("государств %d", len(kzStates))
	}
	withEvents := 0
	for _, s := range kzStates {
		if len(eventsOf(s)) > 0 {
			withEvents++
		}
	}
	if withEvents < len(kzStates)/2 {
		t.Errorf("событий почти нет: %d из %d", withEvents, len(kzStates))
	}
}

func TestEntBank(t *testing.T) {
	loadBank()
	if len(bank) < 590 {
		t.Fatalf("в банке %d вопросов", len(bank))
	}
	for _, b := range bank {
		for _, l := range []string{"kk", "ru", "en"} {
			if b.Q.In(l) == "" || b.A.In(l) == "" {
				t.Fatalf("%s: нет текста на %s", b.ID, l)
			}
			for _, w := range b.Wrong {
				if w.In(l) == "" || w.In(l) == b.A.In(l) {
					t.Fatalf("%s: плохой неверный вариант на %s: %q", b.ID, l, w.In(l))
				}
			}
		}
	}
	for _, lang := range []string{"kk", "ru", "en"} {
		qs := buildEntQuiz(10, lang, "", 0, true)
		if len(qs) != 10 {
			t.Fatalf("ранговый: %d вопросов", len(qs))
		}
		seen := map[string]bool{}
		for i, q := range qs {
			if seen[q.Source] {
				t.Fatal("повтор вопроса", q.Source)
			}
			seen[q.Source] = true
			if q.Level != rankedLevels[i] {
				t.Fatalf("вопрос %d: уровень %d, ждали %d", i, q.Level, rankedLevels[i])
			}
			found := false
			for _, o := range q.Options {
				found = found || o.ID == q.Answer
			}
			if len(q.Options) != 4 || !found {
				t.Fatal("варианты без верного ответа")
			}
		}
	}
	for _, s := range []string{"ancient", "medieval", "modern"} {
		for lv := 1; lv <= 4; lv++ {
			for _, q := range buildEntQuiz(10, "en", s, lv, false) {
				if q.Section != s || q.Level != lv {
					t.Fatalf("фильтр %s/%d вернул %s/%d", s, lv, q.Section, q.Level)
				}
			}
		}
	}
	if got := len(mixQuiz(10, "ru", "", 0, false)); got != 10 {
		t.Fatalf("смешанный квиз: %d вопросов", got)
	}
	if basePoints(Question{Type: "ent", Level: 4}) != 200 || basePoints(Question{Type: "year"}) != 100 {
		t.Fatal("очки за уровень")
	}
}
