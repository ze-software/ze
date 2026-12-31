// Design: docs/architecture/testing/interop.md -- Stage 8C full-table mark dump systemd scenario (AC-9, A-1).
// Related: systemd_guest.go -- shared warm Debian 13 systemd KVM guest pool.

package vpplifecycle

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

const (
	fullTableAliveSeconds     = 2
	fullTableBlockCount       = 100000
	fullTableBlocks           = 10
	fullTableExtraTables      = 600
	fullTableStaleLogFragment = "fib-vpp: IP routes left in VPP by a previous run"
	fullTableConnectFragment  = "vpp: GoVPP connected"
	fullTableTraceFile        = "/tmp/fulltable-api-trace.vpp"
)

func runFullTableDumpScenario(ctx context.Context, root string, progress func(string)) (ScenarioReport, error) {
	return runSingleSystemdScenario(ctx, root, ScenarioFullTableDump, progress)
}

func runSystemdFullTableDump(ctx context.Context, p *systemdGuestPool) (ScenarioReport, error) {
	const vppBlockInit = `vpp {
    enabled true;
    api-socket /run/ze-vpp/api.sock;
    stats { socket-path /run/ze-vpp/stats.sock; }
    lcp { enabled false; }
    cpu { poll-sleep 5ms; }
    memory { main-heap 2G; buffers 4096; hugepage-size default; }
    plugins { dpdk false; af-packet false; }
    recovery { alive-time 180; verify-time 10; deadline 240; long-read-time 180; }
}`
	vppBlockRestart := strings.Replace(vppBlockInit, "alive-time 180;", "alive-time 2;", 1)
	extraTop := systemdLoopIfacePrefix + "10.250.9.1/24" + systemdLoopIfaceSuffix +
		"fib { vpp { } }\n" +
		buildBlackholeStaticConfig(staticRouteNum)

	confInit := p.buildZeConf(vppBlockInit, extraTop)
	confRestart := p.buildZeConf(vppBlockRestart, extraTop)
	if err := p.installZeConf(ctx, confInit); err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: err.Error()}, err
	}
	if err := p.clearEventLog(ctx); err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: err.Error()}, err
	}
	if _, err := p.mustSSH(ctx, "start ze.service for full-table-dump", "systemctl start "+systemdZeUnit); err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: err.Error()}, err
	}
	if err := p.awaitZeConnected(ctx); err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: err.Error()}, err
	}
	if err := awaitGuestBlackholeRoutes(ctx, p, staticRouteNum); err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: err.Error()}, err
	}

	pid1, err := p.systemctlShow(ctx, systemdUnitName, "MainPID")
	if err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: "missing unit MainPID: " + err.Error()}, errors.New("missing unit MainPID")
	}
	if pid1 == "" {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: "missing unit MainPID"}, errors.New("missing unit MainPID")
	}
	if pid1 == "0" {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: "missing unit MainPID: 0"}, errors.New("missing unit MainPID")
	}
	inv1, err := p.systemctlShow(ctx, systemdUnitName, "InvocationID")
	if err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: "missing unit InvocationID: " + err.Error()}, errors.New("missing unit InvocationID")
	}
	if inv1 == "" {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: "missing unit InvocationID"}, errors.New("missing unit InvocationID")
	}

	cliScript := buildFullTableCLIScript(fullTableBlocks, fullTableExtraTables, fullTableBlockCount)
	cliOut, err := p.vppctl(ctx, strings.TrimRight(cliScript, "\n"))
	if err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: err.Error()}, err
	}
	if strings.Contains(cliOut, "parse error") {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: "VPP rejected full-table CLI script:\n" + cliOut}, errors.New("VPP rejected full-table CLI script")
	}
	if strings.Contains(cliOut, "unknown input") {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: "VPP rejected full-table CLI script:\n" + cliOut}, errors.New("VPP rejected full-table CLI script")
	}
	fibSummary, err := p.vppctl(ctx, "show ip fib summary")
	if err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: err.Error()}, err
	}
	if !hasHighFIBCount(fibSummary, fullTableBlocks*fullTableBlockCount) {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: "unexpected VPP FIB summary after full-table preload:\n" + fibSummary + "\n---cli output---\n" + cliOut}, errors.New("full-table preload did not populate VPP FIB")
	}
	// Switch to alive-time 2s (same startup.conf) while stopping only ze.service (leaving VPP unit running),
	// then enable API tracing right before starting ze.service beside the still-running VPP unit.
	if _, err := p.mustSSH(ctx, "stop ze.service leaving full-table VPP active", "systemctl stop "+systemdZeUnit); err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: err.Error()}, err
	}
	if _, err := p.vppctl(ctx, "api trace on"); err != nil {
		diag, _ := p.ssh(ctx, "sudo bash -c 'systemctl status "+systemdUnitName+" --no-pager -l 2>&1 | tail -n 25; journalctl -u "+systemdZeUnit+" --no-pager -n 25 2>&1'", nil)
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: err.Error() + "\n" + diag.Stdout}, err
	}
	if err := p.installZeConf(ctx, confRestart); err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: err.Error()}, err
	}
	if err := p.clearEventLog(ctx); err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: err.Error()}, err
	}
	sinceOut, err := p.mustSSH(ctx, "capture guest UTC timestamp", "date -u +%Y-%m-%d\\ %H:%M:%S")
	if err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: err.Error()}, err
	}
	sinceTS := strings.TrimSpace(sinceOut)
	if _, err := p.mustSSH(ctx, "start ze.service beside full-table VPP", "systemctl start "+systemdZeUnit); err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: err.Error()}, err
	}
	if err := p.awaitZeConnected(ctx); err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: err.Error()}, err
	}

	checks := make([]CheckReport, 0, 5)
	pid2, _ := p.systemctlShow(ctx, systemdUnitName, "MainPID")
	inv2, _ := p.systemctlShow(ctx, systemdUnitName, "InvocationID")
	if pid2 != pid1 {
		checks = append(checks, failCheck("same-vpp-unit-and-pid",
			"VPP unit changed across Ze restart: pid "+pid1+"->"+pid2+" inv "+inv1+"->"+inv2))
		return finishScenario(ScenarioFullTableDump, checks, ""), nil
	}
	if inv2 != inv1 {
		checks = append(checks, failCheck("same-vpp-unit-and-pid",
			"VPP unit changed across Ze restart: pid "+pid1+"->"+pid2+" inv "+inv1+"->"+inv2))
		return finishScenario(ScenarioFullTableDump, checks, ""), nil
	}
	checks = append(checks, passCheck("same-vpp-unit-and-pid",
		systemdUnitName+" stayed active at pid="+pid2+" (inv="+inv2+") across Ze restart"))

	var restartLog string
	if err := p.await(ctx, "fib-vpp stale mark dump log line", 45*time.Second, func() (bool, string) {
		out, jErr := p.mustSSH(ctx, "read ze.service journal",
			"journalctl -u "+systemdZeUnit+" --since "+strconv.Quote(sinceTS)+" --output=cat --no-pager")
		if jErr != nil {
			return false, jErr.Error()
		}
		restartLog = out
		if strings.Contains(restartLog, fullTableStaleLogFragment) {
			return true, ""
		}
		return false, "waiting for markStale completion log line"
	}); err != nil {
		checks = append(checks, failCheck("mark-dump-completed", err.Error(), restartLog))
		return finishScenario(ScenarioFullTableDump, checks, ""), nil
	}
	if _, err := p.vppctl(ctx, "api trace save "+fullTableTraceFile); err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: err.Error()}, err
	}

	dumpDur, dumpCount, parseErr := parseFullTableDumpDuration(restartLog)
	if parseErr != nil {
		checks = append(checks, failCheck("mark-dump-duration", parseErr.Error(), restartLog))
		return finishScenario(ScenarioFullTableDump, checks, ""), nil
	}
	if dumpCount < staticRouteNum {
		checks = append(checks, failCheck("mark-dump-count",
			"marked stale routes="+strconv.Itoa(dumpCount)+", want >= "+strconv.Itoa(staticRouteNum)))
		return finishScenario(ScenarioFullTableDump, checks, ""), nil
	}
	if dumpDur <= time.Duration(fullTableAliveSeconds)*time.Second {
		checks = append(checks, failCheck("mark-dump-outlasts-alive-time",
			"mark dump took "+dumpDur.String()+" <= alive-time "+strconv.Itoa(fullTableAliveSeconds)+"s", restartLog))
		return finishScenario(ScenarioFullTableDump, checks, ""), nil
	}
	checks = append(checks, passCheck("mark-dump-outlasts-alive-time",
		"mark dump took "+dumpDur.String()+" (> alive-time "+strconv.Itoa(fullTableAliveSeconds)+"s) for "+strconv.Itoa(dumpCount)+" Ze routes (AC-9, A-1)"))

	events, err := p.readEvents(ctx)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: err.Error()}, err
	}
	lostN := countEvent(events, vppevents.EventLost)
	adoptedN := countEvent(events, vppevents.EventAdopted)
	reconnN := countEvent(events, vppevents.EventReconnected)
	if lostN+adoptedN+reconnN != 0 {
		checks = append(checks, failCheck("no-false-loss-during-dump",
			formatEventCounts("unexpected lifecycle events during long-read mark dump: ", lostN, adoptedN, reconnN, 0)))
		return finishScenario(ScenarioFullTableDump, checks, ""), nil
	}
	checks = append(checks, passCheck("no-false-loss-during-dump",
		"zero vpp/lost, vpp/adopted, or vpp/reconnected events while long-read mark dump outlasted alive-time"))

	traceOut, err := p.vppctl(ctx, "api trace dump "+fullTableTraceFile)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioFullTableDump, Error: err.Error()}, err
	}
	msg, ok := traceContainsRouteDump(traceOut)
	// refuse-by-default: guards runFullTableDumpScenario -- missing ip_route_v2_dump is recorded as failed check route-dump-api-recorded in ScenarioReport rather than an abortive error
	if !ok {
		checks = append(checks, failCheck("route-dump-api-recorded", "expected ip_route_v2_dump in VPP API trace during restart", traceOut))
		return finishScenario(ScenarioFullTableDump, checks, ""), nil
	}
	checks = append(checks, passCheck("route-dump-api-recorded", "recorded "+msg+" in VPP API trace during markStale"))

	if err := awaitGuestBlackholeRoutes(ctx, p, staticRouteNum); err != nil {
		checks = append(checks, failCheck("routes-intact-after-restart", err.Error()))
		return finishScenario(ScenarioFullTableDump, checks, ""), nil
	}
	checks = append(checks, passCheck("routes-intact-after-restart", "Ze static routes verified in VPP FIB after restart without killing VPP"))

	var summary textbuf.Buffer
	summary.Str("mark dump ").Str(dumpDur.String()).Str(" (> ").Int(fullTableAliveSeconds).
		Str("s alive-time) kept pid=").Str(pid2).Str(" and ").Int(int64(dumpCount)).Str(" routes")
	return finishScenario(ScenarioFullTableDump, checks, summary.String()), nil
}

