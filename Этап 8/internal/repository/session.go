package repository

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"prosto-prosto/internal/models"
)

// Срок хранится текстом в UTC в формате RFC 3339 ("2026-12-16T10:00:00Z").
// У такой строки фиксированная длина, поэтому сравнение строк в SQL
// (expires_at > ?) работает так же, как сравнение времени.
const timeLayout = time.RFC3339

type SessionRepository struct {
	db     *sql.DB
	secret []byte // SESSION_SECRET из конфигурации
}

func NewSessionRepository(db *sql.DB, secret string) *SessionRepository {
	return &SessionRepository{db: db, secret: []byte(secret)}
}

// key превращает токен из cookie в значение, которое хранится в базе:
// HMAC-SHA256(токен, секретный ключ). Если базу украдут, по записям в sessions
// войти в систему нельзя: нужен сам токен, а его в базе нет. Без ключа из .env
// хэши не пересчитать, а при смене ключа все старые сессии перестают действовать.
func (r *SessionRepository) key(token string) string {
	mac := hmac.New(sha256.New, r.secret)
	mac.Write([]byte(token))
	return hex.EncodeToString(mac.Sum(nil))
}

// Create создаёт сессию на ttl и возвращает токен для cookie и момент истечения.
// В базу записывается не сам токен, а его HMAC (см. key).
// Токен — 32 случайных байта из crypto/rand: угадать его нельзя.
// (math/rand для этого использовать нельзя: его значения предсказуемы.)
func (r *SessionRepository) Create(userID int, ttl time.Duration) (string, time.Time, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", time.Time{}, fmt.Errorf("генерация токена: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	expires := time.Now().Add(ttl).UTC().Truncate(time.Second)

	_, err := r.db.Exec(
		`INSERT INTO sessions (id, user_id, expires_at) VALUES (?, ?, ?)`,
		r.key(token), userID, expires.Format(timeLayout),
	)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("создание сессии: %w", err)
	}
	return token, expires, nil
}

// GetUser возвращает пользователя по токену, если сессия существует и не истекла.
// Иначе возвращает ErrNotFound. Срок проверяется прямо в запросе.
func (r *SessionRepository) GetUser(token string) (models.User, error) {
	var u models.User
	err := r.db.QueryRow(
		`SELECT u.id, u.email
		 FROM sessions s
		 JOIN users u ON u.id = s.user_id
		 WHERE s.id = ? AND s.expires_at > ?`,
		r.key(token), time.Now().UTC().Format(timeLayout),
	).Scan(&u.ID, &u.Email)
	if errors.Is(err, sql.ErrNoRows) {
		return models.User{}, ErrNotFound
	}
	if err != nil {
		return models.User{}, fmt.Errorf("поиск сессии: %w", err)
	}
	return u, nil
}

// Delete удаляет сессию (выход из системы). Если её нет, это не ошибка.
func (r *SessionRepository) Delete(token string) error {
	if _, err := r.db.Exec(`DELETE FROM sessions WHERE id = ?`, r.key(token)); err != nil {
		return fmt.Errorf("удаление сессии: %w", err)
	}
	return nil
}

// DeleteExpired убирает истёкшие сессии, чтобы таблица не росла бесконечно.
func (r *SessionRepository) DeleteExpired() error {
	_, err := r.db.Exec(`DELETE FROM sessions WHERE expires_at <= ?`, time.Now().UTC().Format(timeLayout))
	if err != nil {
		return fmt.Errorf("очистка сессий: %w", err)
	}
	return nil
}
