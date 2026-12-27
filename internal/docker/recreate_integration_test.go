//go:build integration

package docker

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/client"
)

func containerID(t *testing.T, name string) string {
	t.Helper()

	return docker(t, "inspect", "-f", "{{.Id}}", name)
}

func hasContainer(name string) bool {
	return exec.Command("docker", "container", "inspect", name).Run() == nil
}

// buildImage cria uma imagem de teste a partir do alpine, com as instruções informadas.
func buildImage(t *testing.T, tag, instructions string) {
	t.Helper()

	cmd := exec.Command("docker", "build", "-q", "-t", tag, "-")
	cmd.Stdin = strings.NewReader("FROM alpine\n" + instructions)

	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("docker build: %v\n%s", err, output)
	}
}

func remember(t *testing.T, c *Client) {
	t.Helper()

	if err := c.Remember(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func testImage(t *testing.T, name string) string {
	t.Helper()

	tag := name + ":teste"
	t.Cleanup(func() { exec.Command("docker", "rmi", "-f", tag).Run() })

	return tag
}

func TestRecreateKeepsVolumesAndNetworks(t *testing.T) {
	t.Parallel()

	c, name := newTestClient(t), testName(t)
	networks := []string{name + "-a", name + "-b"}

	t.Cleanup(func() {
		exec.Command("docker", "rm", "-f", "-v", name).Run()
		exec.Command("docker", append([]string{"network", "rm"}, networks...)...).Run()
	})

	for _, n := range networks {
		exec.Command("docker", "network", "rm", n).Run()
		docker(t, "network", "create", n)
	}

	docker(t, "run", "-d", "--init", "--name", name, "-v", "/dados", "-e", "COR=azul", "-p", "127.0.0.1::80",
		"--network", networks[0], "--network-alias", "banco", "alpine", "sleep", "300")
	docker(t, "network", "connect", "--alias", "reserva", networks[1], name)
	docker(t, "exec", name, "sh", "-c", "echo importante > /dados/arquivo")
	before := containerID(t, name)

	if err := c.Recreate(context.Background(), name, false); err != nil {
		t.Fatal(err)
	}

	if containerID(t, name) == before {
		t.Error("o container não foi recriado")
	}

	if got := docker(t, "exec", name, "cat", "/dados/arquivo"); got != "importante" {
		t.Errorf("os dados do volume sumiram: %q", got)
	}

	if got := docker(t, "exec", name, "printenv", "COR"); got != "azul" {
		t.Errorf("COR = %q", got)
	}

	for i, alias := range []string{"banco", "reserva"} {
		got := docker(t, "inspect", "-f", `{{json (index .NetworkSettings.Networks "`+networks[i]+`").Aliases}}`, name)
		if !strings.Contains(got, `"`+alias+`"`) || strings.Contains(got, before[:12]) {
			t.Errorf("aliases em %s = %s", networks[i], got)
		}
	}

	if hasContainer(name + "-cc-old") {
		t.Error("o container antigo ficou para trás")
	}
}

func TestRecreateUsesTheNewImage(t *testing.T) {
	t.Parallel()

	c, name := newTestClient(t), testName(t)
	tag := testImage(t, name)

	buildImage(t, tag, "ENV VERSAO=1\nCMD [\"sleep\", \"300\"]")
	docker(t, "run", "-d", "--init", "--name", name, tag)
	remember(t, c)
	buildImage(t, tag, "ENV VERSAO=2\nCMD [\"sleep\", \"301\"]")

	if err := c.Recreate(context.Background(), name, false); err != nil {
		t.Fatal(err)
	}

	if got := docker(t, "exec", name, "printenv", "VERSAO"); got != "2" {
		t.Errorf("VERSAO = %s", got)
	}

	if got := docker(t, "inspect", "-f", "{{json .Config.Cmd}}", name); got != `["sleep","301"]` {
		t.Errorf("Cmd = %s", got)
	}
}

func TestRecreateRefusesWhenItCannotTellTheOldDefaults(t *testing.T) {
	t.Parallel()

	c, name := newTestClient(t), testName(t)
	tag := testImage(t, name)

	buildImage(t, tag, "CMD [\"sleep\", \"300\"]")
	docker(t, "run", "-d", "--init", "--name", name, tag)
	before := containerID(t, name)
	buildImage(t, tag, "CMD [\"sleep\", \"301\"]")

	if exec.Command("docker", "image", "inspect", docker(t, "inspect", "-f", "{{.Image}}", name)).Run() == nil {
		t.Skip("este Docker ainda guarda a imagem antiga")
	}

	if err := c.Recreate(context.Background(), name, false); err == nil || !strings.Contains(err.Error(), "Compose") {
		t.Errorf("erro = %v", err)
	}

	if containerID(t, name) != before || docker(t, "inspect", "-f", "{{.State.Status}}", name) != "running" {
		t.Error("o container foi alterado")
	}
}

func TestRecreateRollsBackWhenTheNewOneFails(t *testing.T) {
	t.Parallel()

	c, name := newTestClient(t), testName(t)
	tag := testImage(t, name)

	buildImage(t, tag, "CMD [\"sleep\", \"300\"]")
	docker(t, "run", "-d", "--init", "--restart", "always", "--name", name, tag)
	before := containerID(t, name)
	remember(t, c)
	buildImage(t, tag, "CMD [\"sh\", \"-c\", \"sleep 1; exit 3\"]")

	if err := c.Recreate(context.Background(), name, false); err == nil {
		t.Fatal("deveria falhar")
	}

	if containerID(t, name) != before {
		t.Error("o container antigo não voltou")
	}

	if got := docker(t, "inspect", "-f", "{{.State.Status}}", name); got != "running" {
		t.Errorf("estado = %s", got)
	}

	if got := restartPolicy(t, name); got != "always" {
		t.Errorf("política = %s", got)
	}
}

func TestRecreateKeepsAStoppedContainerStopped(t *testing.T) {
	t.Parallel()

	c, name := newTestClient(t), testName(t)
	docker(t, "create", "--name", name, "alpine", "sleep", "300")
	before := containerID(t, name)

	if err := c.Recreate(context.Background(), name, false); err != nil {
		t.Fatal(err)
	}

	if containerID(t, name) == before {
		t.Error("o container não foi recriado")
	}

	if got := docker(t, "inspect", "-f", "{{.State.Status}}", name); got != "created" {
		t.Errorf("estado = %s", got)
	}
}

func TestRecreateDoesNotStopAnythingWhenThePullFails(t *testing.T) {
	t.Parallel()

	c, name := newTestClient(t), testName(t)
	tag := testImage(t, name)

	buildImage(t, tag, "CMD [\"sleep\", \"300\"]")
	docker(t, "run", "-d", "--init", "--name", name, tag)
	startedAt := docker(t, "inspect", "-f", "{{.State.StartedAt}}", name)

	if err := c.Recreate(context.Background(), name, true); err == nil {
		t.Fatal("deveria falhar")
	}

	if docker(t, "inspect", "-f", "{{.State.StartedAt}}", name) != startedAt {
		t.Error("o container foi parado")
	}
}

func TestRecreateRefusesWhenAnotherContainerSharesTheNetwork(t *testing.T) {
	t.Parallel()

	c, name := newTestClient(t), testName(t)
	guest := name + "-vizinho"
	t.Cleanup(func() { exec.Command("docker", "rm", "-f", guest).Run() })

	docker(t, "run", "-d", "--init", "--name", name, "alpine", "sleep", "300")
	docker(t, "create", "--name", guest, "--network", "container:"+name, "alpine", "true")
	before := containerID(t, name)

	err := c.Recreate(context.Background(), name, false)
	if err == nil || !strings.Contains(err.Error(), guest) {
		t.Errorf("erro = %v", err)
	}

	if containerID(t, name) != before {
		t.Error("o container foi trocado")
	}
}

func TestRecoverInterruptedRestoresTheName(t *testing.T) {
	c, name := newTestClient(t), testName(t)
	docker(t, "create", "--name", name+"-cc-old", "--restart", "unless-stopped", "--init", "alpine", "sleep", "300")

	if err := c.RecoverInterrupted(context.Background()); err != nil {
		t.Fatal(err)
	}

	if hasContainer(name + "-cc-old") {
		t.Error("o nome antigo não foi devolvido")
	}

	if got := docker(t, "inspect", "-f", "{{.State.Status}}", name); got != "running" {
		t.Errorf("estado = %s", got)
	}
}

func restartPolicy(t *testing.T, name string) string {
	t.Helper()

	return docker(t, "inspect", "-f", "{{.HostConfig.RestartPolicy.Name}}", name)
}

// Com os dois armados, o Docker poderia subir ambos sobre os mesmos dados ao reiniciar.
func TestRecreateKeepsTheOldOneFromStartingByItself(t *testing.T) {
	t.Parallel()

	c, name := newTestClient(t), testName(t)
	docker(t, "run", "-d", "--init", "--restart", "always", "--name", name, "alpine", "sleep", "300")

	done := make(chan error, 1)
	go func() { done <- c.Recreate(context.Background(), name, false) }()

	for deadline := time.Now().Add(15 * time.Second); !hasContainer(name+"-cc-old") || !hasContainer(name); {
		if time.Now().After(deadline) {
			t.Fatal("a troca não começou")
		}

		time.Sleep(50 * time.Millisecond)
	}

	if got := restartPolicy(t, name+"-cc-old"); got != "no" {
		t.Errorf("política do antigo durante a troca = %s", got)
	}

	if err := <-done; err != nil {
		t.Fatal(err)
	}

	if got := restartPolicy(t, name); got != "always" {
		t.Errorf("política do novo = %s", got)
	}
}

func TestRecoverInterruptedBringsBackWhatWasRunning(t *testing.T) {
	for _, policy := range []string{"no", "always"} {
		t.Run(policy, func(t *testing.T) {
			ctx := context.Background()
			c, name := newTestClient(t), testName(t)
			docker(t, "run", "-d", "--init", "--restart", policy, "--name", name, "alpine", "sleep", "300")

			inspected, err := c.api.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
			if err != nil {
				t.Fatal(err)
			}

			spec, err := c.prepare(ctx, inspected.Container, name, false)
			if err != nil {
				t.Fatal(err)
			}

			if err := c.swap(ctx, inspected.Container, name, spec); err != nil {
				t.Fatal(err)
			}

			docker(t, "rm", "-f", name)

			if err := c.RecoverInterrupted(ctx); err != nil {
				t.Fatal(err)
			}

			if got := docker(t, "inspect", "-f", "{{.State.Status}}", name); got != "running" {
				t.Errorf("estado = %s", got)
			}

			if got := restartPolicy(t, name); got != policy {
				t.Errorf("política = %s", got)
			}
		})
	}
}

func TestRecreateAcceptsAVolumePathWithATrailingSlash(t *testing.T) {
	t.Parallel()

	c, name := newTestClient(t), testName(t)
	volume := name + "-dados"
	t.Cleanup(func() {
		exec.Command("docker", "rm", "-f", name).Run()
		exec.Command("docker", "volume", "rm", "-f", volume).Run()
	})

	docker(t, "run", "-d", "--init", "--name", name, "-v", volume+":/dados/", "alpine", "sleep", "300")

	if err := c.Recreate(context.Background(), name, false); err != nil {
		t.Fatal(err)
	}
}
