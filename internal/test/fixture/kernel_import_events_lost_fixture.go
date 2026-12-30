// Design: docs/architecture/doctor-and-health-checks.md -- what the kernel route importer reports
// Related: register_kernel_import_events_lost.go -- the fixture name this file serves
// Related: kernel_import_reload_fixture.go -- kernelImportAwait
// Related: plugin_fixture_06_events.go -- fixture06Errors, the `show errors` poll

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	kernelImportLossLink      = "zekiml0"
	kernelImportLossAddressV4 = "198.18.93.1/30"
	kernelImportLossGatewayV4 = "198.18.93.2"
	kernelImportLossAddressV6 = "2001:db8:93::1/64"
	kernelImportLossGatewayV6 = "2001:db8:93::2"

	// kernelImportLossKept stays in the kernel for the whole test.
	kernelImportLossKept = "198.18.94.0/24"
	// The events of these two are lost, when they are added and when they go.
	kernelImportLossPrefixV4 = "10.8.0.0/16"
	kernelImportLossPrefixV6 = "2001:db8:8::/48"
	// kernelImportLossChurn is added and removed to fill the queues.
	kernelImportLossChurn = "198.18.95.0/24"

	// kernelImportLossBatch is a file of ip commands. One run adds and removes the
	// churn route kernelImportLossPairs times, and leaves no route behind.
	kernelImportLossBatch = "kernel-import-churn.batch"
	kernelImportLossPairs = 5000
	// kernelImportLossRuns bounds the runs. The importer's queue holds 16 MiB
	// (mainTableBufferBytes, which the kernel doubles), estimated at three runs.
	kernelImportLossRuns = 30

	kernelImportLossCode    = "doctor-kernel-route-events-lost"
	kernelImportLossSubject = "main routing table"
	kernelImportLossFix     = "ze show errors"
)

// kernelImportEventsLost makes the kernel drop route events for the importer twice,
// and reads what the operator is told and what the importer did about it.
func kernelImportEventsLost(ctx context.Context, plugin *sdk.Plugin) (result error) {
	if err := importCreateLink(ctx, kernelImportLossLink, kernelImportLossAddressV4, kernelImportLossAddressV6); err != nil {
		return err
	}
	// Deleting a link removes its routes.
	defer func() { result = errors.Join(result, importDeleteLink(ctx, kernelImportLossLink)) }()
	churn := strings.Repeat("route add "+kernelImportLossChurn+" via "+kernelImportLossGatewayV4+" dev "+kernelImportLossLink+"\n"+
		"route del "+kernelImportLossChurn+"\n", kernelImportLossPairs)
	if err := os.WriteFile(kernelImportLossBatch, []byte(churn), 0o600); err != nil {
		return err
	}

	if err := redistChainConsume(ctx, plugin, redistChainSink); err != nil {
		return err
	}
	if err := kernelImportLossRoute(ctx, "add", kernelImportLossKept, kernelImportLossGatewayV4); err != nil {
		return err
	}
	if err := kernelImportAwait(ctx, plugin, kernelImportLossKept, true, "before any event was lost"); err != nil {
		return err
	}

	if err := kernelImportLoseEvents(ctx, "add"); err != nil {
		return err
	}
	if err := kernelImportAwaitLost(ctx, plugin, true, "after the events of its add were lost"); err != nil {
		return err
	}
	if err := importSay("the importer found both routes whose events were lost"); err != nil {
		return err
	}
	if err := kernelImportLossReported(ctx, plugin); err != nil {
		return err
	}
	if err := importSay("show errors names the lost events and the next command"); err != nil {
		return err
	}

	if err := kernelImportLoseEvents(ctx, "del"); err != nil {
		return err
	}
	if err := kernelImportAwaitLost(ctx, plugin, false, "after the events of its removal were lost"); err != nil {
		return err
	}
	if err := kernelImportAwait(ctx, plugin, kernelImportLossKept, true, "after events were lost twice"); err != nil {
		return err
	}
	if err := kernelImportLossReported(ctx, plugin); err != nil {
		return err
	}
	if err := kernelImportLossHistoryOnly(ctx, plugin); err != nil {
		return err
	}
	return importSay("two losses are one error event, which show doctor lists as history only")
}

// kernelImportLoseEvents stops the daemon, changes routes until the kernel dropped
// an event for each socket that receives route events, and then makes the change
// under test. The kernel drops every event of a full queue until it is read
// (netlink_overrun), and nothing reads it, so the events of that change are lost
// too. Only a read of the table can tell the importer of it.
func kernelImportLoseEvents(ctx context.Context, verb string) (result error) {
	if !waitForFile(ctx, "daemon.pid", liveStagesPollAttempts, liveStagesPollDelay) {
		return errors.New("daemon.pid not found")
	}
	pid, err := readPID("daemon.pid")
	if err != nil {
		return err
	}
	before, err := kernelImportDrops()
	if err != nil {
		return err
	}
	if len(before) == 0 {
		return errors.New("no socket receives IPv4 route events, so there is no importer to lose them")
	}
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		return fmt.Errorf("stop the daemon: %w", err)
	}
	// No command may be sent to the daemon before this runs.
	defer func() {
		if err := syscall.Kill(pid, syscall.SIGCONT); err != nil {
			result = errors.Join(result, fmt.Errorf("let the daemon run again: %w", err))
		}
	}()

	var last error
	if !Poll(ctx, kernelImportLossRuns, time.Millisecond, func() bool {
		if last = importCommandRun(ctx, "-batch", kernelImportLossBatch); last != nil {
			return true
		}
		var now map[string]uint64
		if now, last = kernelImportDrops(); last != nil {
			return true
		}
		return kernelImportEachDropped(before, now)
	}) {
		return fmt.Errorf("a socket that receives route events lost none in %d route changes", 2*kernelImportLossPairs*kernelImportLossRuns)
	}
	if last != nil {
		return last
	}
	if err := kernelImportLossRoute(ctx, verb, kernelImportLossPrefixV4, kernelImportLossGatewayV4); err != nil {
		return err
	}
	return kernelImportLossRoute(ctx, verb, kernelImportLossPrefixV6, kernelImportLossGatewayV6)
}

