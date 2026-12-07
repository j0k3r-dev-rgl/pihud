package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"golang.org/x/term"

	"pihud/internal/sources"
	"pihud/internal/ui"
)

func main() {
	pane := flag.String("pane", os.Getenv("HERDR_PANE_ID"), "herdr pane id to watch")
	cwd := flag.String("cwd", ".", "working directory")
	once := flag.Bool("once", false, "print one snapshot and exit")
	asJSON := flag.Bool("json", false, "with --once: print state as JSON")
	width := flag.Int("width", 0, "with --once: render width (default: terminal width)")
	color := flag.Bool("color", false, "with --once: force the ANSI theme")
	flag.Parse()

	abs, err := filepath.Abs(*cwd)
	if err != nil {
		die(err)
	}
	if *pane == "" {
		die(fmt.Errorf("--pane is required (or run inside herdr)"))
	}

	src := sources.New()
	defer src.Close()

	if *once {
		st := src.Refresh(*pane, abs)
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			if err := enc.Encode(st); err != nil {
				die(err)
			}
			return
		}
		w := *width
		if w <= 0 {
			w = terminalWidth()
		}
		theme := ui.Theme{}
		if *color || (term.IsTerminal(int(os.Stdout.Fd())) && os.Getenv("NO_COLOR") == "") {
			theme = ui.DefaultTheme()
		}
		fmt.Print(ui.RenderOnceWith(st, w, theme))
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	updates, err := sources.WatchLive(ctx, *pane)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pihud: live updates:", err)
	}
	if err := ui.Run(ctx, ui.RunConfig{
		PaneID:      *pane,
		Cwd:         abs,
		Src:         src,
		LiveUpdates: updates,
	}); err != nil {
		die(err)
	}
}

func terminalWidth() int {
	if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 {
		return w
	}
	if c, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && c > 0 {
		return c
	}
	return 70
}

func die(err error) {
	fmt.Fprintln(os.Stderr, "pihud:", err)
	os.Exit(1)
}
