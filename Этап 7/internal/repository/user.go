package repository

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"prosto-prosto/internal/models"
)

// ErrEmailTaken возвращается при регистрации с уже занятым email.
var ErrEmailTaken = errors.New("email уже зарегистрирован")

type UserRepository struct {
	db *sql.DB
}

func NewUserRepository(db *sql.DB) *UserRepository {
	return &UserRepository{db: db}
}

// Create добавляет пользователя. passwordHash — готовый bcrypt-хэш, не пароль.
func (r *UserRepository) Create(email, passwordHash string) (models.User, error) {
	res, err := r.db.Exec(
		`INSERT INTO users (email, password_hash) VALUES (?, ?)`,
		email, passwordHash,
	)
	if err != nil {
		// Уникальность email гарантирует сама база (UNIQUE), это надёжнее,
		// чем проверка "SELECT, потом INSERT": между ними может влезть другой запрос.
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return models.User{}, ErrEmailTaken
		}
		return models.User{}, fmt.Errorf("добавление пользователя: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return models.User{}, fmt.Errorf("получение id пользователя: %w", err)
	}
	return models.User{ID: int(id), Email: email}, nil
}

// GetByEmail возвращает пользователя вместе с хэшем пароля или ErrNotFound.
func (r *UserRepository) GetByEmail(email string) (models.User, error) {
	var u models.User
	err := r.db.QueryRow(
		`SELECT id, email, password_hash FROM users WHERE email = ?`, email,
	).Scan(&u.ID, &u.Email, &u.PasswordHash)
	if errors.Is(err, sql.ErrNoRows) {
		return models.User{}, ErrNotFound
	}
	if err != nil {
		return models.User{}, fmt.Errorf("поиск пользователя: %w", err)
	}
	return u, nil
}

// Count возвращает число зарегистрированных пользователей.
func (r *UserRepository) Count() (int, error) {
	var n int
	if err := r.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		return 0, fmt.Errorf("подсчёт пользователей: %w", err)
	}
	return n, nil
}
