package mcp

import (
	"context"
	"errors"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

var errNotConfirmed = errors.New("recriar apaga os arquivos gravados fora dos volumes. " +
	"Explique isso à pessoa e, se ela aceitar, chame de novo com confirm igual a true")

// containerActions tem uma ferramenta por ação, para a pessoa poder liberar cada uma em separado.
var containerActions = []struct {
	action      string
	description string
	done        string
	destructive bool
}{
	{"start", "Inicia um container parado.", "iniciado", false},
	{"stop", "Para um container. Ele fica fora do ar até alguém iniciar.", "parado", true},
	{"pause", "Pausa um container: ele congela, mas continua na memória.", "pausado", true},
	{"unpause", "Retoma um container pausado.", "retomado", false},
	{"restart", "Reinicia um container. Ele fica fora do ar por alguns segundos.", "reiniciado", true},
}

type containerInput struct {
	Container string `json:"container" jsonschema:"nome do container"`
}

func (t *tools) addActions(server *sdk.Server) {
	for _, a := range containerActions {
		sdk.AddTool(server, &sdk.Tool{
			Name:        a.action + "_container",
			Description: a.description,
			Annotations: changes(a.destructive),
		}, func(ctx context.Context, _ *sdk.CallToolRequest, in containerInput) (*sdk.CallToolResult, message, error) {
			if err := t.Containers.Run(ctx, in.Container, a.action, t.actor()); err != nil {
				return nil, message{}, err
			}

			return nil, message{in.Container + " foi " + a.done}, nil
		})
	}

	sdk.AddTool(server, &sdk.Tool{
		Name: "recreate_container",
		Description: "Troca um container por um novo com a mesma configuração, para usar uma imagem mais nova. " +
			"Os volumes são mantidos, mas arquivos gravados fora deles são apagados. Pode levar alguns minutos.",
		Annotations: changes(true),
	}, t.recreate)
}

type recreateInput struct {
	Container string `json:"container" jsonschema:"nome do container"`
	Pull      bool   `json:"pull,omitempty" jsonschema:"baixa a versão mais nova da imagem antes"`
	Confirm   bool   `json:"confirm" jsonschema:"true só depois que a pessoa aceitar perder os arquivos fora dos volumes"`
}

func (t *tools) recreate(ctx context.Context, _ *sdk.CallToolRequest, in recreateInput) (*sdk.CallToolResult, message, error) {
	if !in.Confirm {
		return nil, message{}, errNotConfirmed
	}

	if err := t.Containers.Recreate(ctx, in.Container, in.Pull, t.actor()); err != nil {
		return nil, message{}, err
	}

	return nil, message{in.Container + " foi recriado"}, nil
}
