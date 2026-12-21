package models

// User — зарегистрированный пользователь.
// PasswordHash заполняется только при чтении из таблицы users по email (для проверки пароля).
type User struct {
	ID           int
	Email        string
	PasswordHash string
}
