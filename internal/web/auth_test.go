package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thiagoa261/container-control/internal/auth"
	"github.com/thiagoa261/container-control/internal/containers"
	"github.com/thiagoa261/container-control/internal/store"
)

const testPassword = "senha-de-teste-longa"

type testApp struct {
	http.Handler
	db       *store.Store
	sessions *auth.Sessions
	userID   int64
}

func newTestApp(t *testing.T, change ...func(*Deps)) *testApp {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "painel.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })
	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		t.Fatal(err)
	}

	if err := db.SetUser(context.Background(), "thiago", hash); err != nil {
		t.Fatal(err)
	}

	user, err := db.UserByName(context.Background(), "thiago")
	if err != nil {
		t.Fatal(err)
	}

	deps := Deps{Store: db, Sessions: auth.NewSessions(db), CookieSecure: true, ServerName: "Servidor", Location: time.UTC, Containers: containers.New(&fakeEngine{}, db)}
	for _, c := range change {
		c(&deps)
	}

	return &testApp{Handler: NewServer(deps), db: db, sessions: deps.Sessions, userID: user.ID}
}

func (a *testApp) send(r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	return w
}

func (a *testApp) login(username, password string, headers ...string) *httptest.ResponseRecorder {
	form := url.Values{"username": {username}, "password": {password}}
	r := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}

	return a.send(r)
}

func sessionCookie(t *testing.T, w *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == "cc_session" {
			return c
		}
	}

	t.Fatal("cookie cc_session ausente")
	return nil
}

func TestPagesRequireLogin(t *testing.T) {
	app := newTestApp(t)

	w := app.send(httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/login" {
		t.Errorf("status = %d, Location = %q", w.Code, w.Header().Get("Location"))
	}

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("HX-Request", "true")
	w = app.send(r)
	if w.Code != http.StatusUnauthorized || w.Header().Get("HX-Redirect") != "/login" {
		t.Errorf("HTMX: status = %d, HX-Redirect = %q", w.Code, w.Header().Get("HX-Redirect"))
	}
}

func TestLoginCreatesAProtectedSession(t *testing.T) {
	app := newTestApp(t)
	w := app.login("thiago", testPassword)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Fatalf("status = %d, Location = %q", w.Code, w.Header().Get("Location"))
	}

	cookie := sessionCookie(t, w)
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie sem proteção: %+v", cookie)
	}

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(cookie)
	if w := app.send(r); w.Code != http.StatusOK {
		t.Errorf("com sessão: status = %d", w.Code)
	}

	if _, err := app.db.SessionUser(context.Background(), cookie.Value, time.Now()); err == nil {
		t.Error("o token foi guardado em texto puro")
	}
}

func TestLoginFailuresLookTheSame(t *testing.T) {
	app := newTestApp(t)
	for _, username := range []string{"thiago", "ninguem"} {
		w := app.login(username, "senha errada")
		if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "Usuário ou senha incorretos") {
			t.Errorf("%s: status = %d", username, w.Code)
		}
	}
}

func TestLoginIsRateLimitedByIP(t *testing.T) {
	app := newTestApp(t, func(d *Deps) { d.TrustProxy = true })
	for range 5 {
		app.login("ninguem", "x", "X-Forwarded-For", "9.9.9.9, 1.1.1.1")
	}

	if w := app.login("thiago", testPassword, "X-Forwarded-For", "8.8.8.8, 1.1.1.1"); w.Code != http.StatusTooManyRequests {
		t.Errorf("sexta tentativa: status = %d", w.Code)
	}

	if w := app.login("thiago", testPassword, "X-Forwarded-For", "1.1.1.1, 2.2.2.2"); w.Code != http.StatusSeeOther {
		t.Errorf("outro IP: status = %d", w.Code)
	}
}

func TestForwardedHeaderIsIgnoredWithoutProxy(t *testing.T) {
	app := newTestApp(t)
	for range 5 {
		app.login("ninguem", "x", "X-Forwarded-For", "1.1.1.1")
	}

	if w := app.login("thiago", testPassword, "X-Forwarded-For", "2.2.2.2"); w.Code != http.StatusTooManyRequests {
		t.Errorf("status = %d", w.Code)
	}
}

func TestLogoutEndsTheSession(t *testing.T) {
	app := newTestApp(t)
	cookie := sessionCookie(t, app.login("thiago", testPassword))

	r := httptest.NewRequest(http.MethodPost, "/logout", nil)
	r.AddCookie(cookie)
	if w := app.send(r); w.Code != http.StatusSeeOther {
		t.Fatalf("logout: status = %d", w.Code)
	}

	r = httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(cookie)
	if w := app.send(r); w.Header().Get("Location") != "/login" {
		t.Error("o cookie antigo ainda entra")
	}
}

func TestExpiredSessionAndPasswordChangeEndAccess(t *testing.T) {
	app := newTestApp(t)
	ctx := context.Background()
	token, err := app.sessions.Create(ctx, app.userID)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := app.sessions.User(ctx, token); err != nil {
		t.Fatal(err)
	}

	app.sessions.Now = func() time.Time { return time.Now().Add(12*time.Hour + time.Second) }
	if _, err := app.sessions.User(ctx, token); err == nil {
		t.Error("sessão vencida aceita")
	}

	app.sessions.Now = time.Now
	if err := app.db.SetUser(ctx, "thiago", "novo"); err != nil {
		t.Fatal(err)
	}

	if _, err := app.sessions.User(ctx, token); err == nil {
		t.Error("trocar a senha deveria encerrar as sessões")
	}
}

func TestCrossSitePostIsRefused(t *testing.T) {
	app := newTestApp(t)
	if w := app.login("thiago", testPassword, "Sec-Fetch-Site", "cross-site"); w.Code != http.StatusForbidden {
		t.Errorf("status = %d", w.Code)
	}
}
