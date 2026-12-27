package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestImageDefaults(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "painel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx := context.Background()
	for _, id := range []string{"a", "b"} {
		if err := s.SaveImageDefaults(ctx, id, []byte("config "+id)); err != nil {
			t.Fatal(err)
		}
	}

	if got, err := s.ImageDefaults(ctx, "a"); err != nil || string(got) != "config a" {
		t.Errorf("padrões = %q, erro = %v", got, err)
	}

	if err := s.KeepImageDefaults(ctx, []string{"b"}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.ImageDefaults(ctx, "a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a imagem sem uso continua guardada: %v", err)
	}

	if _, err := s.ImageDefaults(ctx, "b"); err != nil {
		t.Errorf("a imagem em uso foi apagada: %v", err)
	}
}
