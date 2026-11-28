// Design: docs/architecture/testing/ci-format.md -- option=needs-linux capability gating
// Related: caps_linux.go -- the real probe; record_parse.go -- the needs-linux option

package runner

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// goosLinux is runtime.GOOS on Linux. Named so the several capability/netns
// guards in this package share one spelling instead of repeating the literal.
const goosLinux = "linux"

// Capability bit positions in the Linux capability bitmask
// (include/uapi/linux/capability.h). Declared here rather than in caps_linux.go
// so capsRequired below -- which every platform parses -- can name them: a `.ci`
// typo must be rejected on macOS too, or the author who wrote it gets no
// feedback until someone runs on Linux.
const (
	capNetBindService = 10 // CAP_NET_BIND_SERVICE: bind a port below 1024 (the DNS stub on 53)
	capNetAdmin       = 12 // CAP_NET_ADMIN: interfaces, netlink sockets, nftables
	capNetRaw         = 13 // CAP_NET_RAW: raw and packet sockets (ICMP ping, traceroute)
	capSysAdmin       = 21 // CAP_SYS_ADMIN: namespaces, mounts, control groups (containers)
	capSysResource    = 24 // CAP_SYS_RESOURCE: raise rlimits (RLIMIT_MEMLOCK for eBPF)
	capSysTime        = 25 // CAP_SYS_TIME: set the system clock (NTP restore)
	capBPF            = 39 // CAP_BPF: load eBPF programs and create maps (>= 5.8)
)

// Values `option=needs-linux:caps=` accepts, as a comma-separated list.
// `lacks-caps=` takes the same tokens for the opposite question: capabilities
// the daemon MUST NOT hold (applyLacksCapsGate, record_parse_option.go).
//
//   - net-admin: privileged network configuration -- creating interfaces,
//     bringing links up, programming netlink sockets and nftables.
//
//   - bpf: loading eBPF programs and creating maps. CAP_BPF alone, deliberately
//     NOT CAP_SYS_RESOURCE. rlimit.RemoveMemlock
//     (vendor/github.com/cilium/ebpf/rlimit/rlimit_linux.go:109-127) only
//     reaches its prlimit(2) fallback -- the part that needs CAP_SYS_RESOURCE --
//     when memcg BPF accounting is unavailable, which is kernels older than
//     5.11. Every kernel this gate is ever evaluated on is far past that: the ze
//     appliance builds 7.2, the CI runner is 6.x, the QEMU Alpine VM likewise.
//     On all of them a process holding CAP_BPF makes RemoveMemlock return early
//     and CAP_SYS_RESOURCE is never consulted.
//
//     The CI log that motivated this token read "need CAP_BPF/CAP_SYS_RESOURCE",
//     which invites requiring both. That message is a CASCADE, not two
//     independent requirements: without CAP_BPF the memcg probe (BPF_MAP_CREATE)
//     fails, so the library falls back to prlimit, which is then also denied.
//     Requiring the second bit would make the gate over-strict, and an
//     over-strict gate SKIPS a test the host could actually run -- the coverage
//     deletion this whole mechanism exists to prevent.
//
//   - net-raw: opening a raw or packet socket. `resolve ping` / `show ping` and
//     traceroute build ICMP themselves through net.ListenPacket("ip4:icmp", ...)
//     (internal/component/ping/cmd/ping.go doPingCtx), which the kernel refuses
//     without CAP_NET_RAW. Unprivileged, that surfaces as a StatusError response
//     whose text already names the capability -- so the test does not hang, it
//     fails with a readable reason that is nonetheless about the HOST and not
//     about ze. CAP_NET_RAW alone: nothing on this path needs NET_ADMIN, and
//     requiring both would skip a host that can genuinely run the test.
//
//   - net-bind: binding a port below 1024. `le mock dns` serves its stub zone
//     on port 53, because `system name-server` is declared `type zt:ip-address`
//     (internal/component/config/system/yang/ze-system-conf.yang) and carries
//     no port, so a daemon pointed at the stub reaches it there or nowhere.
//     CAP_NET_BIND_SERVICE alone: nothing on this path programs netlink sockets, and
//     declaring net-admin instead would name one capability while needing
//     another -- a guard that cannot evaluate what it claims
//     (ai/rules/evidence.md) -- as well as skipping a host that can bind port 53
//     but cannot program nftables.
//
//   - sys-time: setting the system clock. The NTP plugin restores the persisted
//     last-known time through settimeofday (internal/plugins/ntp/clock_linux.go
//     setClock), which the kernel refuses without CAP_SYS_TIME. A test that
//     declares it changes the clock of the host it runs on, so the gate skips
//     every unprivileged developer host and runs only where the process can
//     set time: the disposable QEMU guest and a privileged CI runner.
//
//   - sys-admin: creating namespaces, mounts and control groups. A container
//     the daemon starts (internal/plugins/container/library_linux.go
//     patchedLibrary.create) clones its init into new mount, pid, ipc, uts,
//     network and cgroup namespaces, mounts its root overlay and creates its
//     control group under /sys/fs/cgroup, each of which the kernel refuses
//     without CAP_SYS_ADMIN. A test that declares it creates control groups
//     and mounts on the host it runs on, so it alters that host and runs only
//     where the process may: the disposable QEMU guest and a privileged CI
//     runner.
const (
	capsNetAdmin = "net-admin"
	capsNetBind  = "net-bind"
	capsNetRaw   = "net-raw"
	capsBPF      = "bpf"
	capsSysTime  = "sys-time"
	capsSysAdmin = "sys-admin"
)

