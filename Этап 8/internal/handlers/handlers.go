package handlers

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"prosto-prosto/internal/models"
	"prosto-prosto/internal/repository"
)

// Формат даты, который отдаёт <input type="date">.
const dateLayout = "2006-01-02"

// App хранит шаблоны и репозитории. В обработчиках нет ни одного SQL-запроса:
// всё общение с базой идёт через методы репозиториев.
type App struct {
	expenses   *repository.ExpenseRepository
	categories *repository.CategoryRepository
	users      *repository.UserRepository
	sessions   *repository.SessionRepository
	templates  map[string]*template.Template
	dummyHash  []byte // см. login

	cookieSecure bool // COOKIE_SECURE из конфигурации: cookie только по HTTPS
}

// pageView — то, что получает layout.html: текущий пользователь (nil для гостя)
// и данные конкретной страницы. Сами страницы получают только Data.
type pageView struct {
	User *models.User
	Path string // адрес текущей страницы: по нему в меню подсвечивается активный пункт
	Data any
}

// Значения фильтров в том виде, в каком их нужно показать в форме.
type filterView struct {
	CategoryID int
	From       string
	To         string
}

// Данные для страницы со списком трат.
type listData struct {
	Expenses   []models.Expense
	Total      float64
	Categories []models.Category
	Filter     filterView
	Filtered   bool   // применён ли хотя бы один фильтр
	Warning    string // сообщение о некорректных параметрах фильтра
	ExportURL  string // ссылка «Скачать CSV» с теми же фильтрами
}

// Данные для формы (одна и та же форма используется для создания и редактирования).
type formData struct {
	Title       string
	Action      string
	Button      string
	Errors      map[string]string // ошибки по полям: amount, description, date, category
	Amount      string
	Description string
	Date        string
	CategoryID  int
	Categories  []models.Category
}

// HasErrors сообщает, что при проверке формы найдены ошибки.
func (f formData) HasErrors() bool { return len(f.Errors) > 0 }

// New компилирует шаблоны один раз при старте.
// Для каждой страницы парсим пару: layout.html + <страница>.html.
func New(
	expenses *repository.ExpenseRepository,
	categories *repository.CategoryRepository,
	users *repository.UserRepository,
	sessions *repository.SessionRepository,
	templatesDir string,
	cookieSecure bool,
) (*App, error) {
	pages := []string{"expenses", "form", "about", "login", "register", "stats", "404", "500"}
	layout := filepath.Join(templatesDir, "layout.html")

	cache := make(map[string]*template.Template, len(pages))
	for _, page := range pages {
		t, err := template.ParseFiles(layout, filepath.Join(templatesDir, page+".html"))
		if err != nil {
			return nil, fmt.Errorf("шаблон %q: %w", page, err)
		}
		cache[page] = t
	}
	dummy, err := newDummyHash()
	if err != nil {
		return nil, fmt.Errorf("хэш-пустышка: %w", err)
	}

	return &App{
		expenses:   expenses,
		categories: categories,
		users:      users,
		sessions:   sessions,
		templates:  cache,
		dummyHash:  dummy,

		cookieSecure: cookieSecure,
	}, nil
}

