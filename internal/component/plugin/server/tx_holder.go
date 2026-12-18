// Design: docs/architecture/api/process-protocol.md -- what a held transaction lock refuses, and how the refusal names its holder
// Related: reload.go -- txLock, which records its holder
// Related: shutdown.go -- admissionError, the refusal a reload gets
// Related: register_plugin_restart.go -- handlePluginRestart, the refusal a restart gets

package server

import (
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/opererr"
)

// txWork is the work that holds the config transaction lock.
type txWork uint8

const (
	txWorkUnspecified     txWork = iota
	txWorkConfigChange           // A reload, a commit, or the rollback of one.
	txWorkPluginRestart          // An operator's `request plugin restart`.
	txWorkExitRestart            // A failure policy starting an exited plugin again.
	txWorkExitRetire             // A failure policy leaving an exited plugin down.
	txWorkRemovalRecovery        // Recovery of a plugin removal its reload did not settle.
	txWorkPeerRebuild            // Peers rebuilt after a plugin's declarations changed.
)

// txHolder names the work that holds the transaction lock, for the operator
// whose command that lock refuses. plugin is empty for work no single plugin
// owns. The zero value names nothing: the lock is free.
type txHolder struct {
	work   txWork
	plugin string
}

// activityUnnamed is the activity of a holder that names no work.
const activityUnnamed = "another plugin or configuration change is still in progress"

// activity says what the holder is doing, as the clause that follows the colon
// of a refusal.
func (h txHolder) activity() string {
	switch h.work {
	case txWorkConfigChange:
		return "a config transaction is in flight"
	case txWorkPluginRestart:
		return "the restart of plugin " + h.plugin + " is still in progress"
	case txWorkExitRestart:
		return "ze is still starting plugin " + h.plugin + " again after it exited"
	case txWorkExitRetire:
		return "ze is still cleaning up after plugin " + h.plugin + " exited"
	case txWorkRemovalRecovery:
		return "ze is still finishing the removal of plugin " + h.plugin
	case txWorkPeerRebuild:
		return "ze is still rebuilding the peers after a plugin changed what it declares"
	case txWorkUnspecified:
		return activityUnnamed
	}
	return activityUnnamed
}

// restartBusyRefusal is the operator error of a restart of plugin name that
// holder's work refused. Only a reload or commit is named as one: an operator
// told to wait for a reload nobody started has nothing to wait for.
func restartBusyRefusal(name string, holder txHolder) *opererr.Error {
	why := "ze changes one plugin at a time, and no reload or commit is running. " +
		"That work ends without your help; run the command below once it has"
	if holder.work == txWorkConfigChange {
		why = "a restart replaces the process the reload or commit is talking to, which would fail it. " +
			"Run the command below once the reload or commit has answered"
	}
	return opererr.New("plugin "+name+" was not restarted: "+holder.activity(), why, process.RestartCommand(name))
}

// txBusyError refuses a reload because plugin work, not another reload, holds
// the transaction lock. It is ErrReloadInProgress to errors.Is, so a SIGHUP
// queues behind that work as it does behind a reload.
type txBusyError struct{ holder txHolder }

func (e *txBusyError) Error() string {
	return "config reload not started: " + e.holder.activity() +
		"; no other reload is running, so run the same command again once that work has ended"
}

func (e *txBusyError) Unwrap() error { return ErrReloadInProgress }

// Activities of an unsettled configuration that no lock holder names.
const (
	activityFilterRestore = "ze is still restoring its stored filter data"
	activityAppliedChange = "the applied configuration changed while ze was reading it"
)

// UnsettledConfigError refuses a read of the applied configuration because work
// in progress can still change it. It is ErrReloadInProgress to errors.Is, so a
// caller that retries on that keeps doing so, and Activity names the work for
// an operator: a reload, or plugin work while no reload runs.
type UnsettledConfigError struct{ activity string }

// Activity says what ze is doing, as the clause that follows the colon of a
// refusal.
func (e *UnsettledConfigError) Activity() string { return e.activity }

func (e *UnsettledConfigError) Error() string {
	return "the applied configuration is not settled: " + e.activity
}

func (e *UnsettledConfigError) Unwrap() error { return ErrReloadInProgress }
