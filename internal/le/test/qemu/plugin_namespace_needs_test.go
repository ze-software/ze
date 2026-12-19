// Design: docs/architecture/testing/qemu-integration.md -- the suites that do not run in the guest root namespace.

package testqemu

import (
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/test/runner"
)

// pluginNamespaceNeeds is every plugin test that once needed the guest root
// namespace, with what it now declares for its per-test one. Written out
// rather than searched for, so a declaration dropped from one of these files
// turns this test red instead of shrinking the population it checks.
var pluginNamespaceNeeds = []struct {
	path       string
	conntrack  bool
	rootDaemon bool
	why        string
}{
	{
		path: "test/plugin/ddos-detect-characterize.ci", conntrack: true,
		why: "characterization reads the conntrack recent-flow ring, which fills only in a namespace with accounting on and a ct hook registered",
	},
	{
		path: "test/plugin/ddos-incident-confidence.ci", conntrack: true,
		why: "its confidence comes from the same recent-flow ring",
	},
	{
		path: "test/plugin/privilege-drop-keeps-capabilities.ci", rootDaemon: true,
		why: "exec=ze start must start as root to prove its drop to sshd; a ze started as ZE_TEST_UID never drops",
	},
	{
		path: "test/plugin/privilege-drop-disk-store-and-plugins.ci", rootDaemon: true,
		why: "its env step starts ze as root to prove its drop to sshd, and its setup step gives files away (chown) in the runner's own work directory",
	},
	{
		path: "test/plugin/storage-ntp-restart.ci", rootDaemon: true,
		why: "its fixture starts ze as root to set the clock (caps=sys-time), a capability the dropped daemon's grant lacks",
	},
	{path: "test/plugin/doctor-icmp-probe-missing.ci", rootDaemon: true, why: clampedPathNeedsRoot},
	{path: "test/plugin/ping-do-not-fragment-reports-mtu.ci", rootDaemon: true, why: clampedPathNeedsRoot},
	{path: "test/plugin/ping-do-not-fragment-unprivileged.ci", rootDaemon: true, why: clampedPathNeedsRoot},
	{path: "test/plugin/linklocal-only-multihop-withdraw.ci", rootDaemon: true, why: clampedPathNeedsRoot},
	{path: "test/plugin/show-mtu-host.ci", rootDaemon: true, why: clampedPathNeedsRoot},
	{path: "test/plugin/show-mtu-json.ci", rootDaemon: true, why: clampedPathNeedsRoot},
	{path: "test/plugin/show-mtu-exhaustive.ci", rootDaemon: true, why: clampedPathNeedsRoot},
	{path: "test/plugin/show-mtu-ike-probe.ci", rootDaemon: true, why: clampedPathNeedsRoot},
	{path: "test/plugin/show-mtu-oversized-tunnels.ci", rootDaemon: true, why: clampedPathNeedsRoot},
	{path: "test/plugin/show-mtu-no-ipsec-component.ci", rootDaemon: true, why: clampedPathNeedsRoot},
	{path: "test/plugin/show-mtu-non-ipsec-tunnels.ci", rootDaemon: true, why: clampedPathNeedsRoot},
	{path: "test/plugin/adj-rib-in-replay-rfc2545-next-hop.ci", rootDaemon: true, why: clampedPathNeedsRoot},
	{path: "test/plugin/rfc2545-condition-flip-forked-adj-rib-in.ci", rootDaemon: true, why: clampedPathNeedsRoot},
	{path: "test/plugin/rfc2545-condition-flip-readvertise.ci", rootDaemon: true, why: clampedPathNeedsRoot},
	{path: "test/plugin/rfc2545-joint-subnet.ci", rootDaemon: true, why: clampedPathNeedsRoot},
	{path: "test/plugin/rfc2545-third-party-linklocal.ci", rootDaemon: true, why: clampedPathNeedsRoot},
	{path: "test/plugin/scoped-peer-prefix-refresh.ci", rootDaemon: true, why: clampedPathNeedsRoot},
}

// clampedPathNeedsRoot is why the tests of the plugin/clamped-path and
// plugin/isolated-netns fixtures, and those of the RFC 2545 next-hop and
// scoped-peer fixtures, keep the runner's root: the fixture creates
// named network namespaces (CAP_SYS_ADMIN and a bind mount under /var/run/netns)
// and then starts ze in one of them, and a helper dropped to ZE_TEST_UID can do neither.
const clampedPathNeedsRoot = "its fixture creates named network namespaces and starts ze in them, which needs root"

// VALIDATES: the plugin suite runs per test, and each plugin test that needed
// the guest root namespace declares, through the runner's own parser, what its
// per-test namespace must give it: conntrack provisioning or a root daemon.
// PREVENTS: moving the plugin suite into per-test namespaces while the ddos
// recent-flow tests read an untracked namespace, the privilege-drop tests
// start a ze that is already dropped and so never drops, or a clamped-path or
// isolated-netns fixture runs as the test user and cannot create its namespaces.
func TestThePluginTestsThatNeededTheGuestRootDeclareWhatTheirNamespaceNeeds(t *testing.T) {
	plugin, found := vmSuiteNamed("plugin")
	if !found {
		t.Fatal("vmSuites has no plugin row")
	}
	if plugin.Namespace != perTest {
		t.Fatalf("the plugin suite runs in the %s namespace, want %s", plugin.Namespace, perTest)
	}

	root := filepath.Join("..", "..", "..", "..")
	for _, need := range pluginNamespaceNeeds {
		t.Run(filepath.Base(need.path), func(t *testing.T) {
			suite, err := vmSuiteFor(need.path)
			if err != nil {
				t.Fatalf("vmSuiteFor(%s): %v", need.path, err)
			}
			if suite.Name != plugin.Name {
				t.Fatalf("%s runs in suite %q, want %q", need.path, suite.Name, plugin.Name)
			}
			record, err := runner.ParseCIFile(filepath.Join(root, need.path))
			if err != nil {
				t.Fatalf("ParseCIFile(%s): %v", need.path, err)
			}
			if record.NetnsConntrack != need.conntrack {
				t.Errorf("%s: NetnsConntrack = %v, want %v (option=netns-conntrack): %s",
					need.path, record.NetnsConntrack, need.conntrack, need.why)
			}
			if record.NetnsRootDaemon != need.rootDaemon {
				t.Errorf("%s: NetnsRootDaemon = %v, want %v (option=needs-linux:...:daemon=root): %s",
					need.path, record.NetnsRootDaemon, need.rootDaemon, need.why)
			}
		})
	}
}

// vmSuiteNamed answers the vmSuites row of one suite.
func vmSuiteNamed(name string) (vmSuite, bool) {
	for _, suite := range vmSuites {
		if suite.Name == name {
			return suite, true
		}
	}
	return vmSuite{}, false
}
