package repository

import (
	"fmt"
	"strings"
	"time"

	"prosto-prosto/internal/models"
)

// SumByCategory возвращает сумму и число трат пользователя по категориям,
// сначала самые крупные. from и to (включительно) необязательны: нулевое время = без ограничения.
//
// Всю работу делает база: GROUP BY собирает строки в группы, SUM и COUNT считают итоги.
// В Go приходит одна строка на категорию, а не все траты пользователя.
func (r *ExpenseRepository) SumByCategory(userID int, from, to time.Time) ([]models.CategoryTotal, error) {
	// Условия собираются так же, как в GetAll: в SQL попадают только наши фрагменты,
	// значения идут отдельно через ?.
	conditions := []string{"e.user_id = ?"}
	args := []any{userID}
	if !from.IsZero() {
		conditions = append(conditions, "e.date >= ?")
		args = append(args, from.Format(dateLayout))
	}
	if !to.IsZero() {
		conditions = append(conditions, "e.date <= ?")
		args = append(args, to.Format(dateLayout))
	}

	// LEFT JOIN сохраняет траты без категории: у них c.name = NULL, COALESCE подставляет название.
	query := `
SELECT COALESCE(c.name, 'Без категории'), SUM(e.amount), COUNT(*)
FROM expenses e
LEFT JOIN categories c ON c.id = e.category_id
WHERE ` + strings.Join(conditions, " AND ") + `
GROUP BY e.category_id, c.name
ORDER BY SUM(e.amount) DESC`

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("статистика по категориям: %w", err)
	}
	defer rows.Close()

	var result []models.CategoryTotal
	for rows.Next() {
		var t models.CategoryTotal
		if err := rows.Scan(&t.Name, &t.Total, &t.Count); err != nil {
			return nil, fmt.Errorf("чтение статистики по категориям: %w", err)
		}
		result = append(result, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("перебор статистики по категориям: %w", err)
	}
	return result, nil
}

// SumByMonth возвращает сумму и число трат пользователя по месяцам указанного года.
// В результате только те месяцы, в которых есть траты, по возрастанию.
func (r *ExpenseRepository) SumByMonth(userID, year int) ([]models.MonthTotal, error) {
	// Диапазон дат (а не strftime('%Y', date) = ?) позволяет базе использовать индекс по дате,
	// если он появится. Даты хранятся текстом ГГГГ-ММ-ДД, поэтому строки сравниваются как даты.
	from := fmt.Sprintf("%04d-01-01", year)
	to := fmt.Sprintf("%04d-12-31", year)

	rows, err := r.db.Query(`
SELECT CAST(strftime('%m', e.date) AS INTEGER) AS month, SUM(e.amount), COUNT(*)
FROM expenses e
WHERE e.user_id = ? AND e.date >= ? AND e.date <= ?
GROUP BY month
ORDER BY month`, userID, from, to)
	if err != nil {
		return nil, fmt.Errorf("статистика по месяцам: %w", err)
	}
	defer rows.Close()

	var result []models.MonthTotal
	for rows.Next() {
		var t models.MonthTotal
		if err := rows.Scan(&t.Month, &t.Total, &t.Count); err != nil {
			return nil, fmt.Errorf("чтение статистики по месяцам: %w", err)
		}
		result = append(result, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("перебор статистики по месяцам: %w", err)
	}
	return result, nil
}

// Years возвращает годы, в которых у пользователя есть траты, сначала новые.
func (r *ExpenseRepository) Years(userID int) ([]int, error) {
	rows, err := r.db.Query(`
SELECT DISTINCT CAST(strftime('%Y', date) AS INTEGER)
FROM expenses
WHERE user_id = ?
ORDER BY 1 DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("список годов: %w", err)
	}
	defer rows.Close()

	var years []int
	for rows.Next() {
		var y int
		if err := rows.Scan(&y); err != nil {
			return nil, fmt.Errorf("чтение года: %w", err)
		}
		years = append(years, y)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("перебор годов: %w", err)
	}
	return years, nil
}
