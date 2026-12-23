// Design: docs/architecture/iface/management.md -- the commands that a finding on a network instance tells the operator to type

package vrftest

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// RunCommand runs line in a shell, as an operator who copies it from a finding of Ze. The
// calling goroutine MUST be locked to the thread that is in the network namespace of the
// test, because the shell gets the namespace of that thread. A host without iproute2 skips
// the test: the ip of busybox knows too few words.
func RunCommand(t *testing.T, line string) {
	t.Helper()
	const wait = 10 * time.Second // Only a command that hangs takes it.
	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	version, err := exec.CommandContext(ctx, "ip", "-V").CombinedOutput()
	if err != nil || !strings.Contains(string(version), "iproute2") {
		t.Skipf("this host has no iproute2, and the test types its commands: %v", err)
	}
	if output, err := exec.CommandContext(ctx, "sh", "-c", line).CombinedOutput(); err != nil { //nolint:gosec // the line is one that Ze prints, and running it is the test
		t.Fatalf("%s: %v\n%s", line, err, output)
	}
}
