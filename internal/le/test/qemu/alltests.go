// Design: docs/architecture/testing/qemu-integration.md -- what the VM proves
// Related: alltests_report.go -- what one whole run answers
// Related: alltests_tally.go -- how many tests a suite actually executed
// Related: alltests_unit.go -- which packages the unit phase runs
// Related: netns.go -- which suites run outside the transport's namespace
// Related: actions.go -- the verb that reaches this run
//
// alltests.go is the whole ze test suite, run INSIDE the QEMU Linux VM.
//
// It runs inside Ze's own guest system, with the main checkout mounted at
// /workspace and explicit caches and prebuilt daemon binaries. The native
// action prepares namespace capabilities and the guest's conntrack flow source
// before starting suites; it does not assume a legacy distribution bootstrap
// enabled accounting or installed tracking hooks. It then runs every phase and
// reports which phases failed.
//
// Four phases run. The functional suites use concurrency that an 8-vCPU VM can
// carry, rather than the concurrency that a build host can carry. The unit phase
// runs the packages this guest adds something to, which are those holding a
// Linux-only test file (guestUnitPackages, alltests_unit.go). The
// installer tests are behind ze_installer, a personality tag no other phase's
// tag set names, so nothing else in the tree compiles them. The integration
// tests are the VM's whole reason for existing. They exercise netlink sockets, nftables, fib
// and procfs code paths that need a real kernel.
//
// THE SUITE LIST IS CHECKED AGAINST THE ONE THE REPOSITORY DECLARES. A run whose
// list has a hole refuses to start. The retired shell helper had 25 hand-written
// lines while the repository declared 29 suites, so runner, flow-export, vpp,
// and web never executed in the VM
// (plan/journal/gate-excludes-part-of-its-population.md, 2026-08-26).
package testqemu

import (
	"context"
	"debug/elf"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/gaterun"
	"github.com/ze-software/ze/internal/le/job"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	"github.com/ze-software/ze/internal/le/population"
	"github.com/ze-software/ze/internal/le/runlog"
	testfunctional "github.com/ze-software/ze/internal/le/test/functional"
	testintegrationspec "github.com/ze-software/ze/internal/le/test/integration/spec"
	teststressrepro "github.com/ze-software/ze/internal/le/test/stressrepro"
	"github.com/ze-software/ze/internal/test/ext4fixture"
	"github.com/ze-software/ze/internal/test/runner"
)

// The guest uses fixed paths. The repository arrives on a 9p mount at a known
// place. The binary shim is a VM-local directory because some UI tests exec
// `ze-stripped` through PATH. The build and guest command use this one path.
const (
	GuestWorkspace = "/workspace"
	guestBinDir    = "/tmp/ze-qemu-bin"
)

// These defaults belong to the native guest action. The host passes explicit
// values when it needs a different concurrency or skip set. No suite cap is
// declared here: each suite's cap derives from its functional budget
// (suiteTimeout, alltests_deadline.go), unless ZE_QEMU_SUITE_TIMEOUT names one.
const (
	defaultParallel = "4"
	defaultSkip     = functionalWeb
)

// functionalWeb is the one suite skipped by default: it drives a browser
// through agent-browser, which the guest does not carry.
const functionalWeb = "web"

// The stable names the shim and the capability copies carry. A tool dispatches
// on its basename, so these are what a test execs through PATH and what ZE_BIN
// and ZE_STRIPPED_BIN name.
const (
	zeName             = "ze"
	zeStrippedName     = "ze-stripped"
	zeStrippedFlowName = "ze-stripped-flow"
)

// The environment every child is given.
const (
	repoRootKey    = "ZE_REPO_ROOT"
	noBuildKey     = runner.EnvNoBuild
	inVMKey        = "ZE_QEMU"
	zeBinKey       = "ZE_BIN"
	strippedBinKey = "ZE_STRIPPED_BIN"
	// strippedFlowBinKey names ze-stripped-flow, the third daemon
	// testfunctional.PrepareGuest builds (the flow features without ze_bgp).
	strippedFlowBinKey = "ZE_STRIPPED_FLOW_BIN"
	pathKey            = "PATH"
)

// The needs-linux selection.
//
// linuxOnlyKey is the variable the .ci runner reads to skip every test that
// carries no `option=needs-linux` marker (parseAndAdd,
// internal/test/runner/record_parse.go). The filter therefore lives in the
// runner and the run only says which population it wants. linuxOnlySelection
// is how a caller asks for it, and how the report records that it was asked
// for.
const (
	linuxOnlyKey       = "ZE_QEMU_LINUX_ONLY"
	linuxOnlyValue     = "1"
	linuxOnlySelection = "needs-linux"
)

// bgpVerb is the le test subcommand the four BGP suites run under. It is the
// same word internal/le/test/functional spells for the same reason.
const bgpVerb = "bgp"

// tagsFlag is the go command's build-tag selector. Three phases pass one, and
// they deliberately pass different sets: the unit and integration phases carry
// the feature manifest's, and the installer phase carries the initrd's own.
const tagsFlag = "-tags"

// allTests is the le test flag that selects every .ci of a suite. It is the
// same word internal/le/test/functional spells for the same reason.
const allTests = "--all"

// Names reused by the guest suite plan and health checks. OSPF uses netnsOSPF.
const (
	guestL2TP  = "l2tp"
	guestISIS  = "isis"
	guestIPsec = "ipsec"
	guestWire  = "wire"
)

// The concurrency a suite takes. An empty value is the run's own, and takeNoP
// is the suite whose default lives in its own command.
const (
	scaledConcurrency = ""
	serial            = "1"
	takeNoP           = "-"
)

// vmSuite is one functional suite as the VM runs it. It specifies what to pass
// to ze-test, the concurrency to use, and the network namespace its tests get.
//
// The ARGUMENTS are stated here rather than derived from testfunctional.Suites.
// The two intentionally disagree. This VM runs several suites serially that a
// build host runs in parallel, and all suites share one kernel. The COMPLETENESS
// of this list IS derived from that table. This is the property that a
// hand-written list cannot have (verifySuiteCoverage).
type vmSuite struct {
	Name        string
	Args        []string
	Concurrency string
	// Namespace is the network namespace this suite's tests run in. Every row
	// states it, and namespaceUnspecified is refused before the run starts.
	Namespace networkNamespace
	// Why records why a suite does not use the run's concurrency, or why it does
	// not run in the guest root namespace. It also records why a suite is in
	// this list when it gates nowhere else.
	Why string
	// Only is the stem of the one test a `test qemu all test` run selects, empty
	// for a whole-suite row. It is not part of Args because the runner reads
	// its flags up to the first test name: suiteCommand puts it after them.
	Only string
}

