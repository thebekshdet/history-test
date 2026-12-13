package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// Страница админки встроена в программу и не лежит в web/: её нельзя найти перебором файлов.
// Открывается только по секретному адресу ADMIN_PATH; данные она берёт из /api/admin/*,
// а эти адреса для всех, кроме админов, отвечают 404.
//
//go:embed admin.html
var adminHTML []byte

func serveAdminPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	w.Write(adminHTML)
}

func logAdmin(ctx context.Context, adminID int64, action, target string) {
	db.Exec(ctx, `INSERT INTO admin_log (admin_id, action, target) VALUES ($1, $2, $3)`, adminID, action, target)
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		apiError(w, http.StatusBadRequest, "неверный id")
		return 0, false
	}
	return id, true
}

// GET /api/admin/stats
func adminStats(w http.ResponseWriter, r *http.Request) {
	var users, active24, quizzes, ranked, openFlags, banned int
	err := db.QueryRow(r.Context(), `SELECT
		(SELECT count(*) FROM users),
		(SELECT count(DISTINCT user_id) FROM quizzes WHERE started_at > now() - interval '24 hours'),
		(SELECT count(*) FROM quizzes WHERE status <> 'active'),
		(SELECT count(*) FROM quizzes WHERE status <> 'active' AND mode = 'ranked'),
		(SELECT count(*) FROM cheat_flags WHERE resolved IS NULL),
		(SELECT count(*) FROM users WHERE banned)`).Scan(&users, &active24, &quizzes, &ranked, &openFlags, &banned)
	if err != nil {
		serverError(w, err)
		return
	}
	// самые трудные вопросы по типам: где чаще ошибаются
	rows, err := db.Query(r.Context(), `
		SELECT q.questions->a.idx->>'type' AS type, count(*), avg(a.correct::int)
		FROM quiz_answers a JOIN quizzes q ON q.id = a.quiz_id
		GROUP BY 1 ORDER BY 3`)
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
		byType = append(byType, map[string]any{"type": t, "answers": n, "accuracy": int(acc*100 + 0.5)})
	}
	rows.Close()
	writeJSON(w, http.StatusOK, map[string]any{
		"users": users, "active_24h": active24, "quizzes": quizzes, "ranked": ranked,
		"open_flags": openFlags, "banned": banned, "accuracy_by_type": byType,
	})
}

// GET /api/admin/users?q=часть_логина
func adminUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(r.Context(), `
		SELECT u.id, u.username, u.role, u.rating, u.points, u.games, u.ranked_games, u.banned, u.created_at, u.duel_rating, u.tour_rating,
		       (SELECT count(*) FROM cheat_flags f WHERE f.user_id = u.id AND f.resolved IS NULL)
		FROM users u WHERE u.username ILIKE '%' || $1 || '%'
		ORDER BY u.created_at DESC LIMIT 100`, r.URL.Query().Get("q"))
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id int64
		var name, role string
		var rating, games, rg, flags, duel, tour int
		var points int64
		var banned bool
		var created time.Time
		rows.Scan(&id, &name, &role, &rating, &points, &games, &rg, &banned, &created, &duel, &tour, &flags)
		list = append(list, map[string]any{"id": id, "username": name, "role": role, "rating": rating,
			"rank": rankFor(rating).Name, "points": points, "games": games, "ranked_games": rg,
			"banned": banned, "created_at": created, "open_flags": flags, "duel_rating": duel, "tour_rating": tour})
	}
	writeJSON(w, http.StatusOK, list)
}

