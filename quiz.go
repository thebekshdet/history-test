package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"

	"github.com/jackc/pgx/v5"
)

// Античит: правила в одном месте.
const (
	practiceQuestions = 10
	minAnswerMs       = 350  // быстрее человек не прочитает вопрос: ответ не засчитан, флаг
	graceMs           = 2000 // запас на сеть сверх лимита вопроса
	focusLostLimit    = 3    // столько уходов со вкладки в ранговом — матч проигран
	suspectMedianMs   = 1500 // почти всё верно и медиана быстрее — на проверку админу
	suspectCorrect    = 8
)

// quizRow — квиз, как он лежит в базе.
type quizRow struct {
	ID, Mode, Status          string
	UserID                    int64
	Questions                 []Question
	Current                   int
	ElapsedMs                 *int // сколько прошло с показа текущего вопроса; nil — ещё не показан
	Correct, Score, Streak    int
	MaxStreak, FocusLost      int
	BestMapKm                 *int
	RatingBefore, RatingAfter *int
	Flagged                   bool
	Ref                       *string // дуэль или день турнира
	Lang                      string
}

const quizCols = `id, mode, status, user_id, questions, current,
	(EXTRACT(EPOCH FROM now() - sent_at) * 1000)::int,
	correct, score, streak, max_streak, focus_lost, best_map_km, rating_before, rating_after, flagged, ref, lang`

func scanQuiz(row pgx.Row) (*quizRow, error) {
	q := &quizRow{}
	var raw []byte
	err := row.Scan(&q.ID, &q.Mode, &q.Status, &q.UserID, &raw, &q.Current, &q.ElapsedMs,
		&q.Correct, &q.Score, &q.Streak, &q.MaxStreak, &q.FocusLost, &q.BestMapKm,
		&q.RatingBefore, &q.RatingAfter, &q.Flagged, &q.Ref, &q.Lang)
	if err != nil {
		return nil, err
	}
	return q, json.Unmarshal(raw, &q.Questions)
}

// lockQuiz берёт квиз игрока с блокировкой строки: два одновременных ответа
// на один вопрос обработаются по очереди, второй получит отказ.
func lockQuiz(ctx context.Context, tx pgx.Tx, id string, userID int64) (*quizRow, error) {
	return scanQuiz(tx.QueryRow(ctx, `SELECT `+quizCols+` FROM quizzes WHERE id = $1 AND user_id = $2 FOR UPDATE`, id, userID))
}

func newQuizID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// ---------- старт ----------

// POST /api/quiz/start {mode: "practice" | "ranked"}
// Ранговый матч у игрока один: если он не закончен, сервер вернёт его же.
// Так нельзя перезапускать матч, пока не выпадут удобные вопросы.
func quizStart(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var in struct {
		Mode    string `json:"mode"`
		Lang    string `json:"lang"`    // kk, ru, en (по умолчанию ru)
		Section string `json:"section"` // ancient, medieval, modern или пусто = все
		Level   int    `json:"level"`   // 1..4 = A..D, 0 = смесь; в ранговом игнорируется
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Mode != "practice" && in.Mode != "ranked" && in.Mode != "exam" {
		apiError(w, http.StatusBadRequest, "mode: practice, ranked или exam (дуэль и турнир — свои адреса)")
		return
	}
	if in.Lang == "" {
		in.Lang = "ru"
	}
	if !langs[in.Lang] || (in.Section != "" && !sections[in.Section]) || in.Level < 0 || in.Level > 4 {
		apiError(w, http.StatusBadRequest, "lang: kk|ru|en, section: ancient|medieval|modern, level: 0..4")
		return
	}
	if in.Mode != "practice" {
		in.Section, in.Level = "", 0 // ранговый для всех одинаковый: все разделы, сложность растёт
	}
	ctx := r.Context()
	if err := abandonStaleQuizzes(ctx); err != nil {
		serverError(w, err)
		return
	}

	if in.Mode == "ranked" {
		var id string
		var current int
		err := db.QueryRow(ctx, `SELECT id, current FROM quizzes WHERE user_id = $1 AND mode = 'ranked' AND status = 'active'`, u.ID).Scan(&id, &current)
		if err == nil {
			writeJSON(w, http.StatusOK, map[string]any{"id": id, "mode": "ranked", "total": rankedQuestions, "resumed": true, "current": current})
			return
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			serverError(w, err)
			return
		}
	} else if in.Mode == "exam" {
		// новый экзамен вместо незаконченного: старый засчитывается как брошенный
		if err := abandonWhere(ctx, `user_id = $1 AND mode = 'exam' AND status = 'active'`, u.ID); err != nil {
			serverError(w, err)
			return
		}
	} else {
		// незаконченные тренировки закрываем: очки за уже данные ответы сохранятся
		if err := abandonWhere(ctx, `user_id = $1 AND mode = 'practice' AND status = 'active'`, u.ID); err != nil {
			serverError(w, err)
			return
		}
	}

	n := practiceQuestions
	if in.Mode == "ranked" {
		n = rankedQuestions
	}
	var qs []Question
	if in.Mode == "exam" {
		qs = questionsFromIDs(idsOf(ladder(examLevels)), in.Lang) // 20 вопросов, A→D, только банк ЕНТ
	} else {
		qs = mixQuiz(n, in.Lang, in.Section, in.Level, in.Mode == "ranked")
	}
	var ratingBefore *int
	if in.Mode == "ranked" {
		ratingBefore = &u.Rating
	}
	id, err := insertQuiz(ctx, nil, u.ID, in.Mode, in.Lang, nil, qs, ratingBefore)
	if err != nil {
		// одновременный второй старт рангового упрётся в уникальный индекс
		apiError(w, http.StatusConflict, "такой тест уже идёт, обнови страницу")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "mode": in.Mode, "total": len(qs), "resumed": false, "current": 0})
}

