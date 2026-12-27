//go:build integration

package docker

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thiagoa261/container-control/internal/store"
)

func docker(t *testing.T, args ...string) string {
	t.Helper()

	output, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, output)
	}

	return strings.TrimSpace(string(output))
}

// testName reserva o nome e garante a remoção do container ao final.
func testName(t *testing.T) string {
	t.Helper()

	name := "cc-test-" + strings.ToLower(strings.ReplaceAll(t.Name(), "/", "-"))
	remove := func() {
		for _, n := range []string{name, name + "-cc-old"} {
			exec.Command("docker", "rm", "-f", "-v", n).Run()
		}
	}

	remove()
	t.Cleanup(remove)

	return name
}

func newTestClient(t *testing.T) *Client {
	t.Helper()

	db, err := store.Open(filepath.Join(t.TempDir(), "painel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	c, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })

	return c
}

func TestActionsChangeTheRealContainer(t *testing.T) {
	t.Parallel()

	c, name := newTestClient(t), testName(t)
	docker(t, "run", "-d", "--init", "--name", name, "--label", "com.docker.compose.project=cc-test",
		"-p", "127.0.0.1::80", "alpine", "sleep", "300")

	ctx := context.Background()
	steps := []struct {
		action string
		run    func(context.Context, string) error
		state  string
	}{
		{"pausar", c.Pause, "paused"},
		{"retomar", c.Unpause, "running"},
		{"reiniciar", c.Restart, "running"},
		{"parar", c.Stop, "exited"},
		{"iniciar", c.Start, "running"},
	}

	for _, step := range steps {
		if err := step.run(ctx, name); err != nil {
			t.Fatalf("%s: %v", step.action, err)
		}

		got, err := c.Get(ctx, name)
		if err != nil {
			t.Fatal(err)
		}

		if got.State != step.state || got.Since.IsZero() || got.Project != "cc-test" || got.Name != name {
			t.Errorf("%s: %+v", step.action, got)
		}
	}
}

func TestMissingContainer(t *testing.T) {
	t.Parallel()

	if _, err := newTestClient(t).Get(context.Background(), "cc-test-nao-existe"); !errors.Is(err, ErrNotFound) {
		t.Errorf("erro = %v", err)
	}
}

func TestChangesReportsNewContainers(t *testing.T) {
	t.Parallel()

	c, name := newTestClient(t), testName(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	changes := c.Changes(ctx)
	<-changes

	docker(t, "create", "--name", name, "alpine", "true")

	select {
	case <-changes:
	case <-ctx.Done():
		t.Error("nenhum aviso de mudança")
	}
}
