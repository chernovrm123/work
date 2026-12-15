// Package repository содержит весь SQL-код проекта.
// Обработчики HTTP вызывают методы репозитория и ничего не знают о SQL.
package repository

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"prosto-prosto/internal/models"
)

// Даты хранятся в базе текстом ГГГГ-ММ-ДД.
const dateLayout = "2006-01-02"

// ErrNotFound возвращается, когда траты с таким id нет.
var ErrNotFound = errors.New("трата не найдена")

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
	var e models.Expense
	var dateStr string
	if err := s.Scan(&e.ID, &e.Amount, &e.Description, &dateStr); err != nil {
		return models.Expense{}, err
	}
	date, err := time.Parse(dateLayout, dateStr)
	if err != nil {
		return models.Expense{}, fmt.Errorf("разбор даты %q: %w", dateStr, err)
	}
	e.Date = date
	return e, nil
}

// Create добавляет трату и записывает присвоенный базой id в e.ID.
// Значения передаются через плейсхолдеры ?, а не подставляются в строку.
func (r *ExpenseRepository) Create(e *models.Expense) error {
	res, err := r.db.Exec(
		`INSERT INTO expenses (amount, description, date) VALUES (?, ?, ?)`,
		e.Amount, e.Description, e.Date.Format(dateLayout),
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

// GetAll возвращает все траты, сначала новые.
func (r *ExpenseRepository) GetAll() ([]models.Expense, error) {
	rows, err := r.db.Query(
		`SELECT id, amount, description, date FROM expenses ORDER BY date DESC, id DESC`,
	)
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
	row := r.db.QueryRow(
		`SELECT id, amount, description, date FROM expenses WHERE id = ?`, id,
	)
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
		`UPDATE expenses SET amount = ?, description = ?, date = ? WHERE id = ?`,
		e.Amount, e.Description, e.Date.Format(dateLayout), e.ID,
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
