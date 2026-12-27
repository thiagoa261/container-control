package schedule

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thiagoa261/container-control/internal/containers"
	"github.com/thiagoa261/container-control/internal/docker"
	"github.com/thiagoa261/container-control/internal/store"
)

type fakeEngine struct {
	containers.Engine
	state     string
	protected bool
	missing   bool
	err       error
	calls     []string

	// onStop roda logo depois de o container parar.
	onStop func()
}

func (f *fakeEngine) Get(_ context.Context, name string) (docker.Container, error) {
	if f.missing {
		return docker.Container{}, docker.ErrNotFound
	}

	return docker.Container{Name: name, State: f.state, Protected: f.protected}, nil
}

func (f *fakeEngine) call(action, state string) error {
	f.calls = append(f.calls, action)
	if f.err == nil {
		f.state = state
	}

	return f.err
}

func (f *fakeEngine) Start(context.Context, string) error   { return f.call("start", "running") }
func (f *fakeEngine) Pause(context.Context, string) error   { return f.call("pause", "paused") }
func (f *fakeEngine) Unpause(context.Context, string) error { return f.call("unpause", "running") }

func (f *fakeEngine) Stop(context.Context, string) error {
	err := f.call("stop", "exited")
	if f.onStop != nil {
		f.onStop()
	}

	return err
}

type fixture struct {
	*fakeEngine
	t       *testing.T
	db      *store.Store
	service *containers.Service
	runner  *Runner
	id      int64
}

