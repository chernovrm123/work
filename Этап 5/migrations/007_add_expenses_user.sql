-- Миграция 007: владелец траты. Столбец допускает NULL: старые траты пока ничьи,
-- первый зарегистрированный пользователь получит их при регистрации.
ALTER TABLE expenses ADD COLUMN user_id INTEGER REFERENCES users(id);
