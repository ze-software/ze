// Design: docs/guide/flowspec-protected-router.md -- selected FlowSpec installation
// Related: selected.go -- validated winning-route consumer
// Related: apply.go -- settle, which finds a refused rule and applies a change again
package flowspecfirewall

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/slogutil"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const maxRulesDefault = 1000

var loggerPtr atomic.Pointer[slog.Logger]

func init() { //nolint:gochecknoinits // logger bootstrap only
	loggerPtr.Store(slogutil.DiscardLogger())
}

func logger() *slog.Logger { return loggerPtr.Load() }

func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

type bridge struct {
	selectedMu sync.Mutex
	stopped    bool
	rules      *ruleMap
	// retry runs while a change waits for the firewall. selectedMu guards it.
	retry *time.Timer
	log   *slog.Logger
}

func newBridge(log *slog.Logger) *bridge {
	return &bridge{rules: newRuleMap(maxRulesDefault), log: log}
}

// applyRules makes the firewall hold the selected rules. A rule the firewall
// refuses leaves the map, and a change it did not take is applied again later.
//
// MUST be called with selectedMu held.
func (b *bridge) applyRules() {
	if err := b.settle(b.rules.unconfirmed()); err != nil {
		b.waitForFirewall(err)
		return
	}
	b.stopWaiting()
}

// clearStaleRules takes ownership of the previous process's table before
// removing it. A fresh kernel firewall backend cannot remove an unclaimed ze_* table.
func clearStaleRules() error {
	claim := firewall.Table{Name: tableName, Family: firewall.FamilyInet}
	if _, err := firewall.ApplyTables(tableOwner, []firewall.Table{claim}); err != nil {
		_ = firewall.RegisterTables(tableOwner, nil) // An empty registration cannot fail name validation.
		if errors.Is(err, sdk.ErrRunningConfigLost) {
			// The dataplane holds no set for certain, those of the other owners included.
			err = errors.Join(err, firewall.ApplyAll())
		}
		return fmt.Errorf("clearing stale FlowSpec rules: %w", err)
	}
	if err := withdrawTable(); err != nil {
		return fmt.Errorf("removing the empty FlowSpec table: %w", err)
	}
	return nil
}

// removeRules keeps selected-route delivery live when removal fails. Holding
// selectedMu prevents a concurrent update from repopulating the withdrawal.
func (b *bridge) removeRules() error {
	b.selectedMu.Lock()
	defer b.selectedMu.Unlock()
	if err := withdrawTable(); err != nil {
		b.applyRules()
		return err
	}
	b.stopWaiting()
	b.stopped = true
	return nil
}

func runEngine(conn net.Conn) int {
	log := logger()
	p := sdk.NewWithConn("flowspec-firewall", conn)
	defer func() { _ = p.Close() }()
	b := newBridge(log)
	eb := getEventBusRef()
	if eb == nil {
		log.Error("flowspec-firewall requires the BGP RIB event bus")
		return 1
	}
	var unsubscribe func()
	initialized := false
	stop := func() {
		if unsubscribe != nil {
			unsubscribe()
		}
		b.selectedMu.Lock()
		defer b.selectedMu.Unlock()
		b.stopWaiting()
		b.stopped = true
	}
	defer stop()
	p.OnBye(func(reason string) error {
		if reason != "removed" {
			return nil
		}
		// Removal runs while the firewall dependency is still alive. Failure
		// keeps the subscription and prior desired rules available to rollback.
		if err := b.removeRules(); err != nil {
			return err
		}
		if unsubscribe != nil {
			unsubscribe()
		}
		return nil
	})
	p.OnConfigure(func(_ []sdk.ConfigSection) error {
		// Configure also compensates a failed removal. The existing selection
		// and subscription remain live in that case and must not be reset.
		if initialized {
			return nil
		}
		// Dependencies finish configuration before this callback. Replaying
		// earlier could autoload the kernel backend before the configured backend is ready.
		if err := clearStaleRules(); err != nil {
			return err
		}
		b.selectedMu.Lock()
		b.stopped = false
		b.selectedMu.Unlock()
		unsubscribe = ribevents.FlowSpecChanged.Subscribe(eb, b.handleSelected)
		if _, err := ribevents.ReplayRequest.Emit(eb, &replay.Request{ReplayID: replay.Broadcast}); err != nil {
			unsubscribe()
			unsubscribe = nil
			b.selectedMu.Lock()
			b.stopped = true
			b.rules = newRuleMap(maxRulesDefault)
			b.stopWaiting()
			cleanupErr := withdrawTable()
			b.selectedMu.Unlock()
			return errors.Join(err, cleanupErr)
		}
		initialized = true
		return nil
	})
	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		Sends: flowspecFirewallSends(),
	}); err != nil {
		log.Error("flowspec-firewall plugin failed", "error", err)
		return 1
	}
	log.Info("flowspec-firewall plugin stopped")
	return 0
}
