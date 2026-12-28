package containers

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/thiagoa261/container-control/internal/docker"
	"github.com/thiagoa261/container-control/internal/store"
)

const (
	OriginManual   = "manual"
	OriginSchedule = "schedule"

	actionTimeout   = 2 * time.Minute
	recreateTimeout = 10 * time.Minute
	historyTimeout  = 10 * time.Second
)

var (
	ErrProtected     = errors.New("este container não aceita ações pelo painel")
	ErrBusy          = errors.New("já existe uma ação em andamento neste container")
	ErrInvalidAction = errors.New("ação inválida")
	ErrNotFound      = docker.ErrNotFound
	ErrUnavailable   = docker.ErrUnavailable
)

type Engine interface {
	List(ctx context.Context) ([]docker.Container, error)
	Get(ctx context.Context, name string) (docker.Container, error)
	Start(ctx context.Context, name string) error
	Stop(ctx context.Context, name string) error
	Pause(ctx context.Context, name string) error
	Unpause(ctx context.Context, name string) error
	Restart(ctx context.Context, name string) error
	Recreate(ctx context.Context, name string, pull bool) error
	Changes(ctx context.Context) <-chan struct{}
	Logs(ctx context.Context, name string, tail int) (<-chan docker.LogLine, error)
	RecentLogs(ctx context.Context, name string, tail int) ([]docker.LogLine, error)
}

type History interface {
	AddAction(ctx context.Context, action store.Action) error
	ReleaseSchedules(ctx context.Context, containerName string) error
}

type Actor struct {
	Origin   string
	Username string
	// TokenName é preenchido quando a ação vem por MCP.
	TokenName string

	// Retrying evita repetir a mesma falha no histórico a cada nova tentativa.
	Retrying bool
}

type Service struct {
	engine  Engine
	history History

	mu        sync.Mutex
	pending   map[string]string
	listeners map[chan struct{}]struct{}
}

func New(engine Engine, history History) *Service {
	return &Service{
		engine:    engine,
		history:   history,
		pending:   map[string]string{},
		listeners: map[chan struct{}]struct{}{},
	}
}

func (s *Service) List(ctx context.Context) ([]docker.Container, error) {
	return s.engine.List(ctx)
}

func (s *Service) Get(ctx context.Context, name string) (docker.Container, error) {
	return s.engine.Get(ctx, name)
}

func (s *Service) Logs(ctx context.Context, name string, tail int) (<-chan docker.LogLine, error) {
	return s.engine.Logs(ctx, name, tail)
}

// RecentLogs devolve só as últimas linhas, sem esperar as próximas.
func (s *Service) RecentLogs(ctx context.Context, name string, tail int) ([]docker.LogLine, error) {
	return s.engine.RecentLogs(ctx, name, tail)
}

// Changes avisa quando o Docker muda e quando uma ação do painel começa ou termina.
func (s *Service) Changes(ctx context.Context) <-chan struct{} {
	changes := make(chan struct{}, 1)

	s.mu.Lock()
	s.listeners[changes] = struct{}{}
	s.mu.Unlock()

	go func() {
		defer s.unsubscribe(changes)

		engineChanges := s.engine.Changes(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case _, open := <-engineChanges:
				if !open {
					engineChanges = nil
					continue
				}

				s.mu.Lock()
				notify(changes)
				s.mu.Unlock()
			}
		}
	}()

	return changes
}

// Refresh pede que as telas abertas se atualizem.
func (s *Service) Refresh() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.notifyAll()
}

func (s *Service) unsubscribe(changes chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.listeners, changes)
	close(changes)
}

// notifyAll exige que s.mu esteja travado.
func (s *Service) notifyAll() {
	for changes := range s.listeners {
		notify(changes)
	}
}

func notify(changes chan struct{}) {
	select {
	case changes <- struct{}{}:
	default:
	}
}

// Pending devolve a ação em andamento no container, ou vazio.
func (s *Service) Pending(name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.pending[name]
}

func (s *Service) Run(ctx context.Context, name, action string, actor Actor) error {
	var call func(context.Context, string) error

	switch action {
	case "start":
		call = s.engine.Start
	case "stop":
		call = s.engine.Stop
	case "pause":
		call = s.engine.Pause
	case "unpause":
		call = s.engine.Unpause
	case "restart":
		call = s.engine.Restart
	default:
		return ErrInvalidAction
	}

	return s.execute(ctx, name, action, actionTimeout, actor, call)
}

func (s *Service) Recreate(ctx context.Context, name string, pull bool, actor Actor) error {
	return s.execute(ctx, name, "recreate", recreateTimeout, actor, func(ctx context.Context, name string) error {
		return s.engine.Recreate(ctx, name, pull)
	})
}

func (s *Service) execute(
	ctx context.Context,
	name, action string,
	timeout time.Duration,
	actor Actor,
	call func(context.Context, string) error,
) error {
	target, err := s.engine.Get(ctx, name)
	if err != nil {
		return err
	}

	if target.Protected {
		return ErrProtected
	}

	if !s.lock(target.Name, action) {
		return ErrBusy
	}
	defer s.unlock(target.Name)

	// Fechar o navegador não pode deixar uma ação pela metade.
	ctx = context.WithoutCancel(ctx)
	actionCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	err = call(actionCtx, target.Name)

	if err == nil || !actor.Retrying {
		s.record(ctx, target.Name, action, actor, err)
	}

	// Recriar não muda se o container está no ar, então a agenda segue valendo.
	if err == nil && actor.Origin == OriginManual && action != "recreate" {
		s.releaseSchedules(ctx, target.Name)
	}

	return err
}

func (s *Service) record(ctx context.Context, name, action string, actor Actor, result error) {
	entry := store.Action{
		ContainerName: name,
		Action:        action,
		Origin:        actor.Origin,
		Username:      actor.Username,
		TokenName:     actor.TokenName,
		OK:            result == nil,
	}

	if result != nil {
		entry.Detail = result.Error()
	}

	ctx, cancel := context.WithTimeout(ctx, historyTimeout)
	defer cancel()

	if err := s.history.AddAction(ctx, entry); err != nil {
		slog.Error("falha ao gravar o histórico", "container", name, "acao", action, "erro", err)
	}
}

func (s *Service) releaseSchedules(ctx context.Context, name string) {
	if err := s.history.ReleaseSchedules(ctx, name); err != nil {
		slog.Error("falha ao liberar a agenda", "container", name, "erro", err)
	}
}

func (s *Service) lock(name, action string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.pending[name] != "" {
		return false
	}

	s.pending[name] = action
	s.notifyAll()

	return true
}

func (s *Service) unlock(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.pending, name)
	s.notifyAll()
}
