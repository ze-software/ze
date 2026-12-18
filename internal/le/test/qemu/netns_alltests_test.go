package testqemu

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	testfunctional "github.com/ze-software/ze/internal/le/test/functional"
)

// VALIDATES: the suites that program the guest's network state run in a
// per-test network namespace, and their children are told to enter it.
// PREVENTS: the run cutting its own transport. `test qemu all` ran every suite in
// the guest ROOT namespace, test/firewall/firewall-nat-exclude.ci installs a
// nat prerouting chain there, and the run's own SSH session lives in it. The
// 2026-09-05 run died inside functional/firewall with ssh's exit 255, and the
// twelve suites, the unit pass, the installer phase and the integration phase
// that were still to come never ran and were never accounted for
// (plan/journal/gate-excludes-part-of-its-population.md).
//
// A guest is what would prove the namespace is really entered. Without one,
// what is provable here is the mapping and the environment the mapping
// produces: which suites are routed, that the routed child carries every
// variable the .ci runner reads before it will enter a namespace, and that a
// child NOT routed carries none of them. The launcher's own guest proof is
// `./le test qemu netns`, which asserts the guest root nft ruleset is byte
// identical before and after.

// perTestSuites is the set this run routes through the per-test namespace,
// stated here rather than read from vmSuites: a test that derives its
// expectation from the table under test agrees with any edit to it, including
// the edit that puts firewall back in the transport's namespace.
//
// ipsec is in it for the firewall incident's reason. A real-XFRM daemon whose
// `vpn ipsec unmatched` is unset installs the RFC 4301 catch-all DISCARD for
// in, out and fwd any-to-any, so in the guest root namespace it drops the run's
// own SSH session, which ends with ssh's exit 255 once ServerAliveInterval
// (run_exec.go) has gone unanswered.
//
// reload, static, ui and managed are in it because the 2026-12-07 nightly met
// the veths, dummies and routes earlier guest-root tests had left behind: the
// daemon's stop removes only the devices an owning plugin marked, never the
// ones its config declared (deleteOwnedDevicesOnStop,
// internal/component/iface/owned_bridge_link.go). plugin is in it because its
// own tests left most of those devices (zerd40, zerd41, zvmcap, zdd0); the
// tests of it that needed the guest root namespace declare their needs instead
// (TestThePluginTestsThatNeededTheGuestRootDeclareWhatTheirNamespaceNeeds).
//
// vrrp, bfd and dhcp are in it because the 2026-12-17 nightly met what they
// left: the vrrp fixtures' zept0 (192.0.2.251/24) made every 192.0.2.x peer of
// the BGP reactor and BFD integration tests look directly connected, and the
// 10.99.0.0/24 route that came with one dhcp test's 10.99.0.1/24 refused the
// next test its own route to that prefix.
var perTestSuites = []string{
	"plugin", "reload", "static", "ui", "managed", "firewall", "policy", "ospf", "ospfv3", "pppoe", "ipsec",
	"vrrp", "bfd", "dhcp",
}

// The mapping itself. An edit that moves a suite between namespaces has to
// change this line, which is the point.
func TestTheSuitesThatProgramTheGuestNetworkRunOutsideTheTransportsNamespace(t *testing.T) {
	for _, suite := range vmSuites {
		want := guestRoot
		if slices.Contains(perTestSuites, suite.Name) {
			want = perTest
		}
		if suite.Namespace != want {
			t.Errorf("suite %q runs in the %s namespace, want %s", suite.Name, suite.Namespace, want)
		}
	}

	// Every routed suite is a real one, so a rename cannot leave this list
	// naming a suite nothing runs.
	for _, name := range perTestSuites {
		if _, declared := testfunctional.SuiteNamed(name); !declared {
			t.Errorf("%q is routed through the per-test namespace and is not a declared suite", name)
		}
	}
}

