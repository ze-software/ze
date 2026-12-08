// Design: docs/architecture/testing/ci-format.md -- per-test netns launch mode (Fix B)
// Overview: runner_exec.go -- runOrchestrated starts every step's child through this answer
// Related: netns_child_linux.go -- the capabilities a dropped helper carries
// Related: netns_child_other.go -- the same answer where ambient capabilities do not exist
// Related: caps_fixture.go -- netnsFixtureCapBits, the grant a dropped helper holds

package runner

import (
	"os/exec"
	"syscall"
)

// netnsTestDropped answers whether a test's processes run as the test user
// (ZE_TEST_UID) rather than as the root runner: in per-test netns mode, unless
// the test declared daemon=root (rootDaemon), whose processes all keep the
// runner's credential exactly as in the guest root namespace. Outside that
// mode every child already runs at the runner's credential, so nothing is
// dropped.
func netnsTestDropped(netnsMode, rootDaemon bool) bool {
	if !netnsMode {
		return false
	}
	return !rootDaemon
}

// netnsChildDropped answers whether one .ci step's child runs as the test
// user. A test's .ci files are written for every process of the test running
// as one user, as they do on a developer's host: a helper that runs `ze cli`
// opens the store the dropped daemon created, and the store refuses a caller
// that does not own it ("database owner 1000, caller 0").
//
// So in a dropped test every child is dropped, ze and every helper alike
// (scripts, interpreters, `le` fixtures, peers, background processes), with
// one exception: a repository-anchored step (repositoryAnchoredBinary, such as
// `go test ./internal/...`) runs in the checkout rather than in the test's
// work directory, shares no state with the test's daemon, and writes the build
// cache the runner owns, which the test user cannot write.
func netnsChildDropped(testDropped bool, binName string, args []string) bool {
	if !testDropped {
		return false
	}
	return !repositoryAnchoredBinary(binName, args)
}

// dropNetnsChild makes proc start as the test user (uid, gid), beside whatever
// attributes it already carries; startWithETXTBSYRetry then lays the process
// group and the death signal over them.
//
// ze execs the guest's capability copy, whose file capabilities are its whole
// grant (netnsDaemonCapBits), so it receives the credential alone and starts
// exactly as before. Every other child receives the grant the guest's le copy
// carries (netnsFixtureCapBits) as ambient capabilities (grantHelperCapabilities):
// a helper is an ordinary binary with no file capability, and as root it held
// every capability, so `ip link set lo up` and a fixture that programs the
// namespace or reads the nondumpable daemon's /proc entries keep working as the
// test user.
func dropNetnsChild(proc *exec.Cmd, binName string, uid, gid int) {
	if proc.SysProcAttr == nil {
		proc.SysProcAttr = &syscall.SysProcAttr{}
	}
	proc.SysProcAttr.Credential = &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)} //nolint:gosec // uid/gid from local dev env
	if binName == binNameZe {
		return
	}
	grantHelperCapabilities(proc.SysProcAttr)
}
