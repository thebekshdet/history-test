package main

import "context"

// createTables создаёт таблицы, если их ещё нет. Запускается при каждом старте.
func createTables(ctx context.Context) error {
	_, err := db.Exec(ctx, `
	CREATE TABLE IF NOT EXISTS users (
		id           BIGSERIAL PRIMARY KEY,
		username     TEXT NOT NULL,
		pass_hash    TEXT NOT NULL,
		role         TEXT NOT NULL DEFAULT 'player' CHECK (role IN ('player','admin')),
		rating       INT  NOT NULL DEFAULT 1000 CHECK (rating >= 0),
		points       BIGINT NOT NULL DEFAULT 0 CHECK (points >= 0),
		games        INT  NOT NULL DEFAULT 0,
		ranked_games INT  NOT NULL DEFAULT 0,
		ranked_wins  INT  NOT NULL DEFAULT 0,
		best_streak  INT  NOT NULL DEFAULT 0,
		banned       BOOLEAN NOT NULL DEFAULT false,
		created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE UNIQUE INDEX IF NOT EXISTS users_username_lower ON users (lower(username));

	CREATE TABLE IF NOT EXISTS sessions (
		token_hash BYTEA PRIMARY KEY,
		user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		expires_at TIMESTAMPTZ NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);

	CREATE TABLE IF NOT EXISTS quizzes (
		id            TEXT PRIMARY KEY,
		user_id       BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		mode          TEXT NOT NULL CHECK (mode IN ('practice','ranked')),
		status        TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','finished','abandoned')),
		questions     JSONB NOT NULL,          -- с правильными ответами, клиенту не уходит
		current       INT NOT NULL DEFAULT 0,   -- номер вопроса, на который ждём ответ
		sent_at       TIMESTAMPTZ,              -- когда текущий вопрос впервые показан
		correct       INT NOT NULL DEFAULT 0,
		score         INT NOT NULL DEFAULT 0,
		streak        INT NOT NULL DEFAULT 0,
		max_streak    INT NOT NULL DEFAULT 0,
		focus_lost    INT NOT NULL DEFAULT 0,
		best_map_km   INT,
		rating_before INT,
		rating_after  INT,
		flagged       BOOLEAN NOT NULL DEFAULT false,
		withheld      INT NOT NULL DEFAULT 0,    -- рост рейтинга, замороженный до проверки админом
		started_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
		finished_at   TIMESTAMPTZ
	);
	CREATE INDEX IF NOT EXISTS quizzes_user ON quizzes (user_id, started_at DESC);
	CREATE INDEX IF NOT EXISTS quizzes_finished ON quizzes (finished_at) WHERE status <> 'active';
	-- у игрока не больше одного активного рангового матча
	CREATE UNIQUE INDEX IF NOT EXISTS quizzes_one_ranked ON quizzes (user_id) WHERE status = 'active' AND mode = 'ranked';

	CREATE TABLE IF NOT EXISTS quiz_answers (
		quiz_id    TEXT NOT NULL REFERENCES quizzes(id) ON DELETE CASCADE,
		idx        INT NOT NULL,
		answer     TEXT NOT NULL,
		correct    BOOLEAN NOT NULL,
		points     INT NOT NULL,
		ms         INT NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		PRIMARY KEY (quiz_id, idx)
	);

	CREATE TABLE IF NOT EXISTS user_achievements (
		user_id     BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		code        TEXT NOT NULL,
		unlocked_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		PRIMARY KEY (user_id, code)
	);

	CREATE TABLE IF NOT EXISTS cheat_flags (
		id         BIGSERIAL PRIMARY KEY,
		user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		quiz_id    TEXT REFERENCES quizzes(id) ON DELETE CASCADE,
		reason     TEXT NOT NULL,
		resolved   TEXT,                        -- NULL пока не разобран; dismiss / revert / ban
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);

	CREATE TABLE IF NOT EXISTS admin_log (
		id         BIGSERIAL PRIMARY KEY,
		admin_id   BIGINT NOT NULL,
		action     TEXT NOT NULL,
		target     TEXT NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);`)
	return err
}
