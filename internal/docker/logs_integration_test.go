//go:build integration

package docker

import (
	"context"
	"errors"
	"testing"
	"time"
)

func collect(t *testing.T, lines <-chan LogLine) map[string]bool {
	t.Helper()

	found := map[string]bool{}
	timeout := time.After(10 * time.Second)

	for {
		select {
		case line, open := <-lines:
			if !open {
				return found
			}

			if time.Since(line.At) > time.Hour {
				t.Errorf("hora inválida: %+v", line)
			}

			found[line.Text] = line.Stderr
		case <-timeout:
			t.Fatal("os logs não terminaram")
		}
	}
}

func TestLogsOfAStoppedContainer(t *testing.T) {
	c := newTestClient(t)
	name := testName(t)
	docker(t, "run", "--name", name, "alpine", "sh", "-c", "echo saida; echo erro >&2")

	lines, err := c.Logs(t.Context(), name, 200)
	if err != nil {
		t.Fatal(err)
	}

	found := collect(t, lines)
	if stderr, ok := found["saida"]; !ok || stderr {
		t.Errorf("linhas = %v", found)
	}

	if !found["erro"] {
		t.Errorf("a linha de erro não veio como stderr: %v", found)
	}
}

func TestRecentLogsOfARunningContainer(t *testing.T) {
	c := newTestClient(t)
	name := testName(t)
	docker(t, "run", "-d", "--name", name, "alpine", "sh", "-c", "echo um; echo dois >&2; echo tres; sleep 300")

	time.Sleep(time.Second)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	lines, err := c.RecentLogs(ctx, name, 2)
	if err != nil {
		t.Fatalf("deveria terminar com o container no ar: %v", err)
	}

	if len(lines) != 2 {
		t.Errorf("linhas = %+v", lines)
	}

	if _, err := c.RecentLogs(ctx, "nao-existe", 2); !errors.Is(err, ErrNotFound) {
		t.Errorf("erro = %v", err)
	}
}

func TestLogsWithTTY(t *testing.T) {
	c := newTestClient(t)
	name := testName(t)
	docker(t, "run", "-t", "--name", name, "alpine", "sh", "-c", "echo um; echo dois")

	lines, err := c.Logs(t.Context(), name, 1)
	if err != nil {
		t.Fatal(err)
	}

	found := collect(t, lines)
	if _, ok := found["dois"]; !ok || len(found) != 1 {
		t.Errorf("linhas = %v", found)
	}
}

func TestLogsStopWithTheReader(t *testing.T) {
	c := newTestClient(t)
	name := testName(t)
	docker(t, "run", "-d", "--name", name, "alpine", "sh", "-c", "while true; do echo viva; sleep 0.1; done")

	ctx, cancel := context.WithCancel(t.Context())
	lines, err := c.Logs(ctx, name, 200)
	if err != nil {
		t.Fatal(err)
	}

	if line := <-lines; line.Text != "viva" {
		t.Errorf("linha = %+v", line)
	}

	cancel()
	collect(t, lines)
}

func TestLogsOfAMissingContainer(t *testing.T) {
	_, err := newTestClient(t).Logs(t.Context(), "cc-test-nao-existe", 200)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("erro = %v", err)
	}
}
