-- Миграция 006: сессии. id — случайный токен из cookie, expires_at — срок действия (UTC, RFC 3339).
-- ON DELETE CASCADE: при удалении пользователя его сессии удаляются автоматически.
CREATE TABLE sessions (
    id         TEXT PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TEXT NOT NULL
);
