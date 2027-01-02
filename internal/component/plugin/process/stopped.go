// Design: docs/architecture/doctor-and-health-checks.md -- plugin state a runtime check reads
// Related: manager.go -- ProcessManager, which holds the stop record of each plugin
// Related: process.go -- the two exits that record the exit status
// Related: ../server/failure_policy.go -- applyFailurePolicy, which records a stop the policy chose
//
// A configured plugin that is not running is a fault an operator has to be
// told about, with the reason, or `ze doctor` reads a stopped plugin as one
// nobody configured. Every path that leaves a configured plugin down records
// it here, and the record raises doctor-plugin-stopped on the report bus, so
// the `plugins` health row reads down for every one of those paths, not only
// for the respawn limit. A start that reaches running clears it, and so does
// a removal, because a plugin the configuration no longer names is not down.

package process

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// stoppedTimeLayout is how StoppedMessage writes when the plugin went down.
const stoppedTimeLayout = time.RFC3339

// StopCause says why a configured plugin is not running. The zero value is a
// cause nobody set, which RecordStop refuses.
type StopCause uint8

const (
	// StopUnspecified is no cause: a ze defect if it is ever recorded.
	StopUnspecified StopCause = iota
	// StopRespawnLimit: the per-window or cumulative respawn limit disabled
	// the plugin (Restart).
	StopRespawnLimit
	// StopPolicyExit: the plugin exited and its failure policy (ignore, or
	// none declared) does not start it again.
	StopPolicyExit
	// StopRestartFailed: the plugin exited, its policy asked for a restart,
	// and the restart failed.
	StopRestartFailed
	// StopHandshakeFailed: the plugin's startup handshake did not reach the
	// running stage, so ze runs without it.
	StopHandshakeFailed
)

// String is the cause as an operator reads it in a doctor row.
func (c StopCause) String() string {
	switch c {
	case StopUnspecified:
		return "unspecified"
	case StopRespawnLimit:
		return "the respawn limit disabled it"
	case StopPolicyExit:
		return "it exited and its failure policy does not start it again"
	case StopRestartFailed:
		return "it exited and could not be started again"
	case StopHandshakeFailed:
		return "its startup handshake failed"
	}
	return "unknown stop cause"
}

// PluginStop is the record of one configured plugin that is down. It is a
// value type: the doctor snapshot copies it across into the checks.
type PluginStop struct {
	// Cause is why the plugin is down.
	Cause StopCause
	// Detail is what the path that stopped it knew: the error, or the limit.
	Detail string
	// Policy is the failure policy ze applied, empty where none was applied
	// (the respawn limit, a failed handshake).
	Policy string
	// ExitStatus is how the last process ended. Its zero value is no process
	// exit, for a stop where no process ended (a handshake that never started
	// one).
	ExitStatus ProcessExit
	// Time is when the stop was recorded.
	Time time.Time
	// CleanupOwed is true while a stopped predecessor of this plugin still
	// owes its runtime cleanup, so ze refuses to start a replacement until
	// that cleanup finishes.
	CleanupOwed bool
}

// RestartCommand is the command that starts a stopped plugin again
// (request plugin restart, handlePluginRestart in plugin/server). The doctor
// row and the bus warning name it as the fix.
func RestartCommand(name string) string {
	return "ze request plugin restart " + name
}

// DaemonRestartLastResort names the one way out when a stopped process's
// cleanup never finishes: restarting the ze daemon ends every call a plugin
// made into it. privilege.RestartRemedy offers systemctl only under ze.service
// and explains the stop-and-start steps otherwise.
func DaemonRestartLastResort() string {
	return "if it never finishes, the last resort is to restart the ze daemon, " +
		"which ends every call a plugin made into it: " + privilege.RestartRemedy()
}

// StoppedFix is the fix command for a stopped plugin, shared by the
// doctor-plugin-stopped report-bus warning and ze show doctor's plugin-stopped
// row. It stays the bare restart command even while stop.CleanupOwed is true;
// the cleanup-owed refusal and daemon-restart last resort live in
// StoppedMessage.
func StoppedFix(name string, _ *PluginStop) string {
	return RestartCommand(name)
}

