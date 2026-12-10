// Design: docs/architecture/testing/qemu-integration.md -- the per-test network namespace
// Overview: netns_linux.go -- the netns launcher, one selected subset at a time
// Related: alltests.go -- the whole-suite run using the same namespace mode
//
// netns.go holds what the two callers of the per-test network namespace launch
// mode share: where the capability-carrying binaries live, where the dropped
// user's state lives, the capability set, and the environment keys the .ci
// runner reads (netnsModeActive and netnsChildIDs,
// internal/test/runner/runner_exec_util.go).
//
// The constants are HERE rather than in netns_linux.go because `test qemu all`
// compiles on darwin as well and routes selected suites through the same mode. One
// declaration, two callers: a capability set that differed between them would
// mean the whole-suite run proves something the focused run does not.

package testqemu

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/runner"
)

// Where the launcher puts what the dropped user needs.
//
// The binaries are COPIED off the 9p mount. File capabilities are an extended
// attribute, and the 9p share does not carry one, so a setcap on /workspace
// silently buys nothing. netnsCapDir is a tmpfs of its own, mounted by
// netnsCapMountScript, because the /tmp beneath it may ignore the capability.
const (
	netnsCapDir   = "/tmp/zebin"
	netnsStateDir = "/tmp/zestate"
)

// netnsCapMountScript answers the shell that gives netnsCapDir a tmpfs of its
// own, then refuses a mount there that would ignore file capabilities. The
// caller creates the directory first and owns it after.
//
// The kernel grants a file capability only when the binary's mount allows
// set-user-ID: a nosuid mount makes exec ignore it. gokrazy, the init of Ze's
// own image, mounts /tmp with MS_NOSUID, so a copy setcap'd on that /tmp ran
// as uid 1000 holding no capability at all. The daemon warned "running without
// root; missing capabilities" and its ike plugin failed with "xfrm: policy
// update: operation not permitted", while getcap still printed the set. A
// mount made here carries no nosuid whatever /tmp carries, and a later run in
// the same guest finds it in /proc/self/mounts and reuses it.
func netnsCapMountScript() string {
	var tb textbuf.Buffer
	tb.Str("grep -qs ' ").Str(netnsCapDir).Str(" ' /proc/self/mounts").
		Str(" || mount -t tmpfs -o mode=0750,nodev tmpfs ").Str(netnsCapDir).
		Str("; awk -v dir=").Str(netnsCapDir).
		Str(" '$2 == dir { options = $4 } END { exit options ~ /(^|,)nosuid(,|$)/ }' /proc/self/mounts").
		Str(" || { echo \"qemu: ").Str(netnsCapDir).
		Str(" is mounted nosuid, so the kernel ignores the file capabilities set on ze there and the").
		Str(" per-test namespace daemon cannot program XFRM, nftables or interfaces: run umount ").
		Str(netnsCapDir).Str(" in the guest, then run again\" >&2; exit 1; }")
	return tb.String()
}

// netnsDevNodes are the device nodes the per-test namespace daemon opens
// that devtmpfs creates 0600 root: /dev/ppp (ppp.DevPPPSetup, for every L2TP
// and PPPoE session) and /dev/net/tun (openESPFormTUN, for every IPsec Child
// SA that receives UDP-encapsulated ESP). drivers/base/devtmpfs.c gives a
// node whose driver declares no mode 0600, and neither ppp nor tun declares
// one.
var netnsDevNodes = []string{"/dev/ppp", "/dev/net/tun"}

