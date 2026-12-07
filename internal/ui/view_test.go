package ui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"pihud/internal/sources"
)

func TestRenderOnceFitsWidth(t *testing.T) {
	st := sources.State{
		Repo:        "pihud",
		Agent:       "pi",
		AgentStatus: "working",
		SessionPath: "/home/x/.pi/agent/sessions/--repo--/2026-01-01T00-00-00_abcdef.jsonl",
		Session: sources.Session{
			Model: "deepseek-v4-pro", Provider: "deepseek", Thinking: "high",
			Context: 12000, Limit: 64000, Input: 1000, Output: 200,
			Cost: 0.042, Turns: 2, ToolCalls: 5,
			LastText: "implementé la primera versión del HUD con tabs y mouse",
		},
		Git:    sources.Git{Branch: "main", Dirty: 2, Ahead: 1, Files: []string{"a.go", "b.go"}},
		Tasks:  []sources.Task{{ID: "t1", Agent: "worker", Status: "running", Activity: "tool completed: bash", Model: "deepseek-v4-pro", Input: 100, Output: 20}},
		Counts: sources.Counts{Running: 1},
	}

	for _, width := range []int{20, 24, 30, 40, 50, 70, 100} {
		out := RenderOnce(st, width)
		want := []string{"j0k3r-hub", "tps", "main", "worker"}
		if width >= 40 {
			want = append(want, "quota", "subs", "en curso")
		} else {
			want = append(want, "deepseek")
		}
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Fatalf("width %d: missing %q in output:\n%s", width, w, out)
			}
		}
		for _, line := range strings.Split(out, "\n") {
			if w := displayWidth(line); w > width {
				t.Fatalf("width %d: line is %d wide: %q", width, w, line)
			}
		}
		if strings.Contains(out, "ESTADO") {
			t.Fatalf("width %d: ESTADO card still present", width)
		}
	}
}

func TestPanelPresentationHasHierarchyAndPreservesContent(t *testing.T) {
	for _, width := range []int{20, 31, 46, 80} {
		m := Model{Width: width, Height: 24}
		quota := m.quotaBody(sources.Panel{Accounts: []sources.QuotaAccount{{ID: "one", Provider: "openai", Name: "operator@example.com", Summary: "5h —"}}})
		mem := m.memoryBody(sources.Panel{Lines: []string{"#12 · Long memory title", "body must not appear"}})
		sup := m.supervisorBody(sources.Panel{Lines: []string{"ORQUESTADOR · solo lectura", "Estado: working", "Modelos: 2", "  1. provider/model · high", "SUBAGENTES", "Default"}})
		for _, body := range [][]string{quota, mem, sup} {
			for _, line := range expandLines(body) {
				if displayWidth(line) > width {
					t.Fatalf("width %d: overflow %q", width, line)
				}
			}
		}
		if !strings.Contains(ansi.Strip(strings.Join(quota, "\n")), "OpenAI") {
			t.Fatal("provider heading missing")
		}
		if len(mem) != 1 || strings.Contains(ansi.Strip(strings.Join(mem, "")), "body must not appear") {
			t.Fatal("memory must be one compact title row")
		}
	}
}

func TestTaskPreviewDoesNotRepeatTerminalStatus(t *testing.T) {
	m := Model{Width: 38, T: DefaultTheme()}
	for _, status := range []string{"completed", "failed"} {
		rows := m.taskBlock(sources.Task{Name: "02-apply", Status: status, Model: "provider/gpt-worker", Effort: "high", Input: 334000, Activity: status}, false)
		text := ansi.Strip(strings.Join(rows, "\n"))
		if len(rows) != 3 {
			t.Fatalf("task should use two content rows and separator: %v", rows)
		}
		for _, repeated := range []string{"completed", "failed", "completado", "fallido"} {
			if strings.Contains(text, repeated) {
				t.Fatalf("repeated status %s: %s", repeated, text)
			}
		}
		if !strings.Contains(ansi.Strip(rows[0]), "334k") {
			t.Fatalf("tokens must share title row: %v", rows)
		}
	}
	rows := m.taskBlock(sources.Task{Agent: "worker", Status: "failed", Activity: "failed: timeout contacting provider"}, false)
	text := ansi.Strip(strings.Join(rows, "\n"))
	if !strings.Contains(text, "timeout contacting provider") || strings.Contains(text, "failed:") {
		t.Fatalf("failure reason lost or redundant prefix: %s", text)
	}
}

