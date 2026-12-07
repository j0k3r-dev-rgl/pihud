package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"pihud/internal/sources"
)

const (
	cardContentTop = 1 // Top border (or plain-text heading) precedes content.
	tabRow         = 2
	contentTop     = 3
	listTop        = 7
)

type Model struct {
	PaneID             string
	Cwd                string
	Src                *sources.Sources
	State              sources.State
	T                  Theme
	Tab                int
	SubTab             int
	SupTab             int
	Width              int
	Height             int
	Sel                int
	Scroll             int
	Offsets            [7]int
	CollapsedTodo      bool
	CollapsedSubagents bool
	ExpandedQuota      string
}

func New(paneID, cwd string, src *sources.Sources) Model {
	return Model{PaneID: paneID, Cwd: cwd, Src: src, T: DefaultTheme(), Width: 70, Height: 24}
}

func (m Model) tabColumns() int   { return max(1, min(5, m.Width/6)) }
func (m Model) tabCellWidth() int { return max(1, m.Width/m.tabColumns()) }
func (m Model) tabLayout() (lines []string, rows, starts []int) {
	columns, width := m.tabColumns(), m.tabCellWidth()
	for i, label := range m.tabLabels() {
		row, col := i/columns, i%columns
		if col == 0 {
			lines = append(lines, "")
		}
		rows = append(rows, tabRow+row)
		starts = append(starts, col*width)
		style := m.T.TabOff
		if m.Tab == i {
			style = m.T.TabOn
		}
		lines[row] += style.Render(centerCell(label, width))
	}
	return
}

func centerCell(label string, width int) string {
	label = ansi.Truncate(label, width, "")
	left := max(0, (width-displayWidth(label))/2)
	return strings.Repeat(" ", left) + label + strings.Repeat(" ", max(0, width-left-displayWidth(label)))
}

func (m Model) fixedLines() []string {
	tabs, _, _ := m.tabLayout()
	lines := append([]string{m.header(), m.rule()}, tabs...)
	lines = append(lines, "")
	if m.Tab == 2 && len(m.State.Panels.Mem.Header) > 0 {
		lines = append(lines, m.memorySummary()...)
	}
	if m.Tab == 3 || m.Tab == 4 {
		var row strings.Builder
		labels, selected := []string{"sesión", "histórico"}, m.SubTab
		if m.Tab == 4 {
			labels, selected = []string{"orquestador", "subagentes"}, m.SupTab
		}
		width := max(1, m.Width/2)
		for i, label := range labels {
			style := m.T.TabOff
			if selected == i {
				style = m.T.TabOn
			}
			row.WriteString(style.Render(centerCell(label, width)))
		}
		lines = append(lines, row.String())
	}
	return lines
}

// ViewLines builds the exact clipped viewport rows for the current frame,
// computing m.body() only once.
func (m Model) ViewLines() []string {
	cp := m
	return cp.renderLines()
}

// renderLines clamps selection/scroll and produces the clipped viewport rows
// with a single m.body() evaluation per frame.
func (m *Model) renderLines() []string {
	if m.Width <= 0 {
		m.Width = 70
	}
	if m.Height <= 0 {
		m.Height = 24
	}
	tasks := m.visibleTasks()
	m.Sel = max(0, min(m.Sel, len(tasks)-1))

	lines := m.fixedLines()
	rows := max(1, m.Height-len(lines)-1)
	body := expandLines(m.body())
	key := m.scrollKey()
	start := max(0, min(m.Offsets[key], max(0, len(body)-rows)))
	m.Offsets[key] = start
	m.Scroll = start

	lines = append(lines, body[start:]...)
	if len(lines) > m.Height-1 {
		lines = lines[:m.Height-1]
	}
	for len(lines) < m.Height-1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.footer(len(body), rows))
	return clipLineSlice(lines, m.Width)
}

func (m Model) body() []string {
	switch m.Tab {
	case 1:
		return m.quotaBody(m.State.Panels.Quota)
	case 2:
		return m.memoryBody(m.State.Panels.Mem)
	case 3:
		return m.subagentsBody()
	case 4:
		return m.supervisorBody(m.State.Panels.Sup)
	default:
		return m.mainBody()
	}
}