// Every suite states where it runs. A row added without an answer is refused
// before the run starts, rather than inheriting the answer that cut the
// transport.
func TestASuiteThatDoesNotSayWhereItRunsIsRefused(t *testing.T) {
	run := vmFixture(t)
	rec := &recorder{}
	run.Run = rec.run

	silent := vmSuites[0]
	silent.Namespace = namespaceUnspecified
	restore := vmSuites[0]
	vmSuites[0] = silent
	defer func() { vmSuites[0] = restore }()

	err := run.verify()
	if err == nil {
		t.Fatal("a suite with no declared namespace was accepted")
	}
	if !errors.Is(err, ErrNamespaceUnspecified) {
		t.Errorf("the refusal is %v, want it to be ErrNamespaceUnspecified", err)
	}
	if !strings.Contains(err.Error(), silent.Name) {
		t.Errorf("the refusal is %q, want it to name the suite %q", err, silent.Name)
	}
}

// The routed child carries what the .ci runner reads. Without ZE_TEST_NETNS it
// never enters a namespace, and without a non-root uid it refuses to run at all
// (errNetnsNeedsUID, internal/test/runner/runner_exec_util.go), so both are
// asserted rather than one.
func TestARoutedSuiteChildIsToldToEnterItsOwnNamespace(t *testing.T) {
	run := vmFixture(t)
	rec := &recorder{}
	run.Run = rec.run
	run.Execute()

	routed := environmentOfSuite(t, rec, "firewall")
	for key, want := range map[string]string{
		netnsModeKey:   netnsModeValue,
		netnsUIDKey:    netnsUID,
		netnsGIDKey:    netnsUID,
		netnsConfigKey: netnsStateDir,
		zeBinKey:       netnsCapDir + "/" + zeName,
		strippedBinKey: netnsCapDir + "/" + zeStrippedName,
	} {
		if got := valueOf(routed, key); got != want {
			t.Errorf("the firewall child was given %s=%q, want %q", key, got, want)
		}
	}
}

// A suite that is NOT routed carries none of it. ze then runs as root in the
// guest namespace, which is what every suite outside perTestSuites expects.
func TestASuiteInTheGuestNamespaceIsToldNothingAboutNamespaces(t *testing.T) {
	run := vmFixture(t)
	rec := &recorder{}
	run.Run = rec.run
	run.Execute()

	plain := environmentOfSuite(t, rec, "encode")
	for _, key := range []string{netnsModeKey, netnsUIDKey, netnsGIDKey, netnsConfigKey} {
		if value := valueOf(plain, key); value != "" {
			t.Errorf("the encode child was given %s=%q, want it unset: a suite that does not need"+
				" a namespace must not run ze as a dropped user", key, value)
		}
	}
	if got := valueOf(plain, zeBinKey); strings.HasPrefix(got, netnsCapDir) {
		t.Errorf("the encode child was pointed at the capability copy %q", got)
	}
}

// VALIDATES: a suite in the per-test namespace runs the le copy in
// netnsCapDir, and a guest-root suite runs the shim link in BinDir.
// PREVENTS: a routed suite's runner started from the shim link, which resolves
// into the checkout. The runner execs `le test peer` and every `le` exec head
// with its own file, as the dropped user, and on a Mac the checkout's root is
// 0700 over 9p, so every BGP test of the plugin suite failed at the peer's
// start with "fork/exec /workspace/tmp/qemu/linux-arm64/le: permission denied".
func TestARoutedSuiteRunsTheLeCopyTheDroppedUserCanExec(t *testing.T) {
	run := vmFixture(t)
	rec := &recorder{}
	run.Run = rec.run
	run.Execute()

	copied := filepath.Join(netnsCapDir, leName)
	if got := commandOfSuite(t, rec, "firewall")[0]; got != copied {
		t.Errorf("the firewall suite runs %q, want the capability copy %q", got, copied)
	}
	shim := filepath.Join(run.BinDir, leName)
	if got := commandOfSuite(t, rec, "encode")[0]; got != shim {
		t.Errorf("the encode suite runs %q, want the shim link %q", got, shim)
	}
}

// VALIDATES: one selected draft of a per-test namespace suite, the route of
// `./le test qemu ci test test/draft/plugin/interface-errors-show.ci`, runs
// the le copy too.
// PREVENTS: the one-test route keeping the shim link while the whole run is
// fixed, which is where the permission-denied peer start was met.
func TestOneSelectedRoutedTestRunsTheLeCopy(t *testing.T) {
	run := vmFixture(t)
	run.Test = "test/draft/plugin/interface-errors-show.ci"
	writeFile(t, run.Workspace, run.Test, "cmd=foreground:seq=1:exec=ze doctor\n")
	rec := &recorder{}
	run.Run = rec.run
	if report, code := run.Execute(); code != 0 {
		t.Fatalf("a one-test run whose child answered 0 exited %d: %v", code, report.Failed)
	}
	argv := rec.calls[len(rec.calls)-1]
	if want := filepath.Join(netnsCapDir, leName); argv[0] != want {
		t.Errorf("the selected plugin test runs %q, want the capability copy %q", argv[0], want)
	}
}