// vmSuites is every functional suite, in the ORDER the VM runs them.
//
// ipsec once had to run before the IGP suites, because
// test/ipsec/ipsec-teardown-leaves-nothing.ci asserts that the XFRM state and
// policy tables are EMPTY after its daemons stop and the RFC 4552 tests in
// test/ospfv3 program XFRM of their own. Both suites now run in a per-test
// namespace, and each namespace holds its own XFRM tables, so that order no
// longer carries the assertion; it is kept as it was.
// enumeration: exempt (these are functional test suite names, not plugin names; the list being hand-written is its own defect, recorded in plan/journal/plugin-list-hardcoded.md)
var vmSuites = []vmSuite{
	{Name: "encode", Args: []string{bgpVerb, "encode", allTests}, Concurrency: scaledConcurrency, Namespace: guestRoot},
	{
		Name: "plugin", Args: []string{bgpVerb, "plugin", allTests}, Concurrency: scaledConcurrency, Namespace: perTest,
		Why: "its tests' own config declares veths and dummies (zerd40, zerd41, zvmcap, zdd0) that the" +
			" daemon's stop does not remove, and in the guest root namespace they answered for later" +
			" suites' routing reads (2026-12-07). The tests that needed that namespace declare what" +
			" they need in their own: option=netns-conntrack for the conntrack recent-flow ring," +
			" daemon=root for a ze that must start as root",
	},
	{Name: "parse", Args: []string{bgpVerb, "parse", allTests}, Concurrency: scaledConcurrency, Namespace: guestRoot},
	{Name: "decode", Args: []string{bgpVerb, "decode", allTests}, Concurrency: scaledConcurrency, Namespace: guestRoot},
	{
		Name: "reload", Args: []string{bgpVerb, "reload", allTests}, Concurrency: serial, Namespace: perTest,
		Why: "each test asserts on the whole routing table, so a device or route an earlier suite left" +
			" in the guest root namespace answered for it (fib-dummy-reload-add, 2026-12-07); a fresh" +
			" namespace holds only what its own test made. Serial as on the host",
	},
	{
		Name: "static", Args: []string{"static", allTests}, Concurrency: serial, Namespace: perTest,
		Why: "every test programs kernel routes through netlink and reads the table back, so a veth" +
			" or route an earlier suite left in the guest root namespace answered for it" +
			" (static-kernel-weighted-multipath, 2026-12-07), and its own named-table devices" +
			" leaked into later suites. Serial for firewall's reason",
	},
	{
		Name: "ui", Args: []string{"ui", allTests}, Concurrency: scaledConcurrency, Namespace: perTest,
		Why: "init-start-cli-answers met the devices and routes the plugin suite left in the guest" +
			" root namespace (2026-12-07). Every process of a test runs as ZE_TEST_UID there," +
			" the le fixtures and the ze-stripped-flow they start included, unless it declares daemon=root",
	},
	{
		Name: "editor", Args: []string{"editor"}, Concurrency: takeNoP, Namespace: guestRoot,
		Why: "the .et editor suite takes the runner's own default",
	},
	{
		Name: "managed", Args: []string{"managed", allTests}, Concurrency: serial, Namespace: perTest,
		Why: "reload's reason: a fresh namespace holds only the routes its own test made. Serial as" +
			" on the host",
	},
	{Name: guestL2TP, Args: []string{guestL2TP, allTests}, Concurrency: scaledConcurrency, Namespace: guestRoot},
	{
		Name: netnsPPPoE, Args: []string{netnsPPPoE, allTests}, Concurrency: scaledConcurrency, Namespace: perTest,
		Why: "its netns-link fixtures provision veth-bng and veth-sub and need NET_ADMIN and NET_RAW" +
			" in a fresh namespace for each test",
	},
	{
		Name: "firewall", Args: []string{"firewall", allTests}, Concurrency: serial, Namespace: perTest,
		Why: "firewall-nat-exclude installs a nat prerouting chain, and in the guest root namespace" +
			" that chain sits under the SSH transport carrying the run: the 2026-09-05 run died there" +
			" with ssh's own exit 255 and every later phase went unaccounted. Serial because the" +
			" launcher has only ever been exercised one test at a time (./le test qemu netns)",
	},
	{
		Name: "policy", Args: []string{"policy", allTests}, Concurrency: serial, Namespace: perTest,
		Why: "it programs ip rules and a deterministic fwmark (marks.go) that reach every packet in" +
			" the namespace they are installed in, the transport's included. Serial for firewall's reason",
	},
	{
		Name: guestIPsec, Args: []string{guestIPsec, allTests}, Concurrency: serial, Namespace: perTest,
		Why: "a real-XFRM daemon that leaves `vpn ipsec unmatched` unset installs the RFC 4301" +
			" catch-all DISCARD for in, out and fwd any-to-any (installUnmatched), and in the guest" +
			" root namespace that drops the SSH transport carrying the run: ssh exits 255 once its" +
			" keepalives go unanswered. Each namespace also holds its own XFRM tables, so the teardown" +
			" test's empty-table read sees only its own daemons. Serial for firewall's reason",
	},
	{Name: installerName, Args: []string{"install", allTests}, Concurrency: scaledConcurrency, Namespace: guestRoot},
	{Name: "appliance", Args: []string{"appliance", allTests}, Concurrency: scaledConcurrency, Namespace: guestRoot},
	{Name: "ldp", Args: []string{"ldp", allTests}, Concurrency: scaledConcurrency, Namespace: guestRoot},
	{Name: "rsvpte", Args: []string{"rsvpte", allTests}, Concurrency: scaledConcurrency, Namespace: guestRoot},
	{Name: guestISIS, Args: []string{guestISIS, allTests}, Concurrency: scaledConcurrency, Namespace: guestRoot},
	{
		Name: netnsOSPF, Args: []string{netnsOSPF, allTests}, Concurrency: scaledConcurrency, Namespace: perTest,
		Why: "its tests declare option=netns-link and provision eth0, eth1, nbma0 and ptmp0. The" +
			" runner SKIPS a netns-link test outside this mode (applyNetnsLinkGate), so eight of them" +
			" executed in no VM phase, and creating those names in the guest root namespace is the" +
			" one thing the mode exists to prevent",
	},
	{
		Name: "ospfv3", Args: []string{"ospfv3", allTests}, Concurrency: scaledConcurrency, Namespace: perTest,
		Why: "three netns-link tests, skipped outside this mode for ospf's reason",
	},
	{
		Name: "vrrp", Args: []string{"vrrp", allTests}, Concurrency: scaledConcurrency, Namespace: perTest,
		Why: "every VRRP test that boots a daemon can only run here: the iface plugin fails its" +
			" Config stage on darwin, so no VRRP runtime surface exists on the dev machine. Per" +
			" test, because its fixtures leave zept0 with 192.0.2.251/24: in the guest root" +
			" namespace the integration phase then read each 192.0.2.x BGP and BFD peer as" +
			" directly connected (TestRFC5882AuthJoinDifferentAuthRefused, 2026-12-17)",
	},
	{
		Name: "bfd", Args: []string{"bfd", allTests}, Concurrency: scaledConcurrency, Namespace: perTest,
		Why: "RFC 5881 and 5883 fix the BFD ports, so every daemon in this suite binds the same" +
			" wildcard 3784/3785 tuple: a namespace of its own is where a test finds them free." +
			" On a host with no such namespace the tests still partition themselves with" +
			" option=exclusive:group=bfd-ports",
	},
	{
		Name: "dhcp", Args: []string{"dhcp", allTests}, Concurrency: scaledConcurrency, Namespace: perTest,
		Why: "its server tests address veths from one range, so in the guest root namespace the" +
			" 10.99.0.1/24 dhcpserver-request-states leaves on zedhreq, and the 10.99.0.0/24 route the" +
			" kernel adds with it, refused dhcpserver-relay-only-subnet its own route to 10.99.0.0/24" +
			" through zedhrel with `file exists` (2026-12-17)",
	},
	{Name: "l2tp-wire", Args: []string{guestWire, guestL2TP, allTests}, Concurrency: scaledConcurrency, Namespace: guestRoot},
	{Name: "isis-wire", Args: []string{guestWire, guestISIS, allTests}, Concurrency: scaledConcurrency, Namespace: guestRoot},
	{Name: "ospf-wire", Args: []string{guestWire, netnsOSPF, allTests}, Concurrency: scaledConcurrency, Namespace: guestRoot},
	{
		Name: "traffic", Args: []string{"traffic", allTests}, Concurrency: serial, Namespace: guestRoot,
		Why: "the needs-linux qdisc tests mutate shared kernel qdisc state on eth0, which is the" +
			" transport's own interface: they shape it and none of them drops a packet",
	},
	{
		Name: functionalWeb, Args: []string{functionalWeb, allTests}, Concurrency: scaledConcurrency,
		Namespace: guestRoot,
		Why: "browser-driven, so the default skip list holds it. It is LISTED rather than omitted," +
			" because a suite nobody lists is a suite nobody notices has stopped running",
	},
	{
		Name: "runner", Args: []string{"runner", allTests}, Concurrency: scaledConcurrency, Namespace: guestRoot,
		Why: "a GATING suite the hand-written list left out entirely, so it ran in no VM phase" +
			" (2026-08-26)",
	},
	{
		Name: "flow-export", Args: []string{"flow-export", allTests}, Concurrency: serial, Namespace: guestRoot,
		Why: "sFlow, NetFlow v9 and IPFIX export need the Linux daemon and, for packet sampling," +
			" CAP_NET_ADMIN. Serial, because the tests share one collector port range",
	},
	{
		Name: "vpp", Args: []string{"vpp", allTests}, Concurrency: takeNoP, Namespace: guestRoot,
		Why: "the VPP stub. It carries no -p because its serial default lives in the command itself",
	},
	{
		Name: "container", Args: []string{"container", allTests}, Concurrency: serial, Namespace: guestRoot,
		Why: "every test creates control groups under /sys/fs/cgroup/ze-container and mounts under" +
			" /run/ze-container, which the tests share, and needs root with CAP_SYS_ADMIN, which the" +
			" guest root namespace holds",
	},
}