func TestCardTitlesLiveInTopBorder(t *testing.T) {
	for _, width := range []int{20, 32, 38, 80} {
		m := Model{Width: width, T: DefaultTheme()}
		rows := expandLines([]string{m.card("◆ Cuotas", []string{"contenido"})})
		if len(rows) != 3 {
			t.Fatalf("title costs a content row: %v", rows)
		}
		top := ansi.Strip(rows[0])
		if !strings.HasPrefix(top, "╭─ Cuotas ") || !strings.HasSuffix(top, "╮") {
			t.Fatalf("title not in border: %s", top)
		}
		if !strings.Contains(ansi.Strip(rows[1]), "contenido") {
			t.Fatalf("first content row missing: %v", rows)
		}
		for _, row := range rows {
			if displayWidth(row) != width {
				t.Fatalf("border width mismatch %d: %q", width, row)
			}
		}
	}
}

func TestEveryCardUsesSharedBorderTitle(t *testing.T) {
	m := Model{Width: 38, T: DefaultTheme(), State: sources.State{SessionPath: "/session", SessionID: "one", SessionTasks: []sources.Task{{Agent: "worker", Status: "running"}}}}
	cards := map[string][]string{"Main": m.sessionBody(), "Cuotas": m.quotaBody(sources.Panel{}), "Memoria del proyecto": m.memorySummary(), "Subagentes": m.subagentsBody(), "Orquestador": m.supervisorBody(sources.Panel{}), "Subagentes · 1": m.activeSubagentsCard()}
	for title, rows := range cards {
		if len(rows) == 0 || !strings.HasPrefix(ansi.Strip(rows[0]), "╭─ "+title+" ") {
			t.Fatalf("%s title not in shared top border: %v", title, rows)
		}
		for _, row := range rows[1:] {
			if strings.Contains(ansi.Strip(row), "◆ "+title) {
				t.Fatalf("%s still has interior title: %s", title, row)
			}
		}
	}
}

func TestMainTodoCardAndClickFolding(t *testing.T) {
	for _, width := range []int{20, 32, 40, 70} {
		m := Model{Width: width, Height: 100, T: DefaultTheme(), State: sources.State{SessionID: "one", SessionPath: "/session"}}
		if err := json.Unmarshal([]byte(`{"todo":{"lines":[],"todo":{"title":"Ship feature","steps":[{"text":"Write tests 漢字","status":"completed"},{"text":"Implement a long feature with wrapped text","status":"open"}]}}}`), &m.State.Panels); err != nil {
			t.Fatal(err)
		}
		body := m.mainBody()
		text := ansi.Strip(strings.Join(body, "\n"))
		for _, want := range []string{"TODO", "1/2", "Ship feature", "Write tests", "✓", "○"} {
			if !strings.Contains(text, want) {
				t.Fatalf("width %d: missing %q: %s", width, want, text)
			}
		}
		for _, line := range body {
			if displayWidth(line) > width {
				t.Fatalf("TODO overflow at %d: %s", width, line)
			}
		}
		header := -1
		for i, line := range body {
			if strings.Contains(ansi.Strip(line), "TODO") {
				header = i
				break
			}
		}
		m.onClick(3, len(m.fixedLines())+header)
		folded := ansi.Strip(strings.Join(m.mainBody(), "\n"))
		if strings.Contains(folded, "Write tests") || !strings.Contains(folded, "1/2") || !strings.Contains(folded, "Ship feature") {
			t.Fatalf("fold failed: %s", folded)
		}
		m.onClick(3, len(m.fixedLines())+header)
		if !strings.Contains(ansi.Strip(strings.Join(m.mainBody(), "\n")), "Write tests") {
			t.Fatal("expand failed")
		}
		m.State.Panels = sources.Panels{}
		if strings.Contains(ansi.Strip(strings.Join(m.mainBody(), "\n")), "TODO") {
			t.Fatal("inactive TODO must disappear")
		}
	}
}

