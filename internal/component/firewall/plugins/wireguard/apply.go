// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- what a failed apply leaves active
// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: register.go -- runWireguardPlugin, which binds the handlers of accessEngine
// Related: table.go -- buildTables

package wireguard

import (
	"errors"
	"fmt"
	"reflect"
	"sync"

	"github.com/ze-software/ze/internal/component/firewall"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// accessEngine holds what the plugin's config handlers share. The SDK calls the
// handlers one at a time, and mu guards the fields that the staging helpers of
// register.go read under it.
type accessEngine struct {
	mu      sync.Mutex
	current []firewall.Table // The tables of the running config. Nil means it has no list.
	pending pendingTables
	undo    *sdk.Journal // The undo of the transaction in progress.
	// lost says that the dataplane does not hold current, so a rollback to it is
	// not a no-op.
	lost bool
}

func (e *accessEngine) verify(sections []sdk.ConfigSection) error {
	return stageVerifiedTables(sections, &e.pending, &e.mu)
}

// configure installs the lists of the config the plugin starts with.
func (e *accessEngine) configure(sections []sdk.ConfigSection) error {
	rules, err := parseWireguardSections(sections)
	if err != nil {
		return err
	}
	tables := buildTables(rules)
	if reflect.DeepEqual(e.running(), tables) {
		return nil
	}
	if len(tables) > 0 {
		if err := firewall.ValidateTables(tables); err != nil {
			return err
		}
	}
	if err := startTables(tables); err != nil {
		return err
	}
	e.setCurrent(tables)
	return nil
}

// apply installs the tables the last verify staged. After an error the router
// keeps the lists it ran before, or the error wraps sdk.ErrRunningConfigLost and
// the rollback installs them again.
func (e *accessEngine) apply() error {
	// The undo belongs to one transaction. A rollback that follows an apply which
	// failed MUST NOT replay the undo of an earlier, committed one.
	e.undo = nil

	running := e.running()
	undo, err := applyStagedTables(&e.pending, &e.mu, running, func(tables []firewall.Table) error {
		if !e.lost && reflect.DeepEqual(e.running(), tables) {
			return nil
		}
		err := replaceTables(tables, running)
		e.lost = errors.Is(err, sdk.ErrRunningConfigLost)
		if err != nil {
			e.setCurrent(running)
			return err
		}
		e.setCurrent(tables)
		return nil
	})
	e.undo = undo
	return err
}

// rollback ends the transaction, so the candidate this plugin verified is
// unstaged. The SDK calls it only after an apply this plugin accepted, or one
// that lost the running lists (pkg/plugin/sdk/config_tx_gate.go).
func (e *accessEngine) rollback() error {
	e.mu.Lock()
	e.pending.clear()
	e.mu.Unlock()

	undo := e.undo
	e.undo = nil
	// refuse-by-default: guards runWireguardPlugin -- no undo means that this transaction changed nothing here.
	if undo == nil {
		return nil
	}
	return errors.Join(undo.Rollback()...)
}

func (e *accessEngine) running() []firewall.Table {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.current
}

func (e *accessEngine) setCurrent(tables []firewall.Table) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.current = tables
}

// startTables installs the tables of the config the plugin starts with. There is
// no earlier config to go back to, so what a failure leaves registered is what
// firewall.ApplyTables says.
//
// A dataplane that did not answer is not a refusal. The tables stay registered
// for the next firewall reconcile, and the plugin starts: a plugin that stopped
// here would leave tables that no later commit could change or withdraw.
func startTables(tables []firewall.Table) error {
	result, err := firewall.ApplyTables(tableOwner, tables)
	if err == nil {
		logTables(tables, result)
		return nil
	}
	if errors.Is(err, sdk.ErrRunningConfigLost) {
		// The dataplane holds neither set of tables, those of the other owners included.
		if repairErr := firewall.ApplyAll(); repairErr != nil {
			return fmt.Errorf("the WireGuard source lists are not active, and applying the other firewall tables again failed (%w): %w", repairErr, err)
		}
		return fmt.Errorf("the WireGuard source lists are not active: %w", err)
	}
	unanswered := errors.Is(err, firewall.ErrKernelTimeout) || errors.Is(err, firewall.ErrApplyUnconfirmed)
	if unanswered {
		logger().Error("the WireGuard source lists may not be active: the firewall did not confirm them, and Ze applies them again with the next firewall change",
			"code", doctorWireguardAccessMissingCode, "fix", "ze show firewall ruleset", "error", err)
		return nil
	}
	return fmt.Errorf("the firewall did not take the WireGuard source lists of this configuration: %w", err)
}

// replaceTables changes the installed tables to tables. running are the tables of
// the config that stays in force when the transaction fails, and tables equals
// them when a rollback goes back to it.
//
// After an error the registry holds running, so the next reconcile of any
// firewall owner enforces the running config. The dataplane holds it too, or the
// error wraps sdk.ErrRunningConfigLost, or this was the rollback, whose error
// makes the engine restart the plugin.
func replaceTables(tables, running []firewall.Table) error {
	result, err := firewall.ReplaceTables(tableOwner, tables)
	if err == nil {
		logTables(tables, result)
		return nil
	}
	if reflect.DeepEqual(tables, running) {
		// The registry still holds the lists rolled back.
		if registerErr := firewall.RegisterTables(tableOwner, running); registerErr != nil {
			return fmt.Errorf("%w: %w", registerErr, err)
		}
		return fmt.Errorf("the WireGuard source lists from before the commit are not confirmed active: %w", err)
	}
	if errors.Is(err, sdk.ErrRunningConfigLost) {
		return err // The rollback applies the running lists, and with them every owner's tables.
	}
	// A timeout alone does not say that the change was sent (firewall.Backend).
	if !errors.Is(err, firewall.ErrApplyUnconfirmed) {
		return fmt.Errorf("the firewall did not take the new WireGuard source lists, and the running ones stay active: %w", err)
	}
	// ApplyTables, not Reconcile: the answer is then the verdict on the running lists.
	putBack, putBackErr := firewall.ApplyTables(tableOwner, running)
	if putBackErr != nil {
		return sdk.RunningConfigLost(firewall.JoinPutBackFailure(err, putBackErr),
			"the firewall could not apply the new WireGuard source lists, and could not put the running ones back",
			"correct what the error above names")
	}
	return firewall.AnswerPutBack("WireGuard source lists", err, putBack)
}

func logTables(tables []firewall.Table, result firewall.ReconcileResult) {
	if result == firewall.ReconcileQueued {
		logger().Info(queuedLogMessage())
		return
	}
	if len(tables) == 0 {
		logger().Info("wireguard source-access table withdrawn")
		return
	}
	logger().Info("wireguard source-access table applied",
		"sets", len(tables[0].Sets),
		"terms", len(tables[0].Chains[0].Terms),
	)
}

func queuedLogMessage() string {
	switch firewall.LastQueuedReason() {
	case firewall.QueuedNotConnected:
		return "wireguard source-access table waits because VPP is not connected, and Ze applies it when VPP connects"
	case firewall.QueuedRestore, firewall.QueuedNone:
		return "wireguard source-access table waits because a filter restore is in progress, and Ze applies it at its end"
	default:
		panic("BUG: firewall-wireguard: unknown QueuedReason")
	}
}
