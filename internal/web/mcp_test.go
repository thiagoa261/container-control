package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thiagoa261/container-control/internal/auth"
	"github.com/thiagoa261/container-control/internal/docker"
)

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))

	return http.DefaultTransport.RoundTrip(r)
}

// connectMCP usa um cliente de verdade, como faria um programa de IA.
func connectMCP(t *testing.T, app *testApp, fullAccess bool) *sdk.ClientSession {
	t.Helper()

	token, err := auth.NewTokens(app.db).Create(t.Context(), app.userID, "notebook", fullAccess)
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(app)
	t.Cleanup(server.Close)

	client := sdk.NewClient(&sdk.Implementation{Name: "teste", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &sdk.StreamableClientTransport{
		Endpoint:   server.URL + "/mcp",
		HTTPClient: &http.Client{Transport: bearer(token)},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })

	return session
}

type toolArgs = map[string]any

func callTool(t *testing.T, session *sdk.ClientSession, name string, args toolArgs) (string, bool) {
	t.Helper()

	result, err := session.CallTool(t.Context(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return err.Error(), false
	}

	var text strings.Builder
	for _, content := range result.Content {
		if part, ok := content.(*sdk.TextContent); ok {
			text.WriteString(part.Text)
		}
	}

	return text.String(), !result.IsError
}

func toolNames(t *testing.T, session *sdk.ClientSession) []string {
	t.Helper()

	list, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}

	slices.Sort(names)

	return names
}

var readingTools = []string{"get_container_logs", "get_history", "list_containers", "list_schedules"}

// A lista é fechada: uma ferramenta nova precisa entrar aqui de propósito.
func TestMCPOffersOnlyWhatThePanelDoes(t *testing.T) {
	app, _, _ := newContainersApp(t)

	want := append([]string{
		"create_schedule", "delete_schedule", "pause_container", "recreate_container", "restart_container",
		"set_schedule_enabled", "start_container", "stop_container", "unpause_container", "update_schedule",
	}, readingTools...)
	slices.Sort(want)

	if got := toolNames(t, connectMCP(t, app, true)); !slices.Equal(got, want) {
		t.Errorf("ferramentas = %v", got)
	}
}

func TestReadOnlyTokenCannotChangeAnything(t *testing.T) {
	app, engine, _ := newContainersApp(t)
	session := connectMCP(t, app, false)

	if got := toolNames(t, session); !slices.Equal(got, readingTools) {
		t.Errorf("ferramentas = %v", got)
	}

	if text, ok := callTool(t, session, "stop_container", toolArgs{"container": "rl-api"}); ok || len(engine.calls) != 0 {
		t.Errorf("resposta = %s, chamadas = %v", text, engine.calls)
	}
}

func TestMCPNeedsAValidToken(t *testing.T) {
	app, _, cookie := newContainersApp(t)

	send := func(header string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
		r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")

		if header != "" {
			r.Header.Set("Authorization", header)
		}

		for _, c := range cookies {
			r.AddCookie(c)
		}

		return app.send(r)
	}

	for _, header := range []string{"", "Bearer ", "Bearer cc_errado", "Basic abc"} {
		if w := send(header); w.Code != http.StatusUnauthorized || w.Header().Get("WWW-Authenticate") == "" {
			t.Errorf("%q: status = %d", header, w.Code)
		}
	}

	if w := send("", cookie); w.Code != http.StatusUnauthorized {
		t.Errorf("a sessão do painel entrou no MCP: status = %d", w.Code)
	}

	w := app.send(httptest.NewRequest(http.MethodGet, "/.well-known/oauth-protected-resource", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("descoberta de OAuth: status = %d", w.Code)
	}
}

func TestMCPTokenDoesNotOpenThePanel(t *testing.T) {
	app, _, _ := newContainersApp(t)
	token, _ := auth.NewTokens(app.db).Create(t.Context(), app.userID, "notebook", true)

	r := httptest.NewRequest(http.MethodGet, "/account", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})

	if w := app.send(r); w.Code == http.StatusOK {
		t.Error("o token abriu a conta")
	}
}

func TestMCPListsContainersAndLogs(t *testing.T) {
	app, engine, _ := newContainersApp(t)
	engine.recentLogs = []docker.LogLine{
		{At: time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC), Text: "primeira"},
		{At: time.Date(2026, 12, 27, 15, 0, 1, 0, time.UTC), Text: "segunda", Stderr: true},
	}

	session := connectMCP(t, app, false)

	text, ok := callTool(t, session, "list_containers", nil)

	var list struct {
		Containers []struct {
			Name      string `json:"name"`
			Project   string `json:"project"`
			State     string `json:"state"`
			Failed    bool   `json:"failed"`
			Protected bool   `json:"protected"`
		} `json:"containers"`
	}

	if err := json.Unmarshal([]byte(text), &list); err != nil || !ok || len(list.Containers) != 3 {
		t.Fatalf("resposta = %s", text)
	}

	if first := list.Containers[0]; first.Name != "rl-api" || first.Project != "request-logger" || first.State != "running" {
		t.Errorf("container = %+v", first)
	}

	if !list.Containers[1].Protected || !list.Containers[2].Failed {
		t.Errorf("containers = %+v", list.Containers)
	}

	text, ok = callTool(t, session, "get_container_logs", toolArgs{"container": "rl-api", "lines": 1})
	if !ok || strings.Contains(text, "primeira") || !strings.Contains(text, "segunda") {
		t.Errorf("logs = %s", text)
	}

	if text, ok := callTool(t, session, "get_container_logs", toolArgs{"container": "rl-api", "lines": 5000}); ok {
		t.Errorf("aceitou linhas demais: %s", text)
	}
}