// excludedSuites names any declared suite the VM must NOT run, and why.
//
// A suite left out of the run needs a reason that a reader can check, not an
// omission. `web` is not here. It is listed above and held by the default skip
// list. An operator who empties that list gets it.
//
// TestEveryDeclaredSuiteIsEitherRunOrExcluded refuses an entry for a suite
// vmSuites runs, and one for a suite no longer declared.
var excludedSuites = map[string]string{
	"smoke": "it builds its own race-instrumented ze before the first case (BuildRaceDUT," +
		" internal/le/test/smoke/build.go: go build -race with CGO_ENABLED=1), and the guest" +
		" carries no C compiler, which the race detector needs (unitPhase runs without -race" +
		" for the same reason). It gates on the host instead: the functional gating run calls" +
		" `./le test smoke run` (Gating, internal/le/test/functional/suites.go), and on a Linux" +
		" host its option=needs-linux fixtures execute rather than skip" +
		" (docs/architecture/testing/smoke-run.md)",
}

// integrationPackages are the linux-only test packages, the same set
// `./le test qemu all` names.
var integrationPackages = []string{
	// The doctor's integration test is internal/component/doctor
	// (checks_integration_linux_test.go). This entry once read ./cmd/ze/doctor,
	// a directory that does not exist, and every run reported
	// `FAIL ./cmd/ze/doctor [setup failed]` while the check never executed.
	"./internal/component/doctor/...",
	"./internal/component/host/...",
	"./internal/component/iface/...",
	"./internal/component/vpp",
	"./internal/component/config/storage",
	"./internal/component/config/system/...",
	"./internal/core/routewatch/...",
	"./internal/core/network/...",
	"./internal/component/bgp/reactor/...",
	"./internal/component/bfd",
	"./internal/plugins/fib/kernel/...",
	"./internal/plugins/kernel",
	"./internal/component/firewall",
	"./internal/plugins/firewall/nft/...",
	"./internal/plugins/firewall/vpp/...",
	"./internal/plugins/traffic/vpp/...",
	"./internal/plugins/traffic/netlink/...",
	"./internal/plugins/tftpserver/...",
	"./internal/plugins/dhcpserver/...",

	// Added 2026-08-29. Each of these carries `//go:build integration` test
	// files and was named by no runner, so its tests compiled under the lint
	// matrix and executed nowhere. TestEveryIntegrationPackageIsNamed found
	// them by deriving the population from the tree; 19 of the 36 packages
	// holding integration tests were absent.
	//
	// Written without the /... suffix, like ./internal/plugins/isis above: the
	// package named IS the one holding the tests, and a suffix here would
	// subsume siblings that optionalPackages already names separately.
	"./cmd/ze/hub",
	"./internal/chaos/peer",
	"./internal/component/ike/cmd",
	"./internal/component/ike/dataplane",
	"./internal/component/ike/engine",
	"./internal/component/l2tp",
	"./internal/component/l2tp/ppp",
	"./internal/component/l2tp/ppp/kernel",
	"./internal/component/l2tp/pppoe",
	"./internal/component/l2tp/pppoe/dataplane/kernel",
	"./internal/component/l2tp/pppoe/dataplane/vpp",
	"./internal/component/l2tp/pppoeclient",
	"./internal/test/failsyscall",
	"./internal/test/pppoeac",
	"./internal/component/telemetry/collector",
	"./internal/core/dnsserver",
	"./internal/core/smart",
	"./internal/exabgp/bridge",
	"./internal/plugins/flowexport",
	"./internal/plugins/flowexport/conntrack",
	"./internal/plugins/flowexport/sampling",
	"./internal/plugins/flowspec-firewall",
	"./internal/plugins/iface/dhcp",
	"./internal/plugins/iface/netlink",
	"./internal/plugins/iface/ra",
	"./internal/plugins/ldp",
	"./internal/plugins/ntp",
	"./internal/plugins/ospf",
	// Added 2026-09-14 with rules_integration_linux_test.go, which asserts the
	// kernel's own route lookup over the ip rule and the auto route the plugin
	// installs.
	"./internal/plugins/policyroute",
	// Added 2026-09-14 with copp_integration_linux_test.go, which floods the
	// protected port through the CoPP chain and counts what the kernel accepts.
	"./internal/plugins/copp",
	"./internal/plugins/static",
	"./internal/plugins/rsvpte",
	"./internal/plugins/trafficusage",
	"./internal/plugins/vrrp",
	// Added 2026-09-15 with errqueue_integration_linux_test.go, which proves
	// the socket error queue, the bypass mode and the DF bit against a Linux
	// router in a clamped three-namespace path.
	"./internal/core/probe",
	// Added 2026-09-16 with udp_df_integration_linux_test.go, which proves
	// the IKE transport's per-datagram DF send and its error queue against
	// the same clamped router: the DF copy then the identical DF-clear copy on
	// the router's link, no plain send leaking under the toggled option, and
	// the router's Fragmentation Needed delivered with the peer it names.
	"./internal/component/ike/transport",
	// Added 2026-09-16 with search_integration_linux_test.go, which proves
	// the path MTU search against the same clamped router: the reported
	// clamp confirmed on the wire, the ladder and bisection with the router's
	// ICMP errors dropped, and force disagreeing with a poisoned cache.
	"./internal/component/mtu/cmd",
	// Added 2026-10-27 with rfc5082_listener_integration_linux_test.go, which
	// proves the GTSM listen term in the kernel: a TTL 254 SYN to the protected
	// port is dropped and a TTL 255 SYN is accepted.
	"./internal/component/gtsm",
	// Added 2026-11-16 with resize_integration_linux_test.go and
	// quota_integration_linux_test.go, which grow a mounted ext4 filesystem
	// and enforce a project quota on fixtures of the persistent partition's
	// format, attached through a loop device (ext4fixture.DirEnv).
	"./internal/core/ext4fs",
	"./internal/core/projquota",
	// Added 2026-11-16 with grow_integration_linux_test.go, which grows
	// partition 4 of a loop disk while its ext4 is mounted (the reread
	// refused, BLKPG_RESIZE_PARTITION taken, the filesystem resized into it)
	// and reads the kernel's partition after every stop of the table rewrite.
	"./internal/core/gptdisk",
	// Added 2026-12-06 with drop_integration_linux_test.go, which proves
	// privilege.Drop retains and narrows privilege.DaemonCapabilities across
	// all OS threads (including locked worker threads), propagates them to
	// forked children via ambient capabilities, allows post-drop XFRM installs,
	// preserves restricted subsets, and refuses before setuid under locking
	// securebits.
	"./internal/core/privilege",
	// Added 2026-12-08. TestEveryIntegrationPackageIsNamed named both once a
	// panic no longer killed its binary before it ran. The image store's
	// apply_owner_linux_test.go and apply_xattr_linux_test.go give applied
	// entries other owners and a file capability, which only root can, and
	// the CoS integration tests (ze_l2tp, a gate the integration tags carry)
	// write and read back the kernel's CoS maps through netlink in
	// a namespace of their own (internal/test/userns): what this guest gives.
	"./internal/plugins/container",
	"./internal/plugins/container/imagestore",
	"./internal/plugins/cos",
	// Added 2026-12-18 with kernel_integration_linux_test.go, which proves a
	// WireGuard interface's allow-from and deny-from lists drop real handshakes
	// and tunnel packets in the kernel. It needs network administration in a
	// namespace of its own (internal/test/userns), nftables, and a kernel that
	// holds wireguard, which it skips without: this guest's kernel has it built
	// in (CONFIG_WIREGUARD=y, deploy/kernel/runtime/runtime.config).
	"./internal/component/firewall/plugins/wireguard",
	// Added 2026-12-18 with routing_rule_integration_linux_test.go, which proves
	// standalone fwmark routing-rule reconcile, reload, and clean shutdown against
	// real Linux kernel FIB rules in an isolated network namespace.
	"./internal/plugins/routingtable",
}

