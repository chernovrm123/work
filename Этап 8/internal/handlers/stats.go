package handlers

import (
	"bytes"
	"encoding/json"
	"log"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Допустимые годы для /api/stats/by-month.
const (
	minStatsYear = 1900
	maxStatsYear = 2100
)

// ---------- страница ----------

// Данные для страницы статистики. Сами цифры страница получает позже через fetch.
type statsPageData struct {
	Years []int // годы для выпадающего списка
	Year  int   // выбранный по умолчанию (текущий)
}

// GET /stats
func (a *App) statsPage(w http.ResponseWriter, r *http.Request) {
	years, err := a.expenses.Years(currentUser(r).ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}

	// Текущий год всегда есть в списке, даже если в нём ещё нет трат.
	current := time.Now().Year()
	found := false
	for _, y := range years {
		if y == current {
			found = true
			break
		}
	}
	if !found {
		years = append(years, current)
		sort.Sort(sort.Reverse(sort.IntSlice(years)))
	}

	a.render(w, r, http.StatusOK, "stats", statsPageData{Years: years, Year: current})
}

// ---------- JSON API ----------

// Структуры ответов. Теги json задают имена полей в JSON.
type categoryStat struct {
	Category string  `json:"category"`
	Total    float64 `json:"total"`
	Count    int     `json:"count"`
}

type byCategoryResponse struct {
	From  string         `json:"from,omitempty"`
	To    string         `json:"to,omitempty"`
	Total float64        `json:"total"`
	Items []categoryStat `json:"items"`
}

type monthStat struct {
	Month int     `json:"month"` // 1..12
	Total float64 `json:"total"`
	Count int     `json:"count"`
}

type byMonthResponse struct {
	Year   int         `json:"year"`
	Total  float64     `json:"total"`
	Months []monthStat `json:"months"` // всегда 12 элементов
}

// GET /api/stats/by-category?from=2026-01-01&to=2026-01-31
// Параметры необязательны: без них считаются все траты пользователя.
func (a *App) apiByCategory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	from, err := parseOptionalDate(q.Get("from"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Параметр from должен быть датой в формате ГГГГ-ММ-ДД")
		return
	}
	to, err := parseOptionalDate(q.Get("to"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Параметр to должен быть датой в формате ГГГГ-ММ-ДД")
		return
	}
	if !from.IsZero() && !to.IsZero() && from.After(to) {
		writeError(w, http.StatusBadRequest, "Дата from позже даты to")
		return
	}

	rows, err := a.expenses.SumByCategory(currentUser(r).ID, from, to)
	if err != nil {
		a.apiServerError(w, err)
		return
	}

	// make(..., 0, n), а не nil-срез: пустой результат должен стать [], а не null.
	resp := byCategoryResponse{Items: make([]categoryStat, 0, len(rows))}
	if !from.IsZero() {
		resp.From = from.Format(dateLayout)
	}
	if !to.IsZero() {
		resp.To = to.Format(dateLayout)
	}
	var total float64
	for _, row := range rows {
		total += row.Total
		resp.Items = append(resp.Items, categoryStat{
			Category: row.Name,
			Total:    round2(row.Total),
			Count:    row.Count,
		})
	}
	resp.Total = round2(total)

	writeJSON(w, http.StatusOK, resp)
}

// GET /api/stats/by-month?year=2026
// Без параметра берётся текущий год.
func (a *App) apiByMonth(w http.ResponseWriter, r *http.Request) {
	year := time.Now().Year()
	if s := strings.TrimSpace(r.URL.Query().Get("year")); s != "" {
		y, err := strconv.Atoi(s)
		if err != nil || y < minStatsYear || y > maxStatsYear {
			writeError(w, http.StatusBadRequest, "Параметр year должен быть годом от 1900 до 2100")
			return
		}
		year = y
	}

	rows, err := a.expenses.SumByMonth(currentUser(r).ID, year)
	if err != nil {
		a.apiServerError(w, err)
		return
	}

	// База вернула только месяцы с тратами, а графику нужны все 12: недостающие остаются нулями.
	resp := byMonthResponse{Year: year, Months: make([]monthStat, 12)}
	for i := range resp.Months {
		resp.Months[i].Month = i + 1
	}
	var total float64
	for _, row := range rows {
		if row.Month < 1 || row.Month > 12 {
			continue
		}
		resp.Months[row.Month-1].Total = round2(row.Total)
		resp.Months[row.Month-1].Count = row.Count
		total += row.Total
	}
	resp.Total = round2(total)

	writeJSON(w, http.StatusOK, resp)
}

// protectedAPI — как protected, но для JSON: вместо редиректа на страницу входа
// отвечает 401 с JSON (fetch получил бы HTML страницы входа и не смог бы его разобрать).
func (a *App) protectedAPI(h http.HandlerFunc) http.Handler {
	return a.loadUser(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := userFromContext(r.Context()); !ok {
			writeError(w, http.StatusUnauthorized, "Требуется вход в систему")
			return
		}
		h(w, r)
	}))
}

// writeJSON сначала кодирует данные в буфер: при ошибке кодирования клиент получит
// чистый 500, а не обрезанный JSON.
func writeJSON(w http.ResponseWriter, status int, v any) {
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(v); err != nil {
		log.Printf("ошибка: кодирование JSON: %v", err)
		http.Error(w, "Внутренняя ошибка сервера", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	// Ответ зависит от вошедшего пользователя, поэтому кэшировать его нельзя.
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// apiServerError — аналог serverError для JSON: подробности только в лог.
func (a *App) apiServerError(w http.ResponseWriter, err error) {
	log.Printf("ошибка: %v", err)
	writeError(w, http.StatusInternalServerError, "Внутренняя ошибка сервера")
}

// parseOptionalDate: пустая строка — это "не задано" (нулевое время), не ошибка.
func parseOptionalDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	return time.Parse(dateLayout, s)
}

// round2 округляет до копеек: сумма float64 может дать 0.1+0.2 = 0.30000000000000004.
func round2(x float64) float64 {
	return math.Round(x*100) / 100
}
