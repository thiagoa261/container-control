package views

import (
	"testing"
	"time"

	"github.com/thiagoa261/container-control/internal/docker"
)

var now = time.Date(2027, 1, 4, 10, 30, 0, 0, time.UTC)

func row(name, project, state string, exitCode int) ContainerRow {
	return ContainerRow{Container: docker.Container{
		Name: name, Project: project, State: state, ExitCode: exitCode, Since: now.Add(-12 * time.Minute),
	}}
}

func TestGroupByProject(t *testing.T) {
	groups := GroupByProject([]ContainerRow{
		row("redis", "", "running", 0),
		row("rl-app", "request-logger", "running", 0),
		row("pp-app", "planning-poker", "running", 0),
		row("mongo", "", "running", 0),
		row("rl-api", "request-logger", "running", 0),
	})

	var got []string
	for _, g := range groups {
		got = append(got, "#"+g.Name)
		for _, r := range g.Rows {
			got = append(got, r.Name)
		}
	}

	want := []string{"#planning-poker", "pp-app", "#request-logger", "rl-api", "rl-app", "#Avulsos", "mongo", "redis"}
	if len(got) != len(want) {
		t.Fatalf("grupos = %v", got)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("grupos = %v", got)
		}
	}
}

func TestSummary(t *testing.T) {
	ok := row("rl-app", "", "running", 0)
	stopped := row("mongo", "", "exited", 143)
	broken := row("pp-api", "", "exited", 1)
	looping := row("rl-api", "", "restarting", 1)

	cases := []struct {
		want string
		rows []ContainerRow
	}{
		{"Nenhum container nesta máquina", nil},
		{"1 container, no ar", []ContainerRow{ok}},
		{"2 containers, todos no ar", []ContainerRow{ok, ok}},
		{"2 containers, 1 no ar", []ContainerRow{ok, stopped}},
		{"pp-api saiu com código 1 há 12 min", []ContainerRow{ok, broken}},
		{"2 containers com erro: pp-api e rl-api", []ContainerRow{ok, broken, looping}},
	}

	for _, c := range cases {
		if got := Summary(c.rows, now); got != c.want {
			t.Errorf("Summary = %q, esperado %q", got, c.want)
		}
	}
}

func TestPortsLabel(t *testing.T) {
	got := portsLabel([]string{"3000→3000/tcp", "53→53/udp", "8080→80/tcp"})
	if got != "3000, 53→53/udp, 8080→80" {
		t.Errorf("portas = %q", got)
	}
}

func TestElapsed(t *testing.T) {
	for want, ago := range map[string]time.Duration{
		"agora há pouco": 30 * time.Second,
		"há 12 min":      12*time.Minute + 40*time.Second,
		"há 3 h":         3*time.Hour + 50*time.Minute,
		"há 1 dia":       30 * time.Hour,
		"há 9 dias":      9*24*time.Hour + time.Hour,
	} {
		if got := Elapsed(now.Add(-ago), now); got != want {
			t.Errorf("%s = %q, esperado %q", ago, got, want)
		}
	}
}
