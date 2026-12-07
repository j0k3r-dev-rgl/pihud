package sources

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Tail follows a Pi session JSONL file reading only appended bytes.
type Tail struct {
	path     string
	offset   int64
	pending  string
	sess     Session
	limitFor string
	sumOut   int64
	sumDur   int64
}

func (t *Tail) Read(path string) Session {
	if path != t.path {
		t.path, t.offset, t.pending, t.sess, t.limitFor, t.sumOut, t.sumDur = path, 0, "", Session{}, "", 0, 0
	}
	if path == "" {
		return t.sess
	}

	f, err := os.Open(path)
	if err != nil {
		return t.sess
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return t.sess
	}
	if st.Size() < t.offset {
		t.offset, t.pending, t.sess, t.limitFor, t.sumOut, t.sumDur = 0, "", Session{}, "", 0, 0
	}
	if _, err := f.Seek(t.offset, io.SeekStart); err != nil {
		return t.sess
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return t.sess
	}
	t.offset += int64(len(data))
	if len(data) > 0 {
		t.pending += string(data)
		if len(t.pending) > 4<<20 {
			t.pending = ""
		}
		for {
			i := strings.IndexByte(t.pending, '\n')
			if i < 0 {
				break
			}
			line := t.pending[:i]
			t.pending = t.pending[i+1:]
			if strings.TrimSpace(line) != "" {
				t.ingest(line)
			}
		}
	}

	if t.sess.Model != "" && t.sess.Model != t.limitFor {
		t.sess.Limit = contextLimit(path, t.sess.Model)
		t.limitFor = t.sess.Model
	}
	if t.sess.LastActivity.IsZero() {
		t.sess.LastActivity = st.ModTime()
	}
	return t.sess
}

type wireUsage struct {
	Input       int64 `json:"input"`
	Output      int64 `json:"output"`
	CacheRead   int64 `json:"cacheRead"`
	CacheWrite  int64 `json:"cacheWrite"`
	Reasoning   int64 `json:"reasoning"`
	TotalTokens int64 `json:"totalTokens"`
	Cost        struct {
		Total float64 `json:"total"`
	} `json:"cost"`
}

type wireMessage struct {
	Role          string     `json:"role"`
	Model         string     `json:"model"`
	Provider      string     `json:"provider"`
	ThinkingLevel string     `json:"thinkingLevel"`
	DurationMs    int64      `json:"durationMs"`
	Usage         *wireUsage `json:"usage"`
	Content       []struct {
		Type string `json:"type"`
		Text string `json:"text"`
		Name string `json:"name"`
	} `json:"content"`
}

type wireLine struct {
	Type          string       `json:"type"`
	Provider      string       `json:"provider"`
	ModelID       string       `json:"modelId"`
	ThinkingLevel string       `json:"thinkingLevel"`
	Timestamp     string       `json:"timestamp"`
	Message       *wireMessage `json:"message"`
}

func (t *Tail) ingest(line string) {
	var w wireLine
	if json.Unmarshal([]byte(line), &w) != nil {
		return
	}

	at := t.sess.LastActivity
	if ts, err := time.Parse(time.RFC3339, w.Timestamp); err == nil {
		at = ts
	}

	switch w.Type {
	case "model_change":
		if w.ModelID != "" {
			t.sess.Model = w.ModelID
		}
		if w.Provider != "" {
			t.sess.Provider = w.Provider
		}
	case "thinking_level_change":
		if w.ThinkingLevel != "" {
			t.sess.Thinking = w.ThinkingLevel
		}
	case "message":
		m := w.Message
		if m == nil {
			return
		}
		if m.Role == "user" {
			t.sess.Turns++
		}
		if m.Role != "assistant" {
			return
		}
		if m.Model != "" {
			t.sess.Model = m.Model
		}
		if m.Provider != "" {
			t.sess.Provider = m.Provider
		}
		if m.ThinkingLevel != "" {
			t.sess.Thinking = m.ThinkingLevel
		}
		if u := m.Usage; u != nil {
			t.sess.Input += u.Input
			t.sess.Output += u.Output
			t.sess.CacheRead += u.CacheRead
			t.sess.CacheWrite += u.CacheWrite
			t.sess.Reasoning += u.Reasoning
			t.sess.Cost += u.Cost.Total
			if u.TotalTokens > 0 {
				t.sess.Context = u.TotalTokens
			}
			if u.Output > 0 && m.DurationMs > 0 {
				t.sess.TPS = float64(u.Output) * 1000 / float64(m.DurationMs)
				t.sess.LastDuration = m.DurationMs
				t.sumOut += u.Output
				t.sumDur += m.DurationMs
				t.sess.AvgTPS = float64(t.sumOut) * 1000 / float64(t.sumDur)
			}
		}
		for _, c := range m.Content {
			switch c.Type {
			case "toolCall":
				t.sess.ToolCalls++
			case "text":
				if text := strings.TrimSpace(c.Text); text != "" {
					t.sess.LastText = truncateRunes(text, 240)
				}
			}
		}
		if !at.IsZero() {
			t.sess.LastActivity = at
		}
	}
}

func contextLimit(sessionPath, model string) int64 {
	i := strings.Index(sessionPath, "/sessions/")
	if i < 0 {
		return 0
	}
	raw, err := os.ReadFile(filepath.Join(sessionPath[:i], "models-store.json"))
	if err != nil {
		return 0
	}
	var store map[string]struct {
		Models []struct {
			ID            string `json:"id"`
			ContextWindow int64  `json:"contextWindow"`
		} `json:"models"`
	}
	if json.Unmarshal(raw, &store) != nil {
		return 0
	}
	for _, provider := range store {
		for _, m := range provider.Models {
			if m.ID == model || strings.HasSuffix(model, "/"+m.ID) {
				return m.ContextWindow
			}
		}
	}
	return 0
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
