// Сервер хакатона по истории Казахстана.
//
// Что где лежит:
//   - main.go         — запуск, загрузка данных, маршруты;
//   - db.go           — таблицы PostgreSQL;
//   - auth.go         — аккаунты, сессии, роли, ограничение частоты запросов;
//   - questions.go    — генерация вопросов из data/*.json;
//   - quiz.go         — квизы (тренировка и ранговый режим), начисление очков, античит;
//   - rating.go       — рейтинг и ранги;
//   - achievements.go — достижения;
//   - leaderboard.go  — таблицы лидеров;
//   - admin.go        — скрытая админ-панель;
//   - practice.go     — старые мини-игры стартера (без очков).
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const defaultDBURL = "postgres://postgres:postgres@localhost:5432/history"

var db *pgxpool.Pool

func main() {
	fetchDataIfMissing("data")
	loadData("data")
	loadBank()

	dbURL := envOr("DATABASE_URL", defaultDBURL)
	ctx := context.Background()
	var err error
	db, err = pgxpool.New(ctx, dbURL)
	if err != nil {
		log.Fatal("не получилось открыть базу: ", err)
	}
	if err = db.Ping(ctx); err != nil {
		log.Fatal("база не отвечает. Проверь, что PostgreSQL запущен и база history создана (CREATE DATABASE history;): ", err)
	}
	if err = createTables(ctx); err != nil {
		log.Fatal("не получилось создать таблицы: ", err)
	}
	if err = loadCustomBank(ctx); err != nil {
		log.Fatal("не получилось загрузить вопросы из базы: ", err)
	}
	if err = seedAdmin(ctx); err != nil {
		log.Fatal("не получилось создать админа: ", err)
	}

	adminPath := os.Getenv("ADMIN_PATH")
	if adminPath == "" {
		b := make([]byte, 6)
		rand.Read(b)
		adminPath = "/panel-" + hex.EncodeToString(b)
		log.Println("ADMIN_PATH не задан, адрес админки на этот запуск:", adminPath)
	}
	if !strings.HasPrefix(adminPath, "/") {
		adminPath = "/" + adminPath
	}

	go cleanupLoop()

	log.Fatal(http.ListenAndServe(":"+envOr("PORT", "8080"), routes(adminPath)))
}

func routes(adminPath string) http.Handler {
	mux := http.NewServeMux()

	// аккаунты
	mux.HandleFunc("POST /api/auth/register", rateLimited(authLimiter, register))
	mux.HandleFunc("POST /api/auth/login", rateLimited(authLimiter, login))
	mux.HandleFunc("POST /api/auth/logout", logout)
	mux.HandleFunc("GET /api/me", requireUser(me))
	mux.HandleFunc("GET /api/me/stats", requireUser(myStats))
	mux.HandleFunc("POST /api/reports", requireUser(createUserReport))

	// учебные материалы
	mux.HandleFunc("GET /api/eras", erasList)
	mux.HandleFunc("GET /api/eras/{id}", eraDetail)
	mux.HandleFunc("GET /api/map/events", mapEvents)
	mux.HandleFunc("GET /api/bank", bankStats)

	// квизы
	mux.HandleFunc("POST /api/quiz/start", requireUser(rateLimited(quizLimiter, quizStart)))
	mux.HandleFunc("GET /api/quiz/{id}/question", requireUser(quizQuestion))
	mux.HandleFunc("POST /api/quiz/{id}/answer", requireUser(rateLimited(quizLimiter, quizAnswer)))
	mux.HandleFunc("POST /api/quiz/{id}/focus-lost", requireUser(quizFocusLost))
	mux.HandleFunc("GET /api/quiz/{id}/result", requireUser(quizResultHandler))
	mux.HandleFunc("GET /api/quiz/history", requireUser(quizHistory))
	mux.HandleFunc("POST /api/me/ent-date", requireUser(setEntDate))

	// дуэли и турнир дня
	mux.HandleFunc("POST /api/duel/find", requireUser(rateLimited(quizLimiter, duelFind)))
	mux.HandleFunc("GET /api/duel/{id}", requireUser(duelState))
	mux.HandleFunc("POST /api/duel/{id}/cancel", requireUser(duelCancel))
	mux.HandleFunc("GET /api/tournament", requireUser(tournamentState))
	mux.HandleFunc("POST /api/tournament/play", requireUser(rateLimited(quizLimiter, tournamentPlay)))

	// рейтинг, достижения, лидеры
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /api/ranks", ranksList)
	mux.HandleFunc("GET /api/achievements", optionalUser(achievementsList))
	mux.HandleFunc("GET /api/leaderboard", optionalUser(leaderboard))

	// тренировка стартера (без очков)
	mux.HandleFunc("GET /api/order/question", orderQuestion)
	mux.HandleFunc("POST /api/order/answer", orderAnswer)
	mux.HandleFunc("GET /api/map/question", mapQuestion)
	mux.HandleFunc("POST /api/map/answer", mapAnswer)

	// скрытая админка: страница по секретному адресу, API отвечает 404 всем, кроме админов
	mux.HandleFunc("GET "+adminPath, serveAdminPage)
	mux.HandleFunc("GET /api/admin/stats", requireAdmin(adminStats))
	mux.HandleFunc("GET /api/admin/users", requireAdmin(adminUsers))
	mux.HandleFunc("POST /api/admin/users/{id}/ban", requireAdmin(adminBan))
	mux.HandleFunc("POST /api/admin/users/{id}/role", requireAdmin(adminRole))
	mux.HandleFunc("POST /api/admin/users/{id}/reset-rating", requireAdmin(adminResetRating))
	mux.HandleFunc("POST /api/admin/users/{id}/kick", requireAdmin(adminKick))
	mux.HandleFunc("POST /api/admin/users/{id}/rating", requireAdmin(adminAdjustRating))
	mux.HandleFunc("POST /api/admin/users/{id}/points", requireAdmin(adminAdjustPoints))
	mux.HandleFunc("GET /api/admin/flags", requireAdmin(adminFlags))
	mux.HandleFunc("POST /api/admin/flags/{id}/resolve", requireAdmin(adminResolveFlag))
	mux.HandleFunc("GET /api/admin/reports", requireAdmin(adminReports))
	mux.HandleFunc("POST /api/admin/reports/{id}/resolve", requireAdmin(adminResolveReport))
	mux.HandleFunc("GET /api/admin/questions", requireAdmin(adminQuestions))
	mux.HandleFunc("POST /api/admin/questions", requireAdmin(adminAddQuestions))
	mux.HandleFunc("DELETE /api/admin/questions/{id}", requireAdmin(adminDeleteQuestion))
	mux.HandleFunc("GET /api/admin/quizzes", requireAdmin(adminQuizzes))
	mux.HandleFunc("GET /api/admin/log", requireAdmin(adminLog))

	mux.Handle("/", http.FileServer(http.Dir("web")))
	return securityHeaders(csrfGuard(mux))
}