// ---------- вопрос ----------

// GET /api/quiz/{id}/question — текущий вопрос без ответа.
// Таймер стартует при первом показе и не сбрасывается при повторном запросе.
// Если время вышло, вопрос засчитывается как неверный и выдаётся следующий.
func quizQuestion(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	ctx := r.Context()
	tx, err := db.Begin(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback(ctx)

	q, err := lockQuiz(ctx, tx, r.PathValue("id"), u.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		apiError(w, http.StatusNotFound, "квиз не найден")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	var timedOut []map[string]any
	for q.Status == "active" && q.ElapsedMs != nil && *q.ElapsedMs > q.Questions[q.Current].Limit*1000+graceMs {
		res, err := applyAnswer(ctx, tx, q, answerIn{Index: q.Current}, *q.ElapsedMs)
		if err != nil {
			serverError(w, err)
			return
		}
		timedOut = append(timedOut, blind(q.Mode, res))
		if q, err = lockQuiz(ctx, tx, q.ID, u.ID); err != nil {
			serverError(w, err)
			return
		}
	}
	if q.Status != "active" {
		if err := tx.Commit(ctx); err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"finished": true, "timed_out": timedOut})
		return
	}
	if w8, err := duelGate(ctx, tx, q); err != nil {
		serverError(w, err)
		return
	} else if w8 != nil {
		if err := tx.Commit(ctx); err != nil {
			serverError(w, err)
			return
		}
		w8["timed_out"] = timedOut
		writeJSON(w, http.StatusOK, w8)
		return
	} else if q.Mode == "duel" {
		if q, err = lockQuiz(ctx, tx, q.ID, u.ID); err != nil { // общий старт раунда мог поменять sent_at
			serverError(w, err)
			return
		}
	}
	elapsed := 0
	if q.ElapsedMs == nil {
		if _, err := tx.Exec(ctx, `UPDATE quizzes SET sent_at = now() WHERE id = $1`, q.ID); err != nil {
			serverError(w, err)
			return
		}
	} else {
		elapsed = *q.ElapsedMs
	}
	if err := tx.Commit(ctx); err != nil {
		serverError(w, err)
		return
	}
	cur := q.Questions[q.Current]
	remaining := max(cur.Limit*1000-elapsed, 0)
	writeJSON(w, http.StatusOK, map[string]any{
		"finished":     false,
		"question":     cur.Public(q.Current, len(q.Questions)),
		"remaining_ms": remaining,
		"score":        hideFor(q.Mode, q.Score),
		"streak":       hideFor(q.Mode, q.Streak),
		"timed_out":    timedOut,
	})
}

