package docker

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

const (
	projectLabel   = "com.docker.compose.project"
	protectedLabel = "container-control.protected"

	eventsDebounce = 300 * time.Millisecond
	minRetryDelay  = time.Second
	maxRetryDelay  = 30 * time.Second
)

var (
	ErrNotFound    = errors.New("container não encontrado")
	ErrUnavailable = errors.New("não foi possível falar com o Docker")
)

type Container struct {
	ID        string
	Name      string
	Image     string
	Project   string
	State     string
	ExitCode  int
	OOMKilled bool
	Since     time.Time
	Ports     []string
	Protected bool
}

// Failed diz se o container caiu por erro. Um docker stop normal
// termina com 0, 130, 137 ou 143, conforme o programa trata o sinal.
func (c Container) Failed() bool {
	switch c.State {
	case "restarting", "dead":
		return true
	case "exited":
		normal := slices.Contains([]int{0, 130, 137, 143}, c.ExitCode)

		return c.OOMKilled || !normal
	default:
		return false
	}
}

type Client struct {
	api    *client.Client
	images ImageMemory
	swaps  SwapMemory
}

// Memory é o que o cliente precisa guardar entre uma execução e outra do painel.
type Memory interface {
	ImageMemory
	SwapMemory
}

func New(memory Memory) (*Client, error) {
	api, err := client.New(client.FromEnv)
	if err != nil {
		return nil, fmt.Errorf("configurar o cliente do Docker: %w", err)
	}

	return &Client{api: api, images: memory, swaps: memory}, nil
}

func (c *Client) Close() error { return c.api.Close() }

func (c *Client) List(ctx context.Context) ([]Container, error) {
	result, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, translate(err)
	}

	containers := make([]Container, 0, len(result.Items))
	for _, item := range result.Items {
		found, err := c.Get(ctx, item.ID)

		// O container pode ter sido removido entre a listagem e a consulta.
		if errors.Is(err, ErrNotFound) {
			continue
		}

		if err != nil {
			return nil, err
		}

		containers = append(containers, found)
	}

	return containers, nil
}

func (c *Client) Get(ctx context.Context, name string) (Container, error) {
	result, err := c.api.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
	if err != nil {
		return Container{}, translate(err)
	}

	return fromInspect(result.Container), nil
}

func (c *Client) Start(ctx context.Context, name string) error {
	_, err := c.api.ContainerStart(ctx, name, client.ContainerStartOptions{})

	return translate(err)
}

func (c *Client) Stop(ctx context.Context, name string) error {
	_, err := c.api.ContainerStop(ctx, name, client.ContainerStopOptions{})

	return translate(err)
}

func (c *Client) Pause(ctx context.Context, name string) error {
	_, err := c.api.ContainerPause(ctx, name, client.ContainerPauseOptions{})

	return translate(err)
}

func (c *Client) Unpause(ctx context.Context, name string) error {
	_, err := c.api.ContainerUnpause(ctx, name, client.ContainerUnpauseOptions{})

	return translate(err)
}

func (c *Client) Restart(ctx context.Context, name string) error {
	_, err := c.api.ContainerRestart(ctx, name, client.ContainerRestartOptions{})

	return translate(err)
}

// Changes avisa quando algum container muda ou quando a conexão com o Docker cai ou volta.
func (c *Client) Changes(ctx context.Context) <-chan struct{} {
	changes := make(chan struct{}, 1)

	go func() {
		defer close(changes)

		delay := minRetryDelay
		for ctx.Err() == nil {
			started := time.Now()
			c.forwardEvents(ctx, changes)
			notify(changes)

			if time.Since(started) > maxRetryDelay {
				delay = minRetryDelay
			}

			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}

			delay = min(delay*2, maxRetryDelay)
		}
	}()

	return changes
}

func (c *Client) forwardEvents(ctx context.Context, changes chan<- struct{}) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	if _, err := c.api.Ping(ctx, client.PingOptions{}); err != nil {
		return
	}

	// As verificações de saúde geram eventos exec_* o tempo todo; só interessam mudanças de estado.
	filters := make(client.Filters).
		Add("type", "container").
		Add("event", "create", "start", "die", "stop", "pause", "unpause", "destroy", "rename")
	events := c.api.Events(ctx, client.EventsListOptions{Filters: filters})
	notify(changes)

	var pending <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-events.Err:
			return
		case <-events.Messages:
			if pending == nil {
				pending = time.After(eventsDebounce)
			}
		case <-pending:
			pending = nil
			notify(changes)
		}
	}
}

func notify(changes chan<- struct{}) {
	select {
	case changes <- struct{}{}:
	default:
	}
}

func fromInspect(info container.InspectResponse) Container {
	c := Container{
		ID:   info.ID,
		Name: strings.TrimPrefix(info.Name, "/"),
	}

	if info.Config != nil {
		c.Image = info.Config.Image
		c.Project = info.Config.Labels[projectLabel]
		c.Protected = info.Config.Labels[protectedLabel] == "true"
	}

	if info.State != nil {
		c.State = string(info.State.Status)
		c.ExitCode = info.State.ExitCode
		c.OOMKilled = info.State.OOMKilled
		c.Since = since(info)
	}

	if info.HostConfig != nil {
		for port, bindings := range info.HostConfig.PortBindings {
			for _, binding := range bindings {
				label := fmt.Sprintf("%s→%s", binding.HostPort, port)
				if binding.HostPort != "" && !slices.Contains(c.Ports, label) {
					c.Ports = append(c.Ports, label)
				}
			}
		}

		slices.Sort(c.Ports)
	}

	return c
}

func since(info container.InspectResponse) time.Time {
	value := info.State.FinishedAt

	if info.State.Running || info.State.Paused {
		value = info.State.StartedAt
	}

	if info.State.Status == container.StateCreated {
		value = info.Created
	}

	at, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}
	}

	return at
}

func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case errdefs.IsNotFound(err):
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	case client.IsErrConnectionFailed(err):
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	default:
		return err
	}
}