func TestMainCardsFoldIndependentlyAndKeepHitTargetsAfterLayoutChanges(t *testing.T) {
	m := Model{Width: 38, Height: 100, T: DefaultTheme(), State: sources.State{SessionID: "one", SessionPath: "/session", SessionTasks: []sources.Task{{Agent: "worker", Status: "running", Activity: "checking-tests"}}, Panels: sources.Panels{Todo: sources.Panel{Todo: &sources.Todo{Title: "Ship", Steps: []sources.TodoStep{{Text: "todo-step", Status: "open"}}}}}}}
	click := func(title string) {
		for i, row := range m.mainBody() {
			if strings.Contains(ansi.Strip(row), title) {
				m.onClick(3, len(m.fixedLines())+i-m.Offsets[0])
				return
			}
		}
		t.Fatalf("missing card %s", title)
	}
	click("TODO")
	if !m.CollapsedTodo || m.CollapsedSubagents {
		t.Fatal("TODO toggle affected subagents")
	}
	click("Subagentes")
	if !m.CollapsedTodo || !m.CollapsedSubagents {
		t.Fatal("subagent hit target lost after TODO folding")
	}
	m.onClick(3, m.Height-1)
	if !m.CollapsedTodo || !m.CollapsedSubagents {
		t.Fatal("footer toggled a card")
	}
	click("TODO")
	text := ansi.Strip(strings.Join(m.mainBody(), "\n"))
	if !strings.Contains(text, "todo-step") || strings.Contains(text, "checking-tests") || m.Width != 38 {
		t.Fatalf("independent expansion failed: %s", text)
	}
	m.State.SessionID = ""
	if len(m.activeTodoCard()) != 0 {
		t.Fatal("TODO shown without current session identity")
	}
}

func TestMainSubagentCardClickFolding(t *testing.T) {
	m := Model{Width: 50, Height: 100, T: DefaultTheme(), State: sources.State{SessionID: "one", SessionPath: "/session", SessionTasks: []sources.Task{{Name: "worker", Status: "running", Model: "model", Activity: "checking tests"}}}}
	header := len(m.sessionBody()) + 1
	m.onClick(3, len(m.fixedLines())+header)
	text := ansi.Strip(strings.Join(m.mainBody(), "\n"))
	if strings.Contains(text, "checking tests") || !strings.Contains(text, "Subagentes · 1") {
		t.Fatalf("fold failed: %s", text)
	}
	m.Offsets[0] = 2
	m.onClick(3, len(m.fixedLines())+header-2)
	if !strings.Contains(ansi.Strip(strings.Join(m.mainBody(), "\n")), "checking tests") {
		t.Fatal("scrolled expand failed")
	}
}

func TestMainActiveSubagentsCardUsesOnlyRunningSessionTasks(t *testing.T) {
	m := Model{Width: 38, T: DefaultTheme(), State: sources.State{SessionPath: "/session", SessionID: "one", Tasks: []sources.Task{{Name: "other-session", Status: "running"}}, SessionTasks: []sources.Task{
		{Name: "builder", Model: "provider/gpt-worker", Status: "running", Activity: "checking tests"},
		{Name: "old-completed", Status: "completed"}, {Name: "old-failed", Status: "failed"},
	}}}
	text := ansi.Strip(strings.Join(m.body(), "\n"))
	for _, want := range []string{"Subagentes · 1", "builder", "gpt-worker", "checking tests"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %s: %s", want, text)
		}
	}
	for _, unwanted := range []string{"other-session", "old-completed", "old-failed"} {
		if strings.Contains(text, unwanted) {
			t.Fatalf("unrelated task %s: %s", unwanted, text)
		}
	}
	m.State.SessionTasks = append(m.State.SessionTasks, sources.Task{Name: "reviewer", Model: "gpt-review", Status: "running", Activity: "reviewing changes"})
	if !strings.Contains(ansi.Strip(strings.Join(m.body(), "\n")), "Subagentes · 2") {
		t.Fatal("active count must include both running tasks")
	}
	m.State.SessionTasks = m.State.SessionTasks[:len(m.State.SessionTasks)-1]
	m.State.SessionTasks[0].Status = "completed"
	if strings.Contains(ansi.Strip(strings.Join(m.body(), "\n")), "Subagentes") {
		t.Fatal("card must disappear when last task finishes")
	}
	m.State.SessionTasks[0].Status = "running"
	m.State.SessionID = ""
	if strings.Contains(ansi.Strip(strings.Join(m.body(), "\n")), "Subagentes") {
		t.Fatal("unknown session must fail closed")
	}
}

