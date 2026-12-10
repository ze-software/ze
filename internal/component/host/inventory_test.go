package host

import (
	"testing"
)

// VALIDATES: AC-23 — 32 parallel Detect() calls against the same
// Detector produce no data races (under -race) and each returns an
// independent *Inventory pointer. Exercises every sectional detector
// together — Detect() is the public entry point host RPCs use.
// Moved here from cpu_linux_test.go to align with the TDD plan's
// intent that inventory-level tests live in inventory_test.go.
func TestDetect_Concurrent(t *testing.T) {
	d := &Detector{Root: "testdata/n100-4x-igc"}
	const n = 32
	done := make(chan *Inventory, n)
	errCh := make(chan error, n)
	for range n {
		go func() {
			inv, err := d.Detect()
			done <- inv
			errCh <- err
		}()
	}
	seen := make(map[*Inventory]struct{})
	for range n {
		inv := <-done
		err := <-errCh
		if err != nil {
			t.Errorf("concurrent Detect: %v", err)
		}
		if inv == nil {
			t.Error("Detect returned nil Inventory under concurrency")
			continue
		}
		if _, dup := seen[inv]; dup {
			t.Error("Detect returned the same *Inventory pointer twice — callers must get independent values")
		}
		seen[inv] = struct{}{}
	}
}
