package sources

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
)

// LiveEvent is the last Pi event pushed by the extension. It is a small
// sidecar file so the HUD can react without spawning herdr on every update.
type LiveEvent struct {
	Seq    int64  `json:"seq"`
	At     string `json:"at"`
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
	State  string `json:"state"` // working | waiting | idle
	// A present empty path explicitly identifies an ephemeral/new session.
	SessionPath  *string  `json:"sessionPath"`
	SessionID    string   `json:"sessionId"`
	Panels       *Panels  `json:"-"`
	Cwd          string   `json:"cwd"`
	Model        string   `json:"model"`
	Provider     string   `json:"provider"`
	Thinking     string   `json:"thinking"`
	Context      *int64   `json:"context"`
	Limit        *int64   `json:"limit"`
	ContextKnown *bool    `json:"contextKnown"`
	Percent      *float64 `json:"percent"`
	Input        *int64   `json:"input"`
	Output       *int64   `json:"output"`
	CacheRead    *int64   `json:"cacheRead"`
	CacheWrite   *int64   `json:"cacheWrite"`
	Reasoning    *int64   `json:"reasoning"`
	Cost         *float64 `json:"cost"`
	Turns        *int     `json:"turns"`
	ToolCalls    *int     `json:"toolCalls"`
	TPS          *float64 `json:"tps"`
	TPSSource    string   `json:"tpsSource"`
}

func liveDir() string {
	if dir, err := os.UserCacheDir(); err == nil {
		return filepath.Join(dir, "j0k3r-pihud")
	}
	return filepath.Join(os.TempDir(), "j0k3r-pihud")
}

// livePath mirrors the extension state key: sha256(socket + NUL + pane).
func livePath(paneID string) string {
	sum := sha256.Sum256([]byte(os.Getenv("HERDR_SOCKET_PATH") + "\x00" + paneID))
	return filepath.Join(liveDir(), hex.EncodeToString(sum[:])+".live.json")
}

// ReadLive returns the last event pushed by the Pi extension, if any.
func ReadLive(paneID string) LiveEvent {
	if paneID == "" {
		return LiveEvent{}
	}
	data, err := os.ReadFile(livePath(paneID))
	if err != nil {
		return LiveEvent{}
	}
	var payload struct {
		LiveEvent
		Panels *Panels `json:"panels"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return LiveEvent{}
	}
	payload.LiveEvent.Panels = payload.Panels
	return payload.LiveEvent
}