func TestMainActiveSubagentsCardFitsNarrowWidths(t *testing.T) {
	for _, width := range []int{20, 32, 38, 80} {
		m := Model{Width: width, T: DefaultTheme(), State: sources.State{SessionPath: "/session", SessionID: "one", SessionTasks: []sources.Task{{Agent: "worker-long-name", Model: "provider/gpt-worker", Status: "running", Preview: "testing the implementation while streaming updates"}}}}
		rows := expandLines(m.body())
		text := ansi.Strip(strings.Join(rows, "\n"))
		if !strings.Contains(text, "gpt-worker") {
			t.Fatalf("model missing at %d: %s", width, text)
		}
		for _, row := range rows {
			if displayWidth(row) > width {
				t.Fatalf("card overflow: %q", row)
			}
		}
	}
}

func TestOriginalRoundedCardsAreRestored(t *testing.T) {
	m := Model{Width: 38, Height: 30, T: DefaultTheme(), State: sources.State{SessionPath: "/session", Session: sources.Session{Model: "gpt-6.1-sol", Thinking: "high", TPS: 42}}}
	for _, tab := range []int{0, 1, 3, 4} {
		m.Tab = tab
		out := ansi.Strip(strings.Join(expandLines(m.body()), "\n"))
		if !strings.Contains(out, "╭") || !strings.Contains(out, "╯") {
			t.Fatalf("tab %d has no original rounded card: %s", tab, out)
		}
		for _, line := range strings.Split(out, "\n") {
			if displayWidth(line) > m.Width {
				t.Fatal("card overflows")
			}
		}
	}
	m.State.Panels.Mem.Header = []string{"Proyecto: pihud", "Memorias: 500", "E5: disponible"}
	m.Tab = 2
	if !strings.Contains(ansi.Strip(strings.Join(m.fixedLines(), "\n")), "╭") {
		t.Fatal("fixed memory summary needs rounded card")
	}
}

func TestMainAndMemoryUseCompactRows(t *testing.T) {
	m := Model{Width: 38, T: DefaultTheme(), State: sources.State{SessionPath: "/session", Session: sources.Session{Model: "main/gpt-6.1-sol", Provider: "cliproxyapi", Thinking: "high", Limit: 272000}}}
	if rows := len(expandLines(m.sessionBody())); rows > 10 {
		t.Fatalf("main wastes %d rows", rows)
	}
	m.State.Panels.Mem.Header = []string{"Proyecto: pihud", "Memorias: 500", "Indexadas: 498 · Pendientes: 1 · Con error: 1", "E5: disponible · intfloat/e5-small-v2"}
	if rows := len(m.memorySummary()); rows > 7 {
		t.Fatalf("memory summary wastes %d rows", rows)
	}
}

func TestMainGroupsRelatedMetrics(t *testing.T) {
	m := Model{Width: 38, T: DefaultTheme(), State: sources.State{
		SessionPath: "/session", Cwd: "/repo", Session: sources.Session{Model: "main/gpt-6.1-sol", Thinking: "high", Context: 17548, Limit: 272000, TPS: 42, Input: 244, Output: 24, CacheRead: 17280},
		Panels: sources.Panels{Main: sources.Panel{Dir: "~/repo", Repo: "repo", Branch: "main", ModelQuota: "quota 5h ━━━━━━━━ 100% · 7d ━━━━━━━─ 86%"}},
	}}
	rows := expandLines(m.sessionBody())
	plain := ansi.Strip(strings.Join(rows, "\n"))
	for _, want := range []string{"~/repo", "repo · main", "main/gpt-6.1-sol", "high", "100%", "86%"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("missing %s: %s", want, plain)
		}
	}
	grouped := false
	for _, row := range rows {
		line := ansi.Strip(row)
		if strings.Contains(line, "in 244") && strings.Contains(line, "out 24") && strings.Contains(line, "caché 17k") {
			grouped = true
		}
	}
	if !grouped {
		t.Fatalf("in/out/cache must share one row: %s", plain)
	}
	if len(rows) > 10 {
		t.Fatalf("related data must not consume %d rows: %s", len(rows), plain)
	}
}

