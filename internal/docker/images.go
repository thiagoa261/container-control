package docker

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"github.com/containerd/errdefs"
	dockerspec "github.com/moby/docker-image-spec/specs-go/v1"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/thiagoa261/container-control/internal/store"
)

type imageConfig = dockerspec.DockerOCIImageConfig

// ImageMemory guarda a configuração padrão das imagens em uso.
//
// Quando uma imagem é reconstruída com a mesma tag, o Docker pode apagar o registro da
// antiga. Sem ele, não dá para saber o que o container herdou e o que foi escolhido.
type ImageMemory interface {
	SaveImageDefaults(ctx context.Context, imageID string, config []byte) error
	ImageDefaults(ctx context.Context, imageID string) ([]byte, error)
	KeepImageDefaults(ctx context.Context, imageIDs []string) error
}

// Remember registra os padrões das imagens usadas pelos containers atuais.
func (c *Client) Remember(ctx context.Context) error {
	result, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return translate(err)
	}

	inUse := []string{}
	for _, item := range result.Items {
		if slices.Contains(inUse, item.ImageID) {
			continue
		}

		inUse = append(inUse, item.ImageID)

		_, err := c.images.ImageDefaults(ctx, item.ImageID)
		if err == nil {
			continue
		}

		if !errors.Is(err, store.ErrNotFound) {
			return err
		}

		config, err := c.imageConfig(ctx, item.ImageID)
		if err != nil {
			return err
		}

		if config == nil {
			continue
		}

		encoded, err := json.Marshal(config)
		if err != nil {
			return err
		}

		if err := c.images.SaveImageDefaults(ctx, item.ImageID, encoded); err != nil {
			return err
		}
	}

	return c.images.KeepImageDefaults(ctx, inUse)
}

// KeepRemembering repete Remember a cada mudança, até o contexto acabar.
func (c *Client) KeepRemembering(ctx context.Context) {
	for range c.Changes(ctx) {
		if err := c.Remember(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("não foi possível registrar as imagens em uso", "erro", err)
		}
	}
}

// oldDefaults procura os padrões da imagem no Docker e depois no registro do painel.
// Devolve nil quando nenhum dos dois os conhece.
func (c *Client) oldDefaults(ctx context.Context, imageID string) (*imageConfig, error) {
	config, err := c.imageConfig(ctx, imageID)
	if config != nil || err != nil {
		return config, err
	}

	encoded, err := c.images.ImageDefaults(ctx, imageID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	config = &imageConfig{}

	return config, json.Unmarshal(encoded, config)
}

// imageConfig devolve nil quando a imagem não existe.
func (c *Client) imageConfig(ctx context.Context, reference string) (*imageConfig, error) {
	result, err := c.api.ImageInspect(ctx, reference)
	if errdefs.IsNotFound(err) {
		return nil, nil
	}

	if err != nil {
		return nil, translate(err)
	}

	if result.Config == nil {
		return &imageConfig{}, nil
	}

	return result.Config, nil
}

// ambiguousDefaults diz se algum valor do container difere da imagem nova sem que dê
// para saber se ele foi escolhido ou se só era o padrão da imagem antiga.
func ambiguousDefaults(config *container.Config, current *imageConfig) bool {
	if !slices.Equal(config.Cmd, current.Cmd) || !slices.Equal(config.Entrypoint, current.Entrypoint) {
		return true
	}

	return slices.ContainsFunc(current.Env, func(variable string) bool {
		name, _, _ := strings.Cut(variable, "=")
		defined := slices.ContainsFunc(config.Env, func(v string) bool { return strings.HasPrefix(v, name+"=") })

		return defined && !slices.Contains(config.Env, variable)
	})
}
