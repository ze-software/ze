// VALIDATES: process memory is selected by process group and converted from pages.
// PREVENTS: a large process in a sibling job being charged here, and a job that is
// stopped because a busy host could not start ps in time.

//go:build !darwin

package job

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// statLine is one /proc/<pid>/stat with the given group and resident pages.
func statLine(pid, command, group, pages string) string {
	return pid + " (" + command + ") S 1 " + group + strings.Repeat(" 0", 18) + " " + pages + " 0 0\n"
}

// writeProcessTable writes a /proc that holds one stat file for each pid of stats.
func writeProcessTable(t *testing.T, stats map[string]string) string {
	t.Helper()
	proc := t.TempDir()
	if err := os.WriteFile(filepath.Join(proc, "meminfo"), []byte("MemTotal: 1 kB\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for pid, stat := range stats {
		if err := os.Mkdir(filepath.Join(proc, pid), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(proc, pid, "stat"), []byte(stat), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return proc
}

func TestMemoryWatchPS(t *testing.T) {
	proc := writeProcessTable(t, map[string]string{
		"1":  statLine("1", "init", "1", "50000000"),
		"8":  statLine("8", "go", "8", "500"),
		"10": statLine("10", "a) S 1 1 (b", "8", "712"),
	})
	// A process that exited after the listing has a directory and no stat file.
	if err := os.Mkdir(filepath.Join(proc, "12"), 0o700); err != nil {
		t.Fatal(err)
	}
	page := uint64(os.Getpagesize())
	for _, tc := range []struct {
		pgid  int
		pages uint64
	}{{8, 1212}, {0, 712}, {77, 0}} {
		size, err := readGroupMemory(proc, tc.pgid, 10)
		if err != nil {
			t.Fatal(err)
		}
		if size != tc.pages*page {
			t.Errorf("group %d: %d bytes, want %d pages", tc.pgid, size, tc.pages)
		}
	}
}

func TestMemoryWatchRequiresCompleteReadings(t *testing.T) {
	for name, stats := range map[string]map[string]string{
		"no process":      {},
		"empty":           {"11": ""},
		"no command name": {"11": "11 go S 1 8"},
		"ends early":      {"11": "11 (go) S 1 8 0 0"},
		"group":           {"11": statLine("11", "go", "x", "44")},
		"resident size":   {"11": statLine("11", "go", "8", "?")},
		"overflow":        {"11": statLine("11", "go", "8", "18446744073709551615")},
		"sum overflows": {
			"11": statLine("11", "go", "8", "4000000000000000"),
			"12": statLine("12", "go", "8", "4000000000000000"),
		},
	} {
		if _, err := readGroupMemory(writeProcessTable(t, stats), 8, 11); err == nil {
			t.Errorf("%s: got a usable sample", name)
		}
	}
	if _, err := readGroupMemory(filepath.Join(t.TempDir(), "absent"), 8, 11); err == nil {
		t.Error("got a usable sample with no process table")
	}
}
