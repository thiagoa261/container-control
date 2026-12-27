package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/thiagoa261/container-control/internal/auth"
)

// enableTwoFactor liga o dois fatores pela tela e devolve a chave e os códigos de recuperação.
func enableTwoFactor(t *testing.T, app *testApp, cookie *http.Cookie) (string, []string) {
	t.Helper()

	dialog := app.request(http.MethodGet, "/account/two-factor/new", cookie).Body.String()
	match := regexp.MustCompile(`name="secret" value="([A-Z2-7]+)"`).FindStringSubmatch(dialog)
	if match == nil || !strings.Contains(dialog, "<svg") {
		t.Fatalf("diálogo = %s", dialog)
	}

	form := url.Values{"secret": {match[1]}, "code": {auth.Code(match[1], time.Now())}}
	w := app.submit(http.MethodPost, "/account/two-factor", cookie, form)

	codes := regexp.MustCompile(`\d{5}-\d{5}`).FindAllString(w.Body.String(), -1)
	if w.Code != http.StatusOK || len(codes) != 8 {
		t.Fatalf("status = %d, códigos = %v", w.Code, codes)
	}

	return match[1], codes
}

func (a *testApp) sendCode(code string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/login/code", strings.NewReader(url.Values{"code": {code}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	for _, c := range cookies {
		r.AddCookie(c)
	}

	return a.send(r)
}

func cookieNamed(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name && c.MaxAge >= 0 {
			return c
		}
	}

	return nil
}

func TestTwoFactorLogin(t *testing.T) {
	app, _, cookie := newContainersApp(t)
	secret, recovery := enableTwoFactor(t, app, cookie)

	w := app.login("thiago", testPassword)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/login/code" {
		t.Fatalf("status = %d, Location = %q", w.Code, w.Header().Get("Location"))
	}

	if cookieNamed(w, sessionCookieName) != nil {
		t.Fatal("a senha sozinha abriu uma sessão")
	}

	pending := cookieNamed(w, challengeCookieName)
	if pending == nil || !pending.HttpOnly || !pending.Secure || pending.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie da etapa = %+v", pending)
	}

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: pending.Value})
	if w := app.send(r); w.Code != http.StatusSeeOther {
		t.Error("o cookie da etapa vale como sessão")
	}

	if w := app.sendCode("000", pending); w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "Código incorreto") {
		t.Errorf("código errado: status = %d", w.Code)
	}

	// O código atual já foi gasto ao ligar.
	w = app.sendCode(auth.Code(secret, time.Now().Add(30*time.Second)), pending)
	session := cookieNamed(w, sessionCookieName)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" || session == nil {
		t.Fatalf("código certo: status = %d", w.Code)
	}

	if w := app.request(http.MethodGet, "/", session); w.Code != http.StatusOK {
		t.Errorf("com sessão: status = %d", w.Code)
	}

	if w := app.sendCode(recovery[0], pending); w.Header().Get("Location") != "/login" {
		t.Error("a etapa deveria acabar depois do login")
	}

	pending = cookieNamed(app.login("thiago", testPassword), challengeCookieName)
	if w := app.sendCode(recovery[0], pending); cookieNamed(w, sessionCookieName) == nil {
		t.Errorf("código de recuperação: status = %d", w.Code)
	}
}

func TestTheCodeStepNeedsThePasswordFirst(t *testing.T) {
	app := newTestApp(t)

	if w := app.sendCode("123456"); w.Header().Get("Location") != "/login" {
		t.Errorf("POST: status = %d", w.Code)
	}

	if w := app.send(httptest.NewRequest(http.MethodGet, "/login/code", nil)); w.Header().Get("Location") != "/login" {
		t.Errorf("GET: status = %d", w.Code)
	}
}

func TestCodeAttemptsAreLimited(t *testing.T) {
	app, _, cookie := newContainersApp(t)
	secret, _ := enableTwoFactor(t, app, cookie)
	pending := cookieNamed(app.login("thiago", testPassword), challengeCookieName)

	for range 10 {
		app.sendCode("000000", pending)
	}

	if w := app.sendCode(auth.Code(secret, time.Now().Add(30*time.Second)), pending); w.Code != http.StatusTooManyRequests {
		t.Errorf("status = %d", w.Code)
	}
}

func TestEnableTwoFactorKeepsTheKeyAfterAWrongCode(t *testing.T) {
	app, _, cookie := newContainersApp(t)
	secret := auth.NewSecret()

	w := app.submit(http.MethodPost, "/account/two-factor", cookie, url.Values{"secret": {secret}, "code": {"000000"}})
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), secret) || !strings.Contains(w.Body.String(), "Código incorreto") {
		t.Errorf("status = %d, diálogo = %s", w.Code, w.Body)
	}
}

func TestEnablingTwiceIsRefused(t *testing.T) {
	app, _, cookie := newContainersApp(t)
	enableTwoFactor(t, app, cookie)

	secret := auth.NewSecret()
	form := url.Values{"secret": {secret}, "code": {auth.Code(secret, time.Now())}}

	if w := app.submit(http.MethodPost, "/account/two-factor", cookie, form); w.Code != http.StatusConflict {
		t.Errorf("status = %d", w.Code)
	}
}

func TestDisableTwoFactorNeedsACode(t *testing.T) {
	app, _, cookie := newContainersApp(t)
	_, recovery := enableTwoFactor(t, app, cookie)

	if page := app.request(http.MethodGet, "/account", cookie).Body.String(); !strings.Contains(page, "Restam 8 códigos") {
		t.Error("a página não mostra os códigos restantes")
	}

	w := app.submit(http.MethodPost, "/account/two-factor/disable", cookie, url.Values{"code": {"000000"}})
	if w.Code != http.StatusUnprocessableEntity {
		t.Errorf("código errado: status = %d", w.Code)
	}

	w = app.submit(http.MethodPost, "/account/two-factor/disable", cookie, url.Values{"code": {recovery[0]}})
	if w.Code != http.StatusNoContent {
		t.Errorf("código certo: status = %d", w.Code)
	}

	user, err := app.db.UserByName(context.Background(), "thiago")
	if err != nil || user.TwoFactor() {
		t.Errorf("continua ligado, erro = %v", err)
	}

	if w := app.login("thiago", testPassword); cookieNamed(w, sessionCookieName) == nil {
		t.Error("o login deveria voltar a pedir só a senha")
	}
}

func TestLoginExplainsWhenTheEncryptionKeyChanged(t *testing.T) {
	app, _, cookie := newContainersApp(t)
	secret, recovery := enableTwoFactor(t, app, cookie)

	app.Handler = NewServer(Deps{Store: app.db, Sessions: app.sessions, EncryptionKey: [32]byte{9}})
	pending := cookieNamed(app.login("thiago", testPassword), challengeCookieName)

	w := app.sendCode(auth.Code(secret, time.Now().Add(30*time.Second)), pending)
	if cookieNamed(w, sessionCookieName) != nil || !strings.Contains(w.Body.String(), "ENCRYPTION_KEY") {
		t.Errorf("status = %d, tela = %s", w.Code, w.Body)
	}

	if w := app.sendCode(recovery[0], pending); cookieNamed(w, sessionCookieName) == nil {
		t.Errorf("código de recuperação: status = %d", w.Code)
	}
}
