// Design: docs/architecture/testing/interop.md -- Crash-safe teardown
// Related: docker.go -- RemoveContainer, RemoveNetwork and dockerRemoveTimeout, tested here.

package interoplab

import (
	"context"
	"strings"
	"testing"
	"time"
)

// slowRemovalDaemon answers each removal after takes: a call whose bound is
// shorter ends at that bound with the resource still present, as a loaded
// daemon's does. Every inspect finds the resource, because the daemon is still
// removing it when the client asks.
func slowRemovalDaemon(takes time.Duration) func(ProcessCommand) (ProcessResult, error) {
	return func(command ProcessCommand) (ProcessResult, error) {
		argv := strings.Join(command.Arguments, " ")
		removal := strings.HasPrefix(argv, "docker rm -f ") || strings.HasPrefix(argv, "docker network rm ")
		if !removal {
			return ProcessResult{Stdout: "abc\n"}, nil
		}
		if command.Timeout < takes {
			return ProcessResult{ExitCode: timeoutExitCode}, context.DeadlineExceeded
		}
		return ProcessResult{Stdout: command.Arguments[len(command.Arguments)-1] + "\n"}, nil
	}
}

// VALIDATES: a scenario's teardown reports nothing for a container and a network
// whose removal takes 90 s, and names each one that is still present after a
// removal that outlasts the bound.
// PREVENTS: a passed scenario reported failed because the daemon was loaded
// (bgp-local-pref-strip-gobgp on 2026-12-18), and a container really left behind
// that nothing names.
// METHOD: slowRemovalDaemon models how long the removal takes, and the test reads
// the problems Lab.cleanup returns, each of which makes the suite exit 1.
func TestTeardownWaitsForASlowRemoval(t *testing.T) {
	created := createdResources{containers: []string{"lab-peer"}, network: "lab-net"}

	slow := &Lab{docker: newDocker(&recordingRunner{run: slowRemovalDaemon(90 * time.Second)})}
	if problems := slow.cleanup(t.Context(), created); len(problems) != 0 {
		t.Errorf("a slow removal was reported: %q", problems)
	}

	stuck := &Lab{docker: newDocker(&recordingRunner{run: slowRemovalDaemon(time.Hour)})}
	problems := stuck.cleanup(t.Context(), created)
	if len(problems) != 2 {
		t.Fatalf("a container and a network left behind gave %d problems, want 2: %q", len(problems), problems)
	}
	for index, name := range []string{"lab-peer", "lab-net"} {
		if !strings.Contains(problems[index], name) {
			t.Errorf("the problem %q does not name %s", problems[index], name)
		}
	}
}
