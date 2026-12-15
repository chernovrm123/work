package database

import (
	"database/sql"
	"fmt"
	"io/fs"
	"strings"

	// Анонимный импорт: драйвер регистрирует себя под именем "sqlite".
	// modernc.org/sqlite написан на чистом Go, компилятор C не нужен.
	_ "modernc.org/sqlite"
)

// Open открывает (или создаёт) файл базы данных SQLite.
func Open(path string) (*sql.DB, error) {
	// DSN: путь к файлу и параметры подключения.
	// busy_timeout — ждать до 5 секунд, если база занята, вместо мгновенной ошибки.
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("открытие базы: %w", err)
	}

	// SQLite пишет в файл одним писателем; одно соединение избавляет
	// от ошибок "database is locked" в учебном проекте.
	db.SetMaxOpenConns(1)

	// sql.Open соединение не проверяет — делаем это явно.
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("подключение к базе: %w", err)
	}
	return db, nil
}

// Migrate выполняет все .sql-файлы из fsys по порядку имён (001_..., 002_...).
// Для этапа этого достаточно: файлы написаны идемпотентно (CREATE TABLE IF NOT EXISTS).
// В больших проектах версии применённых миграций хранят в отдельной таблице.
func Migrate(db *sql.DB, fsys fs.FS) error {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return fmt.Errorf("чтение миграций: %w", err)
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		script, err := fs.ReadFile(fsys, entry.Name())
		if err != nil {
			return fmt.Errorf("чтение %s: %w", entry.Name(), err)
		}
		if _, err := db.Exec(string(script)); err != nil {
			return fmt.Errorf("миграция %s: %w", entry.Name(), err)
		}
	}
	return nil
}