func TestMCPActionsAreRecordedWithTheToken(t *testing.T) {
	app, engine, cookie := newContainersApp(t)
	session := connectMCP(t, app, true)

	for _, action := range []string{"stop", "start", "pause", "unpause", "restart"} {
		if text, ok := callTool(t, session, action+"_container", toolArgs{"container": "rl-api"}); !ok {
			t.Errorf("%s: %s", action, text)
		}
	}

	want := []string{"stop rl-api", "start rl-api", "pause rl-api", "unpause rl-api", "restart rl-api"}
	if !slices.Equal(engine.calls, want) {
		t.Errorf("chamadas = %v", engine.calls)
	}

	actions, _ := app.db.Actions(context.Background(), "", 0, 10)
	if len(actions) != 5 || actions[0].TokenName != "notebook" || actions[0].Username != "thiago" {
		t.Errorf("histórico = %+v", actions)
	}

	if page := app.request(http.MethodGet, "/history", cookie).Body.String(); !strings.Contains(page, "notebook, por MCP") {
		t.Error("o histórico não mostra o token")
	}

	if text, ok := callTool(t, session, "get_history", toolArgs{"container": "rl-api", "limit": 2}); !ok || strings.Count(text, `"token"`) != 2 {
		t.Errorf("histórico por MCP = %s", text)
	}
}

func TestMCPKeepsThePanelProtections(t *testing.T) {
	app, engine, _ := newContainersApp(t)
	session := connectMCP(t, app, true)

	if text, ok := callTool(t, session, "stop_container", toolArgs{"container": "painel"}); ok || !strings.Contains(text, "não aceita ações") {
		t.Errorf("container protegido: %s", text)
	}

	if text, ok := callTool(t, session, "stop_container", toolArgs{"container": "sumiu"}); ok {
		t.Errorf("container inexistente: %s", text)
	}

	if text, ok := callTool(t, session, "recreate_container", toolArgs{"container": "rl-api", "confirm": false}); ok || !strings.Contains(text, "volumes") {
		t.Errorf("recriar sem confirmar: %s", text)
	}

	if len(engine.calls) != 0 {
		t.Fatalf("chamadas = %v", engine.calls)
	}

	if text, ok := callTool(t, session, "recreate_container", toolArgs{"container": "rl-api", "confirm": true, "pull": true}); !ok || len(engine.calls) != 1 {
		t.Errorf("recriar: %s, chamadas = %v", text, engine.calls)
	}
}

