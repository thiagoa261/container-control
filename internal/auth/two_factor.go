package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"strings"
	"time"

	"github.com/thiagoa261/container-control/internal/store"
)

const (
	codePeriod    = 30
	codeDigits    = 6
	secretBytes   = 20
	recoveryCount = 8
)

var (
	ErrWrongCode        = errors.New("código incorreto")
	ErrUnreadableSecret = errors.New("a ENCRYPTION_KEY não abre a chave do dois fatores")
	errInvalidSecret    = errors.New("chave inválida")
)

// TwoFactor cuida dos códigos do app autenticador (TOTP, RFC 6238) e dos de recuperação.
type TwoFactor struct {
	store         *store.Store
	encryptionKey [32]byte
	Now           func() time.Time
}

func NewTwoFactor(db *store.Store, encryptionKey [32]byte) *TwoFactor {
	return &TwoFactor{store: db, encryptionKey: encryptionKey, Now: time.Now}
}

func NewSecret() string {
	key := make([]byte, secretBytes)
	rand.Read(key)

	return base32.StdEncoding.EncodeToString(key)
}

// SecretURL é o endereço que o app autenticador lê no QR code.
func SecretURL(secret, serverName, username string) string {
	const issuer = "Container Control"

	label := url.PathEscape(issuer + ":" + username + " em " + serverName)
	query := "secret=" + secret + "&issuer=" + url.PathEscape(issuer)

	return "otpauth://totp/" + label + "?" + query
}

// Code devolve o código da chave naquele momento, ou vazio se a chave for inválida.
func Code(secret string, at time.Time) string {
	return codeAt(secret, at.Unix()/codePeriod)
}

func codeAt(secret string, step int64) string {
	key, err := base32.StdEncoding.DecodeString(secret)
	if err != nil {
		return ""
	}

	mac := hmac.New(sha1.New, key)
	binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	number := binary.BigEndian.Uint32(sum[offset:]) & 0x7fffffff

	return fmt.Sprintf("%0*d", codeDigits, number%1_000_000)
}

// Enable liga o dois fatores depois de conferir um código e devolve os códigos de recuperação.
// sessionToken é a sessão que continua aberta; as outras são encerradas.
func (t *TwoFactor) Enable(ctx context.Context, user store.User, secret, code, sessionToken string) ([]string, error) {
	key, err := base32.StdEncoding.DecodeString(secret)
	if err != nil || len(key) != secretBytes {
		return nil, errInvalidSecret
	}

	step, ok := t.matchingStep(secret, cleanCode(code))
	if !ok {
		return nil, ErrWrongCode
	}

	encrypted, err := encrypt(t.encryptionKey, secret)
	if err != nil {
		return nil, err
	}

	codes := make([]string, recoveryCount)
	hashes := make([]string, recoveryCount)

	for i := range codes {
		number, err := rand.Int(rand.Reader, big.NewInt(1e10))
		if err != nil {
			return nil, err
		}

		digits := fmt.Sprintf("%010d", number)
		codes[i] = digits[:5] + "-" + digits[5:]
		hashes[i] = hashToken(digits)
	}

	return codes, t.store.EnableTwoFactor(ctx, user.ID, encrypted, step, hashes, hashToken(sessionToken))
}

// Verify aceita um código do app ou um de recuperação. Cada um vale uma vez só.
func (t *TwoFactor) Verify(ctx context.Context, user store.User, code string) error {
	code = cleanCode(code)

	var used bool
	var err error

	if len(code) == codeDigits && user.TwoFactor() {
		secret, openErr := decrypt(t.encryptionKey, user.TOTPSecret)
		if openErr != nil {
			return ErrUnreadableSecret
		}

		if step, ok := t.matchingStep(secret, code); ok {
			used, err = t.store.UseTOTPStep(ctx, user.ID, step)
		}
	} else {
		used, err = t.store.UseRecoveryCode(ctx, user.ID, hashToken(code))
	}

	if err != nil {
		return err
	}

	if !used {
		return ErrWrongCode
	}

	return nil
}

// matchingStep aceita também o código anterior e o próximo, porque o relógio do celular pode variar.
func (t *TwoFactor) matchingStep(secret, code string) (int64, bool) {
	current := t.Now().Unix() / codePeriod

	for _, step := range []int64{current, current - 1, current + 1} {
		expected := codeAt(secret, step)

		if expected != "" && subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return step, true
		}
	}

	return 0, false
}

func cleanCode(code string) string {
	return strings.NewReplacer(" ", "", "-", "").Replace(code)
}