// newFixture cria um horário de segunda, das 10:00 às 12:00, para um container no ar.
func newFixture(t *testing.T, action string) *fixture {
	t.Helper()

	db, err := store.Open(filepath.Join(t.TempDir(), "painel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	s := window(1<<time.Monday, 10, 12)
	s.ContainerName, s.Action = "banco", action

	id, err := db.AddSchedule(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}

	engine := &fakeEngine{state: "running"}
	service := containers.New(engine, db)

	return &fixture{fakeEngine: engine, t: t, db: db, service: service, runner: NewRunner(db, service, time.UTC), id: id}
}

func (f *fixture) tick(hour, minute int) {
	f.runner.Tick(context.Background(), at(time.Monday, hour, minute))
}

func (f *fixture) manual(action string) {
	f.t.Helper()

	actor := containers.Actor{Origin: containers.OriginManual, Username: "ana"}
	if err := f.service.Run(context.Background(), "banco", action, actor); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) expect(calls string) {
	f.t.Helper()

	if got := strings.Join(f.calls, " "); got != calls {
		f.t.Errorf("chamadas = %q, esperado %q", got, calls)
	}
}

func TestTickStopsAndStartsOnce(t *testing.T) {
	f := newFixture(t, "stop")

	f.tick(9, 59)
	f.expect("")

	f.tick(10, 0)
	f.tick(10, 30)
	f.expect("stop")

	f.tick(12, 0)
	f.tick(12, 1)
	f.expect("stop start")

	actions, err := f.db.Actions(context.Background(), "banco", 0, 10)
	if err != nil || len(actions) != 2 || actions[0].Origin != "schedule" || actions[0].Username != "" {
		t.Errorf("histórico = %+v, erro = %v", actions, err)
	}
}

func TestTickPausesAndUnpauses(t *testing.T) {
	f := newFixture(t, "pause")
	f.tick(10, 0)
	f.tick(12, 0)
	f.expect("pause unpause")
}

func TestTickCatchesUpAfterDowntime(t *testing.T) {
	f := newFixture(t, "stop")
	f.tick(11, 17)
	f.expect("stop")

	f.runner = NewRunner(f.db, f.service, time.UTC)
	f.tick(15, 0)
	f.expect("stop start")
}

func TestManualActionTakesOver(t *testing.T) {
	f := newFixture(t, "stop")
	f.tick(10, 0)
	f.manual("start")
	f.tick(10, 30)
	f.expect("stop start")

	f.manual("stop")
	f.tick(12, 0)
	f.expect("stop start stop")

	f.manual("start")
	f.runner.Tick(context.Background(), at(time.Monday, 10, 0).AddDate(0, 0, 7))
	f.expect("stop start stop start stop")
}

func TestTickLeavesAnAlreadyStoppedContainerAlone(t *testing.T) {
	f := newFixture(t, "stop")
	f.state = "exited"
	f.tick(10, 0)
	f.tick(12, 0)
	f.expect("")
}

func TestTickRetriesWithASingleHistoryEntry(t *testing.T) {
	f := newFixture(t, "stop")
	f.err = errors.New("falhou")
	f.tick(10, 0)
	f.tick(10, 1)
	f.tick(10, 2)
	f.expect("stop stop stop")

	actions, _ := f.db.Actions(context.Background(), "banco", 0, 10)
	if len(actions) != 1 || actions[0].OK {
		t.Errorf("histórico = %+v", actions)
	}

	f.err = nil
	f.tick(10, 3)
	f.tick(12, 0)
	f.expect("stop stop stop stop start")

	actions, _ = f.db.Actions(context.Background(), "banco", 0, 10)
	if len(actions) != 3 {
		t.Errorf("histórico = %+v", actions)
	}
}

func TestTickIgnoresMissingAndProtectedContainers(t *testing.T) {
	for _, change := range []func(*fakeEngine){
		func(e *fakeEngine) { e.missing = true },
		func(e *fakeEngine) { e.protected = true },
	} {
		f := newFixture(t, "stop")
		change(f.fakeEngine)
		f.tick(10, 0)
		f.tick(10, 1)
		f.expect("")

		if actions, _ := f.db.Actions(context.Background(), "", 0, 10); len(actions) != 0 {
			t.Errorf("histórico = %+v", actions)
		}
	}
}

func TestTurningOffOrDeletingKeepsItStopped(t *testing.T) {
	ctx := context.Background()

	for _, change := range []func(*fixture) error{
		func(f *fixture) error { return f.db.SetScheduleEnabled(ctx, f.id, false) },
		func(f *fixture) error { return f.db.DeleteSchedule(ctx, f.id) },
	} {
		f := newFixture(t, "stop")
		f.tick(10, 0)

		if err := change(f); err != nil {
			t.Fatal(err)
		}

		f.tick(12, 0)
		f.expect("stop")
	}
}

func TestEditingAnOpenWindowStillStartsAtTheNewEnd(t *testing.T) {
	f := newFixture(t, "stop")
	f.tick(10, 0)

	s, err := f.db.Schedule(context.Background(), f.id)
	if err != nil {
		t.Fatal(err)
	}

	s.StartMinute, s.EndMinute = 9*60, 13*60
	if err := f.db.UpdateSchedule(context.Background(), s); err != nil {
		t.Fatal(err)
	}

	f.tick(12, 0)
	f.expect("stop")
	f.tick(13, 0)
	f.expect("stop start")
}

func TestBackToBackWindowsEndStopped(t *testing.T) {
	f := newFixture(t, "stop")

	next := window(1<<time.Monday, 12, 14)
	next.ContainerName, next.Action = "banco", "stop"
	if _, err := f.db.AddSchedule(context.Background(), next); err != nil {
		t.Fatal(err)
	}

	f.tick(10, 0)
	f.tick(12, 0)
	if f.state != "exited" {
		t.Errorf("estado às 12:00 = %s", f.state)
	}

	f.tick(14, 0)
	if f.state != "running" {
		t.Errorf("estado às 14:00 = %s", f.state)
	}
}

func TestTickNoticesAScheduleTurnedOffDuringAnotherStop(t *testing.T) {
	f := newFixture(t, "stop")

	other := window(1<<time.Monday, 10, 12)
	other.ContainerName, other.Action = "cache", "stop"

	id, err := f.db.AddSchedule(context.Background(), other)
	if err != nil {
		t.Fatal(err)
	}

	f.onStop = func() {
		f.state = "running"
		if err := f.db.SetScheduleEnabled(context.Background(), id, false); err != nil {
			t.Fatal(err)
		}
	}

	f.tick(10, 0)
	f.expect("stop")
}

func TestMovingAScheduleDuringItsStopDoesNotMarkTheNewContainer(t *testing.T) {
	f := newFixture(t, "stop")

	f.onStop = func() {
		s, err := f.db.Schedule(context.Background(), f.id)
		if err != nil {
			t.Fatal(err)
		}

		s.ContainerName = "cache"
		if err := f.db.UpdateSchedule(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}

	f.tick(10, 0)

	if s, _ := f.db.Schedule(context.Background(), f.id); s.Opened || s.LastWindowStart != nil {
		t.Errorf("horário = %+v", s)
	}
}

func TestTickStartsAgainAfterACrashWhileStopping(t *testing.T) {
	f := newFixture(t, "stop")
	f.onStop = func() { panic("o painel caiu") }

	func() {
		defer func() { recover() }()
		f.tick(10, 0)
	}()

	f.onStop = nil
	f.runner = NewRunner(f.db, f.service, time.UTC)
	f.tick(10, 1)
	f.tick(12, 0)
	f.expect("stop start")
}

func TestTickStopsAContainerStartedWhileThePanelWasOff(t *testing.T) {
	f := newFixture(t, "stop")
	f.tick(10, 0)

	f.state = "running"
	f.runner.Tick(context.Background(), at(time.Monday, 10, 0).AddDate(0, 0, 7))
	f.expect("stop stop")
}
