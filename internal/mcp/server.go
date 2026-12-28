// Package mcp deixa programas de IA usarem o painel, com as mesmas ações das telas.
package mcp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thiagoa261/container-control/internal/auth"
	"github.com/thiagoa261/container-control/internal/containers"
	"github.com/thiagoa261/container-control/internal/schedule"
	"github.com/thiagoa261/container-control/internal/store"
)

const instructions = `Painel que controla os containers Docker de um servidor.
Use list_containers para descobrir os nomes antes de agir. Antes de parar, pausar, reiniciar ou recriar algo que a pessoa não citou pelo nome, confirme com ela.
Containers com "protected" não aceitam ações. Os horários da agenda seguem o fuso do painel, e os containers ficam parados entre "start" e "end".`

type Deps struct {
	Store      *store.Store
	Tokens     *auth.Tokens
	Containers *containers.Service
	Book       *schedule.Book
	Location   *time.Location
}

type tokenKey struct{}

// NewHandler exige um token em cada requisição. A sessão do navegador não vale aqui.
func NewHandler(deps Deps) http.Handler {
	schemas := sdk.NewSchemaCache()

	server := func(r *http.Request) *sdk.Server {
		token := r.Context().Value(tokenKey{}).(store.Token)

		return newServer(deps, token, schemas)
	}

	handler := sdk.NewStreamableHTTPHandler(server, &sdk.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
		// Atrás de um proxy, a conexão chega de localhost com o domínio de fora. Quem protege é o token.
		DisableLocalhostProtection: true,
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, err := deps.Tokens.Find(r.Context(), bearerToken(r))

		if errors.Is(err, store.ErrNotFound) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "token inválido ou revogado", http.StatusUnauthorized)

			return
		}

		if err != nil {
			slog.Error("falha ao conferir o token", "erro", err)
			http.Error(w, "erro interno", http.StatusInternalServerError)

			return
		}

		handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tokenKey{}, token)))
	})
}

func bearerToken(r *http.Request) string {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return ""
	}

	return strings.TrimSpace(token)
}

// newServer só registra o que o token pode usar, então o resto nem aparece para a IA.
func newServer(deps Deps, token store.Token, schemas *sdk.SchemaCache) *sdk.Server {
	server := sdk.NewServer(
		&sdk.Implementation{Name: "container-control", Title: "Container Control", Version: "1.0.0"},
		&sdk.ServerOptions{Instructions: instructions, SchemaCache: schemas},
	)

	t := &tools{Deps: deps, token: token}
	t.addReading(server)

	if token.FullAccess {
		t.addActions(server)
		t.addScheduleChanges(server)
	}

	return server
}

type tools struct {
	Deps
	token store.Token
}

func (t *tools) actor() containers.Actor {
	return containers.Actor{
		Origin:    containers.OriginManual,
		Username:  t.token.Username,
		TokenName: t.token.Name,
	}
}

func readOnly() *sdk.ToolAnnotations {
	return &sdk.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)}
}

func changes(destructive bool) *sdk.ToolAnnotations {
	return &sdk.ToolAnnotations{DestructiveHint: new(destructive), OpenWorldHint: new(false)}
}

type message struct {
	Message string `json:"message"`
}
