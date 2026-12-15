package models

import "time"

// Expense — одна трата.
// Сумма пока хранится во float64 для простоты. В реальных финансовых
// приложениях деньги хранят в целых числах (копейках) или в decimal.
type Expense struct {
	ID          int
	Amount      float64
	Description string
	Date        time.Time
}
