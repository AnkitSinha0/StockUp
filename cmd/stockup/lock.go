package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// runLock makes sure only one `stockup fetch` runs at a time: two at once would write
// the same database and double the request rate to NSE (e.g. the daily scheduled task
// firing during a long backfill).
//
// The lock is a file created with O_EXCL holding the owner's PID. A lock left behind
// by a crashed run is taken over if that PID is no longer running.
type runLock struct{ path string }

func acquireLock(dir, name string) (*runLock, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	p := filepath.Join(dir, name+".lock")
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			fmt.Fprintf(f, "%d %s\n", os.Getpid(), time.Now().Format(time.RFC3339))
			f.Close()
			return &runLock{path: p}, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		body, _ := os.ReadFile(p)
		fields := strings.Fields(string(body))
		if len(fields) > 0 {
			if pid, perr := strconv.Atoi(fields[0]); perr == nil && processAlive(pid) {
				return nil, fmt.Errorf("another stockup %s is running (pid %d, since %s); lock %s", name, pid, strings.Join(fields[1:], " "), p)
			}
		}
		// Stale: the owner is gone. Remove and retry once.
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("could not take lock %s", p)
}

func (l *runLock) release() { _ = os.Remove(l.path) }

// processAlive reports whether a process with this PID exists. On Windows FindProcess
// opens a handle and fails for a PID that isn't running; on Unix it always succeeds, so
// a signal-0 check would be needed there (stockUp runs on Windows; Unix treats any lock
// as live, which is the safe side).
func processAlive(pid int) bool {
	if pid == os.Getpid() {
		return true
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	_ = p.Release()
	return true
}
