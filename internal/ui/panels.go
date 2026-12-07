package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"pihud/internal/sources"
)

// A single-cell gutter leaves the narrow side panel readable without nested boxes.
func (m Model) wrapped(style Style, text string, inset int) []string {
	if text == "" {
		return nil
	}
	width := max(1, m.Width-inset)
	lines := strings.Split(ansi.Wrap(clean(text), width, ""), "\n")
	for i := range lines {
		lines[i] = strings.Repeat(" ", inset) + style.Render(lines[i])
	}
	return lines
}
func (m Model) section(title string) string {
	return m.T.CardTitle.Render(ansi.Truncate(" "+title, max(1, m.Width), "…"))
}
func (m Model) inline(label, value string, style Style) string {
	prefix := clean(label) + " "
	return m.T.Dim.Render(prefix) + style.Render(ansi.Truncate(clean(value), max(1, m.Width-displayWidth(prefix)), "…"))
}
func (m Model) metric(label, value string) []string {
	width := max(1, m.Width-2)
	label = clean(label)
	if displayWidth(label)+displayWidth(value)+2 <= width {
		return []string{" " + m.T.Dim.Render(label) + strings.Repeat(" ", width-displayWidth(label)-displayWidth(value)) + value}
	}
	out := m.wrapped(m.T.Dim, label, 1)
	return append(out, m.wrapped(m.T.Cyan, ansi.Strip(value), 2)...)
}
func (m Model) notice(title, detail string, warning bool) []string {
	style := m.T.Cyan
	if warning {
		style = m.T.Warn
	}
	out := []string{""}
	out = append(out, m.wrapped(style, title, 1)...)
	out = append(out, "")
	return append(out, m.wrapped(m.T.Dim, detail, 1)...)
}
func (m Model) panelStatus(p sources.Panel) []string {
	if p.Error != "" {
		detail := "La fuente se volverá a consultar automáticamente."
		if len(p.Lines) > 0 {
			detail = "Se conserva la última lectura disponible."
		}
		return m.notice(p.Error, detail, true)
	}
	if len(p.Lines) == 0 {
		return m.notice("Esperando datos", "La vista se actualizará automáticamente.", false)
	}
	return nil
}
func providerTitle(text string) string {
	for _, name := range []string{"OPENAI", "CODEX", "DEEPSEEK", "DEEPRELAY", "ANTIGRAVITY"} {
		if strings.HasPrefix(text, name) {
			label := map[string]string{"OPENAI": "OpenAI", "CODEX": "Codex", "DEEPSEEK": "DeepSeek", "DEEPRELAY": "DeepRelay", "ANTIGRAVITY": "Antigravity"}[name]
			return label + strings.TrimPrefix(text, name)
		}
	}
	text = strings.ToLower(text)
	if text == "" {
		return ""
	}
	return strings.ToUpper(text[:1]) + text[1:]
}
func (m Model) memoryBody(p sources.Panel) []string {
	out := m.panelStatus(p)
	for _, raw := range p.Lines {
		text := clean(raw)
		if !strings.HasPrefix(text, "#") {
			continue
		}
		id, title, ok := strings.Cut(text, " · ")
		if !ok {
			continue
		}
		prefix := " " + id + " "
		available := max(0, m.Width-displayWidth(prefix))
		out = append(out, m.T.Accent.Render(prefix)+m.T.Model.Render(ansi.Truncate(title, available, "…")))
	}
	if len(out) == 0 {
		out = m.notice("Sin memorias", "Las memorias del proyecto aparecerán aquí.", false)
	}
	return out
}
func (m Model) memorySummary() []string {
	inner := m
	inner.Width = max(1, m.Width-4)
	return expandLines([]string{m.card("◆ Memoria del proyecto", inner.memorySummaryContent())})
}
func (m Model) memorySummaryContent() []string {
	p := m.State.Panels.Mem
	out := []string{}
	for _, line := range p.Header {
		if strings.HasPrefix(line, "E5:") {
			style := m.T.Warn
			if strings.Contains(line, "E5: disponible") {
				style = m.T.OK
			}
			status, model, hasModel := strings.Cut(line, " · ")
			_ = model
			_ = hasModel
			out = append(out, m.inline("E5", strings.TrimPrefix(status, "E5: "), style))
		} else if strings.Contains(line, " · ") {
			// Index health occupies a compact line, not a stack of wrapped labels.
			summary := strings.NewReplacer("Indexadas:", "idx", "Pendientes:", "pend", "Con error:", "err").Replace(line)
			out = append(out, m.T.Cyan.Render(ansi.Truncate(clean(summary), m.Width, "…")))
		} else {
			label, value, ok := strings.Cut(line, ": ")
			if ok {
				out = append(out, m.inline(strings.ToLower(label), value, m.T.Model))
			} else {
				out = append(out, m.wrapped(m.T.Dim, line, 1)...)
			}
		}
	}
	return out
}
func (m Model) supervisorBody(p sources.Panel) []string {
	inner := m
	inner.Width = max(1, m.Width-4)
	title := "Orquestador"
	if m.SupTab == 1 {
		title = "Subagentes"
	}
	return expandLines([]string{m.card(title, inner.supervisorContent(p))})
}
func (m Model) supervisorContent(p sources.Panel) []string {
	out := m.panelStatus(p)
	section := 0
	for _, raw := range p.Lines {
		text := strings.TrimSpace(clean(raw))
		if strings.HasPrefix(text, "ORQUESTADOR") {
			section = 0
			continue
		}
		if text == "SUBAGENTES" {
			section = 1
			continue
		}
		if section != m.SupTab || text == "Editar desde /supervisor en Pi" {
			continue
		}
		switch {
		case text == "":
			continue
		case text == "Default":
			out = append(out, m.section("Pool por defecto"))
		case strings.HasPrefix(raw, "  "):
			_, model, ok := strings.Cut(text, ". ")
			if !ok {
				model = text
			}
			out = append(out, m.wrapped(m.T.Cyan, "› "+clean(model), 0)...)
		default:
			label, value, ok := strings.Cut(text, ": ")
			if !ok {
				out = append(out, m.wrapped(m.T.Dim, text, 1)...)
				continue
			}
			style := m.T.Cyan
			switch value {
			case "sí", "working", "idle":
				style = m.T.OK
			case "no", "inactivo":
				style = m.T.Dim
			}
			if strings.HasPrefix(value, "halted") {
				style = m.T.Err
			}
			if label == "Modelos" {
				out = append(out, m.section("Pool de modelos"))
			}
			if label == "Umbral rotación" {
				out = append(out, m.section("Reglas"))
			}
			if displayWidth(label)+displayWidth(value)+1 <= m.Width {
				out = append(out, m.spread(m.T.Dim.Render(strings.ToLower(label)), style.Render(value)))
			} else {
				out = append(out, m.T.Dim.Render(strings.ToLower(label)))
				out = append(out, m.wrapped(style, value, 1)...)
			}
		}
	}
	return out
}

