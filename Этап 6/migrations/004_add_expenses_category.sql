-- Миграция 004: внешний ключ expenses.category_id -> categories.id.
-- Столбец допускает NULL: старые траты остаются "без категории".
ALTER TABLE expenses ADD COLUMN category_id INTEGER REFERENCES categories(id);