// POST /api/admin/users/{id}/ban {banned: true|false}
// Бан сразу закрывает все сессии игрока.
func adminBan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Banned bool `json:"banned"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	admin := currentUser(r)
	if id == admin.ID {
		apiError(w, http.StatusBadRequest, "себя заблокировать нельзя")
		return
	}
	tag, err := db.Exec(r.Context(), `UPDATE users SET banned = $2 WHERE id = $1`, id, in.Banned)
	if err != nil {
		serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		apiError(w, http.StatusNotFound, "нет такого игрока")
		return
	}
	if in.Banned {
		db.Exec(r.Context(), `DELETE FROM sessions WHERE user_id = $1`, id)
	}
	logAdmin(r.Context(), admin.ID, map[bool]string{true: "ban", false: "unban"}[in.Banned], strconv.FormatInt(id, 10))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// POST /api/admin/users/{id}/role {role: "player"|"admin"}
func adminRole(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Role string `json:"role"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Role != "player" && in.Role != "admin" {
		apiError(w, http.StatusBadRequest, "role: player или admin")
		return
	}
	admin := currentUser(r)
	if id == admin.ID && in.Role != "admin" {
		apiError(w, http.StatusBadRequest, "нельзя снять админа с самого себя")
		return
	}
	if _, err := db.Exec(r.Context(), `UPDATE users SET role = $2 WHERE id = $1`, id, in.Role); err != nil {
		serverError(w, err)
		return
	}
	logAdmin(r.Context(), admin.ID, "role:"+in.Role, strconv.FormatInt(id, 10))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// POST /api/admin/users/{id}/reset-rating {} — рейтинг обратно на 1000
func adminResetRating(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := db.Exec(r.Context(), `UPDATE users SET rating = 1000 WHERE id = $1`, id); err != nil {
		serverError(w, err)
		return
	}
	logAdmin(r.Context(), currentUser(r).ID, "reset-rating", strconv.FormatInt(id, 10))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// GET /api/admin/flags?all=1 — подозрительные квизы (по умолчанию только неразобранные)
func adminFlags(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(r.Context(), `
		SELECT f.id, f.user_id, u.username, f.quiz_id, q.mode, q.correct, jsonb_array_length(q.questions),
		       q.score, q.withheld, f.reason, f.resolved, f.created_at
		FROM cheat_flags f JOIN users u ON u.id = f.user_id LEFT JOIN quizzes q ON q.id = f.quiz_id
		WHERE $1 OR f.resolved IS NULL
		ORDER BY f.created_at DESC LIMIT 200`, r.URL.Query().Get("all") == "1")
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id, uid int64
		var name, reason string
		var quizID, mode, resolved *string
		var correct, total, score, withheld *int
		var created time.Time
		rows.Scan(&id, &uid, &name, &quizID, &mode, &correct, &total, &score, &withheld, &reason, &resolved, &created)
		list = append(list, map[string]any{"id": id, "user_id": uid, "username": name, "quiz_id": quizID,
			"mode": mode, "correct": correct, "total": total, "score": score, "withheld": withheld,
			"reason": reason, "resolved": resolved, "created_at": created})
	}
	writeJSON(w, http.StatusOK, list)
}

