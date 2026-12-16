-- Миграция 001: таблица трат.
-- IF NOT EXISTS делает файл безопасным для повторного запуска при каждом старте сервера.
CREATE TABLE IF NOT EXISTS expenses (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    amount      REAL    NOT NULL CHECK (amount > 0),
    description TEXT    NOT NULL,
    date        TEXT    NOT NULL  -- дата в формате ГГГГ-ММ-ДД
);
