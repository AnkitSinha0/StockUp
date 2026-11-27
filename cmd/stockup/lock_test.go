package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOnlyOneRunAtATime(t *testing.T) {
	dir := t.TempDir()
	a, err := acquireLock(dir, "fetch")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acquireLock(dir, "fetch"); err == nil || !strings.Contains(err.Error(), "another stockup fetch is running") {
		t.Fatalf("second lock: %v", err)
	}
	a.release()
	b, err := acquireLock(dir, "fetch")
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	b.release()
}

func TestStaleLockIsTakenOver(t *testing.T) {
	dir := t.TempDir()
	// A PID far above anything Windows hands out stands in for a crashed run.
	if err := os.WriteFile(filepath.Join(dir, "fetch.lock"), []byte("999999 2026-01-01T00:00:00Z\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := acquireLock(dir, "fetch")
	if err != nil {
		t.Fatalf("stale lock not taken over: %v", err)
	}
	l.release()
}
