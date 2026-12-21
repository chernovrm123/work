package handlers

import (
	"log"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"prosto-prosto/internal/models"
)

// Максимальный размер тела запроса. Форма трат занимает считанные байты,
// поэтому мегабайта с запасом хватает; больше может прислать только злоумышленник или ошибка.
const maxBodyBytes = 1 << 20

// ---------- запоминание статуса ответа ----------

// statusRecorder оборачивает http.ResponseWriter и запоминает код ответа:
// стандартный ResponseWriter не позволяет узнать, какой статус уже отправлен.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.wroteHeader {
		return // как и в net/http, повторный вызов игнорируется
	}
	s.status = code
	s.wroteHeader = true
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if !s.wroteHeader {
		s.WriteHeader(http.StatusOK) // Write без WriteHeader означает статус 200
	}
	return s.ResponseWriter.Write(b)
}

// Unwrap позволяет стандартной библиотеке добраться до настоящего ResponseWriter.
func (s *statusRecorder) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}

// ---------- middleware ----------

// logRequests пишет в лог метод, адрес, статус и время выполнения каждого запроса.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(rec, r)

		log.Printf("%s %s %d %s",
			r.Method, r.URL.RequestURI(), rec.status, time.Since(start).Round(time.Microsecond))
	})
}

// recoverPanic перехватывает панику в обработчике: вместо падения всего сервера
// пользователь получает страницу 500, а подробности и стек вызовов попадают в лог.
// (net/http и сам перехватывает панику, но лишь обрывает соединение и не показывает страницу.)
func (a *App) recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			p := recover()
			if p == nil {
				return
			}
			// Эту "панику" net/http использует сам, чтобы тихо оборвать ответ. Не мешаем.
			if p == http.ErrAbortHandler {
				panic(p)
			}

			log.Printf("ПАНИКА: %v (%s %s)\n%s", p, r.Method, r.URL.RequestURI(), debug.Stack())

			// Если часть ответа уже отправлена, статус изменить нельзя.
			if rec, ok := w.(*statusRecorder); ok && rec.wroteHeader {
				return
			}

			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeError(w, http.StatusInternalServerError, "Внутренняя ошибка сервера")
				return
			}

			// Пользователь в контексте остался во внутренней копии запроса,
			// поэтому для шапки страницы ищем его по cookie ещё раз.
			if u, ok := a.sessionUser(r); ok {
				r = r.WithContext(withUser(r.Context(), u))
			}
			a.renderErrorPage(w, r, http.StatusInternalServerError, "500")
		}()

		next.ServeHTTP(w, r)
	})
}

// limitBody ограничивает размер тела запроса: слишком большая форма
// приведёт к ошибке чтения, а не к расходу памяти сервера.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		next.ServeHTTP(w, r)
	})
}

// sessionUser ищет вошедшего пользователя по cookie. Любая ошибка означает "гость":
// эта функция вызывается, когда что-то уже пошло не так, и ей нельзя ломать ответ ещё сильнее.
func (a *App) sessionUser(r *http.Request) (models.User, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return models.User{}, false
	}
	user, err := a.sessions.GetUser(c.Value)
	if err != nil {
		return models.User{}, false
	}
	return user, true
}