// cleanupLoop раз в минуту закрывает брошенные квизы и удаляет старые сессии.
func cleanupLoop() {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := abandonStaleQuizzes(ctx); err != nil {
			log.Println("уборка квизов:", err)
		}
		if err := settleTournaments(ctx); err != nil {
			log.Println("итоги турниров:", err)
		}
		db.Exec(ctx, `UPDATE duels SET status = 'cancelled', finished_at = now() WHERE status = 'waiting' AND seen_at < now() - interval '1 minute'`)
		db.Exec(ctx, `DELETE FROM sessions WHERE expires_at < now()`)
		cancel()
		time.Sleep(time.Minute)
	}
}

// ---------- помощники ----------

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// apiError — ошибка в JSON: {"error": "..."}; фронту проще показать её пользователю.
func apiError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func serverError(w http.ResponseWriter, err error) {
	log.Println("ошибка сервера:", err)
	apiError(w, http.StatusInternalServerError, "ошибка сервера")
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		apiError(w, http.StatusBadRequest, "в теле запроса должен быть JSON")
		return false
	}
	return true
}

const siteCSP = "default-src 'self'; " +
	"script-src 'self' https://unpkg.com https://cdn.jsdelivr.net 'wasm-unsafe-eval'; " +
	"style-src 'self' 'unsafe-inline' https://unpkg.com https://fonts.googleapis.com; " +
	"font-src 'self' https://fonts.gstatic.com; " +
	"img-src 'self' data: blob: https://tile.openstreetmap.org https://server.arcgisonline.com https://unpkg.com https://images.unsplash.com; " +
	"connect-src 'self' https://cdn.jsdelivr.net https://storage.googleapis.com; " +
	"media-src 'self' blob:; worker-src 'self' blob:; " +
	"frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'"

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin") // OSM требует Referer у плиток карты, иначе 403
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		// камера только для самого сайта (режим ЕНТ), микрофон и геолокация не нужны
		h.Set("Permissions-Policy", "camera=(self), microphone=(), geolocation=(), payment=(), usb=()")
		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		// CSP: скрипты только свои и с двух CDN (Leaflet, распознавание лица). Даже если
		// в данные просочится HTML, встроенный <script> или onclick не выполнится.
		if r.URL.Path == "/map.html" || r.URL.Path == "/order.html" {
			// старые страницы стартера со встроенными скриптами
			h.Set("Content-Security-Policy", strings.Replace(siteCSP, "'wasm-unsafe-eval'", "'unsafe-inline'", 1))
		} else {
			h.Set("Content-Security-Policy", siteCSP)
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		} else {
			// после выкладки браузер сразу берёт новые jady.js/css (304, если не менялись)
			h.Set("Cache-Control", "no-cache")
		}
		next.ServeHTTP(w, r)
	})
}

// csrfGuard: изменяющие запросы принимаются только с JSON. Обычная HTML-форма
// с чужого сайта не может выставить Content-Type: application/json без CORS,
// поэтому чужая страница не сделает действие от имени вошедшего игрока.
func csrfGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && strings.HasPrefix(r.URL.Path, "/api/") {
			if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				apiError(w, http.StatusUnsupportedMediaType, "нужен Content-Type: application/json")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func envInt(key string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(key)); err == nil && n > 0 {
		return n
	}
	return def
}
