package main

// Режим ЕНТ, дуэли 1 на 1 и турнир дня.
//
// Все три режима — это обычные квизы (таблица quizzes) со своим mode: вопросы, таймер,
// проверка ответов и античит общие. Здесь — только то, что сверху: подбор соперника,
// общий набор вопросов, отдельные рейтинги дуэлей и турниров.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	examQuestions      = 20 // как блок «История Казахстана» на ЕНТ
	examViolationLimit = 3  // третье нарушение — экзамен аннулирован
	duelQuestions      = 10
	duelK              = 32 // Эло для дуэлей
	duelWaitSeen       = 12 * time.Second
	tourQuestions      = 15
	tourMaxDelta       = 40 // победитель турнира +40, последний −40
	tourSoloDelta      = 5  // если сыграл один — небольшой плюс за участие
)

var (
	examLevels = []int{1, 1, 1, 1, 1, 2, 2, 2, 2, 2, 3, 3, 3, 3, 3, 4, 4, 4, 4, 4}
	tourLevels = []int{1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3, 4, 4, 4, 4}
	bankByID   map[string]BankQ
)

// violationKinds — что фронт может сообщить. Остальное отбрасывается.
var violationKinds = map[string]string{
	"tab":        "ушёл со вкладки",
	"blur":       "переключился на другое окно",
	"fullscreen": "вышел из полноэкранного режима",
	"camera":     "долго смотрел в сторону от экрана",
	"face":       "лица нет в кадре",
	"faces":      "в кадре несколько человек",
	"copy":       "пытался скопировать вопрос",
}

// ladder выбирает вопросы банка по лестнице уровней, без повторов и вперемешку по разделам.
func ladder(levels []int) []BankQ {
	used := map[string]bool{}
	var out []BankQ
	for _, lv := range levels {
		pool := entFilter("", lv, "")
		shuffle(pool)
		for _, b := range pool {
			if !used[b.ID] {
				used[b.ID] = true
				out = append(out, b)
				break
			}
		}
	}
	return out
}

func idsOf(list []BankQ) []string {
	ids := make([]string, len(list))
	for i, b := range list {
		ids[i] = b.ID
	}
	return ids
}

// questionsFromIDs — одни и те же вопросы для всех участников, каждый на своём языке.
// Варианты перемешиваются у каждого по-своему.
func questionsFromIDs(ids []string, lang string) []Question {
	qs := make([]Question, 0, len(ids))
	for _, id := range ids {
		bankMu.RLock()
		b, ok := bankByID[id]
		bankMu.RUnlock()
		if ok {
			qs = append(qs, entQuestion(b, lang))
		}
	}
	return qs
}

func indexBank() {
	bankMu.Lock()
	defer bankMu.Unlock()
	bankByID = make(map[string]BankQ, len(bank))
	for _, b := range bank {
		bankByID[b.ID] = b
	}
}

// removeBankQuestion убирает вопрос из выдачи. В bankByID он остаётся,
// чтобы уже начатые тесты с этим вопросом доиграли и показали разбор.
func removeBankQuestion(id string) {
	bankMu.Lock()
	defer bankMu.Unlock()
	out := bank[:0:0]
	for _, b := range bank {
		if b.ID != id {
			out = append(out, b)
		}
	}
	bank = out
}

func addBankQuestion(q BankQ) {
	bankMu.Lock()
	defer bankMu.Unlock()
	bank = append(bank, q)
	if bankByID == nil {
		bankByID = make(map[string]BankQ)
	}
	bankByID[q.ID] = q
}

