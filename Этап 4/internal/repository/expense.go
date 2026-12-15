// Package repository содержит весь SQL-код проекта.
// Обработчики HTTP вызывают методы репозитория и ничего не знают о SQL.
package repository

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"prosto-prosto/internal/models"
)

// Даты хранятся в базе текстом ГГГГ-ММ-ДД.
const dateLayout = "2006-01-02"

// ErrNotFound возвращается, когда траты с таким id нет.
var ErrNotFound = errors.New("трата не найдена")

// Общая часть всех SELECT: трата вместе с названием категории одним запросом.
// LEFT JOIN (а не INNER) оставляет траты без категории: у них c.name будет NULL.
const expenseSelect = `
SELECT e.id, e.amount, e.description, e.date, e.category_id, c.name
FROM expenses e
LEFT JOIN categories c ON c.id = e.category_id`

type ExpenseRepository struct {
	db *sql.DB
}

func NewExpenseRepository(db *sql.DB) *ExpenseRepository {
	return &ExpenseRepository{db: db}
}

// scanner — общий интерфейс для *sql.Row и *sql.Rows (у обоих есть Scan).
type scanner interface {
	Scan(dest ...any) error
}

func scanExpense(s scanner) (models.Expense, error) {
	var (
		e        models.Expense
		dateStr  string
		catID    sql.NullInt64  // category_id может быть NULL
		catName  sql.NullString // и название тоже (LEFT JOIN без совпадения)
	)
	if err := s.Scan(&e.ID, &e.Amount, &e.Description, &dateStr, &catID, &catName); err != nil {
		return models.Expense{}, err
	}

	date, err := time.Parse(dateLayout, dateStr)
	if err != nil {
		return models.Expense{}, fmt.Errorf("разбор даты %q: %w", dateStr, err)
	}
	e.Date = date

	if catID.Valid {
		e.CategoryID = int(catID.Int64)
	}
	if catName.Valid {
		e.CategoryName = catName.String
	}
	return e, nil
}

// nullableID превращает 0 ("нет категории") в NULL для базы.
func nullableID(id int) any {
	if id == 0 {
		return nil
	}
	return id
}

// Create добавляет трату и записывает присвоенный базой id в e.ID.
// Значения передаются через плейсхолдеры ?, а не подставляются в строку.
func (r *ExpenseRepository) Create(e *models.Expense) error {
	res, err := r.db.Exec(
		`INSERT INTO expenses (amount, description, date, category_id) VALUES (?, ?, ?, ?)`,
		e.Amount, e.Description, e.Date.Format(dateLayout), nullableID(e.CategoryID),
	)
	if err != nil {
		return fmt.Errorf("добавление траты: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("получение id: %w", err)
	}
	e.ID = int(id)
	return nil
}

// GetAll возвращает траты, подходящие под фильтр, сначала новые.
// Пустой фильтр означает "все траты".
func (r *ExpenseRepository) GetAll(f models.ExpenseFilter) ([]models.Expense, error) {
	// Динамическое построение WHERE: в текст запроса попадают только
	// заранее известные нами фрагменты условий. Значения пользователя
	// никогда не вставляются в строку, а идут отдельно, через args и ?.
	var (
		conditions []string
		args       []any
	)
	if f.CategoryID > 0 {
		conditions = append(conditions, "e.category_id = ?")
		args = append(args, f.CategoryID)
	}
	if !f.From.IsZero() {
		conditions = append(conditions, "e.date >= ?")
		args = append(args, f.From.Format(dateLayout))
	}
	if !f.To.IsZero() {
		conditions = append(conditions, "e.date <= ?")
		args = append(args, f.To.Format(dateLayout))
	}

	query := expenseSelect
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY e.date DESC, e.id DESC"

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("список трат: %w", err)
	}
	defer rows.Close() // всегда закрываем rows, иначе соединение останется занятым

	var expenses []models.Expense
	for rows.Next() {
		e, err := scanExpense(rows)
		if err != nil {
			return nil, fmt.Errorf("чтение строки: %w", err)
		}
		expenses = append(expenses, e)
	}
	// rows.Next() мог остановиться из-за ошибки, а не из-за конца данных.
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("перебор строк: %w", err)
	}
	return expenses, nil
}

// GetByID возвращает одну трату или ErrNotFound.
func (r *ExpenseRepository) GetByID(id int) (models.Expense, error) {
	row := r.db.QueryRow(expenseSelect+" WHERE e.id = ?", id)
	e, err := scanExpense(row)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Expense{}, ErrNotFound
	}
	if err != nil {
		return models.Expense{}, fmt.Errorf("трата %d: %w", id, err)
	}
	return e, nil
}

// Update перезаписывает поля траты с e.ID или возвращает ErrNotFound.
func (r *ExpenseRepository) Update(e models.Expense) error {
	res, err := r.db.Exec(
		`UPDATE expenses SET amount = ?, description = ?, date = ?, category_id = ? WHERE id = ?`,
		e.Amount, e.Description, e.Date.Format(dateLayout), nullableID(e.CategoryID), e.ID,
	)
	if err != nil {
		return fmt.Errorf("обновление траты %d: %w", e.ID, err)
	}
	return checkAffected(res)
}

// Delete удаляет трату или возвращает ErrNotFound.
func (r *ExpenseRepository) Delete(id int) error {
	res, err := r.db.Exec(`DELETE FROM expenses WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("удаление траты %d: %w", id, err)
	}
	return checkAffected(res)
}

// checkAffected: если запрос не затронул ни одной строки, такой траты нет.
func checkAffected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
