package ui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"pihud/internal/sources"
)

var mainQuotaPattern = regexp.MustCompile(`^(.*?)\s+[━─]+\s+(\d+)%\s*(?:↻\s*(.*))?$`)
var quotaDurationPattern = regexp.MustCompile(`^(?:(\d+)d\s*)?(?:(\d+)h\s*)?(?:(\d+)m)?$`)

func quotaBar(percent float64, width int) string {
	filled := int(max(0, min(100, percent))*float64(width)/100 + 0.5)
	return strings.Repeat("━", filled) + strings.Repeat("─", width-filled)
}

func compactQuotaDuration(text string) string {
	match := quotaDurationPattern.FindStringSubmatch(strings.TrimSpace(text))
	if match == nil {
		return clean(text)
	}
	days, _ := strconv.Atoi(match[1])
	hours, _ := strconv.Atoi(match[2])
	minutes, _ := strconv.Atoi(match[3])
	if days > 0 {
		return fmt.Sprintf("%dd%02dh", days, hours)
	}
	return fmt.Sprintf("%02d:%02d", hours, minutes)
}

func (m Model) mainQuotaRow(text string) string {
	match := mainQuotaPattern.FindStringSubmatch(strings.TrimSpace(text))
	if match == nil {
		return m.T.Dim.Render(ansi.Truncate(clean(text), m.Width, "…"))
	}
	percent, _ := strconv.ParseFloat(match[2], 64)
	tail := match[2] + "%"
	if match[3] != "" {
		tail += " " + compactQuotaDuration(match[3])
	}
	label := clean(match[1])
	width := max(1, m.Width-displayWidth(label)-displayWidth(tail)-2)
	style := m.T.OK
	if percent < 20 {
		style = m.T.Err
	} else if percent < 50 {
		style = m.T.Warn
	}
	return ansi.Truncate(m.T.Dim.Render(label+" ")+style.Render(quotaBar(percent, width)+" "+tail), m.Width, "…")
}

// Values and units outrank the decorative bar. Reflow instead of clipping them.
func (m Model) quotaMeterRows(pool sources.QuotaPool, inset int) []string {
	width := max(1, m.Width-inset)
	label, value, reset := clean(pool.Title), clean(pool.Value), clean(pool.Reset)
	tail := value
	if reset != "" {
		tail += " " + reset
	}
	style := m.T.Cyan
	if pool.Percent != nil {
		style = m.T.OK
		if *pool.Percent < 20 {
			style = m.T.Err
		} else if *pool.Percent < 50 {
			style = m.T.Warn
		}
		barWidth := width - displayWidth(label) - displayWidth(tail) - 2
		if barWidth >= 3 {
			return []string{strings.Repeat(" ", inset) + m.T.Dim.Render(label+" ") + style.Render(quotaBar(*pool.Percent, barWidth)+" "+tail)}
		}
	}
	if pool.Percent == nil && displayWidth(label)+1+displayWidth(tail) <= width {
		gap := width - displayWidth(label) - displayWidth(tail)
		return []string{strings.Repeat(" ", inset) + m.T.Dim.Render(label+strings.Repeat(" ", gap)) + style.Render(tail)}
	}
	out := []string{}
	if displayWidth(label)+1+displayWidth(value) <= width {
		gap := width - displayWidth(label) - displayWidth(value)
		out = append(out, strings.Repeat(" ", inset)+m.T.Dim.Render(label+strings.Repeat(" ", gap))+style.Render(value))
	} else {
		out = append(out, m.wrapped(m.T.Dim, label, inset)...)
		out = append(out, m.wrapped(style, value, inset)...)
	}
	if reset == "" && pool.Percent != nil {
		out = append(out, strings.Repeat(" ", inset)+style.Render(quotaBar(*pool.Percent, width)))
	}
	if reset != "" {
		if pool.Percent != nil && width-displayWidth(reset)-1 >= 3 {
			out = append(out, strings.Repeat(" ", inset)+style.Render(quotaBar(*pool.Percent, width-displayWidth(reset)-1)+" "+reset))
		} else {
			out = append(out, m.wrapped(m.T.Dim, reset, inset)...)
		}
	}
	return out
}

type quotaHit struct {
	ID  string
	Row int
}

func (m Model) quotaBody(p sources.Panel) []string {
	inner := m
	inner.Width = max(1, m.Width-4)
	rows, _ := inner.quotaRows(p)
	return expandLines([]string{m.card("◆ Cuotas", rows)})
}
func (m Model) quotaRows(p sources.Panel) ([]string, []quotaHit) {
	out := []string{}
	hits := []quotaHit{}
	if p.Error != "" {
		out = append(out, m.T.Warn.Render(ansi.Truncate("! "+clean(p.Error), m.Width, "…")))
	}
	if len(p.Accounts) == 0 {
		out = append(out, m.T.Dim.Render(ansi.Truncate("Esperando cuotas…", m.Width, "…")))
		return out, hits
	}
	provider := ""
	for _, account := range p.Accounts {
		if account.Provider != provider {
			provider = account.Provider
			out = append(out, m.T.CardTitle.Render(ansi.Truncate(providerTitle(strings.ToUpper(clean(provider))), m.Width, "…")))
		}
		expanded := m.ExpandedQuota == account.ID
		marker := "›"
		if expanded {
			marker = "⌄"
		}
		value := "5h —"
		style := m.T.Dim
		if account.FiveHourPercent != nil {
			value = fmt.Sprintf("5h %s %.0f%%", quotaBar(*account.FiveHourPercent, 4), *account.FiveHourPercent)
			for _, pool := range account.Pools {
				if pool.Percent != nil && *pool.Percent == *account.FiveHourPercent && strings.HasPrefix(pool.Window, "5") && pool.Reset != "" {
					value += " " + clean(pool.Reset)
					break
				}
			}
			style = m.T.OK
			if *account.FiveHourPercent < 20 {
				style = m.T.Err
			} else if *account.FiveHourPercent < 50 {
				style = m.T.Warn
			}
		} else if account.Summary != "" {
			value = clean(account.Summary)
			style = m.T.Cyan
		}
		if account.Error != "" {
			value = "! sin datos"
			style = m.T.Warn
		}
		if expanded {
			value = ""
		}
		nameWidth := max(1, m.Width-displayWidth(value)-3)
		label := marker + " " + ansi.Truncate(clean(account.Name), nameWidth, "…")
		gap := max(1, m.Width-displayWidth(label)-displayWidth(value))
		hits = append(hits, quotaHit{ID: account.ID, Row: len(out)})
		if expanded {
			out = append(out, m.wrapped(m.T.Model, marker+" "+clean(account.Name), 0)...)
		} else {
			out = append(out, m.T.Model.Render(label)+strings.Repeat(" ", gap)+style.Render(value))
		}
		if !expanded {
			continue
		}
		// Keep each model family together even when the API interleaves windows.
		groups := []string{}
		for _, pool := range account.Pools {
			seen := false
			for _, group := range groups {
				if group == pool.Group {
					seen = true
					break
				}
			}
			if !seen {
				groups = append(groups, pool.Group)
			}
		}
		for _, group := range groups {
			if group != "" {
				out = append(out, m.wrapped(m.T.CardTitle, group, 2)...)
			}
			for _, pool := range account.Pools {
				if pool.Group != group {
					continue
				}
				out = append(out, m.quotaMeterRows(pool, 2)...)
			}
		}
	}
	return out, hits
}