// ---------- ответ ----------

type answerIn struct {
	Index    int      `json:"index"`
	OptionID string   `json:"option_id"`
	Lat      *float64 `json:"lat"`
	Lng      *float64 `json:"lng"`
}

// POST /api/quiz/{id}/answer {index, option_id} или {index, lat, lng}
func quizAnswer(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var in answerIn
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	tx, err := db.Begin(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback(ctx)

	q, err := lockQuiz(ctx, tx, r.PathValue("id"), u.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		apiError(w, http.StatusNotFound, "квиз не найден")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if q.Status != "active" {
		apiError(w, http.StatusConflict, "квиз уже закончен")
		return
	}
	if in.Index != q.Current {
		// повтор или ответ на чужой вопрос: каждый вопрос принимается ровно один раз
		apiError(w, http.StatusConflict, fmt.Sprintf("сейчас вопрос №%d", q.Current))
		return
	}
	if q.ElapsedMs == nil {
		apiError(w, http.StatusConflict, "сначала получи вопрос: GET /api/quiz/{id}/question")
		return
	}
	cur := q.Questions[q.Current]
	inTime := *q.ElapsedMs <= cur.Limit*1000+graceMs
	if inTime && cur.Type == "map" &&
		(in.Lat == nil || in.Lng == nil || *in.Lat < -90 || *in.Lat > 90 || *in.Lng < -180 || *in.Lng > 180) {
		apiError(w, http.StatusBadRequest, "для вопроса на карте нужны lat (−90..90) и lng (−180..180)")
		return
	}
	if inTime && cur.Type != "map" && in.OptionID == "" {
		apiError(w, http.StatusBadRequest, "нужен option_id")
		return
	}
	res, err := applyAnswer(ctx, tx, q, in, *q.ElapsedMs)
	if err != nil {
		serverError(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, blind(q.Mode, res))
}

// applyAnswer проверяет ответ, начисляет очки и двигает квиз дальше.
// Пустой ответ = время вышло.
func applyAnswer(ctx context.Context, tx pgx.Tx, q *quizRow, in answerIn, ms int) (map[string]any, error) {
	cur := q.Questions[q.Current]
	res := map[string]any{"index": q.Current, "explain": cur.Explain}

	timeout := ms > cur.Limit*1000+graceMs
	tooFast := ms < minAnswerMs
	correct, km, answer := false, 0.0, in.OptionID

	switch {
	case timeout:
		res["timeout"] = true
		answer = ""
	case cur.Type == "map":
		if in.Lat == nil || in.Lng == nil {
			return nil, errors.New("нет lat/lng") // не должно случаться: проверяем ниже
		}
		km = distanceKm(*in.Lat, *in.Lng, cur.Lat, cur.Lng)
		correct = km <= mapCorrectKm
		answer = fmt.Sprintf("%.4f,%.4f", *in.Lat, *in.Lng)
		res["km"] = int(km)
		res["lat"], res["lng"] = cur.Lat, cur.Lng
	default:
		correct = in.OptionID == cur.Answer
	}
	if cur.Type != "map" {
		res["correct_option"] = cur.Answer
	}

	points := 0
	if !timeout {
		points = scoreAnswer(cur, correct, km, ms, q.Streak)
	}
	if tooFast {
		// бот или скрипт: ответ не засчитан, админ увидит флаг
		correct, points = false, 0
		res["rejected"] = "слишком быстрый ответ"
		if err := addFlag(ctx, tx, q.UserID, q.ID, fmt.Sprintf("ответ за %d мс на вопрос %d", ms, q.Current)); err != nil {
			return nil, err
		}
		q.Flagged = true
	}

	streak := 0
	if correct {
		streak = q.Streak + 1
	}
	maxStreak := max(q.MaxStreak, streak)
	correctN := q.Correct
	if correct {
		correctN++
	}
	bestKm := q.BestMapKm
	if cur.Type == "map" && !timeout && !tooFast && (bestKm == nil || int(km) < *bestKm) {
		k := int(km)
		bestKm = &k
	}

	if _, err := tx.Exec(ctx, `INSERT INTO quiz_answers (quiz_id, idx, answer, correct, points, ms) VALUES ($1, $2, $3, $4, $5, $6)`,
		q.ID, q.Current, answer, correct, points, ms); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE quizzes SET current = current + 1, sent_at = NULL, correct = $2, score = score + $3,
			streak = $4, max_streak = $5, best_map_km = $6, flagged = $7
		WHERE id = $1`, q.ID, correctN, points, streak, maxStreak, bestKm, q.Flagged); err != nil {
		return nil, err
	}
	q.Current++
	q.Correct, q.Score, q.Streak, q.MaxStreak, q.BestMapKm = correctN, q.Score+points, streak, maxStreak, bestKm

	res["correct"], res["points"], res["score"], res["streak"] = correct, points, q.Score, streak
	res["finished"] = q.Current >= len(q.Questions)
	if q.Current >= len(q.Questions) {
		result, err := finishQuiz(ctx, tx, q, "finished")
		if err != nil {
			return nil, err
		}
		res["result"] = result
	}
	return res, nil
}

// ---------- завершение ----------

type quizResult struct {
	Mode            string        `json:"mode"`
	Status          string        `json:"status"`
	Correct         int           `json:"correct"`
	Total           int           `json:"total"`
	Score           int           `json:"score"`
	MaxStreak       int           `json:"max_streak"`
	RatingBefore    *int          `json:"rating_before,omitempty"`
	RatingAfter     *int          `json:"rating_after,omitempty"`
	RatingDelta     int           `json:"rating_delta"`
	Win             bool          `json:"win"`
	Rank            *Rank         `json:"rank,omitempty"`
	Flagged         bool          `json:"flagged"`
	Notes           []string      `json:"notes,omitempty"`
	NewAchievements []Achievement `json:"new_achievements"`
}

// finishQuiz подводит итог: рейтинг, очки игрока, флаги, достижения.
// status — finished (ответил на всё) или abandoned (бросил; неотвеченные = неверные).
func finishQuiz(ctx context.Context, tx pgx.Tx, q *quizRow, status string) (*quizResult, error) {
	total := len(q.Questions)
	res := &quizResult{Mode: q.Mode, Status: status, Correct: q.Correct, Total: total,
		Score: q.Score, MaxStreak: q.MaxStreak, Flagged: q.Flagged, NewAchievements: []Achievement{}}

	withheld := 0
	if q.Mode == "exam" && q.FocusLost >= examViolationLimit {
		// аннулирован: очки не начисляются, админ видит флаг
		res.Notes = append(res.Notes, "экзамен аннулирован из-за нарушений")
		res.Score, q.Score, res.Flagged, q.Flagged = 0, 0, true, true
		if _, err := tx.Exec(ctx, `UPDATE quizzes SET score = 0 WHERE id = $1`, q.ID); err != nil {
			return nil, err
		}
		if err := addFlag(ctx, tx, q.UserID, q.ID, fmt.Sprintf("ЕНТ аннулирован, нарушений: %d", q.FocusLost)); err != nil {
			return nil, err
		}
	}
	if (q.Mode == "duel" || q.Mode == "tournament") && forfeited(q) {
		res.Notes = append(res.Notes, "поражение: слишком много нарушений")
		if err := addFlag(ctx, tx, q.UserID, q.ID, fmt.Sprintf("нарушений: %d", q.FocusLost)); err != nil {
			return nil, err
		}
	}
	if q.Mode == "ranked" {
		perf := float64(q.Correct) / float64(total)
		if q.FocusLost >= focusLostLimit {
			perf = 0
			res.Notes = append(res.Notes, "матч проигран: слишком много уходов со вкладки")
			if err := addFlag(ctx, tx, q.UserID, q.ID, fmt.Sprintf("уходов со вкладки: %d", q.FocusLost)); err != nil {
				return nil, err
			}
		}
		if status == "finished" && q.Correct >= suspectCorrect {
			med, err := medianCorrectMs(ctx, tx, q.ID)
			if err != nil {
				return nil, err
			}
			if med > 0 && med < suspectMedianMs {
				res.Flagged, q.Flagged = true, true
				if err := addFlag(ctx, tx, q.UserID, q.ID, fmt.Sprintf("%d/%d верно, медиана ответа %d мс", q.Correct, total, med)); err != nil {
					return nil, err
				}
			}
		}
		before := 1000
		if q.RatingBefore != nil {
			before = *q.RatingBefore
		}
		// рейтинг мог измениться (сброс админом): считаем от текущего
		var cur int
		if err := tx.QueryRow(ctx, `SELECT rating FROM users WHERE id = $1 FOR UPDATE`, q.UserID).Scan(&cur); err != nil {
			return nil, err
		}
		delta, win := ratingDelta(cur, perf)
		if q.Flagged && delta > 0 {
			withheld, delta = delta, 0
			res.Notes = append(res.Notes, "рост рейтинга заморожен до проверки администратором")
		}
		after := cur + delta
		res.RatingBefore, res.RatingAfter, res.RatingDelta, res.Win = &before, &after, delta, win
		rk := rankFor(after)
		res.Rank = &rk
		q.RatingAfter = &after
		winInt := 0
		if win {
			winInt = 1
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET rating = $2, ranked_games = ranked_games + 1, ranked_wins = ranked_wins + $3 WHERE id = $1`,
			q.UserID, after, winInt); err != nil {
			return nil, err
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE users SET points = points + $2, games = games + 1, best_streak = GREATEST(best_streak, $3) WHERE id = $1`,
		q.UserID, q.Score, q.MaxStreak); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE quizzes SET status = $2, finished_at = now(), rating_after = $3, flagged = $4, withheld = $5 WHERE id = $1`,
		q.ID, status, q.RatingAfter, q.Flagged, withheld); err != nil {
		return nil, err
	}
	q.Status = status
	switch q.Mode {
	case "duel":
		if err := duelQuizFinished(ctx, tx, q); err != nil {
			return nil, err
		}
	case "tournament":
		if err := tourQuizFinished(ctx, tx, q); err != nil {
			return nil, err
		}
	}

	ach, err := checkAchievements(ctx, tx, q.UserID, q, res)
	if err != nil {
		return nil, err
	}
	res.NewAchievements = ach
	return res, nil
}

func medianCorrectMs(ctx context.Context, tx pgx.Tx, quizID string) (int, error) {
	rows, err := tx.Query(ctx, `SELECT ms FROM quiz_answers WHERE quiz_id = $1 AND correct`, quizID)
	if err != nil {
		return 0, err
	}
	ms, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil || len(ms) == 0 {
		return 0, err
	}
	sort.Ints(ms)
	return ms[len(ms)/2], nil
}

func addFlag(ctx context.Context, tx pgx.Tx, userID int64, quizID, reason string) error {
	_, err := tx.Exec(ctx, `INSERT INTO cheat_flags (user_id, quiz_id, reason) VALUES ($1, $2, $3)`, userID, quizID, reason)
	return err
}

// abandonStaleQuizzes закрывает брошенные квизы: ранговые через 15 минут, тренировки через час.
// Брошенный ранговый считается: неотвеченные вопросы — неверные. Сбежать от поражения нельзя.
func abandonStaleQuizzes(ctx context.Context) error {
	return abandonWhere(ctx, `status = 'active' AND (
		(mode = 'ranked' AND started_at < now() - interval '15 minutes') OR
		(mode = 'duel' AND started_at < now() - interval '10 minutes') OR
		(mode = 'tournament' AND started_at < now() - interval '20 minutes') OR
		(mode = 'exam' AND started_at < now() - interval '40 minutes') OR
		(mode = 'practice' AND started_at < now() - interval '1 hour'))`)
}

func abandonWhere(ctx context.Context, where string, args ...any) error {
	rows, err := db.Query(ctx, `SELECT id, user_id FROM quizzes WHERE `+where, args...)
	if err != nil {
		return err
	}
	type ref struct {
		id  string
		uid int64
	}
	var list []ref
	for rows.Next() {
		var x ref
		rows.Scan(&x.id, &x.uid)
		list = append(list, x)
	}
	rows.Close()
	for _, x := range list {
		tx, err := db.Begin(ctx)
		if err != nil {
			return err
		}
		q, err := lockQuiz(ctx, tx, x.id, x.uid)
		if err == nil && q.Status == "active" {
			_, err = finishQuiz(ctx, tx, q, "abandoned")
		}
		if err == nil {
			err = tx.Commit(ctx)
		}
		tx.Rollback(ctx)
		if err != nil {
			return err
		}
	}
	return nil
}

// ---------- итоги и история ----------

// GET /api/quiz/{id}/result — итог законченного квиза с разбором всех вопросов
func quizResultHandler(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	q, err := scanQuiz(db.QueryRow(r.Context(), `SELECT `+quizCols+` FROM quizzes WHERE id = $1 AND user_id = $2`, r.PathValue("id"), u.ID))
	if errors.Is(err, pgx.ErrNoRows) {
		apiError(w, http.StatusNotFound, "квиз не найден")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if q.Status == "active" {
		apiError(w, http.StatusConflict, "квиз ещё идёт")
		return
	}
	if msg := quizReviewLocked(r.Context(), q); msg != "" {
		apiError(w, http.StatusConflict, msg)
		return
	}
	rows, err := db.Query(r.Context(), `SELECT idx, answer, correct, points, ms FROM quiz_answers WHERE quiz_id = $1 ORDER BY idx`, q.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	given := map[int]map[string]any{}
	for rows.Next() {
		var idx, points, ms int
		var ans string
		var ok bool
		rows.Scan(&idx, &ans, &ok, &points, &ms)
		given[idx] = map[string]any{"answer": ans, "correct": ok, "points": points, "ms": ms}
	}
	review := []map[string]any{}
	for i, qq := range q.Questions {
		item := map[string]any{"index": i, "type": qq.Type, "prompt": qq.Prompt, "options": qq.Options, "explain": qq.Explain}
		if qq.Type == "map" {
			item["lat"], item["lng"] = qq.Lat, qq.Lng
		} else {
			item["correct_option"] = qq.Answer
		}
		if g, ok := given[i]; ok {
			item["given"] = g
		}
		review = append(review, item)
	}
	delta := 0
	if q.RatingBefore != nil && q.RatingAfter != nil {
		delta = *q.RatingAfter - *q.RatingBefore
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": q.ID, "mode": q.Mode, "status": q.Status, "correct": q.Correct, "total": len(q.Questions),
		"score": q.Score, "max_streak": q.MaxStreak, "rating_before": q.RatingBefore, "rating_after": q.RatingAfter,
		"rating_delta": delta, "flagged": q.Flagged, "review": review, "violations": q.FocusLost, "ref": q.Ref,
	})
}

// GET /api/quiz/history — последние 20 квизов игрока
func quizHistory(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	rows, err := db.Query(r.Context(), `
		SELECT id, mode, status, correct, jsonb_array_length(questions), score, rating_before, rating_after, started_at
		FROM quizzes WHERE user_id = $1 ORDER BY started_at DESC LIMIT 20`, u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id, mode, status string
		var correct, total, score int
		var rb, ra *int
		var started any
		rows.Scan(&id, &mode, &status, &correct, &total, &score, &rb, &ra, &started)
		list = append(list, map[string]any{"id": id, "mode": mode, "status": status, "correct": correct,
			"total": total, "score": score, "rating_before": rb, "rating_after": ra, "started_at": started})
	}
	writeJSON(w, http.StatusOK, list)
}

// blind: в режиме ЕНТ и турнире во время игры не говорим, верен ли ответ, — как на настоящем
// экзамене. Иначе в турнире первые игроки могли бы раздать ответы остальным.
// Разбор с правильными ответами — после экзамена или после окончания турнира.
func blind(mode string, res map[string]any) map[string]any {
	if mode != "exam" && mode != "tournament" {
		return res
	}
	out := map[string]any{"index": res["index"], "finished": res["finished"], "hidden": true}
	if res["timeout"] != nil {
		out["timeout"] = true
	}
	if res["rejected"] != nil {
		out["rejected"] = res["rejected"]
	}
	if r, ok := res["result"]; ok && mode == "exam" {
		out["result"] = r
	}
	return out
}

func hideFor(mode string, v int) any {
	if mode == "exam" || mode == "tournament" {
		return nil
	}
	return v
}
