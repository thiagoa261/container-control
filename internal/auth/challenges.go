package auth

import (
	"crypto/rand"
	"sync"
	"time"
)

const ChallengeDuration = 5 * time.Minute

type challenge struct {
	userID    int64
	expiresAt time.Time
}

// Challenges guarda quem já acertou a senha e ainda precisa informar o código.
// Fica só na memória: se o painel reiniciar, a pessoa digita a senha de novo.
type Challenges struct {
	now func() time.Time

	mu   sync.Mutex
	open map[string]challenge
}

func NewChallenges() *Challenges {
	return &Challenges{now: time.Now, open: map[string]challenge{}}
}

func (c *Challenges) Create(userID int64) string {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	for token, item := range c.open {
		if !now.Before(item.expiresAt) {
			delete(c.open, token)
		}
	}

	token := rand.Text()
	c.open[token] = challenge{userID: userID, expiresAt: now.Add(ChallengeDuration)}

	return token
}

func (c *Challenges) UserID(token string) (int64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	item, found := c.open[token]
	if !found || !c.now().Before(item.expiresAt) {
		return 0, false
	}

	return item.userID, true
}

func (c *Challenges) Delete(token string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.open, token)
}
