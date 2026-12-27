package docker

import (
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
)

const oldID = "0123456789abcdef0123456789abcdef"

func oldContainer() container.InspectResponse {
	return container.InspectResponse{
		ID:   oldID,
		Name: "/banco",
		Config: &container.Config{
			Hostname:   oldID[:12],
			Image:      "postgres:18",
			Env:        []string{"PATH=/usr/bin", "SENHA=segredo", "PGDATA=/dados"},
			Cmd:        []string{"postgres"},
			Entrypoint: []string{"entrypoint.sh"},
			WorkingDir: "/",
			Labels: map[string]string{
				"com.docker.compose.project": "loja",
				"versao":                     "1",
			},
		},
		HostConfig: &container.HostConfig{
			NetworkMode:   "loja_default",
			RestartPolicy: container.RestartPolicy{Name: "always"},
			PortBindings: network.PortMap{
				network.MustParsePort("5432/tcp"): {{HostPort: "5432"}},
			},
			Resources: container.Resources{Memory: 512 << 20},
		},
		NetworkSettings: &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
			"loja_default": {
				Aliases:    []string{"banco", "db", oldID[:12]},
				IPAMConfig: &network.EndpointIPAMConfig{IPv4Address: netip.MustParseAddr("172.20.0.9")},
				DriverOpts: map[string]string{"opcao": "1"},
				GwPriority: 7,
				NetworkID:  "rede",
				EndpointID: "ponta",
				IPAddress:  netip.MustParseAddr("172.20.0.9"),
				Gateway:    netip.MustParseAddr("172.20.0.1"),
				MacAddress: network.HardwareAddr{2, 0, 0, 0, 0, 1},
			},
		}},
	}
}

func oldDefaults() *imageConfig {
	config := &imageConfig{}
	config.Env = []string{"PATH=/usr/bin", "PGDATA=/var/lib/postgresql"}
	config.Cmd = []string{"postgres"}
	config.Entrypoint = []string{"entrypoint.sh"}
	config.WorkingDir = "/"
	config.Labels = map[string]string{"versao": "1"}

	return config
}

func TestBuildSpecKeepsTheConfiguration(t *testing.T) {
	old := oldContainer()

	spec, err := buildSpec(old, oldDefaults())
	if err != nil {
		t.Fatal(err)
	}

	if spec.Name != "banco" || spec.Config.Image != "postgres:18" {
		t.Errorf("nome = %q, imagem = %q", spec.Name, spec.Config.Image)
	}

	if spec.HostConfig.Memory != 512<<20 || spec.HostConfig.RestartPolicy.Name != "always" {
		t.Errorf("limites ou reinício perdidos: %+v", spec.HostConfig)
	}

	if !reflect.DeepEqual(spec.HostConfig.PortBindings, old.HostConfig.PortBindings) {
		t.Error("portas perdidas")
	}

	if spec.Config.Labels["com.docker.compose.project"] != "loja" {
		t.Error("labels do Compose perdidos")
	}
}

func TestBuildSpecDropsWhatCameFromTheOldImage(t *testing.T) {
	spec, err := buildSpec(oldContainer(), oldDefaults())
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"SENHA=segredo", "PGDATA=/dados"}; !slices.Equal(spec.Config.Env, want) {
		t.Errorf("Env = %v", spec.Config.Env)
	}

	if spec.Config.Cmd != nil || spec.Config.Entrypoint != nil || spec.Config.WorkingDir != "" {
		t.Errorf("padrões da imagem antiga ficaram: %+v", spec.Config)
	}

	if _, found := spec.Config.Labels["versao"]; found {
		t.Error("label da imagem antiga ficou")
	}

	if old := oldContainer(); len(old.Config.Labels) != 2 {
		t.Error("a configuração antiga foi alterada")
	}
}

func TestBuildSpecKeepsACustomCommand(t *testing.T) {
	custom := oldContainer()
	custom.Config.Cmd = []string{"postgres", "-c", "max_connections=50"}

	spec, err := buildSpec(custom, oldDefaults())
	if err != nil {
		t.Fatal(err)
	}

	if len(spec.Config.Cmd) != 3 || spec.Config.Entrypoint != nil {
		t.Errorf("Cmd = %v, Entrypoint = %v", spec.Config.Cmd, spec.Config.Entrypoint)
	}

	// Com entrypoint próprio, o Docker não herda o comando da imagem: os dois precisam ficar.
	custom = oldContainer()
	custom.Config.Entrypoint = []string{"meu.sh"}

	spec, err = buildSpec(custom, oldDefaults())
	if err != nil {
		t.Fatal(err)
	}

	if len(spec.Config.Entrypoint) != 1 || len(spec.Config.Cmd) != 1 {
		t.Errorf("Cmd = %v, Entrypoint = %v", spec.Config.Cmd, spec.Config.Entrypoint)
	}
}

