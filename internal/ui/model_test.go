package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"pihud/internal/sources"
)

func TestLiveMetricsUpdateWithoutRefreshingGitOrTasks(t *testing.T) {
	path := "/tmp/session.jsonl"
	input := int64(244)
	tps := 57.6
	m := Model{Width: 38, Height: 24, State: sources.State{
		SessionPath: path, Git: sources.Git{Branch: "main"},
		Tasks: []sources.Task{{ID: "keep"}},
	}}
	if !applyLiveEvent(&m, sources.LiveEvent{Seq: 2, At: "2026-11-16T01:00:00Z", SessionPath: &path, Input: &input, TPS: &tps, TPSSource: "pi"}, nil) {
		t.Fatal("expected live event to be applied")
	}
	if m.State.Session.Input != input || m.State.Session.TPS != tps {
		t.Fatalf("live metrics were not applied: %+v", m.State.Session)
	}
	if m.State.Git.Branch != "main" || len(m.State.Tasks) != 1 || m.State.Tasks[0].ID != "keep" {
		t.Fatal("live updates must preserve independently refreshed git and tasks")
	}
}

func TestStaleLiveEventCannotReplaceNewerLiveMetrics(t *testing.T) {
	path := "/tmp/session.jsonl"
	newInput, oldInput := int64(20), int64(10)
	m := Model{Width: 38, Height: 24, State: sources.State{}}
	applyLiveEvent(&m, sources.LiveEvent{Seq: 20, At: "2026-11-16T01:00:01.100Z", SessionPath: &path, Input: &newInput}, nil)
	if applyLiveEvent(&m, sources.LiveEvent{Seq: 10, At: "2026-11-16T01:00:01Z", SessionPath: &path, Input: &oldInput}, nil) {
		t.Fatal("older live event must be ignored")
	}
	if m.State.Session.Input != 20 {
		t.Fatalf("stale event rolled back live metrics: %+v", m.State)
	}
}

func TestPanelScrollKeepsHeaderAndTabsFixed(t *testing.T) {
	m := Model{Width: 38, Height: 20, Tab: 2}
	m.State.Panels.Mem.Header = []string{"Proyecto: pihud", "Memorias: 50", "Indexadas: 48", "Pendientes: 1 · Con error: 1", "E5: disponible · e5-small-v2"}
	for i := 0; i < 50; i++ {
		m.State.Panels.Mem.Lines = append(m.State.Panels.Mem.Lines, "#12 · Memory title")
	}
	before := m.ViewLines()
	m.move(12)
	after := m.ViewLines()
	for i := range m.fixedLines() {
		if before[i] != after[i] {
			t.Fatalf("fixed header moved at row %d", i)
		}
	}
	if m.Offsets[2] == 0 {
		t.Fatal("memory panel did not scroll")
	}
	// All five tabs remain clickable when wrapped onto multiple fixed rows.
	m.Width = 20
	_, rows, starts := m.tabLayout()
	for i := range rows {
		m.onClick(starts[i], rows[i])
		if m.Tab != i {
			t.Fatalf("tab %d inaccessible", i)
		}
	}
}

func TestLongPanelWordsAreWrappedWithoutLoss(t *testing.T) {
	m := Model{Width: 10}
	raw := strings.Repeat("z", 80)
	body := m.panelBody(sources.Panel{Lines: []string{raw}}, "")
	for _, line := range body {
		if displayWidth(line) > 10 {
			t.Fatalf("long word lost to clipping: %q", line)
		}
	}
	if !strings.Contains(strings.Join(body, ""), raw) {
		t.Fatal("content lost")
	}
}

func TestNavigationUsesEqualCellsWithoutNumbers(t *testing.T) {
	for _, width := range []int{20, 24, 31, 38, 70} {
		m := Model{Width: width, Height: 24}
		_, rows, starts := m.tabLayout()
		cell := m.tabCellWidth()
		for i, label := range m.tabLabels() {
			if strings.ContainsAny(label, "12345") {
				t.Fatal("navigation contains numbers")
			}
			if starts[i] != (i%m.tabColumns())*cell {
				t.Fatal("unequal navigation cell")
			}
			m.onClick(starts[i]+cell-1, rows[i])
			if m.Tab != i {
				t.Fatalf("width %d: full cell %d not clickable", width, i)
			}
		}
	}
}

func TestAllStyledViewsFitViewportAndKeepHeader(t *testing.T) {
	st := sources.State{SessionPath: "/session", Session: sources.Session{Model: "provider/very-long-model-name", Thinking: "high", Context: 12000, Limit: 200000, Input: 200, Output: 300, TPS: 42}}
	st.Panels.Quota = sources.Panel{Lines: []string{"OPENAI (1)", "  operator@example.com · plan pro", "    weekly: 73.2% libre · [████░░] · reset en 2d"}}
	st.Panels.Mem = sources.Panel{Header: []string{"Proyecto: pihud", "Memorias: 25", "Indexadas: 20 · Pendientes: 4 · Con error: 1", "E5: disponible · intfloat/e5-small-v2"}, Lines: []string{"#12 · A title", "#13 · Another memory title", "#14 · A very long memory title that should occupy only one row"}}
	st.Panels.Sup = sources.Panel{Lines: []string{"ORQUESTADOR · solo lectura", "Estado: working", "Modelo activo: provider/very-long-model-name", "SUBAGENTES", "Default"}}
	st.Tasks = []sources.Task{{ID: "a", Name: "Revisión visual", Agent: "worker", Model: "provider/long-model", Status: "running", Activity: "Leyendo los archivos del proyecto"}}
	st.SessionTasks = st.Tasks
	for _, width := range []int{20, 31, 46, 80} {
		for tab := 0; tab < 5; tab++ {
			m := Model{State: st, T: DefaultTheme(), Tab: tab, Width: width, Height: 24}
			for _, scroll := range []int{0, 3, 100} {
				m.move(scroll)
				lines := m.ViewLines()
				if len(lines) != 24 {
					t.Fatalf("height changed: %d", len(lines))
				}
				for _, line := range lines {
					if displayWidth(line) > width {
						t.Fatalf("tab %d width %d: overflow", tab, width)
					}
				}
				if !strings.Contains(ansi.Strip(lines[0]), "j0k3r-hub") {
					t.Fatal("header moved")
				}
			}
		}
	}
}