// insertQuiz создаёт квиз игрока. tx может быть nil.
func insertQuiz(ctx context.Context, tx pgx.Tx, userID int64, mode, lang string, ref *string, qs []Question, ratingBefore *int) (string, error) {
	raw, _ := json.Marshal(qs)
	id := newQuizID()
	sql := `INSERT INTO quizzes (id, user_id, mode, lang, ref, questions, rating_before) VALUES ($1, $2, $3, $4, $5, $6, $7)`
	var err error
	if tx != nil {
		_, err = tx.Exec(ctx, sql, id, userID, mode, lang, ref, raw, ratingBefore)
	} else {
		_, err = db.Exec(ctx, sql, id, userID, mode, lang, ref, raw, ratingBefore)
	}
	return id, err
}

func readLang(lang string) (string, bool) {
	if lang == "" {
		return "ru", true
	}
	return lang, langs[lang]
}

func todayKZ() string { return time.Now().In(almaty()).Format("2006-01-02") }

// ---------- дата ЕНТ ----------

// POST /api/me/ent-date {date: "2027-06-15"} или {date: ""} — убрать
func setEntDate(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var in struct {
		Date string `json:"date"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var val *string
	if in.Date != "" {
		d, err := time.Parse("2006-01-02", in.Date)
		now := time.Now().In(almaty())
		if err != nil || d.Year() < now.Year() || d.Year() > now.Year()+3 {
			apiError(w, http.StatusBadRequest, "дата в формате ГГГГ-ММ-ДД, не дальше трёх лет")
			return
		}
		val = &in.Date
	}
	if _, err := db.Exec(r.Context(), `UPDATE users SET ent_date = $2 WHERE id = $1`, u.ID, val); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ent_date": val})
}

// ---------- нарушения (ЕНТ, ранговый, дуэль, турнир) ----------

// POST /api/quiz/{id}/focus-lost {kind}
// Фронт сообщает о нарушении: ушёл со вкладки, вышел из полного экрана, смотрит в сторону.
// Видео с камеры никуда не отправляется — только вид нарушения.
// В режиме ЕНТ третье нарушение сразу аннулирует экзамен. В ранговом, дуэли и турнире
// третье нарушение = поражение по итогам.
func quizFocusLost(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var in struct {
		Kind string `json:"kind"`
	}
	readJSONQuiet(r, &in)
	if _, ok := violationKinds[in.Kind]; !ok {
		in.Kind = "tab"
	}
	ctx := r.Context()
	tx, err := db.Begin(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	var n int
	var mode string
	err = tx.QueryRow(ctx, `
		UPDATE quizzes SET focus_lost = focus_lost + 1,
			violations = jsonb_set(violations, ARRAY[$3::text], to_jsonb(COALESCE((violations->>$3)::int, 0) + 1))
		WHERE id = $1 AND user_id = $2 AND status = 'active'
		RETURNING focus_lost, mode`, r.PathValue("id"), u.ID, in.Kind).Scan(&n, &mode)
	if errors.Is(err, pgx.ErrNoRows) {
		apiError(w, http.StatusNotFound, "активный квиз не найден")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	limit := focusLostLimit
	if mode == "exam" {
		limit = examViolationLimit
	}
	out := map[string]any{"focus_lost": n, "limit": limit, "kind": in.Kind}
	switch {
	case mode == "practice":
		out["message"] = ""
	case mode == "exam" && n >= limit:
		q, err := lockQuiz(ctx, tx, r.PathValue("id"), u.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		res, err := finishQuiz(ctx, tx, q, "abandoned")
		if err != nil {
			serverError(w, err)
			return
		}
		out["finished"], out["result"] = true, res
		out["message"] = "Экзамен аннулирован: " + violationKinds[in.Kind] + ". Нарушений: " + fmt.Sprint(n) + "."
	case n >= limit:
		out["message"] = "Слишком много нарушений: " + violationKinds[in.Kind] + ". Матч будет засчитан как поражение."
	default:
		out["message"] = fmt.Sprintf("Нарушение: %s. Предупреждение %d из %d.", violationKinds[in.Kind], n, limit-1)
	}
	if err := tx.Commit(ctx); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// readJSONQuiet читает необязательное тело: пустое тело — не ошибка.
func readJSONQuiet(r *http.Request, v any) {
	if r.Body == nil {
		return
	}
	json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<10)).Decode(v)
}

// forfeited — игрок проиграл из-за нарушений (ранговый, дуэль, турнир).
func forfeited(q *quizRow) bool { return q.FocusLost >= focusLostLimit }

// ---------- дуэли ----------

type duelRow struct {
	ID, Status, Lang1 string
	P1                int64
	P2                *int64
	Q1, Q2            *string
	Winner            *int64
	D1, D2            *int
}

const duelCols = `id, status, lang1, p1, p2, q1, q2, winner, d1, d2`

func scanDuel(row pgx.Row) (*duelRow, error) {
	d := &duelRow{}
	return d, row.Scan(&d.ID, &d.Status, &d.Lang1, &d.P1, &d.P2, &d.Q1, &d.Q2, &d.Winner, &d.D1, &d.D2)
}

// POST /api/duel/find {lang}
// Есть другой игрок в поиске — начинаем дуэль с ним. Нет — встаём в очередь.
// Если у игрока уже есть дуэль (идёт или ищет соперника), вернём её.
func duelFind(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var in struct {
		Lang string `json:"lang"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	lang, ok := readLang(in.Lang)
	if !ok {
		apiError(w, http.StatusBadRequest, "lang: kk|ru|en")
		return
	}
	ctx := r.Context()
	if err := abandonStaleQuizzes(ctx); err != nil {
		serverError(w, err)
		return
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	// подбор по очереди: два одновременных поиска не разберут одного соперника
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7001)`); err != nil {
		serverError(w, err)
		return
	}
	tx.Exec(ctx, `UPDATE duels SET status = 'cancelled', finished_at = now() WHERE status = 'waiting' AND seen_at < now() - $1::interval`,
		fmt.Sprintf("%d seconds", int(duelWaitSeen.Seconds())))

	// своя дуэль, которая ещё идёт или ждёт
	d, err := scanDuel(tx.QueryRow(ctx, `SELECT `+duelCols+` FROM duels
		WHERE (p1 = $1 OR p2 = $1) AND status IN ('waiting','active') ORDER BY created_at DESC LIMIT 1`, u.ID))
	if err == nil {
		if d.Status == "active" {
			if mine := duelQuizOf(d, u.ID); mine != nil {
				var st string
				tx.QueryRow(ctx, `SELECT status FROM quizzes WHERE id = $1`, *mine).Scan(&st)
				if st == "active" {
					tx.Commit(ctx)
					writeJSON(w, http.StatusOK, map[string]any{"id": d.ID, "status": d.Status, "resumed": true})
					return
				}
			}
		} else {
			tx.Exec(ctx, `UPDATE duels SET seen_at = now(), lang1 = $2 WHERE id = $1`, d.ID, lang)
			tx.Commit(ctx)
			writeJSON(w, http.StatusOK, map[string]any{"id": d.ID, "status": "waiting"})
			return
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		serverError(w, err)
		return
	}

	// соперник в очереди
	opp, err := scanDuel(tx.QueryRow(ctx, `SELECT `+duelCols+` FROM duels
		WHERE status = 'waiting' AND p1 <> $1 AND lang1 = $2 ORDER BY created_at LIMIT 1 FOR UPDATE`, u.ID, lang))
	if errors.Is(err, pgx.ErrNoRows) {
		id := newQuizID()
		if _, err := tx.Exec(ctx, `INSERT INTO duels (id, p1, lang1) VALUES ($1, $2, $3)`, id, u.ID, lang); err != nil {
			serverError(w, err)
			return
		}
		if err := tx.Commit(ctx); err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "status": "waiting"})
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	// одинаковые вопросы обоим: тот же язык, тот же порядок вариантов, сложность A→D
	qs := questionsFromIDs(idsOf(ladder(rankedLevels)), lang)
	ref := opp.ID
	q1, err := insertQuiz(ctx, tx, opp.P1, "duel", lang, &ref, qs, nil)
	if err != nil {
		serverError(w, err)
		return
	}
	q2, err := insertQuiz(ctx, tx, u.ID, "duel", lang, &ref, qs, nil)
	if err != nil {
		serverError(w, err)
		return
	}
	if _, err := tx.Exec(ctx, `UPDATE duels SET status = 'active', p2 = $2, q1 = $3, q2 = $4, started_at = now() WHERE id = $1`,
		opp.ID, u.ID, q1, q2); err != nil {
		serverError(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": opp.ID, "status": "active"})
}

func duelQuizOf(d *duelRow, userID int64) *string {
	if d.P1 == userID {
		return d.Q1
	}
	if d.P2 != nil && *d.P2 == userID {
		return d.Q2
	}
	return nil
}

type duelSide struct {
	Username   string `json:"username"`
	DuelRating int    `json:"duel_rating"`
	Rank       Rank   `json:"rank"`
	Answered   int    `json:"answered"`
	Correct    int    `json:"correct"`
	Done       bool   `json:"done"`
	Delta      *int   `json:"delta,omitempty"`
}

func duelSideOf(ctx context.Context, userID int64, quizID *string, delta *int) duelSide {
	s := duelSide{Delta: delta}
	db.QueryRow(ctx, `SELECT username, duel_rating FROM users WHERE id = $1`, userID).Scan(&s.Username, &s.DuelRating)
	s.Rank = rankFor(s.DuelRating)
	if quizID != nil {
		var st string
		db.QueryRow(ctx, `SELECT current, correct, status FROM quizzes WHERE id = $1`, *quizID).Scan(&s.Answered, &s.Correct, &st)
		s.Done = st != "active"
	}
	return s
}

// GET /api/duel/{id} — состояние дуэли для участника (фронт опрашивает раз в секунду)
func duelState(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	ctx := r.Context()
	d, err := scanDuel(db.QueryRow(ctx, `SELECT `+duelCols+` FROM duels WHERE id = $1 AND (p1 = $2 OR p2 = $2)`, r.PathValue("id"), u.ID))
	if errors.Is(err, pgx.ErrNoRows) {
		apiError(w, http.StatusNotFound, "дуэль не найдена")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	out := map[string]any{"id": d.ID, "status": d.Status, "total": duelQuestions}
	switch d.Status {
	case "waiting":
		db.Exec(ctx, `UPDATE duels SET seen_at = now() WHERE id = $1`, d.ID)
		var waited int
		db.QueryRow(ctx, `SELECT EXTRACT(EPOCH FROM now() - created_at)::int FROM duels WHERE id = $1`, d.ID).Scan(&waited)
		var inQueue int
		db.QueryRow(ctx, `SELECT count(*) FROM duels WHERE status = 'waiting'`).Scan(&inQueue)
		out["waited_sec"], out["in_queue"] = waited, inQueue
	case "active", "finished":
		// брошенные квизы закрываются здесь же, чтобы дуэль не висела
		abandonStaleQuizzes(ctx)
		if d.Status == "active" {
			if d2, err := scanDuel(db.QueryRow(ctx, `SELECT `+duelCols+` FROM duels WHERE id = $1`, d.ID)); err == nil {
				d = d2
			}
		}
		meFirst := d.P1 == u.ID
		mine, theirs := duelSideOf(ctx, d.P1, d.Q1, d.D1), duelSideOf(ctx, *d.P2, d.Q2, d.D2)
		myQuiz, oppQuiz := d.Q1, d.Q2
		if !meFirst {
			mine, theirs = theirs, mine
			myQuiz, oppQuiz = d.Q2, d.Q1
		}
		_ = oppQuiz
		out["status"], out["me"], out["opponent"], out["quiz_id"] = d.Status, mine, theirs, myQuiz
		if d.Status == "finished" {
			res := "draw"
			if d.Winner != nil {
				res = "lose"
				if *d.Winner == u.ID {
					res = "win"
				}
			}
			out["result"] = res
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// POST /api/duel/{id}/cancel — выйти из поиска (идущую дуэль отменить нельзя)
func duelCancel(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	tag, err := db.Exec(r.Context(), `UPDATE duels SET status = 'cancelled', finished_at = now()
		WHERE id = $1 AND p1 = $2 AND status = 'waiting'`, r.PathValue("id"), u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		apiError(w, http.StatusConflict, "дуэль уже началась или не найдена")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": true})
}

// duelQuizFinished вызывается из finishQuiz в той же транзакции.
// Когда оба участника закончили, подводим итог: больше верных — победа;
// поровну — быстрее по сумме времени; нарушения — поражение.
func duelQuizFinished(ctx context.Context, tx pgx.Tx, q *quizRow) error {
	if q.Ref == nil {
		return nil
	}
	d, err := scanDuel(tx.QueryRow(ctx, `SELECT `+duelCols+` FROM duels WHERE id = $1 FOR UPDATE`, *q.Ref))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if d.Status != "active" || d.Q1 == nil || d.Q2 == nil {
		return nil
	}
	type side struct {
		correct, ms int
		lost        bool
		status      string
	}
	read := func(id string) (side, error) {
		var s side
		var focus int
		var flagged bool
		if id == q.ID {
			s.status, s.correct, focus, flagged = "done", q.Correct, q.FocusLost, q.Flagged
		} else {
			if err := tx.QueryRow(ctx, `SELECT status, correct, focus_lost, flagged FROM quizzes WHERE id = $1`, id).
				Scan(&s.status, &s.correct, &focus, &flagged); err != nil {
				return s, err
			}
		}
		tx.QueryRow(ctx, `SELECT COALESCE(sum(ms), 0)::int FROM quiz_answers WHERE quiz_id = $1`, id).Scan(&s.ms)
		s.lost = focus >= focusLostLimit || flagged
		return s, nil
	}
	a, err := read(*d.Q1)
	if err != nil {
		return err
	}
	b, err := read(*d.Q2)
	if err != nil {
		return err
	}
	if a.status == "active" || b.status == "active" {
		return nil // ждём второго
	}
	// счёт игрока 1: 1 победа, 0.5 ничья, 0 поражение
	score := 0.5
	switch {
	case a.lost && !b.lost:
		score = 0
	case b.lost && !a.lost:
		score = 1
	case a.correct != b.correct:
		score = map[bool]float64{true: 1, false: 0}[a.correct > b.correct]
	case a.ms != b.ms:
		score = map[bool]float64{true: 1, false: 0}[a.ms < b.ms]
	}
	var r1, r2 int
	if err := tx.QueryRow(ctx, `SELECT duel_rating FROM users WHERE id = $1 FOR UPDATE`, d.P1).Scan(&r1); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `SELECT duel_rating FROM users WHERE id = $1 FOR UPDATE`, *d.P2).Scan(&r2); err != nil {
		return err
	}
	d1, d2 := eloDelta(r1, r2, score), eloDelta(r2, r1, 1-score)
	d1, d2 = max(d1, -r1), max(d2, -r2)
	var winner *int64
	if score == 1 {
		winner = &d.P1
	} else if score == 0 {
		winner = d.P2
	}
	upd := `UPDATE users SET duel_rating = duel_rating + $2, duel_games = duel_games + 1, duel_wins = duel_wins + $3 WHERE id = $1`
	if _, err := tx.Exec(ctx, upd, d.P1, d1, b2i(score == 1)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, upd, *d.P2, d2, b2i(score == 0)); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE duels SET status = 'finished', winner = $2, d1 = $3, d2 = $4, finished_at = now() WHERE id = $1`,
		d.ID, winner, d1, d2)
	return err
}

