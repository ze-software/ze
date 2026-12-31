// Design: docs/architecture/testing/interop.md -- Stage 8A Docker exec real-VPP lifecycle scenarios (AC-4, AC-8, A-3, V-5, AC-40, AC-43).
// Related: docker_lab.go -- real-VPP Docker exec harness.

package vpplifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

const (
	portsCLIContent = "create host-interface name eth1\ncreate host-interface name eth2\n"
	peerBDstIP      = "198.18.20.9"
	staticRouteNum  = 200
)

type pingTimelineStats struct {
	totalReplies        int
	maxGapSec           float64
	postResumeFirstSec  float64
	postResumeMaxGapSec float64
	postResumeReplies   int
}

func runFreezeShortScenario(ctx context.Context, root string, progress func(string)) (ScenarioReport, error) {
	artifacts, err := prepareArtifacts(ctx, root, false, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioFreezeShort, Error: err.Error()}, err
	}
	return runFreezeShortWithArtifacts(ctx, root, artifacts, progress)
}

func runFreezeShortWithArtifacts(ctx context.Context, root string, artifacts *builtArtifacts, progress func(string)) (report ScenarioReport, runErr error) {
	lab, err := newExecLab(ctx, root, artifacts, ScenarioFreezeShort, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioFreezeShort, Error: err.Error()}, err
	}
	report.Scenario = ScenarioFreezeShort
	cleanup, err := lab.startContainers()
	defer func() {
		if cleanup != nil {
			report.CleanupError = cleanup()
		}
	}()
	defer func() {
		if runErr != nil {
			diag := lab.diagnosticContext()
			report.Error += diag
			runErr = errors.New(report.Error)
		}
	}()
	if err != nil {
		report.Error = err.Error()
		return report, err
	}

	zeConf := lab.buildZeConfig(labMount+"/ports.cli",
		"recovery { alive-time 8; verify-time 6; deadline 30; long-read-time 20; }", "")
	if err := lab.startZe(zeConf, portsCLIContent); err != nil {
		report.Error = err.Error()
		return report, err
	}

	pid1, err := lab.awaitZeReady()
	if err != nil {
		report.Error = err.Error()
		return report, err
	}
	defer func() { _ = lab.signalVPP("CONT", pid1) }()

	if err := lab.awaitPing("initial ping peerA -> peerB", 25*time.Second); err != nil {
		report.Error = err.Error()
		return report, err
	}

	checks := make([]CheckReport, 0, 4)
	showVPP, err := lab.zeCLI("show vpp | json")
	if err != nil {
		report.Error = err.Error()
		return report, err
	}
	startMethod, smErr := parseShowVPPStartMethod(showVPP)
	if smErr != nil {
		checks = append(checks, failCheck("show-vpp-start-method", smErr.Error(), showVPP))
		return finishScenario(ScenarioFreezeShort, checks, ""), nil
	}
	if startMethod != "exec" {
		checks = append(checks, failCheck("show-vpp-start-method", "start-method = "+startMethod+", want exec", showVPP))
		return finishScenario(ScenarioFreezeShort, checks, ""), nil
	}
	checks = append(checks, passCheck("show-vpp-start-method", "show vpp reported start-method=exec (AC-46)"))

	if err := lab.signalVPP("STOP", pid1); err != nil {
		report.Error = err.Error()
		return report, err
	}
	if err := waitDuration(ctx, 2*time.Second); err != nil {
		report.Error = err.Error()
		return report, err
	}
	if err := lab.signalVPP("CONT", pid1); err != nil {
		report.Error = err.Error()
		return report, err
	}
	if err := waitDuration(ctx, 9*time.Second); err != nil {
		report.Error = err.Error()
		return report, err
	}

	if err := lab.awaitPing("post-resume ping peerA -> peerB", 15*time.Second); err != nil {
		checks = append(checks, failCheck("forwarding-after-short-freeze", err.Error()))
		return finishScenario(ScenarioFreezeShort, checks, ""), nil
	}
	checks = append(checks, passCheck("forwarding-after-short-freeze", "ping peerA -> peerB passed after short SIGSTOP/SIGCONT"))

	pidNow, err := lab.vppPID()
	if err != nil {
		checks = append(checks, failCheck("same-vpp-pid", err.Error()))
		return finishScenario(ScenarioFreezeShort, checks, ""), nil
	}
	if pidNow != pid1 {
		var tb textbuf.Buffer
		tb.Str("VPP PID changed from ").Int(int64(pid1)).Str(" to ").Int(int64(pidNow))
		checks = append(checks, failCheck("same-vpp-pid", tb.String()))
		return finishScenario(ScenarioFreezeShort, checks, ""), nil
	}
	var pidDetail textbuf.Buffer
	pidDetail.Str("VPP PID stayed ").Int(int64(pid1))
	checks = append(checks, passCheck("same-vpp-pid", pidDetail.String()))

	events, err := lab.readEvents()
	if err != nil {
		report.Error = err.Error()
		return report, err
	}
	lostN := countEvent(events, vppevents.EventLost)
	adoptedN := countEvent(events, vppevents.EventAdopted)
	reconnN := countEvent(events, vppevents.EventReconnected)
	if lostN != 0 {
		checks = append(checks, failCheck("no-loss-events", formatEventCounts("unexpected vpp/lost during < alive-time freeze: ", lostN, adoptedN, reconnN, 0)))
		return finishScenario(ScenarioFreezeShort, checks, ""), nil
	}
	if adoptedN != 0 {
		checks = append(checks, failCheck("no-loss-events", formatEventCounts("unexpected vpp/adopted during < alive-time freeze: ", lostN, adoptedN, reconnN, 0)))
		return finishScenario(ScenarioFreezeShort, checks, ""), nil
	}
	if reconnN != 0 {
		checks = append(checks, failCheck("no-loss-events", formatEventCounts("unexpected vpp/reconnected during < alive-time freeze: ", lostN, adoptedN, reconnN, 0)))
		return finishScenario(ScenarioFreezeShort, checks, ""), nil
	}
	checks = append(checks, passCheck("no-loss-events", "zero vpp/lost, vpp/adopted, or vpp/reconnected events during < alive-time freeze"))

	var summary textbuf.Buffer
	summary.Str("SIGSTOP 2s (< alive-time 8s) kept pid=").Int(int64(pid1)).Str(" with 0 losses")
	report = finishScenario(ScenarioFreezeShort, checks, summary.String())
	return report, nil
}

