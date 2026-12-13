package main

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// POST /api/reports {kind, target, message}
func createUserReport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind    string `json:"kind"`
		Target  string `json:"target"`
		Message string `json:"message"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Kind = strings.TrimSpace(in.Kind)
	in.Target = strings.TrimSpace(in.Target)
	in.Message = strings.TrimSpace(in.Message)
	if in.Kind != "cheater" && in.Kind != "bug" {
		apiError(w, http.StatusBadRequest, "выберите жалобу на читера или баг сайта")
		return
	}
	if len([]rune(in.Message)) < 8 || len([]rune(in.Message)) > 1500 {
		apiError(w, http.StatusBadRequest, "описание должно содержать от 8 до 1500 символов")
		return
	}
	user := currentUser(r)
	var targetID any
	if in.Kind == "cheater" {
		if in.Target == "" || len([]rune(in.Target)) > 24 {
			apiError(w, http.StatusBadRequest, "укажите логин игрока")
			return
		}
		var id int64
		err := db.QueryRow(r.Context(), `SELECT id FROM users WHERE lower(username) = lower($1)`, in.Target).Scan(&id)
		if err != nil {
			apiError(w, http.StatusNotFound, "игрок с таким логином не найден")
			return
		}
		if id == user.ID {
			apiError(w, http.StatusBadRequest, "нельзя пожаловаться на свой аккаунт")
			return
		}
		targetID = id
	}
	var id int64
	err := db.QueryRow(r.Context(), `
		INSERT INTO user_reports (reporter_id, reported_user_id, kind, message)
		VALUES ($1, $2, $3, $4) RETURNING id`, user.ID, targetID, in.Kind, in.Message).Scan(&id)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "id": id})
}

// GET /api/admin/reports — открытые жалобы и сообщения об ошибках.
func adminReports(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(r.Context(), `
		SELECT f.id, f.kind, f.message, f.status, f.created_at,
		       reporter.username, target.id, target.username
		FROM user_reports f
		JOIN users reporter ON reporter.id = f.reporter_id
		LEFT JOIN users target ON target.id = f.reported_user_id
		WHERE $1 OR f.status = 'open'
		ORDER BY (f.status = 'open') DESC, f.created_at DESC LIMIT 300`, r.URL.Query().Get("all") == "1")
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id int64
		var kind, message, status, reporter string
		var targetID *int64
		var target *string
		var created time.Time
		if err := rows.Scan(&id, &kind, &message, &status, &created, &reporter, &targetID, &target); err != nil {
			serverError(w, err)
			return
		}
		list = append(list, map[string]any{"id": id, "kind": kind, "message": message,
			"status": status, "created_at": created, "reporter": reporter, "target_id": targetID, "target": target})
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// POST /api/admin/reports/{id}/resolve — mark an item reviewed.
func adminResolveReport(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	tag, err := db.Exec(r.Context(), `UPDATE user_reports SET status = 'reviewed', resolved_at = now() WHERE id = $1 AND status = 'open'`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		apiError(w, http.StatusConflict, "обращение уже разобрано или не найдено")
		return
	}
	logAdmin(r.Context(), currentUser(r).ID, "report:reviewed", strconv.FormatInt(id, 10))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// GET /api/admin/questions — вопросы, добавленные администраторами.
func adminQuestions(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(r.Context(), `
		SELECT q.id, q.lang, q.section, q.level, q.question, q.answer,
		       q.wrong1, q.wrong2, q.wrong3, coalesce(u.username, '?'), q.created_at
		FROM custom_questions q LEFT JOIN users u ON u.id = q.created_by
		ORDER BY q.id DESC LIMIT 300`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id int64
		var lang, section, question, answer, w1, w2, w3, creator string
		var level int
		var created time.Time
		if err := rows.Scan(&id, &lang, &section, &level, &question, &answer, &w1, &w2, &w3, &creator, &created); err != nil {
			serverError(w, err)
			return
		}
		list = append(list, map[string]any{"id": id, "lang": lang, "section": section, "level": level,
			"question": question, "answer": answer, "wrong": []string{w1, w2, w3}, "creator": creator, "created_at": created})
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// loadCustomBank makes persisted admin questions available to every quiz language after a restart.
func loadCustomBank(ctx context.Context) error {
	rows, err := db.Query(ctx, `SELECT id, lang, section, level, question, answer, wrong1, wrong2, wrong3 FROM custom_questions ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var lang, section, question, answer, w1, w2, w3 string
		var level int
		if err := rows.Scan(&id, &lang, &section, &level, &question, &answer, &w1, &w2, &w3); err != nil {
			return err
		}
		addBankQuestion(bankQuestionFromInput(id, lang, section, level, question, answer, []string{w1, w2, w3}))
	}
	return rows.Err()
}

