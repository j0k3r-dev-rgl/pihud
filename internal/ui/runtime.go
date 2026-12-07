package ui

import (
	"context"
	"io"
	"os"
	"time"

	"pihud/internal/sources"
)

const defaultSubagentCheckInterval = 2 * time.Second

// Size represents terminal viewport dimensions.
type Size struct {
	Width  int
	Height int
}

// RunConfig configures the pure event-driven Go TUI runtime.
type RunConfig struct {
	PaneID        string
	Cwd           string
	Src           *sources.Sources
	In            io.Reader
	Out           io.Writer
	Events        <-chan InputEvent
	LiveUpdates   <-chan sources.LiveEvent
	ResizeCh      <-chan Size
	ForwardKey    func(text string)
	SubagentCheck time.Duration
	NoRawTerm     bool
	TermGuard     *TermGuard
	Theme         *Theme
	InitialSize   Size
	OnRender      func(written int)
}

// Run executes the pure event-driven TUI loop until ctx is canceled, a
// termination signal arrives, stdin closes, or an output write fails.
// Keyboard input never quits the HUD; all non-mouse keys are forwarded verbatim
// to Pi via Herdr's pane.send_text followed by pane.focus in strict FIFO order.
func Run(ctx context.Context, cfg RunConfig) error {
	if ctx == nil {
		ctx = context.Background()
	}
	out := cfg.Out
	if out == nil {
		out = os.Stdout
	}
	in := cfg.In
	if in == nil && cfg.Events == nil {
		in = os.Stdin
	}

	var stopSignals context.CancelFunc
	if !cfg.NoRawTerm {
		ctx, stopSignals = notifyShutdownSignals(ctx)
		defer stopSignals()
	}
	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()

	var guard *TermGuard
	width, height := cfg.InitialSize.Width, cfg.InitialSize.Height
	if !cfg.NoRawTerm {
		guard = cfg.TermGuard
		if guard == nil {
			fd := int(os.Stdin.Fd())
			if f, ok := in.(*os.File); ok {
				fd = int(f.Fd())
			}
			guard = NewTermGuard(fd, out)
		}
		if err := guard.Enter(); err != nil {
			return err
		}
		defer func() { _ = guard.Close() }()
		if w, h, err := guard.Size(); err == nil && w > 0 && h > 0 {
			width, height = w, h
		}
	}
	if width <= 0 {
		width = 70
	}
	if height <= 0 {
		height = 24
	}

	forwardKey := cfg.ForwardKey
	if forwardKey == nil {
		fwd := sources.NewKeyForwarder(cfg.PaneID)
		defer fwd.Close()
		forwardKey = fwd.Send
	}

	m := New(cfg.PaneID, cfg.Cwd, cfg.Src)
	m.Width, m.Height = width, height
	if cfg.Theme != nil {
		m.T = *cfg.Theme
	}
	if cfg.Src != nil {
		m.State = cfg.Src.Refresh(cfg.PaneID, cfg.Cwd)
	}

	renderer := NewRenderer(m.Width, m.Height)
	eventsCh := cfg.Events
	var waitInput func()
	if eventsCh == nil && in != nil {
		eventsCh, waitInput = startInputReader(runCtx, in, escDisambigTimeout)
		defer func() {
			cancelRun()
			if waitInput != nil {
				waitInput()
			}
		}()
	}

	var winchCh <-chan os.Signal
	if cfg.ResizeCh == nil && !cfg.NoRawTerm {
		var stopWinch func()
		winchCh, stopWinch = notifyWinch()
		defer stopWinch()
	}

	var subagentTick <-chan time.Time
	if cfg.SubagentCheck >= 0 {
		interval := cfg.SubagentCheck
		if interval == 0 {
			interval = defaultSubagentCheckInterval
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		subagentTick = ticker.C
	}

	liveCh := cfg.LiveUpdates
	resizeCh := cfg.ResizeCh
	dirty := true

	for {
		if dirty {
			dirty = false
			renderer.Resize(m.Width, m.Height)
			renderer.SetLines(m.renderLines())
			n, err := renderer.Flush(out)
			if cfg.OnRender != nil {
				cfg.OnRender(n)
			}
			if err != nil {
				return err
			}
		}

		select {
		case <-runCtx.Done():
			return nil

		case ev, ok := <-eventsCh:
			if !ok {
				return nil
			}
			if handleInputEvent(&m, ev, forwardKey) {
				dirty = true
			}
		drain:
			for {
				select {
				case ev, ok := <-eventsCh:
					if !ok {
						return nil
					}
					if handleInputEvent(&m, ev, forwardKey) {
						dirty = true
					}
				default:
					break drain
				}
			}

		case live, ok := <-liveCh:
			if !ok {
				liveCh = nil
				continue
			}
			if applyLiveEvent(&m, live, cfg.Src) {
				dirty = true
			}

		case sz, ok := <-resizeCh:
			if !ok {
				resizeCh = nil
				continue
			}
			if sz.Width > 0 && sz.Height > 0 && (sz.Width != m.Width || sz.Height != m.Height) {
				m.Width, m.Height = sz.Width, sz.Height
				dirty = true
			}

		case <-winchCh:
			if guard != nil {
				if w, h, err := guard.Size(); err == nil && w > 0 && h > 0 && (w != m.Width || h != m.Height) {
					m.Width, m.Height = w, h
					dirty = true
				}
			}

		case <-subagentTick:
			if cfg.Src == nil {
				continue
			}
			if cfg.LiveUpdates == nil {
				// Fallback when WatchLive is unavailable (e.g., non-Linux):
				// refresh state, while cell diffing ensures 0 writes if unchanged.
				prev := m.State.Live
				st := cfg.Src.Refresh(cfg.PaneID, cfg.Cwd)
				prevAt, _ := time.Parse(time.RFC3339Nano, prev.At)
				readAt, _ := time.Parse(time.RFC3339Nano, st.Live.At)
				if prevAt.After(readAt) {
					sources.ApplyLive(&st, prev)
				}
				m.State = st
				dirty = true
			} else if cfg.Src.RefreshSubagents(&m.State) {
				dirty = true
			}
		}
	}
}

type uiViewState struct {
	tab                int
	subTab             int
	supTab             int
	sel                int
	offsets            [7]int
	collapsedTodo      bool
	collapsedSubagents bool
	expandedQuota      string
}

func snapshotUIState(m *Model) uiViewState {
	return uiViewState{
		tab:                m.Tab,
		subTab:             m.SubTab,
		supTab:             m.SupTab,
		sel:                m.Sel,
		offsets:            m.Offsets,
		collapsedTodo:      m.CollapsedTodo,
		collapsedSubagents: m.CollapsedSubagents,
		expandedQuota:      m.ExpandedQuota,
	}
}

func handleInputEvent(m *Model, ev InputEvent, forwardKey func(string)) bool {
	switch ev.Kind {
	case EventKey:
		if forwardKey != nil && len(ev.Bytes) > 0 {
			forwardKey(string(ev.Bytes))
		}
		return false
	case EventMouseClick:
		before := snapshotUIState(m)
		m.onClick(ev.X, ev.Y)
		return snapshotUIState(m) != before
	case EventMouseWheel:
		key := m.scrollKey()
		before := m.Offsets[key]
		next := max(0, before+ev.Delta)
		if next == before {
			return false
		}
		m.Offsets[key] = next
		m.Scroll = next
		return true
	default:
		return false
	}
}

func applyLiveEvent(m *Model, live sources.LiveEvent, src *sources.Sources) bool {
	if m.State.Live.At != "" && live.At != "" {
		incoming, err1 := time.Parse(time.RFC3339Nano, live.At)
		current, err2 := time.Parse(time.RFC3339Nano, m.State.Live.At)
		if err1 == nil && err2 == nil && incoming.Before(current) {
			return false
		}
	}
	prevSessionID := m.State.SessionID
	prevCwd := m.State.Cwd
	sources.ApplyLive(&m.State, live)
	if src != nil && (m.State.SessionID != prevSessionID || m.State.Cwd != prevCwd) {
		src.RefreshSubagents(&m.State)
	}
	return true
}