func (m Model) panelBody(panel sources.Panel, title string) []string {
	lines := []string{m.T.CardTitle.Render(title), ""}
	if panel.UpdatedAt != "" {
		lines = append(lines, m.T.Dim.Render("Actualizado: "+clean(panel.UpdatedAt)))
	}
	if panel.Error != "" {
		lines = append(lines, m.T.Warn.Render(clean(panel.Error)))
	}
	if len(panel.Lines) == 0 && panel.Error == "" {
		lines = append(lines, m.T.Dim.Render("esperando datos…"))
	}
	for _, line := range panel.Lines {
		// Wrap, do not truncate human-only source content: horizontal clipping must not hide fields.
		if strings.TrimSpace(line) == "" {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, strings.Split(ansi.Wrap(clean(line), max(1, m.Width), ""), "\n")...)
	}
	return lines
}

func (m Model) visibleTasks() []sources.Task {
	if m.SubTab == 0 {
		return m.State.SessionTasks
	}
	return m.State.Tasks
}

func (m Model) scrollKey() int {
	if m.Tab == 4 && m.SupTab == 1 {
		return 6
	}
	if m.Tab == 3 && m.SubTab == 1 {
		return 5
	}
	return m.Tab
}

func (m Model) listRows() int { return max(1, m.Height-len(m.fixedLines())-1) }

func (m *Model) move(d int) {
	key := m.scrollKey()
	m.Offsets[key] += d
	m.clamp()
}

func (m *Model) clamp() {
	tasks := m.visibleTasks()
	m.Sel = max(0, min(m.Sel, len(tasks)-1))
	key := m.scrollKey()
	m.Offsets[key] = max(0, min(m.Offsets[key], len(expandLines(m.body()))-m.listRows()))
	m.Scroll = m.Offsets[key]
}

func (m *Model) onClick(x, y int) {
	_, rows, starts := m.tabLayout()
	for i := range m.tabLabels() {
		if y == rows[i] && x >= starts[i] && x < starts[i]+m.tabCellWidth() {
			m.Tab = i
			m.Sel = 0
			m.clamp()
			return
		}
	}
	top := len(m.fixedLines())
	if m.Tab == 0 && y >= top && y < m.Height-1 && x >= 0 && x < m.Width {
		row := m.Offsets[0] + y - top
		start := len(m.sessionBody()) + 1
		for i, card := range [][]string{m.activeTodoCard(), m.activeSubagentsCard()} {
			if len(card) == 0 {
				continue
			}
			if row >= start && row < start+len(card) {
				if i == 0 {
					m.CollapsedTodo = !m.CollapsedTodo
				} else {
					m.CollapsedSubagents = !m.CollapsedSubagents
				}
				m.clamp()
				return
			}
			start += len(card) + 1
		}
		return
	}
	if m.Tab == 1 {
		row := m.Offsets[m.scrollKey()] + y - top - cardContentTop
		if y < top || row < 0 {
			return
		}
		inner := *m
		inner.Width = max(1, m.Width-4)
		_, hits := inner.quotaRows(m.State.Panels.Quota)
		for _, hit := range hits {
			if row == hit.Row {
				if m.ExpandedQuota == hit.ID {
					m.ExpandedQuota = ""
				} else {
					m.ExpandedQuota = hit.ID
				}
				m.clamp()
				return
			}
		}
		return
	}
	if (m.Tab == 3 || m.Tab == 4) && y == top-1 {
		selected := 0
		if x >= max(1, m.Width/2) {
			selected = 1
		}
		if m.Tab == 4 {
			m.SupTab = selected
		} else {
			m.SubTab = selected
		}
		m.Sel = 0
		m.clamp()
		return
	}
	if m.Tab != 3 || y < top {
		return
	}
	row := m.Offsets[m.scrollKey()] + y - top
	inner := *m
	inner.Width = max(1, m.Width-4)
	start := cardContentTop + 1 + len(inner.taskSummary())
	for i, task := range m.visibleTasks() {
		end := start + len(inner.taskBlock(task, i == m.Sel))
		if row >= start && row < end {
			m.Sel = i
			m.clamp()
			return
		}
		start = end
	}
}