type questionInput struct {
	Lang     string   `json:"lang"`
	Section  string   `json:"section"`
	Level    int      `json:"level"`
	Question string   `json:"question"`
	Answer   string   `json:"answer"`
	Wrong    []string `json:"wrong"`
	Text     string   `json:"text"`
}

func parseQuestionText(text string) ([][5]string, error) {
	var out [][5]string
	for lineNo, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) != 5 {
			parts = strings.Split(line, "|")
		}
		if len(parts) != 5 {
			return nil, fmt.Errorf("строка %d: нужно 5 полей через табуляцию или |", lineNo+1)
		}
		var row [5]string
		for i := range parts {
			row[i] = strings.TrimSpace(parts[i])
			if row[i] == "" {
				return nil, fmt.Errorf("строка %d: все 5 полей обязательны", lineNo+1)
			}
		}
		out = append(out, row)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("добавьте хотя бы один вопрос")
	}
	if len(out) > 100 {
		return nil, fmt.Errorf("за раз можно добавить не больше 100 вопросов")
	}
	return out, nil
}

func bankQuestionFromInput(id int64, lang, section string, level int, question, answer string, wrong []string) BankQ {
	translation := func(text string) Tr {
		tr := Tr{}
		switch lang {
		case "kk":
			tr.KK = text
		case "en":
			tr.EN = text
		default:
			tr.RU = text
		}
		return tr
	}
	return BankQ{ID: fmt.Sprintf("custom-%d", id), Lang: lang, Section: section, Level: level, Kind: "custom",
		Q: translation(question), A: translation(answer), Wrong: []Tr{translation(wrong[0]), translation(wrong[1]), translation(wrong[2])}}
}

// POST /api/admin/questions — one question or a batch of pipe/tab-separated TXT rows.
func adminAddQuestions(w http.ResponseWriter, r *http.Request) {
	var in questionInput
	if !readJSON(w, r, &in) {
		return
	}
	in.Lang = strings.TrimSpace(in.Lang)
	in.Section = strings.TrimSpace(in.Section)
	if !langs[in.Lang] || !sections[in.Section] || in.Level < 1 || in.Level > 4 {
		apiError(w, http.StatusBadRequest, "укажите язык, раздел и сложность A–D")
		return
	}
	var questions [][5]string
	if strings.TrimSpace(in.Text) != "" {
		parsed, err := parseQuestionText(in.Text)
		if err != nil {
			apiError(w, http.StatusBadRequest, err.Error())
			return
		}
		questions = parsed
	} else {
		in.Question, in.Answer = strings.TrimSpace(in.Question), strings.TrimSpace(in.Answer)
		if len(in.Wrong) != 3 {
			apiError(w, http.StatusBadRequest, "укажите три неправильных варианта")
			return
		}
		row := [5]string{in.Question, in.Answer, strings.TrimSpace(in.Wrong[0]), strings.TrimSpace(in.Wrong[1]), strings.TrimSpace(in.Wrong[2])}
		for _, field := range row {
			if field == "" || len([]rune(field)) > 500 {
				apiError(w, http.StatusBadRequest, "все поля обязательны, максимум 500 символов на поле")
				return
			}
		}
		questions = append(questions, row)
	}
	ctx := r.Context()
	tx, err := db.Begin(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	adminID := currentUser(r).ID
	var ids []int64
	for _, q := range questions {
		for _, field := range q {
			if len([]rune(field)) > 500 {
				apiError(w, http.StatusBadRequest, "максимум 500 символов на поле вопроса или ответа")
				return
			}
		}
		var id int64
		err = tx.QueryRow(ctx, `
			INSERT INTO custom_questions (lang, section, level, question, answer, wrong1, wrong2, wrong3, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`,
			in.Lang, in.Section, in.Level, q[0], q[1], q[2], q[3], q[4], adminID).Scan(&id)
		if err != nil {
			serverError(w, err)
			return
		}
		ids = append(ids, id)
	}
	if err := tx.Commit(ctx); err != nil {
		serverError(w, err)
		return
	}
	for i, q := range questions {
		addBankQuestion(bankQuestionFromInput(ids[i], in.Lang, in.Section, in.Level, q[0], q[1], []string{q[2], q[3], q[4]}))
	}
	logAdmin(ctx, adminID, "questions:add", fmt.Sprintf("%d question(s)", len(questions)))
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "created": len(questions)})
}

