// Design: docs/architecture/testing/interop.md -- the Docker stand-in of the real VPP deployment proof
// Related: ui_fixture_le_evidence_vpp_answers.go -- the fixture that builds and runs this stand-in

package fixture

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// vppProofRow is what one scenario of `le test deployment vpp` owes the fixture
// when each answer it asks for is there at once.
type vppProofRow struct {
	scenario string
	// checks is the number of checks in its report, calls the number of Docker
	// calls that the stand-in records.
	checks int
	calls  int
	// starts names the configuration of each Ze it starts, in order.
	starts []string
	// kills names what it ends with SIGKILL, in order: the configuration of a Ze,
	// or vppKilledProcess. Every other Ze ends on SIGTERM.
	kills []string
}

// vppKilledProcess stands in vppProofRow.kills for the process of VPP.
const vppKilledProcess = "vpp"

// The calls behind one step of the proof. Each name is the helper in
// internal/le/test/deployment that makes them.
const (
	vppCallsStart    = 2  // startEvidenceDaemonWithEnv: stageConfig, then the daemon.
	vppCallsReload   = 2  // reloadEvidenceConfig: tee, then SIGHUP through pkill.
	vppCallsHold     = 2  // startNAT44TCPHold: rm of its step files, then the probe.
	vppCallsSource   = 4  // checkNAT44SourceTraffic: TCP, UDP, sniffer, ping.
	vppCallsFarGRE   = 4  // setupNAT44FarGRE: ip link del, then three commands.
	vppCallsNATLinks = 23 // bringUpNAT44Links: 3 link del, 7 vppctl, 13 configure.
	vppCallsNATState = 3  // Addresses, static mappings, interfaces.

	vppCallsStopAny   = 3                   // stopAnyVPP: pkill, pgrep, cleanManagedVPPSockets.
	vppCallsWaitStart = 1 + vppCallsStart   // startFWWaitZe: rm of ssh.addr first.
	vppCallsSnapshot  = 2                   // snapshotFWWaitReceiver: SIGUSR1 through pkill, cat.
	vppCallsReceiver  = 2                   // startFWWaitReceiver: rm of its stats file, the probe.
	vppCallsCLI       = 2                   // fwWaitQueryCLI, queryTelemetryCLI: cat ssh.addr, ze cli.
	vppCallsWaitEnd   = 1 + vppCallsStopAny // The deferred stop of Ze, then of VPP.
	// setupFWWaitTopology: stopAnyVPP, mkdir, 4 netns del, 4 link del, 40
	// configure, the receiver and the sender.
	vppCallsWaitSetup = vppCallsStopAny + 1 + 4 + 4 + 40 + vppCallsReceiver + 1
	// teardownFWWaitTopology: the sender, the receiver, 4 netns del.
	vppCallsWaitTeardown = 2 + 4

	vppCallsRate    = 2 // measureLRRate: receiver and sender. The receiver ends by itself.
	vppCallsShowVPP = 2 * vppCallsCLI
	// injectTelemetryDropTraffic: tee, show interface, 3 to make pg0 in a VPP that
	// has none, new, enable-stream, show packet-generator, delete.
	vppCallsInject = 9

	// traceCleartextFrame: 2 clear, trace add, new, enable-stream, show
	// packet-generator, show trace, show errors, delete.
	vppCallsFrame = 9
	// traceMPLSFrame is the same without `clear errors` and `show errors`.
	vppCallsLabelFrame = 7

	// The stand-in lists an object once more after the Ze that lacks it started,
	// so a removal takes one poll more than its answer.
	vppCallsRemovalPoll = 1
)

// What runShared calls around its scenarios.
const (
	// Image inspect, create, the external VPP, show version, createLoopback (3).
	vppCallsBefore = 1 + 1 + 1 + 1 + 3
	// The removal of the container.
	vppCallsAfter = 1
)

// The frames of runCleartextProbe: vppCleartextProbeFrames, vppDualFormProbeFrames
// and vppAC10ProbeFrames. Eight of them read the counters of both SAs
// (checksSACounters): the six that an SA decrypts or refuses as a replay, and the
// two ESP frames that match no SA.
const (
	vppProofFrames        = 6 + 5 + 8
	vppProofCounterFrames = 8
)