func (m Model) activeTodoCard() []string {
	todo := m.State.Panels.Todo.Todo
	if m.State.SessionID == "" || todo == nil {
		return nil
	}
	inner := m
	inner.Width = max(1, m.Width-4)
	completed := 0
	for _, step := range todo.Steps {
		if step.Status == "completed" {
			completed++
		}
	}
	rows := inner.wrapped(m.T.Model, todo.Title, 0)
	if !m.CollapsedTodo {
		for i, step := range todo.Steps {
			marker, style := "○", m.T.Model
			if step.Status == "completed" {
				marker, style = "✓", m.T.Dim
			}
			rows = append(rows, inner.wrapped(style, fmt.Sprintf("%s %d. %s", marker, i+1, step.Text), 0)...)
		}
	}
	marker := "▾"
	if m.CollapsedTodo {
		marker = "▸"
	}
	return expandLines([]string{m.card(fmt.Sprintf("%s TODO · %d/%d", marker, completed, len(todo.Steps)), rows)})
}

func (m Model) activeSubagentsCard() []string {
	if m.State.SessionID == "" {
		return nil
	}
	inner := m
	inner.Width = max(1, m.Width-4)
	rows := []string{}
	count := 0
	for _, task := range m.State.SessionTasks {
		if task.Status != "running" {
			continue
		}
		count++
		name := m.T.Model.Render("● " + clean(fallback(task.Name, task.Agent)))
		model := m.T.Cyan.Render(modelName(task.Model))
		activity := fallback(task.Activity, fallback(task.Preview, task.Task))
		if activity != "" && displayWidth(name)+displayWidth(model)+displayWidth(activity)+6 <= inner.Width {
			rows = append(rows, inner.spread(name+" · "+model, m.T.Dim.Render(activity)))
			continue
		}
		if displayWidth(name)+displayWidth(model)+1 <= inner.Width {
			rows = append(rows, inner.spread(name, model))
		} else {
			rows = append(rows, inner.wrapped(m.T.Model, "● "+clean(fallback(task.Name, task.Agent)), 0)...)
			rows = append(rows, inner.wrapped(m.T.Cyan, modelName(task.Model), 2)...)
		}
		if activity != "" {
			rows = append(rows, m.T.Dim.Render(ansi.Truncate("  "+activity, inner.Width, "…")))
		}
	}
	if count == 0 {
		return nil
	}
	marker := "▾"
	if m.CollapsedSubagents {
		marker, rows = "▸", nil
	}
	return expandLines([]string{m.card(fmt.Sprintf("Subagentes · %d %s", count, marker), rows)})
}

