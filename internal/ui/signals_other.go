//go:build windows

package ui

import (
	"context"
	"os"
	"os/signal"
)

func notifyShutdownSignals(ctx context.Context) (context.Context, context.CancelFunc) {
	return signal.NotifyContext(ctx, os.Interrupt)
}

func notifyWinch() (<-chan os.Signal, func()) {
	return nil, func() {}
}