// excludedIntegrationPackages names a package that holds integration tests and
// is deliberately not run in the guest, against the reason it is not.
//
// Each exclusion needs a reason a reader can check. The map is what
// TestEveryIntegrationPackageIsNamed accepts in place of QEMU membership.
var excludedIntegrationPackages = map[string]string{
	"internal/test/fixture": "TestSysribExecutablePrivilegedCancellationJoinsRootChild needs the non-root" +
		" fixture role with CAP_KILL and passwordless sudo; the ordinary root package pass skips it." +
		" Run its CGO-disabled fixture.test build and credential-dropped own-kernel" +
		" ./le test qemu docker-lab kernel <vmlinuz> root command carrier as documented in" +
		" docs/architecture/testing/qemu-integration.md#non-root-fixture-process-control-proof",
	"internal/plugins/as112": "runs as its own verb, `./le test integration as112`" +
		" (internal/le/test/integration/gates.go), so naming it here would run it twice",
	"internal/component/kernelcap/loader": "TestLoaderLoadsActPoliceOnVendorKernel proves the host's modprobe" +
		" on a distribution kernel and skips on Ze's runtime kernel, which this guest boots, so here it would" +
		" prove nothing. It runs as its own verb, `./le test integration kernel-module`" +
		" (internal/le/test/integration/gates.go), as root on the hosted runner's Ubuntu kernel in" +
		" evidence-nightly.yml",
	"internal/plugins/geodns": "TestGeoDNSClientSubnetWithDig queries the server with BIND's dig, which the" +
		" docker-host guest image does not carry (deploy/appliance/docker-host/binaries.json). It runs as its own" +
		" verb, `./le test integration geodns` (internal/le/test/integration/gates.go), on the hosted runner," +
		" where evidence-nightly.yml installs bind9-dnsutils",
	"internal/le/interoplab": "TestDockerKernelCheckOnThisHost judges the host Docker daemon's kernel, which" +
		" the guest cannot stand in for; run it through ./le job run as documented in" +
		" docs/architecture/testing/interop.md",
	"internal/le/setup/docker/kernel": "TestAppArmorColimaHostOnThisMac asks the Colima VM behind this Mac's" +
		" Docker client and skips on every other system, so the Linux guest cannot run it; run it on the Mac" +
		" through ./le job run as its file header documents" +
		" (internal/le/setup/docker/kernel/dockerkernel_apparmor_colima_integration_test.go)",
	"internal/le/site/terminaldemo": "TestWebConfigPosterUsesAuthoredInputs routes its compiled test binary" +
		" through the pinned Docker renderer with private networking; the QEMU guest lacks agent-browser." +
		" Run the named host test as documented in docs/contributing/terminal-demos.md",
	"internal/le/site": "TestActivityStyleUsesTheme (drawn_activity_integration_test.go) reads the" +
		" activity page's computed styles through host agent-browser and Chromium; the QEMU guest lacks" +
		" agent-browser. Run it on the host through ./le job run label unit-pkg command go test -tags" +
		" integration -run TestActivityStyleUsesTheme ./internal/le/site/",
	"internal/component/web": "TestBrowser integration proofs require host agent-browser" +
		" and Chromium; the QEMU guest has no browser. Run the complete ^TestBrowser host family in" +
		" docs/architecture/testing/runner-architecture.md",
	"internal/component/web/testing": "native observer and capture integration proofs require host agent-browser" +
		" and Chromium; run the host package as documented in docs/architecture/testing/runner-architecture.md",
	"internal/chaos/web": "live producer-clock capture proofs require host agent-browser, Chromium and an owned session root;" +
		" the QEMU guest has no browser. Run the documented host clock package in" +
		" docs/architecture/testing/runner-architecture.md",
	"internal/test/cli": "native web integration proofs require an explicit current-source named le through" +
		" -web-command-binary; QEMU's package pass supplies no such input. Run the documented host command in" +
		" docs/architecture/testing/runner-architecture.md",
	"internal/le/test/deployment": "requires the host Docker daemon and privileged VPP containers;" +
		" run TestVPPSRv6ServiceRoute through ./le job run as documented in docs/architecture/testing/interop.md",
	"internal/plugins/iface/vpp": "TestVPPBondLACPDeployment drives a VPP container through the host Docker" +
		" daemon; build the image with ./le build vpp deployment, then run it through ./le job run as documented" +
		" in docs/architecture/testing/interop.md",
	"internal/plugins/fib/vpp": "VPP primary/backup, L3VPN, next-table, drift check, and hidden leftover deployment proofs drive a VPP" +
		" container through the host Docker" +
		" daemon; build the image with ./le build vpp deployment, then run it through ./le job run as documented" +
		" in docs/architecture/testing/interop.md",
	"internal/plugins/vrrp/vpp": "VPP VRRP deployment proofs drive a VPP container through the host Docker" +
		" daemon; build the image with ./le build vpp deployment, then run it through ./le job run as documented" +
		" in docs/architecture/testing/interop.md",
	"internal/le/test/qemu": "boots its own QEMU guest on the host (TestDockerLabGuestBootsZeKernel), so it" +
		" cannot run inside one; run it on the host through ./le job run as documented in" +
		" docs/architecture/testing/qemu-integration.md",
}

// optionalPackages are added when the directory is there. Each is a transport
// whose integration tests need a real kernel and a capability: raw sockets,
// multicast joins, a veth pair.
var optionalPackages = []string{
	"./internal/plugins/isis/transport/...",
	"./internal/plugins/ospf/transport/...",
	"./internal/plugins/ospf/v3/transport/...",
	// VRRP: raw IP proto 112 sockets, the 224.0.0.18 and ff02::12 multicast
	// joins, and the GTSM TTL=255 checks.
	"./internal/plugins/vrrp/transport/...",
	// The root isis package carries the two-engine adjacency test over a real
	// veth pair, so it is named without the /... suffix.
	"./internal/plugins/isis",
}

// The errors a run refuses to start with.
var (
	// ErrNotMounted says the repository is not where the guest expects it.
	ErrNotMounted = errors.New("qemu: the repository is not mounted")
	// ErrIncompleteRun says this run would leave a declared suite executing
	// nowhere.
	ErrIncompleteRun = errors.New("qemu: a declared functional suite is neither run nor excluded")
	// ErrNamespaceUnspecified says a suite does not state which network
	// namespace its tests run in.
	ErrNamespaceUnspecified = errors.New("qemu: a suite does not name the network namespace it runs in")
	// ErrNamespacePreparation says the per-test namespace launcher could not be
	// given the capability copies it needs.
	ErrNamespacePreparation = errors.New("qemu: the per-test network namespace could not be prepared")
)

