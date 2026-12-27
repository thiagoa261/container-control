package docker

import (
	"strings"
	"testing"
)

func readLines(chunks ...string) []LogLine {
	var lines []LogLine
	w := &lineWriter{emit: func(line LogLine) error {
		lines = append(lines, line)

		return nil
	}}

	for _, chunk := range chunks {
		w.Write([]byte(chunk))
	}

	w.flush()

	return lines
}

func TestLineWriterJoinsChunks(t *testing.T) {
	lines := readLines(
		"2026-12-26T10:00:00.000000001Z prim", "eira\r\n2026-12-26T10:00:01Z segunda\n",
		"2026-12-26T10:00:02Z sem quebra no fim",
	)

	want := []string{"primeira", "segunda", "sem quebra no fim"}
	if len(lines) != len(want) {
		t.Fatalf("linhas = %+v", lines)
	}

	for i, text := range want {
		if lines[i].Text != text || lines[i].At.Second() != i {
			t.Errorf("linha %d = %+v, esperava %q", i, lines[i], text)
		}
	}
}

func TestLineWriterCutsLongLines(t *testing.T) {
	long := strings.Repeat("é", maxLogLine)
	lines := readLines("2026-12-26T10:00:00Z "+long[:20_000], long[20_000:]+"\n", "2026-12-26T10:00:01Z curta\n")

	if len(lines) != 2 || lines[1].Text != "curta" {
		t.Fatalf("linhas = %d", len(lines))
	}

	text := lines[0].Text
	if len(text) > maxLogLine+len("…") || !strings.HasSuffix(text, "é…") {
		t.Errorf("tamanho = %d, fim = %q", len(text), text[len(text)-8:])
	}
}

func TestLineWriterCleansTerminalCodes(t *testing.T) {
	lines := readLines("2026-12-26T10:00:00Z \x1b[32m[Nest]\x1b[0m no ar \x1b[2K\xff\n", "2026-12-26T10:00:01Z 10%\r100%\n")

	if lines[0].Text != "[Nest] no ar �" || lines[1].Text != "100%" {
		t.Errorf("linhas = %+v", lines)
	}
}
