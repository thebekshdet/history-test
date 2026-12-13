package main

import "net/http"

// GET /api/leaderboard?by=rating|points|week|duel|tournament
//   - rating — ранговый рейтинг (только сыгравшие ранговые матчи);
//   - points — все очки за всё время;
//   - week   — очки за последние 7 дней.
//
// Заблокированные не показываются. Если игрок вошёл, в ответе есть его место ("me").
func leaderboard(w http.ResponseWriter, r *http.Request) {
	by := r.URL.Query().Get("by")
	var query string
	switch by {
	case "", "rating":
		by = "rating"
		query = `SELECT id, username, rating, rating, ranked_games FROM users
		         WHERE NOT banned AND ranked_games > 0`
	case "points":
		query = `SELECT id, username, points, rating, games FROM users WHERE NOT banned AND games > 0`
	case "week":
		query = `SELECT u.id, u.username, sum(q.score)::bigint, u.rating, count(*)::int
		         FROM quizzes q JOIN users u ON u.id = q.user_id
		         WHERE NOT u.banned AND q.status <> 'active' AND q.finished_at > now() - interval '7 days'
		         GROUP BY u.id`
	case "duel":
		query = `SELECT id, username, duel_rating, duel_rating, duel_games FROM users WHERE NOT banned AND duel_games > 0`
	case "tournament":
		query = `SELECT id, username, tour_rating, tour_rating, tour_games FROM users WHERE NOT banned AND tour_games > 0`
	default:
		apiError(w, http.StatusBadRequest, "by: rating, points, week, duel или tournament")
		return
	}
	// место считается оконной функцией; при равенстве выше тот, у кого меньше id (раньше зарегистрирован)
	ranked := `SELECT *, rank() OVER (ORDER BY value DESC) AS place FROM (` +
		`SELECT id, username, value, rating, games FROM (` + query + `) AS t(id, username, value, rating, games)) s`

	rows, err := db.Query(r.Context(), `SELECT place, id, username, value, rating, games FROM (`+ranked+`) x ORDER BY place, id LIMIT 50`)
	if err != nil {
		serverError(w, err)
		return
	}
	type Row struct {
		Place    int    `json:"place"`
		Username string `json:"username"`
		Value    int64  `json:"value"`
		Rating   int    `json:"rating"`
		Rank     Rank   `json:"rank"`
		Games    int    `json:"games"`
		IsMe     bool   `json:"is_me"`
	}
	u := currentUser(r)
	list := []Row{}
	for rows.Next() {
		var row Row
		var id int64
		rows.Scan(&row.Place, &id, &row.Username, &row.Value, &row.Rating, &row.Games)
		row.Rank = rankFor(row.Rating)
		row.IsMe = u != nil && id == u.ID
		list = append(list, row)
	}
	rows.Close()

	out := map[string]any{"by": by, "top": list}
	if u != nil {
		var me Row
		var id int64
		err := db.QueryRow(r.Context(), `SELECT place, id, username, value, rating, games FROM (`+ranked+`) x WHERE id = $1`, u.ID).
			Scan(&me.Place, &id, &me.Username, &me.Value, &me.Rating, &me.Games)
		if err == nil {
			me.Rank, me.IsMe = rankFor(me.Rating), true
			out["me"] = me
		}
	}
	writeJSON(w, http.StatusOK, out)
}
