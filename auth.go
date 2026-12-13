package main

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	sessionCookie = "sid"
	sessionTTL    = 30 * 24 * time.Hour
	pbkdf2Iter    = 210_000
)

// User — вошедший пользователь, его кладём в контекст запроса.
type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
	Rating   int    `json:"rating"`
	Points   int64  `json:"points"`
	Banned   bool   `json:"banned"`
}

type ctxKey struct{}

func currentUser(r *http.Request) *User {
	u, _ := r.Context().Value(ctxKey{}).(*User)
	return u
}

// ---------- пароли ----------

func hashPassword(pw string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, pw, salt, pbkdf2Iter, 32)
	if err != nil {
		return "", err
	}
	enc := base64.RawStdEncoding
	return fmt.Sprintf("pbkdf2$%d$%s$%s", pbkdf2Iter, enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

func checkPassword(stored, pw string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2" {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil {
		return false
	}
	enc := base64.RawStdEncoding
	salt, err1 := enc.DecodeString(parts[2])
	want, err2 := enc.DecodeString(parts[3])
	if err1 != nil || err2 != nil {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, pw, salt, iter, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash нужен, чтобы вход с несуществующим логином длился столько же,
// сколько с существующим: по времени ответа нельзя узнать, есть ли аккаунт.
var dummyHash, _ = hashPassword("dummy-password-for-timing")

var usernameRe = regexp.MustCompile(`^[\p{L}\p{N}_.-]{3,24}$`)

func validateCredentials(username, password string) string {
	if !usernameRe.MatchString(username) {
		return "логин: 3–24 символа, буквы, цифры, _ . -"
	}
	if n := len([]rune(password)); n < 8 || n > 72 {
		return "пароль: от 8 до 72 символов"
	}
	return ""
}

// ---------- сессии ----------

func newSession(ctx context.Context, userID int64) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	h := sha256.Sum256([]byte(token)) // в базе только хеш: утечка базы не даёт войти
	_, err := db.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`,
		h[:], userID, time.Now().Add(sessionTTL))
	return token, err
}

func tokenFrom(r *http.Request) string {
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
		return strings.TrimPrefix(a, "Bearer ")
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		return c.Value
	}
	return ""
}

func userFromRequest(r *http.Request) (*User, error) {
	token := tokenFrom(r)
	if token == "" {
		return nil, nil
	}
	h := sha256.Sum256([]byte(token))
	u := &User{}
	err := db.QueryRow(r.Context(), `
		SELECT u.id, u.username, u.role, u.rating, u.points, u.banned
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > now()`, h[:]).
		Scan(&u.ID, &u.Username, &u.Role, &u.Rating, &u.Points, &u.Banned)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return u, err
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true, // JS страницы не читает токен: XSS не украдёт сессию
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		SameSite: http.SameSiteLaxMode,
	})
}

// ---------- middleware ----------

func requireUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := userFromRequest(r)
		if err != nil {
			serverError(w, err)
			return
		}
		if u == nil {
			apiError(w, http.StatusUnauthorized, "нужно войти")
			return
		}
		if u.Banned {
			apiError(w, http.StatusForbidden, "аккаунт заблокирован")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	}
}

func optionalUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if u, err := userFromRequest(r); err == nil && u != nil && !u.Banned {
			r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, u))
		}
		next(w, r)
	}
}

// requireAdmin отвечает 404 всем, кто не админ: снаружи не видно, что админка есть.
func requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := userFromRequest(r)
		if err != nil || u == nil || u.Banned || u.Role != "admin" {
			http.NotFound(w, r)
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	}
}

// ---------- ограничение частоты запросов ----------

// limiter — простое «скользящее окно»: не больше max запросов за window с одного ключа.
type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string][]time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, hits: map[string][]time.Time{}}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	h := l.hits[key]
	i := 0
	for i < len(h) && now.Sub(h[i]) > l.window {
		i++
	}
	h = h[i:]
	if len(h) >= l.max {
		l.hits[key] = h
		return false
	}
	l.hits[key] = append(h, now)
	if len(l.hits) > 50_000 { // защита памяти от потока разных IP
		l.hits = map[string][]time.Time{}
	}
	return true
}

var (
	authLimiter = newLimiter(envInt("AUTH_RATE_PER_MIN", 10), time.Minute) // вход и регистрация: 10 в минуту с IP
	quizLimiter = newLimiter(90, time.Minute)                              // старт и ответы: 90 в минуту
)

func clientIP(r *http.Request) string {
	// за туннелем cloudflared настоящий IP приходит в этом заголовке
	if ip := r.Header.Get("CF-Connecting-IP"); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func rateLimited(l *limiter, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := clientIP(r)
		if u := currentUser(r); u != nil {
			key = "u" + strconv.FormatInt(u.ID, 10)
		}
		if !l.allow(key) {
			w.Header().Set("Retry-After", "60")
			apiError(w, http.StatusTooManyRequests, "слишком много запросов, подожди минуту")
			return
		}
		next(w, r)
	}
}

// ---------- обработчики ----------

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// POST /api/auth/register {username, password}
func register(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !readJSON(w, r, &in) {
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	if msg := validateCredentials(in.Username, in.Password); msg != "" {
		apiError(w, http.StatusBadRequest, msg)
		return
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		serverError(w, err)
		return
	}
	var id int64
	err = db.QueryRow(r.Context(),
		`INSERT INTO users (username, pass_hash) VALUES ($1, $2)
		 ON CONFLICT DO NOTHING RETURNING id`, in.Username, hash).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		apiError(w, http.StatusConflict, "такой логин уже занят")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	loginAs(w, r, id)
}

// Защита от подбора пароля к конкретному аккаунту (даже с разных IP):
// после loginFailLimit неверных попыток вход в этот аккаунт закрыт на loginLockFor.
const (
	loginFailLimit = 8
	loginLockFor   = 15 * time.Minute
)

var loginFails = struct {
	sync.Mutex
	m map[string][]time.Time
}{m: map[string][]time.Time{}}

func loginLocked(name string) bool {
	loginFails.Lock()
	defer loginFails.Unlock()
	recent := loginFails.m[name][:0]
	for _, t := range loginFails.m[name] {
		if time.Since(t) < loginLockFor {
			recent = append(recent, t)
		}
	}
	if len(recent) == 0 {
		delete(loginFails.m, name)
	} else {
		loginFails.m[name] = recent
	}
	return len(recent) >= loginFailLimit
}

func loginFailed(name string) {
	loginFails.Lock()
	defer loginFails.Unlock()
	if len(loginFails.m) > 100000 { // память под контролем при атаке на много логинов
		loginFails.m = map[string][]time.Time{}
	}
	loginFails.m[name] = append(loginFails.m[name], time.Now())
}

// POST /api/auth/login {username, password}
func login(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !readJSON(w, r, &in) {
		return
	}
	key := strings.ToLower(strings.TrimSpace(in.Username))
	if loginLocked(key) {
		apiError(w, http.StatusTooManyRequests, "слишком много неверных попыток, вход в этот аккаунт закрыт на 15 минут")
		return
	}
	var id int64
	var hash string
	var banned bool
	err := db.QueryRow(r.Context(),
		`SELECT id, pass_hash, banned FROM users WHERE lower(username) = lower($1)`,
		strings.TrimSpace(in.Username)).Scan(&id, &hash, &banned)
	if errors.Is(err, pgx.ErrNoRows) {
		checkPassword(dummyHash, in.Password)
		loginFailed(key)
		apiError(w, http.StatusUnauthorized, "неверный логин или пароль")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if !checkPassword(hash, in.Password) {
		loginFailed(key)
		apiError(w, http.StatusUnauthorized, "неверный логин или пароль")
		return
	}
	if banned {
		apiError(w, http.StatusForbidden, "аккаунт заблокирован")
		return
	}
	loginAs(w, r, id)
}

func loginAs(w http.ResponseWriter, r *http.Request, id int64) {
	token, err := newSession(r.Context(), id)
	if err != nil {
		serverError(w, err)
		return
	}
	setSessionCookie(w, r, token, int(sessionTTL.Seconds()))
	u := &User{}
	db.QueryRow(r.Context(), `SELECT id, username, role, rating, points, banned FROM users WHERE id = $1`, id).
		Scan(&u.ID, &u.Username, &u.Role, &u.Rating, &u.Points, &u.Banned)
	// токен в ответе — для мобильного клиента или curl (Authorization: Bearer);
	// браузеру хватает cookie.
	writeJSON(w, http.StatusOK, map[string]any{"user": profile(u), "token": token})
}

// POST /api/auth/logout
func logout(w http.ResponseWriter, r *http.Request) {
	if t := tokenFrom(r); t != "" {
		h := sha256.Sum256([]byte(t))
		db.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash = $1`, h[:])
	}
	setSessionCookie(w, r, "", -1)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// GET /api/me — профиль, ранг, статистика, достижения