// capsRequired maps each accepted token to the capability bits a host must hold
// for it. Deriving the probe from this table rather than from a per-token `if`
// keeps the declared name and the tested bits in one place: the failure this
// prevents is a token whose NAME says one capability while the probe checks
// another, which is a guard that cannot evaluate what it claims to
// (ai/rules/evidence.md).
var capsRequired = map[string][]int{
	capsNetAdmin: {capNetAdmin},
	capsNetBind:  {capNetBindService},
	capsNetRaw:   {capNetRaw},
	capsBPF:      {capBPF},
	capsSysTime:  {capSysTime},
	capsSysAdmin: {capSysAdmin},
}

// capDockerName is the name `docker run --cap-add` takes for each capability
// bit a caps= token requires, the kernel's CAP_ name with its prefix dropped.
// It is a second spelling of the bit constants, so
// TestEveryCapsBitHasADockerName compares it with an independent table and
// ContainerCapsDockerNames refuses a bit it cannot name. A bit no token
// requires has no entry. A name here is not by itself a grant:
// ContainerCapsDockerNames leaves out the capsAltersHost tokens, so SYS_TIME
// is named here and granted to no container.
var capDockerName = map[int]string{
	capNetBindService: "NET_BIND_SERVICE",
	capNetAdmin:       "NET_ADMIN",
	capNetRaw:         "NET_RAW",
	capSysTime:        "SYS_TIME",
	capSysAdmin:       "SYS_ADMIN",
	capBPF:            "BPF",
}

// capsAltersHost names the caps= tokens whose test changes the host it runs
// on rather than its own namespace. A container shares its kernel's clock with
// the Docker host, so a test that sets the time from inside one sets the
// host's time. ContainerCapsDockerNames leaves these tokens out, and their
// tests skip in a container through their own caps gate, which is what the
// gate exists for: it keeps them off any host that must keep its time.
var capsAltersHost = map[string]bool{
	capsSysTime:  true,
	capsSysAdmin: true,
}

