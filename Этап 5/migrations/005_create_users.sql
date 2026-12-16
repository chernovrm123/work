-- Миграция 005: пользователи.
-- email хранится в нижнем регистре и уникален; в password_hash лежит только bcrypt-хэш.
CREATE TABLE users (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    email         TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    created_at    TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