func me(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var games, rg, rw, best, dr, dg, dw, tr, tg, tw int
	var created time.Time
	var entDate *string
	db.QueryRow(r.Context(), `SELECT games, ranked_games, ranked_wins, best_streak, created_at,
		duel_rating, duel_games, duel_wins, tour_rating, tour_games, tour_wins, ent_date::text FROM users WHERE id = $1`, u.ID).
		Scan(&games, &rg, &rw, &best, &created, &dr, &dg, &dw, &tr, &tg, &tw, &entDate)
	unlocked, err := unlockedAchievements(r.Context(), u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	p := profile(u)
	p["stats"] = map[string]int{"games": games, "ranked_games": rg, "ranked_wins": rw, "best_streak": best}
	p["achievements"] = unlocked
	p["created_at"] = created
	p["ent_date"] = entDate
	p["duel"] = map[string]any{"rating": dr, "rank": rankFor(dr), "games": dg, "wins": dw}
	p["tournament"] = map[string]any{"rating": tr, "rank": rankFor(tr), "games": tg, "wins": tw}
	writeJSON(w, http.StatusOK, p)
}

func profile(u *User) map[string]any {
	return map[string]any{
		"id": u.ID, "username": u.Username, "role": u.Role,
		"rating": u.Rating, "rank": rankFor(u.Rating), "points": u.Points,
	}
}

// seedAdmin создаёт или повышает админа из переменных ADMIN_USER и ADMIN_PASSWORD.
// Пароль админа не хранится в коде.
func seedAdmin(ctx context.Context) error {
	// ADMIN_USERS=Bek,other — повысить уже зарегистрированные аккаунты, пароль не нужен.
	for _, n := range strings.Split(os.Getenv("ADMIN_USERS"), ",") {
		if n = strings.TrimSpace(n); n == "" {
			continue
		}
		tag, err := db.Exec(ctx, `UPDATE users SET role = 'admin' WHERE lower(username) = lower($1)`, n)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 {
			log.Println("админ из ADMIN_USERS:", n)
		} else {
			log.Println("ADMIN_USERS: аккаунта нет, сначала зарегистрируйся:", n)
		}
	}
	name, pw := os.Getenv("ADMIN_USER"), os.Getenv("ADMIN_PASSWORD")
	if name == "" || pw == "" {
		log.Println("ADMIN_USER/ADMIN_PASSWORD не заданы: новый админ не создаётся")
		return nil
	}
	if msg := validateCredentials(name, pw); msg != "" {
		return errors.New("ADMIN_USER/ADMIN_PASSWORD: " + msg)
	}
	hash, err := hashPassword(pw)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `
		INSERT INTO users (username, pass_hash, role) VALUES ($1, $2, 'admin')
		ON CONFLICT (lower(username)) DO UPDATE SET role = 'admin', pass_hash = EXCLUDED.pass_hash`, name, hash)
	if err == nil {
		log.Println("админ готов:", name)
	}
	return err
}
