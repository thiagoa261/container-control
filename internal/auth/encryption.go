package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
)

// encrypt usa AES-256-GCM. O nonce é aleatório e vai junto com o resultado.
func encrypt(key [32]byte, text string) (string, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}

	sealed := gcm.Seal(nil, nil, []byte(text), nil)

	return base64.StdEncoding.EncodeToString(sealed), nil
}

// decrypt falha se a chave for outra ou se o conteúdo tiver sido alterado.
func decrypt(key [32]byte, encrypted string) (string, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}

	sealed, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return "", err
	}

	text, err := gcm.Open(nil, nil, sealed, nil)

	return string(text), err
}

func newGCM(key [32]byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}

	return cipher.NewGCMWithRandomNonce(block)
}
