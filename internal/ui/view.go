package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"pihud/internal/sources"
)

func displayWidth(s string) int { return ansi.StringWidth(s) }

func (m Model) header() string {
	title := "j0k3r-hub"
	if m.T.Styled {
		title = m.T.Model.Render(title)
	}
	inner := m.T.Pink.Render("◆ ") + title + m.T.Pink.Render(" ◆")
	padLeft := (m.Width - displayWidth(inner)) / 2
	if padLeft < 0 {
		padLeft = 0
	}
	return strings.Repeat(" ", padLeft) + inner
}

func (m Model) rule() string {
	w := m.Width
	if w < 1 {
		w = 1
	}
	line := strings.Repeat("─", w)
	if m.T.Styled {
		return m.T.Accent.Render(line)
	}
	return m.T.Dim.Render(line)
}

func (m Model) tabLabels() []string {
	return []string{"main", "quota", "mem", "subs", "sup"}
}

func (m Model) tabs() string {
	labels := m.tabLabels()
	var b strings.Builder
	for i, label := range labels {
		if i > 0 {
			b.WriteString(m.T.Dim.Render("│"))
		}
		if i == m.Tab {
			b.WriteString(m.T.TabOn.Render(label))
		} else {
			b.WriteString(m.T.TabOff.Render(label))
		}
	}
	return b.String()
}

func (m Model) footer(total, rows int) string {
	offset := m.Offsets[m.scrollKey()]
	left := m.T.OK.Render("●") + m.T.Dim.Render(" auto")
	right := m.T.Dim.Render("sin scroll")
	if total > rows {
		right = m.T.Cyan.Render(fmt.Sprintf("%d–%d/%d", offset+1, min(total, offset+rows), total))
	}
	gap := max(1, m.Width-displayWidth(left)-displayWidth(right))
	return left + strings.Repeat(" ", gap) + right
}

func (m Model) card(title string, lines []string) string {
	return m.cardWith(m.T.Card, m.T.CardTitle, title, lines)
}

func (m Model) cardWith(cardStyle, titleStyle Style, title string, lines []string) string {
	total := m.Width
	if total < 12 {
		total = 12
	}
	inner := total - 4
	clipped := make([]string, 0, len(lines))
	for _, line := range lines {
		clipped = append(clipped, ansi.Truncate(line, inner, "…"))
	}
	title = strings.TrimPrefix(clean(title), "◆ ")
	if !cardStyle.Border {
		body := titleStyle.Render(ansi.Truncate(title, inner, "…"))
		if len(clipped) > 0 {
			body += "\n" + strings.Join(clipped, "\n")
		}
		return body
	}
	if len(clipped) == 0 {
		clipped = []string{""}
	}
	stroke := Style{FG: cardStyle.BorderFG}
	label := " " + ansi.Truncate(title, max(1, total-5), "…") + " "
	rest := max(0, total-3-displayWidth(label))
	rows := make([]string, 0, len(clipped)+2)
	rows = append(rows, stroke.Render("╭─")+titleStyle.Render(label)+stroke.Render(strings.Repeat("─", rest)+"╮"))
	side := stroke.Render("│")
	for _, line := range clipped {
		rows = append(rows, side+" "+pad(line, inner)+" "+side)
	}
	rows = append(rows, stroke.Render("╰"+strings.Repeat("─", total-2)+"╯"))
	return strings.Join(rows, "\n")
}

func (m Model) kv(label, value string) string {
	inner := m.Width - 4
	if inner < 8 {
		inner = 8
	}
	lw := displayWidth(label)
	avail := inner - lw - 1
	if avail < 1 {
		avail = 1
	}
	if displayWidth(value) > avail {
		value = ansi.Truncate(value, avail, "…")
	}
	gap := inner - lw - displayWidth(value)
	if gap < 1 {
		gap = 1
	}
	return m.T.Dim.Render(label) + strings.Repeat(" ", gap) + value
}

func (m Model) spread(left, right string) string {
	space := m.Width - displayWidth(left) - displayWidth(right)
	if space < 1 {
		left = ansi.Truncate(left, max(1, m.Width-displayWidth(right)-1), "…")
		space = max(1, m.Width-displayWidth(left)-displayWidth(right))
	}
	return left + strings.Repeat(" ", space) + right
}

