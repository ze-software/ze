// Design: docs/architecture/container/runtime.md -- the facts the container probe reports

package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestDeviceNamesLeavesOutControlFiles lists a folder shaped like
// /sys/class/net on a host whose kernel has the bonding driver.
//
// VALIDATES: each device, a symbolic link, is answered in name order, and the
// driver's plain control file is not.
// PREVENTS: a container isolated correctly failing the only-device check
// because the kernel shows bonding_masters in every network namespace.
func TestDeviceNamesLeavesOutControlFiles(t *testing.T) {
	dir := t.TempDir()
	for _, device := range []string{"lo", "eth0"} {
		if err := os.Symlink("../../devices/virtual/net/"+device, filepath.Join(dir, device)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "bonding_masters"), []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"eth0", "lo"}
	if got := deviceNames(entries); !slices.Equal(got, want) {
		t.Errorf("deviceNames answered %q, want %q", got, want)
	}
}