// netnsDevNodesScript answers the shell that lets the dropped user open each
// of netnsDevNodes, for both callers of the mode (prepareNetnsState and
// allTestsRun.prepareNamespace). A guest without one of the nodes leaves it
// alone: the tests that open it then fail on their own ENOENT.
//
// The per-test namespace daemon runs as netnsUID with the file capabilities
// runner.NetnsDaemonSetcap names, which hold no cap_dac_override, so a 0600
// root node refuses its open. Its PPPoE client failed DevPPPSetup after
// every PADS, sent PADT and redialed, so on Ze's own image
// pppoe-client-lcp-renegotiation timed out in its concentrator's LCP read;
// an IPsec install that cannot open /dev/net/tun is refused. A widened node
// persists for every local user until the device is recreated, so the script
// refuses unless /workspace is the 9p share only the throwaway QEMU guest
// mounts.
func netnsDevNodesScript() string {
	var tb textbuf.Buffer
	for i, node := range netnsDevNodes {
		if i > 0 {
			tb.Str("; ")
		}
		tb.Str("if [ -c ").Str(node).Str(" ]; then").
			Str(" grep -qs ' /workspace 9p ' /proc/mounts").
			Str(" || { echo \"qemu: refusing to chmod 0666 ").Str(node).
			Str(": this is not the QEMU guest (no 9p /workspace),").
			Str(" and the widened node would persist for every local user. Run: ./le test qemu all\" >&2; exit 1; };").
			Str(" chmod 0666 ").Str(node).Str("; fi")
	}
	return tb.String()
}

// netnsHarnessSource answers the le to copy into netnsCapDir, for both callers
// of the mode (prepareNetnsBinaries and allTestsRun.prepareNamespace). The
// suite's daemon runs as netnsUID, and a .ci whose plugin block runs
// "le test fixture ..." makes that daemon exec le by name. The only other le
// on its PATH is a link to the running le, which points into the checkout, and
// the checkout's root keeps the host owner's 0700 mode over 9p, so the dropped
// user could not reach it and /bin/sh answered "le: Permission denied"
// (pppoe-client-lcp-renegotiation). The copy is reachable through
// netnsCapDir's group, and it carries the daemons' file capabilities because
// such a fixture opens the AF_PACKET or netlink sockets the daemon itself
// needs: file capabilities, not the dropped user's empty ambient set, are what
// an exec under that user receives. NetnsFixtureSetcap additionally grants
// CAP_KILL for owned privileged children and CAP_SYS_PTRACE for direct procfs
// identity reads independent of guest account names.
//
// The copy is also what the suite runs (suiteExecutable): the .ci runner
// execs `le test peer` and every `le` exec head with its own file, as
// netnsUID, so a runner started from the checkout could start none of them.
func netnsHarnessSource() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", errors.New("the guest le does not know its own executable: " + err.Error())
	}
	return self, nil
}

// The environment the .ci runner reads to enter the mode.
//
// netnsUID is a number rather than a name on purpose: the guest is a live
// Alpine image whose passwd file this run does not edit, and the runner drops
// the daemon with setuid, which takes the number.
const (
	netnsModeKey   = "ZE_TEST_NETNS"
	netnsModeValue = "1"
	netnsUIDKey    = "ZE_TEST_UID"
	netnsGIDKey    = "ZE_TEST_GID"
	netnsUID       = "1000"
	netnsConfigKey = "ze.config.dir"
)

// The two commands the mode needs on the guest's PATH, from Alpine's `libcap`
// package. verifyNamespaces names the package in its refusal, because
// "setcap: not found" names the binary and a reader then has to guess which
// package carries it.
const (
	setcapCommand = "setcap"
	getcapCommand = "getcap"
	libcapPackage = "libcap"
)

// networkNamespace is where a suite's tests program the kernel.
//
// A named set rather than a bool, because the report carries the answer and a
// reader of `| json` needs the word rather than `true`. The zero value is
// unspecified and no suite may keep it: verifyNamespaces refuses a run whose
// table leaves one silent, so a suite added tomorrow states where it runs
// instead of inheriting the answer that cut the transport today.
type networkNamespace int

const (
	// namespaceUnspecified is the Go zero value and never a valid answer.
	namespaceUnspecified networkNamespace = iota
	// guestRoot is the guest's own network namespace, which is also where the
	// SSH transport that carries this run lives.
	guestRoot
	// perTest is a fresh network namespace for each test, entered by the .ci
	// runner before it spawns anything (enterTestNetns,
	// internal/test/runner/netns_linux.go). Nothing the test programs reaches
	// the transport, and ze runs as an ordinary user holding file capabilities.
	perTest
)