func runFreezeAdoptScenario(ctx context.Context, root string, progress func(string)) (ScenarioReport, error) {
	artifacts, err := prepareArtifacts(ctx, root, false, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioFreezeAdopt, Error: err.Error()}, err
	}
	return runFreezeAdoptWithArtifacts(ctx, root, artifacts, progress)
}

func runFreezeAdoptWithArtifacts(ctx context.Context, root string, artifacts *builtArtifacts, progress func(string)) (report ScenarioReport, runErr error) {
	lab, err := newExecLab(ctx, root, artifacts, ScenarioFreezeAdopt, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioFreezeAdopt, Error: err.Error()}, err
	}
	report.Scenario = ScenarioFreezeAdopt
	cleanup, err := lab.startContainers()
	defer func() {
		if cleanup != nil {
			report.CleanupError = cleanup()
		}
	}()
	defer func() {
		if runErr != nil {
			diag := lab.diagnosticContext()
			report.Error += diag
			runErr = errors.New(report.Error)
		}
	}()
	if err != nil {
		report.Error = err.Error()
		return report, err
	}

	zeConf := lab.buildZeConfig(labMount+"/ports.cli",
		"recovery { alive-time 4; verify-time 12; deadline 45; long-read-time 20; }",
		buildStaticRoutesConfig(staticRouteNum, peerBDstIP))
	if err := lab.startZe(zeConf, portsCLIContent); err != nil {
		report.Error = err.Error()
		return report, err
	}

	pid1, err := lab.awaitZeReady()
	if err != nil {
		report.Error = err.Error()
		return report, err
	}
	defer func() { _ = lab.signalVPP("CONT", pid1) }()

	if err := lab.awaitStaticRoutesInVPP(staticRouteNum, 25*time.Second); err != nil {
		report.Error = err.Error()
		return report, err
	}
	if err := lab.awaitPing("initial ping peerA -> peerB", 20*time.Second); err != nil {
		report.Error = err.Error()
		return report, err
	}

	// Enable VPP binary API tracing right before inducing transport/alive loss.
	if _, err := lab.vppctl("api trace on"); err != nil {
		report.Error = err.Error()
		return report, err
	}

	// Start continuous 50ms timestamped ping from peerA through VPP to peerB.
	pingLog := labMount + "/ping-adopt.log"
	hostPingLog := filepath.Join(lab.work, "ping-adopt.log")
	if err := os.WriteFile(hostPingLog, nil, 0o666); err != nil { //nolint:gosec // container scratch ping log readable by host
		report.Error = err.Error()
		return report, err
	}
	_ = os.Chmod(hostPingLog, 0o666) //nolint:gosec // override host umask so container can write and host can read
	pingCmd := "echo $$ > " + labMount + "/ping.pid && exec ping -D -i 0.05 " + peerBDstIP + " > " + pingLog + " 2>&1"
	if err := lab.docker.ExecDetached(ctx, lab.peerA, []string{"sh", "-c", pingCmd}, nil); err != nil {
		report.Error = "start continuous ping: " + err.Error()
		return report, err
	}
	defer lab.stopPeerPIDFile(lab.peerA, filepath.Join(lab.work, "ping.pid"))

	if err := waitDuration(ctx, 500*time.Millisecond); err != nil {
		report.Error = err.Error()
		return report, err
	}
	if err := lab.signalVPP("STOP", pid1); err != nil {
		report.Error = err.Error()
		return report, err
	}

	if _, err := lab.awaitEvent(vppevents.EventLost, 20*time.Second); err != nil {
		report.Error = err.Error()
		return report, err
	}

	resumeEpoch := float64(time.Now().UnixNano()) / 1e9
	if err := lab.signalVPP("CONT", pid1); err != nil {
		report.Error = err.Error()
		return report, err
	}

	events, err := lab.awaitEvent(vppevents.EventAdopted, 20*time.Second)
	if err != nil {
		report.Error = err.Error()
		return report, err
	}
	if err := lab.awaitStaticRoutesInVPP(staticRouteNum, 20*time.Second); err != nil {
		report.Error = err.Error()
		return report, err
	}

	// Keep forwarding through the post-adoption route replay and sweep window.
	if err := waitDuration(ctx, 3*time.Second); err != nil {
		report.Error = err.Error()
		return report, err
	}
	lab.stopPeerPIDFile(lab.peerA, filepath.Join(lab.work, "ping.pid"))

	checks := make([]CheckReport, 0, 5)
	pidNow, err := lab.vppPID()
	if err != nil {
		checks = append(checks, failCheck("same-vpp-pid", err.Error()))
		return finishScenario(ScenarioFreezeAdopt, checks, ""), nil
	}
	if pidNow != pid1 {
		var tb textbuf.Buffer
		tb.Str("VPP PID changed from ").Int(int64(pid1)).Str(" to ").Int(int64(pidNow))
		checks = append(checks, failCheck("same-vpp-pid", tb.String()))
		return finishScenario(ScenarioFreezeAdopt, checks, ""), nil
	}
	var adoptPIDDetail textbuf.Buffer
	adoptPIDDetail.Str("same VPP PID ").Int(int64(pid1)).Str(" adopted cleanly")
	checks = append(checks, passCheck("same-vpp-pid", adoptPIDDetail.String()))

	lostN := countEvent(events, vppevents.EventLost)
	adoptedN := countEvent(events, vppevents.EventAdopted)
	reconnN := countEvent(events, vppevents.EventReconnected)
	withdrawnN := countEvent(events, vppevents.EventWithdrawn)
	if lostN != 1 {
		checks = append(checks, failCheck("form1-events", formatEventCounts("expected 1 vpp/lost: ", lostN, adoptedN, reconnN, withdrawnN)))
		return finishScenario(ScenarioFreezeAdopt, checks, ""), nil
	}
	if adoptedN != 1 {
		checks = append(checks, failCheck("form1-events", formatEventCounts("expected 1 vpp/adopted: ", lostN, adoptedN, reconnN, withdrawnN)))
		return finishScenario(ScenarioFreezeAdopt, checks, ""), nil
	}
	if reconnN != 0 {
		checks = append(checks, failCheck("form1-events", formatEventCounts("unexpected vpp/reconnected: ", lostN, adoptedN, reconnN, withdrawnN)))
		return finishScenario(ScenarioFreezeAdopt, checks, ""), nil
	}
	if withdrawnN != 0 {
		checks = append(checks, failCheck("form1-events", formatEventCounts("unexpected vpp/withdrawn: ", lostN, adoptedN, reconnN, withdrawnN)))
		return finishScenario(ScenarioFreezeAdopt, checks, ""), nil
	}
	checks = append(checks, passCheck("form1-events", "recorded exactly 1 vpp/lost -> 1 vpp/adopted with 0 reconnected and 0 withdrawn"))

	pingRaw, err := os.ReadFile(hostPingLog) //nolint:gosec // lab ping log inside scratch dir
	if err != nil {
		checks = append(checks, failCheck("continuous-forwarding-during-replay", "read ping log: "+err.Error()))
		return finishScenario(ScenarioFreezeAdopt, checks, ""), nil
	}
	stats, pingErr := analyzePingTimeline(string(pingRaw), resumeEpoch)
	if pingErr != nil {
		checks = append(checks, failCheck("continuous-forwarding-during-replay", pingErr.Error()))
		return finishScenario(ScenarioFreezeAdopt, checks, ""), nil
	}
	if stats.postResumeReplies < 10 {
		var tb textbuf.Buffer
		tb.Str("only ").Int(int64(stats.postResumeReplies)).Str(" ping replies after SIGCONT (want >= 10)")
		checks = append(checks, failCheck("continuous-forwarding-during-replay", tb.String()))
		return finishScenario(ScenarioFreezeAdopt, checks, ""), nil
	}
	if stats.postResumeFirstSec > 1.5 {
		var tb textbuf.Buffer
		tb.Str("forwarding paused ").Str(formatSec(stats.postResumeFirstSec)).Str("s after SIGCONT (limit 1.500s)")
		checks = append(checks, failCheck("continuous-forwarding-during-replay", tb.String()))
		return finishScenario(ScenarioFreezeAdopt, checks, ""), nil
	}
	if stats.postResumeMaxGapSec > 0.5 {
		var tb textbuf.Buffer
		tb.Str("max post-resume ping gap ").Str(formatSec(stats.postResumeMaxGapSec)).Str("s exceeded 0.500s during route replay (A-3)")
		checks = append(checks, failCheck("continuous-forwarding-during-replay", tb.String()))
		return finishScenario(ScenarioFreezeAdopt, checks, ""), nil
	}
	var pingDetail textbuf.Buffer
	pingDetail.Str("A-3 settled: ").Int(int64(stats.totalReplies)).Str(" replies (").
		Int(int64(stats.postResumeReplies)).Str(" post-resume), first-after-CONT=").
		Str(formatSec(stats.postResumeFirstSec)).Str("s, post-resume max-gap=").
		Str(formatSec(stats.postResumeMaxGapSec)).Byte('s')
	checks = append(checks, passCheck("continuous-forwarding-during-replay", pingDetail.String()))

	traceOut, err := lab.captureVPPAPITrace()
	if err != nil {
		report.Error = err.Error()
		return report, err
	}
	if badDump, hasDump := traceContainsRouteDump(traceOut); hasDump {
		var tb textbuf.Buffer
		tb.Str("VPP API trace contained forbidden dump message ").Quoted(badDump).Str(" during form-1 adoption")
		checks = append(checks, failCheck("no-route-dump-on-adoption", tb.String()))
		return finishScenario(ScenarioFreezeAdopt, checks, ""), nil
	}
	checks = append(checks, passCheck("no-route-dump-on-adoption",
		"VPP API trace holds 0 ip_route_v2_dump and 0 mpls_route_dump calls during adoption (V-5/AC-8)"))

	var summary textbuf.Buffer
	summary.Str("pid=").Int(int64(pid1)).Str(" adopted after SIGSTOP; post-resume max gap ").
		Str(formatSec(stats.postResumeMaxGapSec)).Str("s; 0 route dumps")
	report = finishScenario(ScenarioFreezeAdopt, checks, summary.String())
	return report, nil
}