func adminKick(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	admin := currentUser(r)
	if id == admin.ID {
		apiError(w, http.StatusBadRequest, "нельзя выгнать текущий аккаунт")
		return
	}
	tag, err := db.Exec(r.Context(), `DELETE FROM sessions WHERE user_id = $1`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	var exists bool
	if err := db.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM users WHERE id = $1)`, id).Scan(&exists); err != nil {
		serverError(w, err)
		return
	}
	if !exists {
		apiError(w, http.StatusNotFound, "нет такого игрока")
		return
	}
	logAdmin(r.Context(), admin.ID, "kick", fmt.Sprintf("user %d, sessions %d", id, tag.RowsAffected()))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func adminAdjustRating(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Delta int    `json:"delta"`
		Kind  string `json:"kind"` // rating (ранговый), duel или tournament
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Delta == 0 || in.Delta < -5000 || in.Delta > 5000 {
		apiError(w, http.StatusBadRequest, "изменение рейтинга должно быть от −5000 до 5000 и не равно нулю")
		return
	}
	col := map[string]string{"": "rating", "rating": "rating", "duel": "duel_rating", "tournament": "tour_rating"}[in.Kind]
	if col == "" {
		apiError(w, http.StatusBadRequest, "kind: rating, duel или tournament")
		return
	}
	tag, err := db.Exec(r.Context(), `UPDATE users SET `+col+` = GREATEST(`+col+` + $2, 0) WHERE id = $1`, id, in.Delta)
	if err != nil {
		serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		apiError(w, http.StatusNotFound, "нет такого игрока")
		return
	}
	logAdmin(r.Context(), currentUser(r).ID, "rating:adjust", fmt.Sprintf("user %d %s %+d", id, col, in.Delta))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func adminAdjustPoints(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Delta int64 `json:"delta"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Delta == 0 || in.Delta < -1000000000 || in.Delta > 1000000000 {
		apiError(w, http.StatusBadRequest, "изменение очков должно быть от −1 000 000 000 до 1 000 000 000 и не равно нулю")
		return
	}
	tag, err := db.Exec(r.Context(), `UPDATE users SET points = GREATEST(points + $2, 0) WHERE id = $1`, id, in.Delta)
	if err != nil {
		serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		apiError(w, http.StatusNotFound, "нет такого игрока")
		return
	}
	logAdmin(r.Context(), currentUser(r).ID, "points:adjust", fmt.Sprintf("user %d %+d", id, in.Delta))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// DELETE /api/admin/questions/{id} — убрать добавленный админом вопрос.
func adminDeleteQuestion(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	tag, err := db.Exec(r.Context(), `DELETE FROM custom_questions WHERE id = $1`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		apiError(w, http.StatusNotFound, "вопрос не найден")
		return
	}
	removeBankQuestion(fmt.Sprintf("custom-%d", id))
	logAdmin(r.Context(), currentUser(r).ID, "questions:delete", strconv.FormatInt(id, 10))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
