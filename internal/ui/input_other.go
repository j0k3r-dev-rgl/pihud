//go:build !linux

package ui

import (
	"context"
	"io"
	"time"
)

func startInputReader(ctx context.Context, r io.Reader, escTimeout time.Duration) (<-chan InputEvent, func()) {
	if escTimeout <= 0 {
		escTimeout = escDisambigTimeout
	}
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
