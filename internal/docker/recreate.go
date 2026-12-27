package docker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/thiagoa261/container-control/internal/store"
)

const (
	oldSuffix       = "-cc-old"
	settleTime      = 5 * time.Second
	settleInterval  = 500 * time.Millisecond
	rollbackTimeout = time.Minute
)

// SwapMemory guarda o estado do container antigo durante uma troca.
type SwapMemory interface {
	SaveSwap(ctx context.Context, swap store.Swap) error
	Swap(ctx context.Context, containerID string) (store.Swap, error)
	DeleteSwap(ctx context.Context, containerID string) error
}

// Recreate troca o container por um novo com a mesma configuração.
// O antigo só é removido depois que o novo se mantém no ar; se algo falhar, ele volta.
func (c *Client) Recreate(ctx context.Context, name string, pull bool) error {
	inspected, err := c.api.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
	if err != nil {
		return translate(err)
	}

	old := inspected.Container
	name = strings.TrimPrefix(old.Name, "/")

	spec, err := c.prepare(ctx, old, name, pull)
	if err != nil {
		return err
	}

	if err := c.swap(ctx, old, name, spec); err != nil {
		if rollbackErr := c.rollback(ctx, old, name); rollbackErr != nil {
			return fmt.Errorf("o container novo falhou (%w) e o antigo não voltou: %w", err, rollbackErr)
		}

		return fmt.Errorf("o container novo falhou e o antigo foi mantido: %w", err)
	}

	if _, err := c.api.ContainerRemove(ctx, old.ID, client.ContainerRemoveOptions{}); err != nil {
		return fmt.Errorf("o container novo está pronto, mas o antigo (%s) não foi removido: %w", name+oldSuffix, err)
	}

	c.forgetSwap(ctx, old.ID)

	return nil
}

// prepare faz tudo o que pode falhar antes de parar o container antigo.
func (c *Client) prepare(
	ctx context.Context,
	old container.InspectResponse,
	name string,
	pull bool,
) (client.ContainerCreateOptions, error) {
	none := client.ContainerCreateOptions{}

	_, err := c.Get(ctx, name+oldSuffix)
	if err == nil {
		return none, fmt.Errorf("existe um container %s de uma troca anterior; confira e remova antes de recriar", name+oldSuffix)
	}

	if !errors.Is(err, ErrNotFound) {
		return none, err
	}

	if err := c.checkNetworkGuests(ctx, old.ID); err != nil {
		return none, err
	}

	// Lidos antes do download: depois dele, a tag aponta para a imagem nova.
	defaults, err := c.oldDefaults(ctx, old.Image)
	if err != nil {
		return none, err
	}

	spec, err := buildSpec(old, defaults)
	if err != nil {
		return none, err
	}

	if pull {
		if err := c.pull(ctx, old.Config.Image); err != nil {
			return none, fmt.Errorf("não foi possível baixar a imagem %s: %w", old.Config.Image, err)
		}
	}

	current, err := c.imageConfig(ctx, old.Config.Image)
	if err != nil {
		return none, err
	}

	if current == nil {
		return none, fmt.Errorf("a imagem %s não está neste servidor", old.Config.Image)
	}

	if defaults == nil && ambiguousDefaults(old.Config, current) {
		return none, errors.New("a imagem usada por este container já foi apagada e o painel não sabe o que veio dela; recrie desta vez pelo Compose")
	}

	return spec, nil
}

func (c *Client) swap(ctx context.Context, old container.InspectResponse, name string, spec client.ContainerCreateOptions) error {
	if err := c.swaps.SaveSwap(ctx, swapOf(old)); err != nil {
		return err
	}

	if old.State.Running {
		if err := c.Stop(ctx, old.ID); err != nil {
			return err
		}
	}

	if _, err := c.api.ContainerRename(ctx, old.ID, client.ContainerRenameOptions{NewName: name + oldSuffix}); err != nil {
		return err
	}

	// Se o servidor reiniciar durante a troca, o Docker não pode subir os dois sobre os mesmos dados.
	if err := c.setRestartPolicy(ctx, old.ID, container.RestartPolicy{Name: container.RestartPolicyDisabled}); err != nil {
		return err
	}

	// Versões antigas do Docker aceitam só uma rede na criação; as demais entram em seguida.
	others := spec.NetworkingConfig.EndpointsConfig
	main := mainNetwork(old, others)
	spec.NetworkingConfig = &network.NetworkingConfig{}

	if settings := others[main]; settings != nil {
		spec.NetworkingConfig.EndpointsConfig = map[string]*network.EndpointSettings{main: settings}
	}

	created, err := c.api.ContainerCreate(ctx, spec)
	if err != nil {
		return err
	}

	for networkName, settings := range others {
		if networkName == main {
			continue
		}

		options := client.NetworkConnectOptions{Container: created.ID, EndpointConfig: settings}
		if _, err := c.api.NetworkConnect(ctx, networkName, options); err != nil {
			return err
		}
	}

	if !old.State.Running {
		return nil
	}

	if err := c.Start(ctx, created.ID); err != nil {
		return err
	}

	if err := c.waitSettled(ctx, created.ID); err != nil {
		return err
	}

	if old.State.Paused {
		return c.Pause(ctx, created.ID)
	}

	return nil
}

// waitSettled exige que o container siga no ar por alguns segundos, sem reiniciar.
func (c *Client) waitSettled(ctx context.Context, id string) error {
	deadline := time.Now().Add(settleTime)

	for {
		result, err := c.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err != nil {
			return translate(err)
		}

		state := result.Container.State
		if !state.Running || state.Restarting || result.Container.RestartCount > 0 {
			return fmt.Errorf("ele não se manteve no ar (código %d)", state.ExitCode)
		}

		if time.Now().After(deadline) {
			return nil
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(settleInterval):
		}
	}
}