func buildBlackholeStaticConfig(count int) string {
	var tb textbuf.Buffer
	tb.Str("static {\n    table default {\n")
	for i := range count {
		octet2 := 16 + (i / 250)
		octet3 := (i % 250) + 1
		tb.Str("        route 198.").Int(int64(octet2)).Byte('.').Int(int64(octet3)).
			Str(".0/24 {\n            blackhole { }\n        }\n")
	}
	tb.Str("    }\n}\n")
	return tb.String()
}

func awaitGuestBlackholeRoutes(ctx context.Context, p *systemdGuestPool, want int) error {
	return p.await(ctx, strconv.Itoa(want)+" Ze static blackhole routes in VPP FIB", 25*time.Second, func() (bool, string) {
		present := 0
		lastDetail := ""
		for _, idx := range []int{0, want / 2, want - 1} {
			octet2 := 16 + (idx / 250)
			octet3 := (idx % 250) + 1
			var tb textbuf.Buffer
			prefix := tb.Str("198.").Int(int64(octet2)).Byte('.').Int(int64(octet3)).Str(".0/24").String()
			out, err := p.vppctl(ctx, "show ip fib "+prefix)
			if err != nil {
				lastDetail = "err=" + err.Error()
				continue
			}
			if strings.Contains(out, prefix) && strings.Contains(out, "ze-fib-vpp") {
				present++
				continue
			}
			lastDetail = "out=" + strings.TrimSpace(out)
		}
		if present == 3 {
			return true, ""
		}
		return false, "present=" + strconv.Itoa(present) + "/3 (" + lastDetail + ")"
	})
}