func runPortAfterAPIScenario(ctx context.Context, root string, progress func(string)) (ScenarioReport, error) {
	artifacts, err := prepareArtifacts(ctx, root, false, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioPortAfterAPI, Error: err.Error()}, err
	}
	return runPortAfterAPIWithArtifacts(ctx, root, artifacts, progress)
}

func runPortAfterAPIWithArtifacts(ctx context.Context, root string, artifacts *builtArtifacts, progress func(string)) (report ScenarioReport, runErr error) {
	lab, err := newExecLab(ctx, root, artifacts, ScenarioPortAfterAPI, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioPortAfterAPI, Error: err.Error()}, err
	}
	report.Scenario = ScenarioPortAfterAPI
	cleanup, err := lab.startContainers()
	defer func() {
		if cleanup != nil {
			report.CleanupError = cleanup()
		}
	}()
	defer func() {
		if runErr != nil {
			diag := lab.diagnosticContext()
			report.Error += diag
			runErr = errors.New(report.Error)
		}
	}()
	if err != nil {
		report.Error = err.Error()
		return report, err
	}

	// Start Ze with NO startup-cli-file so VPP opens its API socket with ZERO host ports created.
	zeConf := lab.buildZeConfig("",
		"recovery { alive-time 4; verify-time 4; deadline 30; long-read-time 20; }", "")
	if err := lab.startZe(zeConf, ""); err != nil {
		report.Error = err.Error()
		return report, err
	}

	pid1, err := lab.awaitZeReady()
	if err != nil {
		report.Error = err.Error()
		return report, err
	}

	checks := make([]CheckReport, 0, 5)
	if err := lab.await("doctor-vpp-port-absent while ports missing", 20*time.Second, func() (bool, string) {
		docOut, qErr := lab.zeCLI("show doctor | json")
		if qErr != nil {
			return false, qErr.Error()
		}
		if !strings.Contains(docOut, "doctor-vpp-port-absent") {
			return false, docOut
		}
		if !strings.Contains(docOut, "host-eth1") {
			return false, docOut
		}
		return true, ""
	}); err != nil {
		checks = append(checks, failCheck("doctor-reports-absent-port", err.Error()))
		return finishScenario(ScenarioPortAfterAPI, checks, ""), nil
	}
	checks = append(checks, passCheck("doctor-reports-absent-port", "show doctor reported doctor-vpp-port-absent for host-eth1 (AC-40)"))

	// Create ports in VPP AFTER Ze connected, with zero commit/reload.
	if _, err := lab.vppctl("create host-interface name eth1"); err != nil {
		report.Error = err.Error()
		return report, err
	}
	if _, err := lab.vppctl("create host-interface name eth2"); err != nil {
		report.Error = err.Error()
		return report, err
	}
	if err := lab.awaitPing("first late-port forwarding peerA -> peerB", 25*time.Second); err != nil {
		checks = append(checks, failCheck("first-late-port-forwards", err.Error()))
		return finishScenario(ScenarioPortAfterAPI, checks, ""), nil
	}
	checks = append(checks, passCheck("first-late-port-forwards", "ports appeared after API readiness and forwarded with zero commit (AC-40)"))

	// Now crash VPP (SIGKILL). The restarted VPP also starts with zero host-* ports.
	if err := lab.signalVPP("KILL", pid1); err != nil {
		report.Error = err.Error()
		return report, err
	}
	if _, err := lab.awaitEvent(vppevents.EventReconnected, 30*time.Second); err != nil {
		checks = append(checks, failCheck("crash-reconnected", err.Error()))
		return finishScenario(ScenarioPortAfterAPI, checks, ""), nil
	}
	pidNow, err := lab.vppPID()
	if err != nil {
		checks = append(checks, failCheck("crash-reconnected", err.Error()))
		return finishScenario(ScenarioPortAfterAPI, checks, ""), nil
	}
	if pidNow == pid1 {
		var tb textbuf.Buffer
		tb.Str("VPP kept old pid ").Int(int64(pid1)).Str(" after SIGKILL")
		checks = append(checks, failCheck("crash-reconnected", tb.String()))
		return finishScenario(ScenarioPortAfterAPI, checks, ""), nil
	}
	var reconnDetail textbuf.Buffer
	reconnDetail.Str("Ze restarted VPP cleanly (").Int(int64(pid1)).Str(" -> ").Int(int64(pidNow)).Byte(')')
	checks = append(checks, passCheck("crash-reconnected", reconnDetail.String()))

	// Create ports in the restarted VPP AFTER Ze reconnected, again with zero commit/reload.
	// Flush stale peer ARP caches pointing at the pre-crash af_packet random MACs.
	_, _ = lab.containerExec(lab.peerA, "ip", "neigh", "flush", "all")
	_, _ = lab.containerExec(lab.peerB, "ip", "neigh", "flush", "all")
	if _, err := lab.vppctl("create host-interface name eth1"); err != nil {
		report.Error = err.Error()
		return report, err
	}
	if _, err := lab.vppctl("create host-interface name eth2"); err != nil {
		report.Error = err.Error()
		return report, err
	}
	if err := lab.awaitPing("post-crash late-port forwarding peerA -> peerB", 25*time.Second); err != nil {
		checks = append(checks, failCheck("post-crash-late-port-forwards", err.Error()))
		return finishScenario(ScenarioPortAfterAPI, checks, ""), nil
	}
	checks = append(checks, passCheck("post-crash-late-port-forwards", "ports appearing after crash restart forwarded with zero commit (AC-43)"))

	var summary textbuf.Buffer
	summary.Str("late ports bound and forwarded before (").Int(int64(pid1)).
		Str(") and after crash (").Int(int64(pidNow)).Str(") with zero commits")
	report = finishScenario(ScenarioPortAfterAPI, checks, summary.String())
	return report, nil
}