func eloDelta(mine, theirs int, score float64) int {
	exp := 1 / (1 + math.Pow(10, float64(theirs-mine)/400))
	return int(math.Round(duelK * (score - exp)))
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ---------- турнир дня ----------

// ensureTournament создаёт турнир на сегодня: один набор вопросов на всех.
func ensureTournament(ctx context.Context, day string) ([]string, error) {
	ids := idsOf(ladder(tourLevels))
	raw, _ := json.Marshal(ids)
	db.Exec(ctx, `INSERT INTO tournaments (day, bank_ids) VALUES ($1, $2) ON CONFLICT DO NOTHING`, day, raw)
	var stored []byte
	if err := db.QueryRow(ctx, `SELECT bank_ids FROM tournaments WHERE day = $1`, day).Scan(&stored); err != nil {
		return nil, err
	}
	var out []string
	return out, json.Unmarshal(stored, &out)
}

// settleTournaments подводит итоги прошедших дней: место → изменение рейтинга турниров.
func settleTournaments(ctx context.Context) error {
	rows, err := db.Query(ctx, `SELECT day::text FROM tournaments WHERE NOT settled AND day < $1::date`, todayKZ())
	if err != nil {
		return err
	}
	days, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, day := range days {
		if err := settleDay(ctx, day); err != nil {
			return err
		}
	}
	return nil
}

func settleDay(ctx context.Context, day string) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var settled bool
	if err := tx.QueryRow(ctx, `SELECT settled FROM tournaments WHERE day = $1 FOR UPDATE`, day).Scan(&settled); err != nil || settled {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT user_id FROM tournament_entries WHERE day = $1 AND done
		ORDER BY correct DESC, total_ms ASC, user_id`, day)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	n := len(ids)
	for i, uid := range ids {
		delta := tourSoloDelta
		if n > 1 {
			delta = int(math.Round(tourMaxDelta - 2*tourMaxDelta*float64(i)/float64(n-1)))
		}
		var cur int
		if err := tx.QueryRow(ctx, `SELECT tour_rating FROM users WHERE id = $1 FOR UPDATE`, uid).Scan(&cur); err != nil {
			return err
		}
		delta = max(delta, -cur)
		if _, err := tx.Exec(ctx, `UPDATE users SET tour_rating = tour_rating + $2, tour_games = tour_games + 1, tour_wins = tour_wins + $3 WHERE id = $1`,
			uid, delta, b2i(i == 0 && n > 1)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tournament_entries SET place = $3, delta = $4 WHERE day = $1 AND user_id = $2`, day, uid, i+1, delta); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE tournaments SET settled = true WHERE day = $1`, day); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// tourQuizFinished записывает результат в таблицу турнира (из finishQuiz).
func tourQuizFinished(ctx context.Context, tx pgx.Tx, q *quizRow) error {
	correct := q.Correct
	if forfeited(q) || q.Flagged {
		correct = 0 // нарушения — результат не засчитан
	}
	_, err := tx.Exec(ctx, `UPDATE tournament_entries SET done = true, correct = $2, score = $3,
		total_ms = (SELECT COALESCE(sum(ms), 0)::int FROM quiz_answers WHERE quiz_id = $1) WHERE quiz_id = $1`,
		q.ID, correct, q.Score)
	return err
}

// POST /api/tournament/play {lang} — сыграть турнир дня (один раз в день)
func tournamentPlay(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var in struct {
		Lang string `json:"lang"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	lang, ok := readLang(in.Lang)
	if !ok {
		apiError(w, http.StatusBadRequest, "lang: kk|ru|en")
		return
	}
	ctx := r.Context()
	day := todayKZ()
	ids, err := ensureTournament(ctx, day)
	if err != nil {
		serverError(w, err)
		return
	}
	var quizID *string
	var done bool
	err = db.QueryRow(ctx, `SELECT quiz_id, done FROM tournament_entries WHERE day = $1 AND user_id = $2`, day, u.ID).Scan(&quizID, &done)
	if err == nil {
		if done || quizID == nil {
			apiError(w, http.StatusConflict, "сегодня ты уже сыграл турнир — следующий завтра")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": *quizID, "mode": "tournament", "total": len(ids), "resumed": true})
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		serverError(w, err)
		return
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	id, err := insertQuiz(ctx, tx, u.ID, "tournament", lang, &day, questionsFromIDs(ids, lang), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	if _, err := tx.Exec(ctx, `INSERT INTO tournament_entries (day, user_id, quiz_id) VALUES ($1, $2, $3)`, day, u.ID, id); err != nil {
		apiError(w, http.StatusConflict, "сегодня ты уже сыграл турнир — следующий завтра")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "mode": "tournament", "total": len(ids), "resumed": false})
}

// GET /api/tournament — турнир дня: таблица, моё место, итоги вчерашнего
func tournamentState(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	ctx := r.Context()
	if err := settleTournaments(ctx); err != nil {
		serverError(w, err)
		return
	}
	day := todayKZ()
	loc := almaty()
	now := time.Now().In(loc)
	end := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, loc)

	rows, err := db.Query(ctx, `
		SELECT e.user_id, u.username, e.correct, e.score, e.total_ms
		FROM tournament_entries e JOIN users u ON u.id = e.user_id
		WHERE e.day = $1 AND e.done AND NOT u.banned
		ORDER BY e.correct DESC, e.total_ms ASC, e.user_id LIMIT 50`, day)
	if err != nil {
		serverError(w, err)
		return
	}
	type Row struct {
		Place    int    `json:"place"`
		Username string `json:"username"`
		Correct  int    `json:"correct"`
		Score    int    `json:"score"`
		TimeSec  int    `json:"time_sec"`
		IsMe     bool   `json:"is_me"`
	}
	table := []Row{}
	for rows.Next() {
		var x Row
		var uid int64
		var ms int
		rows.Scan(&uid, &x.Username, &x.Correct, &x.Score, &ms)
		x.Place, x.TimeSec, x.IsMe = len(table)+1, ms/1000, uid == u.ID
		table = append(table, x)
	}
	rows.Close()

	var players int
	db.QueryRow(ctx, `SELECT count(*) FROM tournament_entries WHERE day = $1 AND done`, day).Scan(&players)
	mine := map[string]any{"played": false}
	var quizID *string
	var done bool
	var correct int
	if db.QueryRow(ctx, `SELECT quiz_id, done, correct FROM tournament_entries WHERE day = $1 AND user_id = $2`, day, u.ID).
		Scan(&quizID, &done, &correct) == nil {
		mine = map[string]any{"played": done, "active": !done, "quiz_id": quizID, "correct": correct}
		if done {
			var place int
			db.QueryRow(ctx, `SELECT count(*) + 1 FROM tournament_entries e
				WHERE e.day = $1 AND e.done AND (e.correct, -e.total_ms) > (SELECT correct, -total_ms FROM tournament_entries WHERE day = $1 AND user_id = $2)`,
				day, u.ID).Scan(&place)
			mine["place"] = place
		}
	}
	var tr, tg, tw int
	db.QueryRow(ctx, `SELECT tour_rating, tour_games, tour_wins FROM users WHERE id = $1`, u.ID).Scan(&tr, &tg, &tw)

	var last map[string]any
	var lday string
	var lplace, ldelta, lplayers int
	if db.QueryRow(ctx, `SELECT e.day::text, e.place, e.delta, (SELECT count(*) FROM tournament_entries x WHERE x.day = e.day AND x.done)
		FROM tournament_entries e WHERE e.user_id = $1 AND e.place IS NOT NULL ORDER BY e.day DESC LIMIT 1`, u.ID).
		Scan(&lday, &lplace, &ldelta, &lplayers) == nil {
		last = map[string]any{"day": lday, "place": lplace, "delta": ldelta, "players": lplayers}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"day": day, "ends_in_sec": int(end.Sub(now).Seconds()), "questions": tourQuestions, "players": players,
		"table": table, "me": mine, "last": last,
		"rating": map[string]any{"value": tr, "rank": rankFor(tr), "games": tg, "wins": tw},
	})
}

