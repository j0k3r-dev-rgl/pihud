// Package sources gathers read-only state about the Pi session bound to a
// herdr pane, the git repository, and the subagent history database.
package sources

import "time"

type State struct {
	PaneID        string    `json:"pane_id"`
	Cwd           string    `json:"cwd"`
	Repo          string    `json:"repo"`
	Agent         string    `json:"agent"`
	AgentStatus   string    `json:"agent_status"`
	SessionPath   string    `json:"session_path"`
	SessionID     string    `json:"session_id"`
	Panels        Panels    `json:"-"`
	Session       Session   `json:"session"`
	Live          LiveEvent `json:"live"`
	Git           Git       `json:"git"`
	Tasks         []Task    `json:"tasks"`
	Counts        Counts    `json:"counts"`
	SessionTasks  []Task    `json:"session_tasks"`
	SessionCounts Counts    `json:"session_counts"`
	Error         string    `json:"error,omitempty"`
	Updated       time.Time `json:"updated"`
}

// Panels are human-only and deliberately excluded from JSON snapshots.
type QuotaPool struct {
	Group   string   `json:"group"`
	Window  string   `json:"window"`
	Title   string   `json:"title"`
	Value   string   `json:"value"`
	Reset   string   `json:"reset"`
	Note    string   `json:"note"`
	Percent *float64 `json:"percent"`
}
type QuotaAccount struct {
	ID              string      `json:"id"`
	Provider        string      `json:"provider"`
	Name            string      `json:"name"`
	Plan            string      `json:"plan"`
	FiveHourPercent *float64    `json:"fiveHourPercent"`
	FiveHourCount   int         `json:"fiveHourCount"`
	Summary         string      `json:"summary"`
	Error           string      `json:"error"`
	Pools           []QuotaPool `json:"pools"`
}
type TodoStep struct {
	Text   string `json:"text"`
	Status string `json:"status"`
}
type Todo struct {
	Title string     `json:"title"`
	Steps []TodoStep `json:"steps"`
}
type Panel struct {
	Todo       *Todo          `json:"todo,omitempty"`
	Dir        string         `json:"dir"`
	Repo       string         `json:"repo"`
	Branch     string         `json:"branch"`
	ModelQuota string         `json:"modelQuota"`
	Accounts   []QuotaAccount `json:"accounts"`
	Header     []string       `json:"header"`
	Lines      []string       `json:"lines"`
	UpdatedAt  string         `json:"updatedAt"`
	Error      string         `json:"error"`
}
type Panels struct {
	Main  Panel `json:"main"`
	Quota Panel `json:"quota"`
	Mem   Panel `json:"mem"`
	Sup   Panel `json:"sup"`
	Todo  Panel `json:"todo"`
}

type Session struct {
	Model          string    `json:"model"`
	Provider       string    `json:"provider"`
	Thinking       string    `json:"thinking"`
	Context        int64     `json:"context_tokens"`
	ContextUnknown bool      `json:"context_unknown,omitempty"`
	ContextPercent *float64  `json:"context_percent,omitempty"`
	TPSSource      string    `json:"tps_source,omitempty"`
	Limit          int64     `json:"context_limit"`
	Input          int64     `json:"input_tokens"`
	Output         int64     `json:"output_tokens"`
	Reasoning      int64     `json:"reasoning_tokens"`
	TPS            float64   `json:"tps"`
	AvgTPS         float64   `json:"avg_tps"`
	LastDuration   int64     `json:"last_duration_ms"`
	CacheRead      int64     `json:"cache_read_tokens"`
	CacheWrite     int64     `json:"cache_write_tokens"`
	Cost           float64   `json:"cost_usd"`
	ToolCalls      int       `json:"tool_calls"`
	Turns          int       `json:"turns"`
	LastText       string    `json:"last_text"`
	LastActivity   time.Time `json:"last_activity"`
}

type Git struct {
	Branch string   `json:"branch"`
	Dirty  int      `json:"dirty"`
	Ahead  int      `json:"ahead"`
	Behind int      `json:"behind"`
	Files  []string `json:"files"`
	Error  string   `json:"error,omitempty"`
}

type Task struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Agent    string  `json:"agent"`
	Status   string  `json:"status"`
	Activity string  `json:"activity"`
	Preview  string  `json:"preview"`
	Model    string  `json:"model"`
	Effort   string  `json:"effort"`
	Task     string  `json:"task"`
	Input    int64   `json:"input_tokens"`
	Output   int64   `json:"output_tokens"`
	Context  int64   `json:"context_tokens"`
	Cost     float64 `json:"cost_usd"`
	Started  string  `json:"started_at"`
	Ended    string  `json:"ended_at"`
}

type Counts struct {
	Running   int `json:"running"`
	Completed int `json:"completed"`
	Failed    int `json:"failed"`
	Other     int `json:"other"`
}
