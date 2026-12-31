// Design: docs/architecture/anomaly/anomaly-2-shape.md -- what a change the firewall did not take leaves behind
// Related: responder.go -- the incident events, the cap, the TTL and the kill switch
// Related: doctor_rules.go -- the finding for a change that is not settled or was refused

package shape

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// applyTables changes the rules in one step (firewall.ApplyTables). It is a
// variable so a test can answer for the firewall, as registerTables and applyAll are.
var applyTables = firewall.ApplyTables

// retryInterval is the wait before a change the kernel did not confirm is tried
// again. One reconcile can take firewall.MaxBackendDeadline, and it holds back every
// other firewall owner meanwhile, so retries MUST NOT follow each other at once.
const retryInterval = 10 * time.Second

// changeQueuedNotConnectedError is errChangeQueued when the change waits because
// VPP is not connected.
type changeQueuedNotConnectedError struct{}

func (changeQueuedNotConnectedError) Error() string {
	return "VPP is not connected, and this change waits until VPP connects"
}

func (changeQueuedNotConnectedError) Unwrap() error { return errChangeQueued }

var (
	// errChangeQueued says that a filter restore owns the firewall, so the change has
	// not reached the dataplane yet.
	errChangeQueued = errors.New("a filter restore is in progress, and this change waits for its end")
	// errChangeQueuedNotConnected wraps errChangeQueued when VPP is not connected.
	errChangeQueuedNotConnected error = changeQueuedNotConnectedError{}
)

func queuedChangeError(reason firewall.QueuedReason) error {
	switch reason {
	case firewall.QueuedNotConnected:
		return errChangeQueuedNotConnected
	case firewall.QueuedRestore, firewall.QueuedNone:
		return errChangeQueued
	}
	return errChangeQueued
}

// ruleState is what the kernel said last about the rule of one source.
type ruleState uint8

const (
	ruleNew         ruleState = iota // Never sent.
	ruleUnconfirmed                  // Sent, and the kernel did not confirm it.
	ruleHeld                         // The kernel confirmed it.
)

// settle makes the rules of every record that is not leaving the desired set of this
// plugin, and changes the records only from the answer. added is the record this
// change brings in, or nil. When it is refused, settle marks it leaving.
//
// The registry then holds the rules of exactly the records that are not leaving,
// except while a filter restore decides them. So a failed removal is completed by the
// next reconcile of any firewall owner too. Caller holds mu.
func (r *responder) settle(added *armedRecord) {
	tables := buildTables(r.stayingSources(), r.cfg)
	result, err := applyTables(owner, tables)
	if err == nil && result == firewall.ReconcileQueued {
		err = queuedChangeError(firewall.LastQueuedReason())
	}
	switch {
	case err == nil:
		r.confirm()
	case errors.Is(err, sdk.ErrRunningConfigLost):
		r.repair(added, err)
	case tables == nil, waits(err): // A withdrawal is never refused: nothing stays registered.
		r.keepWaiting(err)
	default:
		r.refuse(added)
		r.fail(err)
		logger().Error("anomaly-shape: the firewall refused a change of the source rules, the rules it held stay, and Ze tries again",
			"error", err, "code", codeDoctorAnomalyShapeRulesNotApplied, "refused", r.refusedNames())
	}
	r.scheduleRetry()
	r.gauge()
}

// waits reports whether err leaves the new tables registered and not confirmed.
func waits(err error) bool {
	return errors.Is(err, errChangeQueued) ||
		errors.Is(err, firewall.ErrKernelTimeout) ||
		errors.Is(err, firewall.ErrApplyUnconfirmed)
}

func (r *responder) stayingSources() []netip.Prefix {
	sources := make([]netip.Prefix, 0, len(r.armed))
	for entity, rec := range r.armed {
		if !rec.leaving {
			sources = append(sources, entity)
		}
	}
	return sources
}