func TestHeaderIsBrandOnly(t *testing.T) {
	m := Model{Width: 70, State: sources.State{Repo: "repo", Git: sources.Git{Branch: "main"}}}
	h := ansi.Strip(m.header())
	if !strings.Contains(h, "j0k3r-hub") {
		t.Fatalf("missing brand: %q", h)
	}
	if strings.Contains(h, "repo") || strings.Contains(h, "main") {
		t.Fatalf("header leaked data: %q", h)
	}
}

func TestRenderOnceStripsTerminalEscapes(t *testing.T) {
	st := sources.State{
		SessionPath: "/tmp/\x1b[31mred\x1b[0m.jsonl",
		Session:     sources.Session{LastText: "ok \x1b[2J\x07 done"},
		Git:         sources.Git{Branch: "main", Dirty: 1, Files: []string{"\x1b[31ma.go"}},
		Tasks:       []sources.Task{{ID: "t", Agent: "w\x1b[31m", Status: "running", Activity: "\x07x"}},
	}
	out := RenderOnce(st, 70)
	if strings.ContainsAny(out, "\x1b\x07") {
		t.Fatalf("escape survived: %q", out)
	}
}

func TestThemedRenderKeepsWidth(t *testing.T) {
	st := sources.State{
		Repo:        "repo",
		SessionPath: "/tmp/sessions/x.jsonl",
		Session:     sources.Session{Model: "m", Context: 10, Limit: 100, Thinking: "high", TPS: 42, AvgTPS: 40},
		Git:         sources.Git{Branch: "main", Dirty: 1},
	}
	out := RenderOnceWith(st, 70, DefaultTheme())
	if !strings.Contains(out, "\x1b[") {
		t.Fatal("themed render has no ANSI")
	}
	plain := ansi.Strip(out)
	if !strings.Contains(plain, "j0k3r-hub") || !strings.Contains(plain, "42.0 t/s") {
		t.Fatalf("missing title/tps:\n%s", plain)
	}
	for _, line := range strings.Split(out, "\n") {
		if w := displayWidth(line); w > 70 {
			t.Fatalf("line is %d wide: %q", w, line)
		}
	}
}

func TestMainExcludesRemovedNoise(t *testing.T) {
	st := sources.State{
		SessionPath: "/tmp/session.jsonl",
		Session:     sources.Session{LastText: "old completed response"},
		Live:        sources.LiveEvent{Seq: 1, Kind: "tool", Label: "bash", Detail: "go test ./...", State: "working"},
	}
	for _, width := range []int{24, 40, 70} {
		m := Model{State: st, Width: width}
		out := ansi.Strip(strings.Join(m.sessionBody(), "\n"))
		for _, removed := range []string{"bash", "go test", "old completed", "GIT", "ACTIVIDAD", "sesión", "tools", "$"} {
			if strings.Contains(out, removed) {
				t.Fatalf("main still contains %q: %s", removed, out)
			}
		}
	}
}

func TestMetricsShowPiContextPrecisionAndExplicitTokenDirections(t *testing.T) {
	m := Model{Width: 38}
	s := sources.Session{Context: 17548, Limit: 272000, Input: 244, Output: 24}
	if got := ansi.Strip(m.contextValue(s)); !strings.Contains(got, "/272k") || !strings.Contains(got, "6.5%") {
		t.Fatalf("context must include Pi's effective limit and precision: %s", got)
	}
	if got := ansi.Strip(m.tokensValue(s)); !strings.Contains(got, "in 244") || !strings.Contains(got, "out 24") {
		t.Fatalf("token directions must be explicit: %s", got)
	}
}

