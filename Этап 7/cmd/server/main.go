package main

import (
	"flag"
	"log"
	"net/http"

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

	// Файл базы создаётся в папке, из которой запущен сервер.
	db, err := database.Open("expenses.db")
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
	sessions := repository.NewSessionRepository(db)

	// Истёкшие сессии больше не нужны: убираем их при каждом старте.
	if err := sessions.DeleteExpired(); err != nil {
		return err
	}

	// Пути относительные: запускать нужно из корня проекта (go run ./cmd/server).
	app, err := handlers.New(expenses, categories, users, sessions, "web/templates")
	if err != nil {
		return err
	}

	addr := ":8080"
	log.Println("Сервер запущен на http://localhost" + addr)
	if *enableDebug {
		log.Println("Включён учебный маршрут /debug/panic")
	}
	return http.ListenAndServe(addr, app.Routes("web/static", *enableDebug))
}