func (m Model) taskBlock(t sources.Task, selected bool) []string {
	name := clean(fallback(t.Name, t.Agent))
	title := m.statusMarker(t.Status) + " " + name
	if selected {
		title = "▸ " + title
	}
	style := m.T.Model
	if selected {
		style = m.T.Selected
	}
	tokens := fmtTokens(t.Input+t.Output) + " tok"
	if displayWidth(title)+displayWidth(tokens)+1 > m.Width {
		tokens = fmtTokens(t.Input + t.Output)
	}
	available := max(1, m.Width-displayWidth(tokens)-2)
	title = ansi.Truncate(title, available, "…")
	out := []string{style.Render(title) + strings.Repeat(" ", max(1, m.Width-displayWidth(title)-displayWidth(tokens))) + m.T.Dim.Render(tokens)}
	out = append(out, "  "+m.T.Cyan.Render(ansi.Truncate(modelName(t.Model)+" · "+fallback(t.Effort, "—"), max(1, m.Width-2), "…")))
	detail := fallback(t.Activity, fallback(t.Preview, t.Task))
	switch strings.ToLower(strings.TrimSpace(detail)) {
	case "completed", "failed", "running", "completado", "fallido", "en curso":
		detail = ""
	}
	for _, prefix := range []string{"failed:", "completed:", "fallido:", "completado:"} {
		if strings.HasPrefix(strings.ToLower(detail), prefix) {
			detail = strings.TrimSpace(detail[len(prefix):])
			break
		}
	}
	if detail != "" {
		out = append(out, "  "+m.T.Dim.Render(ansi.Truncate(detail, max(1, m.Width-2), "…")))
	}
	return append(out, "")
}

func (m Model) taskSummary() []string {
	c := m.State.Counts
	if m.SubTab == 0 {
		c = m.State.SessionCounts
	}
	return []string{m.T.OK.Render(fmt.Sprintf(" ● %d", c.Running)) + m.T.Dim.Render(" en curso"), m.T.Blue.Render(fmt.Sprintf(" ✓ %d", c.Completed)) + m.T.Dim.Render(" completados") + m.T.Err.Render(fmt.Sprintf("  ! %d", c.Failed)) + m.T.Dim.Render(" fallidos"), ""}
}