func TestMainShowsMemoryProviderProjectNotDirectoryGuess(t *testing.T) {
	m := Model{Width: 50, T: DefaultTheme(), State: sources.State{SessionPath: "/session", Cwd: "/repo/other", Panels: sources.Panels{Mem: sources.Panel{Header: []string{"Proyecto: actual-memory-project"}}}}}
	text := ansi.Strip(strings.Join(m.sessionBody(), "\n"))
	if !strings.Contains(text, "memoria") || !strings.Contains(text, "actual-memory-project") {
		t.Fatalf("memory project missing: %s", text)
	}
	m.State.Panels.Mem = sources.Panel{}
	text = ansi.Strip(strings.Join(m.sessionBody(), "\n"))
	if !strings.Contains(text, "memoria") || !strings.Contains(text, "no disponible") {
		t.Fatalf("missing explicit unavailable scope: %s", text)
	}
}

func TestMainAbbreviatesHomeWithoutMatchingSiblingPaths(t *testing.T) {
	t.Setenv("HOME", "/home/example")
	for _, dir := range []string{"/home/example", "/home/example/projects/pihud", "/home/example-other/repo"} {
		m := Model{Width: 70, State: sources.State{SessionPath: "/session", Cwd: dir}}
		text := ansi.Strip(strings.Join(m.sessionBody(), "\n"))
		if strings.HasPrefix(dir, "/home/example-other") {
			if !strings.Contains(text, dir) {
				t.Fatalf("sibling path must not be abbreviated: %s", text)
			}
		} else if strings.Contains(text, "/home/example") || !strings.Contains(text, "~") {
			t.Fatalf("home leaked: %s", text)
		}
	}
}

func TestMainTextDistributesAcrossAvailableWidth(t *testing.T) {
	for _, width := range []int{38, 50, 80} {
		m := Model{Width: width, T: DefaultTheme(), State: sources.State{SessionPath: "/session", Cwd: "/workspace/pihud", Session: sources.Session{Model: "main/gpt-6.1-sol", Thinking: "high", Limit: 272000, Input: 244, Output: 24, CacheRead: 17280}, Panels: sources.Panels{Main: sources.Panel{Repo: "pihud", Branch: "main"}}}}
		rows := expandLines(m.sessionBody())
		for _, row := range rows {
			line := ansi.Strip(row)
			if strings.Contains(line, "main/gpt") && !strings.Contains(line, strings.Repeat(" ", width-4-len("main/gpt-6.1-sol")-len("high"))) {
				t.Fatalf("model/effort not aligned: %q", line)
			}
			if strings.Contains(line, "in 244") && !strings.Contains(line, "caché 17k") {
				t.Fatalf("token row split: %q", line)
			}
		}
	}
}

func TestMainQuotaFillsAvailableWidth(t *testing.T) {
	for _, width := range []int{24, 34, 46, 76} {
		m := Model{Width: width, T: DefaultTheme()}
		row := m.mainQuotaRow("5h ━━━━━━━─ 85% ↻ 4h 36m")
		if displayWidth(row) != width {
			t.Fatalf("quota uses %d of %d columns: %s", displayWidth(row), width, row)
		}
		if !strings.HasSuffix(ansi.Strip(row), "85% 04:36") {
			t.Fatalf("missing aligned values: %s", row)
		}
	}
}

func TestMainQuotaHasCompactBarsAndCountdownPerWindow(t *testing.T) {
	m := Model{Width: 38, T: DefaultTheme(), State: sources.State{SessionPath: "/session", Panels: sources.Panels{Main: sources.Panel{ModelQuota: "quota 5h ━━━━━━━─ 85% ↻ 4h 36m · 7d ━━━━━━━─ 84% ↻ 6d 18h"}}}}
	rows := expandLines(m.sessionBody())
	found := 0
	for _, row := range rows {
		line := ansi.Strip(row)
		if strings.Contains(line, "85%") {
			if !strings.Contains(line, "04:36") || !strings.Contains(line, "━") {
				t.Fatalf("5h bar/countdown missing: %s", line)
			}
			found++
		}
		if strings.Contains(line, "84%") {
			if !strings.Contains(line, "6d18h") || !strings.Contains(line, "━") {
				t.Fatalf("7d bar/countdown missing: %s", line)
			}
			found++
		}
	}
	if found != 2 {
		t.Fatalf("expected two compact window rows: %v", rows)
	}
}