// String names the namespace for the report and for a refusal message.
func (n networkNamespace) String() string {
	switch n {
	case guestRoot:
		return "guest-root"
	case perTest:
		return "per-test"
	case namespaceUnspecified:
		return "unspecified"
	default:
		panic("BUG: invalid test network namespace")
	}
}

// verifyNamespaces refuses a suite that does not say which network namespace
// its tests run in. Resource checks apply to the selected suites only.
//
// The default is the one that cut the transport, so it is not a default. A row
// added without a Namespace is a decision nobody made, and this is where it is
// caught rather than an hour into a run.
func (a *allTestsRun) verifyNamespaces(suites []vmSuite) error {
	var silent []string
	for _, suite := range vmSuites {
		if suite.Namespace == namespaceUnspecified {
			silent = append(silent, suite.Name)
		}
	}
	if len(silent) > 0 {
		// The sentinel is WRAPPED rather than rendered into a new message: a
		// caller, and this package's own tests, ask errors.Is which refusal this
		// is, and a match on the text would break on any wording change.
		return fmt.Errorf("%w: %s", ErrNamespaceUnspecified, strings.Join(silent, ", "))
	}

	if !a.usesPerTestNamespace(suites) {
		return nil
	}
	for _, command := range []string{setcapCommand, getcapCommand} {
		if _, err := a.look(command); err != nil {
			var tb textbuf.Buffer
			return errors.New(tb.Str("qemu: ").Str(command).
				Str(" is not on the guest PATH, so the per-test network namespace suites cannot").
				Str(" hold their capabilities: add `packages \"").Str(libcapPackage).
				Str("\"` to the ./le test qemu run command line").String())
		}
	}
	return nil
}

// usesPerTestNamespace reports whether a selected suite needs the per-test
// network namespace. A skipped suite needs nothing.
func (a *allTestsRun) usesPerTestNamespace(suites []vmSuite) bool {
	for _, suite := range suites {
		if suite.Namespace != perTest {
			continue
		}
		if slices.Contains(a.Skip, suite.Name) {
			continue
		}
		return true
	}
	return false
}

// prepareNamespace gives the per-test namespace launcher what it needs: a
// capability-carrying copy of ze, ze-stripped and the running le on a
// filesystem that keeps an extended attribute, a state directory the
// dropped user owns, and the device nodes that user opens widened to it (netnsDevNodesScript).
//
// le is copied for the reasons netnsHarnessSource gives: the runner puts
// netnsCapDir on the daemon's PATH (it is ZE_BIN's directory), and without a
// copy there the dropped daemon's `le test fixture` plugin found only the shim
// link into the 0700 checkout and never started. The suite itself runs that
// copy too (suiteExecutable), so the peer and every `le` head it starts as
// the dropped user are the copy rather than the checkout's file.
//
// It is the same preparation ./le test qemu netns performs
// (prepareNetnsBinaries and prepareNetnsState, netns_linux.go). It runs as one
// child so the run has one exit code to judge and one command line to report.
func (a *allTestsRun) prepareNamespace(environ []string, suites []vmSuite) error {
	if !a.usesPerTestNamespace(suites) {
		return nil
	}

	harness, err := netnsHarnessSource()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNamespacePreparation, err)
	}
	// The grant is the runner's own declaration, so the caps= gate that
	// judges each test in this mode reads the set written here.
	capabilities, err := runner.NetnsDaemonSetcap()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNamespacePreparation, err)
	}
	fixtureCapabilities, err := runner.NetnsFixtureSetcap()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNamespacePreparation, err)
	}

	var tb textbuf.Buffer
	tb.Str("set -e").
		Str("; mkdir -p ").Str(netnsCapDir).
		Str("; ").Str(netnsCapMountScript()).
		Str("; chown 0:").Str(netnsUID).Byte(' ').Str(netnsCapDir).
		Str("; chmod 0750 ").Str(netnsCapDir).
		Str("; rm -rf ").Str(netnsStateDir).
		Str("; mkdir -p ").Str(netnsStateDir).
		Str("; chown ").Str(netnsUID).Byte(':').Str(netnsUID).Byte(' ').Str(netnsStateDir).
		Str("; chmod 0750 ").Str(netnsStateDir).
		Str("; ").Str(netnsDevNodesScript())
	for _, binary := range []struct{ name, source, capabilities string }{
		{zeName, a.workspacePath(a.ZeBin), capabilities},
		{zeStrippedName, a.workspacePath(a.StrippedBin), capabilities},
		{leName, harness, fixtureCapabilities},
	} {
		target := filepath.Join(netnsCapDir, binary.name)
		// rm first: cp onto a binary a previous run in the same guest still
		// executes fails with ETXTBSY, and the unlinked inode stays valid
		// for that run.
		tb.Str("; rm -f ").Str(target).
			Str("; cp ").Str(binary.source).Byte(' ').Str(target).
			Str("; chmod 0755 ").Str(target).
			Str("; ").Str(setcapCommand).Byte(' ').Str(binary.capabilities).Byte(' ').Str(target).
			Str("; ").Str(getcapCommand).Byte(' ').Str(target)
	}

	argv := []string{"sh", "-c", tb.String()}
	a.note(banner("per-test network namespace preparation"))
	if code := a.child(argv, environ); code != 0 {
		return fmt.Errorf("%w: exit %d", ErrNamespacePreparation, code)
	}
	return nil
}

