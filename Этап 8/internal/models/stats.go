package models

// CategoryTotal — сумма и количество трат одной категории.
type CategoryTotal struct {
	Name  string
	Total float64
	Count int
}

// MonthTotal — сумма и количество трат за один месяц (Month от 1 до 12).
type MonthTotal struct {
	Month int
	Total float64
	Count int
}
