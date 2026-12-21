package handlers

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"prosto-prosto/internal/models"
	"prosto-prosto/internal/repository"
)

const (
	sessionCookie  = "session"
	sessionTTL     = 7 * 24 * time.Hour
	minPasswordLen = 8  // символов
	maxPasswordLen = 72 // байт: bcrypt не принимает пароли длиннее
)

// userKey — тип ключа для context. Собственный тип нужен, чтобы ключ
// не мог случайно совпасть с ключом из другого пакета.
type userKey struct{}

// userFromContext достаёт пользователя, которого туда положило middleware loadUser.
func userFromContext(ctx context.Context) (models.User, bool) {
	u, ok := ctx.Value(userKey{}).(models.User)
	return u, ok
}

// currentUser используется в обработчиках за requireAuth: пользователь там гарантированно есть.
func currentUser(r *http.Request) models.User {
	u, _ := userFromContext(r.Context())
	return u
}

// Данные для страниц входа и регистрации.
type authData struct {
	Email string
	Error string
}

// ---------- middleware ----------

// loadUser читает cookie, ищет сессию в базе и, если она действует,
// кладёт пользователя в контекст запроса. Без сессии запрос идёт дальше как гостевой.
func (a *App) loadUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
			user, err := a.sessions.GetUser(c.Value)
			switch {
			case err == nil:
				ctx := context.WithValue(r.Context(), userKey{}, user)
				r = r.WithContext(ctx)
			case errors.Is(err, repository.ErrNotFound):
				// Неизвестный или просроченный токен: считаем посетителя гостем.
			default:
				a.serverError(w, r, err)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// guest — страница, доступная всем (но с загруженным пользователем, если он вошёл).
func (a *App) guest(h http.HandlerFunc) http.Handler {
	return a.loadUser(h)
}

// protected — страница только для вошедших. Остальных отправляем на /login.
func (a *App) protected(h http.HandlerFunc) http.Handler {
	return a.loadUser(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := userFromContext(r.Context()); !ok {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		h(w, r)
	}))
}

// ---------- регистрация ----------

// GET /register
func (a *App) registerForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := userFromContext(r.Context()); ok {
		http.Redirect(w, r, "/expenses", http.StatusSeeOther)
		return
	}
	a.render(w, r, http.StatusOK, "register", authData{})
}

// POST /register
func (a *App) register(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Не удалось разобрать форму", http.StatusBadRequest)
		return
	}
	email := normalizeEmail(r.FormValue("email"))
	password := r.FormValue("password") // пароль НЕ обрезаем: пробелы в нём допустимы
	confirm := r.FormValue("password_confirm")

	fd := authData{Email: email}
	switch {
	case !validEmail(email):
		fd.Error = "Введите корректный email"
	case utf8.RuneCountInString(password) < minPasswordLen:
		fd.Error = "Пароль должен содержать не менее 8 символов"
	case len(password) > maxPasswordLen:
		fd.Error = "Пароль слишком длинный (не более 72 байт)"
	case password != confirm:
		fd.Error = "Пароли не совпадают"
	}
	if fd.Error != "" {
		a.render(w, r, http.StatusBadRequest, "register", fd)
		return
	}

	// Хэшируем пароль: в базу уходит только хэш. bcrypt сам добавляет случайную
	// "соль" и хранит её внутри хэша, поэтому у одинаковых паролей разные хэши.
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		a.serverError(w, r, err)
		return
	}

	existing, err := a.users.Count()
	if err != nil {
		a.serverError(w, r, err)
		return
	}

	user, err := a.users.Create(email, string(hash))
	if errors.Is(err, repository.ErrEmailTaken) {
		fd.Error = "Пользователь с таким email уже зарегистрирован"
		a.render(w, r, http.StatusConflict, "register", fd)
		return
	}
	if err != nil {
		a.serverError(w, r, err)
		return
	}

	// Траты, добавленные до появления авторизации, достаются первому пользователю.
	if existing == 0 {
		if _, err := a.expenses.AssignOrphans(user.ID); err != nil {
			a.serverError(w, r, err)
			return
		}
	}

	// После регистрации сразу входим в систему.
	if err := a.startSession(w, user.ID); err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/expenses", http.StatusSeeOther)
}

// ---------- вход и выход ----------

// GET /login
func (a *App) loginForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := userFromContext(r.Context()); ok {
		http.Redirect(w, r, "/expenses", http.StatusSeeOther)
		return
	}
	a.render(w, r, http.StatusOK, "login", authData{})
}

// POST /login
func (a *App) login(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Не удалось разобрать форму", http.StatusBadRequest)
		return
	}
	email := normalizeEmail(r.FormValue("email"))
	password := r.FormValue("password")

	user, err := a.users.GetByEmail(email)
	found := err == nil
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		a.serverError(w, r, err)
		return
	}

	// Пароль проверяем всегда, даже если пользователя нет (сравнивая с "пустышкой"):
	// иначе по времени ответа можно было бы узнать, зарегистрирован ли email.
	hash := a.dummyHash
	if found {
		hash = []byte(user.PasswordHash)
	}
	passwordOK := bcrypt.CompareHashAndPassword(hash, []byte(password)) == nil

	if !found || !passwordOK {
		// Одно и то же сообщение для обоих случаев: не подсказываем, что именно неверно.
		a.render(w, r, http.StatusUnauthorized, "login", authData{
			Email: email,
			Error: "Неверный email или пароль",
		})
		return
	}

	// Заодно чистим истёкшие сессии. Ошибка здесь не должна мешать входу.
	if err := a.sessions.DeleteExpired(); err != nil {
		log.Printf("ошибка: %v", err)
	}

	if err := a.startSession(w, user.ID); err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/expenses", http.StatusSeeOther)
}

// POST /logout — выход. Это POST, а не GET: ссылка "выйти" на чужом сайте
// не должна выбрасывать пользователя из системы.
func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := a.sessions.Delete(c.Value); err != nil {
			log.Printf("ошибка: %v", err)
		}
	}
	// Просим браузер удалить cookie (MaxAge < 0).
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   a.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// ---------- вспомогательное ----------

// startSession создаёт сессию в базе и отправляет браузеру cookie с её токеном.
func (a *App) startSession(w http.ResponseWriter, userID int) error {
	token, expires, err := a.sessions.Create(userID, sessionTTL)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:    sessionCookie,
		Value:   token,
		Path:    "/",
		Expires: expires,
		// HttpOnly: JavaScript страницы не может прочитать cookie (защита от кражи через XSS).
		HttpOnly: true,
		// SameSite=Lax: браузер не отправляет cookie с чужих сайтов при POST-запросах (защита от CSRF).
		SameSite: http.SameSiteLaxMode,
		// Secure: cookie отправляется только по HTTPS. Включается в .env (COOKIE_SECURE=true);
		// на http://localhost его включать нельзя, иначе вход перестанет работать.
		Secure: a.cookieSecure,
	})
	return nil
}

// newDummyHash создаёт хэш-"пустышку" для выравнивания времени входа несуществующего пользователя.
func newDummyHash() ([]byte, error) {
	return bcrypt.GenerateFromPassword([]byte("dummy-password"), bcrypt.DefaultCost)
}

func normalizeEmail(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func validEmail(s string) bool {
	if s == "" || len(s) > 254 {
		return false
	}
	addr, err := mail.ParseAddress(s)
	// ParseAddress принимает и вид "Имя <a@b.c>"; нам нужен только сам адрес.
	return err == nil && addr.Address == s
}
