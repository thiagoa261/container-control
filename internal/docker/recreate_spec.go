package docker

import (
	"errors"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

const shortIDLength = 12

// buildSpec monta a configuração de um container igual ao antigo.
//
// O inspect mistura o que foi escolhido na criação com o que o Docker
// preencheu sozinho. Aqui sai tudo o que veio do Docker ou da imagem antiga.
// defaults é nil quando não se sabe o que veio da imagem; nesse caso nada dela é retirado.
func buildSpec(old container.InspectResponse, defaults *imageConfig) (client.ContainerCreateOptions, error) {
	if old.HostConfig.AutoRemove {
		return client.ContainerCreateOptions{}, errors.New("este container foi criado com --rm e some ao parar, então não dá para recriar")
	}

	if old.HostConfig.NetworkMode.IsContainer() {
		return client.ContainerCreateOptions{}, errors.New("este container usa a rede de outro container; recrie pelo Compose")
	}

	shortID := old.ID[:shortIDLength]

	config := *old.Config
	if config.Hostname == shortID {
		config.Hostname = ""
	}

	if defaults != nil {
		dropImageDefaults(&config, defaults)
	}

	hostConfig := *old.HostConfig
	keepVolumes(&hostConfig, old.Mounts)

	return client.ContainerCreateOptions{
		Name:             strings.TrimPrefix(old.Name, "/"),
		Config:           &config,
		HostConfig:       &hostConfig,
		NetworkingConfig: &network.NetworkingConfig{EndpointsConfig: endpoints(old, shortID)},
	}, nil
}

func dropImageDefaults(config *container.Config, defaults *imageConfig) {
	config.Env = slices.DeleteFunc(slices.Clone(config.Env), func(variable string) bool {
		return slices.Contains(defaults.Env, variable)
	})

	config.Labels = maps.Clone(config.Labels)
	maps.DeleteFunc(config.Labels, func(key, value string) bool {
		original, found := defaults.Labels[key]

		return found && original == value
	})

	// O comando da imagem só é herdado quando o entrypoint também é o dela.
	if slices.Equal(config.Entrypoint, defaults.Entrypoint) {
		sameCmd := slices.Equal(config.Cmd, defaults.Cmd)

		if sameCmd {
			config.Cmd = nil
		}

		if sameCmd || len(config.Cmd) > 0 {
			config.Entrypoint = nil
		}
	}

	if config.WorkingDir == defaults.WorkingDir {
		config.WorkingDir = ""
	}

	if config.User == defaults.User {
		config.User = ""
	}

	if config.StopSignal == defaults.StopSignal {
		config.StopSignal = ""
	}

	if sameHealthcheck(config.Healthcheck, defaults.Healthcheck) {
		config.Healthcheck = nil
	}
}

func sameHealthcheck(a, b *container.HealthConfig) bool {
	if a == nil || b == nil {
		return a == b
	}

	return slices.Equal(a.Test, b.Test) &&
		a.Interval == b.Interval &&
		a.Timeout == b.Timeout &&
		a.StartPeriod == b.StartPeriod &&
		a.StartInterval == b.StartInterval &&
		a.Retries == b.Retries
}

// keepVolumes aponta para os volumes em uso pelo nome. Sem isso, um volume
// anônimo seria trocado por um vazio e os dados pareceriam perdidos.
func keepVolumes(hostConfig *container.HostConfig, inUse []container.MountPoint) {
	hostConfig.Binds = slices.Clone(hostConfig.Binds)
	hostConfig.Mounts = slices.Clone(hostConfig.Mounts)

	for _, point := range inUse {
		if point.Type != mount.TypeVolume || hasBind(hostConfig.Binds, point.Destination) {
			continue
		}

		i := slices.IndexFunc(hostConfig.Mounts, func(m mount.Mount) bool { return path.Clean(m.Target) == path.Clean(point.Destination) })
		if i >= 0 {
			hostConfig.Mounts[i].Source = point.Name
			continue
		}

		bind := point.Name + ":" + point.Destination
		if !point.RW {
			bind += ":ro"
		}

		hostConfig.Binds = append(hostConfig.Binds, bind)
	}
}

func hasBind(binds []string, destination string) bool {
	return slices.ContainsFunc(binds, func(bind string) bool {
		parts := strings.Split(bind, ":")

		return len(parts) > 1 && path.Clean(parts[1]) == path.Clean(destination)
	})
}

func endpoints(old container.InspectResponse, shortID string) map[string]*network.EndpointSettings {
	result := map[string]*network.EndpointSettings{}
	if old.NetworkSettings == nil {
		return result
	}

	for name, current := range old.NetworkSettings.Networks {
		// As redes padrão do Docker não aceitam configuração própria.
		if name == "bridge" || name == "host" || name == "none" {
			continue
		}

		result[name] = &network.EndpointSettings{
			IPAMConfig: current.IPAMConfig,
			DriverOpts: current.DriverOpts,
			GwPriority: current.GwPriority,
			Links:      current.Links,
			Aliases: slices.DeleteFunc(slices.Clone(current.Aliases), func(alias string) bool {
				return alias == shortID
			}),
		}
	}

	return result
}
