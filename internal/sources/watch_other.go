//go:build !linux

package sources

import (
	"context"
	"fmt"
)

// Non-Linux builds retain periodic refresh without adding a watcher dependency.
func WatchLive(_ context.Context, _ string) (<-chan LiveEvent, error) {
	return nil, fmt.Errorf("live file notifications are supported on Linux; using periodic refresh")
}