func TestSupervisorSubtabsSeparateContentAndScroll(t *testing.T) {
	for _, width := range []int{20, 32, 38, 80} {
		m := Model{Width: width, Height: 14, Tab: 4, T: DefaultTheme(), State: sources.State{Panels: sources.Panels{Sup: sources.Panel{Lines: []string{"ORQUESTADOR · solo lectura", "Estado: working", "Modelo activo: orch-model", "Modelos: 12", "  1. model-a", "  2. model-b", "  3. model-c", "  4. model-d", "Umbral rotación: 90%", "SUBAGENTES", "Asignación automática: sí", "Default", "  1. worker-model", "researcher: custom", "  1. research-model"}}}}}
		text := ansi.Strip(strings.Join(m.body(), "\n"))
		if strings.Contains(text, "worker-model") || !strings.Contains(text, "orch-model") {
			t.Fatalf("orchestrator content mixed: %s", text)
		}
		m.move(2)
		offset := m.Offsets[m.scrollKey()]
		if offset == 0 {
			t.Fatal("expected orchestrator scroll")
		}
		m.onClick(width-1, len(m.fixedLines())-1)
		if m.SupTab != 1 || m.Offsets[m.scrollKey()] != 0 {
			t.Fatal("subagent subtab did not have independent scroll")
		}
		text = ansi.Strip(strings.Join(m.body(), "\n"))
		if strings.Contains(text, "orch-model") || !strings.Contains(text, "worker-model") {
			t.Fatalf("subagent content mixed: %s", text)
		}
		m.onClick(0, len(m.fixedLines())-1)
		if m.SupTab != 0 || m.Offsets[m.scrollKey()] != offset {
			t.Fatal("orchestrator scroll lost")
		}
		if m.Width != width {
			t.Fatal("subtab click changed viewport width")
		}
		for _, row := range m.fixedLines() {
			if displayWidth(row) > width {
				t.Fatalf("subtab overflow: %q", row)
			}
		}
	}
}

func TestMainActiveCardDisappearsOnSessionSwitch(t *testing.T) {
	m := Model{Width: 38, Height: 30, T: DefaultTheme(), State: sources.State{SessionID: "one", SessionPath: "/session", SessionTasks: []sources.Task{{Agent: "worker", Status: "running"}}}}
	if !strings.Contains(ansi.Strip(strings.Join(m.body(), "\n")), "Subagentes · 1") {
		t.Fatal("active card missing")
	}
	path := "/next"
	applyLiveEvent(&m, sources.LiveEvent{SessionID: "two", SessionPath: &path}, nil)
	if strings.Contains(ansi.Strip(strings.Join(m.body(), "\n")), "Subagentes") {
		t.Fatal("old session execution survived switch")
	}
}

func TestSubsClicksNeverShrinkViewport(t *testing.T) {
	for _, populated := range []bool{false, true} {
		for _, width := range []int{20, 31, 38, 70} {
			m := Model{Width: width, Height: 30, Tab: 3, T: DefaultTheme()}
			if populated {
				m.State.SessionTasks = []sources.Task{{ID: "a", Agent: "worker", Status: "running"}}
				m.State.Tasks = m.State.SessionTasks
			}
			for _, subTab := range []int{0, 1} {
				m.SubTab = subTab
				for i := 0; i < 5; i++ {
					// Content and empty-space clicks use the same hit-testing path.
					m.onClick(5, len(m.fixedLines())+3+i)
					if m.Width != width {
						t.Fatalf("subs click changed width %d to %d (populated=%t, subTab=%d)", width, m.Width, populated, subTab)
					}
				}
			}
		}
	}
}

func TestMouseMapping(t *testing.T) {
	m := Model{
		Width:  70,
		Height: 24,
		SubTab: 1,
		State: sources.State{
			Tasks: []sources.Task{
				{ID: "a", Agent: "worker", Status: "running"},
				{ID: "b", Agent: "worker", Status: "completed"},
				{ID: "c", Agent: "worker", Status: "failed"},
			},
		},
	}

	m.onClick(0, tabRow)
	if m.Tab != 0 {
		t.Fatalf("tab 0: %d", m.Tab)
	}
	m.onClick(3*m.tabCellWidth(), tabRow)
	if m.Tab != 3 {
		t.Fatalf("tab subs: %d", m.Tab)
	}

	// A task block is selected by any of its visible content rows.
	inner := m
	inner.Width = m.Width - 4
	top := len(m.fixedLines()) + cardContentTop + 1 + len(inner.taskSummary())
	m.onClick(5, top+len(inner.taskBlock(m.State.Tasks[0], true)))
	if m.Sel != 1 {
		t.Fatalf("row click: %d", m.Sel)
	}

	m.move(-100)
	if m.Scroll != 0 {
		t.Fatal("scroll must clamp at top")
	}
	m.Height = 12
	m.move(100)
	if m.Scroll == 0 {
		t.Fatal("scroll must reach remaining task blocks")
	}

	// Resizing clamps the viewport without losing scroll support.
	m.Width, m.Height = 70, 8
	m.move(3)
	if m.Scroll == 0 {
		t.Fatalf("expected scroll, got %d", m.Scroll)
	}
}
