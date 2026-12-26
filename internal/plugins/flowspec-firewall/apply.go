// Design: docs/guide/flowspec-protected-router.md -- what the bridge enforces, and what it refuses
// Related: state.go -- ruleMap, which records the rules the firewall accepted
// Related: engine.go -- bridge and its lifecycle

package flowspecfirewall

import (
	"errors"
	"time"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/report"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// tableOwner is the name the bridge's table is registered under.
	tableOwner = "flowspec"

	reportSource = "flowspec-firewall"

	// retryInterval is the wait before a change the firewall did not take is
	// applied again.
	retryInterval = 30 * time.Second

	// refusalReportWindow bounds the refusals a peer can put on the report bus.
	refusalReportWindow = time.Minute
)

// queuedNotConnectedError is errQueued when the tables wait because VPP is not
// connected.
type queuedNotConnectedError struct{}

func (queuedNotConnectedError) Error() string {
	return "VPP is not connected"
}

func (queuedNotConnectedError) Unwrap() error { return errQueued }

var (
	// errQueued says that no table reached the dataplane yet, because a filter
	// restore owns the firewall writer.
	errQueued = errors.New("a filter restore is in progress")
	// errQueuedNotConnected wraps errQueued when VPP is not connected.
	errQueuedNotConnected error = queuedNotConnectedError{}
)

func queuedApplyError(reason firewall.QueuedReason) error {
	switch reason {
	case firewall.QueuedNotConnected:
		return errQueuedNotConnected
	case firewall.QueuedRestore, firewall.QueuedNone:
		return errQueued
	}
	return errQueued
}

// settle offers the confirmed rules and those of pending to the firewall. It
// refuses each rule of pending that the firewall refuses. An error means that the
// firewall does not hold the change yet, and that no rule is to blame.
//
// It searches a refused batch by halves, so k refused rules among n cost about
// 2*k*log2(n) applies and not n. Each call halves pending, so the recursion is at
// most log2(maxRulesDefault)+1 deep. A confirmed rule is never searched.
//
// MUST be called with selectedMu held.
func (b *bridge) settle(pending []string) error {
	err := b.offer(pending)
	if err == nil {
		b.rules.confirm(pending)
		return nil
	}
	if unanswered(err) {
		if !errors.Is(err, sdk.ErrRunningConfigLost) {
			return err
		}
		return errors.Join(err, b.applyConfirmed())
	}
	if len(pending) > 1 {
		half := len(pending) / 2
		if err := b.settle(pending[:half]); err != nil {
			return err
		}
		return b.settle(pending[half:])
	}
	// The refusal can be of another owner's table. The rule is to blame only when
	// the firewall takes the same tables without it.
	if confirmedErr := b.applyConfirmed(); confirmedErr != nil {
		return confirmedErr
	}
	for _, key := range pending {
		b.refuseRule(key, err)
	}
	return nil
}

// offer applies the confirmed rules and those of pending. After a refusal the
// registry holds the table from before.
func (b *bridge) offer(pending []string) error {
	result, err := firewall.ApplyTables(tableOwner, b.rules.buildTableWith(pending))
	if err != nil {
		return err
	}
	if result == firewall.ReconcileQueued {
		return queuedApplyError(firewall.LastQueuedReason())
	}
	return nil
}

// applyConfirmed registers the confirmed rules alone, and applies them. They stay
// registered after an error, so the next reconcile of any owner applies them.
func (b *bridge) applyConfirmed() error {
	if err := firewall.RegisterTables(tableOwner, b.rules.buildTableWith(nil)); err != nil {
		return err
	}
	result, err := firewall.Reconcile()
	if err != nil {
		return err
	}
	if result == firewall.ReconcileQueued {
		return queuedApplyError(firewall.LastQueuedReason())
	}
	return nil
}

// unanswered reports a change the firewall neither took nor refused.
func unanswered(err error) bool {
	return errors.Is(err, errQueued) ||
		errors.Is(err, firewall.ErrKernelTimeout) ||
		errors.Is(err, firewall.ErrApplyUnconfirmed) ||
		firewall.GetBackend() == nil
}

func (b *bridge) refuseRule(key string, cause error) {
	entry := b.rules.get(key)
	b.rules.remove(key)
	countRuleRefused(refusedReasonFirewall)
	nlri := key
	if entry.flow != nil {
		nlri = entry.flow.String()
	}
	const fix = "ze show doctor kernel-capabilities"
	b.log.Error("flowspec: the firewall refused a selected rule, so Ze does not enforce it",
		"code", codeRuleRefused, "route", key, "nlri", nlri, "fix", fix, "error", cause)
	report.RaiseErrorFixOnce(reportSource, codeRuleRefused, tableOwner,
		report.FitMessage("the firewall refused the rule of FlowSpec route "+nlri+", so Ze does not enforce it: "+cause.Error()),
		fix, refusalReportWindow)
}

// waitForFirewall reports a change the firewall does not hold yet, and starts the
// one retry timer of the bridge. MUST be called with selectedMu held.
func (b *bridge) waitForFirewall(cause error) {
	const fix = "ze show firewall ruleset"
	report.RaiseWarningFix(reportSource, codeRulesPending, tableOwner,
		report.FitMessage("the firewall does not hold the last FlowSpec change yet, and Ze applies it again every "+
			retryInterval.String()+": "+cause.Error()),
		fix)
	if b.retry != nil {
		return
	}
	b.log.Warn("flowspec: the firewall does not hold the last change yet, and Ze applies it again",
		"code", codeRulesPending, "every", retryInterval, "fix", fix, "error", cause)
	b.retry = time.AfterFunc(retryInterval, b.retryRules)
}

// stopWaiting ends the retry. MUST be called with selectedMu held.
func (b *bridge) stopWaiting() {
	report.ClearWarning(reportSource, codeRulesPending, tableOwner)
	if b.retry == nil {
		return
	}
	b.retry.Stop()
	b.retry = nil
}

// retryRules is the body of the retry timer.
func (b *bridge) retryRules() {
	b.selectedMu.Lock()
	defer b.selectedMu.Unlock()
	if b.stopped {
		return
	}
	b.applyRules()
	if b.retry != nil {
		b.retry.Reset(retryInterval)
	}
}

// withdrawTable removes the bridge's table. The registry holds none afterwards,
// whatever the answer. A queued withdrawal is not an error: the firewall applies
// it once the restore ends or VPP connects.
func withdrawTable() error {
	_, err := firewall.ApplyTables(tableOwner, nil)
	if !errors.Is(err, sdk.ErrRunningConfigLost) {
		return err
	}
	// The dataplane holds no set for certain, those of the other owners included.
	if repairErr := firewall.ApplyAll(); repairErr != nil {
		return errors.Join(err, repairErr)
	}
	return nil
}
