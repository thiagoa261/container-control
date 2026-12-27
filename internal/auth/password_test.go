package auth

import (
	"strings"
	"testing"
)

func TestPasswordRoundTrip(t *testing.T) {
	first, err := HashPassword("uma senha comprida")
	if err != nil {
		t.Fatal(err)
	}

	second, err := HashPassword("uma senha comprida")
	if err != nil {
		t.Fatal(err)
	}

	if first == second {
		t.Error("dois hashes da mesma senha deveriam ser diferentes")
	}

	if !strings.HasPrefix(first, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Errorf("parâmetros ausentes do hash: %s", first)
	}

	if !VerifyPassword(first, "uma senha comprida") {
		t.Error("a senha certa foi recusada")
	}

	if VerifyPassword(first, "outra senha comprida") {
		t.Error("a senha errada foi aceita")
	}
}

func TestVerifyPasswordRejectsMalformedHash(t *testing.T) {
	for _, hash := range []string{"", "abc", "$argon2id$v=19$m=0,t=0,p=0$$", "$argon2id$v=19$m=65536,t=3,p=2$%%$%%"} {
		if VerifyPassword(hash, "") {
			t.Errorf("hash inválido aceito: %q", hash)
		}
	}
}
