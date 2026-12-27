package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode/utf8"
)

const minPasswordLength = 12

type Config struct {
	Port          int
	DBPath        string
	ServerName    string
	AdminUser     string
	AdminPassword string
	EncryptionKey [32]byte
	CookieSecure  bool
	TrustProxy    bool
	Location      *time.Location
}

func Load(getenv func(string) string) (Config, error) {
	value := func(key, fallback string) string {
		if v := getenv(key); v != "" {
			return v
		}

		return fallback
	}

	cfg := Config{
		DBPath:     value("DB_PATH", "data/container-control.db"),
		ServerName: value("SERVER_NAME", "Servidor"),

		AdminUser:     strings.TrimSpace(getenv("ADMIN_USER")),
		AdminPassword: getenv("ADMIN_PASSWORD"),
	}

	if cfg.AdminUser == "" {
		return Config{}, errors.New("ADMIN_USER vazia: informe o usuário do painel")
	}

	if utf8.RuneCountInString(cfg.AdminPassword) < minPasswordLength {
		return Config{}, fmt.Errorf("ADMIN_PASSWORD inválida: use pelo menos %d caracteres", minPasswordLength)
	}

	key, err := hex.DecodeString(strings.TrimSpace(getenv("ENCRYPTION_KEY")))
	if err != nil || len(key) != len(cfg.EncryptionKey) {
		return Config{}, errors.New("ENCRYPTION_KEY inválida: gere uma com openssl rand -hex 32")
	}

	copy(cfg.EncryptionKey[:], key)

	if cfg.Port, err = strconv.Atoi(value("PORT", "8080")); err != nil || cfg.Port < 1 || cfg.Port > 65535 {
		return Config{}, fmt.Errorf("PORT inválida: use um número de 1 a 65535")
	}

	if cfg.CookieSecure, err = strconv.ParseBool(value("COOKIE_SECURE", "true")); err != nil {
		return Config{}, fmt.Errorf("COOKIE_SECURE inválida: use true ou false")
	}

	if cfg.TrustProxy, err = strconv.ParseBool(value("TRUST_PROXY", "false")); err != nil {
		return Config{}, fmt.Errorf("TRUST_PROXY inválida: use true ou false")
	}

	if cfg.Location, err = time.LoadLocation(value("TZ", "America/Sao_Paulo")); err != nil {
		return Config{}, fmt.Errorf("TZ inválida: %w", err)
	}

	return cfg, nil
}
