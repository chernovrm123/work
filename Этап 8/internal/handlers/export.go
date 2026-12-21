package handlers

import (
	"bytes"
	"encoding/csv"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"prosto-prosto/internal/models"
)

// GET /expenses/export.csv[?category=2&from=2026-01-01&to=2026-01-31]
// Отдаёт траты ТЕКУЩЕГО пользователя как CSV-файл. Параметры те же, что у списка трат:
// ссылка «Скачать CSV» на странице списка выгружает ровно то, что пользователь там видит.
func (a *App) exportCSV(w http.ResponseWriter, r *http.Request) {
	filter, _, _ := parseFilter(r) // некорректные параметры просто игнорируются, как и в списке

	expenses, err := a.expenses.GetAll(currentUser(r).ID, filter)
	if err != nil {
		a.serverError(w, r, err)
		return
	}

	records := make([][]string, 0, len(expenses)+1)
	records = append(records, []string{"Дата", "Сумма, ₽", "Категория", "Описание"})
	for _, e := range expenses {
		category := e.CategoryName
		if category == "" {
			category = "Без категории"
		}
		records = append(records, []string{
			e.Date.Format("02.01.2006"),
			// Русский Excel ждёт запятую в дробной части: "99,90", а не "99.90".
			strings.Replace(strconv.FormatFloat(e.Amount, 'f', 2, 64), ".", ",", 1),
			csvSafe(category),
			csvSafe(e.Description),
		})
	}

	// Сначала формируем файл в буфере: если что-то пойдёт не так, пользователь получит
	// страницу 500, а не наполовину скачанный файл.
	var buf bytes.Buffer
	// BOM (метка UTF-8) нужна Excel: без неё русский текст открывается "кракозябрами".
	buf.WriteString("\uFEFF")
	cw := csv.NewWriter(&buf)
	// Русский Excel разделяет столбцы точкой с запятой, а не запятой.
	cw.Comma = ';'
	if err := cw.WriteAll(records); err != nil { // WriteAll сам вызывает Flush
		a.serverError(w, r, err)
		return
	}

	name := "expenses_" + time.Now().Format("2006-01-02") + ".csv"
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	// attachment — "скачать как файл", а не показывать в браузере; filename — имя при сохранении.
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Cache-Control", "no-store") // в файле личные данные
	buf.WriteTo(w)
}

// csvSafe защищает от «формульной инъекции»: Excel выполняет ячейку, начинающуюся
// с = + - @ как формулу. Апостроф в начале делает её обычным текстом.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// exportURL строит ссылку на экспорт с теми же фильтрами, что применены к списку.
func exportURL(f models.ExpenseFilter) string {
	q := url.Values{}
	if f.CategoryID > 0 {
		q.Set("category", strconv.Itoa(f.CategoryID))
	}
	if !f.From.IsZero() {
		q.Set("from", f.From.Format(dateLayout))
	}
	if !f.To.IsZero() {
		q.Set("to", f.To.Format(dateLayout))
	}
	if len(q) == 0 {
		return "/expenses/export.csv"
	}
	return "/expenses/export.csv?" + q.Encode()
}
