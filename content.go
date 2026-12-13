package main

import (
	"net/http"
	"sort"
	"time"
)

// Учебные материалы для фронта: эпохи (государства), их события и правители, карта событий.
// Набор данных публичный, поэтому отдаём его как есть; ответы квиза от этого не раскрываются:
// у вариантов случайные id, а таймер и проверка остаются на сервере.

// eraGroup раскладывает государства по разделам учебника.
func eraGroup(s State) string {
	switch {
	case s.Start < 500:
		return "ancient"
	case s.Start < 1465:
		return "medieval"
	case s.Start < 1850:
		return "khanate"
	default:
		return "modern"
	}
}

func overlaps(aStart, aEnd, bStart, bEnd int) bool { return aStart <= bEnd && bStart <= aEnd }

func shareTopic(a, b []int) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return true
			}
		}
	}
	return false
}

// eventsOf — события государства: годы пересекаются и есть общая тема ЕНТ.
func eventsOf(s State) []Event {
	var out []Event
	for _, e := range kzEvents {
		if overlaps(e.Start, e.End, s.Start, s.End) && shareTopic(e.Topics, s.Topics) {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

func rulersOf(s State) []Reign {
	var out []Reign
	for _, r := range allReigns {
		if r.StateID == s.ID {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

// GET /api/eras — государства Казахстана по порядку
func erasList(w http.ResponseWriter, r *http.Request) {
	list := []map[string]any{}
	for i, s := range kzStates {
		list = append(list, map[string]any{
			"n": i + 1, "id": s.ID, "name": s.Name, "name_kk": s.NameKK, "date_label": s.DateLabel,
			"start": s.Start, "end": s.End, "type": s.Type, "capitals": s.Capitals, "group": eraGroup(s),
			"events": len(eventsOf(s)), "rulers": len(rulersOf(s)), "ent100": s.Ent100,
		})
	}
	writeJSON(w, http.StatusOK, list)
}

// GET /api/eras/{id} — государство с событиями и правителями
func eraDetail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, s := range kzStates {
		if s.ID != id {
			continue
		}
		evs := []map[string]any{}
		for _, e := range eventsOf(s) {
			evs = append(evs, map[string]any{"id": e.ID, "title": e.Title, "date_label": e.DateLabel,
				"start": e.Start, "text": e.Text, "kind": e.Kind, "place": e.Place, "ent100": e.Ent100})
		}
		rs := []map[string]any{}
		for _, x := range rulersOf(s) {
			rs = append(rs, map[string]any{"person": x.Person, "title": x.Title, "date_label": x.DateLabel})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id": s.ID, "name": s.Name, "name_kk": s.NameKK, "date_label": s.DateLabel, "type": s.Type,
			"capitals": s.Capitals, "lat": s.Lat, "lng": s.Lng, "group": eraGroup(s), "events": evs, "rulers": rs,
		})
		return
	}
	apiError(w, http.StatusNotFound, "нет такого государства")
}

// GET /api/map/events — события Казахстана с местом на карте
func mapEvents(w http.ResponseWriter, r *http.Request) {
	list := []map[string]any{}
	for _, e := range kzEvents {
		if e.Place == "" || (e.Lat == 0 && e.Lng == 0) {
			continue
		}
		list = append(list, map[string]any{"id": e.ID, "title": e.Title, "date_label": e.DateLabel,
			"start": e.Start, "text": e.Text, "kind": e.Kind, "place": e.Place, "lat": e.Lat, "lng": e.Lng, "ent100": e.Ent100})
	}
	writeJSON(w, http.StatusOK, list)
}

var typeNames = map[string]string{"order": "Хронология", "year": "Даты", "ruler": "Правители", "map": "География",
	"ent_ancient": "Древность (ЕНТ)", "ent_medieval": "Средние века (ЕНТ)", "ent_modern": "Новое и новейшее время (ЕНТ)"}

// GET /api/me/stats — статистика игрока для главной и профиля
func myStats(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	ctx := r.Context()

	// точность по типам вопросов: что повторить
	rows, err := db.Query(ctx, `
		SELECT CASE WHEN q.questions->a.idx->>'type' = 'ent' THEN 'ent_' || (q.questions->a.idx->>'section')
		            ELSE q.questions->a.idx->>'type' END, count(*), avg(a.correct::int)
		FROM quiz_answers a JOIN quizzes q ON q.id = a.quiz_id
		WHERE q.user_id = $1 GROUP BY 1`, u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	byType := []map[string]any{}
	for rows.Next() {
		var t string
		var n int
		var acc float64
		rows.Scan(&t, &n, &acc)
		byType = append(byType, map[string]any{"type": t, "name": typeNames[t], "answers": n, "accuracy": int(acc*100 + 0.5)})
	}
	rows.Close()
	sort.Slice(byType, func(i, j int) bool { return byType[i]["accuracy"].(int) < byType[j]["accuracy"].(int) })

	// точность по уровням сложности ЕНТ (A–D)
	byLevel := []map[string]any{}
	rows, err = db.Query(ctx, `
		SELECT (q.questions->a.idx->>'level')::int, count(*), avg(a.correct::int)
		FROM quiz_answers a JOIN quizzes q ON q.id = a.quiz_id
		WHERE q.user_id = $1 AND q.questions->a.idx->>'type' = 'ent' GROUP BY 1 ORDER BY 1`, u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	for rows.Next() {
		var lv, n int
		var acc float64
		rows.Scan(&lv, &n, &acc)
		if lv >= 1 && lv <= 4 {
			byLevel = append(byLevel, map[string]any{"level": levelLetter[lv], "answers": n, "accuracy": int(acc*100 + 0.5)})
		}
	}
	rows.Close()

	// последние квизы, средний результат, серия дней подряд
	var avgCorrect *float64
	var finished int
	db.QueryRow(ctx, `SELECT avg(correct), count(*) FROM (
		SELECT correct FROM quizzes WHERE user_id = $1 AND status <> 'active' ORDER BY started_at DESC LIMIT 5) t`, u.ID).
		Scan(&avgCorrect, &finished)

	dayRows, err := db.Query(ctx, `
		SELECT DISTINCT (finished_at AT TIME ZONE 'Asia/Almaty')::date FROM quizzes
		WHERE user_id = $1 AND status <> 'active' AND finished_at IS NOT NULL ORDER BY 1 DESC LIMIT 400`, u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	var days []time.Time
	for dayRows.Next() {
		var d time.Time
		dayRows.Scan(&d)
		days = append(days, d)
	}
	dayRows.Close()
	streak, best := dayStreaks(days, time.Now().In(almaty()))

	// активность за последние 7 дней (по времени Алматы), для графика на главной
	activity := []map[string]any{}
	today := time.Now().In(almaty())
	counts := map[string]int{}
	actRows, err := db.Query(ctx, `
		SELECT ((finished_at AT TIME ZONE 'Asia/Almaty')::date)::text, count(*) FROM quizzes
		WHERE user_id = $1 AND status <> 'active' AND finished_at > now() - interval '8 days' GROUP BY 1`, u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	for actRows.Next() {
		var d string
		var n int
		actRows.Scan(&d, &n)
		counts[d] = n
	}
	actRows.Close()
	for i := 6; i >= 0; i-- {
		d := today.AddDate(0, 0, -i)
		activity = append(activity, map[string]any{"date": d.Format("2006-01-02"), "weekday": int(d.Weekday()), "games": counts[d.Format("2006-01-02")]})
	}

	// точность по всем ответам
	var totalAnswers int
	var accAll *float64
	db.QueryRow(ctx, `SELECT count(*), avg(a.correct::int) FROM quiz_answers a JOIN quizzes q ON q.id = a.quiz_id WHERE q.user_id = $1`, u.ID).
		Scan(&totalAnswers, &accAll)
	accuracy := 0
	if accAll != nil {
		accuracy = int(*accAll*100 + 0.5)
	}

	var weekGames int
	db.QueryRow(ctx, `SELECT count(*) FROM quizzes WHERE user_id = $1 AND status <> 'active' AND finished_at > now() - interval '7 days'`, u.ID).Scan(&weekGames)

	var place *int
	db.QueryRow(ctx, `SELECT place FROM (SELECT id, rank() OVER (ORDER BY rating DESC) AS place FROM users
		WHERE NOT banned AND ranked_games > 0) t WHERE id = $1`, u.ID).Scan(&place)

	avg := 0.0
	if avgCorrect != nil {
		avg = *avgCorrect
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"by_type": byType, "by_level": byLevel, "avg_correct_last5": avg, "day_streak": streak, "best_day_streak": best,
		"games_week": weekGames, "rating_place": place, "activity": activity, "answers": totalAnswers, "accuracy": accuracy,
	})
}

func almaty() *time.Location {
	if loc, err := time.LoadLocation("Asia/Almaty"); err == nil {
		return loc
	}
	return time.FixedZone("UTC+5", 5*3600)
}

// dayStreaks: текущая серия дней подряд с квизом (сегодня или вчера включительно) и лучшая серия.
// days отсортированы по убыванию.
func dayStreaks(days []time.Time, now time.Time) (current, best int) {
	if len(days) == 0 {
		return 0, 0
	}
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	run := 1
	best = 1
	for i := 1; i < len(days); i++ {
		if day(days[i-1]).Sub(day(days[i])) == 24*time.Hour {
			run++
		} else {
			run = 1
		}
		best = max(best, run)
	}
	today := day(now)
	gap := today.Sub(day(days[0]))
	if gap > 24*time.Hour {
		return 0, best
	}
	current = 1
	for i := 1; i < len(days) && day(days[i-1]).Sub(day(days[i])) == 24*time.Hour; i++ {
		current++
	}
	return current, best
}
