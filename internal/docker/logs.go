package docker

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"
)

const (
	maxLogLine = 16 << 10
	// Folga para a data que o Docker põe antes de cada linha.
	timestampRoom = 64
)

var terminalCodes = regexp.MustCompile(`\x1b(\[[0-9;?]*[ -/]*[@-~]|\][^\x07]*\x07|[@-_])`)

type LogLine struct {
	At     time.Time
	Stderr bool
	Text   string
}

// Logs entrega as últimas linhas e depois as novas, até o container parar ou ctx terminar.
func (c *Client) Logs(ctx context.Context, name string, tail int) (<-chan LogLine, error) {
	return c.readLogs(ctx, name, tail, true)
}

// RecentLogs devolve só as últimas linhas, em ordem de horário.
func (c *Client) RecentLogs(ctx context.Context, name string, tail int) ([]LogLine, error) {
	stream, err := c.readLogs(ctx, name, tail, false)
	if err != nil {
		return nil, err
	}

	var lines []LogLine
	for line := range stream {
		lines = append(lines, line)
	}

	// As duas saídas do container chegam em separado e podem vir fora de ordem.
	slices.SortStableFunc(lines, func(a, b LogLine) int { return a.At.Compare(b.At) })

	return lines, ctx.Err()
}

func (c *Client) readLogs(ctx context.Context, name string, tail int, follow bool) (<-chan LogLine, error) {
	info, err := c.api.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
	if err != nil {
		return nil, translate(err)
	}

	output, err := c.api.ContainerLogs(ctx, info.Container.ID, client.ContainerLogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Timestamps: true,
		Follow:     follow,
		Tail:       strconv.Itoa(tail),
	})
	if err != nil {
		return nil, translate(err)
	}

	lines := make(chan LogLine, tail)
	tty := info.Container.Config != nil && info.Container.Config.Tty

	go func() {
		defer close(lines)
		defer output.Close()

		if err := copyLines(ctx, output, tty, lines); err != nil && ctx.Err() == nil {
			slog.Warn("a leitura dos logs foi interrompida", "container", name, "erro", err)
		}
	}()

	return lines, nil
}

func copyLines(ctx context.Context, output io.Reader, tty bool, lines chan<- LogLine) error {
	emit := func(line LogLine) error {
		select {
		case lines <- line:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	stdout := &lineWriter{emit: emit}
	stderr := &lineWriter{emit: emit, stderr: true}

	var err error
	if tty {
		_, err = io.Copy(stdout, output)
	} else {
		_, err = stdcopy.StdCopy(stdout, stderr, output)
	}

	stdout.flush()
	stderr.flush()

	return err
}

// lineWriter junta os pedaços que chegam do Docker em linhas inteiras.
type lineWriter struct {
	emit    func(LogLine) error
	stderr  bool
	pending []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	written := len(p)

	for {
		chunk, rest, complete := bytes.Cut(p, []byte("\n"))

		// O que passa do limite é descartado aqui, para uma linha sem fim não ocupar a memória.
		room := maxLogLine + timestampRoom - len(w.pending)
		w.pending = append(w.pending, chunk[:min(len(chunk), room)]...)

		if !complete {
			return written, nil
		}

		if err := w.flush(); err != nil {
			return 0, err
		}

		p = rest
	}
}

func (w *lineWriter) flush() error {
	if len(w.pending) == 0 {
		return nil
	}

	line := parseLogLine(string(w.pending))
	line.Stderr = w.stderr
	w.pending = w.pending[:0]

	return w.emit(line)
}

func parseLogLine(raw string) LogLine {
	stamp, text, _ := strings.Cut(raw, " ")

	at, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		text = raw
	}

	return LogLine{At: at, Text: cleanText(text)}
}

func cleanText(text string) string {
	text = terminalCodes.ReplaceAllString(text, "")
	text = strings.TrimRight(text, "\r")

	// Barras de progresso reescrevem a mesma linha; vale o último valor.
	if i := strings.LastIndexByte(text, '\r'); i >= 0 {
		text = text[i+1:]
	}

	text = strings.ToValidUTF8(text, "�")
	if len(text) <= maxLogLine {
		return text
	}

	return strings.ToValidUTF8(text[:maxLogLine], "") + "…"
}
