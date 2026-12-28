package web

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/thiagoa261/container-control/internal/auth"
	"github.com/thiagoa261/container-control/internal/store"
	"github.com/thiagoa261/container-control/internal/web/views"
)

const (
	challengeCookieName = "cc_login"

	wrongCode       = "Código incorreto ou já usado. Espere o próximo e tente de novo."
	unreadableKey   = "O painel não consegue ler a chave do app: a ENCRYPTION_KEY mudou. Volte a chave antiga no .env ou use um código de recuperação."
	tooManyAttempts = "Muitas tentativas. Espere alguns minutos e tente de novo."
)

// challengedUser devolve quem já acertou a senha e está na etapa do código.
func (s *server) challengedUser(r *http.Request) (store.User, string, bool) {
	cookie, err := r.Cookie(challengeCookieName)
	if err != nil {
		return store.User{}, "", false
	}

	id, ok := s.challenges.UserID(cookie.Value)
	if !ok {
		return store.User{}, "", false
	}

	user, err := s.Store.User(r.Context(), id)

	return user, cookie.Value, err == nil && user.TwoFactor()
}

func (s *server) loginCodePage(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.challengedUser(r); !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	s.render(w, r, http.StatusOK, views.LoginCode(""))
}

func (s *server) loginCode(w http.ResponseWriter, r *http.Request) {
	user, challenge, ok := s.challengedUser(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	message, err := s.checkCode(r, user)
	if err != nil {
		s.fail(w, err)
		return
	}

	if message != "" {
		status := http.StatusUnauthorized
		if message == tooManyAttempts {
			status = http.StatusTooManyRequests
		}

		s.render(w, r, status, views.LoginCode(message))

		return
	}

	s.challenges.Delete(challenge)
	s.setCookie(w, challengeCookieName, "", -1)
	s.openSession(w, r, user)
}

// checkCode devolve a mensagem para a tela quando o código não é aceito.
func (s *server) checkCode(r *http.Request, user store.User) (string, error) {
	// O limite é por usuário: seis dígitos não resistem a tentativas de muitos endereços.
	if !s.codeLimiter.Allow(strconv.FormatInt(user.ID, 10)) {
		return tooManyAttempts, nil
	}

	err := s.twoFactor.Verify(r.Context(), user, r.FormValue("code"))
	if errors.Is(err, auth.ErrWrongCode) {
		return wrongCode, nil
	}

	if errors.Is(err, auth.ErrUnreadableSecret) {
		slog.Error("não foi possível conferir o código", "erro", err)
		return unreadableKey, nil
	}

	return "", err
}

func (s *server) accountPage(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r.Context())

	left, err := s.Store.RecoveryCodesLeft(r.Context(), user.ID)
	if err != nil {
		s.fail(w, err)
		return
	}

	tokens, err := s.Store.Tokens(r.Context(), user.ID)
	if err != nil {
		s.fail(w, err)
		return
	}

	s.render(w, r, http.StatusOK, views.Account(views.AccountData{
		Shell:         s.shell(r, "/account"),
		TwoFactor:     user.TwoFactor(),
		RecoveryCodes: left,
		Tokens:        tokens,
		Now:           time.Now(),
	}))
}

func (s *server) newTwoFactor(w http.ResponseWriter, r *http.Request) {
	s.showTwoFactorForm(w, r, http.StatusOK, auth.NewSecret(), "")
}

func (s *server) showTwoFactorForm(w http.ResponseWriter, r *http.Request, status int, secret, message string) {
	address := auth.SecretURL(secret, s.ServerName, currentUser(r.Context()).Username)

	code, err := views.NewQRCode(address)
	if err != nil {
		s.fail(w, err)
		return
	}

	s.render(w, r, status, views.EnableTwoFactorDialog(views.TwoFactorForm{Secret: secret, QR: code, Error: message}))
}

func (s *server) enableTwoFactor(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r.Context())

	// Trocar a chave exige desligar antes, e desligar pede um código.
	if user.TwoFactor() {
		s.render(w, r, http.StatusConflict, views.Notice("O login em dois fatores já está ligado"))
		return
	}

	session, err := r.Cookie(sessionCookieName)
	if err != nil {
		s.fail(w, err)
		return
	}

	secret := r.FormValue("secret")

	codes, err := s.twoFactor.Enable(r.Context(), user, secret, r.FormValue("code"), session.Value)
	if errors.Is(err, auth.ErrWrongCode) {
		s.showTwoFactorForm(w, r, http.StatusUnprocessableEntity, secret, "Código incorreto. Confira se a hora do celular está certa.")
		return
	}

	if err != nil {
		s.fail(w, err)
		return
	}

	slog.Info("login em dois fatores ligado", "usuario", user.Username)
	w.Header().Set("HX-Trigger", "account-changed")
	s.render(w, r, http.StatusOK, views.RecoveryCodesDialog(codes))
}

func (s *server) confirmDisableTwoFactor(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, views.DisableTwoFactorDialog(""))
}

func (s *server) disableTwoFactor(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r.Context())

	message, err := s.checkCode(r, user)
	if err != nil {
		s.fail(w, err)
		return
	}

	if message != "" {
		s.render(w, r, http.StatusUnprocessableEntity, views.DisableTwoFactorDialog(message))
		return
	}

	if err := s.Store.DisableTwoFactor(r.Context(), user.ID); err != nil {
		s.fail(w, err)
		return
	}

	slog.Info("login em dois fatores desligado", "usuario", user.Username)
	w.Header().Set("HX-Trigger", "account-changed")
	w.WriteHeader(http.StatusNoContent)
}
