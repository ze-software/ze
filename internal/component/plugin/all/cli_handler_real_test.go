// Design: docs/architecture/cli/plugin-modes.md -- what `ze plugin <name>` runs

package all

import (
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: every shipped plugin either declares RunsInProcessOnly, so the
// config refuses `process separate;` for it and says why, or has a CLI handler
// that runs it: `--features` answers 0, and the engine mode refuses without the
// hub token a forked plugin is given.
// PREVENTS: a stub handler that returns a constant, with which a forked plugin
// exits before it connects and prints nothing. One that returns 1 fails the
// first call, and one that returns 0 fails the second.
//
// HideFromSelection registrations are exempt: their engine is a no-op that
// never speaks the plugin protocol, and no config starts them.
func TestForkablePluginsHaveARealCLIHandler(t *testing.T) {
	judged := 0
	for _, reg := range registry.All() {
		if reg.RunsInProcessOnly {
			continue
		}
		if reg.HideFromSelection {
			continue
		}
		judged++
		if code := reg.CLIHandler([]string{"--features"}); code != 0 {
			t.Errorf("ze plugin %s --features exits %d, want 0: give it a handler that calls cli.RunPlugin, "+
				"or declare RunsInProcessOnly when it reaches daemon state", reg.Name, code)
		}
		if code := reg.CLIHandler(nil); code == 0 {
			t.Errorf("ze plugin %s exits 0 with no hub token, so it never tried to connect", reg.Name)
		}
	}
	if judged == 0 {
		t.Fatal("no plugin was judged")
	}
}
