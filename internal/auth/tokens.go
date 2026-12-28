package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"time"

	"github.com/thiagoa261/container-control/internal/store"
)

const (
	// O prefixo ajuda a reconhecer um token do painel que vazou em algum arquivo.
	tokenPrefix = "cc_"

	// Uma IA faz várias chamadas seguidas; gravar cada uma não acrescenta nada.
	lastUseInterval = time.Minute
)

// Tokens cuida dos acessos por MCP. O banco guarda só o hash de cada um.
type Tokens struct {
	store *store.Store
	now   func() time.Time
}

func NewTokens(db *store.Store) *Tokens {
	return &Tokens{store: db, now: time.Now}
}

// Create devolve o token, que não dá para ler de novo depois.
func (t *Tokens) Create(ctx context.Context, userID int64, name string, fullAccess bool) (string, error) {
	raw := make([]byte, 32)
	rand.Read(raw)

	token := tokenPrefix + base64.RawURLEncoding.EncodeToString(raw)

	return token, t.store.AddToken(ctx, userID, name, hashToken(token), fullAccess, t.now())
}

func (t *Tokens) Find(ctx context.Context, raw string) (store.Token, error) {
	token, err := t.store.TokenByHash(ctx, hashToken(raw))
	if err != nil {
		return store.Token{}, err
	}

	now := t.now()
	if token.LastUsedAt == nil || now.Sub(*token.LastUsedAt) >= lastUseInterval {
		err = t.store.TouchToken(ctx, token.ID, now)
	}

	return token, err
}