// wantNetnsGrant is the setcap text the per-test namespace daemon must be
// given, written out rather than read from runner.NetnsDaemonSetcap, so a
// change to the declaration that drops a capability turns these tests red.
// cap_bpf is what the IPsec plugin's default application-override deny guard
// needs for BPF_MAP_CREATE; without it every XFRM test declaring
// caps=net-admin,bpf failed at stage Config with EPERM.
const wantNetnsGrant = "cap_net_admin,cap_net_raw,cap_net_bind_service,cap_bpf+ep"

// The capability copies are made before the first suite, and the run refuses to
// continue when that fails. A setcap on the 9p mount buys nothing, so the
// binaries are copied to the guest's own tmpfs first.
func TestTheCapabilityCopiesAreMadeBeforeTheFirstSuite(t *testing.T) {
	run := vmFixture(t)
	rec := &recorder{}
	run.Run = rec.run
	run.Execute()

	if len(rec.calls) == 0 {
		t.Fatal("the run emitted no command at all")
	}
	first := strings.Join(rec.calls[0], " ")
	for _, want := range []string{
		"sh -c",
		setcapCommand + " " + wantNetnsGrant + " " + netnsCapDir + "/" + zeName,
		setcapCommand + " " + wantNetnsGrant + " " + netnsCapDir + "/" + zeStrippedName,
		"chown 1000:1000 " + netnsStateDir,
	} {
		if !strings.Contains(first, want) {
			t.Errorf("the preparation command does not carry %q:\n  %s", want, first)
		}
	}
}

// The capability copies land on a tmpfs the preparation mounted itself, before
// the first setcap. gokrazy mounts the guest's /tmp nosuid, and exec ignores a
// file capability on a nosuid mount, so a copy on that /tmp ran as uid 1000
// with no capability and its XFRM install answered EPERM.
func TestTheCapabilityCopiesLandOnATmpfsThatHonorsFileCapabilities(t *testing.T) {
	run := vmFixture(t)
	rec := &recorder{}
	run.Run = rec.run
	run.Execute()

	if len(rec.calls) == 0 {
		t.Fatal("the run emitted no command at all")
	}
	first := strings.Join(rec.calls[0], " ")
	mount := strings.Index(first, "mount -t tmpfs -o mode=0750,nodev tmpfs "+netnsCapDir)
	if mount < 0 {
		t.Fatalf("the preparation mounts no tmpfs of its own on %s:\n  %s", netnsCapDir, first)
	}
	if strings.Contains(first[mount:strings.Index(first[mount:], ";")+mount], "nosuid") {
		t.Errorf("the preparation mounts %s nosuid, which drops every file capability:\n  %s", netnsCapDir, first)
	}
	if !strings.Contains(first, "nosuid(,|$)") {
		t.Errorf("the preparation does not refuse a nosuid mount already on %s:\n  %s", netnsCapDir, first)
	}
	setcap := strings.Index(first, setcapCommand+" ")
	if setcap < mount {
		t.Errorf("setcap runs before the tmpfs is mounted, so it marks the copies on the nosuid /tmp:\n  %s", first)
	}
}

