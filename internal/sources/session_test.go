package sources

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func appendLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
		t.Fatal(err)
	}
}

func TestTailReadsOnlyAppendedBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	appendLines(t, path,
		`{"type":"model_change","provider":"deepseek","modelId":"deepseek-v4-pro"}`,
		`{"type":"thinking_level_change","thinkingLevel":"high"}`,
		`{"type":"message","message":{"role":"user","content":[{"type":"text","text":"hola"}]}}`,
		`{"type":"message","message":{"role":"assistant","model":"deepseek-v4-pro","provider":"deepseek","usage":{"input":100,"output":20,"cacheRead":5,"cacheWrite":2,"reasoning":3,"totalTokens":120,"cost":{"total":0.5}},"durationMs":2000,"content":[{"type":"toolCall","name":"bash"},{"type":"text","text":"listo"}]}}`,
	)

	var tail Tail
	s := tail.Read(path)
	if s.Model != "deepseek-v4-pro" || s.Thinking != "high" || s.Provider != "deepseek" {
		t.Fatalf("model state: %+v", s)
	}
	if s.Turns != 1 || s.ToolCalls != 1 || s.LastText != "listo" {
		t.Fatalf("conversation: %+v", s)
	}
	if s.Input != 100 || s.Output != 20 || s.CacheRead+s.CacheWrite != 7 {
		t.Fatalf("tokens: %+v", s)
	}
	if s.Context != 120 || s.Cost != 0.5 || s.Reasoning != 3 {
		t.Fatalf("context/cost/reasoning: %+v", s)
	}
	if s.TPS != 10 || s.AvgTPS != 10 || s.LastDuration != 2000 {
		t.Fatalf("tps: %+v", s)
	}

	// A partial line must not be counted until its newline arrives.
	partial := `{"type":"message","message":{"role":"assistant","thinkingLevel":"low","durationMs":1000,"usage":{"input":50,"output":50,"totalTokens":140}}}`
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(partial); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if got := tail.Read(path); got.Input != 100 {
		t.Fatalf("partial line ingested: %+v", got)
	}

	f, _ = os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	f.WriteString("\n")
	f.Close()
	s = tail.Read(path)
	if s.Input != 150 || s.Context != 140 || s.ToolCalls != 1 {
		t.Fatalf("appended line: %+v", s)
	}
	if s.TPS != 50 || s.Thinking != "low" {
		t.Fatalf("tps/thinking: %+v", s)
	}
	if want := (20.0 + 50.0) / 3.0; s.AvgTPS < want-0.01 || s.AvgTPS > want+0.01 {
		t.Fatalf("avg tps: %v want %v", s.AvgTPS, want)
	}

	// A shrunk file resets the reader.
	short := `{"type":"message","message":{"role":"assistant","usage":{"input":1,"totalTokens":3}}}` + "\n"
	if err := os.WriteFile(path, []byte(short), 0o644); err != nil {
		t.Fatal(err)
	}
	s = tail.Read(path)
	if s.Input != 1 || s.Context != 3 || s.Output != 0 || s.TPS != 0 || s.AvgTPS != 0 {
		t.Fatalf("reset: %+v", s)
	}
}

func TestParseStatusAndAheadBehind(t *testing.T) {
	dirty, files := parseStatus(" M a.go\x00?? b.go\x00")
	if dirty != 2 || len(files) != 2 || files[0] != "a.go" || files[1] != "b.go" {
		t.Fatalf("status: %d %v", dirty, files)
	}
	ahead, behind := parseAheadBehind("2\t5\n")
	if ahead != 5 || behind != 2 {
		t.Fatalf("ahead/behind: %d %d", ahead, behind)
	}
}

func TestContextLimitMatchesProviderPrefix(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sessions", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	store := `{"deepseek":{"models":[{"id":"deepseek-flash","contextWindow":1000000}]}}`
	if err := os.WriteFile(filepath.Join(dir, "models-store.json"), []byte(store), 0o644); err != nil {
		t.Fatal(err)
	}
	got := contextLimit(filepath.Join(dir, "sessions", "x", "s.jsonl"), "main-dsk/deepseek-flash")
	if got != 1000000 {
		t.Fatalf("context limit: %d", got)
	}
}
