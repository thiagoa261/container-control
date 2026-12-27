package auth

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thiagoa261/container-control/internal/store"
)

// Vetores da RFC 6238, com os seis últimos dígitos.
func TestCodeMatchesTheStandard(t *testing.T) {
	secret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

	for unix, want := range map[int64]string{
		59:          "287082",
		1111111109:  "081804",
		1234567890:  "005924",
		20000000000: "353130",
	} {
		if got := Code(secret, time.Unix(unix, 0)); got != want {
			t.Errorf("código em %d = %s, esperado %s", unix, got, want)
		}
	}
}

type twoFactorFixture struct {
	*TwoFactor
	t      *testing.T
	db     *store.Store
	secret string
	now    time.Time
}

func newTwoFactorFixture(t *testing.T) *twoFactorFixture {
	t.Helper()

	db, err := store.Open(filepath.Join(t.TempDir(), "painel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	if err := db.SetUser(context.Background(), "ana", "x"); err != nil {
		t.Fatal(err)
	}

	f := &twoFactorFixture{TwoFactor: NewTwoFactor(db, [32]byte{1}), t: t, db: db, secret: NewSecret(), now: time.Unix(1_800_000_000, 0)}
	f.Now = func() time.Time { return f.now }

	return f
}

func (f *twoFactorFixture) user() store.User {
	f.t.Helper()

	user, err := f.db.UserByName(context.Background(), "ana")
	if err != nil {
		f.t.Fatal(err)
	}

	return user
}

func (f *twoFactorFixture) enable() []string {
	f.t.Helper()

	codes, err := f.Enable(context.Background(), f.user(), f.secret, Code(f.secret, f.now), "")
	if err != nil {
		f.t.Fatal(err)
	}

	return codes
}

func (f *twoFactorFixture) accepts(code string) bool {
	f.t.Helper()

	err := f.Verify(context.Background(), f.user(), code)
	if err != nil && !errors.Is(err, ErrWrongCode) {
		f.t.Fatal(err)
	}

	return err == nil
}

func TestEnableRequiresAValidCode(t *testing.T) {
	f := newTwoFactorFixture(t)
	wrong := Code(f.secret, f.now.Add(-time.Hour))

	if _, err := f.Enable(context.Background(), f.user(), f.secret, wrong, ""); !errors.Is(err, ErrWrongCode) {
		t.Errorf("erro = %v", err)
	}

	if f.user().TwoFactor() {
		t.Error("o dois fatores foi ligado sem um código válido")
	}

	if _, err := f.Enable(context.Background(), f.user(), "curto", Code("curto", f.now), ""); err == nil {
		t.Error("aceitou uma chave inválida")
	}
}

func TestVerifyToleratesSmallClockDifferences(t *testing.T) {
	f := newTwoFactorFixture(t)
	f.enable()
	f.now = f.now.Add(10 * time.Minute)

	if f.accepts(Code(f.secret, f.now.Add(-time.Minute))) || f.accepts(Code(f.secret, f.now.Add(time.Minute))) {
		t.Error("aceitou um código fora do prazo")
	}

	if !f.accepts(Code(f.secret, f.now.Add(-30*time.Second))) || !f.accepts(Code(f.secret, f.now.Add(30*time.Second))) {
		t.Error("recusou um código vizinho")
	}
}

func TestACodeWorksOnlyOnce(t *testing.T) {
	f := newTwoFactorFixture(t)
	recovery := f.enable()

	if f.accepts(Code(f.secret, f.now)) {
		t.Error("o código usado para ligar entrou de novo")
	}

	f.now = f.now.Add(time.Minute)
	code := Code(f.secret, f.now)

	if !f.accepts(code[:3]+" "+code[3:]) || f.accepts(code) {
		t.Error("o código deveria valer uma vez só")
	}

	if len(recovery) != 8 {
		t.Fatalf("códigos de recuperação = %v", recovery)
	}

	if !f.accepts(recovery[0]) || f.accepts(recovery[0]) || !f.accepts(strings.ReplaceAll(recovery[1], "-", "")) {
		t.Error("cada código de recuperação deveria valer uma vez só")
	}

	if left, _ := f.db.RecoveryCodesLeft(context.Background(), f.user().ID); left != 6 {
		t.Errorf("restam %d códigos", left)
	}
}

func TestTheKeyIsStoredEncrypted(t *testing.T) {
	f := newTwoFactorFixture(t)
	f.enable()
	first := f.user().TOTPSecret

	if first == "" || strings.Contains(first, f.secret) || Code(first, f.now) != "" {
		t.Errorf("chave guardada = %q", first)
	}

	f.enable()
	if f.user().TOTPSecret == first {
		t.Error("cifrar a mesma chave duas vezes deveria dar resultados diferentes")
	}
}

func TestAnotherEncryptionKeyCannotReadTheSecret(t *testing.T) {
	f := newTwoFactorFixture(t)
	recovery := f.enable()

	other := NewTwoFactor(f.db, [32]byte{2})
	f.now = f.now.Add(time.Minute)
	other.Now = f.Now

	ctx := context.Background()
	if err := other.Verify(ctx, f.user(), Code(f.secret, f.now)); !errors.Is(err, ErrUnreadableSecret) {
		t.Errorf("erro = %v", err)
	}

	if err := other.Verify(ctx, f.user(), recovery[0]); err != nil {
		t.Errorf("código de recuperação: %v", err)
	}
}

func TestDisableForgetsEverything(t *testing.T) {
	f := newTwoFactorFixture(t)
	recovery := f.enable()

	if err := f.db.DisableTwoFactor(context.Background(), f.user().ID); err != nil {
		t.Fatal(err)
	}

	f.now = f.now.Add(time.Minute)
	if f.user().TwoFactor() || f.accepts(recovery[0]) || f.accepts(Code(f.secret, f.now)) {
		t.Error("os códigos antigos ainda valem")
	}
}

func TestEnableEndsTheOtherSessions(t *testing.T) {
	f := newTwoFactorFixture(t)
	ctx := context.Background()
	sessions := NewSessions(f.db)

	mine, _ := sessions.Create(ctx, f.user().ID)
	other, _ := sessions.Create(ctx, f.user().ID)

	if _, err := f.Enable(ctx, f.user(), f.secret, Code(f.secret, f.now), mine); err != nil {
		t.Fatal(err)
	}

	if _, err := sessions.User(ctx, mine); err != nil {
		t.Error("a sessão de quem ligou foi encerrada")
	}

	if _, err := sessions.User(ctx, other); err == nil {
		t.Error("a outra sessão continua aberta")
	}
}

func TestChallengesExpire(t *testing.T) {
	now := time.Now()
	c := NewChallenges()
	c.now = func() time.Time { return now }

	token := c.Create(7)
	if id, ok := c.UserID(token); !ok || id != 7 {
		t.Errorf("usuário = %d, %t", id, ok)
	}

	now = now.Add(ChallengeDuration)
	if _, ok := c.UserID(token); ok {
		t.Error("o prazo não acabou")
	}

	token = c.Create(7)
	c.Delete(token)
	if _, ok := c.UserID(token); ok {
		t.Error("continua valendo depois de usado")
	}
}
