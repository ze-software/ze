package host

import (
	"testing"

	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// VALIDATES: AC-19 & Choice C-3(a) -- `ze show host <positional>` (unknown or
// retired section words such as bogus, cpu, all, platform) exits 1 rather than
// accepting positional section arguments.
func TestRunShow_RejectsUnknownSection(t *testing.T) {
	for _, arg := range []string{"bogus", "cpu", "all", "platform"} {
		code := RunShow(commandtest.Args(arg))
		if code == 0 {
			t.Errorf("RunShow(%q) exit = 0, want non-zero", arg)
		}
	}
}

// VALIDATES: AC-18 — `ze host show` with no positional args defaults to
// the `all` section. We can't assert on stdout from here without
// plumbing a writer, so we just assert exit 0 on a platform where the
// inventory can be assembled. On darwin the inventory is empty but
// still exits 0.
func TestRunShow_DefaultsToAll(t *testing.T) {
	code := RunShow(commandtest.Args())
	if code != 0 {
		t.Errorf("RunShow [] exit = %d, want 0", code)
	}
}
