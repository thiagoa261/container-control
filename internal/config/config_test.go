package config

import (
	"maps"
	"strings"
	"testing"
)

const testKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

func env(values map[string]string) func(string) string {
	all := map[string]string{"ADMIN_USER": "thiago", "ADMIN_PASSWORD": "senha bem longa", "ENCRYPTION_KEY": testKey}
	maps.Copy(all, values)

	return func(key string) string { return all[key] }
}

func TestLoadUsesDefaults(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Port != 8080 || cfg.DBPath != "data/container-control.db" || cfg.ServerName != "Servidor" {
		t.Errorf("padrões inesperados: %+v", cfg)
	}

	if cfg.AdminUser != "thiago" || cfg.AdminPassword != "senha bem longa" {
		t.Errorf("usuário = %q", cfg.AdminUser)
	}

	if cfg.EncryptionKey[0] != 0 || cfg.EncryptionKey[31] != 0x1f {
		t.Errorf("chave = %x", cfg.EncryptionKey)
	}

	if !cfg.CookieSecure || cfg.TrustProxy {
		t.Errorf("CookieSecure = %v, TrustProxy = %v", cfg.CookieSecure, cfg.TrustProxy)
	}

	if cfg.Location.String() != "America/Sao_Paulo" {
		t.Errorf("fuso = %s", cfg.Location)
	}
}

func TestLoadReadsValues(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"PORT": "9000", "COOKIE_SECURE": "false", "TRUST_PROXY": "true", "TZ": "UTC", "SERVER_NAME": "Casa",
	}))

	if err != nil {
		t.Fatal(err)
	}

	if cfg.Port != 9000 || cfg.CookieSecure || !cfg.TrustProxy || cfg.Location.String() != "UTC" || cfg.ServerName != "Casa" {
		t.Errorf("valores inesperados: %+v", cfg)
	}
}

func TestLoadNamesTheInvalidVariable(t *testing.T) {
	for key, value := range map[string]string{
		"PORT": "abc", "TZ": "Marte/Base", "COOKIE_SECURE": "talvez", "TRUST_PROXY": "talvez",
		"ADMIN_USER": " ", "ADMIN_PASSWORD": "curta",
	} {
		_, err := Load(env(map[string]string{key: value}))
		if err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s=%s: erro = %v", key, value, err)
		}
	}

	for _, key := range []string{"", testKey[:62], testKey + "00", "zz" + testKey[2:]} {
		_, err := Load(env(map[string]string{"ENCRYPTION_KEY": key}))
		if err == nil || !strings.Contains(err.Error(), "ENCRYPTION_KEY") {
			t.Errorf("ENCRYPTION_KEY=%q: erro = %v", key, err)
		}

		if err != nil && key != "" && strings.Contains(err.Error(), key) {
			t.Error("o erro mostra a chave")
		}
	}

	if _, err := Load(env(map[string]string{"PORT": "70000"})); err == nil {
		t.Error("PORT=70000 deveria falhar")
	}
}