func formatEventCounts(prefix string, lostN, adoptedN, reconnN, withdrawnN int) string {
	var tb textbuf.Buffer
	tb.Str(prefix).
		Str("lost=").Int(int64(lostN)).
		Str(" adopted=").Int(int64(adoptedN)).
		Str(" reconnected=").Int(int64(reconnN)).
		Str(" withdrawn=").Int(int64(withdrawnN))
	return tb.String()
}

func formatSec(v float64) string {
	return strconv.FormatFloat(v, 'f', 3, 64)
}

func buildStaticRoutesConfig(count int, hop string) string {
	var tb textbuf.Buffer
	tb.Str("static {\n    table default {\n")
	for i := range count {
		octet2 := 16 + (i / 250)
		octet3 := (i % 250) + 1
		tb.Str("        route 198.").Int(int64(octet2)).Byte('.').Int(int64(octet3)).
			Str(".0/24 {\n            next { hop ").Str(hop).Str(" { } }\n        }\n")
	}
	tb.Str("    }\n}\n")
	return tb.String()
}

func (l *execLab) awaitStaticRoutesInVPP(want int, timeout time.Duration) error {
	var msgBuf textbuf.Buffer
	msgBuf.Int(int64(want)).Str(" static routes in VPP FIB")
	return l.await(msgBuf.String(), timeout, func() (bool, string) {
		out, err := l.vppctl("show ip fib summary")
		if err != nil {
			return false, err.Error()
		}
		present := 0
		for _, idx := range []int{0, want / 2, want - 1} {
			octet2 := 16 + (idx / 250)
			octet3 := (idx % 250) + 1
			var tb textbuf.Buffer
			prefix := tb.Str("198.").Int(int64(octet2)).Byte('.').Int(int64(octet3)).Str(".0/24").String()
			fibOut, fibErr := l.vppctl("show ip fib " + prefix)
			if fibErr == nil && strings.Contains(fibOut, prefix) && strings.Contains(fibOut, "ze-fib-vpp") {
				present++
			}
		}
		if present == 3 {
			return true, ""
		}
		var errBuf textbuf.Buffer
		errBuf.Str("sample routes present=").Int(int64(present)).Str("/3\n").Str(out)
		return false, errBuf.String()
	})
}

