package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/thiagoa261/container-control/internal/store"
)

func TestTokenIsFoundOnlyByItsFullValue(t *testing.T) {
	f := newTwoFactorFixture(t)
	f.enable()

	ctx := context.Background()
	tokens := NewTokens(f.db)

	raw, err := tokens.Create(ctx, f.user().ID, "notebook", true)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(raw, "cc_") || len(raw) < 40 {
		t.Errorf("token = %q", raw)
	}

	token, err := tokens.Find(ctx, raw)
	if err != nil || token.Name != "notebook" || !token.FullAccess || token.Username != "ana" {
		t.Errorf("token = %+v, erro = %v", token, err)
	}

	for _, wrong := range []string{"", "cc_", raw[:len(raw)-1], hashToken(raw)} {
		if _, err := tokens.Find(ctx, wrong); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%q: erro = %v", wrong, err)
		}
	}
}

func TestTokenNamesAreUnique(t *testing.T) {
	f := newTwoFactorFixture(t)
	f.enable()

	ctx := context.Background()
	tokens := NewTokens(f.db)

	if _, err := tokens.Create(ctx, f.user().ID, "notebook", false); err != nil {
		t.Fatal(err)
	}

	if _, err := tokens.Create(ctx, f.user().ID, "notebook", false); !errors.Is(err, store.ErrTokenExists) {
		t.Errorf("erro = %v", err)
	}
}

func TestTokenRemembersTheLastUse(t *testing.T) {
	f := newTwoFactorFixture(t)
	f.enable()

	ctx := context.Background()
	tokens := NewTokens(f.db)
	tokens.now = func() time.Time { return f.now }

	raw, _ := tokens.Create(ctx, f.user().ID, "notebook", false)

	list, err := f.db.Tokens(ctx, f.user().ID)
	if err != nil || len(list) != 1 || list[0].LastUsedAt != nil {
		t.Fatalf("tokens = %+v, erro = %v", list, err)
	}

	f.now = f.now.Add(time.Hour)
	if _, err := tokens.Find(ctx, raw); err != nil {
		t.Fatal(err)
	}

	list, _ = f.db.Tokens(ctx, f.user().ID)
	if list[0].LastUsedAt == nil || !list[0].LastUsedAt.Equal(f.now) {
		t.Errorf("último uso = %v", list[0].LastUsedAt)
	}
}

func TestRevokedTokensStopWorking(t *testing.T) {
	f := newTwoFactorFixture(t)
	f.enable()

	ctx := context.Background()
	tokens := NewTokens(f.db)

	first, _ := tokens.Create(ctx, f.user().ID, "um", true)
	second, _ := tokens.Create(ctx, f.user().ID, "dois", true)
	token, _ := tokens.Find(ctx, first)

	if err := f.db.DeleteToken(ctx, f.user().ID+1, token.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("outro usuário revogou o token: %v", err)
	}

	if err := f.db.DeleteToken(ctx, f.user().ID, token.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := tokens.Find(ctx, first); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("token revogado: %v", err)
	}

	if err := f.db.DisableTwoFactor(ctx, f.user().ID); err != nil {
		t.Fatal(err)
	}

	if _, err := tokens.Find(ctx, second); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("desligar o dois fatores deveria revogar os tokens: %v", err)
	}
}