// quizReviewLocked — разбор закрыт, пока соперники ещё играют (иначе можно подсказать ответы).
func quizReviewLocked(ctx context.Context, q *quizRow) string {
	if q.Ref == nil {
		return ""
	}
	switch q.Mode {
	case "duel":
		var st string
		db.QueryRow(ctx, `SELECT status FROM duels WHERE id = $1`, *q.Ref).Scan(&st)
		if st == "active" {
			return "разбор откроется, когда соперник закончит"
		}
	case "tournament":
		if *q.Ref >= todayKZ() {
			return "разбор турнира откроется завтра, когда турнир закончится"
		}
	}
	return ""
}

// duelGate синхронизирует раунды дуэли: вопрос №i открывается обоим одновременно
// и с общим таймером; следующий — когда оба ответили или у соперника вышло время.
// Возвращает ответ «ждём соперника» или nil, если вопрос можно выдавать.
func duelGate(ctx context.Context, tx pgx.Tx, q *quizRow) (map[string]any, error) {
	if q.Mode != "duel" || q.Ref == nil {
		return nil, nil
	}
	var q1, q2 *string
	if err := tx.QueryRow(ctx, `SELECT q1, q2 FROM duels WHERE id = $1`, *q.Ref).Scan(&q1, &q2); err != nil || q1 == nil || q2 == nil {
		return nil, nil
	}
	oppID := *q1
	if oppID == q.ID {
		oppID = *q2
	}
	wait := func(answered int) map[string]any {
		return map[string]any{"finished": false, "waiting": true, "opponent_answered": answered, "score": q.Score, "streak": q.Streak, "index": q.Current}
	}
	lockOpp := func() (*quizRow, error) {
		// SKIP LOCKED: если соперник прямо сейчас отвечает, не ждём его блокировку (и не ловим взаимоблокировку)
		return scanQuiz(tx.QueryRow(ctx, `SELECT `+quizCols+` FROM quizzes WHERE id = $1 FOR UPDATE SKIP LOCKED`, oppID))
	}
	opp, err := lockOpp()
	if errors.Is(err, pgx.ErrNoRows) {
		return wait(-1), nil
	}
	if err != nil {
		return nil, err
	}
	// соперник ушёл или думает дольше лимита — засчитываем ему просрочку, чтобы игра шла дальше
	for opp.Status == "active" && opp.Current < q.Current && opp.ElapsedMs != nil &&
		*opp.ElapsedMs > opp.Questions[opp.Current].Limit*1000+graceMs {
		if _, err := applyAnswer(ctx, tx, opp, answerIn{Index: opp.Current}, *opp.ElapsedMs); err != nil {
			return nil, err
		}
		if opp, err = lockOpp(); err != nil {
			return nil, err
		}
	}
	if opp.Status != "active" || opp.Current > q.Current {
		return nil, nil // соперник закончил — доигрываем без ожидания
	}
	if opp.Current < q.Current {
		return wait(opp.Current), nil
	}
	// оба на одном вопросе: общий старт раунда
	if q.ElapsedMs == nil {
		if opp.ElapsedMs != nil {
			_, err = tx.Exec(ctx, `UPDATE quizzes SET sent_at = (SELECT sent_at FROM quizzes WHERE id = $2) WHERE id = $1`, q.ID, oppID)
		} else {
			_, err = tx.Exec(ctx, `UPDATE quizzes SET sent_at = now() WHERE id = ANY($1)`, []string{q.ID, oppID})
		}
	}
	return nil, err
}
