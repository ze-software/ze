package command

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command/registry"
)

// declareFlagsForTest declares flags on tailCommand through the one flag
// registry (registry.RegisterCommandFlags) and restores the set tailCommand
// held before when the test ends, so no test sees another's declaration.
func declareFlagsForTest(t *testing.T, flags ...registry.FlagSpec) {
	t.Helper()
	prior := registry.CommandFlags(tailCommand)
	t.Cleanup(func() { registry.RegisterCommandFlags(tailCommand, prior) })
	registry.RegisterCommandFlags(tailCommand, flags)
}

// storePathFlag is the value-taking `--path <store>` the storage commands
// declare, as the tests declare it on a synthetic path.
var storePathFlag = registry.FlagSpec{Name: "--path", Description: "store", ValueHint: registry.FlagValueFile}

// TestRefuseUndeclaredFlags asks whether a flag-shaped word a path does not
// declare is refused by name, with the problem, why and fix every refusal
// carries, while a declared flag, in either spelling, and a word that is not
// flag-shaped pass.
//
// VALIDATES: RefuseUndeclaredFlags names the first undeclared flag, never the
// value written after `=`, says the path declares no such flag, and fixes with
// the path's help, as the daemon's flag refusal does.
// PREVENTS: a flag no handler reads dropped in silence, or a refusal whose fix
// the operator cannot run.
func TestRefuseUndeclaredFlags(t *testing.T) {
	declareFlagsForTest(t, storePathFlag)

	for _, args := range [][]string{
		nil,
		{"--path", "/tmp/store", "edge1"},
		{"--path=/tmp/store"},
		{"-", "-5", "edge1"},
	} {
		if refusal := RefuseUndeclaredFlags(tailCommand, args); refusal != nil {
			t.Errorf("RefuseUndeclaredFlags(%q) = %v, want nil", args, refusal)
		}
	}

	refusal := RefuseUndeclaredFlags(tailCommand, []string{"edge1", "--verbose=yes", "--json"})
	if refusal == nil {
		t.Fatal("an undeclared flag was accepted; want a refusal naming it")
	}
	if refusal.Problem() != `unexpected flag "--verbose"` {
		t.Errorf("problem = %q, want the first undeclared flag by name", refusal.Problem())
	}
	if strings.Contains(refusal.Problem(), "yes") {
		t.Errorf("problem = %q copies the value after =", refusal.Problem())
	}
	if refusal.Why() != tailCommand+" declares no flag --verbose, so no handler would read it" {
		t.Errorf("why = %q, want the path and the flag it does not declare", refusal.Why())
	}
	if refusal.Fix() != `show command help "`+tailCommand+`"` {
		t.Errorf("fix = %q, want the path's help", refusal.Fix())
	}

	// A flag that once rendered a format gets the same ordinary refusal, its
	// `=value` spelling included: the flag by name, the path's help as the
	// fix, and no pipe named in its place.
	for _, flag := range []string{"--json", "--yaml=1", "--text", "--table"} {
		rendering := RefuseUndeclaredFlags(tailCommand, []string{"edge1", flag})
		if rendering == nil {
			t.Fatalf("flag %s was accepted; want a refusal naming it", flag)
		}
		name, _, _ := strings.Cut(flag, "=")
		if rendering.Problem() != `unexpected flag "`+name+`"` {
			t.Errorf("%s: problem = %q, want the flag by name", flag, rendering.Problem())
		}
		if rendering.Why() != tailCommand+" declares no flag "+name+", so no handler would read it" {
			t.Errorf("%s: why = %q, want the path and the flag it does not declare", flag, rendering.Why())
		}
		if rendering.Fix() != `show command help "`+tailCommand+`"` {
			t.Errorf("%s: fix = %q, want the path's help", flag, rendering.Fix())
		}
	}

	// A path that declares no flag refuses every flag, its declared sibling's
	// included: a declaration belongs to its own path alone.
	if refusal := RefuseUndeclaredFlags(tailPlainCommand, []string{"--path", "/tmp/store"}); refusal == nil {
		t.Error("a flag declared on another path was accepted; want a refusal")
	}
}