// kernelImportDrops answers how many messages the kernel dropped for each netlink
// socket of this network namespace that receives IPv4 route events, by inode.
func kernelImportDrops() (map[string]uint64, error) {
	// ipv4RouteGroup is the bit of RTNLGRP_IPV4_ROUTE, group 7.
	const ipv4RouteGroup = 1 << 6
	// The columns are sk, Eth, Pid, Groups, Rmem, Wmem, Dump, Locks, Drops, Inode
	// (netlink_native_seq_show).
	const (
		columnProtocol = 1
		columnGroups   = 3
		columnDrops    = 8
		columnInode    = 9
		columns        = 10
	)
	table, err := os.ReadFile("/proc/net/netlink")
	if err != nil {
		return nil, err
	}
	_, rows, _ := strings.Cut(string(table), "\n")
	drops := make(map[string]uint64)
	for line := range strings.Lines(rows) {
		fields := strings.Fields(line)
		if len(fields) != columns {
			return nil, fmt.Errorf("/proc/net/netlink: %d columns, want %d: %q", len(fields), columns, line)
		}
		if fields[columnProtocol] != "0" { // NETLINK_ROUTE
			continue
		}
		groups, err := strconv.ParseUint(fields[columnGroups], 16, 32)
		if err != nil {
			return nil, fmt.Errorf("/proc/net/netlink: groups of %q: %w", line, err)
		}
		if groups&ipv4RouteGroup == 0 {
			continue
		}
		dropped, err := strconv.ParseUint(fields[columnDrops], 10, 32)
		if err != nil {
			return nil, fmt.Errorf("/proc/net/netlink: drops of %q: %w", line, err)
		}
		drops[fields[columnInode]] = dropped
	}
	return drops, nil
}

// kernelImportEachDropped reports whether every socket of before dropped a message
// since. The importer's socket is one of them, and nothing names which.
func kernelImportEachDropped(before, now map[string]uint64) bool {
	for inode, dropped := range before {
		if now[inode] <= dropped {
			return false
		}
	}
	return true
}

func kernelImportLossRoute(ctx context.Context, verb, prefix, gateway string) error {
	return importCommandRun(ctx, "route", verb, prefix, "via", gateway, "dev", kernelImportLossLink)
}

func kernelImportAwaitLost(ctx context.Context, plugin *sdk.Plugin, want bool, when string) error {
	if err := kernelImportAwait(ctx, plugin, kernelImportLossPrefixV4, want, when); err != nil {
		return err
	}
	return kernelImportAwait(ctx, plugin, kernelImportLossPrefixV6, want, when)
}

// kernelImportLossReported requires that `show errors` holds one entry for the lost
// events, the one of the first loss.
func kernelImportLossReported(ctx context.Context, plugin *sdk.Plugin) error {
	match := func(entry map[string]any) bool { return entry["code"] == kernelImportLossCode }
	entries, err := fixture06Errors(ctx, plugin, WaitAttempts(10, fixture06PollDelay, 50), match)
	if err != nil {
		return fmt.Errorf("show errors never held %s: %w", kernelImportLossCode, err)
	}
	matches := fixture06MatchingErrors(entries, match)
	if len(matches) != 1 {
		return fmt.Errorf("expected one %s entry, got %d: %v", kernelImportLossCode, len(matches), matches)
	}
	entry := matches[0]
	for _, want := range []struct{ field, value string }{
		{fieldSeverity, severityError},
		{"subject", kernelImportLossSubject},
		{fieldFix, kernelImportLossFix},
	} {
		if entry[want.field] != want.value {
			return fmt.Errorf("show errors: %s is %v, want %q", want.field, entry[want.field], want.value)
		}
	}
	message := fmt.Sprint(entry[fieldMessage])
	if !strings.HasSuffix(message, "Times this happened since the importer started: 1") {
		return fmt.Errorf("show errors: the message does not count one loss: %q", message)
	}
	return nil
}

// kernelImportLossHistoryOnly requires that `show doctor` has one row with the code of the
// event, and that this is the row of the check recent-events, which lists each recent error
// event. A row of the check kernel-route-import would tell the operator to repair what the
// importer repairs by itself.
func kernelImportLossHistoryOnly(ctx context.Context, plugin *sdk.Plugin) error {
	data, err := plugin01RequireDone(ctx, plugin, "show doctor")
	if err != nil {
		return err
	}
	findings, ok := data["diagnostics"].([]any)
	if !ok {
		return fmt.Errorf("show doctor answered no list of diagnostics: %v", data)
	}
	var rows []map[string]any
	for _, finding := range findings {
		if row := plugin01Object(finding); row["code"] == kernelImportLossCode {
			rows = append(rows, row)
		}
	}
	if len(rows) != 1 {
		return fmt.Errorf("show doctor has %d rows for the lost events, want the one of the history: %v", len(rows), rows)
	}
	const history = "error event on " + kernelImportLossSubject + ": 1 time, last at "
	if message := fmt.Sprint(rows[0][fieldMessage]); !strings.Contains(message, history) {
		return fmt.Errorf("show doctor: the row of the lost events does not say %q: %q", history, message)
	}
	return nil
}
