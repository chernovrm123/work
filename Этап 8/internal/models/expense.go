package models

import "time"

// Category — категория трат.
type Category struct {
	ID   int
	Name string
}

// Expense — одна трата.
// CategoryID == 0 означает "без категории" (в базе NULL).
// CategoryName заполняется запросом с JOIN и нужен только для отображения.
// Сумма пока хранится во float64 для простоты. В реальных финансовых
// приложениях деньги хранят в целых числах (копейках) или в decimal.
type Expense struct {
	ID           int
	Amount       float64
	Description  string
	Date         time.Time
	CategoryID   int
	CategoryName string
	UserID       int // владелец траты
}

// ExpenseFilter — условия отбора трат. Нулевое значение поля означает "не фильтровать".
type ExpenseFilter struct {
	CategoryID int
	From       time.Time // включительно
	To         time.Time // включительно
}

// IsEmpty сообщает, что ни один фильтр не задан.
func (f ExpenseFilter) IsEmpty() bool {
	return f.CategoryID == 0 && f.From.IsZero() && f.To.IsZero()
}