func TestMCPChangesTheSchedule(t *testing.T) {
	app, _, _ := newContainersApp(t)
	session := connectMCP(t, app, true)
	ctx := context.Background()

	night := toolArgs{"container": "rl-api", "action": "stop", "days": []string{"seg", "sex"}, "start": "23:59", "end": "07:00"}

	text, ok := callTool(t, session, "create_schedule", night)
	if !ok {
		t.Fatal(text)
	}

	list, _ := app.db.Schedules(ctx)
	if len(list) != 1 || list[0].Days != 1<<time.Monday|1<<time.Friday || list[0].StartMinute != 1439 || list[0].EndMinute != 420 || !list[0].Enabled {
		t.Fatalf("horários = %+v", list)
	}

	if text, ok := callTool(t, session, "create_schedule", night); ok || !strings.Contains(text, "cruza") {
		t.Errorf("horário repetido: %s", text)
	}

	id := list[0].ID
	if text, ok := callTool(t, session, "update_schedule", toolArgs{"id": id, "end": "08:30"}); !ok {
		t.Errorf("mudar o fim: %s", text)
	}

	changed, _ := app.db.Schedule(ctx, id)
	if changed.EndMinute != 510 || changed.StartMinute != 1439 || changed.Days != list[0].Days || changed.Action != "stop" {
		t.Errorf("horário = %+v", changed)
	}

	if text, ok := callTool(t, session, "set_schedule_enabled", toolArgs{"id": id, "enabled": false}); !ok {
		t.Errorf("desligar: %s", text)
	}

	if changed, _ := app.db.Schedule(ctx, id); changed.Enabled {
		t.Error("o horário continua ligado")
	}

	// Mudar o horário não pode religar o que estava desligado.
	callTool(t, session, "update_schedule", toolArgs{"id": id, "start": "22:00"})
	if changed, _ := app.db.Schedule(ctx, id); changed.Enabled || changed.StartMinute != 1320 {
		t.Errorf("horário = %+v", changed)
	}

	if text, ok := callTool(t, session, "list_schedules", nil); !ok || !strings.Contains(text, `"22:00"`) {
		t.Errorf("lista = %s", text)
	}

	if text, ok := callTool(t, session, "delete_schedule", toolArgs{"id": id}); !ok {
		t.Errorf("excluir: %s", text)
	}

	if text, ok := callTool(t, session, "delete_schedule", toolArgs{"id": id}); ok || !strings.Contains(text, "não existe") {
		t.Errorf("excluir de novo: %s", text)
	}
}

func TestMCPRefusesInvalidSchedules(t *testing.T) {
	app, _, _ := newContainersApp(t)
	session := connectMCP(t, app, true)

	for name, change := range map[string]toolArgs{
		"ação":      {"action": "remove"},
		"dia":       {"days": []string{"feriado"}},
		"sem dias":  {"days": []string{}},
		"hora":      {"start": "25:00"},
		"mesma":     {"end": "22:00"},
		"protegido": {"container": "painel"},
	} {
		args := toolArgs{"container": "rl-api", "action": "stop", "days": []string{"seg"}, "start": "22:00", "end": "06:00"}
		for key, value := range change {
			args[key] = value
		}

		if text, ok := callTool(t, session, "create_schedule", args); ok {
			t.Errorf("%s: aceitou %s", name, text)
		}
	}

	if list, _ := app.db.Schedules(context.Background()); len(list) != 0 {
		t.Errorf("horários = %+v", list)
	}
}
