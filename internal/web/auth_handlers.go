package web

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"strings"

	"github.com/a-h/templ"

	"github.com/thiagoa261/container-control/internal/auth"
	"github.com/thiagoa261/container-control/internal/store"
	"github.com/thiagoa261/container-control/internal/web/views"
)

const sessionCookieName = "cc_session"

type userKey struct{}

func currentUser(ctx context.Context) store.User {
	user, _ := ctx.Value(userKey{}).(store.User)
	return user
}

func (s *server) requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err == nil {
			var user store.User
			if user, err = s.Sessions.User(r.Context(), cookie.Value); err == nil {
				w.Header().Set("Cache-Control", "no-store")
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, user)))
				return
			}
		}

		if r.Header.Get("HX-Request") == "true" {
			w.Header().Set("HX-Redirect", "/login")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		http.Redirect(w, r, "/login", http.StatusSeeOther)
	})
}

func (s *server) loginPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, views.Login(views.LoginData{ServerName: s.ServerName}))
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	username := strings.TrimSpace(r.FormValue("username"))
	refuse := func(status int, message string) {
		s.render(w, r, status, views.Login(views.LoginData{ServerName: s.ServerName, Username: username, Error: message}))
	}

	if !s.loginLimiter.Allow(s.clientIP(r)) {
		refuse(http.StatusTooManyRequests, "Muitas tentativas. Espere um minuto e tente de novo.")
		return
	}

	// Sem usuário, compara com um hash qualquer para o tempo de resposta não revelar quem existe.
	user, err := s.Store.UserByName(r.Context(), username)
	hash := user.PasswordHash
	if err != nil {
		hash = s.dummyHash()
	}

	s.passwordSlot <- struct{}{}
	valid := auth.VerifyPassword(hash, r.FormValue("password"))
	<-s.passwordSlot
	if err != nil || !valid {
		refuse(http.StatusUnauthorized, "Usuário ou senha incorretos")
		return
	}

	if user.TwoFactor() {
		s.setCookie(w, challengeCookieName, s.challenges.Create(user.ID), int(auth.ChallengeDuration.Seconds()))
		http.Redirect(w, r, "/login/code", http.StatusSeeOther)

		return
	}

	s.openSession(w, r, user)
}

func (s *server) openSession(w http.ResponseWriter, r *http.Request, user store.User) {
	token, err := s.Sessions.Create(r.Context(), user.ID)
	if err != nil {
		s.fail(w, err)
		return
	}

	s.setCookie(w, sessionCookieName, token, int(auth.SessionDuration.Seconds()))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		if err := s.Sessions.Delete(r.Context(), cookie.Value); err != nil {
			s.fail(w, err)
			return
		}
	}

	s.setCookie(w, sessionCookieName, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *server) setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteStrictMode,
	})
}

func (s *server) clientIP(r *http.Request) string {
	if s.TrustProxy {
		values := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		if ip := strings.TrimSpace(values[len(values)-1]); ip != "" {
			return ip
		}
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}

	return host
}

func (s *server) render(w http.ResponseWriter, r *http.Request, status int, component templ.Component) {
	templ.Handler(component, templ.WithStatus(status)).ServeHTTP(w, r)
}

func (s *server) fail(w http.ResponseWriter, err error) {
	slog.Error("falha ao atender o pedido", "erro", err)
	http.Error(w, "Erro interno", http.StatusInternalServerError)
}
