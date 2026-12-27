package main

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
	"github.com/thiagoa261/container-control/internal/store"
)

func TestHealthcheck(t *testing.T) {
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			t.Errorf("caminho = %s", r.URL.Path)
		}

		w.WriteHeader(status)
	}))
	defer server.Close()

	address, _ := url.Parse(server.URL)
	t.Setenv("PORT", address.Port())

	if err := run([]string{"healthcheck"}); err != nil {
		t.Errorf("painel no ar: %v", err)
	}

	status = http.StatusInternalServerError
	if err := run([]string{"healthcheck"}); err == nil {
		t.Error("painel com erro passou na verificação")
	}
}

func TestDisableTwoFactorCommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "painel.db")
	t.Setenv("DB_PATH", path)
	t.Setenv("ADMIN_USER", "ana")
	t.Setenv("ADMIN_PASSWORD", "uma senha comprida")
	t.Setenv("ENCRYPTION_KEY", strings.Repeat("ab", 32))

	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx := context.Background()
	if err := db.SetUser(ctx, "ana", "x"); err != nil {
		t.Fatal(err)
	}

	user, _ := db.UserByName(ctx, "ana")
	secret := auth.NewSecret()
	if _, err := auth.NewTwoFactor(db, [32]byte{}).Enable(ctx, user, secret, auth.Code(secret, time.Now()), ""); err != nil {
		t.Fatal(err)
	}

	if err := run([]string{"disable-2fa"}); err != nil {
		t.Fatal(err)
	}

	if user, _ := db.UserByName(ctx, "ana"); user.TwoFactor() {
		t.Error("o dois fatores continua ligado")
	}
}