// vppProofRows lists the default scenarios in the order they run. It is written here
// and not read from the producer, so the test fails when the producer loses one.
// The terms of each sum stand in the order the producer makes the calls. A scenario
// on a managed VPP starts with the cleanManagedVPPSockets of the scenario loop.
func vppProofRows() []vppProofRow {
	// runTrafficClassify with one class: start, policer, classify tables,
	// features, stop, then start, policer, stop.
	classify := vppCallsStart + 3 + 1 + vppCallsStart + 1 + vppCallsRemovalPoll + 1
	// runFIB: clean, peer, start, installed, pkill of the peer, withdrawn, stop.
	peerRoute := 1 + 1 + 1 + vppCallsStart + 1 + 1 + 1 + 1
	// checkFWWaitControl and checkFWWaitBoot: stop, reset, start, snapshot, end.
	waitBoot := vppCallsStopAny + 1 + vppCallsWaitStart + vppCallsSnapshot + vppCallsWaitEnd
	// runFWWaitExternalSubcase: stop, reset, start, pid, kill, pid, ACLs until the
	// refusal shows, reset, ACLs, interface, TAP, snapshot, reload, pid, snapshot, end.
	conflict := vppCallsStopAny + 1 + vppCallsWaitStart + 1 + 1 + 1 + 1 + 1 + 1 + 1 + 1 + vppCallsSnapshot +
		vppCallsReload + 1 + vppCallsSnapshot + vppCallsWaitEnd
	// checkNAT44ZeRestartPreserved: two holds, the end of Ze, a touch, start, a touch, state.
	preserved := 2*vppCallsHold + 1 + 1 + vppCallsStart + 1 + vppCallsNATState

	return []vppProofRow{
		{
			scenario: "ipsec",
			// realVPPIPsecNumbers: ipsec-spd-number, ipsec-sa-number,
			// ipsec-sa-named-by-entry, ipsec-spd-delete-keeps-sa,
			// ipsec-dead-binding, ipsec-numbers-removed.
			// runIPsec: wan-interface-resolve, operator-spd, wan-rebind, rekey,
			// close-cleanup, sa-list, aead-key, ecn-flags, spd-policies.
			// runCleartextProbe: install, the frames, readback, 5 of the catch-all.
			checks: 6 + 9 + 1 + vppProofFrames + 1 + 5,
			// The numbers probe, which asks all its questions in one call.
			calls: 1 +
				// prepareIPsecInterfaces, show interface, probe, SA list, SA, SPD.
				4 + 1 + 1 + 1 + 1 + 1 +
				// createCleartextInterface, probe, SPD, SA list, both SAs.
				4 + 1 + 1 + 1 + 2 +
				vppProofFrames*vppCallsFrame + vppProofCounterFrames*2 +
				// show ipsec spd, readback, 3 catch-all stages with 2 frames, cleanup.
				1 + 1 + 3 + 2*vppCallsFrame + 2,
		},
		{
			scenario: "ipv4-fib",
			checks:   2,
			// The first Ze of the run also has the proof ask for `show version` once.
			calls:  peerRoute + 1,
			starts: []string{"fib.conf"},
		},
		{scenario: "mpls-fib", checks: 2, calls: peerRoute, starts: []string{"mpls-fib.conf"}},
		{
			scenario: "mpls-label-pop",
			checks:   7,
			// 2 cleans, start, MPLS FIB, MPLS interface, CLI, 2 frames, reload, MPLS
			// FIB, CLI on the address already read, stop.
			calls:  1 + 1 + vppCallsStart + 1 + 1 + vppCallsCLI + 2*vppCallsLabelFrame + vppCallsReload + 1 + 1 + 1,
			starts: []string{"mpls-label-pop.conf"},
		},
		{
			scenario: "fib-ecmp",
			checks:   3,
			// 2 cleans, start, a query, twice a reload with its query, stop.
			calls:  1 + 1 + vppCallsStart + 1 + 2*(vppCallsReload+1) + 1,
			starts: []string{"fib-ecmp.conf"},
		},
		{
			scenario: "fib-stale-sweep",
			checks:   5,
			// createAddressedLoopback, start, query, kill, query, start, control,
			// stale, control, reload, control, stop.
			calls:  4 + vppCallsStart + 1 + 1 + 1 + vppCallsStart + 1 + 1 + 1 + vppCallsReload + 1 + 1,
			starts: []string{"fib-stale-before.conf", "fib-stale-after.conf"},
			// killVPPProcess leaves the route of the first Ze behind.
			kills: []string{"fib-stale-before.conf"},
		},
		{
			scenario: "fib-vrf-table",
			checks:   6,
			// 2 cleans, mkdir, start, 2 table reads, 3 installed, table 0, touch,
			// withdrawn, 2 kept, touch, 2 cleared, stop.
			calls:  1 + 1 + 1 + vppCallsStart + 2 + 3 + 1 + 1 + 1 + 2 + 1 + 2 + 1,
			starts: []string{"fib-vrf-table.conf"},
		},
		{
			scenario: "traffic-interface-class",
			checks:   3,
			// Twice start, policer, features, stop. Then start, policer, stop.
			calls:  2*(vppCallsStart+2+1) + vppCallsStart + 1 + vppCallsRemovalPoll + 1,
			starts: slices.Repeat([]string{"traffic.conf"}, 3),
		},
		{scenario: "traffic-protocol-class", checks: 2, calls: classify, starts: slices.Repeat([]string{"traffic-proto.conf"}, 2)},
		{scenario: "traffic-dscp-class", checks: 2, calls: classify, starts: slices.Repeat([]string{"traffic-dscp.conf"}, 2)},
		{
			scenario: "traffic-multi-class",
			checks:   2,
			// Two policers and no classify tables. Both go in the same poll.
			calls:  vppCallsStart + 2 + 1 + 1 + vppCallsStart + 2 + vppCallsRemovalPoll + 1,
			starts: slices.Repeat([]string{"traffic-mc.conf"}, 2),
		},
		{
			scenario: "firewall-acl",
			checks:   3,
			// Start, ACL, binding, stop. Start, ACL, stop. Start, ACL, stop.
			calls:  vppCallsStart + 2 + 1 + vppCallsStart + 1 + 1 + vppCallsStart + 1 + vppCallsRemovalPoll + 1,
			starts: slices.Repeat([]string{"firewall.conf"}, 3),
		},
		{
			scenario: "firewall-nat44",
			// 7 in runFirewallNAT44, 3 in runNAT44EventChecks, 3 in
			// runNAT44LifecycleChecks, and removed.
			checks: 7 + 3 + 3 + 1,
			// setupNAT44Topology: stop and start of VPP, mkdir, 4 netns, links, servers.
			calls: 3 + 1 + 4 + vppCallsNATLinks + 3 +
				// start, controls: TCP, UDP, sniffer, ping, DNAT, TTL 1.
				vppCallsStart + 6 +
				vppCallsReload + vppCallsSource + // masquerade-reply
				2*3 + 2 + // router-reachable: 3 for each TTL, outbound, TTL 1
				vppCallsReload + 1 + // dnat-reply
				vppCallsHold + vppCallsReload + 1 + // recommit-keeps-session
				vppCallsReload + vppCallsSource + 1 + // snat-reply
				vppCallsReload + 2 + // range-shrunk
				vppCallsHold + 1 + vppCallsReload + 1 + 1 + 1 + vppCallsReload + // failed-apply
				1 + // the tunnel server
				vppCallsReload + 1 + vppCallsFarGRE + vppCallsReload + 4 + // late-interface
				1 + vppCallsFarGRE + vppCallsReload + 4 + // interface-remade
				2*vppCallsReload + 1 + vppCallsReload + 2 + 1 + 1 + vppCallsStart + 2 + // address-follow
				3 + // 2 ip del, and the tunnel server
				vppCallsReload + 1 + vppCallsHold + 2*(vppCallsReload+2) + 1 + // snat-masquerade-swap
				vppCallsReload + 1 + 1 + vppCallsNATState + 1 + vppCallsStart + 1 + // ze-restart (a)
				2*(vppCallsReload+preserved) + // ze-restart (b) and (c)
				3 + vppCallsNATLinks + 2*3 + 1 + vppCallsNATState + 2 + // vpp-restart
				vppCallsReload + 1 + vppCallsNATState + // removed
				1 + 3, // stop of Ze, and of the 3 servers
			// The first, the one after the offline move, and one for each ze-restart.
			starts: slices.Repeat([]string{"firewall-nat44.conf"}, 1+1+3),
			// ze-restart (c) is the crash of Ze.
			kills: []string{"firewall-nat44.conf"},
		},
		{
			scenario: "firewall-links-wait",
			checks:   11,
			calls: vppCallsWaitSetup +
				waitBoot + // control-unprotected
				waitBoot + // boot
				// boot-and-third-link-snat: a sender, reset, reload, snapshot, its stop.
				waitBoot + 1 + 1 + vppCallsReload + vppCallsSnapshot + 1 +
				// commit-enable-and-add-firewall: (a), then start, snapshot, pid,
				// reload, pid, reset, snapshot, pid.
				waitBoot + vppCallsReload + vppCallsWaitStart + vppCallsSnapshot + 1 + vppCallsReload + 1 + 1 +
				vppCallsSnapshot + 1 + vppCallsWaitEnd +
				// commit-third-link (a): stop, start, sender, reset, reload, snapshot,
				// stop of the sender, end.
				vppCallsStopAny + vppCallsWaitStart + 1 + 1 + vppCallsReload + vppCallsSnapshot + 1 + vppCallsWaitEnd +
				// (b): start, receiver, reset, sender, reload, 2 snapshots, 2 stops, end.
				vppCallsWaitStart + vppCallsReceiver + 1 + 1 + vppCallsReload + 2*vppCallsSnapshot + 2 + vppCallsWaitEnd +
				// commit-flowspec-churn, one attempt: stop, peer, start, receiver,
				// sender, 2 resets, reload, 2 snapshots, 3 stops, end.
				vppCallsStopAny + 1 + vppCallsWaitStart + vppCallsReceiver + 1 + 2 + vppCallsReload +
				2*vppCallsSnapshot + 3 + vppCallsWaitEnd +
				// vpp-killed: stop, start, snapshot, pid, reset, kill, pid, interface,
				// TAP, snapshot, end.
				vppCallsStopAny + vppCallsWaitStart + vppCallsSnapshot + 1 + 1 + 1 + 1 + 1 + 1 + vppCallsSnapshot + vppCallsWaitEnd +
				// commit-tunnels: stop, far tunnels (3 del, 10, wg-setup, 2), peer,
				// start, 3 senders, reset, reload, snapshot, 4 stops, end, 3 del.
				vppCallsStopAny + 3 + 10 + 1 + 2 + 1 + vppCallsWaitStart + 3 + 1 + vppCallsReload + vppCallsSnapshot + 4 +
				vppCallsWaitEnd + 3 +
				// external-vpp-commits: far IPIP (del, 4), 2 senders, both subcases,
				// for (b) the pid of the new VPP and its plugins, 2 stops, del.
				1 + 4 + 2 + 2*conflict + 2 + 2 + 1 +
				// commit-bgp-dualstack: stop, peer, start, reload, CLI, end, peer.
				vppCallsStopAny + 1 + vppCallsWaitStart + vppCallsReload + vppCallsCLI + vppCallsWaitEnd + 1 +
				// ospf-refusal-down: stop, start, CLI, pid, STOP, CLI, kill, CLI, end.
				vppCallsStopAny + vppCallsWaitStart + vppCallsCLI + 1 + 1 + vppCallsCLI + 1 + vppCallsCLI + vppCallsWaitEnd +
				vppCallsWaitTeardown + 1,
			// One for each of the 11 checks, and a second one in
			// commit-enable-and-add-firewall, commit-third-link and external-vpp-commits.
			starts: slices.Repeat([]string{"firewall-links-wait.conf"}, 11+3),
			// vpp-killed, both subcases of external-vpp-commits, ospf-refusal-down.
			kills: slices.Repeat([]string{vppKilledProcess}, 1+2+1),
		},
		{
			scenario: "firewall-links-wait-pppoe",
			checks:   1,
			// Setup, stop, start, 2 batches of reset, clients and snapshot, end.
			calls: 1 + vppCallsWaitSetup + vppCallsStopAny + vppCallsWaitStart + 2*(1+1+vppCallsSnapshot) + vppCallsWaitEnd +
				vppCallsWaitTeardown,
			starts: []string{"firewall-links-wait.conf"},
		},
		{
			scenario: "firewall-limit-rate",
			checks:   6,
			// setupLimitRateTopology: stop, 2 netns del, 2 link del, 17, the MAC.
			calls: 1 + vppCallsStopAny + 2 + 2 + 17 + 1 +
				// start, 2 trace commands, burst, trace, 4 rates, end.
				vppCallsStart + 2 + 1 + 1 + 4*vppCallsRate + 1 + vppCallsStopAny +
				// NAT trace: start, NAT interfaces, features, 2, burst, trace, end.
				vppCallsStart + 1 + 1 + 2 + 1 + 1 + 1 + vppCallsStopAny +
				// teardownLimitRateTopology.
				vppCallsStopAny + 2,
			starts: []string{"firewall-limit-rate.conf", "firewall-limit-rate-nat-trace.conf"},
		},
		{
			scenario: "telemetry-stat-groups",
			checks:   4,
			// clean, stop, nproc, rm, start.
			calls: 1 + vppCallsStopAny + 1 + 1 + vppCallsStart +
				1 + vppCallsShowVPP + 1 + // default-6-groups: metrics, show vpp, pid
				vppCallsInject + 1 + // live-error-update
				vppCallsReload + 1 + 1 + vppCallsShowVPP + // hot-reload-workers
				// per-node-counters-on: reload, pid, startup.conf, traffic, metrics, show vpp.
				vppCallsReload + 1 + 1 + vppCallsInject + 1 + vppCallsShowVPP +
				1 + vppCallsStopAny,
			starts: []string{"telemetry-stat-groups.conf"},
		},
	}
}

// vppContainerFault answers what is wrong with the containers of one proof run whose
// container names begin with prefix, or "". The run MUST make one container, and
// remove that same one as its last call.
func vppContainerFault(calls []string, prefix string) string {
	var tb textbuf.Buffer
	named := func(call string) string {
		for word := range strings.FieldsSeq(call) {
			if strings.HasPrefix(word, prefix) {
				return word
			}
		}
		return ""
	}
	created, removed := "", ""
	for i, call := range calls {
		switch verb, _, _ := strings.Cut(call, " "); verb {
		case actionCreate, actionRun:
			if created != "" {
				return tb.Str("made a second container: ").Str(head(call, 300)).String()
			}
			if created = named(call); created == "" {
				return tb.Str("made a container of another name: ").Str(head(call, 300)).String()
			}
		case "rm":
			removed = named(call)
			if removed != created {
				return tb.Str("removed ").Quoted(removed).Str(" after it made ").Quoted(created).String()
			}
			if i != len(calls)-1 {
				return tb.Str("made ").Int(int64(len(calls) - 1 - i)).Str(" calls after it removed its container").String()
			}
		}
	}
	if created == "" {
		return "made no container"
	}
	if removed == "" {
		return tb.Str("left its container ").Str(created).String()
	}
	return ""
}

