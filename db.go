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
	);

	CREATE TABLE IF NOT EXISTS user_reports (
		id                 BIGSERIAL PRIMARY KEY,
		reporter_id        BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		reported_user_id   BIGINT REFERENCES users(id) ON DELETE SET NULL,
		kind               TEXT NOT NULL CHECK (kind IN ('cheater','bug')),
		message            TEXT NOT NULL,
		status             TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','reviewed')),
		created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
		resolved_at        TIMESTAMPTZ
	);
	CREATE INDEX IF NOT EXISTS user_reports_open ON user_reports (created_at DESC) WHERE status = 'open';

	CREATE TABLE IF NOT EXISTS custom_questions (
		id          BIGSERIAL PRIMARY KEY,
		lang        TEXT NOT NULL CHECK (lang IN ('kk','ru','en')),
		section     TEXT NOT NULL CHECK (section IN ('ancient','medieval','modern')),
		level       INT NOT NULL CHECK (level BETWEEN 1 AND 4),
		question    TEXT NOT NULL,
		answer      TEXT NOT NULL,
		wrong1      TEXT NOT NULL,
		wrong2      TEXT NOT NULL,
		wrong3      TEXT NOT NULL,
		created_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
		created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
	);

	-- режим ЕНТ, дуэли и турниры (добавлены позже: ALTER для уже созданной базы)
	ALTER TABLE quizzes DROP CONSTRAINT IF EXISTS quizzes_mode_check;
	ALTER TABLE quizzes ADD CONSTRAINT quizzes_mode_check CHECK (mode IN ('practice','ranked','exam','duel','tournament'));
	ALTER TABLE quizzes ADD COLUMN IF NOT EXISTS ref TEXT;              -- id дуэли или день турнира
	ALTER TABLE quizzes ADD COLUMN IF NOT EXISTS lang TEXT NOT NULL DEFAULT 'ru';
	ALTER TABLE quizzes ADD COLUMN IF NOT EXISTS violations JSONB NOT NULL DEFAULT '{}'; -- нарушения по видам
	ALTER TABLE users ADD COLUMN IF NOT EXISTS duel_rating INT NOT NULL DEFAULT 1000;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS duel_games  INT NOT NULL DEFAULT 0;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS duel_wins   INT NOT NULL DEFAULT 0;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS tour_rating INT NOT NULL DEFAULT 1000;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS tour_games  INT NOT NULL DEFAULT 0;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS tour_wins   INT NOT NULL DEFAULT 0;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS ent_date    DATE;
	CREATE UNIQUE INDEX IF NOT EXISTS quizzes_one_exam ON quizzes (user_id) WHERE status = 'active' AND mode = 'exam';

	CREATE TABLE IF NOT EXISTS duels (
		id          TEXT PRIMARY KEY,
		status      TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting','active','finished','cancelled')),
		p1          BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		p2          BIGINT REFERENCES users(id) ON DELETE CASCADE,
		lang1       TEXT NOT NULL,
		q1          TEXT REFERENCES quizzes(id) ON DELETE SET NULL,
		q2          TEXT REFERENCES quizzes(id) ON DELETE SET NULL,
		winner      BIGINT,                      -- NULL при ничьей
		d1          INT,                         -- изменение рейтинга дуэлей
		d2          INT,
		seen_at     TIMESTAMPTZ NOT NULL DEFAULT now(), -- ожидающий ещё на странице поиска
		created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
		started_at  TIMESTAMPTZ,
		finished_at TIMESTAMPTZ
	);
	CREATE INDEX IF NOT EXISTS duels_waiting ON duels (created_at) WHERE status = 'waiting';
	CREATE UNIQUE INDEX IF NOT EXISTS duels_one_waiting ON duels (p1) WHERE status = 'waiting';

	CREATE TABLE IF NOT EXISTS tournaments (
		day      DATE PRIMARY KEY,
		bank_ids JSONB NOT NULL,
		settled  BOOLEAN NOT NULL DEFAULT false
	);
	CREATE TABLE IF NOT EXISTS tournament_entries (
		day      DATE NOT NULL REFERENCES tournaments(day) ON DELETE CASCADE,
		user_id  BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		quiz_id  TEXT REFERENCES quizzes(id) ON DELETE SET NULL,
		done     BOOLEAN NOT NULL DEFAULT false,
		correct  INT NOT NULL DEFAULT 0,
		score    INT NOT NULL DEFAULT 0,
		total_ms INT NOT NULL DEFAULT 0,
		place    INT,
		delta    INT,
		PRIMARY KEY (day, user_id)
	);`)
	return err
}
