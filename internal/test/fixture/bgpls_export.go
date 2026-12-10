// Design: docs/architecture/wire/nlri-bgpls.md -- native routing-database export.
// Related: test/plugin/bgpls-export-lifecycle.ci -- peer-side wire assertions.
package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("plugin/bgpls-export-lifecycle", func(ctx context.Context, _ []string) error {
		// A declaration query answers before the reload inputs are written,
		// with what Observe declares for the same registration.
		registration := &sdk.Registration{}
		if declared, err := answerQuery(mergeObserverSends(registration)); declared {
			return err
		}
		// Prepare the three reload inputs before startup releases the peer.
		// The observer waits for each wire transition and completed reload.
		original, err := os.ReadFile(fileBGPConf)
		if err != nil {
			return err
		}
		schema, err := config.YANGSchema()
		if err != nil {
			return err
		}
		tree, err := config.NewParser(schema).Parse(string(original))
		if err != nil {
			return err
		}
		withoutSource := tree.Clone()
		if withoutSource.RemoveContainer("isis") == nil {
			return errors.New("native exporter fixture requires an isis block")
		}
		bgp := tree.GetContainer("bgp")
		if bgp == nil {
			return errors.New("native exporter fixture requires a bgp block")
		}
		if bgp.RemoveContainer("ls-export") == nil {
			return errors.New("native exporter fixture requires a bgp ls-export block")
		}
		for _, input := range []struct{ path, config string }{
			{"bgpls-restore.conf", string(original)},
			{"bgpls-without-source.conf", config.Serialize(withoutSource, schema)},
			{"bgpls-disabled.conf", config.Serialize(tree, schema)},
		} {
			if err := busWriteAtomicFile(input.path, input.config); err != nil {
				return err
			}
		}
		return Observe(ctx, "plugin/bgpls-export-lifecycle", registration, bgplsExportLifecycle)
	}, StopsDaemon)
}

func bgplsExportLifecycle(ctx context.Context, p *sdk.Plugin) error {
	if err := p12WaitPeersEOR(ctx, p, "collector"); err != nil {
		return err
	}
	for _, step := range []struct {
		updates int
		config  string
	}{
		{3, "bgpls-without-source.conf"},
		{4, "bgpls-restore.conf"},
		{5, "bgpls-disabled.conf"},
		{6, ""},
	} {
		var row map[string]any
		var lastErr error
		if !Poll(ctx, WaitAttempts(40, 250*time.Millisecond, 100), 250*time.Millisecond, func() bool {
			row, lastErr = peerRow07(ctx, p, "127.0.0.1")
			return lastErr == nil && number07(row["eor-sent"]) == 1 && number07(row["updates-sent"]) >= step.updates
		}) {
			database := command07(ctx, p, "show isis database | recursive")
			return fmt.Errorf("native topology lifecycle did not reach UPDATE %d: peer=%v error=%v; IS-IS database status=%s data=%v error=%v", step.updates, row, lastErr, database.status, database.data, database.err) //nolint:errorlint // Either poll error may be nil here; %w would print %!w(<nil>), and it is diagnostic context, not a cause a caller unwraps.
		}
		if got := number07(row["updates-sent"]); got != step.updates {
			return fmt.Errorf("native topology lifecycle sent %d UPDATEs, want %d", got, step.updates)
		}
		if step.config != "" {
			if err := bgplsReload(ctx, p, step.config); err != nil {
				return err
			}
		}
	}
	fmt.Fprintln(os.Stderr, "OK native BGP-LS source replay and withdrawals reached collector")
	return nil
}

func bgplsReload(ctx context.Context, p *sdk.Plugin, source string) error {
	baseline := reloadGeneration(ctx, p)
	if baseline < 0 {
		return fmt.Errorf("before %s: reload generation unavailable", source)
	}
	pid, err := readPID(fileDaemonPID)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(source) //nolint:gosec // the path is a fixture file the test scenario names
	if err != nil {
		return err
	}
	if err := plugin01AtomicWrite(fileBGPConf, data); err != nil {
		return err
	}
	if err := syscall.Kill(pid, syscall.SIGHUP); err != nil {
		return err
	}
	// A withdrawal can precede candidate promotion. Only the whole-reload
	// generation lets the next rewrite avoid racing that file publication.
	// A SIGHUP reload verifies and applies through every plugin, so a loaded
	// run stretches it past any constant; the bound derives from the budget.
	var status string
	var result map[string]any
	if !Poll(ctx, WaitAttempts(40, 100*time.Millisecond, 100), 100*time.Millisecond, func() bool {
		status, result, err = dispatchMap(ctx, p, "show system reload | status")
		return err == nil && status == statusDone && int64(number07(result["generation"])) > baseline
	}) {
		return fmt.Errorf("%s: reload did not complete after generation %d: status=%s data=%v error=%v", source, baseline, status, result, err) //nolint:errorlint // The last poll error may be nil here; %w would print %!w(<nil>), and it is diagnostic context, not a cause a caller unwraps.
	}
	if result["last-outcome"] != reloadOutcomeApplied {
		return fmt.Errorf("%s: reload was not applied: %v", source, result)
	}
	return nil
}