// vppDaemonStarts answers the configuration of each Ze that calls start, in order. A
// signal to a Ze names the same command line, and is no start.
func vppDaemonStarts(calls []string) []string {
	var starts []string
	for _, call := range calls {
		_, rest, found := strings.Cut(call, " start /run/ze/")
		if !found {
			continue
		}
		if strings.Contains(call, " pkill ") {
			continue
		}
		conf, _, _ := strings.Cut(rest, "/")
		starts = append(starts, conf)
	}
	return starts
}

// vppKills answers what calls end with SIGKILL, as vppProofRow.kills names it.
func vppKills(calls []string) []string {
	var kills []string
	for _, call := range calls {
		if !strings.Contains(call, "kill -9 ") && !strings.Contains(call, "kill -KILL ") {
			continue
		}
		_, rest, found := strings.Cut(strings.ReplaceAll(call, "\\.", "."), " start /run/ze/")
		if !found {
			kills = append(kills, vppKilledProcess)
			continue
		}
		conf, _, _ := strings.Cut(rest, "/")
		kills = append(kills, conf)
	}
	return kills
}

// vppProofCallFault judges the calls of one deployment run against rows, or answers
// "". The calls of a scenario follow those of the one before, so the cost of each row
// says which calls are its own. Within them the starts and the kills have to be the
// row's, one for one. A query that is repeated, or any call more or less, moves every
// later scenario off its place, and the total.
func vppProofCallFault(calls []string, rows []vppProofRow) string {
	want := vppCallsBefore + vppCallsAfter
	for i := range rows {
		want += rows[i].calls
	}
	fault := ""
	if len(calls) != want {
		var tb textbuf.Buffer
		fault = tb.Str("made ").Int(int64(len(calls))).Str(" Docker calls, want ").Int(int64(want)).Str("; ").String()
	}
	from := vppCallsBefore
	for i := range rows {
		to := min(from+rows[i].calls, len(calls))
		own := calls[min(from, to):to]
		if starts := vppDaemonStarts(own); !slices.Equal(starts, rows[i].starts) {
			return fault + vppScenarioFault(rows[i].scenario, from+1, to, ", started Ze on ", starts, rows[i].starts) + uiLeEvidenceVppAnswersTally(own)
		}
		if kills := vppKills(own); !slices.Equal(kills, rows[i].kills) {
			return fault + vppScenarioFault(rows[i].scenario, from+1, to, ", killed ", kills, rows[i].kills) + uiLeEvidenceVppAnswersTally(own)
		}
		from = to
	}
	if fault != "" {
		return fault + "and every start and kill is in its place:\n" + uiLeEvidenceVppAnswersTally(calls)
	}
	return ""
}

// vppScenarioFault says what one scenario did in its calls first to last, and what its
// row wants.
func vppScenarioFault(scenario string, first, last int, did string, got, want []string) string {
	var tb textbuf.Buffer
	tb.Str("scenario ").Quoted(scenario).Str(", calls ").Int(int64(first)).Str(" to ").Int(int64(last))
	tb.Str(did).Byte('[').Str(strings.Join(got, " ")).Str("], want [").Str(strings.Join(want, " ")).Str("]:\n")
	return tb.String()
}

