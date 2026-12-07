package sources

import (
	"context"
	"encoding/binary"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// WatchLive watches the directory, not the inode replaced by atomic rename.
// Notifications are coalesced in fixed 100ms windows, retaining the latest file.
// It never creates cache directories or queries git, SQLite, or herdr.
func WatchLive(ctx context.Context, paneID string) (<-chan LiveEvent, error) {
	path := livePath(paneID)
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, err
	}
	if _, err = unix.InotifyAddWatch(fd, filepath.Dir(path), unix.IN_MOVED_TO|unix.IN_CLOSE_WRITE|unix.IN_DELETE_SELF|unix.IN_MOVE_SELF); err != nil {
		unix.Close(fd)
		return nil, err
	}
	changed := make(chan struct{}, 1)
	updates := make(chan LiveEvent, 1)
	go func() {
		defer unix.Close(fd)
		defer close(changed)
		buf := make([]byte, 64*1024)
		for ctx.Err() == nil {
			ready, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 100)
			if err == unix.EINTR {
				continue
			}
			if err != nil {
				return
			}
			if ready == 0 {
				continue
			}
			n, err := unix.Read(fd, buf)
			if err == unix.EAGAIN || err == unix.EINTR {
				continue
			}
			if err != nil {
				return
			}
			for offset := 0; offset+unix.SizeofInotifyEvent <= n; {
				mask := binary.NativeEndian.Uint32(buf[offset+4:])
				length := int(binary.NativeEndian.Uint32(buf[offset+12:]))
				end := offset + unix.SizeofInotifyEvent + length
				if end > n {
					return
				}
				name := buf[offset+unix.SizeofInotifyEvent : end]
				for len(name) > 0 && name[len(name)-1] == 0 {
					name = name[:len(name)-1]
				}
				if mask&(unix.IN_DELETE_SELF|unix.IN_MOVE_SELF|unix.IN_IGNORED) != 0 {
					return
				}
				if string(name) == filepath.Base(path) || mask&unix.IN_Q_OVERFLOW != 0 {
					select {
					case changed <- struct{}{}:
					default:
					}
				}
				offset = end
			}
		}
	}()
	go func() {
		defer close(updates)
		var timer *time.Timer
		var tick <-chan time.Time
		defer func() {
			if timer != nil {
				timer.Stop()
			}
		}()
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-changed:
				if !ok {
					return
				}
				if tick == nil {
					timer = time.NewTimer(100 * time.Millisecond)
					tick = timer.C
				}
			case <-tick:
				tick = nil
				event := ReadLive(paneID)
				if event.Seq == 0 {
					continue
				}
				// Do not block notifications behind a busy renderer: latest state wins.
				select {
				case <-updates:
				default:
				}
				select {
				case updates <- event:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return updates, nil
}
