// Design: docs/architecture/cli/plugin-modes.md -- what `ze plugin <name>` runs

package all

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/cli"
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

// VALIDATES: `ze plugin <name>` tells the operator why it stops, for every
// shipped plugin that declares RunsInProcessOnly. One with no CLI handler is
// refused by cli.Run, which names the plugin and the `internal` block to
// write. One with a handler runs it: `--features` answers 0, and the engine
// mode refuses without the hub token and says so.
// PREVENTS: a stub handler that exits and prints nothing, so an `external`
// block ends its process with no line in the daemon log. The set is read from
// the registry, so a plugin that declares the field later is judged too.
func TestInProcessOnlyPluginsSayWhyTheyStop(t *testing.T) {
	refused := 0
	for _, reg := range registry.All() {
		if !reg.RunsInProcessOnly {
			continue
		}
		if reg.CLIHandler == nil {
			refused++
			code, stderr := runCapturingStderr(t, func() int { return cli.Run([]string{reg.Name}) })
			if code != 1 {
				t.Errorf("ze plugin %s exits %d, want 1", reg.Name, code)
			}
			want := "error: plugin '" + reg.Name + "' cannot run as a process of its own\n" +
				"it uses state that only the ze daemon holds, so it works only inside the daemon\n" +
				"fix: bus { endpoint " + reg.Name + " { internal " + reg.Name + "; } }\n"
			if stderr != want {
				t.Errorf("ze plugin %s prints %q, want %q", reg.Name, stderr, want)
			}
			continue
		}
		if code := reg.CLIHandler([]string{"--features"}); code != 0 {
			t.Errorf("ze plugin %s --features exits %d, want 0: delete the stub handler, "+
				"so that cli.Run says why the plugin cannot start", reg.Name, code)
		}
		code, stderr := runCapturingStderr(t, func() int { return reg.CLIHandler(nil) })
		if code == 0 {
			t.Errorf("ze plugin %s exits 0 with no hub token, so it never tried to connect", reg.Name)
		}
		if stderr == "" {
			t.Errorf("ze plugin %s exits %d and prints nothing", reg.Name, code)
		}
	}
	if refused == 0 {
		t.Fatal("no plugin without a CLI handler was judged")
	}
}

// runCapturingStderr runs one `ze plugin` entry point with os.Stderr pointed at
// a file, and answers its exit code and what it wrote there.
func runCapturingStderr(t *testing.T, run func() int) (code int, stderr string) {
	t.Helper()

	capture, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatalf("create the stderr capture: %v", err)
	}
	original := os.Stderr
	os.Stderr = capture
	defer func() { os.Stderr = original }()
	code = run()
	if closeErr := capture.Close(); closeErr != nil {
		t.Fatalf("close the stderr capture: %v", closeErr)
	}
	written, err := os.ReadFile(capture.Name())
	if err != nil {
		t.Fatalf("read the stderr capture: %v", err)
	}
	return code, string(written)
}
