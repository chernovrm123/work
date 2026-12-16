-- Миграция 008: индекс ускоряет выборку "траты одного пользователя".
CREATE INDEX idx_expenses_user_id ON expenses(user_id);