// Enable lifts a respawn-limit disable and forgets the respawn history of
// plugin name, so the next Restart runs. Only an operator's order calls it
// (request plugin restart): the limit guards against a crash loop nobody asked
// for. It refuses an empty name with ErrEmptyPluginName. Safe for concurrent
// use.
func (pm *ProcessManager) Enable(name string) error {
	if name == "" {
		return ErrEmptyPluginName
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	pm.enableLocked(name)
	return nil
}

// enableLocked is Enable for a caller that holds pm.mu.
func (pm *ProcessManager) enableLocked(name string) {
	delete(pm.disabled, name)
	delete(pm.respawnTimes, name)
	delete(pm.totalRespawns, name)
}

// RecordStop records that configured plugin name is down and raises
// doctor-plugin-stopped for it on the report bus, naming the cause and the
// command that starts it again. A later record replaces an earlier one: the
// latest cause is the one an operator acts on. It refuses an empty name with
// ErrEmptyPluginName. Safe for concurrent use.
func (pm *ProcessManager) RecordStop(name string, stop PluginStop) error {
	if name == "" {
		return ErrEmptyPluginName
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	pm.recordStoppedLocked(name, stop)
	return nil
}

// HeldDown is what the manager holds for a plugin configured and down, as a
// reload found it before starting it again: the held config, the stop record,
// the respawn supervision (the respawn-limit disable, the restarts in the
// window, the restarts over the daemon's life), the plugin's status and
// queue-depth gauge series, and the objects of its metrics. A refused reload's rollback of that start drops
// all of it (Unconfigure), and the start itself replaced the held config with
// the candidate's (StartMore); RestoreStopped puts it back. Only
// ProcessManager.HeldDownOf builds one.
type HeldDown struct {
	config        plugin.PluginConfig
	stop          PluginStop
	disabled      bool
	respawnTimes  []time.Time
	totalRespawns int
	series        gaugeSeries
	objects       metrics.HeldObjects
}

// HeldDownOf answers the state of plugin name when the manager holds it
// configured and down: no process runs it, its config is held, and it carries a
// stop record. false means it is running, not configured, carries no stop
// record, or name is empty. Safe for concurrent use.
func (pm *ProcessManager) HeldDownOf(name string) (HeldDown, bool) {
	if name == "" {
		return HeldDown{}, false
	}
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	if pm.processes[name] != nil {
		return HeldDown{}, false
	}
	stop, down := pm.stopped[name]
	if !down {
		return HeldDown{}, false
	}
	index := pm.configIndexLocked(name)
	if index < 0 {
		return HeldDown{}, false
	}
	held := HeldDown{
		config:        pm.configs[index],
		stop:          stop,
		disabled:      pm.disabled[name],
		respawnTimes:  slices.Clone(pm.respawnTimes[name]),
		totalRespawns: pm.totalRespawns[name],
		objects:       pm.metricObjectsLocked(name).hold(),
	}
	if pm.pmetrics != nil {
		pm.statusMu.Lock()
		held.series = pm.pmetrics.series[name]
		pm.statusMu.Unlock()
	}
	return held, true
}

// configIndexLocked answers where pm.configs holds plugin name, or -1.
// The caller MUST hold pm.mu.
func (pm *ProcessManager) configIndexLocked(name string) int {
	return slices.IndexFunc(pm.configs, func(held plugin.PluginConfig) bool {
		return held.Name == name
	})
}

// RestoreStopped holds a plugin configured and down again as held recorded
// it, before a start that a refused reload rolled back: the held config, the
// stop record, the respawn-limit disable, the respawn history and budget, the
// gauge series that existed, and the objects of its metrics with their states
// and numbers. Those of a registration that another block of the daemon runs
// stay as that block writes them. The restored record raises
// doctor-plugin-stopped again, and the held config is what `ze request plugin
// restart` starts. It is a no-op when a live process holds the slot of that
// plugin. held MUST be non-nil and MUST come from ProcessManager.HeldDownOf,
// which answers no state for an empty name: anything else is a Ze defect. Safe
// for concurrent use.
func (pm *ProcessManager) RestoreStopped(held *HeldDown) {
	if held == nil {
		panic("BUG: ProcessManager.RestoreStopped: nil held-down state")
	}
	name := held.config.Name
	if name == "" {
		panic("BUG: ProcessManager.RestoreStopped: " + ErrEmptyPluginName.Error())
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if pm.processes[name] != nil {
		return
	}
	index := pm.configIndexLocked(name)
	if index < 0 {
		pm.configs = append(pm.configs, held.config)
	} else {
		pm.configs[index] = held.config
	}
	pm.enableLocked(name)
	if held.disabled {
		pm.disabled[name] = true
	}
	if len(held.respawnTimes) > 0 {
		pm.respawnTimes[name] = slices.Clone(held.respawnTimes)
	}
	if held.totalRespawns > 0 {
		pm.totalRespawns[name] = held.totalRespawns
	}
	if pm.pmetrics != nil {
		pm.statusMu.Lock()
		pm.pmetrics.restoreSeries(name, held.series)
		pm.statusMu.Unlock()
	}
	pm.recordStoppedLocked(name, held.stop)
	// Last, because the record marks what it finds.
	if objects := metricObjectsOf(&held.config); !pm.runsElsewhereLocked(objects) {
		held.objects.PutBack()
	}
}

// recordStoppedLocked is RecordStop for a caller that holds pm.mu.
func (pm *ProcessManager) recordStoppedLocked(name string, stop PluginStop) {
	if stop.Cause == StopUnspecified {
		panic("BUG: ProcessManager.RecordStop: no stop cause for plugin " + name)
	}
	if stop.Time.IsZero() {
		stop.Time = time.Now()
	}
	pm.stopped[name] = stop
	// A process that failed while it started can have set its states before that.
	pm.metricObjectsLocked(name).markUnreadable()
	msg, fix := pm.raiseStoppedWarningLocked(name, &stop)
	logger().Warn("configured plugin is not running; start it again with the fix command",
		"plugin", name, "cause", stop.Cause.String(), "detail", stop.Detail,
		"message", msg, "cleanup-owed", stop.CleanupOwed,
		"code", diagnostic.CodeDoctorPluginStopped, "fix", fix)
}

// raiseStoppedWarningLocked publishes or refreshes doctor-plugin-stopped on
// the report bus from the shared StoppedMessage/StoppedFix declaration. Caller
// MUST hold pm.mu.
func (pm *ProcessManager) raiseStoppedWarningLocked(name string, stop *PluginStop) (string, string) {
	msg := StoppedMessage(name, stop)
	fix := StoppedFix(name, stop)
	// The message carries the stop's detail, an error's text of any length, so
	// it is fitted: the bus refuses a longer message, and the warning, the
	// `plugins` health row and `show warnings` would then miss this plugin. The
	// subject and the fix carry only the plugin name, which is within the bus
	// bounds: a configured name is at most 64 characters (ipc.PluginNameForm).
	report.RaiseWarningFix(reportSourcePlugin, diagnostic.CodeDoctorPluginStopped, name,
		report.FitMessage(msg), fix)
	return msg, fix
}

// SetCleanupOwed marks an existing stop record of plugin name as owing runtime
// cleanup and refreshes its doctor-plugin-stopped report-bus warning so ze
// show warnings and ze show doctor say the same thing. No-op when the plugin
// has no stop record or already carries CleanupOwed. It refuses an empty name
// with ErrEmptyPluginName. Safe for concurrent use.
func (pm *ProcessManager) SetCleanupOwed(name string) error {
	return pm.changeCleanupOwed(name, true)
}

// ClearCleanupOwed clears CleanupOwed on an existing stop record of plugin
// name and refreshes its doctor-plugin-stopped report-bus warning, keeping the
// warning active while the plugin remains down. No-op when the plugin has no
// stop record or CleanupOwed is already false. It refuses an empty name with
// ErrEmptyPluginName. Safe for concurrent use.
func (pm *ProcessManager) ClearCleanupOwed(name string) error {
	return pm.changeCleanupOwed(name, false)
}

func (pm *ProcessManager) changeCleanupOwed(name string, owed bool) error {
	if name == "" {
		return ErrEmptyPluginName
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	stop, ok := pm.stopped[name]
	// refuse-by-default: guards SetCleanupOwed and ClearCleanupOwed -- a plugin that is not recorded down has no record to mark, which is no failure
	if !ok {
		return nil
	}
	if stop.CleanupOwed == owed {
		return nil
	}
	stop.CleanupOwed = owed
	pm.stopped[name] = stop
	pm.raiseStoppedWarningLocked(name, &stop)
	return nil
}

// StoppedMessage is the sentence that names a down plugin and why, shared by
// the report-bus warning, daemon WARN log, and doctor row so every surface
// says the same thing. While stop.CleanupOwed is true, it also explains that
// ze refuses to start the plugin until its stopped predecessor finishes
// cleanup and names DaemonRestartLastResort as the last resort.
func StoppedMessage(name string, stop *PluginStop) string {
	var tb textbuf.Buffer
	tb.Str("configured plugin ").Str(name).Str(" is not running: ").Str(stop.Cause.String())
	if stop.Policy != "" {
		tb.Str(" (failure policy ").Str(stop.Policy).Byte(')')
	}
	switch stop.ExitStatus.kind {
	case exitNone:
		// No process ended, so there is no exit to name.
	case exitRecorded:
		tb.Str("; its process ended with ").Str(stop.ExitStatus.status)
	case exitUnrecorded:
		tb.Str("; its connection closed, and its process had not ended ").
			Str(exitStatusWaitMax.String()).Str(" later")
	}
	if stop.Detail != "" {
		tb.Str("; ").Str(stop.Detail)
	}
	if !stop.Time.IsZero() {
		tb.Str("; down since ").Str(stop.Time.UTC().Format(stoppedTimeLayout))
	}
	if stop.CleanupOwed {
		tb.Str("; the cleanup of its stopped process had not finished within the restart's bound " +
			"(it may be waiting for a call that process made into ze, or still be running), " +
			"and ze refuses to start the plugin until it has, because that cleanup " +
			"would remove what a new process registered under the name; " +
			"run the restart again once this row no longer says so; ").Str(DaemonRestartLastResort())
	}
	return tb.String()
}

// StopOf answers the stop record of plugin name, false when the plugin is not
// recorded down or name is empty. Safe for concurrent use.
func (pm *ProcessManager) StopOf(name string) (PluginStop, bool) {
	if name == "" {
		return PluginStop{}, false
	}
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	stop, down := pm.stopped[name]
	return stop, down
}

// StoppedNames answers the name of every configured plugin currently holding a
// stop record, sorted. Safe for concurrent use.
func (pm *ProcessManager) StoppedNames() []string {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	names := make([]string, 0, len(pm.stopped))
	for name := range pm.stopped {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// ClearStop removes the stop record of plugin name and its bus warning,
// whatever process holds its slot. A generation that reaches running clears
// through ClearStoppedForRunning instead, which judges that generation. It
// refuses an empty name with ErrEmptyPluginName. Safe for concurrent use.
func (pm *ProcessManager) ClearStop(name string) error {
	if name == "" {
		return ErrEmptyPluginName
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	pm.clearStoppedLocked(name)
	return nil
}

// ClearStoppedForRunning removes the stop record and the bus warning of
// proc's plugin because proc, a generation of it, reached running. It keeps
// the record when proc no longer holds the manager's slot for its name, or
// when the respawn limit disabled the plugin: the record is then a newer
// one, which this generation's start did not answer.
//
// The two checks and the removal run under one hold of pm.mu. Restart
// disables the plugin and records StopRespawnLimit under that lock while the
// generation it refused to replace still holds the slot, so a check made
// under an earlier hold can pass just before the refusal and erase the
// record the refusal wrote. Safe for concurrent use.
func (pm *ProcessManager) ClearStoppedForRunning(proc *Process) {
	name := proc.Name()
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if pm.processes[name] != proc {
		return
	}
	if pm.disabled[name] {
		return
	}
	pm.clearStoppedLocked(name)
}

// clearStoppedLocked is ClearStop for a caller that holds pm.mu.
func (pm *ProcessManager) clearStoppedLocked(name string) {
	delete(pm.stopped, name)
	report.ClearWarning(reportSourcePlugin, diagnostic.CodeDoctorPluginStopped, name)
}

// exitRecord holds how a process ended. The zero value is ready to use. The
// first status recorded stands, because the exit that ended the process is
// the cause, and a later path (a reap after a panic) only repeats it. Safe
// for concurrent use.
type exitRecord struct {
	mu     sync.Mutex
	status string
	done   chan struct{}
}

// channelLocked answers the channel closed once a status is recorded. MUST be
// called with r.mu held.
func (r *exitRecord) channelLocked() chan struct{} {
	if r.done == nil {
		r.done = make(chan struct{})
	}
	return r.done
}

// record stores status unless one is already stored.
func (r *exitRecord) record(status string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.status != "" {
		return
	}
	r.status = status
	close(r.channelLocked())
}

// wait answers the recorded status once there is one, or false when ctx ends
// first.
func (r *exitRecord) wait(ctx context.Context) (string, bool) {
	r.mu.Lock()
	done := r.channelLocked()
	r.mu.Unlock()
	select {
	case <-done:
	case <-ctx.Done():
		return "", false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status, true
}

// exitStatusWaitMax bounds how long ExitStatus waits for an exit to be
// recorded. A plugin's connection can close before its process is reaped, and
// a plugin that closed its connection and kept running is never reaped by
// this wait.
const exitStatusWaitMax = 2 * time.Second

// exitKind is which of the three states a ProcessExit holds.
type exitKind uint8

const (
	// exitNone: no process ended, so no exit applies. The zero value.
	exitNone exitKind = iota
	// exitRecorded: the process ended, and its status says how.
	exitRecorded
	// exitUnrecorded: no exit was recorded within exitStatusWaitMax of the
	// plugin's connection closing, so the process may still run.
	exitUnrecorded
)

// ProcessExit is how a plugin's process ended: no process exit (the zero
// value, for a stop where no process ran), a recorded exit status
// (ExitedWith), or no exit recorded within exitStatusWaitMax (ExitStatus,
// when its wait gives up). They are distinct values so that each message
// says what is true: a process with no recorded exit is never said to have
// ended with something. It is a value type.
type ProcessExit struct {
	kind   exitKind
	status string
}

// ExitedWith is the exit of a process that ended as status says ("exit code
// 3", "signal: killed"). status MUST NOT be empty: only ze code builds one,
// and an empty status would read as a clean exit.
func ExitedWith(status string) ProcessExit {
	if status == "" {
		panic("BUG: process.ExitedWith: empty exit status")
	}
	return ProcessExit{kind: exitRecorded, status: status}
}

// String says how the process ended, for a log line or an event detail.
func (e ProcessExit) String() string {
	switch e.kind {
	case exitNone:
		return "no process exit"
	case exitRecorded:
		return e.status
	case exitUnrecorded:
		var tb textbuf.Buffer
		tb.Str("no exit recorded within ").Str(exitStatusWaitMax.String()).Str(" of its connection closing")
		return tb.String()
	}
	return "unknown process exit"
}

// ExitStatus answers how this plugin's process ended: "exit code N" or
// "panic" for an internal plugin, the reaped process state ("exit status 1",
// "signal: killed") for a forked one. When no exit is recorded within
// exitStatusWaitMax it answers that no exit was recorded, a value of its own,
// rather than a status that reads as an exit. Safe for concurrent use.
func (p *Process) ExitStatus() ProcessExit {
	ctx, cancel := context.WithTimeout(context.Background(), exitStatusWaitMax)
	defer cancel()
	if status, ok := p.exit.wait(ctx); ok {
		return ExitedWith(status)
	}
	return ProcessExit{kind: exitUnrecorded}
}
