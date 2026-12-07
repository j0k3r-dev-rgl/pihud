package sources

import (
	"path/filepath"
	"time"
)

// ApplyLive updates only Pi metrics; git and task queries stay on their own clock.
func ApplyLive(st *State, live LiveEvent) {
	st.Live = live
	if st.SessionID != live.SessionID || (live.Cwd != "" && st.Cwd != live.Cwd) {
		st.Panels = Panels{}
		st.SessionTasks = nil
		st.SessionCounts = Counts{}
	}
	st.SessionID = live.SessionID
	if live.Panels != nil {
		st.Panels = *live.Panels
	}
	if live.SessionPath != nil {
		if st.SessionPath != *live.SessionPath {
			st.Session = Session{}
		}
		st.SessionPath = *live.SessionPath
		st.Agent, st.AgentStatus = "pi", live.State
		if live.Cwd != "" {
			st.Cwd = live.Cwd
			st.Repo = filepath.Base(live.Cwd)
		}
		if live.Model != "" {
			st.Session.Model = live.Model
		}
		if live.Provider != "" {
			st.Session.Provider = live.Provider
		}
		if live.Thinking != "" {
			st.Session.Thinking = live.Thinking
		}
		if live.Context != nil {
			st.Session.Context = *live.Context
		}
		if live.Limit != nil {
			st.Session.Limit = *live.Limit
		}
		st.Session.ContextUnknown = live.ContextKnown != nil && !*live.ContextKnown
		st.Session.ContextPercent = live.Percent
		if st.Session.ContextUnknown {
			st.Session.Context = 0
		}
		if live.Input != nil {
			st.Session.Input = *live.Input
		}
		if live.Output != nil {
			st.Session.Output = *live.Output
		}
		if live.CacheRead != nil {
			st.Session.CacheRead = *live.CacheRead
		}
		if live.CacheWrite != nil {
			st.Session.CacheWrite = *live.CacheWrite
		}
		if live.Reasoning != nil {
			st.Session.Reasoning = *live.Reasoning
		}
		if live.Cost != nil {
			st.Session.Cost = *live.Cost
		}
		if live.Turns != nil {
			st.Session.Turns = *live.Turns
		}
		if live.ToolCalls != nil {
			st.Session.ToolCalls = *live.ToolCalls
		}
	}
	if live.TPSSource == "pi" {
		st.Session.TPSSource, st.Session.TPS, st.Session.AvgTPS, st.Session.LastDuration = "pi", 0, 0, 0
		if live.TPS != nil {
			st.Session.TPS = *live.TPS
		}
	}
	if at, err := time.Parse(time.RFC3339Nano, live.At); err == nil {
		st.Updated = at
	}
}
