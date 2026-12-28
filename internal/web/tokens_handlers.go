package web

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/thiagoa261/container-control/internal/store"
	"github.com/thiagoa261/container-control/internal/web/views"
)

const maxTokenName = 40

func (s *server) newToken(w http.ResponseWriter, r *http.Request) {
	if !s.requireTwoFactor(w, r) {
		return
	}

	s.render(w, r, http.StatusOK, views.NewTokenDialog(views.TokenForm{Access: "read"}))
}

func (s *server) createToken(w http.ResponseWriter, r *http.Request) {
	if !s.requireTwoFactor(w, r) {
		return
	}

	user := currentUser(r.Context())
	form := views.TokenForm{Name: strings.TrimSpace(r.FormValue("name")), Access: r.FormValue("access")}

	message, err := s.checkToken(r, user, form)

	// O código vale uma vez só, então fica para depois do resto estar certo.
	if err == nil && message == "" {
		message, err = s.checkCode(r, user)
	}

	if err != nil {
		s.fail(w, err)
		return
	}

	if message != "" {
		form.Error = message
		s.render(w, r, http.StatusUnprocessableEntity, views.NewTokenDialog(form))

		return
	}

	token, err := s.tokens.Create(r.Context(), user.ID, form.Name, form.Access == "full")
	if err != nil {
		s.fail(w, err)
		return
	}

	slog.Info("token de MCP gerado", "usuario", user.Username, "token", form.Name)
	w.Header().Set("HX-Trigger", "account-changed")
	s.render(w, r, http.StatusOK, views.TokenDialog(views.NewConnection(s.mcpAddress(r), token)))
}

// checkToken devolve a mensagem para a tela quando o formulário não pode ser aceito.
func (s *server) checkToken(r *http.Request, user store.User, form views.TokenForm) (string, error) {
	if form.Name == "" || utf8.RuneCountInString(form.Name) > maxTokenName {
		return "Dê um nome de até 40 caracteres.", nil
	}

	if form.Access != "read" && form.Access != "full" {
		return "Escolha o que o token pode fazer.", nil
	}

	existing, err := s.Store.Tokens(r.Context(), user.ID)
	if err != nil {
		return "", err
	}

	for _, token := range existing {
		if token.Name == form.Name {
			return "Já existe um token com este nome.", nil
		}
	}

	return "", nil
}

func (s *server) confirmRevokeToken(w http.ResponseWriter, r *http.Request) {
	token, err := s.Store.Token(r.Context(), currentUser(r.Context()).ID, tokenID(r))
	if err != nil {
		s.failToken(w, r, err)
		return
	}

	s.render(w, r, http.StatusOK, views.RevokeTokenDialog(token))
}

func (s *server) revokeToken(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r.Context())

	if err := s.Store.DeleteToken(r.Context(), user.ID, tokenID(r)); err != nil {
		s.failToken(w, r, err)
		return
	}

	slog.Info("token de MCP revogado", "usuario", user.Username)
	w.Header().Set("HX-Trigger", "account-changed")
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) failToken(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrNotFound) {
		s.render(w, r, http.StatusNotFound, views.Notice("Este token não existe mais"))
		return
	}

	s.fail(w, err)
}

func (s *server) requireTwoFactor(w http.ResponseWriter, r *http.Request) bool {
	if currentUser(r.Context()).TwoFactor() {
		return true
	}

	s.render(w, r, http.StatusConflict, views.Notice("Ligue o login em dois fatores para gerar um token"))

	return false
}

func (s *server) mcpAddress(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}

	ip := net.ParseIP(host)
	local := host == "localhost" || ip != nil && ip.IsLoopback()

	if s.CookieSecure && !local {
		return "https://" + r.Host + "/mcp"
	}

	return "http://" + r.Host + "/mcp"
}

func tokenID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)

	return id
}
