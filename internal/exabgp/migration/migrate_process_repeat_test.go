// Design: docs/architecture/exabgp-bridge.md -- process bindings of one neighbor
// Related: migrate.go -- collectProcessBindings

package migration

import (
	"testing"

	"github.com/ze-software/ze/internal/component/config"
)

// TestCollectProcessBindingsReadsTheWrittenName binds one neighbor to process
// `watcher` twice: a deactivated block, then an active block written under
// the same name, which the tree stores under the generated key `watcher#1`.
//
// VALIDATES: each block grants the process the operator named.
// PREVENTS: the generated storage key looked up as a process name, finding no
// endpoint, so the second block's binding is dropped from the migrated config.
func TestCollectProcessBindingsReadsTheWrittenName(t *testing.T) {
	src := config.NewTree()
	deactivated := config.NewTree()
	deactivated.SetInactive(true)
	src.AddListEntry("process", "watcher", deactivated)
	src.AddListEntry("process", "watcher", config.NewTree())
	if written := src.ListEntryKey("process", "watcher#1"); written != "watcher" {
		t.Fatalf("the second block is written as %q, want it stored under a generated key and written as watcher", written)
	}

	bound, err := collectProcessBindings(src, map[string]string{"watcher": "watcher"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(bound) != 2 {
		t.Fatalf("bound %d grants, want one per block: %+v", len(bound), bound)
	}
	for _, grant := range bound {
		if grant.Name != "watcher" {
			t.Errorf("grant names %q, want watcher", grant.Name)
		}
	}
}
