package views

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/thiagoa261/container-control/internal/docker"
	"github.com/thiagoa261/container-control/internal/schedule"
)

const looseGroup = "Avulsos"

type ContainerRow struct {
	docker.Container
	Pending string
	Spans   []schedule.Span

	// ReturnsAt é quando a agenda religa o container que ela parou; zero nos demais casos.
	ReturnsAt time.Time
}

type ContainerGroup struct {
	Name string
	Rows []ContainerRow
}

type ContainersData struct {
	Shell       Shell
	Rows        []ContainerRow
	Now         time.Time
	Unavailable bool
}

func GroupByProject(rows []ContainerRow) []ContainerGroup {
	byName := map[string][]ContainerRow{}
	for _, row := range rows {
		byName[row.Project] = append(byName[row.Project], row)
	}

	groups := make([]ContainerGroup, 0, len(byName))
	for name, rows := range byName {
		slices.SortFunc(rows, func(a, b ContainerRow) int { return cmp.Compare(a.Name, b.Name) })
		groups = append(groups, ContainerGroup{Name: name, Rows: rows})
	}

	slices.SortFunc(groups, func(a, b ContainerGroup) int {
		if (a.Name == "") != (b.Name == "") {
			return cmp.Compare(b.Name, a.Name)
		}

		return cmp.Compare(a.Name, b.Name)
	})

	for i := range groups {
		if groups[i].Name == "" {
			groups[i].Name = looseGroup
		}
	}

	return groups
}

// Summary responde, em uma frase, se está tudo de pé.
func Summary(rows []ContainerRow, now time.Time) string {
	var failed []ContainerRow
	running := 0

	for _, row := range rows {
		if row.Failed() && row.ReturnsAt.IsZero() {
			failed = append(failed, row)
		}

		if row.State == "running" {
			running++
		}
	}

	switch {
	case len(rows) == 0:
		return "Nenhum container nesta máquina"
	case len(failed) == 1:
		return fmt.Sprintf("%s %s %s", failed[0].Name, failureReason(failed[0]), Elapsed(failed[0].Since, now))
	case len(failed) > 1:
		return fmt.Sprintf("%d containers com erro: %s", len(failed), joinNames(failed))
	case len(rows) == 1 && running == 1:
		return "1 container, no ar"
	case running == len(rows):
		return fmt.Sprintf("%d containers, todos no ar", len(rows))
	case len(rows) == 1:
		return "1 container, parado"
	default:
		return fmt.Sprintf("%d containers, %d no ar", len(rows), running)
	}
}

func failureReason(row ContainerRow) string {
	switch {
	case row.OOMKilled:
		return "ficou sem memória"
	case row.State == "restarting":
		return "está reiniciando sem parar"
	default:
		return fmt.Sprintf("saiu com código %d", row.ExitCode)
	}
}

func joinNames(rows []ContainerRow) string {
	names := make([]string, len(rows))
	for i, row := range rows {
		names[i] = row.Name
	}

	last := len(names) - 1

	return strings.Join(names[:last], ", ") + " e " + names[last]
}

func Elapsed(since, now time.Time) string {
	if since.IsZero() {
		return ""
	}

	elapsed := now.Sub(since)
	days := int(elapsed.Hours()) / 24

	switch {
	case elapsed < time.Minute:
		return "agora há pouco"
	case elapsed < time.Hour:
		return fmt.Sprintf("há %d min", int(elapsed.Minutes()))
	case days == 0:
		return fmt.Sprintf("há %d h", int(elapsed.Hours()))
	case days == 1:
		return "há 1 dia"
	default:
		return fmt.Sprintf("há %d dias", days)
	}
}

// portsLabel encurta "3000→3000/tcp" para "3000", que é o caso comum.
func portsLabel(ports []string) string {
	labels := make([]string, len(ports))
	for i, port := range ports {
		label := strings.TrimSuffix(port, "/tcp")

		if host, inside, _ := strings.Cut(label, "→"); host == inside {
			label = host
		}

		labels[i] = label
	}

	return strings.Join(labels, ", ")
}

func stateLabel(row ContainerRow) string {
	pending := map[string]string{
		"start":    "Iniciando…",
		"stop":     "Parando…",
		"pause":    "Pausando…",
		"unpause":  "Retomando…",
		"restart":  "Reiniciando…",
		"recreate": "Recriando…",
	}

	if label := pending[row.Pending]; label != "" {
		return label
	}

	switch {
	case !row.ReturnsAt.IsZero() && row.State == "paused":
		return "Pausado pela agenda"
	case !row.ReturnsAt.IsZero():
		return "Parado pela agenda"
	case row.State == "restarting":
		return "Reiniciando"
	case row.Failed():
		return "Saiu com erro"
	case row.State == "running":
		return "No ar"
	case row.State == "paused":
		return "Pausado"
	default:
		return "Parado"
	}
}

func stateDetail(row ContainerRow, now time.Time) string {
	if !row.ReturnsAt.IsZero() {
		return "Volta às " + row.ReturnsAt.Format("15:04")
	}

	elapsed := Elapsed(row.Since, now)

	if row.Failed() && row.State == "exited" {
		reason := fmt.Sprintf("Código %d", row.ExitCode)
		if row.OOMKilled {
			reason = "Sem memória"
		}

		return reason + ", " + elapsed
	}

	return elapsed
}

func stateDot(row ContainerRow) string {
	switch {
	case !row.ReturnsAt.IsZero():
		return "dot"
	case row.Failed():
		return "dot dot-failed"
	case row.State == "running":
		return "dot dot-running"
	default:
		return "dot"
	}
}

type actionItem struct {
	Name    string
	Label   string
	Confirm bool
}

var (
	startAction    = actionItem{Name: "start", Label: "Iniciar"}
	unpauseAction  = actionItem{Name: "unpause", Label: "Retomar"}
	pauseAction    = actionItem{Name: "pause", Label: "Pausar"}
	stopAction     = actionItem{Name: "stop", Label: "Parar", Confirm: true}
	restartAction  = actionItem{Name: "restart", Label: "Reiniciar", Confirm: true}
	recreateAction = actionItem{Name: "recreate", Label: "Recriar", Confirm: true}
)

// actionsFor devolve a ação que fica visível na linha, se houver, e as do menu.
func actionsFor(state string) (primary *actionItem, menu []actionItem) {
	switch state {
	case "running":
		return nil, []actionItem{restartAction, pauseAction, stopAction, recreateAction}
	case "restarting":
		return nil, []actionItem{restartAction, stopAction, recreateAction}
	case "paused":
		return &unpauseAction, []actionItem{stopAction, recreateAction}
	default:
		return &startAction, []actionItem{recreateAction}
	}
}

type Confirmation struct {
	Action string
	Title  string
	Text   string
	Button string
}

func ConfirmationFor(action, name string) (Confirmation, bool) {
	c := Confirmation{Action: action}

	switch action {
	case "stop":
		c.Title = "Parar " + name + "?"
		c.Text = "O que depende dele para de funcionar até você iniciar de novo."
		c.Button = "Parar"
	case "restart":
		c.Title = "Reiniciar " + name + "?"
		c.Text = "Ele fica fora do ar por alguns segundos."
		c.Button = "Reiniciar"
	case "recreate":
		c.Title = "Recriar " + name + "?"
		c.Text = "Um container novo entra no lugar, com a mesma configuração e os mesmos volumes. Arquivos gravados fora dos volumes são apagados. Se ele não subir, o atual volta."
		c.Button = "Recriar"
	default:
		return Confirmation{}, false
	}

	return c, true
}