func TestOneShotExcludesPrivateMainQuota(t *testing.T) {
	st := sources.State{SessionID: "one", SessionPath: "/session", Panels: sources.Panels{Main: sources.Panel{ModelQuota: "private-model-quota"}, Todo: sources.Panel{Todo: &sources.Todo{Title: "private-todo-title", Steps: []sources.TodoStep{{Text: "private-todo-step", Status: "open"}}}}}}
	if strings.Contains(RenderOnce(st, 70), "private-") {
		t.Fatal("private bridge leaked through textual --once")
	}
}

func TestEmptySessionWaits(t *testing.T) {
	st := sources.State{
		Repo: "repo",
		Git:  sources.Git{Branch: "main"},
	}
	out := ansi.Strip(RenderOnce(st, 31))
	if !strings.Contains(out, "Esperando sesión de Pi") {
		t.Fatalf("missing waiting state:\n%s", out)
	}
}

func TestFooterRangeAndNoScrollAcrossScrollResizeAndContentChanges(t *testing.T) {
	footerOf := func(m Model) string {
		lines := m.ViewLines()
		return ansi.Strip(lines[len(lines)-1])
	}

	// No-scroll view reports "sin scroll" across narrow/ordinary/wide widths.
	for _, width := range []int{20, 38, 80} {
		m := Model{Width: width, Height: 24, Tab: 2, T: DefaultTheme()}
		m.State.Panels.Mem.Lines = []string{"#1 · Short item", "#2 · Second item"}
		if got := footerOf(m); !strings.Contains(got, "sin scroll") {
			t.Fatalf("width %d: expected sin scroll footer, got %q", width, got)
		}
	}

	// Scrollable view reflects top, mid, clamped bottom, resize, and content updates.
	m := Model{Width: 38, Height: 16, Tab: 2, T: DefaultTheme()}
	for i := 0; i < 30; i++ {
		m.State.Panels.Mem.Lines = append(m.State.Panels.Mem.Lines, fmt.Sprintf("#%d · Memory entry %d", i+1, i+1))
	}
	rows := m.listRows()
	if got, want := footerOf(m), fmt.Sprintf("1–%d/30", rows); !strings.Contains(got, want) {
		t.Fatalf("top footer mismatch: got %q, want %q", got, want)
	}

	m.move(3)
	if got, want := footerOf(m), fmt.Sprintf("4–%d/30", 3+rows); !strings.Contains(got, want) {
		t.Fatalf("scrolled footer mismatch: got %q, want %q", got, want)
	}

	m.move(100)
	if got, want := footerOf(m), fmt.Sprintf("%d–30/30", 30-rows+1); !strings.Contains(got, want) {
		t.Fatalf("bottom footer mismatch: got %q, want %q", got, want)
	}

	// Resizing tall enough for all 30 items transitions immediately to "sin scroll".
	m.Height = 50
	m.clamp()
	if got := footerOf(m); !strings.Contains(got, "sin scroll") {
		t.Fatalf("tall resize should report sin scroll, got %q", got)
	}

	// Content shrink updates footer count immediately (no stale body count).
	m.Height = 16
	m.State.Panels.Mem.Lines = m.State.Panels.Mem.Lines[:15]
	m.clamp()
	rows = m.listRows()
	if got, want := footerOf(m), fmt.Sprintf("1–%d/15", rows); !strings.Contains(got, want) {
		t.Fatalf("updated content footer mismatch: got %q, want %q", got, want)
	}
}

func TestGitCardIsRemoved(t *testing.T) {
	st := sources.State{
		SessionPath: "/tmp/sessions/x.jsonl",
		Session:     sources.Session{Model: "deepseek-flash"},
		Git: sources.Git{
			Branch: "master", Dirty: 111,
			Files: []string{
				"apps/web/app/backend.server.ts",
				"apps/web/app/components/conf.ts",
				"apps/web/app/helpers/poll.ts",
			},
		},
	}
	out := ansi.Strip(RenderOnce(st, 31))
	if strings.Contains(out, "GIT") || strings.Contains(out, "backend.server") || strings.Contains(out, "+108") {
		t.Fatalf("removed git data present: %s", out)
	}
}
