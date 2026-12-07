package ui

import (
	"fmt"
	"pihud/internal/sources"

	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func TestQuotaClickUsesRenderedWidthAndScroll(t *testing.T) {
	for _, width := range []int{20, 31, 38, 80} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m := Model{Width: width, Height: 15, T: DefaultTheme(), Tab: 1, ExpandedQuota: "one", State: sources.State{Panels: sources.Panels{Quota: sources.Panel{Accounts: []sources.QuotaAccount{
				{ID: "one", Provider: "openai", Name: "first", Plan: "plan that wraps differently near card boundaries", Pools: []sources.QuotaPool{{Title: "weekly", Value: strings.Repeat("detail ", 8)}}},
				{ID: "two", Provider: "openai", Name: "second", Plan: "pro"},
			}}}}}
			body := m.quotaBody(m.State.Panels.Quota)
			row := -1
			for i, line := range body {
				if strings.Contains(ansi.Strip(line), "second") {
					row = i
				}
			}
			if row < 0 {
				t.Fatal("second account missing")
			}
			m.Offsets[1] = max(0, row-3)
			m.onClick(4, len(m.fixedLines())+row-m.Offsets[1])
			if m.ExpandedQuota != "two" {
				t.Fatalf("click missed at width %d: %q", width, m.ExpandedQuota)
			}
		})
	}
}

func TestQuotaGroupsKeepValuesReadableAtHUDWidth(t *testing.T) {
	pct := 76.0
	for _, width := range []int{28, 32, 38, 70} {
		m := Model{Width: width, T: DefaultTheme(), ExpandedQuota: "one"}
		p := sources.Panel{Accounts: []sources.QuotaAccount{{ID: "one", Provider: "antigravity", Name: "j0k3r.dev.really.long@example.com", FiveHourPercent: &pct, Pools: []sources.QuotaPool{
			{Group: "Gemini Models", Title: "5h", Window: "5h", Value: "76%", Percent: &pct, Reset: "02:07"},
			{Group: "Gemini Models", Title: "7d", Window: "7d", Value: "90%", Percent: &pct, Reset: "6d17h"},
			{Group: "Claude / GPT Models", Title: "5h", Window: "5h", Value: "100%", Percent: &pct, Reset: "05:01"},
		}}}}
		rows, _ := m.quotaRows(p)
		text := ansi.Strip(strings.Join(rows, "\n"))
		for _, want := range []string{"Gemini Models", "Claude / GPT Models", "76%", "90%", "100%", "02:07", "6d17h", "05:01"} {
			if !strings.Contains(text, want) {
				t.Fatalf("width %d: missing %s: %s", width, want, text)
			}
		}
		if strings.Count(text, "Gemini Models") != 1 {
			t.Fatalf("group repeated: %s", text)
		}
		for _, row := range rows {
			if displayWidth(row) > width {
				t.Fatalf("overflow: %s", row)
			}
		}
	}
}

func TestQuotaTokenMetersNeverClipQuantities(t *testing.T) {
	pct := 92.4
	for _, width := range []int{20, 28, 32, 38} {
		m := Model{Width: width, T: DefaultTheme(), ExpandedQuota: "relay"}
		p := sources.Panel{Accounts: []sources.QuotaAccount{{ID: "relay", Provider: "deeprelay", Name: "deeprelay", Summary: "in 189.99M/2.50B", Pools: []sources.QuotaPool{
			{Group: "Mensual · tok", Title: "in", Value: "189.99M/2.50B", Percent: &pct, Reset: "29d10h"},
			{Group: "Mensual · tok", Title: "out", Value: "2.20M/250.00M", Percent: &pct, Reset: "29d10h"},
		}}}}
		rows, _ := m.quotaRows(p)
		text := ansi.Strip(strings.Join(rows, "\n"))
		for _, want := range []string{"189.99M/2.50B", "2.20M/250.00M", "29d10h"} {
			if !strings.Contains(text, want) {
				t.Fatalf("width %d clipped %s: %s", width, want, text)
			}
		}
		for _, row := range rows {
			if displayWidth(row) > width {
				t.Fatalf("overflow: %s", row)
			}
		}
	}
}

func TestQuotaDetailsAreOneRowPerMeterWithoutBoilerplate(t *testing.T) {
	pct := 60.0
	m := Model{Width: 38, ExpandedQuota: "relay", State: sources.State{}}
	p := sources.Panel{UpdatedAt: "2026-11-16T12:00:00Z", Accounts: []sources.QuotaAccount{{ID: "relay", Provider: "deeprelay", Name: "relay", Plan: "pro", Summary: "in 4M/10M", Pools: []sources.QuotaPool{
		{Title: "in mes", Value: "4M/10M tok", Percent: &pct, Reset: "1d14h"},
		{Title: "out sem", Value: "200K/1M tok", Percent: &pct},
	}}}}
	rows, _ := m.quotaRows(p)
	if len(rows) != 4 {
		t.Fatalf("provider, account, two meters expected: %v", rows)
	}
	text := ansi.Strip(strings.Join(rows, "\n"))
	for _, unwanted := range []string{"reset", "plan", "30 s", "detalle", "mín", "ventana"} {
		if strings.Contains(text, unwanted) {
			t.Fatalf("boilerplate %q survived: %s", unwanted, text)
		}
	}
	if !strings.Contains(rows[2], "in mes") || !strings.Contains(rows[2], "4M/10M tok 1d14h") || !strings.Contains(rows[2], "━") {
		t.Fatalf("token usage and time must share row: %v", rows)
	}
}

func TestQuotaCollapsedRowsAndClickExpansion(t *testing.T) {
	pct := 73.0
	accounts := []sources.QuotaAccount{
		{ID: "one", Name: "first@example.com", Provider: "openai", Plan: "pro", FiveHourPercent: &pct, FiveHourCount: 1, Pools: []sources.QuotaPool{{Title: "weekly", Value: "20% libre"}}},
		{ID: "two", Name: "second@example.com", Provider: "openai", Plan: "pro", FiveHourPercent: &pct, FiveHourCount: 1, Pools: []sources.QuotaPool{{Title: "weekly", Value: "90% libre"}}},
	}
	m := Model{Width: 38, Height: 30, Tab: 1, State: sources.State{Panels: sources.Panels{Quota: sources.Panel{Accounts: accounts}}}}
	rows, hits := m.quotaRows(m.State.Panels.Quota)
	if len(rows) != 3 || len(hits) != 2 {
		t.Fatalf("collapsed accounts must cost one row each: %v", rows)
	}
	if !strings.Contains(rows[1], "5h ━━━─ 73%") || strings.Contains(strings.Join(rows, ""), "weekly") {
		t.Fatal("collapsed quota must prioritize 5h")
	}
	m.onClick(5, len(m.fixedLines())+cardContentTop+hits[0].Row)
	if m.ExpandedQuota != "one" {
		t.Fatal("first quota did not expand")
	}
	rows, hits = m.quotaRows(m.State.Panels.Quota)
	if !strings.Contains(strings.Join(rows, ""), "weekly") {
		t.Fatal("expanded details missing")
	}
	m.onClick(5, len(m.fixedLines())+cardContentTop+hits[1].Row)
	if m.ExpandedQuota != "two" {
		t.Fatal("opening second must close first")
	}
	_, hits = m.quotaRows(m.State.Panels.Quota)
	m.onClick(5, len(m.fixedLines())+cardContentTop+hits[1].Row)
	if m.ExpandedQuota != "" {
		t.Fatal("second click must collapse")
	}
}
