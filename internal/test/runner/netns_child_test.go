// Design: docs/architecture/testing/ci-format.md -- per-test netns launch mode (Fix B)

package runner

import (
	"os/exec"
	"syscall"
	"testing"

	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// registerFixtureHarness registers `le test fixture` as a forwarding harness
// command, the registration internal/le/test/fixture/register.go makes in the
// le binary the runner runs as. That package cannot be linked here: it imports
// internal/le/test/harnesstool, which imports this package, so a blank import
// from a test of this package is an import cycle. Without the registration
// leHarnessArea answers false for `le test fixture`, repositoryAnchoredBinary
// then anchors the step at the repository root, and netnsChildDropped never
// drops it, so a test over that argv would judge a child production never
// starts. A test whose argv runs `le test fixture` calls this first.
func registerFixtureHarness(t *testing.T) {
	t.Helper()
	leroot.RegisterForwarding(leTestWord+" fixture", "the test helper this command runs")
}

// netnsChildCredential runs the decision runOrchestrated makes for one step:
// whether the test is dropped, whether this child is, and the attributes it
// then starts with. nil means the child keeps the runner's credential.
func netnsChildCredential(t *testing.T, netnsMode, rootDaemon bool, argv ...string) *exec.Cmd {
	t.Helper()
	proc := exec.CommandContext(t.Context(), argv[0], argv[1:]...) //nolint:gosec // fixed test argv, never started
	if netnsChildDropped(netnsTestDropped(netnsMode, rootDaemon), argv[0], argv[1:]) {
		dropNetnsChild(proc, argv[0], 1000, 1001)
	}
	return proc
}

// VALIDATES: in per-test netns mode a helper of a dropped test, here the
// python script that runs `ze cli` in test/plugin/bus-dynamic-peer.ci, starts
// as the test user the daemon runs as, so it opens the daemon's store as its
// owner.
// PREVENTS: the root helper whose `ze cli` the store refused with "database
// owner 1000, caller 0".
func TestANetnsHelperOfADroppedTestRunsAsTheTestUser(t *testing.T) {
	registerFixtureHarness(t)
	for _, argv := range [][]string{
		{"python3", "check-pre-connect.py"},
		{"./run-exabgp.sh", "2496"},
		{binNameLE, "test", "fixture", "daemon/await-answer-all", "show bgp rib"},
		{binNamePeer, "--port", "1790"},
		{"ip", "link", "set", "lo", "up"},
		{binNameZe, "start", "running.conf"},
	} {
		proc := netnsChildCredential(t, true, false, argv...)
		if proc.SysProcAttr == nil || proc.SysProcAttr.Credential == nil {
			t.Fatalf("%v: no credential, so the child runs as the root runner", argv)
		}
		credential := proc.SysProcAttr.Credential
		if credential.Uid != 1000 || credential.Gid != 1001 {
			t.Errorf("%v: credential %d:%d, want the test user 1000:1001", argv, credential.Uid, credential.Gid)
		}
	}
}

// VALIDATES: a test that declared daemon=root keeps every child, ze and its
// helpers, at the root runner's credential in per-test netns mode.
// PREVENTS: a root daemon beside helpers that cannot reach what it creates.
func TestADaemonRootTestKeepsEveryChildRoot(t *testing.T) {
	if netnsTestDropped(true, true) {
		t.Fatal("a daemon=root test is dropped in netns mode")
	}
	for _, argv := range [][]string{{"python3", "check-pre-connect.py"}, {binNameZe, "start", "running.conf"}} {
		if proc := netnsChildCredential(t, true, true, argv...); proc.SysProcAttr != nil {
			t.Errorf("%v: attributes %+v, want none (the runner's credential)", argv, proc.SysProcAttr)
		}
	}
}

// VALIDATES: outside per-test netns mode no child is dropped, whatever the
// test declares, so the default host path is unchanged.
// PREVENTS: a host run that setuids its children.
func TestOutsideNetnsModeNoChildIsDropped(t *testing.T) {
	for _, rootDaemon := range []bool{false, true} {
		if netnsTestDropped(false, rootDaemon) {
			t.Errorf("daemon=root %v: dropped outside netns mode", rootDaemon)
		}
		for _, argv := range [][]string{{"python3", "check-pre-connect.py"}, {binNameZe, "start", "running.conf"}} {
			if proc := netnsChildCredential(t, false, rootDaemon, argv...); proc.SysProcAttr != nil {
				t.Errorf("daemon=root %v, %v: attributes %+v outside netns mode", rootDaemon, argv, proc.SysProcAttr)
			}
		}
	}
}

// VALIDATES: a repository-anchored step of a dropped test, `go test` over the
// module's packages (test/ospf/ospf-neighbor.ci), keeps the runner's
// credential: it runs in the checkout and writes the runner's build cache.
// PREVENTS: a go test the test user cannot build.
func TestARepositoryStepOfADroppedTestKeepsTheRunnerCredential(t *testing.T) {
	proc := netnsChildCredential(t, true, false, "go", "test", "-v", "./internal/plugins/ospf")
	if proc.SysProcAttr != nil {
		t.Errorf("attributes %+v, want none (the runner's credential)", proc.SysProcAttr)
	}
}

// VALIDATES: dropping a child keeps the attributes it already carries.
// PREVENTS: the credential replacing a process-group or other attribute.
func TestDroppingAChildKeepsItsOtherAttributes(t *testing.T) {
	proc := exec.CommandContext(t.Context(), "python3") //nolint:gosec // fixed test argv, never started
	proc.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	dropNetnsChild(proc, "python3", 1000, 1000)
	if !proc.SysProcAttr.Setsid {
		t.Error("dropping the child cleared its Setsid attribute")
	}
	if proc.SysProcAttr.Credential == nil {
		t.Error("the child carries no credential")
	}
}
