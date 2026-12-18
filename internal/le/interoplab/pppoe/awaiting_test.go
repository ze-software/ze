// Design: docs/labs/pppoe-interop.md -- scenarios a whole-suite run leaves out until their feature exists

package pppoe

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// VALIDATES: a whole-suite run drops exactly the scenarios that wait for a
// spec, says so by name with that spec, and keeps every other one.
// PREVENTS: a nightly green that reads as a proof of subscriber IPv6, and a
// scenario left out for good after its spec closed.
func TestWholeSuiteLeavesOutScenariosThatAwaitASpec(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	sources, err := interoplab.Discover(filepath.Join(root, filepath.FromSlash(scenarioDirectory)), "", checkers())
	if err != nil {
		t.Fatal(err)
	}
	var said bytes.Buffer
	kept := withoutAwaiting(sources, &said)
	if len(kept) != len(sources)-len(awaitingSpec) {
		t.Fatalf("a whole run keeps %d of %d scenarios, want all but the %d that await a spec", len(kept), len(sources), len(awaitingSpec))
	}
	for name, spec := range awaitingSpec {
		if slices.ContainsFunc(kept, func(source interoplab.ScenarioSource) bool { return source.Name == name }) {
			t.Errorf("a whole run still holds %s", name)
		}
		if !strings.Contains(said.String(), "interop: "+name+": LEFT OUT") {
			t.Errorf("the run does not say it left %s out:\n%s", name, said.String())
		}
		if !strings.Contains(said.String(), spec) {
			t.Errorf("the run does not name %s:\n%s", spec, said.String())
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(spec))); err != nil {
			t.Errorf("%s waits for a spec that is gone, so a whole run must hold it again: %v", name, err)
		}
	}
}
