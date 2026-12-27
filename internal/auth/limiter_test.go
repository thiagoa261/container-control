package auth

import (
	"testing"
	"time"
)

func TestLimiterBlocksTheSixthAttemptInAMinute(t *testing.T) {
	now := time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)
	limiter := NewLimiter(5, time.Minute)
	limiter.now = func() time.Time { return now }

	for i := range 5 {
		if !limiter.Allow("10.0.0.1") {
			t.Fatalf("tentativa %d bloqueada", i+1)
		}
	}

	if limiter.Allow("10.0.0.1") {
		t.Error("a sexta tentativa deveria ser bloqueada")
	}

	if !limiter.Allow("10.0.0.2") {
		t.Error("outro IP não deveria ser afetado")
	}

	now = now.Add(time.Minute)
	if !limiter.Allow("10.0.0.1") {
		t.Error("deveria liberar depois de um minuto")
	}

	if len(limiter.attempts) != 1 {
		t.Errorf("IPs antigos continuam na memória: %d", len(limiter.attempts))
	}
}