// allTestsRun is one whole in-VM run.
type allTestsRun struct {
	// Workspace is where the repository is mounted in the guest.
	Workspace string
	// BinDir is the VM-local directory the binary shim is built in.
	BinDir string
	// The three daemon binaries, as the host named them. A relative path is
	// resolved against the workspace, which is how the native host action
	// passes them. The harness is this run's own le (guestLeLink).
	ZeBin           string
	StrippedBin     string
	StrippedFlowBin string
	// Skip names the suites this run must not start.
	Skip []string
	// LinuxOnly runs only the .ci tests marked `option=needs-linux`. It is the
	// tight loop for a developer who changed one Linux-only path: the whole
	// suite list still starts, and each suite runs the marked tests alone.
	//
	// It filters the FUNCTIONAL suites and nothing else. The unit, installer
	// and integration phases compile and run whole, so the report says the run
	// was filtered rather than leaving a reader to infer it.
	LinuxOnly bool
	// Test narrows the run to one .ci, named by its repository path: the VM
	// suite that walks its directory runs it alone, and no other suite or
	// phase runs. `le feature run` reaches a capability-gated test this
	// way, because outside the guest the runner skips it.
	Test string
	// SaveDir requests the existing runner's complete output artifacts for one CI.
	SaveDir   string
	Stress    *selectedStress
	StressRun func(context.Context, string, teststressrepro.SelectedRequest) (teststressrepro.Report, int)
	// Parallel is the concurrency a scaled suite takes. Timeout is the
	// operator's wall-clock cap for every suite (ZE_QEMU_SUITE_TIMEOUT); empty
	// means each suite takes its own derived cap (suiteTimeout).
	Parallel string
	Timeout  string
	// BuildCache and ModuleCache are passed directly in the child environment.
	BuildCache  string
	ModuleCache string
	// Run runs one child and answers its exit code. The zero value streams it
	// to the terminal. tally, when it is not nil, receives a second copy of the
	// child's stdout so the run can read the count out of it.
	Run func(argv, environ []string, tally io.Writer) int
	// Look answers where a command the run needs lives. The zero value is
	// exec.LookPath.
	Look func(name string) (string, error)
	// Note writes one progress line for a person watching. The zero value
	// writes to stderr.
	Note func(line string)
}

// newAllTests reads the run's knobs from the environment the native host action
// exports, and defaults the rest.
func newAllTests() *allTestsRun {
	return &allTestsRun{
		Workspace:       GuestWorkspace,
		BinDir:          guestBinDir,
		ZeBin:           envOr(zeBinKey, "bin/ze"),
		StrippedBin:     envOr("ZE_STRIPPED_BIN", "bin/ze-stripped"),
		StrippedFlowBin: envOr(strippedFlowBinKey, "bin/"+zeStrippedFlowName),
		Skip:            splitList(envOr("ZE_QEMU_SKIP_SUITES", defaultSkip)),
		LinuxOnly:       os.Getenv(linuxOnlyKey) == linuxOnlyValue,
		Parallel:        envOr("ZE_QEMU_PARALLEL", defaultParallel),
		Timeout:         os.Getenv(suiteTimeoutKey),
		BuildCache:      os.Getenv("GOCACHE"),
		ModuleCache:     os.Getenv("GOMODCACHE"),
	}
}