// Routes регистрирует маршруты (шаблоны с методом и {id} требуют Go 1.22+).
func (a *App) Routes(staticDir string, enableDebug bool) http.Handler {
	mux := http.NewServeMux()

	// guest — страница для всех, protected — только для вошедших (иначе редирект на /login).
	mux.Handle("GET /{$}", a.guest(a.home))
	mux.Handle("GET /about", a.guest(a.about))
	mux.HandleFunc("GET /ping", a.ping)

	mux.Handle("GET /register", a.guest(a.registerForm))
	mux.Handle("POST /register", a.guest(a.register))
	mux.Handle("GET /login", a.guest(a.loginForm))
	mux.Handle("POST /login", a.guest(a.login))
	mux.Handle("POST /logout", a.guest(a.logout))

	mux.Handle("GET /expenses", a.protected(a.list))
	mux.Handle("GET /expenses/new", a.protected(a.newForm))
	mux.Handle("POST /expenses", a.protected(a.create))
	mux.Handle("GET /expenses/export.csv", a.protected(a.exportCSV))

	mux.Handle("GET /expenses/{id}/edit", a.protected(a.editForm))
	mux.Handle("POST /expenses/{id}", a.protected(a.update))
	// Браузерные формы умеют только GET и POST, поэтому удаление — это POST.
	mux.Handle("POST /expenses/{id}/delete", a.protected(a.delete))

	mux.Handle("GET /stats", a.protected(a.statsPage))
	// JSON-эндпоинты для графиков: данные только текущего пользователя.
	mux.Handle("GET /api/stats/by-category", a.protectedAPI(a.apiByCategory))
	mux.Handle("GET /api/stats/by-month", a.protectedAPI(a.apiByMonth))

	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.Dir(staticDir))))

	// Учебный маршрут для проверки recover (включается флагом -debug).
	if enableDebug {
		mux.HandleFunc("GET /debug/panic", func(w http.ResponseWriter, r *http.Request) {
			panic("учебная паника: проверка middleware recoverPanic")
		})
	}

	// "/" — самый общий шаблон: ему достаются все адреса, для которых нет маршрута.
	// Вместо стандартного текста "404 page not found" показываем свою страницу.
	mux.Handle("/", a.guest(a.notFound))

	// Цепочка middleware. Запрос проходит их СНАРУЖИ ВНУТРЬ, ответ — изнутри наружу:
	//   logRequests -> recoverPanic -> limitBody -> mux -> обработчик
	// logRequests снаружи, чтобы в лог попадали и запросы, завершившиеся паникой (со статусом 500).
	return logRequests(a.recoverPanic(limitBody(mux)))
}

