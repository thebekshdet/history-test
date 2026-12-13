package main

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// Achievement — описание достижения. Условия проверяются на сервере после каждого квиза.
type Achievement struct {
	Code        string     `json:"code"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Icon        string     `json:"icon"`
	UnlockedAt  *time.Time `json:"unlocked_at,omitempty"`
}

// stats — то, по чему проверяются условия.
type achStats struct {
	quiz                           *quizRow
	res                            *quizResult
	games, rankedGames, rankedWins int
	rating                         int
	points                         int64
}

type achDef struct {
	Achievement
	check func(s achStats) bool
}

var achievementDefs = []achDef{
	{Achievement{Code: "first_quiz", Title: "Первый шаг", Description: "Закончи первый квиз", Icon: "🐎"},
		func(s achStats) bool { return s.games >= 1 }},
	{Achievement{Code: "perfect", Title: "Безупречно", Description: "Ответь верно на все вопросы квиза", Icon: "🌟"},
		func(s achStats) bool {
			return s.res.Status == "finished" && s.res.Correct == s.res.Total && !s.res.Flagged
		}},
	{Achievement{Code: "streak_5", Title: "Серия", Description: "5 верных ответов подряд", Icon: "🔥"},
		func(s achStats) bool { return s.quiz.MaxStreak >= 5 }},
	{Achievement{Code: "sniper", Title: "Снайпер", Description: "Укажи место события на карте точнее 50 км", Icon: "🎯"},
		func(s achStats) bool { return s.quiz.BestMapKm != nil && *s.quiz.BestMapKm <= 50 }},
	{Achievement{Code: "games_10", Title: "Ученик", Description: "Сыграй 10 квизов", Icon: "📜"},
		func(s achStats) bool { return s.games >= 10 }},
	{Achievement{Code: "games_50", Title: "Летописец", Description: "Сыграй 50 квизов", Icon: "📚"},
		func(s achStats) bool { return s.games >= 50 }},
	{Achievement{Code: "ranked_first", Title: "На арене", Description: "Сыграй первый ранговый матч", Icon: "🏹"},
		func(s achStats) bool { return s.rankedGames >= 1 }},
	{Achievement{Code: "ranked_win_5", Title: "Пять побед", Description: "Выиграй 5 ранговых матчей", Icon: "🛡️"},
		func(s achStats) bool { return s.rankedWins >= 5 }},
	{Achievement{Code: "rank_gold", Title: "Золото", Description: "Достигни ранга «Золото» (1300)", Icon: "🥇"},
		func(s achStats) bool { return s.rating >= 1300 }},
	{Achievement{Code: "rank_batyr", Title: "Батыр", Description: "Достигни ранга «Батыр» (1900)", Icon: "⚔️"},
		func(s achStats) bool { return s.rating >= 1900 }},
	{Achievement{Code: "rank_khan", Title: "Хан", Description: "Достигни ранга «Хан» (2100)", Icon: "👑"},
		func(s achStats) bool { return s.rating >= 2100 }},
	{Achievement{Code: "points_10k", Title: "Сокровищница", Description: "Набери 10 000 очков", Icon: "💰"},
		func(s achStats) bool { return s.points >= 10_000 }},
}

// checkAchievements выдаёт новые достижения после квиза и возвращает их список.
func checkAchievements(ctx context.Context, tx pgx.Tx, userID int64, q *quizRow, res *quizResult) ([]Achievement, error) {
	s := achStats{quiz: q, res: res}
	if err := tx.QueryRow(ctx, `SELECT games, ranked_games, ranked_wins, rating, points FROM users WHERE id = $1`, userID).
		Scan(&s.games, &s.rankedGames, &s.rankedWins, &s.rating, &s.points); err != nil {
		return nil, err
	}
	out := []Achievement{}
	for _, d := range achievementDefs {
		if !d.check(s) {
			continue
		}
		tag, err := tx.Exec(ctx, `INSERT INTO user_achievements (user_id, code) VALUES ($1, $2) ON CONFLICT DO NOTHING`, userID, d.Code)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 1 { // только что открыто
			out = append(out, d.Achievement)
		}
	}
	return out, nil
}

func unlockedAchievements(ctx context.Context, userID int64) ([]Achievement, error) {
	rows, err := db.Query(ctx, `SELECT code, unlocked_at FROM user_achievements WHERE user_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	got := map[string]time.Time{}
	for rows.Next() {
		var c string
		var t time.Time
		rows.Scan(&c, &t)
		got[c] = t
	}
	out := []Achievement{}
	for _, d := range achievementDefs {
		if t, ok := got[d.Code]; ok {
			a := d.Achievement
			a.UnlockedAt = &t
			out = append(out, a)
		}
	}
	return out, nil
}

// GET /api/achievements — все достижения; если вошёл, у открытых есть unlocked_at.
// Также процент игроков, открывших каждое.
func achievementsList(w http.ResponseWriter, r *http.Request) {
	have := map[string]*time.Time{}
	if u := currentUser(r); u != nil {
		list, err := unlockedAchievements(r.Context(), u.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		for _, a := range list {
			have[a.Code] = a.UnlockedAt
		}
	}
	share := map[string]float64{}
	rows, err := db.Query(r.Context(), `
		SELECT code, count(*)::float / GREATEST((SELECT count(*) FROM users WHERE games > 0), 1)
		FROM user_achievements GROUP BY code`)
	if err != nil {
		serverError(w, err)
		return
	}
	for rows.Next() {
		var c string
		var f float64
		rows.Scan(&c, &f)
		share[c] = f
	}
	rows.Close()

	out := []map[string]any{}
	for _, d := range achievementDefs {
		out = append(out, map[string]any{
			"code": d.Code, "title": d.Title, "description": d.Description, "icon": d.Icon,
			"unlocked_at": have[d.Code], "unlocked": have[d.Code] != nil,
			"players_percent": int(share[d.Code]*100 + 0.5),
		})
	}
	writeJSON(w, http.StatusOK, out)
}