func (m Model) mainBody() []string {
	out := m.sessionBody()
	for _, card := range [][]string{m.activeTodoCard(), m.activeSubagentsCard()} {
		if len(card) > 0 {
			out = append(out, "")
			out = append(out, card...)
		}
	}
	return out
}

func (m Model) sessionBody() []string {
	s := m.State.Session
	if m.State.SessionPath == "" {
		return m.notice("Esperando sesión de Pi", "El panel se actualizará al conectar la sesión.", false)
	}
	inner := m
	inner.Width = max(1, m.Width-4)
	p := m.State.Panels.Main
	lines := []string{}
	dir := fallback(p.Dir, m.State.Cwd)
	if dir != "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" && (dir == home || strings.HasPrefix(dir, home+string(os.PathSeparator))) {
			dir = "~" + strings.TrimPrefix(dir, home)
		}
		lines = append(lines, inner.spread(m.T.Dim.Render("dir"), m.T.Cyan.Render(ansi.Truncate(dir, max(1, inner.Width-4), "…"))))
	}
	if p.Repo != "" {
		lines = append(lines, inner.spread(m.T.Dim.Render("repo"), m.T.Pink.Render(ansi.Truncate(p.Repo+" · "+p.Branch, max(1, inner.Width-5), "…"))))
	}
	memoryProject := "no disponible"
	for _, header := range m.State.Panels.Mem.Header {
		if project, ok := strings.CutPrefix(header, "Proyecto: "); ok && strings.TrimSpace(project) != "" {
			memoryProject = clean(project)
			break
		}
	}
	lines = append(lines, inner.spread(m.T.Dim.Render("memoria"), m.T.Accent.Render(ansi.Truncate(memoryProject, max(1, inner.Width-8), "…"))))
	effort := fallback(s.Thinking, "—")
	model := ansi.Truncate(fallback(s.Model, "sin modelo"), max(1, inner.Width-displayWidth(effort)-1), "…")
	lines = append(lines, inner.spread(m.T.Model.Render(model), m.T.Effort.Render(effort)))
	contextModel := inner
	contextModel.Width = min(inner.Width, 45)
	context := m.T.Dim.Render("ctx ") + m.T.Cyan.Render(ansi.Strip(contextModel.contextValue(s)))
	speed := m.T.Dim.Render("tps ") + m.T.OK.Render(ansi.Strip(inner.tpsValue(s)))
	if displayWidth(context)+displayWidth(speed)+1 <= inner.Width {
		lines = append(lines, inner.spread(context, speed))
	} else {
		lines = append(lines, inner.inline("ctx", ansi.Strip(contextModel.contextValue(s)), m.T.Cyan))
		lines = append(lines, inner.inline("tps", ansi.Strip(inner.tpsValue(s)), m.T.OK))
	}
	input, output, cache := "in "+fmtTokens(s.Input), "out "+fmtTokens(s.Output), "caché "+fmtTokens(s.CacheRead+s.CacheWrite)
	if displayWidth(input+output+cache)+2 > inner.Width {
		cache = "c " + fmtTokens(s.CacheRead+s.CacheWrite)
	}
	space := max(2, inner.Width-displayWidth(input+output+cache))
	tokens := m.T.Cyan.Render(input) + strings.Repeat(" ", space/2) + m.T.Cyan.Render(output) + strings.Repeat(" ", space-space/2) + m.T.Purple.Render(cache)
	lines = append(lines, ansi.Truncate(tokens, inner.Width, "…"))
	quota := strings.TrimPrefix(clean(p.ModelQuota), "quota ")
	if quota == "" {
		quota = "no disponible"
	}
	for _, window := range strings.Split(quota, " · ") {
		lines = append(lines, inner.mainQuotaRow(window))
	}
	return expandLines([]string{m.cardWith(m.T.CardModel, m.T.TitleModel, "◆ Main", lines)})
}

func (m Model) miniSessionLines(s sources.Session) []string {
	return []string{
		m.T.Model.Render(fallback(modelName(s.Model), "sin modelo")),
		m.T.Effort.Render(fallback(s.Thinking, "—")),
		"ctx  " + m.contextValue(s),
		m.tpsLabel(s) + "  " + m.tpsValue(s),
		"tok  " + m.tokensValue(s),
		"caché " + m.T.Purple.Render(fmtTokens(s.CacheRead+s.CacheWrite)),
	}
}

