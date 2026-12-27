package views

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/thiagoa261/container-control/internal/schedule"
)

func render(t *testing.T, spans []schedule.Span) string {
	t.Helper()

	var out strings.Builder
	now := time.Date(2027, 1, 4, 10, 30, 0, 0, time.UTC)
	if err := Ruler(spans, now).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}

	return out.String()
}

func TestRulerDrawsTheStoppedSpans(t *testing.T) {
	html := render(t, []schedule.Span{{Start: 0, End: 360}, {Start: 1320, End: 1440}})

	for _, want := range []string{
		`x="1320" width="120"`,
		`x="0" width="360"`,
		`x="630"`,
		"Parado das 00:00 às 06:00 e das 22:00 às 24:00",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("falta %q em %s", want, html)
		}
	}
}

func TestRulerWithoutSpans(t *testing.T) {
	if html := render(t, nil); !strings.Contains(html, "Sem parada programada hoje") {
		t.Errorf("texto acessível ausente: %s", html)
	}
}