// confirm records that the kernel holds the rules that stay, and no other. Caller
// holds mu.
func (r *responder) confirm() {
	for entity, rec := range r.armed {
		if rec.leaving {
			delete(r.armed, entity)
			if rec.reverted && r.m != nil {
				r.m.reverted.Inc()
			}
			logger().Info("anomaly-shape: source rule removed", "entity", entity)
			continue
		}
		rec.reverted = false
		if rec.rule != ruleHeld {
			rec.rule = ruleHeld
			logger().Info("anomaly-shape: armed source", "entity", entity, fieldAction, r.cfg.Action)
		}
	}
	if len(r.refused) == 0 {
		r.failure = nil
	}
}

// keepWaiting records that the kernel can hold the rules from before the change or
// the new ones. Caller holds mu.
func (r *responder) keepWaiting(err error) {
	for _, rec := range r.armed {
		if !rec.leaving && rec.rule == ruleNew {
			rec.rule = ruleUnconfirmed
		}
	}
	r.fail(err)
	logger().Error("anomaly-shape: the kernel did not confirm a change of the source rules, and Ze tries again",
		"error", err, "code", codeDoctorAnomalyShapeRulesNotApplied)
}

// refuse takes back the rules that a refusal can be about: added, or without one those
// the kernel never confirmed. The kernel can hold an unconfirmed rule, so its removal
// is owed. A refused rule MUST NOT stay registered: every later firewall commit would
// fail on it. Its source goes to the end of refused, and retryRefused tries it again.
// Caller holds mu.
func (r *responder) refuse(added *armedRecord) {
	for entity, rec := range r.armed {
		if rec.leaving {
			continue
		}
		if added != nil && rec != added {
			continue
		}
		if added == nil && rec.rule != ruleUnconfirmed {
			continue
		}
		r.refused = append(r.refused, refusedSource{entity: entity, seen: rec.seen})
		r.leave(rec)
		if rec.rule == ruleNew {
			delete(r.armed, entity)
		}
	}
	// The table names are this plugin's own, so the registry does not refuse them.
	_ = registerTables(owner, buildTables(r.stayingSources(), r.cfg))
}

// repair answers sdk.ErrRunningConfigLost: the kernel holds the rules of no owner for
// certain, and ApplyTables requires an ApplyAll. That call does not say whether the
// rules reached the kernel, so no rule counts as held until the retry confirms it.
// Caller holds mu.
func (r *responder) repair(added *armedRecord, err error) {
	r.refuse(added)
	for _, rec := range r.armed {
		rec.rule = ruleUnconfirmed
	}
	if repairErr := applyAll(); repairErr != nil {
		err = fmt.Errorf("%w, then %w", err, repairErr)
	}
	r.fail(err)
	logger().Error("anomaly-shape: the kernel lost its firewall rules, and Ze applies the source rules again",
		"error", err, "code", codeDoctorAnomalyShapeRulesNotApplied, "refused", r.refusedNames())
}

// fail records why the last change did not reach the kernel, for `show anomaly shape`
// and the doctor. confirm clears it. Caller holds mu.
func (r *responder) fail(err error) {
	if r.failure == nil {
		r.failedAt = r.now()
	}
	r.failure = err
}

// leave ends the TTL of a rule that is not wanted any more. The next settle asks the
// kernel to remove it. Caller holds mu.
func (r *responder) leave(rec *armedRecord) {
	if rec.timer != nil {
		rec.timer.Stop()
	}
	rec.leaving = true
}

// settled reports whether the rule is in the kernel, and is meant to stay there.
func (rec *armedRecord) settled() bool {
	return !rec.leaving && rec.rule == ruleHeld
}

// recordsSettled reports whether every record is settled. Caller holds mu.
func (r *responder) recordsSettled() bool {
	for _, rec := range r.armed {
		if !rec.settled() {
			return false
		}
	}
	return true
}