// vppEvidenceProofsSource is the second file of the stand-in that
// vppEvidenceHelperSource starts. It plays what the deployment proof asks of its
// container: VPP, Ze, the probes and the far ends. Each answer follows from the
// configuration the proof gave Ze and from the commands before it, so a proof that
// programs another thing, or asks in another order, gets another answer. Where a part
// of an answer is fixed, a comment that begins with FIXED says what that proves.
const vppEvidenceProofsSource = `package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The configuration files of the scenarios that this file plays.
const (
	natConf      = "firewall-nat44.conf"
	waitConf     = "firewall-links-wait.conf"
	limitConf    = "firewall-limit-rate.conf"
	limitNATConf = "firewall-limit-rate-nat-trace.conf"
	statsConf    = "telemetry-stat-groups.conf"
)

func playedHere(conf string) bool {
	switch conf {
	case natConf, waitConf, limitConf, limitNATConf, statsConf:
		return true
	}
	return false
}

func readState(name string) string {
	data, _ := os.ReadFile(statePath(name))
	return string(data)
}

// writeState publishes by rename: another stand-in process polls these files.
func writeState(name, text string) {
	staged := statePath("." + name + "." + strconv.Itoa(os.Getpid()))
	if err := os.WriteFile(staged, []byte(text), 0644); err != nil {
		os.Exit(125)
	}
	if err := os.Rename(staged, statePath(name)); err != nil {
		os.Exit(125)
	}
}

func stateNumber(name string) int {
	number, _ := strconv.Atoi(readState(name))
	return number
}

func between(text, before, after string) string {
	_, rest, found := strings.Cut(text, before)
	if !found {
		return ""
	}
	value, _, found := strings.Cut(rest, after)
	if !found {
		return ""
	}
	return value
}

// containerCommand answers the command that runs inside the container of the
// deployment proof, and nil for a call about another container.
func containerCommand(args []string) []string {
	for i, arg := range args {
		if strings.HasPrefix(arg, "ze-vpp-evidence-") {
			return args[i+1:]
		}
	}
	return nil
}

// proofExec answers one docker exec of the deployment proof, and reports false
// for a call that dockerExec plays.
func proofExec(args []string) bool {
	command := containerCommand(args)
	if len(command) == 0 {
		return false
	}
	line := strings.Join(command, " ")
	last := command[len(command)-1]
	answer := func(text string) bool {
		record(args)
		fmt.Print(text)
		return true
	}
	switch {
	case command[0] == "pkill":
		return proofSignal(args, command)
	case command[0] == "pgrep":
		pid := readState("vpp-pid")
		record(args)
		if pid == "" {
			os.Exit(1)
		}
		fmt.Println(pid)
		return true
	case command[0] == "kill":
		record(args)
		if command[1] == "-9" {
			vppWasKilled()
		}
		return true
	case strings.Contains(line, "/nat44-probe-linux-"):
		record(args)
		natProbe(command)
		return true
	case strings.Contains(line, "/fw-wait-probe-linux-"):
		record(args)
		waitProbe(command)
		return true
	case strings.Contains(command[0], "/ipsec-vpp-linux-"):
		return answer(ipsecProbe(args, command))
	case strings.Contains(command[0], "/ipsec-numbers-linux-"):
		return answer(numbersProbe(command))
	case command[0] == "vpp":
		record(args)
		startExternalVPP()
		return true
	case command[0] == "vppctl":
		return proofQuery(args, strings.Join(command[3:], " "))
	case len(command) == 3 && command[1] == "start":
		conf := filepath.Base(filepath.Dir(command[2]))
		if !playedHere(conf) {
			return false
		}
		record(args)
		proofDaemon(conf)
		return true
	case len(command) == 4 && command[1] == "cli":
		switch last {
		case "show bgp peer | json":
			return answer(bgpPeers())
		case "show ospf interface | json":
			state := "PointToPoint"
			if hasState("ospf-down") || !strings.Contains(readState("config."+waitConf), "\nospf {") {
				state = "Down"
			}
			return answer("{\"interfaces\":[{\"name\":\"in0\",\"state\":\"" + state + "\"}]}\n")
		case "show vpp | json":
			return answer("{\"enabled\":true,\"start-method\":\"exec\",\"connected\":true,\"api-socket\":\"/run/ze-vpp/api.sock\",\"telemetry\":" + statsStatus() + "}\n")
		case "show vpp | telemetry | json":
			return answer(statsStatus() + "\n")
		}
		return false
	case command[0] == "tee" && strings.HasPrefix(last, "/run/vpp/"):
		_, _ = io.ReadAll(os.Stdin)
		return answer("")
	case command[0] == "touch" && strings.Contains(last, "/firewall-nat44-steps/"):
		setState("step." + filepath.Base(last))
		return answer("")
	case command[0] == "rm" && strings.Contains(last, "/firewall-nat44-steps/"):
		clearState("step." + filepath.Base(last))
		return answer("")
	case command[0] == "ln":
		// Ze reaches the restarted VPP only now, and programs it again.
		writeState("nat-applied", readState("nat-config"))
		return answer("")
	case command[0] == "cat" && strings.HasSuffix(last, ".json"):
		return answer(receiverStats(filepath.Base(last)))
	case command[0] == "cat" && filepath.Base(last) == "ssh.addr" && playedHere(filepath.Base(filepath.Dir(last))):
		return answer("127.0.0.1:22222\n")
	case command[0] == "cat" && last == "/run/ze-vpp/startup.conf":
		counters := "off"
		if perNodeCounters() {
			counters = "on"
		}
		return answer("statseg {\n  per-node-counters " + counters + "\n}\n")
	case command[0] == "bash" && strings.Contains(line, "/dev/tcp/127.0.0.1/9100"):
		return answer("HTTP/1.0 200 OK\r\nContent-Type: text/plain\r\n\r\n" + statsMetrics())
	// FIXED: a host with more than one CPU. It has the proof ask for the vector rate of
	// a worker thread too. It does not prove what the proof does on one CPU.
	case command[0] == "nproc":
		return answer("4\n")
	case line == "ip -j link show dev in0":
		flags := "\"BROADCAST\",\"UP\""
		if hasState("links-held") {
			flags = "\"BROADCAST\""
		}
		return answer("[{\"ifname\":\"in0\",\"flags\":[" + flags + "]}]\n")
	case strings.HasSuffix(line, "-o link show peer-lrout"):
		return answer("3: peer-lrout: <BROADCAST,UP> mtu 1500 link/ether 02:00:00:00:62:22 brd ff:ff:ff:ff:ff:ff\n")
	case strings.HasPrefix(line, "ip netns exec nat-in ping "):
		setState("nat-ping")
		return answer("1 packets transmitted, 1 received\n")
	}
	return false
}

// --- The daemon ---

// proofDaemon plays one Ze: it applies its configuration, says so, and runs
// until a signal ends it. What a signal changes is applied by the process that
// sends it, which then has this one print the lines (say).
func proofDaemon(conf string) {
	data, _ := os.ReadFile(filepath.Join(readWork(), "ze", conf, "ze.conf"))
	body := string(data)
	clearState("stop." + conf)
	clearState("say." + conf)
	if refusal := apply(conf, body); refusal != "" {
		fmt.Println("error: " + refusal)
		os.Exit(1)
	}
	lines := []string{"Ze running. Press Ctrl+C to stop."}
	if strings.Contains(body, "\nfirewall {") {
		lines = append(lines, "firewall config applied")
	}
	if strings.Contains(body, "\ntraffic {") {
		lines = append(lines, "traffic-control config applied")
	}
	if flowSpecRuns(body) {
		for range 3 {
			lines = append(lines, "firewall: apply pass completed owners=flowspec")
		}
	}
	fmt.Println(strings.Join(lines, "\n"))
	runUntilStopped(conf, func() {
		if text := readState("say." + conf); text != "" {
			fmt.Println(text)
			clearState("say." + conf)
		}
	})
}

// flowSpecRuns reports whether Ze has a FlowSpec peer that announces.
func flowSpecRuns(body string) bool {
	return strings.Contains(body, "internal flowspec-firewall;") && hasState(waitProbeKey("bgp-flowspec", ""))
}

// runUntilStopped bounds each long-lived stand-in at ten minutes.
func runUntilStopped(key string, step func()) {
	for range 30000 {
		if hasState("stop." + key) {
			clearState("stop." + key)
			return
		}
		step()
		time.Sleep(20 * time.Millisecond)
	}
}

// say has the daemon of conf print text, and returns once it did.
func say(conf, text string) {
	writeState("say."+conf, text)
	for range 500 {
		if !hasState("say." + conf) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// apply programs VPP with body. It answers why Ze refuses body, or "".
func apply(conf, body string) string {
	if conf == natConf {
		if hasState("nat-foreign") && strings.Contains(body, "203.0.113.10-203.0.113.12") {
			return "VPP holds the foreign NAT44 pool address 203.0.113.12; remove it with nat44 add address 203.0.113.12 del"
		}
		if address := between(between(body, "ethernet tap42 {", "]"), "address [ ", "/24"); address != "" {
			writeState("tap42", address)
		}
		writeState("nat-config", body)
		writeState("nat-applied", body)
		return ""
	}
	writeState("config."+conf, body)
	writeState("vpp-config", body)
	clearState("links-held")
	clearState("ospf-down")
	if !strings.Contains(body, "vpp {\n    enabled true;") {
		clearState("vpp-pid")
		return ""
	}
	// VPP loads its plugins and reads its statseg section only while it starts.
	needs := fmt.Sprintf("firewall=%t per-node-counters=%t", strings.Contains(body, "\nfirewall {"),
		strings.Contains(body, "per-node-counters true;"))
	if !hasState("vpp-pid") || needs != readState("vpp-needs") {
		writeState("vpp-needs", needs)
		startManagedVPP()
	}
	return ""
}

func startManagedVPP() {
	started := stateNumber("vpp-starts") + 1
	writeState("vpp-starts", strconv.Itoa(started))
	writeState("vpp-pid", strconv.Itoa(4000+started))
	clearState("stats-pg0")
	clearState("stats-packets")
}

// vppWasKilled plays the restart of a managed VPP that SIGKILL ended, with what
// the ports file has the new one hold before Ze programs it.
func vppWasKilled() {
	startManagedVPP()
	ports, _ := os.ReadFile(filepath.Join(readWork(), "fwwait-ports.cli"))
	body := readState("config." + waitConf)
	if strings.Contains(string(ports), "nat44 add static mapping") && strings.Contains(body, "dnat { to ") {
		setState("links-held")
		say(waitConf, "firewall: VPP already holds a foreign NAT44 static mapping for 10.61.3.1:55555")
	}
	if strings.Contains(string(ports), "create loopback interface") && strings.Contains(body, "limit-rate {") {
		setState("ospf-down")
	}
}

func startExternalVPP() {
	for _, name := range []string{"loops", "nat-applied", "nat-foreign", "tap42"} {
		clearState(name)
	}
	startup, _ := os.ReadFile(filepath.Join(readWork(), "startup.conf"))
	api := "api.sock"
	if strings.Contains(string(startup), "/run/vpp/api.early") {
		api = "api.early"
	}
	_ = os.WriteFile(filepath.Join(readWork(), api), nil, 0644)
	_ = os.WriteFile(filepath.Join(readWork(), "cli.sock"), nil, 0644)
}

// proofSignal plays pkill -<signal> -f <pattern>.
func proofSignal(args, command []string) bool {
	signal, pattern := command[1], strings.ReplaceAll(command[3], "\\.", ".")
	ends := signal == "-15" || signal == "-9"
	if strings.HasPrefix(pattern, "vpp -c") {
		record(args)
		clearState("vpp-pid")
		if strings.Contains(pattern, "/run/vpp/startup.conf") {
			clearState("nat-applied")
			clearState("nat-foreign")
		}
		return true
	}
	if _, rest, found := strings.Cut(pattern, " start /run/ze/"); found {
		conf := strings.TrimSuffix(rest, "/ze.conf$")
		if !playedHere(conf) {
			return false
		}
		record(args)
		if !ends {
			reload(conf)
			return true
		}
		if conf != natConf {
			clearState("vpp-pid")
		}
		if conf == natConf && signal == "-15" && !strings.Contains(readState("nat-applied"), "flush-on-shutdown false;") {
			clearState("nat-applied")
		}
		setState("stop." + conf)
		return true
	}
	key := ""
	if _, rest, found := strings.Cut(pattern, "-vpp-nat44-label "); found {
		key = "nat." + strings.TrimSuffix(rest, "( |$)")
	}
	if _, rest, found := strings.Cut(pattern, "-vpp-fwwait-mode "); found {
		mode, selector, _ := strings.Cut(rest, ".*")
		key = waitProbeKey(mode, selector[strings.LastIndex(selector, " ")+1:])
	}
	if key == "" {
		return false
	}
	record(args)
	if ends {
		clearState(key)
		setState("stop." + key)
		return true
	}
	if signal == "-"+strconv.Itoa(int(syscall.SIGUSR2)) {
		clearState("pppoe-sessions")
	}
	return true
}

func reload(conf string) {
	body := readState("reloaded." + conf)
	if refusal := apply(conf, body); refusal != "" {
		say(conf, "reload error: "+refusal)
		return
	}
	lines := []string{"interface config reloaded via transaction"}
	// FIXED: a FlowSpec pass falls between both parts of each commit. It proves that
	// the proof finds one there. Its retry, for a commit without one, is not played.
	if flowSpecRuns(body) {
		lines = append(lines, "firewall: apply pass completed owners=flowspec")
	}
	say(conf, strings.Join(append(lines, "firewall config reloaded", "sighup reload complete"), "\n"))
}

// --- NAT44 ---

// natPool answers the source addresses VPP translates to, and the interface.
func natPool() (pool []string, outside string) {
	body := readState("nat-applied")
	outside = between(body, "output-interface ", ";")
	if strings.Contains(body, "masquerade;") {
		if outside != "gretun0" {
			return []string{tapAddress()}, outside
		}
		if strings.Contains(body, "tunnel gretun0 {") {
			return []string{"198.51.100.1"}, outside
		}
		return nil, outside
	}
	first, final, found := strings.Cut(between(body, "snat { to \"", "\""), "-")
	if !found {
		return nil, outside
	}
	prefix := first[:strings.LastIndex(first, ".")+1]
	low, _ := strconv.Atoi(strings.TrimPrefix(first, prefix))
	high, _ := strconv.Atoi(strings.TrimPrefix(final, prefix))
	for host := low; host <= high; host++ {
		pool = append(pool, prefix+strconv.Itoa(host))
	}
	return pool, outside
}

func tapAddress() string {
	if address := readState("tap42"); address != "" {
		return address
	}
	return "203.0.113.1"
}

// natReply answers what the server behind target says to a client in namespace,
// or "" when nothing answers, the server not being started included.
func natReply(namespace, target, ttl string) string {
	reply := natRoute(namespace, target, ttl)
	server, _, _ := strings.Cut(reply, " ")
	if !hasState("nat." + server) {
		return ""
	}
	return reply
}

// natRoute is natReply for a network in which every server runs.
func natRoute(namespace, target, ttl string) string {
	body := readState("nat-applied")
	pool, outside := natPool()
	source := "10.44.1.2"
	if namespace == "" {
		source = "203.0.113.1"
	}
	host, port, _ := strings.Cut(target, ":")
	switch port {
	case "9000", "9001":
		if len(pool) > 0 && outside == "tap42" {
			source = pool[0]
		}
		return "outside peer=" + source
	case "9004":
		if !strings.Contains(body, "tunnel gretun0 {") {
			return ""
		}
		if len(pool) > 0 && outside == "gretun0" {
			source = pool[0]
		}
		return "tunnel-outside peer=" + source
	case "8443":
		if strings.Contains(body, "dnat { to ") && host == between(body, "destination-address ", "/32") {
			return "inside-server peer=203.0.113.2"
		}
		return ""
	}
	// The router's own servers. NAT on tap42 costs a packet one TTL (A-23).
	if ttl == "1" && len(pool) > 0 {
		return ""
	}
	return "router peer=203.0.113.2"
}

func probeFlags(command []string) map[string]string {
	flags := map[string]string{}
	for i := 0; i+1 < len(command); i++ {
		if strings.HasPrefix(command[i], "-vpp-") {
			flags[command[i]] = command[i+1]
		}
	}
	return flags
}

func natProbe(command []string) {
	flags := probeFlags(command)
	namespace := ""
	if command[0] == "ip" {
		namespace = command[3]
	}
	switch flags["-vpp-nat44-mode"] {
	case "server":
		key := "nat." + flags["-vpp-nat44-label"]
		clearState("stop." + key)
		setState(key)
		fmt.Println("NAT44-PROBE-READY")
		runUntilStopped(key, func() {})
	case "tcp-client", "udp-client":
		target := flags["-vpp-nat44-tcp"]
		if target == "" {
			target = flags["-vpp-nat44-udp"]
		}
		reply := natReply(namespace, target, flags["-vpp-nat44-ttl"])
		if reply == "" {
			fmt.Println("connect " + target + ": i/o timeout")
			os.Exit(1)
		}
		fmt.Println("NAT44-REPLY:" + reply)
	// FIXED: the second reply of a held session. It is printed once the session is
	// released, whatever happened to NAT, Ze or VPP in between. In
	// recommit-keeps-session, failed-apply, snat-masquerade-swap and ze-restart it proves
	// only that the proof asks. It does not prove that a session lives on. Only a real VPP
	// does.
	case "tcp-hold":
		reply := natReply(namespace, flags["-vpp-nat44-tcp"], "")
		if reply == "" || !strings.Contains(reply, flags["-vpp-nat44-expect"]) {
			fmt.Println("the held session got " + reply)
			os.Exit(1)
		}
		fmt.Println("NAT44-HOLD-BEFORE:" + reply)
		if awaitStep("step." + filepath.Base(flags["-vpp-nat44-go-file"])) {
			fmt.Println("NAT44-HOLD-AFTER:" + reply)
		}
	case "icmp-sniffer":
		clearState("nat-ping")
		fmt.Println("NAT44-SNIFFER-READY")
		if awaitStep("nat-ping") {
			_, peer, _ := strings.Cut(natReply("nat-in", "203.0.113.2:9000", ""), "peer=")
			fmt.Println("NAT44-ICMP-SRC:" + peer)
		}
	}
}

func awaitStep(name string) bool {
	for range 6000 {
		if hasState(name) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

// --- The link wait, rate limit and PPPoE probes ---

func waitProbeKey(mode, subject string) string {
	return "wait." + mode + "." + filepath.Base(subject)
}

func waitProbe(command []string) {
	flags := probeFlags(command)
	mode := flags["-vpp-fwwait-mode"]
	switch mode {
	case "sender":
		key := waitProbeKey(mode, flags["-vpp-fwwait-dst"])
		clearState("stop." + key)
		writeState(key, flags["-vpp-fwwait-local"]+" "+flags["-vpp-fwwait-denied-port"])
		fmt.Println("FWWAIT-SENDER-READY")
		runUntilStopped(key, func() {})
	case "receiver":
		key := waitProbeKey(mode, flags["-vpp-fwwait-stats-file"])
		clearState("stop." + key)
		writeState(key, flags["-vpp-fwwait-denied-port"]+" "+flags["-vpp-fwwait-permit-port"])
		fmt.Println("FWWAIT-RECV-READY")
		runUntilStopped(key, func() {})
	case "bgp-flowspec", "bgp-dualstack":
		key := waitProbeKey(mode, "")
		clearState("stop." + key)
		setState(key)
		fmt.Println("FWWAIT-BGP-READY")
		runUntilStopped(key, func() {})
	case "wg-setup":
		fmt.Println("FWWAIT-WG-READY")
	case "pppoe-client":
		pppoeClients(flags["-vpp-fwwait-sessions"])
	case "rate-sender":
		if hasState("port-trace") {
			setState("port-frames")
		}
		writeState("rate-burst", flags["-vpp-fwwait-rate-kind"]+" "+flags["-vpp-fwwait-rate-bps"]+" "+flags["-vpp-fwwait-permit-bps"])
	case "rate-receiver":
		clearState("rate-burst")
		fmt.Println("FWWAIT-RATE-RECV-READY")
		if awaitStep("rate-burst") {
			fmt.Println("FWWAIT-RATE-STATS:" + rateStats(readState("rate-burst")))
		}
	}
}

// configuredRate is the rate of the running firewall's limit-rate in B/s, or 0.
func configuredRate() int {
	kilobytes, _ := strconv.Atoi(between(between(readState("vpp-config"), "limit-rate {", "}"), "rate ", "kbytes/second"))
	return kilobytes * 1024
}

// rateStats answers what the receiver counts of burst, the kind and both offered rates
// that rate-sender was given: a limited flow passes at the configured rate at most, a
// denied one not at all, and one outside each rule as it was sent.
//
// FIXED: this VPP polices to the octet. That proves that the proof offers the rates it
// means to, and compares what arrived with what is configured. It does not prove how
// exactly a VPP polices, nor the 10% around the rate. Only a real VPP does.
func rateStats(burst string) string {
	words := strings.Fields(burst)
	if len(words) != 3 {
		return "{}"
	}
	body := readState("vpp-config")
	offered, _ := strconv.Atoi(words[1])
	permitted, _ := strconv.Atoi(words[2])
	limited := func(rate int) int {
		if limit := configuredRate(); limit > 0 {
			return min(rate, limit)
		}
		return rate
	}
	denied, flow, fragments, missed := 0, 0, 0, 0
	switch words[0] {
	case "flood-denied-and-permit":
		flow = limited(permitted)
		if !strings.Contains(body, "term deny-bad {") {
			denied = offered
		}
	case "fragments":
		fragments = limited(offered)
	case "vlan0":
		flow = limited(offered)
	case "classify-miss":
		if strings.Contains(body, "term allow-miss {") {
			missed = offered
		}
	}
	const octets = 1000
	return fmt.Sprintf("{\"measure_ms\":1000,\"denied_packets\":%d,\"limited_packets\":%d,\"limited_bps\":%d,\"fragment_packets\":%d,\"fragment_bps\":%d,\"miss_packets\":%d,\"miss_bps\":%d}",
		denied/octets, flow/octets, flow, fragments/octets, fragments, missed/octets, missed)
}

func pppoeAddress(index int) string { return "10.61.200." + strconv.Itoa(2+index) }

// pppoeClients opens every session it is asked for.
//
// FIXED: how long a session waits for its first packet. The stand-in makes up both
// timestamps, this one and the one in receiverStats. That proves only that the proof
// parses them. It does not prove how long a client waits. Only a real VPP does.
func pppoeClients(sessions string) {
	count, _ := strconv.Atoi(sessions)
	rows := make([]string, 0, count)
	for i := range count {
		rows = append(rows, fmt.Sprintf("{\"index\":%d,\"mac\":\"02:00:00:00:64:%02x\",\"sid\":%d,\"ip\":%q,\"ppp_up_unix_ns\":%d}",
			i, i, i+1, pppoeAddress(i), time.Now().UnixNano()))
	}
	writeState("pppoe-sessions", sessions)
	fmt.Printf("FWWAIT-PPPOE-RESULT:{\"requested\":%d,\"opened\":%d,\"sessions\":[%s]}\n", count, count, strings.Join(rows, ","))
}

// sourceLink is the configuration line that gives a sender its way through VPP.
var sourceLink = map[string]string{
	"10.61.1.2":   "ethernet in0 {",
	"10.61.3.2":   "os-name host-veth-fwin3;",
	"10.61.100.2": "vlan-id 100;",
	"10.61.81.2":  "tunnel ipiptun0 {",
	"10.61.82.2":  "tunnel gretun0 {",
	"10.61.83.2":  "wireguard wgtun0 {",
}

// receiverStats is what the receiver that writes file has counted: each sender
// whose link the configuration has and VPP raised delivers what the firewall
// lets through.
func receiverStats(file string) string {
	ports := strings.Fields(readState(waitProbeKey("receiver", file)))
	deniedPort, permitPort := "", "0"
	if len(ports) == 2 {
		deniedPort, permitPort = ports[0], ports[1]
	}
	body := readState("config." + waitConf)
	firewall := strings.Contains(body, "\nfirewall {")
	up := hasState("vpp-pid") && !hasState("links-held")
	const packets = 100
	denied, permitted := 0, 0
	rows := []string{}
	count := func(source string, leaked, passed int) {
		denied += leaked
		permitted += passed
		rows = append(rows, fmt.Sprintf("%q:{\"received_denied\":%d,\"received_permitted\":%d,\"first_permit_unix_ns\":%d}",
			source, leaked, passed, time.Now().UnixNano()))
	}
	senders, _ := filepath.Glob(statePath("wait.sender.*"))
	for _, name := range senders {
		sender := strings.Fields(readState(filepath.Base(name)))
		if len(sender) != 2 || !up {
			continue
		}
		link, known := sourceLink[sender[0]]
		if !known || !strings.Contains(body, link) {
			continue
		}
		leaked, passed := 0, 0
		allowed := !firewall || sender[1] == "40003" && strings.Contains(body, "term allow-new {")
		if sender[1] == deniedPort && allowed {
			leaked = packets
		}
		if permitPort != "0" {
			passed = packets
		}
		count(sender[0], leaked, passed)
	}
	if up && strings.Contains(body, "\npppoe {") {
		for i := range stateNumber("pppoe-sessions") {
			count(pppoeAddress(i), 0, packets)
		}
	}
	return fmt.Sprintf("{\"received_denied\":%d,\"received_permitted\":%d,\"by_source\":{%s}}\n", denied, permitted, strings.Join(rows, ","))
}

func bgpPeers() string {
	rows := []string{}
	for _, peer := range []string{"bgp4", "bgp6"} {
		if !strings.Contains(readState("config."+waitConf), "peer "+peer+" {") {
			continue
		}
		state := "Active"
		if hasState(waitProbeKey("bgp-dualstack", "")) && hasState("vpp-pid") {
			state = "Established"
		}
		rows = append(rows, "{\"name\":\""+peer+"\",\"state\":\""+state+"\"}")
	}
	return "[" + strings.Join(rows, ",") + "]\n"
}

// --- Telemetry ---

var statGroups = []string{"interfaces", "nodes", "system", "errors", "buffer-pools", "memory", "workers"}

func perNodeCounters() bool {
	return strings.Contains(readState("config."+statsConf), "per-node-counters true;")
}

// statGroupOn reports whether the configuration polls group: the ones it names,
// or each but workers when it names none.
func statGroupOn(group string) bool {
	named := strings.Fields(between(readState("config."+statsConf), "groups [", "]"))
	if len(named) == 0 {
		return group != "workers"
	}
	for _, name := range named {
		if name == group {
			return true
		}
	}
	return false
}

func statsStatus() string {
	rows := make([]string, 0, len(statGroups))
	for _, group := range statGroups {
		state := "disabled"
		if statGroupOn(group) {
			state = "ok"
			if group == "nodes" && !perNodeCounters() {
				state = "empty"
			}
		}
		rows = append(rows, fmt.Sprintf("{\"name\":%q,\"enabled\":%t,\"state\":%q}", group, statGroupOn(group), state))
	}
	return fmt.Sprintf("{\"connected\":true,\"socket-path\":\"/run/ze-vpp/stats.sock\",\"poll-interval\":1,\"per-node-counters\":%t,\"groups\":[%s]}",
		perNodeCounters(), strings.Join(rows, ","))
}

func statsMetrics() string {
	out := "ze_vpp_stats_up 1\n"
	for _, group := range statGroups {
		if statGroupOn(group) {
			out += fmt.Sprintf("ze_vpp_stats_group_up{group=%q} 1\n", group)
		}
	}
	packets := stateNumber("stats-packets")
	out += "ze_vpp_system_vector_rate 0\n" +
		"ze_vpp_buffer_pool_available{pool=\"default-numa-0\"} 1024\n" +
		"ze_vpp_memory_heap_total_bytes{heap=\"main\"} 67108864\n" +
		"ze_vpp_memory_heap_total_bytes{heap=\"stat-segment\"} 16777216\n" +
		fmt.Sprintf("ze_vpp_error_count_total{node=\"null-node\",reason=\"blackholed packets\"} %d\n", packets)
	if hasState("stats-pg0") {
		out += fmt.Sprintf("ze_vpp_interface_rx_packets{interface=\"pg0\"} %d\n", packets)
	}
	if statGroupOn("workers") {
		out += "ze_vpp_worker_vector_rate{worker=\"0\"} 0\nze_vpp_worker_vector_rate{worker=\"1\"} 0\n"
	}
	if statGroupOn("nodes") && perNodeCounters() {
		for _, metric := range []string{"calls", "vectors", "clocks"} {
			out += fmt.Sprintf("ze_vpp_node_%s{node=\"ip4-input\"} %d\n", metric, packets)
		}
	}
	return out
}

// --- IPsec ---

// inboundFate is what VPP's IPsec input does with the frame of one stream.
type inboundFate struct {
	reason    string
	forwarded bool
	// sa is the stand-in state of the SA that decrypts the frame, seq the frame's
	// sequence number. A replay leaves the SA's window as it was.
	sa     string
	seq    int
	replay bool
}

const (
	reasonMatch   = "IPSec policy match"
	reasonNoMatch = "IPSec policy not matched"
	reasonBypass  = "IPSec policy bypass"
	reasonDiscard = "IPSec policy discard"
)

// inboundFates is, for each stream of the proof, what a VPP with Ze's patches does
// with its frame once the SPD of the cleartext probe is installed.
//
// FIXED: the stand-in reads no packet and no SPD entry, so the name of the stream
// decides. That proves the proof sends each frame, clears and reads the trace and the
// counters around it, and judges them. It does not prove that the frame on the wire is
// the one its name says, nor that a VPP treats it so. Only a real VPP does.
var inboundFates = map[string]inboundFate{
	"ct-protect":      {reason: "IPSec cleartext matched protect"},
	"ct-discard":      {reason: reasonDiscard},
	"ct-bypass":       {reason: reasonBypass, forwarded: true},
	"esp-discard":     {reason: reasonDiscard},
	"esp-discard-rev": {reason: reasonNoMatch},
	"esp-decrypt":     {reason: reasonMatch, forwarded: true, sa: "sa1", seq: 1},
	"esp-4500-dec":    {reason: reasonMatch, forwarded: true, sa: "sa1", seq: 2},
	"esp-4500-zcsum":  {reason: reasonMatch, forwarded: true, sa: "sa1", seq: 3},
	"esp-replay-xf":   {reason: reasonMatch, sa: "sa1", seq: 1, replay: true},
	"ue-esp-4500":     {reason: reasonMatch, forwarded: true, sa: "sa2", seq: 1},
	"ue-esp-bare":     {reason: reasonMatch, forwarded: true, sa: "sa2", seq: 2},
	"esp-unmatched":   {reason: reasonNoMatch},
	"ah-unmatched":    {reason: reasonNoMatch},
	"ike-udp500":      {reason: reasonBypass, forwarded: true},
	"ike-4500-ka":     {reason: reasonBypass, forwarded: true},
	"ike-4500-ike":    {reason: reasonBypass, forwarded: true},
	"esp-4500-unm":    {reason: reasonNoMatch},
	"tr-esp-bypass":   {reason: reasonBypass, forwarded: true},
	"tr-esp-disc-tie": {reason: reasonDiscard},
}

// fateOf answers what becomes of the frame of stream now. Before the SPD is there, no
// entry matches. The catch-all frames are one packet under two names, and the action
// that the catch-all probe installed last decides it.
func fateOf(stream string) (inboundFate, bool) {
	unmatched := inboundFate{reason: reasonNoMatch}
	if strings.HasPrefix(stream, "ca-") {
		switch readState("catch-all") {
		case "discard":
			return inboundFate{reason: reasonDiscard}, true
		case "bypass":
			return inboundFate{reason: reasonBypass, forwarded: true}, true
		}
		return unmatched, true
	}
	fate, known := inboundFates[stream]
	if known && !hasState("cleartext-sas") {
		return unmatched, true
	}
	return fate, known
}

func (f inboundFate) trace() string {
	end := "error-drop"
	if f.forwarded {
		end = "ip4-lookup"
	}
	return "00:00:01:000001: pg-input\n00:00:01:000002: ip4-input\n00:00:01:000003: " + end + "\n"
}

func (f inboundFate) errors() string {
	received, decrypted := 1, ""
	if f.sa != "" && !f.replay {
		// The datagram inside passes the same node again.
		received, decrypted = 2, "1 ipsec4-input-feature IPSec decrypted packet info\n"
	}
	return fmt.Sprintf("%d ipsec4-input-feature IPSec pkts received info\n1 ipsec4-input-feature %s info\n", received, f.reason) + decrypted
}

// countOnSA moves the packets, the sequence number and the replays of the SA.
func (f inboundFate) countOnSA() {
	if f.sa == "" {
		return
	}
	if f.replay {
		writeState(f.sa+"-replayed", strconv.Itoa(stateNumber(f.sa+"-replayed")+1))
		return
	}
	writeState(f.sa+"-packets", strconv.Itoa(stateNumber(f.sa+"-packets")+1))
	writeState(f.sa+"-seq", strconv.Itoa(f.seq))
}

// ipsecProbe plays the test binary of the IKE dataplane.
//
// FIXED: what each probe reports. It proves that the proof runs the probe, with the
// stage it means, and reads each line. It does not prove that the backend of Ze can
// program a VPP, rebind, rekey or read back: the real binary does that against a real
// VPP. What the proof then asks VPP itself follows from the probe that ran.
func ipsecProbe(args, command []string) string {
	switch {
	case strings.Contains(command[2], "TestVPPRealDataplaneInstalls"):
		setState("dataplane-sas")
		return "ze-vpp-ipsec:spd-id=41\nze-vpp-ipsec:sad-id=42\nze-vpp-ipsec:close-removed-spi=43\nze-vpp-ipsec:close-removed-spd-id=44\n" +
			"ze-vpp-ipsec:sw-if-index=7\nze-vpp-ipsec:operator-spd-verified=true\nze-vpp-ipsec:rekey-verified=true\nze-vpp-ipsec:rebind-verified=true\n"
	case strings.Contains(command[2], "TestVPPRealCleartextProbe"):
		setState("cleartext-sas")
		return "ze-vpp-cleartext:spd-id=42\nze-vpp-cleartext:sw-if-index=8\n"
	case strings.Contains(command[2], "TestVPPRealReadbackProbe"):
		return "ze-vpp-cleartext:readback-ok sas=2 policies=3\n"
	case strings.Contains(command[2], "TestVPPRealCleartextCatchAllProbe"):
		for _, arg := range args {
			if stage, found := strings.CutPrefix(arg, "ZE_VPP_IPSEC_CATCHALL_STAGE="); found {
				writeState("catch-all", stage)
				return "ze-vpp-cleartext:catchall-" + stage + "-ok\n"
			}
		}
	}
	return ""
}

// numbersVPP is the part of a VPP v26.06 that the numbers probe asks about: what it takes,
// refuses and keeps. Its rules are those of the Facts in
// docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md, never the answers that the proof wants.
type numbersVPP struct {
	spds map[uint32]bool
	// sas holds the references to each SA: the one of its creator, and one for each SPD
	// entry that names it. The number is free when the last one goes.
	sas map[uint32]int
	// interfaces holds the numbers in use. bound holds the SPD of an interface number,
	// and outlives the interface. judged says that the four IPsec features are on.
	interfaces map[int]bool
	bound      map[int]uint32
	judged     map[int]bool
	// outputs is how many interface numbers the lists of the two outbound arcs reach.
	// A bind makes them reach its interface. Those of the inbound arcs reach each
	// interface from its creation.
	outputs int
}

// The refusals of VPP, as the Facts give them.
const (
	refusedInUse       = -116
	refusedUnknown     = -6
	refusedBound       = -12
	refusedNoInterface = -2
)

func (v *numbersVPP) addSPD(number uint32) int {
	if v.spds[number] {
		return refusedInUse
	}
	v.spds[number] = true
	return 0
}

// deleteSPD takes the SPD off each interface first. It drops the entries and releases no
// SA that they name.
func (v *numbersVPP) deleteSPD(number uint32) int {
	if !v.spds[number] {
		return refusedUnknown
	}
	for port, spd := range v.bound {
		if spd == number {
			delete(v.bound, port)
			v.judged[port] = false
		}
	}
	delete(v.spds, number)
	return 0
}

func (v *numbersVPP) addSA(number uint32) int {
	if v.sas[number] > 0 {
		return refusedInUse
	}
	v.sas[number] = 1
	return 0
}

// deleteSA drops one reference, and does not check whose it was.
func (v *numbersVPP) deleteSA(number uint32) int {
	if v.sas[number] == 0 {
		return refusedUnknown
	}
	v.sas[number]--
	if v.sas[number] == 0 {
		delete(v.sas, number)
	}
	return 0
}

// addEntry adds an SPD entry that names an SA which VPP holds.
func (v *numbersVPP) addEntry(sa uint32) int {
	v.sas[sa]++
	return 0
}

// deleteEntry removes that entry, and its reference with it.
func (v *numbersVPP) deleteEntry(sa uint32) int { return v.deleteSA(sa) }

// addInterface gives out the lowest number that is free, which can be that of a deleted
// interface.
func (v *numbersVPP) addInterface() int {
	port := 0
	for v.interfaces[port] {
		port++
	}
	v.interfaces[port] = true
	return port
}

// deleteInterface turns the features off and keeps the binding.
func (v *numbersVPP) deleteInterface(port int) int {
	delete(v.interfaces, port)
	v.judged[port] = false
	return 0
}

func (v *numbersVPP) bind(port int, spd uint32) int {
	if !v.interfaces[port] {
		return refusedNoInterface
	}
	if _, held := v.bound[port]; held {
		return refusedBound
	}
	v.bound[port] = spd
	v.judged[port] = true
	v.outputs = max(v.outputs, port+1)
	return 0
}

func (v *numbersVPP) unbind(port int) int {
	if !v.interfaces[port] {
		return refusedNoInterface
	}
	delete(v.bound, port)
	v.judged[port] = false
	return 0
}

// featureOn answers feature_is_enabled. For an interface number that the list of the arc
// does not reach, VPP makes a yes of its own error.
func (v *numbersVPP) featureOn(feature string, port int) bool {
	if strings.Contains(feature, "-output-") && port >= v.outputs {
		return true
	}
	return v.judged[port]
}

// numbersProbe plays TestVPPIPsecNumbersProbe of the deployment package, which asks one
// VPP all its questions in one run. The answers are those of numbersVPP.
//
// FIXED: the questions and their order, which the real probe holds. This proves that the
// proof runs the probe before anything else puts an SPD or an SA in VPP, reads each answer
// and judges it. It does not prove that a VPP answers so. Only a real VPP does.
func numbersProbe(command []string) string {
	test, asked := "", false
	for i, arg := range command {
		if i > 0 && command[i-1] == "-test.run" {
			test = arg
		}
		if arg == "-vpp-ipsec-numbers" {
			asked = true
		}
	}
	if test != "^TestVPPIPsecNumbersProbe$" {
		return "testing: warning: no tests to run\nPASS\n"
	}
	if !asked {
		return "--- SKIP: TestVPPIPsecNumbersProbe (0.00s)\nPASS\n"
	}

	vpp := &numbersVPP{
		spds: map[uint32]bool{}, sas: map[uint32]int{},
		// local0, loop0 and pg1, as "show interface" lists them.
		interfaces: map[int]bool{0: true, 7: true, 8: true},
		bound:      map[int]uint32{}, judged: map[int]bool{},
	}
	if hasState("dataplane-sas") {
		// The dataplane probe ran first, and left Ze's SPD with an entry that names the
		// first SA. The numbers probe deletes each SA once, so that one stays, and the
		// proof fails on the SAs that are left.
		vpp.spds[41] = true
		vpp.sas[1] = 2
		vpp.sas[2] = 1
	}

	out := ""
	tell := func(name string, answer int) { out += fmt.Sprintf("ze-vpp-numbers: %s=%d\n", name, answer) }
	tellWhether := func(name string, yes bool) {
		if yes {
			tell(name, 1)
			return
		}
		tell(name, 0)
	}
	tellFeatures := func(when string, port int) {
		for _, feature := range []string{"ipsec4-output-feature", "ipsec6-output-feature", "ipsec4-input-feature", "ipsec6-input-feature"} {
			tellWhether(when+"-"+feature, vpp.featureOn(feature, port))
		}
	}
	// The probe gives its SPD and its SA one number, because VPP keeps the two apart.
	const number, second, unknown, last uint32 = 2000000001, 2000000002, 2000000009, 4294967295

	tell("spd-add", vpp.addSPD(number))
	tellWhether("spd-listed", vpp.spds[number])
	tell("spd-add-in-use", vpp.addSPD(number))
	tell("spd-delete-unknown", vpp.deleteSPD(unknown))
	tell("spd-add-zero", vpp.addSPD(0))
	tell("spd-add-last", vpp.addSPD(last))
	tell("spd-delete", vpp.deleteSPD(number))
	tellWhether("spd-listed-after-delete", vpp.spds[number])
	tell("spd-add-after-delete", vpp.addSPD(number))

	tell("sa-add", vpp.addSA(number))
	tellWhether("sa-listed", vpp.sas[number] > 0)
	tell("sa-add-in-use", vpp.addSA(number))
	tell("sa-delete-unknown", vpp.deleteSA(unknown))
	tell("sa-add-zero", vpp.addSA(0))
	tell("sa-add-last", vpp.addSA(last))
	tell("sa-delete", vpp.deleteSA(number))
	tellWhether("sa-listed-after-delete", vpp.sas[number] > 0)
	tell("sa-add-after-delete", vpp.addSA(number))

	tell("named-entry-add", vpp.addEntry(number))
	tell("named-sa-delete", vpp.deleteSA(number))
	tellWhether("named-sa-listed", vpp.sas[number] > 0)
	tell("named-sa-add", vpp.addSA(number))
	tell("named-entry-delete", vpp.deleteEntry(number))
	tellWhether("named-sa-listed-after-entry", vpp.sas[number] > 0)
	tell("named-sa-add-after-entry", vpp.addSA(number))

	tell("kept-entry-add", vpp.addEntry(number))
	tell("kept-spd-delete", vpp.deleteSPD(number))
	tell("kept-sa-delete", vpp.deleteSA(number))
	tellWhether("kept-sa-listed", vpp.sas[number] > 0)
	tell("kept-sa-delete-again", vpp.deleteSA(number))
	tellWhether("kept-sa-listed-at-last", vpp.sas[number] > 0)

	first := vpp.addInterface()
	tell("interface-add", 0)
	tell("interface-spd-add", vpp.addSPD(number))
	tell("interface-second-spd-add", vpp.addSPD(second))
	tellFeatures("features-before-the-bind", first)
	tell("bind", vpp.bind(first, number))
	tellFeatures("features-bound", first)
	tell("bind-same-spd", vpp.bind(first, number))
	tell("bind-second-spd", vpp.bind(first, second))
	tell("interface-delete", vpp.deleteInterface(first))
	tell("unbind-without-interface", vpp.unbind(first))
	again := vpp.addInterface()
	tell("interface-add-again", 0)
	tellWhether("interface-same-number", again == first)
	_, listed := vpp.bound[again]
	tellWhether("dead-binding-listed", listed)
	tellFeatures("features-after-the-interface-is-made-again", again)
	tell("dead-bind", vpp.bind(again, number))
	tell("dead-unbind", vpp.unbind(again))
	tell("bind-again", vpp.bind(again, number))
	tellFeatures("features-bound-again", again)
	vpp.unbind(again)
	vpp.deleteInterface(again)

	// The probe deletes each SPD and each SA that VPP lists, once, and counts the rest.
	for spd := range vpp.spds {
		vpp.deleteSPD(spd)
	}
	for sa := range vpp.sas {
		vpp.deleteSA(sa)
	}
	tell("left-spds", len(vpp.spds))
	tell("left-sas", len(vpp.sas))
	return out + "--- PASS: TestVPPIPsecNumbersProbe (0.01s)\nPASS\n"
}

func securityAssociations() string {
	row := func(index int, spi uint64, direction string) string {
		return fmt.Sprintf("[%d] sa %d (0x%x) spi %d (0x%08x) protocol:esp flags:[tunnel %s]\n", index, index+1, index+1, spi, spi, direction)
	}
	out := ""
	if hasState("dataplane-sas") {
		out = row(0, 287454020, "") + row(1, 1432778632, "inbound ")
	}
	if hasState("cleartext-sas") {
		first, _ := strconv.ParseUint(os.Getenv("ZE_VPP_STUB_SA1_SPI"), 10, 32)
		second, _ := strconv.ParseUint(os.Getenv("ZE_VPP_STUB_SA2_SPI"), 10, 32)
		out += row(2, first, "inbound ") + row(3, second, "inbound udp-encap ")
	}
	return out
}

// --- vppctl ---

func proofQuery(args []string, query string) bool {
	answer := func(text string) bool {
		record(args)
		fmt.Print(text)
		return true
	}
	managed := hasState("vpp-pid")
	stream := strings.TrimSpace(readState("pg-stream"))
	fate, judged := fateOf(stream)
	switch {
	case query == "create loopback interface":
		number := stateNumber("loops")
		writeState("loops", strconv.Itoa(number+1))
		return answer(fmt.Sprintf("loop%d\n", number))
	case query == "show interface":
		out := "local0 0 down\n"
		for number := range stateNumber("loops") {
			index := 7
			if number > 0 {
				index = 20 + number
			}
			out += fmt.Sprintf("loop%d %d up\n", number, index)
		}
		out += "pg1 8 up\n"
		if hasState("stats-pg0") {
			out += "pg0 9 up\n"
		}
		return answer(out)
	case query == "show interface host-veth-fwin":
		if hasState("links-held") || !strings.Contains(readState("config."+waitConf), "ethernet in0 {") {
			return answer("host-veth-fwin 1 down\n")
		}
		return answer("host-veth-fwin 1 up\n")
	case strings.HasPrefix(query, "create packet-generator interface pg0 "):
		setState("stats-pg0")
		return answer("")
	case strings.HasPrefix(query, "packet-generator new "):
		writeState("pg-limit", strings.TrimSpace(between(query, " limit ", "}")))
		return answer("")
	case strings.HasPrefix(query, "packet-generator enable-stream "):
		stream = strings.TrimPrefix(query, "packet-generator enable-stream ")
		writeState("pg-stream", stream)
		sent, _ := fateOf(stream)
		sent.countOnSA()
		if strings.HasPrefix(stream, "tel-") {
			writeState("stats-packets", strconv.Itoa(stateNumber("stats-packets")+stateNumber("pg-limit")))
		}
		return answer("")
	case query == "show packet-generator":
		return answer(fmt.Sprintf("%s No %s limit %s\n", stream, readState("pg-limit"), readState("pg-limit")))
	case query == "clear trace":
		// No frame is in the trace until the next stream or burst.
		for _, name := range []string{"port-trace", "port-frames", "pg-stream"} {
			clearState(name)
		}
		return answer("")
	case strings.HasPrefix(query, "trace add af-packet-input "):
		setState("port-trace")
		return answer("")
	case query == "show trace" && hasState("port-trace"):
		return answer(portTrace())
	case query == "show trace" && judged:
		return answer(fate.trace())
	case query == "show errors" && judged:
		return answer(fate.errors())
	case query == "show ipsec sa":
		return answer(securityAssociations())
	case query == "show ipsec sa 2", query == "show ipsec sa 3":
		sa := "sa1"
		if strings.HasSuffix(query, " 3") {
			sa = "sa2"
		}
		packets := stateNumber(sa + "-packets")
		return answer(fmt.Sprintf("  inbound seq %d\n  tx/rx:[packets:%d bytes:%d]\n  \"SA replayed packet\":[packets:%d]\n",
			stateNumber(sa+"-seq"), packets, packets*36, stateNumber(sa+"-replayed")))
	case query == "show ipsec all":
		return answer(policyDatabases())
	case query == "nat44 add address 203.0.113.12":
		setState("nat-foreign")
		return answer("")
	case query == "nat44 add address 203.0.113.12 del":
		clearState("nat-foreign")
		return answer("")
	case query == "show nat44 addresses":
		pool, _ := natPool()
		if hasState("nat-foreign") {
			pool = append(pool, "203.0.113.12")
		}
		return answer("NAT44 pool addresses:\n" + indented(pool))
	case query == "show nat44 static mappings":
		rows := []string{}
		body := readState("nat-applied")
		if strings.Contains(body, "dnat { to ") {
			rows = append(rows, "TCP local 10.44.1.2:8080 external "+between(body, "destination-address ", "/32")+":8443 vrf 0")
		}
		if pool, outside := natPool(); len(pool) > 0 {
			rows = append(rows, "RESERVED local 127.0.0.1:65535 external "+outside+":65535 vrf 0")
		}
		return answer("NAT44 static mappings:\n" + indented(rows))
	case query == "show nat44 interfaces" && managed:
		rows := []string{}
		if strings.Contains(readState("vpp-config"), "masquerade;") {
			rows = append(rows, between(readState("vpp-config"), "output-interface ", ";")+" output-feature out")
		}
		return answer("NAT44 interfaces:\n" + indented(rows))
	case query == "show nat44 interfaces":
		rows := []string{}
		if pool, outside := natPool(); len(pool) > 0 {
			if outside == "gretun0" {
				outside = "gre0"
			}
			rows = append(rows, outside+" output-feature out")
		}
		return answer("NAT44 interfaces:\n" + indented(rows))
	case query == "show gre tunnel":
		body := readState("nat-applied")
		if !strings.Contains(body, "tunnel gretun0 {") {
			return answer("No GRE tunnels configured...\n")
		}
		return answer("[0] instance 0 src 203.0.113.1 dst " + between(body, "remote { ip ", ";") + " fib-idx 0 sw-if-idx 9 payload L3\n")
	case query == "show acl-plugin acl" && managed:
		if hasState("links-held") {
			return answer("acl-index 0 count 2 tag {ze-hold/deny}\n")
		}
		if !strings.Contains(readState("vpp-config"), "\nfirewall {") {
			return answer("")
		}
		return answer("acl-index 1 count 2 tag {ze/ze_edge/filter-main}\n")
	case query == "show feature verbose":
		out := "Available feature paths\n[0] ip4-unicast:\n"
		for i, node := range boundFeatures() {
			out += fmt.Sprintf("  [ %d]: %s\n", i, node)
		}
		return answer(out)
	}
	return false
}

func indented(rows []string) string {
	out := ""
	for _, row := range rows {
		out += "  " + row + "\n"
	}
	return out
}

// boundFeatures answers the features the running configuration binds to the port.
//
// FIXED: their order, here and in portTrace. It proves that the proof finds the nodes
// and compares their places. It does not prove that a VPP runs the ACL before the
// policer and NAT, nor which of those two comes first. Only a real VPP does.
func boundFeatures() []string {
	body := readState("vpp-config")
	nodes := []string{}
	if strings.Contains(body, "\nfirewall {") {
		nodes = append(nodes, "acl-plugin-in-ip4-fa")
	}
	if strings.Contains(body, "limit-rate {") || strings.Contains(body, "\ntraffic {") {
		nodes = append(nodes, "ip4-policer-classify")
	}
	return nodes
}

// portTrace answers the trace of the last burst, and no packet when none was sent
// since the trace was cleared.
func portTrace() string {
	out := "------------------- Start of thread 0 vpp_main -------------------\n"
	if !hasState("port-frames") {
		return out + "No packets in trace buffer\n"
	}
	nodes := append([]string{"af-packet-input", "ethernet-input", "ip4-input"}, boundFeatures()...)
	nodes = append(nodes, "ip4-lookup")
	if strings.Contains(readState("vpp-config"), "masquerade;") {
		nodes = append(nodes, "nat44-ed-in2out-output")
	}
	out += "Packet 1\n\n"
	for i, node := range nodes {
		out += fmt.Sprintf("00:00:01:%06d: %s\n", i, node)
	}
	return out
}

// policyDatabases answers the one SPD that the last probe left. The cleartext probe
// deletes the SPD of the dataplane probe before it makes its own, because Ze's SPD has one
// number and VPP refuses a number in use.
//
// FIXED: the entries, and the numbers 41 and 42. They prove that the proof reads the order
// and the binding of the entries, and the number that the probe in question reported. They
// do not prove that the backend of Ze installs the entries, nor the number it gives its
// SPD, which is the same in both probes.
func policyDatabases() string {
	if hasState("cleartext-sas") {
		return inboundDatabase
	}
	if hasState("dataplane-sas") {
		return outboundDatabase
	}
	return ""
}

const outboundDatabase = "spd 41\n41 -> loop0\n" +
	"priority 2147483647 action bypass type ip4-outbound protocol UDP\n" +
	"  local addr range 192.0.2.1 - 192.0.2.1 port range 500 - 500\n" +
	"priority 2147483647 action bypass type ip4-outbound protocol UDP\n" +
	"  local addr range 192.0.2.1 - 192.0.2.1 port range 4500 - 4500\n" +
	"priority 2147483647 action bypass type ip4-outbound protocol IPSEC_ESP\n" +
	"  local addr range 192.0.2.1 - 192.0.2.1 port range 0 - 65535\n" +
	"priority -100 action bypass type ip4-outbound protocol any\n" +
	"  local addr range 0.0.0.0 - 255.255.255.255 port range 0 - 65535\n" +
	"priority -2000 action protect type ip4-outbound protocol any\n" +
	"  local addr range 0.0.0.0 - 255.255.255.255 port range 0 - 65535\n"

const inboundDatabase = "spd 42\n42 -> pg1\n" +
	"priority 10 action protect type ip4-inbound-protect protocol any\n" +
	"priority 10 action discard type ip4-inbound-discard protocol any\n" +
	"priority 10 action bypass type ip4-inbound-bypass protocol any\n"
`