// VALIDATES: the preparation copies the running le into the capability tmpfs
// with the daemons' capabilities, after that tmpfs is mounted and handed to the
// dropped user's group.
// PREVENTS: a per-test namespace daemon (uid 1000) exec'ing a plugin's
// `le test fixture ...` by name and finding only the shim link into the
// checkout, whose root keeps the host owner's 0700 mode. On Ze's own image
// pppoe-client-lcp-renegotiation logged "/bin/sh: le: Permission denied",
// its fixture never started, and the test timed out.
// METHOD: run the preparation against the recorder and read the one shell
// line it emits.
func TestTheCapabilityCopiesCarryTheHarnessTheDroppedDaemonExecs(t *testing.T) {
	run := vmFixture(t)
	rec := &recorder{}
	run.Run = rec.run
	run.Execute()

	if len(rec.calls) == 0 {
		t.Fatal("the run emitted no command at all")
	}
	first := strings.Join(rec.calls[0], " ")
	self, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	target := netnsCapDir + "/" + leName
	copyLine := "cp " + self + " " + target
	copyAt := strings.Index(first, copyLine)
	if copyAt < 0 {
		t.Fatalf("the preparation does not copy the running le to %s, so the dropped daemon"+
			" cannot exec `le` by name:\n  %s", target, first)
	}
	if !strings.Contains(first, "chmod 0755 "+target) {
		t.Errorf("the le copy is not made executable by every user:\n  %s", first)
	}
	const fixtureGrant = "cap_net_admin,cap_net_raw,cap_net_bind_service,cap_bpf,cap_kill,cap_sys_ptrace+ep"
	if !strings.Contains(first, setcapCommand+" "+fixtureGrant+" "+target) {
		t.Errorf("the le copy does not carry the daemons' capabilities, so a fixture it runs"+
			" as the dropped user cannot open its packet socket:\n  %s", first)
	}
	for _, before := range []string{
		"mount -t tmpfs -o mode=0750,nodev tmpfs " + netnsCapDir,
		"chown 0:" + netnsUID + " " + netnsCapDir,
	} {
		at := strings.Index(first, before)
		if at < 0 {
			t.Fatalf("the preparation does not carry %q:\n  %s", before, first)
		}
		if at > copyAt {
			t.Errorf("%q runs after the le copy, so the copy lands where the dropped user"+
				" cannot reach it or the mount hides it:\n  %s", before, first)
		}
	}
}

// VALIDATES: the whole-suite preparation lets the dropped daemon open /dev/ppp,
// as the focused `./le test qemu netns` preparation does, and only inside the
// QEMU guest whose /workspace is the 9p share.
// PREVENTS: a per-test namespace daemon (uid 1000, holding cap_net_admin,
// cap_net_raw and cap_net_bind_service but not cap_dac_override) failing
// DevPPPSetup on the 0600 root /dev/ppp devtmpfs creates. The PPPoE client
// then sent PADT and redialed after every PADS, so on Ze's own image
// pppoe-client-lcp-renegotiation and dns-source-router-follows-lease timed out
// in their concentrator's LCP read with "context deadline exceeded".
// METHOD: run the preparation against the recorder and read the one shell
// line it emits.
func TestThePreparationLetsTheDroppedDaemonOpenDevPPP(t *testing.T) {
	run := vmFixture(t)
	rec := &recorder{}
	run.Run = rec.run
	run.Execute()

	if len(rec.calls) == 0 {
		t.Fatal("the run emitted no command at all")
	}
	first := strings.Join(rec.calls[0], " ")
	widen := strings.Index(first, "chmod 0666 /dev/ppp")
	if widen < 0 {
		t.Fatalf("the preparation leaves /dev/ppp 0600, so the dropped daemon cannot open it"+
			" and every PPPoE client session ends after PADS:\n  %s", first)
	}
	guard := strings.Index(first, "' /workspace 9p ' /proc/mounts")
	if guard < 0 {
		t.Fatalf("the preparation widens /dev/ppp without first checking it runs in the QEMU"+
			" guest, where the widened node dies with the VM:\n  %s", first)
	}
	if guard > widen {
		t.Errorf("the QEMU guest check runs after the chmod, so it guards nothing:\n  %s", first)
	}
}

// VALIDATES: the whole-suite preparation lets the dropped daemon open
// /dev/net/tun, and widens it only after checking, within the node's own
// step, that it runs in the QEMU guest whose /workspace is the 9p share.
// PREVENTS: a per-test namespace daemon (uid 1000, no cap_dac_override)
// failing to open the 0600 root /dev/net/tun devtmpfs creates, which refuses
// every IPsec Child SA that receives UDP-encapsulated ESP (openESPFormTUN).
// METHOD: run the preparation against the recorder and read the one shell
// line it emits.
func TestThePreparationLetsTheDroppedDaemonOpenDevNetTUN(t *testing.T) {
	run := vmFixture(t)
	rec := &recorder{}
	run.Run = rec.run
	run.Execute()

	if len(rec.calls) == 0 {
		t.Fatal("the run emitted no command at all")
	}
	first := strings.Join(rec.calls[0], " ")
	step := strings.Index(first, "if [ -c /dev/net/tun ]")
	if step < 0 {
		t.Fatalf("the preparation has no step for /dev/net/tun, so the dropped daemon cannot open it"+
			" and every UDP-encapsulated Child SA is refused:\n  %s", first)
	}
	widen := strings.Index(first[step:], "chmod 0666 /dev/net/tun")
	if widen < 0 {
		t.Fatalf("the /dev/net/tun step never widens the node:\n  %s", first)
	}
	guard := strings.Index(first[step:], "' /workspace 9p ' /proc/mounts")
	if guard < 0 || guard > widen {
		t.Errorf("the /dev/net/tun step widens the node before checking it runs in the QEMU guest:\n  %s", first)
	}
}

