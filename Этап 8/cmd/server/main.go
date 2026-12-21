package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"prosto-prosto/internal/config"
	"prosto-prosto/internal/database"
	"prosto-prosto/internal/handlers"
	"prosto-prosto/internal/repository"
	"prosto-prosto/migrations"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run вынесен отдельно, чтобы defer db.Close() успевал отработать
// (log.Fatal завершает программу сразу и defer не выполняет).
func run() error {
	// Флаг -debug включает учебный маршрут /debug/panic для проверки recover.
	enableDebug := flag.Bool("debug", false, "включить учебный маршрут /debug/panic")
	flag.Parse()

	// Порт, путь к базе и секрет берутся из файла .env или переменных окружения.
	// Файл ищется в папке, из которой запущен сервер (корень проекта).
	cfg, err := config.Load(".env")
	if err != nil {
		return err
	}

	// Если база лежит в подпапке (например, data/expenses.db), создаём её при первом запуске.
	if dir := filepath.Dir(cfg.DBPath); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}

	db, err := database.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer db.Close()

	if err := database.Migrate(db, migrations.FS); err != nil {
		return err
	}

	expenses := repository.NewExpenseRepository(db)
	categories := repository.NewCategoryRepository(db)
	users := repository.NewUserRepository(db)
	sessions := repository.NewSessionRepository(db, cfg.SessionSecret)

	// Истёкшие сессии больше не нужны: убираем их при каждом старте.
	if err := sessions.DeleteExpired(); err != nil {
		return err
	}

	// Пути относительные: запускать нужно из корня проекта (go run ./cmd/server).
	app, err := handlers.New(expenses, categories, users, sessions, "web/templates", cfg.CookieSecure)
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           app.Routes("web/static", *enableDebug),
		ReadHeaderTimeout: 10 * time.Second, // защита от "медленных" клиентов
	}

	log.Printf("Сервер запущен на http://localhost:%s (база: %s)", cfg.Port, cfg.DBPath)
	if *enableDebug {
		log.Println("Включён учебный маршрут /debug/panic")
	}
	return srv.ListenAndServe()
}
