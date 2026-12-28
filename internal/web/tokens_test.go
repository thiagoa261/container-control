package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/thiagoa261/container-control/internal/auth"
)

func TestTokensNeedTwoFactor(t *testing.T) {
	app, _, cookie := newContainersApp(t)

	if page := app.request(http.MethodGet, "/account", cookie).Body.String(); strings.Contains(page, "Gerar token") {
		t.Error("ofereceu o token sem o dois fatores")
	}

	if w := app.request(http.MethodGet, "/account/tokens/new", cookie); w.Code != http.StatusConflict {
		t.Errorf("formulário: status = %d", w.Code)
	}

	form := url.Values{"name": {"notebook"}, "access": {"full"}, "code": {"000000"}}
	if w := app.submit(http.MethodPost, "/account/tokens", cookie, form); w.Code != http.StatusConflict {
		t.Errorf("criação: status = %d", w.Code)
	}
}

func TestGenerateAndRevokeAToken(t *testing.T) {
	app, _, cookie := newContainersApp(t)
	_, recovery := enableTwoFactor(t, app, cookie)

	form := url.Values{"name": {" notebook "}, "access": {"read"}, "code": {"000000"}}
	w := app.submit(http.MethodPost, "/account/tokens", cookie, form)
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), `value="notebook"`) {
		t.Fatalf("código errado: status = %d, tela = %s", w.Code, w.Body)
	}

	form.Set("code", recovery[0])
	w = app.submit(http.MethodPost, "/account/tokens", cookie, form)
	raw := regexp.MustCompile(`cc_[\w-]{43}`).FindString(w.Body.String())

	if w.Code != http.StatusOK || raw == "" || !strings.Contains(w.Body.String(), "data-keep-open") {
		t.Fatalf("status = %d, tela = %s", w.Code, w.Body)
	}

	if !strings.Contains(w.Body.String(), "https://example.com/mcp") {
		t.Error("a tela não mostra o endereço do MCP")
	}

	token, err := auth.NewTokens(app.db).Find(t.Context(), raw)
	if err != nil || token.Name != "notebook" || token.FullAccess {
		t.Fatalf("token = %+v, erro = %v", token, err)
	}

	page := app.request(http.MethodGet, "/account", cookie).Body.String()
	if !strings.Contains(page, "notebook") || !strings.Contains(page, "Só leitura") || strings.Contains(page, raw) {
		t.Error("a lista não mostra o token como deveria")
	}

	path := regexp.MustCompile(`/account/tokens/\d+/revoke`).FindString(page)
	if w := app.request(http.MethodGet, path, cookie); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "notebook") {
		t.Errorf("confirmação: status = %d", w.Code)
	}

	path = strings.TrimSuffix(path, "/revoke")
	if w := app.request(http.MethodDelete, path, cookie); w.Code != http.StatusNoContent {
		t.Errorf("revogar: status = %d", w.Code)
	}

	if _, err := auth.NewTokens(app.db).Find(t.Context(), raw); err == nil {
		t.Error("o token revogado ainda vale")
	}

	if w := app.request(http.MethodDelete, path, cookie); w.Code != http.StatusNotFound {
		t.Errorf("revogar de novo: status = %d", w.Code)
	}
}

// Um nome ruim é recusado antes de gastar o código, que só vale uma vez.
func TestInvalidTokenKeepsTheCode(t *testing.T) {
	app, _, cookie := newContainersApp(t)
	_, recovery := enableTwoFactor(t, app, cookie)

	if _, err := auth.NewTokens(app.db).Create(t.Context(), app.userID, "repetido", true); err != nil {
		t.Fatal(err)
	}

	for _, form := range []url.Values{
		{"name": {" "}, "access": {"read"}},
		{"name": {strings.Repeat("á", 41)}, "access": {"read"}},
		{"name": {"repetido"}, "access": {"read"}},
		{"name": {"novo"}, "access": {"tudo"}},
		{"name": {"novo"}},
	} {
		form.Set("code", recovery[0])

		if w := app.submit(http.MethodPost, "/account/tokens", cookie, form); w.Code != http.StatusUnprocessableEntity {
			t.Errorf("%v: status = %d", form, w.Code)
		}
	}

	form := url.Values{"name": {strings.Repeat("á", 40)}, "access": {"full"}, "code": {recovery[0]}}
	if w := app.submit(http.MethodPost, "/account/tokens", cookie, form); w.Code != http.StatusOK {
		t.Errorf("o código foi gasto à toa: status = %d", w.Code)
	}
}
