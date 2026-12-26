// VALIDATES: process memory rows are selected by process group and converted
// from KiB. PREVENTS: a large process in a sibling job being charged here.

//go:build !darwin

package job

import (
	"strings"
	"testing"
)

func TestMemoryWatchPS(t *testing.T) {
	group, err := readGroupMemory(strings.NewReader(
		" 1 1 50000000\n 8 8 500\n 10 8 712\n"), 8)
	if err != nil {
		t.Fatal(err)
	}
	if group != 1212*1024 {
		t.Fatalf("group 8: %d bytes", group)
	}
}

func TestMemoryWatchRequiresCompleteReadings(t *testing.T) {
	for _, row := range []string{"", "11 8", "x 8 44", "11 x 44", "11 8 ?", "11 8 18446744073709551615"} {
		if _, err := readGroupMemory(strings.NewReader(row), 8); err == nil {
			t.Errorf("got a usable sample from %q", row)
		}
	}
}