// POST /api/admin/flags/{id}/resolve {action}
//   - dismiss — ложная тревога: вернуть игроку замороженный рост рейтинга;
//   - revert  — списывание: снять очки квиза и откатить рейтинг матча;
//   - ban     — revert + блокировка аккаунта.
func adminResolveFlag(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Action string `json:"action"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Action != "dismiss" && in.Action != "revert" && in.Action != "ban" {
		apiError(w, http.StatusBadRequest, "action: dismiss, revert или ban")
		return
	}
	ctx := r.Context()
	tx, err := db.Begin(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback(ctx)

	var uid int64
	var quizID *string
	var resolved *string
	err = tx.QueryRow(ctx, `SELECT user_id, quiz_id, resolved FROM cheat_flags WHERE id = $1 FOR UPDATE`, id).Scan(&uid, &quizID, &resolved)
	if errors.Is(err, pgx.ErrNoRows) {
		apiError(w, http.StatusNotFound, "флаг не найден")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if resolved != nil {
		apiError(w, http.StatusConflict, "флаг уже разобран: "+*resolved)
		return
	}

	if quizID != nil {
		// у одного квиза может быть несколько флагов: последствия применяем один раз
		var score, withheld int
		var rb, ra *int
		// квиз ещё идёт (бот бросил его на середине): сначала закрываем как брошенный,
		// чтобы очки и рейтинг были посчитаны, и только потом применяем решение
		q, err := lockQuiz(ctx, tx, *quizID, uid)
		if err == nil && q.Status == "active" {
			_, err = finishQuiz(ctx, tx, q, "abandoned")
		}
		if err != nil {
			serverError(w, err)
			return
		}
		err = tx.QueryRow(ctx, `SELECT score, withheld, rating_before, rating_after FROM quizzes WHERE id = $1`, *quizID).
			Scan(&score, &withheld, &rb, &ra)
		if err != nil {
			serverError(w, err)
			return
		}
		switch in.Action {
		case "dismiss":
			if withheld > 0 {
				tx.Exec(ctx, `UPDATE users SET rating = rating + $2 WHERE id = $1`, uid, withheld)
				tx.Exec(ctx, `UPDATE quizzes SET withheld = 0, rating_after = rating_after + $2 WHERE id = $1`, *quizID, withheld)
			}
		case "revert", "ban":
			if score > 0 || withheld > 0 {
				ratingBack := 0
				if rb != nil && ra != nil && *ra > *rb {
					ratingBack = *ra - *rb
				}
				tx.Exec(ctx, `UPDATE users SET points = GREATEST(points - $2, 0), rating = GREATEST(rating - $3, 0) WHERE id = $1`,
					uid, score, ratingBack)
				tx.Exec(ctx, `UPDATE quizzes SET score = 0, withheld = 0, rating_after = rating_after - $2 WHERE id = $1`, *quizID, ratingBack)
			}
		}
		// разбираем сразу все флаги этого квиза
		_, err = tx.Exec(ctx, `UPDATE cheat_flags SET resolved = $2 WHERE quiz_id = $1 AND resolved IS NULL`, *quizID, in.Action)
	} else {
		_, err = tx.Exec(ctx, `UPDATE cheat_flags SET resolved = $2 WHERE id = $1`, id, in.Action)
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if in.Action == "ban" {
		tx.Exec(ctx, `UPDATE users SET banned = true WHERE id = $1 AND role <> 'admin'`, uid)
		tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, uid)
	}
	if err := tx.Commit(ctx); err != nil {
		serverError(w, err)
		return
	}
	logAdmin(ctx, currentUser(r).ID, "flag:"+in.Action, fmt.Sprintf("flag %d user %d", id, uid))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// GET /api/admin/quizzes?user_id=N — последние квизы (всех или одного игрока)
func adminQuizzes(w http.ResponseWriter, r *http.Request) {
	uid, _ := strconv.ParseInt(r.URL.Query().Get("user_id"), 10, 64)
	rows, err := db.Query(r.Context(), `
		SELECT q.id, u.username, q.mode, q.status, q.correct, jsonb_array_length(q.questions), q.score,
		       q.rating_before, q.rating_after, q.focus_lost, q.flagged, q.started_at,
		       (SELECT avg(ms)::int FROM quiz_answers a WHERE a.quiz_id = q.id)
		FROM quizzes q JOIN users u ON u.id = q.user_id
		WHERE $1 = 0 OR q.user_id = $1
		ORDER BY q.started_at DESC LIMIT 100`, uid)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id, name, mode, status string
		var correct, total, score, focus int
		var rb, ra, avgMs *int
		var flagged bool
		var started time.Time
		rows.Scan(&id, &name, &mode, &status, &correct, &total, &score, &rb, &ra, &focus, &flagged, &started, &avgMs)
		list = append(list, map[string]any{"id": id, "username": name, "mode": mode, "status": status,
			"correct": correct, "total": total, "score": score, "rating_before": rb, "rating_after": ra,
			"focus_lost": focus, "flagged": flagged, "started_at": started, "avg_ms": avgMs})
	}
	writeJSON(w, http.StatusOK, list)
}

// GET /api/admin/log — журнал действий админов
func adminLog(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(r.Context(), `
		SELECT l.created_at, coalesce(u.username, '?'), l.action, l.target
		FROM admin_log l LEFT JOIN users u ON u.id = l.admin_id
		ORDER BY l.id DESC LIMIT 200`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var t time.Time
		var who, action, target string
		rows.Scan(&t, &who, &action, &target)
		list = append(list, map[string]any{"at": t, "admin": who, "action": action, "target": target})
	}
	writeJSON(w, http.StatusOK, list)
}
