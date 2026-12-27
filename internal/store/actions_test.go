package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestActionsPaginateAndFilter(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "painel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx := context.Background()
	for i := range 5 {
		name := "rl-api"
		if i == 2 {
			name = "rl-app"
		}

		if err := s.AddAction(ctx, Action{ContainerName: name, Action: "stop", Origin: "manual", Username: "ana", OK: true}); err != nil {
			t.Fatal(err)
		}
	}

	first, err := s.Actions(ctx, "", 0, 2)
	if err != nil {
		t.Fatal(err)
	}

	second, err := s.Actions(ctx, "", first[1].ID, 10)
	if err != nil {
		t.Fatal(err)
	}

	if len(first) != 2 || len(second) != 3 || first[0].ID != 5 || second[0].ID != 3 {
		t.Errorf("páginas = %+v e %+v", first, second)
	}

	if first[0].CreatedAt.IsZero() || first[0].Username != "ana" || !first[0].OK {
		t.Errorf("ação incompleta: %+v", first[0])
	}

	filtered, err := s.Actions(ctx, "rl-app", 0, 10)
	if err != nil || len(filtered) != 1 {
		t.Errorf("filtro = %+v, erro = %v", filtered, err)
	}

	if err := s.DeleteActionsBefore(ctx, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	if left, _ := s.Actions(ctx, "", 0, 10); len(left) != 0 {
		t.Errorf("restaram %d ações", len(left))
	}
}