func (c *Client) rollback(ctx context.Context, old container.InspectResponse, name string) error {
	// O prazo da troca pode já ter acabado; a volta precisa do seu próprio.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
	defer cancel()

	current, err := c.Get(ctx, name)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}

	if err == nil && current.ID != old.ID {
		if _, err := c.api.ContainerRemove(ctx, current.ID, client.ContainerRemoveOptions{Force: true}); err != nil {
			return err
		}
	}

	return c.bringBack(ctx, swapOf(old), name)
}

func swapOf(old container.InspectResponse) store.Swap {
	return store.Swap{
		ContainerID:   old.ID,
		RestartPolicy: string(old.HostConfig.RestartPolicy.Name),
		MaxRetries:    old.HostConfig.RestartPolicy.MaximumRetryCount,
		Running:       old.State.Running,
		Paused:        old.State.Paused,
	}
}

// bringBack devolve ao container antigo a política de reinício, o nome e o estado.
func (c *Client) bringBack(ctx context.Context, swap store.Swap, name string) error {
	policy := container.RestartPolicy{
		Name:              container.RestartPolicyMode(swap.RestartPolicy),
		MaximumRetryCount: swap.MaxRetries,
	}

	if err := c.setRestartPolicy(ctx, swap.ContainerID, policy); err != nil {
		return err
	}

	current, err := c.Get(ctx, swap.ContainerID)
	if err != nil {
		return err
	}

	if current.Name != name {
		if _, err := c.api.ContainerRename(ctx, swap.ContainerID, client.ContainerRenameOptions{NewName: name}); err != nil {
			return err
		}
	}

	if swap.Running {
		if err := c.Start(ctx, swap.ContainerID); err != nil {
			return err
		}
	}

	if swap.Paused {
		if err := c.Pause(ctx, swap.ContainerID); err != nil {
			return err
		}
	}

	c.forgetSwap(ctx, swap.ContainerID)

	return nil
}

func (c *Client) setRestartPolicy(ctx context.Context, id string, policy container.RestartPolicy) error {
	_, err := c.api.ContainerUpdate(ctx, id, client.ContainerUpdateOptions{RestartPolicy: &policy})

	return err
}

// forgetSwap não falha a troca: um registro que sobra não atrapalha as próximas.
func (c *Client) forgetSwap(ctx context.Context, id string) {
	if err := c.swaps.DeleteSwap(ctx, id); err != nil {
		slog.Warn("não foi possível apagar o registro da troca", "erro", err)
	}
}

// RecoverInterrupted devolve o nome aos containers que ficaram no meio de uma troca,
// por exemplo porque o servidor desligou naquele momento.
func (c *Client) RecoverInterrupted(ctx context.Context) error {
	result, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return translate(err)
	}

	for _, item := range result.Items {
		inspected, err := c.api.ContainerInspect(ctx, item.ID, client.ContainerInspectOptions{})
		if errdefs.IsNotFound(err) {
			continue
		}

		if err != nil {
			return translate(err)
		}

		name, interrupted := strings.CutSuffix(strings.TrimPrefix(inspected.Container.Name, "/"), oldSuffix)
		if !interrupted {
			continue
		}

		_, err = c.Get(ctx, name)
		if err == nil {
			slog.Warn("sobrou o container antigo de uma troca; confira e remova um dos dois", "atual", name, "antigo", name+oldSuffix)
			continue
		}

		if !errors.Is(err, ErrNotFound) {
			return err
		}

		if err := c.restore(ctx, inspected.Container, name); err != nil {
			return err
		}

		slog.Info("container recuperado de uma troca interrompida", "container", name)
	}

	return nil
}

func (c *Client) restore(ctx context.Context, old container.InspectResponse, name string) error {
	swap, err := c.swaps.Swap(ctx, old.ID)

	// Sem registro, a política de reinício é a única pista de que ele estava no ar.
	if errors.Is(err, store.ErrNotFound) {
		policy := old.HostConfig.RestartPolicy
		swap = swapOf(old)
		swap.Running = policy.IsAlways() || policy.IsUnlessStopped()
	} else if err != nil {
		return err
	}

	return c.bringBack(ctx, swap, name)
}

func (c *Client) checkNetworkGuests(ctx context.Context, id string) error {
	result, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return translate(err)
	}

	for _, item := range result.Items {
		if container.NetworkMode(item.HostConfig.NetworkMode).ConnectedContainer() == id {
			return fmt.Errorf("o container %s usa a rede deste; recrie os dois pelo Compose", strings.TrimPrefix(item.Names[0], "/"))
		}
	}

	return nil
}

func (c *Client) pull(ctx context.Context, reference string) error {
	response, err := c.api.ImagePull(ctx, reference, client.ImagePullOptions{})
	if err != nil {
		return translate(err)
	}
	defer response.Close()

	return response.Wait(ctx)
}

// mainNetwork devolve a rede usada na criação do container.
func mainNetwork(old container.InspectResponse, endpoints map[string]*network.EndpointSettings) string {
	mode := old.HostConfig.NetworkMode.NetworkName()
	if endpoints[mode] != nil {
		return mode
	}

	// O modo de rede pode guardar o ID em vez do nome.
	for name := range endpoints {
		if old.NetworkSettings.Networks[name].NetworkID == string(old.HostConfig.NetworkMode) {
			return name
		}
	}

	return ""
}
