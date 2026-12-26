// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- what a drop rule the firewall did not take leaves behind
// Related: responder.go -- the attack events, the cap and the hand-over between responders
// Related: doctor_drop.go -- the finding for a change that waits or was refused

package local

import (
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/ddosevent"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// applyTables changes the drop rule in one step (firewall.ApplyTables). It is a
// variable so a test can answer for the firewall, as registerTables is.
// reconcileAll and firewallBackend are the two other questions publishDrop asks it.
var (
	applyTables     = firewall.ApplyTables
	reconcileAll    = firewall.Reconcile
	firewallBackend = firewall.GetBackend
)

// dropRetryInterval is how long the worker waits before it tries a waiting change
// again. One reconcile can take firewall.MaxBackendDeadline, and it holds back every
// other firewall owner meanwhile, so it MUST NOT run on each tick.
const dropRetryInterval = 10 * time.Second

// dropQueuedNotConnectedError is errDropQueued when the change waits because
// VPP is not connected.
type dropQueuedNotConnectedError struct{}

func (dropQueuedNotConnectedError) Error() string {
	return "VPP is not connected, and this change waits until VPP connects"
}

func (dropQueuedNotConnectedError) Unwrap() error { return errDropQueued }

var (
	// errDropQueued says that a filter restore owns the firewall, so the change has not
	// reached the dataplane yet.
	errDropQueued = errors.New("a filter restore is in progress, and this change waits for its end")
	// errDropQueuedNotConnected wraps errDropQueued when VPP is not connected.
	errDropQueuedNotConnected error = dropQueuedNotConnectedError{}
)

func queuedDropError(reason firewall.QueuedReason) error {
	switch reason {
	case firewall.QueuedNotConnected:
		return errDropQueuedNotConnected
	case firewall.QueuedRestore, firewall.QueuedNone:
		return errDropQueued
	}
	return errDropQueued
}

// waitingChange is the change of the drop rule that the kernel has not confirmed.
type waitingChange uint8

const (
	waitingNone    waitingChange = iota // The kernel confirmed the last change, or there was none.
	waitingInstall                      // A drop is wanted, and the kernel did not confirm it.
	waitingRemoval                      // No drop is wanted, and one can still be in the kernel.
)

// String is the word `show ddos local` answers under "waiting".
func (w waitingChange) String() string {
	switch w {
	case waitingInstall:
		return "install"
	case waitingRemoval:
		return "removal"
	case waitingNone:
		return "none"
	}
	return "unknown"
}

// dropAnswer is what the firewall did with a change of the drop rule.
type dropAnswer uint8

const (
	dropApplied     dropAnswer = iota // The kernel holds the change.
	dropUnconfirmed                   // The firewall keeps the change, and the kernel did not confirm it.
	dropRefused                       // The kernel holds the rule from before the change.
	dropLost                          // Nobody knows what the kernel holds. The firewall keeps the rule from before the change.
)

// publishDrop makes tables the desired set of this plugin. Nil withdraws, and is
// answered dropApplied or dropUnconfirmed only: the registry holds none then, whatever
// the kernel did. A withdrawal of a drop goes through withdrawDrop.
func publishDrop(tables []firewall.Table) (dropAnswer, error) {
	loaded := firewallBackend() != nil
	result, err := applyTables(tableName, tables)
	if err == nil {
		if result == firewall.ReconcileQueued {
			return dropUnconfirmed, queuedDropError(firewall.LastQueuedReason())
		}
		return dropApplied, nil
	}
	if errors.Is(err, sdk.ErrRunningConfigLost) {
		// ApplyTables requires this reconcile: the kernel holds neither set for certain.
		repair, repairErr := reconcileAll()
		if repair == firewall.ReconcileQueued {
			repairErr = queuedDropError(firewall.LastQueuedReason())
		}
		if repairErr != nil {
			err = fmt.Errorf("%w, then %w", err, repairErr)
			if tables == nil {
				return dropUnconfirmed, err
			}
			return dropLost, err
		}
		if tables == nil {
			return dropApplied, nil // The registry held no drop when it was applied.
		}
		return dropRefused, err
	}
	if tables == nil {
		return dropUnconfirmed, err
	}
	if errors.Is(err, firewall.ErrKernelTimeout) {
		return dropUnconfirmed, err
	}
	if errors.Is(err, firewall.ErrApplyUnconfirmed) {
		return dropUnconfirmed, err
	}
	// No backend is loaded, or the default one did not load. Nothing refused the new
	// tables then, and ApplyTables keeps them for the next reconcile. The error does not
	// say so, and another owner can load a backend before this line: hence the look
	// before the call too. When that owner's backend did refuse, the retry says it.
	if !loaded {
		return dropUnconfirmed, err
	}
	if firewallBackend() == nil {
		return dropUnconfirmed, err
	}
	return dropRefused, err
}

// withdrawDrop takes the drop out of the registry and out of the kernel. It answers
// dropApplied only when a backend that knows the table removed it.
//
// The backend that took the drop knows the table (heldBy). With no backend loaded, a
// withdrawal answers success and reaches no kernel, and a backend loaded later never
// deletes a ze_ table that it did not apply. The claim of clearStaleDropRule makes it
// know the table. Caller holds r.mu.
func (r *responder) withdrawDrop() (dropAnswer, error) {
	if r.heldBy != nil && firewallBackend() == r.heldBy {
		answer, err := publishDrop(nil)
		if answer != dropApplied {
			return answer, err
		}
		if firewallBackend() == r.heldBy {
			return dropApplied, nil
		}
	}
	if err := clearStaleDropRule(); err != nil {
		return dropUnconfirmed, err
	}
	return dropApplied, nil
}

// owns reports whether a drop of this responder is in the kernel, or can be, or is
// still being tried. Caller holds r.mu.
func (r *responder) owns() bool {
	return r.active || r.waiting != waitingNone
}

// drop answers the drop this responder works on: the one it waits for, or else the
// one the kernel confirmed last. Caller holds r.mu.
func (r *responder) drop() (ddosevent.VectorTuple, firewall.ChainHook) {
	if r.waiting != waitingNone {
		return r.waitTarget, r.waitHook
	}
	return r.target, r.hook
}

// wait records a change that the kernel did not confirm. The worker tries it again
// after dropRetryInterval. active, target and hook keep describing the rule the
// kernel confirmed last. A removal ends the mitigation, so it ends the fallback to that
// rule and the clock of the cap. Caller holds r.mu.
func (r *responder) wait(change waitingChange, target ddosevent.VectorTuple, hook firewall.ChainHook) {
	if change == waitingRemoval {
		r.fallback = false
		r.installedAt = time.Time{}
	}
	r.waiting, r.waitTarget, r.waitHook = change, target, hook
	r.retryAt = r.clock().Add(dropRetryInterval)
}

// startClock starts the clock of the cap, unless it runs. It MUST be called when the
// kernel holds the wanted rule, or can hold it. Caller holds r.mu.
func (r *responder) startClock() {
	if r.installedAt.IsZero() {
		r.installedAt = r.clock()
	}
}

// changesTheDrop reports whether a drop for target on hook changes the one this
// responder works on, instead of beginning another mitigation. Caller holds r.mu.
func (r *responder) changesTheDrop(target ddosevent.VectorTuple, hook firewall.ChainHook) bool {
	previous, previousHook := r.drop()
	return previous.DstPrefix == target.DstPrefix && previousHook == hook
}

// fail records why the last change did not reach the kernel, for `show ddos local`
// and the doctor, and republishes the snapshot. setStatus clears it. Caller holds r.mu.
func (r *responder) fail(err error) {
	if r.failure == nil {
		r.failedAt = r.clock()
	}
	r.failure = err
	r.publish()
}

// installDrop puts the drop for target on hook in place of the drop before it, and
// records what the kernel holds then. Caller holds r.mu.
//
// It never applies a second time after a timeout: that would wait out one more
// deadline before it fails the same way, with r.mu held and every later event of the
// attack waiting. The worker tries again instead.
func (r *responder) installDrop(target ddosevent.VectorTuple, hook firewall.ChainHook, phase string) {
	if !r.changesTheDrop(target, hook) {
		// Another victim or another hook: a refusal MUST NOT leave this attack with the
		// drop of the one before, and the cap counts from its own rule.
		r.fallback = false
		r.installedAt = time.Time{}
	}
	backend := firewallBackend() // Before the change: one loaded meanwhile then counts as another.
	answer, err := publishDrop([]firewall.Table{MitigationTable(target, hook)})
	switch answer {
	case dropApplied:
		r.heldBy = backend
		r.setStatus(true, target, hook)
		logger().Info("ddos-local: drop rule installed",
			"target", target.DstPrefix, "hook", hookChainName(hook), "phase", phase)
	case dropUnconfirmed:
		// The firewall registry holds this rule and any later reconcile can install it,
		// so this responder has to own it: nothing else would withdraw it. The kernel can
		// hold it already, so the cap counts from here.
		r.held = true
		r.startClock()
		r.wait(waitingInstall, target, hook)
		r.fail(err)
		logger().Error("ddos-local: the kernel did not confirm the drop rule, and Ze tries again",
			"error", err, "code", codeDoctorDDoSLocalDropNotApplied, "target", target.DstPrefix, "phase", phase)
	case dropRefused:
		r.dropWasRefused(target, hook, phase, err)
	case dropLost:
		r.dropWasLost(target, hook, phase, err)
	}
}

// dropWasRefused keeps the previous drop, when the refused one changes it and it is
// still wanted. Otherwise it removes the previous one and has the worker try the refused
// one again: the detector reports an attack once, so no later event would.
// Caller holds r.mu.
func (r *responder) dropWasRefused(target ddosevent.VectorTuple, hook firewall.ChainHook, phase string, err error) {
	if !r.fallback {
		if removeErr := r.removePrevious(); removeErr != nil {
			err = fmt.Errorf("%w, and the rule before it can still be in the kernel: %w", err, removeErr)
		}
		r.wait(waitingInstall, target, hook)
		r.fail(err)
		logger().Error("ddos-local: failed to apply drop rule, and Ze tries again",
			"error", err, "code", codeDoctorDDoSLocalDropNotApplied, "target", target.DstPrefix, "phase", phase)
		return
	}
	if r.waiting == waitingInstall {
		// The kernel can hold another rule than the previous one, or none, and so can
		// the registry. Go back to the previous one, and have the worker apply it.
		if registerErr := registerTables(tableName, []firewall.Table{MitigationTable(r.target, r.hook)}); registerErr != nil {
			err = fmt.Errorf("%w: %w", registerErr, err)
		}
		r.wait(waitingInstall, r.target, r.hook)
	}
	r.fail(err)
	logger().Error("ddos-local: the firewall refused the new drop rule, Ze keeps the previous one",
		"error", err, "code", codeDoctorDDoSLocalDropNotApplied,
		"target", target.DstPrefix, "previous-target", r.target.DstPrefix, "phase", phase)
}

// removePrevious takes every rule of this plugin out after the firewall refused one that
// has nothing to fall back to. ApplyTables keeps the previous set, and that is a drop
// nobody wants any more or one the kernel never confirmed. An error says that the kernel
// can still hold it. Caller holds r.mu.
func (r *responder) removePrevious() error {
	if !r.held {
		// The kernel holds none, so there is nothing to apply. A refused rule MUST NOT
		// stay registered all the same: every later firewall commit would fail on it.
		_ = registerTables(tableName, nil) // a withdraw registers no name, so it cannot be refused
		return nil
	}
	if answer, err := r.withdrawDrop(); answer != dropApplied {
		return err
	}
	if r.active {
		logger().Info("ddos-local: previous drop rule removed", "target", r.target.DstPrefix)
	}
	r.active, r.held = false, false
	r.installedAt = time.Time{} // The refused rule never went in, so its cap does not count yet.
	return nil
}

// dropWasLost records that no drop is confirmed any more. The registry keeps the
// previous one while that is the fallback, and the worker tries the new one again.
// Caller holds r.mu.
func (r *responder) dropWasLost(target ddosevent.VectorTuple, hook firewall.ChainHook, phase string, err error) {
	if !r.fallback {
		_ = registerTables(tableName, nil) // a withdraw registers no name, so it cannot be refused
	}
	r.held = true
	r.startClock()
	r.wait(waitingInstall, target, hook)
	r.active = false
	r.fail(err)
	logger().Error("ddos-local: the kernel lost its firewall rules and did not confirm them again, Ze tries the drop rule again",
		"error", err, "code", codeDoctorDDoSLocalDropNotApplied, "phase", phase)
}

// removeMitigation withdraws the drop rule and reports what the kernel did.
// Caller holds r.mu.
//
// The outcomes are separate log lines and never two of them. After a failure the
// registry holds no drop, so the next reconcile of any firewall owner removes the
// rule, and the responder keeps owning it until one is confirmed: the worker tries
// again. The engine's exit path has no worker left, so there the error line is what
// the operator gets (ai/rules/evidence.md).
func (r *responder) removeMitigation() {
	target, hook := r.drop()
	answer, err := r.withdrawDrop()
	switch answer {
	case dropApplied:
		r.setStatus(false, target, hook)
		logger().Info("ddos-local: drop rule removed", "target", target.DstPrefix)
	case dropUnconfirmed, dropRefused, dropLost:
		r.wait(waitingRemoval, target, hook)
		r.fail(err)
		logger().Error("ddos-local: failed to remove drop rule, it can still be in the kernel",
			"error", err, "code", codeDoctorDDoSLocalDropNotApplied, "target", target.DstPrefix)
	}
}

// retryWaiting tries a waiting change again once it is due. Caller holds r.mu.
func (r *responder) retryWaiting() {
	if r.waiting == waitingNone {
		return
	}
	if r.clock().Before(r.retryAt) {
		return
	}
	if r.waiting == waitingRemoval {
		r.removeMitigation()
		return
	}
	r.installDrop(r.waitTarget, r.waitHook, "retry")
}
