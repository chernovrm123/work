package handlers

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"log"
	"math"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"prosto-prosto/internal/models"
	"prosto-prosto/internal/repository"
)

// Формат даты, который отдаёт <input type="date">.
const dateLayout = "2006-01-02"

// App хранит шаблоны и репозиторий. В обработчиках нет ни одного SQL-запроса:
// всё общение с базой идёт через методы репозитория.
type App struct {
	repo      *repository.ExpenseRepository
	templates map[string]*template.Template
}

// Данные для страницы со списком трат.
type listData struct {
	Expenses []models.Expense
	Total    float64
}

// Данные для формы (одна и та же форма используется для создания и редактирования).
type formData struct {
	Title       string
	Action      string
	Button      string
	Error       string
	Amount      string
	Description string
	Date        string
}

// New компилирует шаблоны один раз при старте.
// Для каждой страницы парсим пару: layout.html + <страница>.html.
func New(repo *repository.ExpenseRepository, templatesDir string) (*App, error) {
	pages := []string{"expenses", "form", "about"}
	layout := filepath.Join(templatesDir, "layout.html")

	cache := make(map[string]*template.Template, len(pages))
	for _, page := range pages {
		t, err := template.ParseFiles(layout, filepath.Join(templatesDir, page+".html"))
		if err != nil {
			return nil, fmt.Errorf("шаблон %q: %w", page, err)
		}
		cache[page] = t
	}
	return &App{repo: repo, templates: cache}, nil
}

// Routes регистрирует маршруты (шаблоны с методом и {id} требуют Go 1.22+).
func (a *App) Routes(staticDir string) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /{$}", a.home)
	mux.HandleFunc("GET /about", a.about)
	mux.HandleFunc("GET /ping", a.ping)

	mux.HandleFunc("GET /expenses", a.list)
	mux.HandleFunc("GET /expenses/new", a.newForm)
	mux.HandleFunc("POST /expenses", a.create)

	mux.HandleFunc("GET /expenses/{id}/edit", a.editForm)
	mux.HandleFunc("POST /expenses/{id}", a.update)
	// Браузерные формы умеют только GET и POST, поэтому удаление — это POST.
	mux.HandleFunc("POST /expenses/{id}/delete", a.delete)

	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.Dir(staticDir))))
	return mux
}

// render сначала выполняет шаблон в буфер: если в шаблоне ошибка,
// клиент получит чистый 500, а не наполовину отрисованную страницу.
func (a *App) render(w http.ResponseWriter, status int, page string, data any) {
	t, ok := a.templates[page]
	if !ok {
		a.serverError(w, fmt.Errorf("шаблон %q не найден", page))
		return
	}

	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", data); err != nil {
		a.serverError(w, fmt.Errorf("рендер %q: %w", page, err))
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

// serverError пишет подробности в лог, а клиенту отдаёт общий текст:
// внутренние ошибки (в том числе SQL) пользователю показывать нельзя.
func (a *App) serverError(w http.ResponseWriter, err error) {
	log.Printf("ошибка: %v", err)
	http.Error(w, "Внутренняя ошибка сервера", http.StatusInternalServerError)
}

// parseID достаёт числовой id из пути /expenses/{id}/...
func parseID(r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func (a *App) home(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/expenses", http.StatusFound) // 302
}

func (a *App) about(w http.ResponseWriter, r *http.Request) {
	a.render(w, http.StatusOK, "about", nil)
}

func (a *App) ping(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprint(w, "pong")
}

// GET /expenses — список трат.
func (a *App) list(w http.ResponseWriter, r *http.Request) {
	expenses, err := a.repo.GetAll()
	if err != nil {
		a.serverError(w, err)
		return
	}

	var total float64
	for _, e := range expenses {
		total += e.Amount
	}

	a.render(w, http.StatusOK, "expenses", listData{Expenses: expenses, Total: total})
}

// GET /expenses/new — пустая форма.
func (a *App) newForm(w http.ResponseWriter, r *http.Request) {
	a.render(w, http.StatusOK, "form", createFormData(formData{
		Date: time.Now().Format(dateLayout),
	}))
}

// POST /expenses — создание траты.
func (a *App) create(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Не удалось разобрать форму", http.StatusBadRequest)
		return
	}

	expense, fd := readExpenseForm(r)
	if fd.Error != "" {
		a.render(w, http.StatusBadRequest, "form", createFormData(fd))
		return
	}

	if err := a.repo.Create(&expense); err != nil {
		a.serverError(w, err)
		return
	}

	// Post/Redirect/Get: после успешного POST отправляем клиента на GET-страницу.
	http.Redirect(w, r, "/expenses", http.StatusSeeOther)
}

// GET /expenses/{id}/edit — форма редактирования.
func (a *App) editForm(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		http.Error(w, "Некорректный id", http.StatusBadRequest)
		return
	}

	expense, err := a.repo.GetByID(id)
	if errors.Is(err, repository.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		a.serverError(w, err)
		return
	}

	a.render(w, http.StatusOK, "form", editFormData(id, formData{
		Amount:      strconv.FormatFloat(expense.Amount, 'f', 2, 64),
		Description: expense.Description,
		Date:        expense.Date.Format(dateLayout),
	}))
}

