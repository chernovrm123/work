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
	// foreign_keys(1) — SQLite по умолчанию НЕ проверяет внешние ключи, включаем.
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

// Migrate применяет .sql-файлы из fsys по порядку имён (001_..., 002_...).
// Имена применённых миграций хранятся в таблице schema_migrations,
// поэтому каждая миграция выполняется ровно один раз.
// Это необходимо, например, для ALTER TABLE ... ADD COLUMN: повторно он падает с ошибкой.
func Migrate(db *sql.DB, fsys fs.FS) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version    TEXT PRIMARY KEY,
		applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`)
	if err != nil {
		return fmt.Errorf("таблица schema_migrations: %w", err)
	}

	entries, err := fs.ReadDir(fsys, ".") // ReadDir возвращает файлы, отсортированные по имени
	if err != nil {
		return fmt.Errorf("чтение миграций: %w", err)
	}

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}

		var applied int
		if err := db.QueryRow(
			`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, name,
		).Scan(&applied); err != nil {
			return fmt.Errorf("проверка миграции %s: %w", name, err)
		}
		if applied > 0 {
			continue
		}

		script, err := fs.ReadFile(fsys, name)
		if err != nil {
			return fmt.Errorf("чтение %s: %w", name, err)
		}

		// Миграция и запись о ней — в одной транзакции: либо всё, либо ничего.
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("начало транзакции для %s: %w", name, err)
		}
		if _, err := tx.Exec(string(script)); err != nil {
			tx.Rollback()
			return fmt.Errorf("миграция %s: %w", name, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (version) VALUES (?)`, name); err != nil {
			tx.Rollback()
			return fmt.Errorf("запись о миграции %s: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("коммит миграции %s: %w", name, err)
		}
	}
	return nil
}