// envOr answers an environment variable, or a fallback when it is unset or
// empty.
func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// splitList reads a comma-separated knob into its non-empty members.
func splitList(value string) []string {
	var out []string
	for item := range strings.SplitSeq(value, ",") {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// note writes one progress line through the run's writer, defaulted to stderr.
func (a *allTestsRun) note(line string) {
	if a.Note == nil {
		gaterun.Note(line)
		return
	}
	a.Note(line)
}

// child runs one command through the run's runner, for a phase that reads
// nothing out of the child's output.
func (a *allTestsRun) child(argv, environ []string) int {
	return a.childTee(argv, environ, nil)
}

// childTee runs one command through the run's runner, defaulted to a streaming
// run in the workspace, and hands tally a second copy of its stdout. A nil
// tally takes none.
func (a *allTestsRun) childTee(argv, environ []string, tally io.Writer) int {
	if a.Run == nil {
		return gaterun.StreamTee(argv, a.Workspace, environ, tally)
	}
	return a.Run(argv, environ, tally)
}

// look answers where a command lives, through the run's lookup, defaulted to
// the guest's PATH.
func (a *allTestsRun) look(name string) (string, error) {
	if a.Look == nil {
		return exec.LookPath(name)
	}
	return a.Look(name)
}

// The phases that are not a functional suite. The names are fixed before the
// first child starts, because the run states its whole population then, and a
// phase whose planned name and reported name disagree would read as one that
// never ran.
const (
	unitPhaseName      = "Linux-only unit tests (no -race, cacheable)"
	installerPhaseName = "installer initrd tests (-tags ze_core ze_installer)"
)

// integrationPhaseName is the name of the integration phase that runs under
// limit. The pass runs one phase per cap (integrationCaps), so each cap's
// verdict stands on its own.
func integrationPhaseName(limit time.Duration) string {
	var tb textbuf.Buffer
	return tb.Str("integration tests (-tags integration, -timeout ").
		Str(testintegrationspec.GoTestTimeout(limit)).Byte(')').String()
}

// suitePhaseName is the phase name one functional suite reports under.
func suitePhaseName(suite string) string {
	var tb textbuf.Buffer
	return tb.Str("functional/").Str(suite).String()
}

// plannedPhases names every phase this run intends to reach, in order.
//
// It is stated BEFORE the first child, so a run that dies halfway can be told
// apart from one that answered for its whole population. The 2026-09-05 run
// died inside functional/firewall and said nothing at all about the twelve
// suites, the unit pass, the installer phase and the integration phase that
// were still to come.
func plannedPhases() []string {
	caps := integrationCaps()
	planned := make([]string, 0, len(vmSuites)+2+len(caps))
	for _, suite := range vmSuites {
		planned = append(planned, suitePhaseName(suite.Name))
	}
	planned = append(planned, unitPhaseName, installerPhaseName)
	for _, limit := range caps {
		planned = append(planned, integrationPhaseName(limit))
	}
	return planned
}

// Execute runs every phase and returns the report and the process exit code.
//
// Execute checks EVERY precondition before the first child starts. If a run
// discovers halfway through that it cannot answer, it has already spent an
// hour of VM time. Its partial result reads like a test failure.
func (a *allTestsRun) Execute() (AllTestsReport, int) {
	if err := a.verify(); err != nil {
		leaction.ReportError(err)
		return AllTestsReport{}, 1
	}
	if a.Test != "" {
		return a.executeOne()
	}
	if err := a.shim(); err != nil {
		leaction.ReportError(err)
		return AllTestsReport{}, 1
	}

	environ := a.environment()
	report := AllTestsReport{Planned: plannedPhases()}
	if a.LinuxOnly {
		report.Selection = linuxOnlySelection
	}
	a.note(plan(report.Planned))

	if err := a.prepareNamespace(environ, vmSuites); err != nil {
		leaction.ReportError(err)
		return report, 1
	}
	if err := a.prepareConntrack(environ); err != nil {
		leaction.ReportError(err)
		return report, 1
	}

	for _, suite := range vmSuites {
		report.add(a.suite(suite, environ))
	}
	unit, err := a.unitPhase(environ)
	if err != nil {
		leaction.ReportError(err)
		return report, 1
	}
	report.add(unit)
	report.add(a.installerPhase(environ))

	integration, err := a.integrationPhases(environ)
	if err != nil {
		leaction.ReportError(err)
		return report, 1
	}
	for _, phase := range integration {
		report.add(phase)
	}

	if len(report.Failed) > 0 || len(report.Unreached()) > 0 {
		return report, 1
	}
	return report, 0
}

// verify rejects any run that was unable to answer honestly.
func (a *allTestsRun) verify() error {
	if a.SaveDir != "" {
		if a.Test == "" {
			return opererr.New("qemu: save requires test <path> naming one CI",
				"Complete output artifacts are retained for one ordinary selected CI execution",
				"./le test qemu all test test/<dir>/<name>.ci save tmp/<directory>")
		}
		if a.Stress != nil {
			return opererr.New("qemu: save cannot be combined with stress",
				"Repeated invocations would overwrite the selected CI's output artifacts",
				"./le test qemu all test test/<dir>/<name>.ci save tmp/<directory>")
		}
	}
	if err := a.verifySuiteTimeouts(); err != nil {
		return err
	}
	if a.Stress != nil {
		if a.Test == "" {
			return selectedStressError("stress requires test <path> naming one .ci")
		}
		suite, err := vmSuiteFor(a.Test)
		if err != nil {
			return err
		}
		timeout, err := a.suiteTimeout(suite)
		if err != nil {
			return err
		}
		if _, err := a.Stress.budget(timeout); err != nil {
			return err
		}
	}
	if info, err := os.Stat(a.Workspace); err != nil || !info.IsDir() {
		var tb textbuf.Buffer
		return errors.New(tb.Err(ErrNotMounted).Str(": ").Str(a.Workspace).String())
	}

	for _, bin := range []string{a.ZeBin, a.StrippedBin, a.StrippedFlowBin} {
		path := a.workspacePath(bin)
		info, err := os.Stat(path)
		if err != nil || info.IsDir() || info.Mode().Perm()&0o111 == 0 {
			var tb textbuf.Buffer
			return errors.New(tb.Str("qemu: ").Str(bin).
				Str(" is missing or not executable -- cross-compile it on the host first").String())
		}
		if err := runnableInGuest(path); err != nil {
			var tb textbuf.Buffer
			return errors.New(tb.Str("qemu: ").Str(bin).Str(": ").Err(err).String())
		}
	}

	if a.BuildCache == "" || a.ModuleCache == "" {
		return errors.New("qemu: GOCACHE and GOMODCACHE must both be named by the native toolchain; " +
			"an unnamed cache can compile through a host-only symlink")
	}

	if err := a.verifySuiteCoverage(); err != nil {
		return err
	}
	if a.Test == "" {
		if err := a.verifyNamespaces(vmSuites); err != nil {
			return err
		}
	}
	_, err := a.integrationArgs()
	return err
}

// loaderNameMax bounds the dynamic loader's name in a refusal. A path is
// shorter than PATH_MAX, and the ELF header declares its own length, so the
// read is bounded here rather than by what the file claims.
const loaderNameMax = 4096

// runnableInGuest refuses a binary the guest cannot exec.
//
// os.Stat answers that a file exists and carries an execute bit. It cannot see
// the one thing that actually stopped a run: a `ze` built on a glibc host names
// /lib64/ld-linux-x86-64.so.2 in its PT_INTERP header, musl Alpine has no such
// loader, and the kernel answers ENOENT for the LOADER while naming the BINARY.
// The 2026-09-04 run reported that as 326 identical per-test failures
// (`start ze: fork/exec ...: no such file or directory`) rather than as one
// broken precondition, and every one of them read like a product defect.
//
// A statically linked Go binary carries no PT_INTERP at all, which is what
// CGO_ENABLED=0 produces and what the guest needs.
func runnableInGuest(path string) error {
	file, err := elf.Open(path)
	if err != nil {
		var tb textbuf.Buffer
		return errors.New(tb.Str("is not a Linux ELF binary (").Err(err).
			Str(") -- cross-compile it with GOOS=linux CGO_ENABLED=0").String())
	}
	defer file.Close() //nolint:errcheck // read-only open, and the caller is about to refuse the run

	for _, prog := range file.Progs {
		if prog.Type != elf.PT_INTERP {
			continue
		}
		// The header declares its own length, so the read is bounded by a path
		// length rather than by what the file claims. The refusal does not
		// depend on the name being complete.
		loader := make([]byte, min(prog.Filesz, loaderNameMax))
		if _, err := prog.ReadAt(loader, 0); err != nil {
			return errors.New("names a dynamic loader that could not be read -- rebuild it with CGO_ENABLED=0")
		}
		var tb textbuf.Buffer
		return errors.New(tb.Str("is dynamically linked against ").
			Str(strings.TrimRight(string(loader), "\x00")).
			Str(", which the musl guest does not have -- rebuild it with CGO_ENABLED=0").String())
	}
	return nil
}

// suiteCoverage accounts for every declared functional suite against the ones
// this run lists.
//
// The population is testfunctional.Suites, which is the repository's own declaration
// and not derived from vmSuites, so the accounting cannot be satisfied by the
// list under test agreeing with itself.
func suiteCoverage() (population.Coverage, error) {
	declared := make(map[string]bool, len(testfunctional.Suites))
	for _, suite := range testfunctional.Suites {
		declared[suite.Name] = true
	}
	listed := make(map[string]bool, len(vmSuites))
	for _, suite := range vmSuites {
		listed[suite.Name] = true
	}
	claim := population.Claim{
		Subject:         "declared functional suite",
		Population:      declared,
		Walked:          listed,
		Excused:         excludedSuites,
		UnexcusedReason: "RUNS IN NO VM PHASE",
	}
	return claim.Assess()
}

// verifySuiteCoverage refuses a run that would leave a declared suite executing
// nowhere. It is the guard the shell's hand-written list does not have.
//
// It also refuses a stale entry in excludedSuites. An exclusion whose suite the
// VM now runs, or whose suite no longer exists, is a statement nobody rechecked,
// and it hides the next suite to take that name.
func (a *allTestsRun) verifySuiteCoverage() error {
	coverage, err := suiteCoverage()
	if err != nil {
		return err
	}
	if coverage.Code == 0 {
		return nil
	}
	var tb textbuf.Buffer
	if len(coverage.Unexcused) != 0 {
		return errors.New(tb.Err(ErrIncompleteRun).Str(": ").Join(coverage.Unexcused, ", ").String())
	}
	return errors.New(tb.Str("excludedSuites names a suite the VM already runs, or one that is not declared: ").
		Join(coverage.Healed, ", ").String())
}

// workspacePath resolves a binary path in the same way that the native host
// action passes it. An absolute path is unchanged. A relative path is relative
// to the workspace.
func (a *allTestsRun) workspacePath(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(a.Workspace, path)
}

// environment is what every child of this run is given.
//
// ZE_REPO_ROOT is STATED rather than left to be derived. The repo-invariant
// tests derive the tree as the parent of the directory that holds `ze`. This is
// correct for a plain checkout and wrong here. The PATH shim puts `ze` in a
// scratch directory whose parent is not the repository. Those tests then grep
// paths that do not exist. They find nothing, read no source, and fail.
func (a *allTestsRun) environment() []string {
	environ := os.Environ()
	environ = setEnv(environ, noBuildKey, "1")
	environ = setEnv(environ, inVMKey, "1")
	environ = setEnv(environ, guestStoreTrimKey, guestStoreTrimOff)
	environ = setEnv(environ, repoRootKey, a.Workspace)
	environ = setEnv(environ, zeBinKey, filepath.Join(a.BinDir, zeName))
	// The ext4 fixtures guest-binaries made beside the daemons. A test that
	// finds the variable set and its fixture missing fails, so a run whose
	// host did not make them is red rather than skipped.
	environ = setEnv(environ, ext4fixture.DirEnv, filepath.Join(a.Workspace, GuestFixturesRel(GuestArch())))
	// Every suite runs inside the slot the host's run holds (guestJobParent).
	environ = setEnv(environ, job.ParentVariable, filepath.Join(a.BinDir, guestJobParentName))
	if a.LinuxOnly {
		environ = setEnv(environ, linuxOnlyKey, linuxOnlyValue)
	}
	if a.BuildCache != "" {
		environ = setEnv(environ, "GOCACHE", a.BuildCache)
	}
	if a.ModuleCache != "" {
		environ = setEnv(environ, "GOMODCACHE", a.ModuleCache)
	}

	var tb textbuf.Buffer
	return setEnv(environ, pathKey, tb.Str(a.BinDir).Byte(':').Str(os.Getenv(pathKey)).String())
}

// setEnv replaces or appends one variable of an environment block.
//
// Two buffers are necessary. String() does not leave the first buffer with the
// text that it rendered. If the code appends the value to the buffer that
// supplied the prefix, the resulting entry contains only the value. Every
// variable that this function sets then reaches the child without a name.
func setEnv(environ []string, key, value string) []string {
	var prefixBuf textbuf.Buffer
	prefix := prefixBuf.Str(key).Byte('=').String()

	var entryBuf textbuf.Buffer
	entry := entryBuf.Str(prefix).Str(value).String()

	for i, existing := range environ {
		if strings.HasPrefix(existing, prefix) {
			environ[i] = entry
			return environ
		}
	}
	return append(environ, entry)
}

// executeOne runs the one .ci at a.Test through the VM suite that walks its
// directory, under the shim, environment and namespace preparation its resource
// declarations require. The runner prints the test's own PASS or SKIP line,
// which is what a caller reads: the exit code alone does not say the test ran.
func (a *allTestsRun) executeOne() (AllTestsReport, int) {
	suite, err := vmSuiteFor(a.Test)
	if err != nil {
		leaction.ReportError(err)
		return AllTestsReport{}, 1
	}
	// A selected link fixture must not inherit the bulk suite's guest namespace.
	selected, err := runner.ParseCIFile(a.workspacePath(a.Test))
	if err != nil {
		leaction.ReportError(fmt.Errorf("qemu: cannot read selected test %s: %w. "+
			"Fix: correct the selected .ci file and repeat the command", a.Test, err))
		return AllTestsReport{}, 1
	}
	if len(selected.NetnsLinks) > 0 {
		suite.Namespace = perTest
	}
	scope := []vmSuite{suite}
	report := AllTestsReport{Planned: []string{suitePhaseName(suite.Name)}, Test: a.Test}
	if err := a.verifyNamespaces(scope); err != nil {
		leaction.ReportError(err)
		return report, 1
	}
	if err := a.shim(); err != nil {
		leaction.ReportError(err)
		return report, 1
	}
	environ := a.environment()
	a.note(plan(report.Planned))
	if err := a.prepareNamespace(environ, scope); err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"qemu: private network namespace preparation failed for "+a.Test,
			"The selected test cannot run without its capability-bearing binaries and private state",
			"./le test qemu ci test "+a.Test))
		return report, 1
	}
	if err := a.prepareConntrack(environ); err != nil {
		leaction.ReportError(err)
		return report, 1
	}
	if a.Stress != nil {
		report.add(a.selectedStressPhase(suite, environ))
	} else {
		report.add(a.suite(suite, environ))
	}
	if len(report.Failed) > 0 {
		return report, 1
	}
	return report, 0
}

