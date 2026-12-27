package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"time"

	"github.com/thiagoa261/container-control/internal/store"
)

const SessionDuration = 12 * time.Hour

type Sessions struct {
	store *store.Store
	Now   func() time.Time
}

func NewSessions(s *store.Store) *Sessions {
	return &Sessions{store: s, Now: time.Now}
}

func (s *Sessions) Create(ctx context.Context, userID int64) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}

	token := base64.RawURLEncoding.EncodeToString(raw)
	return token, s.store.CreateSession(ctx, hashToken(token), userID, s.Now().Add(SessionDuration))
}

func (s *Sessions) User(ctx context.Context, token string) (store.User, error) {
	return s.store.SessionUser(ctx, hashToken(token), s.Now())
}

func (s *Sessions) Delete(ctx context.Context, token string) error {
	return s.store.DeleteSession(ctx, hashToken(token))
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
