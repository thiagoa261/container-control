package main

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/thiagoa261/container-control/internal/docker"
)

const actionDelay = 1500 * time.Millisecond

type engine struct {
	mu         sync.Mutex
	down       bool
	containers []docker.Container
}

func newEngine(scene string) *engine {
	ago := func(d time.Duration) time.Time { return time.Now().Add(-d) }
	day := 24 * time.Hour

	if scene == "empty" || scene == "down" {
		return &engine{down: scene == "down"}
	}

	e := &engine{containers: []docker.Container{
		{Name: "rl-api", Image: "rl-api", Project: "request-logger", State: "running", Since: ago(2 * day), Ports: []string{"3000→3000/tcp"}},
		{Name: "rl-app", Image: "rl-app", Project: "request-logger", State: "running", Since: ago(2 * day), Ports: []string{"3001→3001/tcp"}},
		{Name: "pp-api", Image: "pp-api", Project: "planning-poker", State: "exited", ExitCode: 1, Since: ago(12 * time.Minute), Ports: []string{"3011→3011/tcp"}},
		{Name: "pp-app", Image: "pp-app", Project: "planning-poker", State: "running", Since: ago(19 * day), Ports: []string{"3010→3010/tcp"}},
		{Name: "postgres", Image: "postgres:18-alpine", State: "running", Since: ago(41 * day), Ports: []string{"5432→5432/tcp"}},
		{Name: "mongodb", Image: "mongo:8", State: "exited", Since: ago(3 * time.Hour), Ports: []string{"27017→27017/tcp"}},
		{Name: "redis", Image: "redis:8-alpine", State: "paused", Since: ago(41 * day), Ports: []string{"6379→6379/tcp"}},
		{Name: "container-control", Image: "container-control", Project: "container-control", State: "running", Since: ago(5 * time.Hour), Ports: []string{"8080→8080/tcp"}, Protected: true},
	}}

	for i := range e.containers {
		e.containers[i].ID = fmt.Sprintf("%012x", 0x4f1d9a7c0000+i*7919)
	}

	if scene == "healthy" {
		for i := range e.containers {
			e.containers[i].State = "running"
		}
	}

	return e
}

func (e *engine) List(context.Context) ([]docker.Container, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.down {
		return nil, docker.ErrUnavailable
	}

	return slices.Clone(e.containers), nil
}

func (e *engine) Get(ctx context.Context, name string) (docker.Container, error) {
	all, err := e.List(ctx)
	if err != nil {
		return docker.Container{}, err
	}

	i := slices.IndexFunc(all, func(c docker.Container) bool { return c.Name == name })
	if i < 0 {
		return docker.Container{}, docker.ErrNotFound
	}

	return all[i], nil
}

func (e *engine) set(name, state string) error {
	time.Sleep(actionDelay)

	e.mu.Lock()
	defer e.mu.Unlock()

	for i := range e.containers {
		if e.containers[i].Name == name {
			e.containers[i].State = state
			e.containers[i].ExitCode = 0
			e.containers[i].Since = time.Now()
		}
	}

	return nil
}

func (e *engine) Start(_ context.Context, name string) error   { return e.set(name, "running") }
func (e *engine) Stop(_ context.Context, name string) error    { return e.set(name, "exited") }
func (e *engine) Pause(_ context.Context, name string) error   { return e.set(name, "paused") }
func (e *engine) Unpause(_ context.Context, name string) error { return e.set(name, "running") }
func (e *engine) Restart(_ context.Context, name string) error { return e.set(name, "running") }

func (e *engine) Recreate(_ context.Context, name string, _ bool) error {
	return e.set(name, "running")
}

func (e *engine) RecentLogs(ctx context.Context, name string, tail int) ([]docker.LogLine, error) {
	if _, err := e.Get(ctx, name); err != nil {
		return nil, err
	}

	var lines []docker.LogLine
	for i := tail; i > 0; i-- {
		lines = append(lines, sampleLine(i, time.Now().Add(-time.Duration(i)*7*time.Second)))
	}

	return lines, nil
}

func (e *engine) Logs(ctx context.Context, name string, tail int) (<-chan docker.LogLine, error) {
	c, err := e.Get(ctx, name)
	if err != nil {
		return nil, err
	}

	lines := make(chan docker.LogLine, tail)

	go func() {
		defer close(lines)

		for i := tail; i > 0; i-- {
			lines <- sampleLine(i, time.Now().Add(-time.Duration(i)*7*time.Second))
		}

		for i := 0; c.State == "running"; i++ {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
				lines <- sampleLine(i, time.Now())
			}
		}
	}()

	return lines, nil
}

func sampleLine(i int, at time.Time) docker.LogLine {
	switch {
	case i%17 == 0:
		return docker.LogLine{At: at, Stderr: true, Text: "ERROR [ExceptionsHandler] connect ECONNREFUSED 172.18.0.2:5432 ao abrir a conexão com o banco; nova tentativa em 5 segundos"}
	case i%5 == 0:
		return docker.LogLine{At: at, Text: `POST /api/logs 201 {"service":"checkout","status":200,"duration":48}`}
	default:
		return docker.LogLine{At: at, Text: "GET /api/logs?page=1&limit=50 200 12ms"}
	}
}

func (e *engine) Changes(context.Context) <-chan struct{} { return nil }