// errNotOneCI refuses a test narrowing that names no test/<dir>/<name>.ci and
// no draft test/draft/<dir>/<name>.ci.
var errNotOneCI = errors.New("qemu: all test takes test/<dir>/<name>.ci or test/draft/<dir>/<name>.ci")

// vmSuiteFor answers the VM suite that runs the .ci at rel, test/<dir>/<name>.ci,
// with its --all flag removed and the test's stem in Only, so the suite
// selects that one file. A suite walks the directory its last word names.
//
// A draft, test/draft/<dir>/<name>.ci, is run by the same suite with the
// runner's draftFlag, which discovers from test/draft/<dir> instead
// (runner.SuiteDir). It takes that suite's namespace too: a draft is the test
// that has not yet been proved, so it is the last one to run where it can cut
// the transport.
//
// ciRootDir is the checkout directory every .ci suite lives under, and
// goTestVerb the go subcommand a guest test binary is built with.
const (
	ciRootDir  = "test"
	goTestVerb = "test"
	draftFlag  = "--draft"
)

func vmSuiteFor(rel string) (vmSuite, error) {
	if err := validOneCIPath(rel); err != nil {
		return vmSuite{}, err
	}
	parts := strings.Split(rel, "/")
	draft := len(parts) == 4 && parts[1] == runner.DraftDirName
	if draft {
		parts = []string{parts[0], parts[2], parts[3]}
	}
	if len(parts) != 3 {
		return vmSuite{}, fmt.Errorf("%w, got %s", errNotOneCI, rel)
	}
	if parts[0] != ciRootDir {
		return vmSuite{}, fmt.Errorf("%w, got %s", errNotOneCI, rel)
	}
	stem, isCI := strings.CutSuffix(parts[2], ".ci")
	if !isCI {
		return vmSuite{}, fmt.Errorf("%w, got %s", errNotOneCI, rel)
	}
	for _, suite := range vmSuites {
		words := slices.DeleteFunc(slices.Clone(suite.Args), func(word string) bool { return word == allTests })
		if len(words) == 0 {
			continue
		}
		if words[len(words)-1] != parts[1] {
			continue
		}
		if draft {
			words = append(words, draftFlag)
		}
		suite.Args = words
		suite.Only = stem
		return suite, nil
	}
	return vmSuite{}, errors.New("qemu: no VM suite runs test/" + parts[1] + "/")
}

// suite runs one functional suite, or reports it skipped.
//
// A suite that answers 0 without printing a count executed no test, and this
// is where that becomes a failure rather than a phase the summary counts as
// passed.
func (a *allTestsRun) suite(suite vmSuite, environ []string) PhaseResult {
	name := suitePhaseName(suite.Name)
	if slices.Contains(a.Skip, suite.Name) {
		return PhaseResult{Name: name, Skipped: true, Reason: "ZE_QEMU_SKIP_SUITES"}
	}

	argv := a.suiteCommand(suite)
	a.note(banner(name))

	var tally runner.SuiteTally
	result := PhaseResult{
		Name:      name,
		Command:   argv,
		Namespace: suite.Namespace.String(),
		Counted:   true,
		Code:      a.suiteCode(suite, argv, a.suiteEnvironment(suite, environ), &tally),
	}
	_ = tally.Close() //nolint:errcheck // bounded in-memory line flush after child exited
	result.Tests = tally.Tests
	if result.Code != 0 && result.Code != runner.ExitExaminedNothing {
		return result
	}
	if tally.Seen && tally.Tests > 0 {
		return result
	}
	result.ExaminedNothing = true
	if !tally.Seen && result.Code == 0 {
		result.Counted = false
		result.Reason = "the suite printed no `pass N/M` summary line, so it executed no test"
		result.Code = 1
		return result
	}
	if a.LinuxOnly {
		result.Code = 0
		result.Reason = "examined nothing (selection matched zero tests)"
		return result
	}
	if a.Test != "" {
		result.Code = 0
		result.Reason = "examined nothing (selection matched zero tests)"
		return result
	}
	result.Reason = "the suite executed zero tests"
	if result.Code == 0 {
		result.Code = 1
	}
	return result
}

// suiteCommand is the command line one suite runs under.
//
// suiteCode supplies the native deadline and owns the suite's process group.
// The le it runs is suiteExecutable's: a per-test namespace suite runs the
// capability copy, because the runner starts every `le` child with its own file.
func (a *allTestsRun) suiteCommand(suite vmSuite) []string {
	argv := make([]string, 0, len(suite.Args)+5)
	argv = append(argv, a.suiteExecutable(suite), leTestWord)
	argv = append(argv, suite.Args...)

	switch suite.Concurrency {
	case takeNoP:
	case scaledConcurrency:
		argv = append(argv, "-p", a.Parallel)
	default:
		argv = append(argv, "-p", suite.Concurrency)
	}

	// The runner reads its flags up to the first test name, so the one test
	// comes last: a `-p` after it would be read as a second test name.
	if a.SaveDir != "" {
		argv = append(argv, "--save", a.SaveDir)
	}
	if suite.Only != "" {
		argv = append(argv, suite.Only)
	}
	return argv
}

