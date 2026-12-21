package handlers

import (
	"bytes"
	"context"
	"log"
	"net/http"

	"prosto-prosto/internal/models"
)

// withUser кладёт пользователя в контекст так же, как это делает loadUser.
func withUser(ctx context.Context, u models.User) context.Context {
	return context.WithValue(ctx, userKey{}, u)
}

// renderErrorPage показывает страницу ошибки (шаблоны 404.html и 500.html).
// Если не получилось и это, отвечаем простым текстом: страница ошибки не должна
// сама вызывать ошибку (и бесконечную рекурсию).
func (a *App) renderErrorPage(w http.ResponseWriter, r *http.Request, status int, page string) {
	t, ok := a.templates[page]
	if !ok {
		log.Printf("шаблон страницы ошибки %q не найден", page)
		http.Error(w, http.StatusText(status), status)
		return
	}

	view := pageView{}
	if u, ok := userFromContext(r.Context()); ok {
		view.User = &u
	}

	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", view); err != nil {
		log.Printf("рендер страницы ошибки %q: %v", page, err)
		http.Error(w, http.StatusText(status), status)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

// notFound отвечает страницей 404.
func (a *App) notFound(w http.ResponseWriter, r *http.Request) {
	a.renderErrorPage(w, r, http.StatusNotFound, "404")
}