func (m Model) kvSessionLines(s sources.Session, compact bool) []string {
	model := clean(fallback(s.Model, "sin modelo"))
	if compact {
		model = modelName(s.Model)
	}
	modelVal := m.T.Model.Render(model)
	if s.Provider != "" && !compact {
		modelVal += " " + m.T.Dim.Render("("+clean(s.Provider)+")")
	}
	return []string{
		m.kv("modelo", modelVal),
		m.kv("esfuerzo", m.T.Effort.Render(fallback(s.Thinking, "—"))),
		m.kv("contexto", m.contextValue(s)),
		m.kv(m.tpsLabel(s), m.tpsValue(s)),
		m.kv("tok", m.tokensValue(s)),
		m.kv("caché", m.T.Purple.Render(fmtTokens(s.CacheRead+s.CacheWrite))),
	}
}

func (m Model) contextValue(s sources.Session) string {
	if s.ContextUnknown {
		return m.T.Dim.Render("? / " + fmtTokens(s.Limit) + " ?%")
	}
	if s.Limit <= 0 {
		return m.T.Cyan.Render(fmtTokens(s.Context)) + m.T.Dim.Render(" tok")
	}
	pct := float64(s.Context) / float64(s.Limit)
	if s.ContextPercent != nil {
		pct = *s.ContextPercent / 100
	}
	style := m.T.OK
	if pct >= 0.85 {
		style = m.T.Err
	} else if pct >= 0.6 {
		style = m.T.Warn
	}
	bw := m.Width - 26
	if bw > 14 {
		bw = 14
	}
	if bw < 4 {
		bw = 4
	}
	val := m.T.Cyan.Render(fmtTokens(s.Context)) + m.T.Dim.Render("/"+fmtTokens(s.Limit))
	val += " " + m.T.Dim.Render(fmt.Sprintf("%.1f%%", pct*100))
	// Keep both context counts visible in narrow panels; the bar is optional.
	if m.Width >= 46 {
		val = style.Render(bar(pct, bw)) + " " + val
	}
	return val
}

func (m Model) tpsLabel(s sources.Session) string {
	if s.TPSSource == "pi" {
		return "tps Pi"
	}
	if s.TPSSource == "response" {
		return "tps resp"
	}
	return "tps"
}

func (m Model) tpsValue(s sources.Session) string {
	if s.TPS <= 0 {
		return m.T.Dim.Render("—")
	}
	style := m.T.OK
	if s.TPS < 3 {
		style = m.T.Err
	} else if s.TPS < 10 {
		style = m.T.Warn
	}
	val := style.Render(fmtTPS(s.TPS))
	if s.AvgTPS > 0 && m.Width >= 52 {
		val += m.T.Dim.Render(" avg " + fmtTPS(s.AvgTPS))
	}
	if s.LastDuration > 0 && m.Width >= 60 {
		val += m.T.Dim.Render(" " + fmtDuration(s.LastDuration))
	}
	return val
}

func (m Model) tokensValue(s sources.Session) string {
	val := m.T.Cyan.Render("in "+fmtTokens(s.Input)) + " " + m.T.OK.Render("out "+fmtTokens(s.Output))
	if s.Reasoning > 0 && m.Width >= 46 {
		val += m.T.Dim.Render(" · r ") + m.T.Pink.Render(fmtTokens(s.Reasoning))
	}
	return val
}

func (m Model) metaValue(s sources.Session) string {
	turns := m.T.Dim.Render(fmt.Sprintf("%dt", s.Turns))
	tools := m.T.Accent.Render(fmt.Sprintf("%dtools", s.ToolCalls))
	if m.Width < 34 {
		return turns + m.T.Dim.Render(" · ") + tools
	}
	return turns + m.T.Dim.Render(" · ") + tools + m.T.Dim.Render(" · ") + m.T.Warn.Render(fmtCost(s.Cost))
}

func (m Model) quoteLines(s string) []string {
	w := m.Width - 10
	if w < 8 {
		w = 8
	}
	maxLines := 3
	if m.Width < 40 {
		maxLines = 2
	}
	lines := wrapText(s, w, maxLines)
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		prefix := m.T.Dim.Render("  ")
		if i == 0 {
			prefix = m.T.Pink.Render("› ")
		}
		out = append(out, prefix+line)
	}
	return out
}