// render сначала выполняет шаблон в буфер: если в шаблоне ошибка,
// клиент получит чистый 500, а не наполовину отрисованную страницу.
func (a *App) render(w http.ResponseWriter, r *http.Request, status int, page string, data any) {
	t, ok := a.templates[page]
	if !ok {
		a.serverError(w, r, fmt.Errorf("шаблон %q не найден", page))
		return
	}

	view := pageView{Data: data, Path: r.URL.Path}
	if u, ok := userFromContext(r.Context()); ok {
		view.User = &u
	}

	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", view); err != nil {
		a.serverError(w, r, fmt.Errorf("рендер %q: %w", page, err))
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

// serverError пишет подробности в лог, а клиенту показывает общую страницу 500:
// внутренние ошибки (в том числе SQL) пользователю показывать нельзя.
func (a *App) serverError(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("ошибка: %v (%s %s)", err, r.Method, r.URL.RequestURI())
	a.renderErrorPage(w, r, http.StatusInternalServerError, "500")
}

// loadCategories получает список категорий для <select>.
// При ошибке сама отвечает клиенту, и вызывающий обработчик просто выходит.
func (a *App) loadCategories(w http.ResponseWriter, r *http.Request) ([]models.Category, bool) {
	categories, err := a.categories.GetAll()
	if err != nil {
		a.serverError(w, r, err)
		return nil, false
	}
	return categories, true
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
	if _, ok := userFromContext(r.Context()); ok {
		http.Redirect(w, r, "/expenses", http.StatusFound) // 302
		return
	}
	http.Redirect(w, r, "/login", http.StatusFound)
}

func (a *App) about(w http.ResponseWriter, r *http.Request) {
	a.render(w, r, http.StatusOK, "about", nil)
}

func (a *App) ping(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprint(w, "pong")
}

// GET /expenses?category=2&from=2026-01-01&to=2026-01-31 — список трат с фильтрами.
// Все три параметра необязательны: без них показываются все траты.
func (a *App) list(w http.ResponseWriter, r *http.Request) {
	filter, view, warning := parseFilter(r)

	categories, ok := a.loadCategories(w, r)
	if !ok {
		return
	}

	expenses, err := a.expenses.GetAll(currentUser(r).ID, filter)
	if err != nil {
		a.serverError(w, r, err)
		return
	}

	var total float64
	for _, e := range expenses {
		total += e.Amount
	}

	a.render(w, r, http.StatusOK, "expenses", listData{
		Expenses:   expenses,
		Total:      total,
		Categories: categories,
		Filter:     view,
		Filtered:   !filter.IsEmpty(),
		Warning:    warning,
		ExportURL:  exportURL(filter),
	})
}

// parseFilter читает query-параметры. Некорректные значения не ломают страницу:
// они игнорируются, а пользователь видит предупреждение.
func parseFilter(r *http.Request) (models.ExpenseFilter, filterView, string) {
	q := r.URL.Query()
	view := filterView{
		From: strings.TrimSpace(q.Get("from")),
		To:   strings.TrimSpace(q.Get("to")),
	}
	var (
		filter   models.ExpenseFilter
		problems []string
	)

	if s := strings.TrimSpace(q.Get("category")); s != "" {
		id, err := strconv.Atoi(s)
		if err != nil || id <= 0 {
			problems = append(problems, "категория указана неверно")
		} else {
			filter.CategoryID = id
			view.CategoryID = id
		}
	}

	if view.From != "" {
		d, err := time.Parse(dateLayout, view.From)
		if err != nil {
			problems = append(problems, "дата «с» указана неверно")
			view.From = ""
		} else {
			filter.From = d
		}
	}
	if view.To != "" {
		d, err := time.Parse(dateLayout, view.To)
		if err != nil {
			problems = append(problems, "дата «по» указана неверно")
			view.To = ""
		} else {
			filter.To = d
		}
	}

	if !filter.From.IsZero() && !filter.To.IsZero() && filter.From.After(filter.To) {
		problems = append(problems, "дата «с» позже даты «по», обе даты не применены")
		filter.From, filter.To = time.Time{}, time.Time{}
		view.From, view.To = "", ""
	}

	warning := ""
	if len(problems) > 0 {
		warning = "Фильтр применён не полностью: " + strings.Join(problems, "; ") + "."
	}
	return filter, view, warning
}

// GET /expenses/new — пустая форма.
func (a *App) newForm(w http.ResponseWriter, r *http.Request) {
	categories, ok := a.loadCategories(w, r)
	if !ok {
		return
	}
	a.render(w, r, http.StatusOK, "form", createFormData(formData{
		Date:       time.Now().Format(dateLayout),
		Categories: categories,
	}))
}

// POST /expenses — создание траты.
func (a *App) create(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Не удалось разобрать форму", http.StatusBadRequest)
		return
	}
	categories, ok := a.loadCategories(w, r)
	if !ok {
		return
	}

	expense, fd := readExpenseForm(r, categories)
	if fd.HasErrors() {
		a.render(w, r, http.StatusBadRequest, "form", createFormData(fd))
		return
	}

	expense.UserID = currentUser(r).ID
	if err := a.expenses.Create(&expense); err != nil {
		a.serverError(w, r, err)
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

	expense, err := a.expenses.GetByID(id, currentUser(r).ID)
	if errors.Is(err, repository.ErrNotFound) {
		a.notFound(w, r)
		return
	}
	if err != nil {
		a.serverError(w, r, err)
		return
	}

	categories, ok := a.loadCategories(w, r)
	if !ok {
		return
	}

	a.render(w, r, http.StatusOK, "form", editFormData(id, formData{
		Amount:      strconv.FormatFloat(expense.Amount, 'f', 2, 64),
		Description: expense.Description,
		Date:        expense.Date.Format(dateLayout),
		CategoryID:  expense.CategoryID,
		Categories:  categories,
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
	categories, ok := a.loadCategories(w, r)
	if !ok {
		return
	}

	expense, fd := readExpenseForm(r, categories)
	if fd.HasErrors() {
		a.render(w, r, http.StatusBadRequest, "form", editFormData(id, fd))
		return
	}
	expense.ID = id
	expense.UserID = currentUser(r).ID

	err := a.expenses.Update(expense)
	if errors.Is(err, repository.ErrNotFound) {
		a.notFound(w, r)
		return
	}
	if err != nil {
		a.serverError(w, r, err)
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

	err := a.expenses.Delete(id, currentUser(r).ID)
	if errors.Is(err, repository.ErrNotFound) {
		a.notFound(w, r)
		return
	}
	if err != nil {
		a.serverError(w, r, err)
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

// Ограничения для полей формы траты.
const (
	maxAmount         = 1_000_000_000 // рублей
	maxDescriptionLen = 200           // символов
)

var (
	// Сумма: только цифры и необязательные копейки (через точку или запятую).
	// Строгий шаблон отсеивает то, что ParseFloat принял бы молча: "1e5", "0x10", "Inf", "NaN".
	amountRe = regexp.MustCompile(`^\d{1,10}([.,]\d{1,2})?$`)

	minExpenseDate = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
)

// readExpenseForm читает и проверяет поля формы. Все найденные ошибки собираются
// в formData.Errors (по одной на поле), а введённые значения остаются в форме.
// Проверка выполняется на сервере: браузерным required/maxlength доверять нельзя,
// запрос можно отправить в обход страницы (curl, подмена формы в DevTools).
func readExpenseForm(r *http.Request, categories []models.Category) (models.Expense, formData) {
	fd := formData{
		Amount:      strings.TrimSpace(r.FormValue("amount")),
		Description: strings.TrimSpace(r.FormValue("description")),
		Date:        strings.TrimSpace(r.FormValue("date")),
		Categories:  categories,
		Errors:      map[string]string{},
	}
	categoryID, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("category")))
	fd.CategoryID = categoryID

	// --- сумма ---
	var amount float64
	switch {
	case fd.Amount == "":
		fd.Errors["amount"] = "Введите сумму"
	case strings.HasPrefix(fd.Amount, "-"):
		fd.Errors["amount"] = "Сумма не может быть отрицательной"
	case !amountRe.MatchString(fd.Amount):
		fd.Errors["amount"] = "Введите сумму числом, например 250 или 99,90 (не более двух знаков после запятой)"
	default:
		// Запятую заменяем на точку: "12,50" и "12.50" — одно и то же.
		amount, _ = strconv.ParseFloat(strings.ReplaceAll(fd.Amount, ",", "."), 64)
		switch {
		case amount <= 0:
			fd.Errors["amount"] = "Сумма должна быть больше нуля"
		case amount > maxAmount:
			fd.Errors["amount"] = "Сумма слишком большая: не более 1 000 000 000 ₽"
		}
	}

	// --- описание ---
	switch n := utf8.RuneCountInString(fd.Description); {
	case n == 0:
		fd.Errors["description"] = "Введите описание траты"
	case n > maxDescriptionLen:
		fd.Errors["description"] = fmt.Sprintf("Описание слишком длинное: не более %d символов (сейчас %d)", maxDescriptionLen, n)
	}

	// --- дата ---
	var date time.Time
	if fd.Date == "" {
		fd.Errors["date"] = "Укажите дату"
	} else {
		d, err := time.Parse(dateLayout, fd.Date)
		now := time.Now()
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		switch {
		case err != nil:
			fd.Errors["date"] = "Укажите существующую дату в формате ДД.ММ.ГГГГ"
		case d.Before(minExpenseDate):
			fd.Errors["date"] = "Дата не может быть раньше 2000 года"
		case d.After(today):
			fd.Errors["date"] = "Дата не может быть в будущем"
		default:
			date = d
		}
	}

	// --- категория: выбранный id должен быть в списке из базы ---
	categoryExists := false
	for _, c := range categories {
		if c.ID == categoryID {
			categoryExists = true
			break
		}
	}
	if !categoryExists {
		fd.CategoryID = 0
		fd.Errors["category"] = "Выберите категорию из списка"
	}

	if fd.HasErrors() {
		return models.Expense{}, fd
	}
	return models.Expense{
		Amount:      amount,
		Description: fd.Description,
		Date:        date,
		CategoryID:  categoryID,
	}, fd
}
