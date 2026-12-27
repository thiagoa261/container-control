package web

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/thiagoa261/container-control/internal/store"
)

func TestHistoryPages(t *testing.T) {
	app, _, cookie := newContainersApp(t)

	for i := range 120 {
		name := "rl-api"
		if i%2 == 1 {
			name = "rl-app"
		}

		err := app.db.AddAction(context.Background(), store.Action{
			ContainerName: name, Action: "stop", Origin: "manual", Username: "thiago", Detail: fmt.Sprintf("item-%03d", i),
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	items := regexp.MustCompile(`item-\d{3}`)
	next := regexp.MustCompile(`hx-get="([^"]+before=[^"]+)"`)

	collect := func(path string) []string {
		var found []string

		for path != "" {
			body := app.request(http.MethodGet, path, cookie).Body.String()
			found = append(found, items.FindAllString(body, -1)...)
			path = ""

			if match := next.FindStringSubmatch(body); match != nil {
				path = strings.ReplaceAll(match[1], "&amp;", "&")
			}
		}

		return found
	}

	all := collect("/history")
	if len(all) != 120 {
		t.Fatalf("%d ações, esperado 120", len(all))
	}

	for i, item := range all {
		if want := fmt.Sprintf("item-%03d", 119-i); item != want {
			t.Fatalf("posição %d = %s, esperado %s", i, item, want)
		}
	}

	if filtered := collect("/history?container=rl-app"); len(filtered) != 60 {
		t.Errorf("filtro trouxe %d ações", len(filtered))
	}
}

func TestHistoryNamesWhoActed(t *testing.T) {
	app, _, cookie := newContainersApp(t)
	ctx := context.Background()

	app.db.AddAction(ctx, store.Action{ContainerName: "rl-api", Action: "stop", Origin: "schedule", OK: true})
	app.db.AddAction(ctx, store.Action{ContainerName: "rl-api", Action: "start", Origin: "manual", Username: "thiago", Detail: "porta <em> uso"})

	body := app.request(http.MethodGet, "/history", cookie).Body.String()
	for _, want := range []string{"Agenda", "thiago", "Parou", "Falhou ao iniciar", "porta &lt;em&gt; uso", "Hoje"} {
		if !strings.Contains(body, want) {
			t.Errorf("falta %q", want)
		}
	}
}