// POST /expenses/{id} — сохранение изменений.
func (a *App) update(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		http.Error(w, "Некорректный id", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Не удалось разобрать форму", http.StatusBadRequest)
		return
	}

	expense, fd := readExpenseForm(r)
	if fd.Error != "" {
		a.render(w, http.StatusBadRequest, "form", editFormData(id, fd))
		return
	}
	expense.ID = id

	err := a.repo.Update(expense)
	if errors.Is(err, repository.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		a.serverError(w, err)
		return
	}

	http.Redirect(w, r, "/expenses", http.StatusSeeOther)
}

// POST /expenses/{id}/delete — удаление.
func (a *App) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		http.Error(w, "Некорректный id", http.StatusBadRequest)
		return
	}

	err := a.repo.Delete(id)
	if errors.Is(err, repository.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		a.serverError(w, err)
		return
	}

	http.Redirect(w, r, "/expenses", http.StatusSeeOther)
}

// createFormData и editFormData дописывают заголовок и адрес отправки формы.
func createFormData(fd formData) formData {
	fd.Title = "Новая трата"
	fd.Action = "/expenses"
	fd.Button = "Добавить"
	return fd
}

func editFormData(id int, fd formData) formData {
	fd.Title = "Редактирование траты"
	fd.Action = fmt.Sprintf("/expenses/%d", id)
	fd.Button = "Сохранить"
	return fd
}

// readExpenseForm читает и проверяет поля формы. Если есть ошибка, она
// записывается в formData.Error, а введённые значения сохраняются в форме.
func readExpenseForm(r *http.Request) (models.Expense, formData) {
	fd := formData{
		Amount:      strings.TrimSpace(r.FormValue("amount")),
		Description: strings.TrimSpace(r.FormValue("description")),
		Date:        strings.TrimSpace(r.FormValue("date")),
	}

	// Разрешаем и запятую, и точку: "12,50" и "12.50".
	amount, err := strconv.ParseFloat(strings.ReplaceAll(fd.Amount, ",", "."), 64)
	if err != nil || math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 {
		fd.Error = "Сумма должна быть положительным числом, например 250 или 99,90"
		return models.Expense{}, fd
	}
	if fd.Description == "" {
		fd.Error = "Введите описание траты"
		return models.Expense{}, fd
	}
	date, err := time.Parse(dateLayout, fd.Date)
	if err != nil {
		fd.Error = "Укажите дату в формате ГГГГ-ММ-ДД"
		return models.Expense{}, fd
	}

	return models.Expense{Amount: amount, Description: fd.Description, Date: date}, fd
}