func (m Model) gitLines() []string {
	g := m.State.Git
	if g.Error != "" {
		return []string{m.T.Dim.Render("sin repositorio git")}
	}

	head := m.T.Pill.Render(" " + fallback(g.Branch, "—") + " ")
	if g.Dirty > 0 {
		head += "  " + m.T.Warn.Render(fmt.Sprintf("%d cambios", g.Dirty))
	} else {
		head += "  " + m.T.OK.Render("limpio")
	}
	if g.Ahead > 0 || g.Behind > 0 {
		head += "  " + m.T.Dim.Render(fmt.Sprintf("↑%d ↓%d", g.Ahead, g.Behind))
	}

	lines := []string{head}
	if len(g.Files) == 0 {
		lines = append(lines, m.T.Dim.Render("sin archivos modificados"))
		return lines
	}

	fileW := m.Width - 6
	if fileW < 6 {
		fileW = 6
	}
	maxFiles := 6
	if m.Width < 46 {
		maxFiles = 3
	}
	shown := g.Files
	if len(shown) > maxFiles {
		shown = shown[:maxFiles]
	}
	for _, f := range shown {
		lines = append(lines, m.T.Accent.Render("· ")+m.T.Dim.Render(ansi.Truncate(clean(f), fileW, "…")))
	}
	if g.Dirty > len(shown) {
		lines = append(lines, m.T.Purple.Render(fmt.Sprintf("+%d más", g.Dirty-len(shown))))
	}
	return lines
}

func (m Model) subagentsBody() []string {
	inner := m
	inner.Width = max(1, m.Width-4)
	return expandLines([]string{m.card("◆ Subagentes", inner.subagentsContent())})
}
func (m Model) subagentsContent() []string {
	out := []string{m.section("Ejecuciones")}
	out = append(out, m.taskSummary()...)
	tasks := m.visibleTasks()
	if len(tasks) == 0 {
		return append(out, m.notice("Sin ejecuciones", "Aquí aparecerán los subagentes de este ámbito.", false)...)
	}
	for i, task := range tasks {
		out = append(out, m.taskBlock(task, i == m.Sel)...)
	}
	return out
}

func (m Model) taskRow(t sources.Task, selected, compact bool) string {
	activity := trunc(fallback(t.Activity, t.Status), 40)
	if compact {
		aw := m.Width - 12
		if aw > 14 {
			aw = 14
		}
		if aw < 6 {
			aw = 6
		}
		if selected {
			raw := fmt.Sprintf("▌ %-*s %s", aw, trunc(t.Agent, aw), trunc(activity, m.Width-aw-4))
			return m.T.Selected.WithWidth(m.Width).Render(ansi.Truncate(raw, m.Width, "…"))
		}
		line := m.statusMarker(t.Status) + " " +
			m.T.Accent.Render(pad(trunc(t.Agent, aw), aw)) + " " +
			m.T.Dim.Render(trunc(activity, m.Width-aw-4))
		return ansi.Truncate(line, m.Width, "…")
	}

	agentW, modelW := m.columns()
	if selected {
		raw := fmt.Sprintf("▌ %-*s %-*s %8s  %s",
			agentW, trunc(t.Agent, agentW),
			modelW, trunc(modelName(t.Model), modelW),
			fmtTokens(t.Input+t.Output),
			activity)
		return m.T.Selected.WithWidth(m.Width).Render(ansi.Truncate(raw, m.Width, "…"))
	}

	line := m.statusMarker(t.Status) + " " +
		m.T.Accent.Render(pad(trunc(t.Agent, agentW), agentW)) + " " +
		m.T.Cyan.Render(pad(trunc(modelName(t.Model), modelW), modelW)) + " " +
		m.T.OK.Render(padLeft(fmtTokens(t.Input+t.Output), 8)) + "  " +
		m.T.Dim.Render(activity)
	return ansi.Truncate(line, m.Width, "…")
}

func (m Model) statusMarker(status string) string {
	switch status {
	case "running":
		return m.T.OK.Render("●")
	case "completed":
		return m.T.Blue.Render("✓")
	case "failed":
		return m.T.Err.Render("✗")
	default:
		return m.T.Warn.Render("·")
	}
}

func (m Model) columns() (agent, model int) {
	agent, model = 15, 18
	spare := m.Width - (2 + agent + 1 + model + 1 + 8 + 2)
	for spare < 8 && model > 10 {
		model--
		spare++
	}
	for spare < 8 && agent > 9 {
		agent--
		spare++
	}
	return agent, model
}