// A guest without libcap cannot give ze its capabilities, and the run says so
// before it boots through an hour of suites that would each fail on it.
func TestAGuestWithoutSetcapIsRefusedBeforeAnythingRuns(t *testing.T) {
	run := vmFixture(t)
	rec := &recorder{}
	run.Run = rec.run
	run.Look = func(name string) (string, error) {
		if name == setcapCommand {
			return "", errors.New("executable file not found in $PATH")
		}
		return "/usr/sbin/" + name, nil
	}

	_, code := run.Execute()
	if code == 0 {
		t.Fatal("a guest with no setcap started the run")
	}
	if len(rec.calls) != 0 {
		t.Errorf("%d children ran before the refusal, want 0", len(rec.calls))
	}
}

// Skipping every routed suite needs no preparation and no libcap. The tight
// loop that skips them must not be blocked by a package it will not use.
func TestARunThatSkipsEveryRoutedSuiteNeedsNoCapabilities(t *testing.T) {
	run := vmFixture(t)
	run.Skip = append(append([]string(nil), run.Skip...), perTestSuites...)
	rec := &recorder{}
	run.Run = rec.run
	run.Look = func(string) (string, error) { return "", errors.New("executable file not found in $PATH") }

	_, code := run.Execute()
	if code != 0 {
		t.Fatalf("a run that skips every routed suite exited %d", code)
	}
	for _, call := range rec.calls {
		if strings.Contains(strings.Join(call, " "), setcapCommand) {
			t.Errorf("the run prepared capabilities it does not need: %s", strings.Join(call, " "))
		}
	}
}

// environmentOfSuite answers the environment the child of one suite was given.
func environmentOfSuite(t *testing.T, rec *recorder, suite string) []string {
	t.Helper()
	for i, call := range rec.calls {
		if slices.Contains(call, suite) {
			return rec.envs[i]
		}
	}
	t.Fatalf("no child ran for suite %q", suite)
	return nil
}

// commandOfSuite answers the command line of the child that ran one suite.
func commandOfSuite(t *testing.T, rec *recorder, suite string) []string {
	t.Helper()
	for _, call := range rec.calls {
		if slices.Contains(call, suite) {
			return call
		}
	}
	t.Fatalf("no child ran for suite %q", suite)
	return nil
}

// valueOf answers one variable of an environment block, or the empty string.
func valueOf(environ []string, key string) string {
	prefix := key + "="
	for _, entry := range environ {
		if value, ok := strings.CutPrefix(entry, prefix); ok {
			return value
		}
	}
	return ""
}

// The dropped user has to exec through the shim directory. A root-only one
// answers ze's plugin relay with "Permission denied", the plugin never starts,
// and the test times out naming neither the directory nor the user.
func TestTheShimDirectoryIsTraversableByTheDroppedUser(t *testing.T) {
	run := vmFixture(t)
	if err := os.MkdirAll(run.BinDir, 0o700); err != nil {
		t.Fatalf("pre-create the shim directory: %v", err)
	}
	if err := run.shim(); err != nil {
		t.Fatalf("shim: %v", err)
	}

	info, err := os.Stat(run.BinDir)
	if err != nil {
		t.Fatalf("stat the shim directory: %v", err)
	}
	if info.Mode().Perm()&0o005 != 0o005 {
		t.Errorf("the shim directory is %v, want it readable and traversable by every user:"+
			" a suite in a per-test namespace execs the daemon copies in it as uid %s", info.Mode().Perm(), netnsUID)
	}
}