func TestBuildSpecWithoutTheOldImageKeepsEverything(t *testing.T) {
	spec, err := buildSpec(oldContainer(), nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(spec.Config.Env) != 3 || len(spec.Config.Cmd) != 1 || len(spec.Config.Labels) != 2 {
		t.Errorf("configuração perdida: %+v", spec.Config)
	}
}

func TestBuildSpecKeepsAnonymousVolumes(t *testing.T) {
	old := oldContainer()
	old.HostConfig.Binds = []string{"/srv/conf:/conf:ro", "nomeado:/nomeado"}
	old.HostConfig.Mounts = []mount.Mount{
		{Type: mount.TypeVolume, Target: "/sem-nome"},
		{Type: mount.TypeVolume, Source: "fixo", Target: "/fixo"},
	}
	old.Mounts = []container.MountPoint{
		{Type: mount.TypeBind, Source: "/srv/conf", Destination: "/conf"},
		{Type: mount.TypeVolume, Name: "nomeado", Destination: "/nomeado", RW: true},
		{Type: mount.TypeVolume, Name: "aaa111", Destination: "/var/lib/postgresql", RW: true},
		{Type: mount.TypeVolume, Name: "bbb222", Destination: "/leitura", RW: false},
		{Type: mount.TypeVolume, Name: "ccc333", Destination: "/sem-nome", RW: true},
		{Type: mount.TypeVolume, Name: "fixo", Destination: "/fixo", RW: true},
	}

	spec, err := buildSpec(old, oldDefaults())
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"/srv/conf:/conf:ro", "nomeado:/nomeado", "aaa111:/var/lib/postgresql", "bbb222:/leitura:ro"}
	if !slices.Equal(spec.HostConfig.Binds, want) {
		t.Errorf("Binds = %v", spec.HostConfig.Binds)
	}

	if got := spec.HostConfig.Mounts[0].Source; got != "ccc333" {
		t.Errorf("o volume sem nome virou %q", got)
	}

	if old.HostConfig.Mounts[0].Source != "" || len(old.HostConfig.Binds) != 2 {
		t.Error("a configuração antiga foi alterada")
	}
}

func TestBuildSpecHostname(t *testing.T) {
	old := oldContainer()

	spec, _ := buildSpec(old, nil)
	if spec.Config.Hostname != "" {
		t.Errorf("o hostname gerado ficou: %q", spec.Config.Hostname)
	}

	old.Config.Hostname = "meu-host"

	spec, _ = buildSpec(old, nil)
	if spec.Config.Hostname != "meu-host" {
		t.Errorf("o hostname escolhido sumiu: %q", spec.Config.Hostname)
	}
}

func TestBuildSpecNetworks(t *testing.T) {
	spec, err := buildSpec(oldContainer(), nil)
	if err != nil {
		t.Fatal(err)
	}

	got := spec.NetworkingConfig.EndpointsConfig["loja_default"]
	want := &network.EndpointSettings{
		Aliases:    []string{"banco", "db"},
		IPAMConfig: &network.EndpointIPAMConfig{IPv4Address: netip.MustParseAddr("172.20.0.9")},
		DriverOpts: map[string]string{"opcao": "1"},
		GwPriority: 7,
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("rede = %+v", got)
	}
}

func TestBuildSpecRefusesWhatItCannotRebuild(t *testing.T) {
	autoRemove := oldContainer()
	autoRemove.HostConfig.AutoRemove = true

	shared := oldContainer()
	shared.HostConfig.NetworkMode = "container:abc"

	for want, old := range map[string]container.InspectResponse{"--rm": autoRemove, "rede de outro": shared} {
		if _, err := buildSpec(old, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("erro = %v, esperado algo com %q", err, want)
		}
	}
}

func TestAmbiguousDefaults(t *testing.T) {
	config := oldContainer().Config

	same := oldDefaults()
	same.Env = []string{"PATH=/usr/bin", "NOVA=1"}
	if ambiguousDefaults(config, same) {
		t.Error("nada mudou entre as imagens: não há dúvida")
	}

	newCmd := oldDefaults()
	newCmd.Env = nil
	newCmd.Cmd = []string{"outro"}
	if !ambiguousDefaults(config, newCmd) {
		t.Error("o comando diferente pode ser da imagem antiga ou uma escolha")
	}

	newEnv := oldDefaults()
	newEnv.Env = []string{"PGDATA=/outro"}
	if !ambiguousDefaults(config, newEnv) {
		t.Error("a variável diferente pode ser da imagem antiga ou uma escolha")
	}
}
