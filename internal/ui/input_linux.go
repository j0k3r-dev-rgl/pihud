//go:build linux

package ui

import (
	"context"
	"io"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func startInputReader(ctx context.Context, r io.Reader, escTimeout time.Duration) (<-chan InputEvent, func()) {
	if escTimeout <= 0 {
		escTimeout = escDisambigTimeout
	}
	if f, ok := r.(*os.File); ok {
		return startPollFileReader(ctx, f, escTimeout)
	}
	return startGenericReader(ctx, r, escTimeout)
}

// startPollFileReader uses unix.Poll on *os.File (TTY or os.Pipe) so context
// cancellation exits the single reader goroutine promptly with zero leaks.
func startPollFileReader(ctx context.Context, f *os.File, escTimeout time.Duration) (<-chan InputEvent, func()) {
	ch := make(chan InputEvent, 64)
	done := make(chan struct{})

	go func() {
		defer close(done)
		defer close(ch)

		var parser InputParser
		var pendingSince time.Time
		buf := make([]byte, 4096)
		fd := int32(f.Fd())

		emit := func(evs []InputEvent) bool {
			for _, ev := range evs {
				select {
				case ch <- ev:
				case <-ctx.Done():
					return false
				}
			}
			return true
		}

		for ctx.Err() == nil {
			pollMs := 50
			if parser.NeedsTimeout() && !pendingSince.IsZero() {
				rem := escTimeout - time.Since(pendingSince)
				if rem <= 0 {
					if !emit(parser.FlushTimeout()) {
						return
					}
					pendingSince = time.Time{}
					continue
				}
				pollMs = int(rem/time.Millisecond) + 1
				if pollMs < 1 {
					pollMs = 1
				}
			}

			pfd := []unix.PollFd{{Fd: fd, Events: unix.POLLIN}}
			ready, err := unix.Poll(pfd, pollMs)
			if err == unix.EINTR {
				continue
			}
			if err != nil {
				return
			}
			if ready == 0 {
				if parser.NeedsTimeout() && !pendingSince.IsZero() && time.Since(pendingSince) >= escTimeout {
					if !emit(parser.FlushTimeout()) {
						return
					}
					pendingSince = time.Time{}
				}
				continue
			}
			if pfd[0].Revents&(unix.POLLIN|unix.POLLHUP|unix.POLLERR) == 0 {
				continue
			}
			n, err := f.Read(buf)
			if n > 0 {
				if !emit(parser.Feed(buf[:n])) {
					return
				}
				if parser.NeedsTimeout() {
					if pendingSince.IsZero() {
						pendingSince = time.Now()
					}
				} else {
					pendingSince = time.Time{}
				}
			}
			if err != nil {
				if parser.NeedsTimeout() {
					_ = emit(parser.FlushTimeout())
				}
				return
			}
		}
	}()

	return ch, func() { <-done }
}

func startGenericReader(ctx context.Context, r io.Reader, escTimeout time.Duration) (<-chan InputEvent, func()) {
	ch := make(chan InputEvent, 64)
	chunks := make(chan []byte, 16)
	done := make(chan struct{})

	go func() {
		defer close(chunks)
		buf := make([]byte, 4096)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				cp := append([]byte(nil), buf[:n]...)
				select {
				case chunks <- cp:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	go func() {
		defer close(done)
		defer close(ch)

		var parser InputParser
		var timer *time.Timer
		var tick <-chan time.Time
		stopTimer := func() {
			if timer != nil {
				timer.Stop()
				timer = nil
			}
			tick = nil
		}
		defer stopTimer()

		emit := func(evs []InputEvent) bool {
			for _, ev := range evs {
				select {
				case ch <- ev:
				case <-ctx.Done():
					return false
				}
			}
			return true
		}

		for {
			select {
			case <-ctx.Done():
				return
			case chunk, ok := <-chunks:
				if !ok {
					if parser.NeedsTimeout() {
						_ = emit(parser.FlushTimeout())
					}
					return
				}
				if !emit(parser.Feed(chunk)) {
					return
				}
				if parser.NeedsTimeout() {
					stopTimer()
					timer = time.NewTimer(escTimeout)
					tick = timer.C
				} else {
					stopTimer()
				}
			case <-tick:
				stopTimer()
				if !emit(parser.FlushTimeout()) {
					return
				}
			}
		}
	}()

	return ch, func() { <-done }
}