func fallback(s, def string) string {
	s = clean(s)
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func clean(s string) string {
	s = ansi.Strip(s)
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return ' '
		case r < 0x20 || r == 0x7f:
			return -1
		default:
			return r
		}
	}, s)
}

func trunc(s string, n int) string {
	r := []rune(clean(s))
	if len(r) <= n {
		return string(r)
	}
	if n <= 1 {
		return string(r[:n])
	}
	return string(r[:n-1]) + "…"
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(clean(s))
}

func modelName(s string) string {
	if i := strings.LastIndex(s, "/"); i >= 0 && i+1 < len(s) {
		return clean(s[i+1:])
	}
	return fallback(s, "—")
}

func shortID(path string) string {
	if path == "" {
		return "—"
	}
	base := strings.TrimSuffix(filepath.Base(clean(path)), ".jsonl")
	r := []rune(base)
	if len(r) > 8 {
		return "…" + string(r[len(r)-8:])
	}
	return base
}

func fmtTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 10_000:
		return fmt.Sprintf("%.0fk", float64(n)/1_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	default:
		return strconv.FormatInt(n, 10)
	}
}

func fmtTPS(tps float64) string {
	if tps <= 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f t/s", tps)
}

func fmtDuration(ms int64) string {
	if ms >= 1000 {
		return fmt.Sprintf("%.1f s", float64(ms)/1000)
	}
	return fmt.Sprintf("%d ms", ms)
}

func fmtCost(f float64) string {
	if f <= 0 {
		return "$0.0000"
	}
	return fmt.Sprintf("$%.4f", f)
}

func bar(pct float64, width int) string {
	if width < 4 {
		width = 4
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 1 {
		pct = 1
	}
	filled := int(pct * float64(width))
	if filled == 0 && pct > 0 {
		filled = 1
	}
	var b strings.Builder
	for i := 0; i < width; i++ {
		if i < filled {
			b.WriteString("█")
		} else {
			b.WriteString("░")
		}
	}
	return b.String()
}

func wrapText(s string, width, maxLines int) []string {
	words := strings.Fields(clean(s))
	if len(words) == 0 || width <= 0 {
		return nil
	}
	lines := make([]string, 0, maxLines)
	var cur string
	for _, word := range words {
		candidate := word
		if cur != "" {
			candidate = cur + " " + word
		}
		if displayWidth(candidate) <= width {
			cur = candidate
			continue
		}
		if cur != "" {
			lines = append(lines, cur)
			if len(lines) == maxLines {
				return lines
			}
		}
		cur = word
	}
	if cur != "" && len(lines) < maxLines {
		lines = append(lines, cur)
	}
	if len(lines) == maxLines {
		lines[maxLines-1] = ansi.Truncate(lines[maxLines-1], width, "…")
	}
	return lines
}

func pad(s string, width int) string {
	if d := width - displayWidth(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

func padLeft(s string, width int) string {
	if d := width - displayWidth(s); d > 0 {
		return strings.Repeat(" ", d) + s
	}
	return s
}

func clipLines(lines []string, width int) string {
	return strings.Join(clipLineSlice(lines, width), "\n")
}

func clipLineSlice(lines []string, width int) []string {
	if width < 1 {
		width = 1
	}
	out := make([]string, 0, len(lines))
	for _, block := range lines {
		for _, line := range strings.Split(block, "\n") {
			out = append(out, ansi.Truncate(line, width, "…"))
		}
	}
	return out
}

func expandLines(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, block := range lines {
		out = append(out, strings.Split(block, "\n")...)
	}
	return out
}

// RenderOnce renders the HUD as plain text, for --once and tests.
func RenderOnce(st sources.State, width int) string {
	return RenderOnceWith(st, width, Theme{})
}

// RenderOnceWith renders a one-shot snapshot with the given theme.
func RenderOnceWith(st sources.State, width int, theme Theme) string {
	// Interactive bridges can contain account data; one-shot output stays public.
	st.Panels = sources.Panels{}
	m := Model{State: st, Width: width, Height: 1000, T: theme}
	lines := m.fixedLines()
	lines = append(lines, m.sessionBody()...)
	lines = append(lines, "", "== Subagentes ==")
	m.SubTab = 1
	lines = append(lines, m.subagentsBody()...)
	return clipLines(lines, width)
}