// installerPhase runs the installer initrd's own tests, which no other phase
// compiles.
//
// The initrd is built with ze_installer, a personality tag rather than a
// feature the manifest declares, so integrationTags never names it and the
// unit phase's `go test` excludes every file guarded by it without saying so. Five test files sit behind that tag, the rescue console's fatal-branch
// policy among them. Off Linux a host can only type-check them
// (`le test unit installer`), so this VM is where they run.
func (a *allTestsRun) installerPhase(environ []string) PhaseResult {
	argv := []string{
		"env", "CGO_ENABLED=0", "go", goTestVerb,
		"-count=1",
		"-timeout", "120s",
		tagsFlag, "ze_core ze_installer",
		installerPattern,
	}
	a.note(banner(installerPhaseName))
	var counter runlog.PackageCounter
	code := a.childTee(argv, environ, &counter)
	_ = counter.Close() //nolint:errcheck // bounded in-memory line flush after child exited
	counts := counter.Counts()
	phase := PhaseResult{
		Name:    installerPhaseName,
		Command: argv,
		Code:    code,
		Tests:   counts.Passed,
		Counted: true,
	}
	if code == 0 && counts.Passed == 0 {
		phase.Code = 1
		phase.Reason = "installer go test exited 0 with no passed package"
	}
	return phase
}

// integrationPhases runs the linux-only, integration-tagged tests: one phase
// per cap, each a child that runs its packages under that cap. A cap whose
// every package is an optional one absent from the workspace answers a
// skipped phase, so the planned phase is still reached and says why it ran
// nothing.
func (a *allTestsRun) integrationPhases(environ []string) ([]PhaseResult, error) {
	runs, err := a.integrationArgs()
	if err != nil {
		return nil, err
	}
	phases := make([]PhaseResult, 0, len(runs))
	for _, run := range runs {
		name := integrationPhaseName(run.Timeout)
		if len(run.Packages) == 0 {
			phases = append(phases, PhaseResult{Name: name, Skipped: true,
				Reason: "no package this cap covers is in the workspace"})
			continue
		}
		a.note(banner(name))
		var counter runlog.PackageCounter
		code := a.childTee(run.Argv, environ, &counter)
		_ = counter.Close() //nolint:errcheck // bounded in-memory line flush after child exited
		counts := counter.Counts()
		phase := PhaseResult{
			Name:    name,
			Command: run.Argv,
			Code:    code,
			Tests:   counts.Passed,
			Counted: true,
		}
		if code == 0 && counts.Passed == 0 {
			phase.Code = 1
			phase.Reason = "integration go test exited 0 with no passed package"
		}
		phases = append(phases, phase)
	}
	return phases, nil
}

// integrationRun is one child of the integration pass: the packages that run
// under one cap, and the command that runs them. Argv is nil when Packages is
// empty, because no command runs then.
type integrationRun struct {
	Timeout  time.Duration
	Packages []string
	Argv     []string
}

// integrationTimeoutDefault is the guest cap of an integration package that no
// kernel suite of `./le test integration` shares a package with. It is there to
// end a hang, so it is the unit phase's cap: at 120 s it killed cmd/ze/hub,
// ike/engine and l2tp/pppoeclient in a 3-CPU guest while their tests still
// progressed. cmd/ze/hub alone takes about 11 minutes there.
const integrationTimeoutDefault = unitTestTimeout

// integrationTimeout answers the cap pkg's test binary runs under in the guest:
// the cap its kernel suite declares for `./le test integration <suite>`
// (testintegrationspec.IntegrationTimeout, the one declaration both runs read),
// else integrationTimeoutDefault.
//
// `go test -timeout` bounds each package's test binary, so one cap for the
// whole pass held iface to 120 s, where its suite declares 600 s.
func integrationTimeout(pkg string) time.Duration {
	if limit, ok := testintegrationspec.IntegrationTimeout(pkg); ok {
		return limit
	}
	return integrationTimeoutDefault
}

// integrationCaps answers every cap the integration pass runs under, ascending,
// over integrationPackages and optionalPackages. It reads no workspace, so the
// run states its integration phases before the first child.
func integrationCaps() []time.Duration {
	var caps []time.Duration
	for _, pkg := range slices.Concat(integrationPackages, optionalPackages) {
		limit := integrationTimeout(pkg)
		if !slices.Contains(caps, limit) {
			caps = append(caps, limit)
		}
	}
	slices.Sort(caps)
	return caps
}

// integrationArgs builds the integration commands, one per cap of
// integrationCaps in its order, and refuses a package list naming a path that
// is not there.
//
// A path typo is a bug in THIS file, not a test failure. `go test` reports a
// missing directory as `FAIL <pkg> [setup failed]` among real results. Thus,
// ./cmd/ze/doctor remained broken here when the phase only looked red.
func (a *allTestsRun) integrationArgs() ([]integrationRun, error) {
	tags, err := a.integrationTags()
	if err != nil {
		return nil, err
	}

	var missing []string
	for _, pkg := range integrationPackages {
		if !a.hasPackage(pkg) {
			missing = append(missing, pkg)
		}
	}
	if len(missing) > 0 {
		var tb textbuf.Buffer
		return nil, errors.New(tb.Str("qemu: the integration package list names path(s) that do not exist: ").
			Join(missing, " ").Str(" -- this is a bug in internal/le/test/qemu, not a test failure").String())
	}

	packages := append([]string(nil), integrationPackages...)
	for _, optional := range optionalPackages {
		if a.hasPackage(optional) {
			packages = append(packages, optional)
		}
	}

	caps := integrationCaps()
	runs := make([]integrationRun, 0, len(caps))
	for _, limit := range caps {
		run := integrationRun{Timeout: limit}
		for _, pkg := range packages {
			if integrationTimeout(pkg) == limit {
				run.Packages = append(run.Packages, pkg)
			}
		}
		if len(run.Packages) > 0 {
			argv := make([]string, 0, len(run.Packages)+9)
			argv = append(argv, "env", "CGO_ENABLED=0", "go", goTestVerb, tagsFlag, tags,
				"-count=1", "-timeout", testintegrationspec.GoTestTimeout(limit))
			argv = append(argv, run.Packages...)
			run.Argv = argv
		}
		runs = append(runs, run)
	}
	return runs, nil
}

// hasPackage reports whether a package pattern names a directory of the
// workspace.
func (a *allTestsRun) hasPackage(pkg string) bool {
	dir := strings.TrimSuffix(pkg, "/...")
	info, err := os.Stat(filepath.Join(a.Workspace, dir))
	return err == nil && info.IsDir()
}

// IntegrationTag is the build tag of a test that needs a real kernel, which is
// what this guest exists to supply. It is testintegrationspec.IntegrationTag, the
// one declaration, named here for the callers placing such a test in the guest.
const IntegrationTag = testintegrationspec.IntegrationTag

// integrationTags answers the build tags the integration pass compiles with:
// testintegrationspec.IntegrationTags, the derivation the host kernel suites use
// too, so a package a suite shares with the guest links one feature set in
// both places.
func (a *allTestsRun) integrationTags() (string, error) {
	tags, err := testintegrationspec.IntegrationTags(a.Workspace)
	if err != nil {
		var tb textbuf.Buffer
		return "", errors.New(tb.Str("qemu: ").Err(err).String())
	}
	return tags, nil
}

// banner is the heading one phase prints before it runs.
func banner(name string) string {
	var tb textbuf.Buffer
	return tb.Str("========================= ").Str(name).Str(" =========================").String()
}

// plan is the population the run states before its first child.
//
// A person watching, and a reader of a log whose run was killed, can then tell
// which phases the run never reached. A process that loses its transport
// cannot report anything at all, so the population has to be on the terminal
// before the phase that can cut it.
func plan(phases []string) string {
	var tb textbuf.Buffer
	return tb.Str("planned phases (").Int(int64(len(phases))).Str("): ").Join(phases, ", ").String()
}