// suiteEnvironment is what one suite's child is given: the run's environment,
// plus what the per-test network namespace launcher reads.
//
// The .ci runner enters the namespace itself, once for each test, and it does
// that only when ZE_TEST_NETNS is set and a non-root uid is named
// (netnsModeActive and netnsChildIDs,
// internal/test/runner/runner_exec_util.go). ze is then an ordinary user, so
// it takes its privileges from the capability copies prepareNamespace made and
// writes its state where that user can.
func (a *allTestsRun) suiteEnvironment(suite vmSuite, environ []string) []string {
	if suite.Namespace != perTest {
		return environ
	}
	suiteEnv := append([]string(nil), environ...)
	suiteEnv = setEnv(suiteEnv, netnsModeKey, netnsModeValue)
	suiteEnv = setEnv(suiteEnv, netnsUIDKey, netnsUID)
	suiteEnv = setEnv(suiteEnv, netnsGIDKey, netnsUID)
	suiteEnv = setEnv(suiteEnv, netnsConfigKey, netnsStateDir)
	suiteEnv = setEnv(suiteEnv, zeBinKey, filepath.Join(netnsCapDir, zeName))
	return setEnv(suiteEnv, strippedBinKey, filepath.Join(netnsCapDir, zeStrippedName))
}

// suiteExecutable is the le one suite's child runs: for a suite in the
// per-test namespace, the capability copy prepareNamespace made in
// netnsCapDir, and for any other suite, the shim link in BinDir.
//
// The choice reaches every le the suite starts, not only its first process.
// The .ci runner execs `le test peer`, every `le` exec head and its own PATH
// shim with its own file (ownExecutable, internal/test/runner/harness_exec.go),
// and in this namespace those children run as netnsUID. The shim link resolves
// into the checkout, whose root keeps the host owner's 0700 mode over 9p on a
// Mac, so a runner started through it failed every BGP test of the plugin
// suite at the peer's start with "fork/exec /workspace/tmp/qemu/linux-arm64/le:
// permission denied" (interface-errors-show). The suite's ZE_BIN and
// ZE_STRIPPED_BIN name netnsCapDir for the same reason (suiteEnvironment), and
// both the selected stress run and `test qemu netns` (runNetnsSuite) start the
// same copy.
func (a *allTestsRun) suiteExecutable(suite vmSuite) string {
	if suite.Namespace == perTest {
		return filepath.Join(netnsCapDir, leName)
	}
	return filepath.Join(a.BinDir, leName)
}
