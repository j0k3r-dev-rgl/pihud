package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"time"
)

type pane struct {
	PaneID       string `json:"pane_id"`
	Cwd          string `json:"cwd"`
	WorkspaceID  string `json:"workspace_id"`
	TabID        string `json:"tab_id"`
	Agent        string `json:"agent"`
	AgentStatus  string `json:"agent_status"`
	AgentSession struct {
		Value string `json:"value"`
	} `json:"agent_session"`
}

func loadPane(paneID string) (pane, error) {
	if paneID == "" {
		return pane{}, fmt.Errorf("no pane id")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, "herdr", "pane", "get", paneID).Output()
	if err != nil {
		return pane{}, fmt.Errorf("herdr pane get: %w", err)
	}

	var resp struct {
		Result struct {
			Pane pane `json:"pane"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &resp); err != nil {
		return pane{}, fmt.Errorf("herdr pane get: %w", err)
	}
	if resp.Result.Pane.PaneID == "" {
		return pane{}, fmt.Errorf("pane %s not found", paneID)
	}
	return resp.Result.Pane, nil
}

// findPiInTab is the fallback when the bound pane has no agent session yet:
// look for a Pi agent in the same tab, then in the same workspace.
func findPiInTab(workspaceID, tabID string) (pane, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, "herdr", "api", "snapshot").Output()
	if err != nil {
		return pane{}, false
	}
	var resp struct {
		Result struct {
			Snapshot struct {
				Agents []pane `json:"agents"`
			} `json:"snapshot"`
		} `json:"result"`
	}
	if json.Unmarshal(out, &resp) != nil {
		return pane{}, false
	}

	var inWorkspace *pane
	for i := range resp.Result.Snapshot.Agents {
		a := &resp.Result.Snapshot.Agents[i]
		if a.Agent != "pi" || a.AgentSession.Value == "" {
			continue
		}
		if tabID != "" && a.TabID == tabID {
			return *a, true
		}
		if workspaceID != "" && a.WorkspaceID == workspaceID && inWorkspace == nil {
			inWorkspace = a
		}
	}
	if inWorkspace != nil {
		return *inWorkspace, true
	}
	return pane{}, false
}
