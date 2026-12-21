// Package config читает настройки приложения из переменных окружения.
// Если в рабочей папке есть файл .env, его строки КЛЮЧ=значение подгружаются как переменные
// окружения. Уже заданные в системе переменные важнее файла.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
)

// minSecretLen — минимальная длина секретного ключа для сессий.
const minSecretLen = 32

// Config — все параметры запуска. В коде нет значений по умолчанию:
// порт, путь к базе и секрет должны прийти снаружи (из .env или окружения).
type Config struct {
	Port          string // PORT, например 8080
	DBPath        string // DB_PATH, например expenses.db
	SessionSecret string // SESSION_SECRET, не короче 32 символов
	CookieSecure  bool   // COOKIE_SECURE=true при работе по HTTPS
}

// Load подгружает файл envFile (если он есть) и собирает настройки.
func Load(envFile string) (Config, error) {
	if err := loadDotEnv(envFile); err != nil {
		return Config{}, err
	}

	cfg := Config{
		Port:          strings.TrimSpace(os.Getenv("PORT")),
		DBPath:        strings.TrimSpace(os.Getenv("DB_PATH")),
		SessionSecret: strings.TrimSpace(os.Getenv("SESSION_SECRET")),
	}

	var problems []string

	if cfg.Port == "" {
		problems = append(problems, "не задана переменная PORT")
	} else if n, err := strconv.Atoi(cfg.Port); err != nil || n < 1 || n > 65535 {
		problems = append(problems, "PORT должен быть числом от 1 до 65535")
	}

	if cfg.DBPath == "" {
		problems = append(problems, "не задана переменная DB_PATH")
	}

	if cfg.SessionSecret == "" {
		problems = append(problems, "не задана переменная SESSION_SECRET")
	} else if len(cfg.SessionSecret) < minSecretLen {
		problems = append(problems, fmt.Sprintf("SESSION_SECRET слишком короткий: нужно не менее %d символов", minSecretLen))
	}

	// COOKIE_SECURE необязательна: пусто = false.
	if s := strings.TrimSpace(os.Getenv("COOKIE_SECURE")); s != "" {
		b, err := strconv.ParseBool(s)
		if err != nil {
			problems = append(problems, "COOKIE_SECURE должна быть true или false")
		}
		cfg.CookieSecure = b
	}

	if len(problems) > 0 {
		return Config{}, fmt.Errorf("ошибка настроек: %s.\n"+
			"Скопируйте .env.example в .env и заполните его (подробнее в README)",
			strings.Join(problems, "; "))
	}
	return cfg, nil
}

// loadDotEnv читает файл вида КЛЮЧ=значение. Отсутствие файла не ошибка:
// настройки могут прийти из окружения (например, в Docker).
func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("открытие %s: %w", path, err)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		text := sc.Text()
		if lineNo == 1 {
			// Блокнот Windows может сохранить файл с невидимой меткой BOM в начале.
			text = strings.TrimPrefix(text, "\uFEFF")
		}
		line := strings.TrimSpace(text)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")

		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return fmt.Errorf("%s, строка %d: ожидается КЛЮЧ=значение", path, lineNo)
		}

		// Системная переменная важнее файла.
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, parseValue(value)); err != nil {
			return fmt.Errorf("%s, строка %d: %w", path, lineNo, err)
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("чтение %s: %w", path, err)
	}
	return nil
}

// parseValue снимает кавычки или отрезает комментарий в конце строки.
func parseValue(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	if i := strings.Index(v, " #"); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}
