package sources

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func gitRun(cwd string, args ...string) (string, error) {
	out, err := gitRaw(cwd, args...)
	return strings.TrimSpace(out), err
}

func gitRaw(cwd string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", cwd}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	return string(out), err
}

func loadGit(cwd string) Git {
	if cwd == "" {
		return Git{Error: "sin cwd"}
	}
	root, err := gitRun(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return Git{Error: "not a git repo"}
	}

	g := Git{}
	if branch, err := gitRun(root, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		g.Branch = branch
	}
	if status, err := gitRaw(root, "status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all"); err == nil {
		g.Dirty, g.Files = parseStatus(status)
	} else {
		g.Error = err.Error()
	}
	if counts, err := gitRun(root, "rev-list", "--left-right", "--count", "@{u}...HEAD"); err == nil {
		g.Ahead, g.Behind = parseAheadBehind(counts)
	}
	if len(g.Files) > 8 {
		g.Files = g.Files[:8]
	}
	return g
}

func parseStatus(out string) (int, []string) {
	entries := strings.Split(out, "\x00")
	files := make([]string, 0, 8)
	dirty := 0
	for _, e := range entries {
		if len(e) < 4 {
			continue
		}
		dirty++
		if len(files) < 8 {
			files = append(files, strings.TrimSpace(e[3:]))
		}
	}
	return dirty, files
}

func parseAheadBehind(out string) (ahead, behind int) {
	fields := strings.Fields(out)
	if len(fields) != 2 {
		return 0, 0
	}
	behind, _ = strconv.Atoi(fields[0])
	ahead, _ = strconv.Atoi(fields[1])
	return ahead, behind
}