func buildFullTableCLIScript(v4Blocks, extraTables, perBlock int) string {
	var tb textbuf.Buffer
	for b := range v4Blocks {
		netFirst := 16 + (b / 8)
		netSecond := (b % 8) * 32
		tb.Str("ip route add ").Int(int64(netFirst)).Byte('.').Int(int64(netSecond)).
			Str(".0.0/28 count ").Int(int64(perBlock)).
			Str(" via 10.250.9.2 loop0\n")
	}
	for t := 1; t <= extraTables; t++ {
		tb.Str("ip table add ").Int(int64(t)).Byte('\n')
	}
	return tb.String()
}

func hasHighFIBCount(fibSummary string, minTotal int) bool {
	for tok := range strings.FieldsSeq(fibSummary) {
		if n, err := strconv.Atoi(strings.TrimSuffix(tok, ",")); err == nil && n >= minTotal {
			return true
		}
	}
	return false
}

// parseFullTableDumpDuration computes elapsed time between "vpp: GoVPP connected"
// and "fib-vpp: IP routes left in VPP by a previous run" and extracts count.
func parseFullTableDumpDuration(zeLog string) (time.Duration, int, error) {
	var (
		startTS, endTS time.Time
		count          = -1
	)
	for line := range strings.SplitSeq(zeLog, "\n") {
		if startTS.IsZero() && strings.Contains(line, fullTableConnectFragment) {
			if ts, ok := parseSlogTimestamp(line); ok {
				startTS = ts
			}
		}
		if strings.Contains(line, fullTableStaleLogFragment) {
			if ts, ok := parseSlogTimestamp(line); ok {
				endTS = ts
			}
			if _, after, ok := strings.Cut(line, "count="); ok {
				fields := strings.Fields(after)
				if len(fields) > 0 {
					if n, err := strconv.Atoi(fields[0]); err == nil {
						count = n
					}
				}
			}
		}
	}
	if startTS.IsZero() {
		return 0, 0, errors.New("restart log missing GoVPP connected timestamp")
	}
	if endTS.IsZero() {
		return 0, 0, errors.New("restart log missing fib-vpp stale count timestamp")
	}
	if count < 0 {
		return 0, 0, errors.New("restart log missing fib-vpp count=<n> field")
	}
	return endTS.Sub(startTS), count, nil
}

func parseSlogTimestamp(line string) (time.Time, bool) {
	for tok := range strings.FieldsSeq(line) {
		raw, ok := strings.CutPrefix(tok, "time=")
		if !ok {
			continue
		}
		ts, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			continue
		}
		return ts, true
	}
	return time.Time{}, false
}