func (l *execLab) captureVPPAPITrace() (string, error) {
	if _, err := l.vppctl("api trace save /run/vpp-lab/api-trace.vpp"); err != nil {
		return "", err
	}
	out, err := l.vppctl("api trace dump /run/vpp-lab/api-trace.vpp")
	if err != nil {
		return "", err
	}
	return out, nil
}

func (l *execLab) stopPeerPIDFile(container, pidPath string) {
	raw, err := os.ReadFile(pidPath) //nolint:gosec // lab pid file inside scratch dir
	if err != nil {
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		return
	}
	if pid <= 0 {
		return
	}
	_, _ = l.containerExec(container, "kill", "-TERM", strconv.Itoa(pid))
	_ = os.Remove(pidPath)
}

func parseShowVPPStartMethod(raw string) (string, error) {
	var doc map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &doc); err != nil {
		return "", errors.New("decode show vpp json: " + err.Error())
	}
	if v, ok := doc["start-method"].(string); ok && v != "" {
		return v, nil
	}
	return "", errors.New("show vpp json missing start-method: " + raw)
}

func analyzePingTimeline(raw string, resumeEpoch float64) (pingTimelineStats, error) {
	samples := make([]float64, 0, 128)
	for line := range strings.SplitSeq(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "[") {
			continue
		}
		closeIdx := strings.IndexByte(trimmed, ']')
		if closeIdx <= 1 {
			continue
		}
		if !strings.Contains(trimmed[closeIdx:], "icmp_seq=") {
			continue
		}
		ts, err := strconv.ParseFloat(trimmed[1:closeIdx], 64)
		if err != nil {
			continue
		}
		samples = append(samples, ts)
	}
	if len(samples) < 2 {
		return pingTimelineStats{}, errors.New("insufficient timestamped ping replies recorded")
	}
	var stats pingTimelineStats
	stats.totalReplies = len(samples)
	firstPostSet := false
	var prevPost float64
	for i, ts := range samples {
		if i > 0 {
			gap := ts - samples[i-1]
			if gap > stats.maxGapSec {
				stats.maxGapSec = gap
			}
		}
		if ts < resumeEpoch {
			continue
		}
		stats.postResumeReplies++
		if !firstPostSet {
			stats.postResumeFirstSec = ts - resumeEpoch
			firstPostSet = true
			prevPost = ts
			continue
		}
		gap := ts - prevPost
		if gap > stats.postResumeMaxGapSec {
			stats.postResumeMaxGapSec = gap
		}
		prevPost = ts
	}
	if !firstPostSet {
		return stats, errors.New("no ping replies observed after SIGCONT")
	}
	return stats, nil
}

func traceContainsRouteDump(traceOut string) (string, bool) {
	lower := strings.ToLower(traceOut)
	for _, needle := range []string{"ip_route_v2_dump", "mpls_route_dump"} {
		if strings.Contains(lower, needle) {
			return needle, true
		}
	}
	return "", false
}

func waitDuration(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