// scheduleRetry keeps one retry timer while a record is not settled, a source is
// refused, or the withdrawal of a responder with no record failed. That one leaves only
// failure behind. Caller holds mu.
func (r *responder) scheduleRetry() {
	if r.recordsSettled() {
		if len(r.refused) == 0 && r.failure == nil {
			r.cancelRetry()
			return
		}
		if r.retry != nil {
			return // The changes of other sources MUST NOT put off the retry of a refused one.
		}
	}
	r.cancelRetry()
	r.gen++
	gen := r.gen
	r.retryGen = gen
	r.retry = r.afterFunc(retryInterval, func() { r.retryFire(gen) })
}

func (r *responder) cancelRetry() {
	if r.retry != nil {
		r.retry.Stop()
	}
	r.retry, r.retryGen = nil, 0
}

// retryFire tries the unsettled change again, or the refused sources once every record
// is settled: a refusal is then about one source. The generation makes a timer that
// fired while another change held mu a no-op. A retired responder still retries its
// removals, until release.
func (r *responder) retryFire(gen int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.retryGen != gen {
		return
	}
	r.cancelRetry()
	if len(r.refused) > 0 && r.recordsSettled() {
		r.retryRefused()
		return
	}
	r.settle(nil)
}

// refusedSource is a source whose rule the firewall refused. It has no rule and takes no
// place under the blast-radius cap. seen is the last signal about its incident.
type refusedSource struct {
	entity netip.Prefix
	seen   time.Time
}

// retryRefused tries the refused sources one by one, and stops at the first that the
// kernel does not take. That one goes to the end, so it holds no other back. A source
// with no signal for the TTL is given up, as its rule would be: the detector drops a
// silent source without a clear. Caller holds mu, and every record MUST be settled.
func (r *responder) retryRefused() {
	r.refused = slices.DeleteFunc(r.refused, func(s refusedSource) bool {
		return r.now().Sub(s.seen) >= r.ttl()
	})
	for len(r.refused) > 0 && len(r.armed) < r.cfg.BlastRadiusCap {
		next := r.refused[0]
		r.refused = slices.Delete(r.refused, 0, 1)
		if !r.arm(next.entity, &armedRecord{seen: next.seen}) {
			break
		}
	}
	r.refusedChanged()
}

// forgetRefused takes entity out of the refused sources, and reports whether it was one.
// Caller holds mu, and MUST call settle or refusedChanged after.
func (r *responder) forgetRefused(entity netip.Prefix) bool {
	before := len(r.refused)
	r.refused = slices.DeleteFunc(r.refused, func(s refusedSource) bool { return s.entity == entity })
	return len(r.refused) < before
}

// refusedChanged ends the retry and the finding when nothing needs them any more. Caller
// holds mu.
func (r *responder) refusedChanged() {
	if len(r.refused) == 0 && r.recordsSettled() {
		r.failure = nil
	}
	r.scheduleRetry()
	r.gauge()
}

// refusedNames returns the refused sources, sorted, for show, the doctor and the log.
// Caller holds mu.
func (r *responder) refusedNames() []string {
	names := make([]string, 0, len(r.refused))
	for _, source := range r.refused {
		names = append(names, source.entity.String())
	}
	slices.Sort(names)
	return names
}

// owedRules is what a stopped responder hands to the one that replaces it.
type owedRules struct {
	records  map[netip.Prefix]*armedRecord
	failure  error
	failedAt time.Time
}

// release ends the retries of a stopped responder and gives up its records. MUST be
// called after Stop, and before another responder changes the rules: both change the
// same tables. Caller must not hold mu.
func (r *responder) release() owedRules {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cancelRetry()
	owed := owedRules{records: r.armed, failure: r.failure, failedAt: r.failedAt}
	r.armed = make(map[netip.Prefix]*armedRecord)
	r.failure = nil
	r.gauge()
	return owed
}

// adopt takes over the removals that a stopped responder still owed. MUST be called
// on a responder that has no record of its own.
func (r *responder) adopt(owed owedRules) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(owed.records) == 0 {
		return
	}
	r.armed, r.failure, r.failedAt = owed.records, owed.failure, owed.failedAt
	r.scheduleRetry()
	r.gauge()
}

// settled reports whether the kernel confirmed the last change of every record.
func (r *responder) settled() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.retry == nil
}