// ContainerCapsDockerNames answers, sorted and once each, the `docker run
// --cap-add` name of every capability a caps= token requires, except the
// tokens in capsAltersHost. A container that holds these can run every
// capability-gated `.ci` test that does not change its host, which is what the
// release-candidate evidence container needs (spec-lab-containers-least-privilege,
// site 6), so its grant list follows this table rather than a hand list.
// A bit with no Docker name is an error naming the bit, never a shorter list.
func ContainerCapsDockerNames() ([]string, error) {
	names := make([]string, 0, len(capDockerName))
	for token, bits := range capsRequired {
		if capsAltersHost[token] {
			continue
		}
		for _, bit := range bits {
			name, ok := capDockerName[bit]
			if !ok {
				var tb textbuf.Buffer
				return nil, errors.New(tb.Str("capability bit ").Int(int64(bit)).
					Str(" has no Docker name: add it to capDockerName in internal/test/runner/caps.go").String())
			}
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return names, nil
}

// netnsDaemonCapBits is the capabilities a ze daemon holds in the per-test
// netns launch mode, as bits: the set the systemd unit grants a non-root daemon
// (privilege.DaemonCapabilities, whose comment says why each one is there), so a
// test runs ze with exactly the capabilities a production daemon holds. That
// mode drops ze to ZE_TEST_UID (runOrchestrated, runner_exec.go), so ze holds no
// capability of the runner's: it holds only the file capabilities the QEMU
// harness writes on its copies of ze and ze-stripped, and NetnsDaemonSetcap
// derives that setcap text from this list. The le fixture controller separately
// receives NetnsFixtureSetcap (internal/le/test/qemu,
// netnsCapabilities). The parse-time gate reads the same list
// (netnsDaemonMissing), so a test declaring a capability the grant lacks is
// skipped with the missing name rather than passing a probe of the root runner
// and then failing inside ze.
//
// CAP_SYS_TIME is deliberately absent: a test that sets the clock changes the
// guest it runs on rather than its namespace, so its gate keeps it out of this
// mode.
var netnsDaemonCapBits = daemonCapBits()

// daemonCapBits answers privilege.DaemonCapabilities as capability bits, in its
// order.
func daemonCapBits() []int {
	capabilities := privilege.DaemonCapabilities()
	bits := make([]int, 0, len(capabilities))
	for _, c := range capabilities {
		bits = append(bits, int(c.Bit))
	}
	return bits
}

// setcapName answers setcap(8)'s name for a capability bit: the kernel's CAP_
// name in lower case, derived from capDockerName so a bit carries one
// spelling. A bit with no name is an error naming the bit.
func setcapName(bit int) (string, error) {
	name, ok := capDockerName[bit]
	if !ok {
		var tb textbuf.Buffer
		return "", errors.New(tb.Str("capability bit ").Int(int64(bit)).
			Str(" has no name: add it to capDockerName in internal/test/runner/caps.go").String())
	}
	return "cap_" + strings.ToLower(name), nil
}

// NetnsDaemonSetcap answers the setcap(8) argument that grants the netns-mode
// ze daemon netnsDaemonCapBits as permitted and effective file capabilities,
// for example "cap_net_admin,cap_bpf+ep". The QEMU harness writes exactly this
// text, so the grant and the gate cannot drift apart.
func NetnsDaemonSetcap() (string, error) {
	var tb textbuf.Buffer
	for i, bit := range netnsDaemonCapBits {
		name, err := setcapName(bit)
		if err != nil {
			return "", err
		}
		if i > 0 {
			tb.Byte(',')
		}
		tb.Str(name)
	}
	return tb.Str("+ep").String(), nil
}

// netnsDaemonMissing answers, in declaration order and once each, the setcap
// names of the capabilities the caps= tokens require that netnsDaemonCapBits
// does not grant. An empty answer means the netns-mode daemon holds every one.
// An unknown token is an error, never an empty answer.
func netnsDaemonMissing(tokens []string) ([]string, error) {
	var missing []string
	for _, token := range tokens {
		bits, ok := capsRequired[token]
		if !ok {
			return nil, fmt.Errorf("unknown capability token %q (supported: %s)", token, capsAccepted())
		}
		for _, bit := range bits {
			if slices.Contains(netnsDaemonCapBits, bit) {
				continue
			}
			name, err := setcapName(bit)
			if err != nil {
				return nil, err
			}
			if !slices.Contains(missing, name) {
				missing = append(missing, name)
			}
		}
	}
	return missing, nil
}

// daemonHeldCaps answers, in declaration order and once each, the setcap names
// of the capabilities the lacks-caps= tokens name that the process which will
// run ze holds. An empty answer means ze will hold none of them. An unknown
// token is an error, never an empty answer.
//
// The credential judged is the one the caps= gate judges. In the per-test
// netns mode ze is dropped to ZE_TEST_UID and holds exactly netnsDaemonCapBits,
// whatever the root runner holds, so a token is held when the grant carries
// its bits. Off netns mode the runner and ze share one credential, so a token
// is held when hasCaps answers present for it alone: the mirror of caps=, which
// runs a test only when every token is held.
func daemonHeldCaps(tokens []string) ([]string, error) {
	var held []string
	for _, token := range tokens {
		bits, ok := capsRequired[token]
		if !ok {
			return nil, fmt.Errorf("unknown capability token %q (supported: %s)", token, capsAccepted())
		}
		holds, err := daemonHoldsToken(token, bits)
		if err != nil {
			return nil, err
		}
		if !holds {
			continue
		}
		for _, bit := range bits {
			name, nameErr := setcapName(bit)
			if nameErr != nil {
				return nil, nameErr
			}
			if !slices.Contains(held, name) {
				held = append(held, name)
			}
		}
	}
	return held, nil
}

// daemonHoldsToken reports whether the process that will run ze holds every
// capability bit of one token (see daemonHeldCaps for which credential).
func daemonHoldsToken(token string, bits []int) (bool, error) {
	if netnsActive() {
		for _, bit := range bits {
			if !slices.Contains(netnsDaemonCapBits, bit) {
				return false, nil
			}
		}
		return true, nil
	}
	return hasCaps([]string{token})
}

// capsAccepted lists the accepted tokens for an error message, derived from the
// table so a new capability cannot be added without the diagnostic naming it
// (ai/rules/evidence.md).
func capsAccepted() string {
	names := make([]string, 0, len(capsRequired))
	for name := range capsRequired {
		names = append(names, name)
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}

// hasCaps reports whether this process holds every capability the named tokens
// require. An error reports an unknown set and MUST fail admission.
// It is a package var, not a direct call, so a test can drive BOTH
// polarities of the gate on any host: asserting only the host's real answer
// makes the test vacuous in exactly the environment where the suite runs for
// real (the QEMU VM, where the capabilities are present and the "skips without
// them" branch is never taken). Same seam as interfaceByName in
// internal/component/ike/engine/doctor.go.
//
// This is a deliberate, precedented exception to the "no global mutable state"
// rule in ai/rules/go-standards.md: it is a test seam, never written in
// production (only probeCaps's result is read), and it mirrors interfaceByName
// in internal/component/ike/engine/doctor.go and in
// internal/component/doctor/checks_listener.go.
var hasCaps = func(tokens []string) (bool, error) {
	n := 0
	for _, t := range tokens {
		required, ok := capsRequired[t]
		if !ok {
			return false, fmt.Errorf("unknown capability token %q (supported: %s)", t, capsAccepted())
		}
		n += len(required)
	}
	if n == 0 {
		return true, nil
	}
	bits := make([]int, 0, n)
	for _, t := range tokens {
		bits = append(bits, capsRequired[t]...)
	}
	return probeCaps(bits...)
}

// skipReasonNetnsLink is the skip reason applied by applyNetnsLinkGate. It names
// both targets that DO provision the links, so the reader's next step is one
// command rather than a source dive.
const skipReasonNetnsLink = "option=netns-link (needs the per-test netns launch mode; run via ./le test qemu netns, or ./le test qemu netns on Linux)"

// applyNetnsLinkGate skips a record that declared `option=netns-link` when the
// per-test netns launch mode is off.
//
// The option declares a PREREQUISITE, so a runner that cannot satisfy it must
// SKIP, not run. provisionNetnsLinks is reachable only from the netns arm of
// runOrchestrated (runner_exec.go), so off netns mode the interface is never
// created and the option is silently inert -- a fail-open gate
// (ai/rules/evidence.md). The test then runs against a kernel missing
// the interface it asked for and fails on a symptom far from the cause. Two
// shapes of that in the 2026-07-25 `./le test qemu all` run, which
// sets no ZE_TEST_NETNS:
//
//   - all 8 needs-linux test/ospf and all 3 test/ospfv3 tests provision their
//     OSPF interface here (eth0/eth1/nbma0/ptmp0). Without it
//     resolveOSPFInterface (internal/plugins/ospf/transport/backend_linux.go:41)
//     fails "Link not found", the ospf engine exits 1, plugin startup never
//     completes, and each test dies on its observer's unrelated-looking TLS
//     connect timeout. Teaching OSPF to tolerate a missing active link is
//     explicitly NOT the fix.
//   - test/policy/policy-next-hop's next-hop then has no connected route, so
//     RouteAdd returns "network is unreachable" and takes policy-routes down.
//
// Provisioning the links outside netns mode is NOT the alternative: they are
// named eth0/eth1/..., so creating them would touch the caller's REAL host
// namespace -- the one thing the per-test netns launch mode and its host-safety
// gate exist to guarantee never happens.
//
// It replaces a weaker reason on purpose: netns mode implies Linux plus the
// runner's CAP_SYS_ADMIN, so this requirement subsumes
// needs-linux[:caps=net-admin], and the targets it names are the ones that
// actually run these tests (`./le test qemu all` never will).
func applyNetnsLinkGate(r *Record) {
	if len(r.NetnsLinks) > 0 && !netnsActive() {
		r.SkipReason = skipReasonNetnsLink
	}
}

// NeedsGuest answers whether this host skips the .ci at path because it
// declares `option=needs-linux` and the host is not Linux or lacks a declared
// capability. Such a test's home is the QEMU guest (`le test qemu all`),
// and the answer is this parser's own skip decision, so a caller routing the
// test there never restates the gate.
// A test declaring lacks-caps= answers false: the guest's runner is root and
// its netns-mode daemon is granted the systemd unit's set, so the guest skips
// it too, and its only home is an unprivileged Linux host.
// A probe failure returns an error, not a placement decision.
func NeedsGuest(path string) (bool, error) {
	record, err := ParseCIFile(path)
	if err != nil {
		return false, err
	}
	return record.NeedsGuest(), nil
}

// NeedsGuest reports the guest placement of a parsed record, including its
// host capability decision. A lacks-caps case must run on an unprivileged host.
func (record *Record) NeedsGuest() bool {
	return record.NeedsLinux && len(record.LacksCaps) == 0 && record.SkipReason != ""
}
