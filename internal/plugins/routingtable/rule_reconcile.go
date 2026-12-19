// Design: docs/architecture/policyroute/policy-routing.md -- standalone routing rule reconciler
// Related: rule_reconcile_linux.go -- Linux iprule.Mark encoding
// Related: rule_reconcile_other.go -- non-Linux iprule.Mark encoding

package routingtable

import (
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type ownedRoutingRule struct {
	rule routingRule
	mark iprule.Mark
}

// routingRuleReconciler owns the kernel ip rules installed by standalone
// `routing { rule ... }` entries. It diffs desired rules against owned rules, adds new
// rules before deleting removed ones (rolling back newly added rules on add
// failure), retains any failed deletions in pendingDeletes for retry on later
// reconciles and shutdown, and deletes only its own rules on shutdown.
//
// Safe for concurrent use.
type routingRuleReconciler struct {
	mu                sync.Mutex
	owned             []ownedRoutingRule
	pendingDeletes    []iprule.Mark
	lastDeleteFailure string
	addRule           func(iprule.Mark) error
	removeRule        func(iprule.Mark) error
}

func newRoutingRuleReconciler() *routingRuleReconciler {
	return &routingRuleReconciler{
		addRule:    defaultAddMarkRule,
		removeRule: defaultDeleteMarkRule,
	}
}

func defaultAddMarkRule(m iprule.Mark) error {
	return m.Add()
}

func defaultDeleteMarkRule(m iprule.Mark) error {
	return m.Delete()
}

// reconcile moves the kernel from the reconciler's owned rule set to desired.
// New or changed rules are added first; if any add fails, every rule newly
// added in this call is rolled back and the owned set stays unchanged. Removed,
// superseded, and previously failed-to-delete rules are deleted second; any
// mark whose deletion still fails stays in pendingDeletes and keeps the
// runtime doctor warning active until a later reconcile deletes it cleanly.
func (rec *routingRuleReconciler) reconcile(desired []routingRule) error {
	rec.mu.Lock()
	defer rec.mu.Unlock()

	next := make([]ownedRoutingRule, 0, len(desired))
	for _, r := range desired {
		next = append(next, ownedRoutingRule{
			rule: r,
			mark: toIPRuleMark(r),
		})
	}

	var toAdd []iprule.Mark
	for _, item := range next {
		if !hasOwnedMark(rec.owned, item.mark) {
			toAdd = append(toAdd, item.mark)
		}
	}

	var toDelete []iprule.Mark
	for _, m := range rec.pendingDeletes {
		if !hasOwnedMark(next, m) && !slices.Contains(toDelete, m) {
			toDelete = append(toDelete, m)
		}
	}
	for _, item := range rec.owned {
		if !hasOwnedMark(next, item.mark) && !slices.Contains(toDelete, item.mark) {
			toDelete = append(toDelete, item.mark)
		}
	}

	added := make([]iprule.Mark, 0, len(toAdd))
	for _, m := range toAdd {
		if err := rec.addRule(m); err != nil {
			for _, rolled := range slices.Backward(added) {
				if rerr := rec.removeRule(rolled); rerr != nil {
					if !slices.Contains(rec.pendingDeletes, rolled) {
						rec.pendingDeletes = append(rec.pendingDeletes, rolled)
					}
					rec.lastDeleteFailure = formatDeleteFailure("rollback", rolled, rerr)
					logger().Warn("routing-rule rollback delete failed",
						"code", codeRoutingRuleDeleteFailed,
						"priority", rolled.Priority,
						"table", rolled.Table,
						"error", rerr,
					)
				}
			}
			return err
		}
		added = append(added, m)
	}

	var stillPending []iprule.Mark
	var deleteErr string
	for _, m := range toDelete {
		if err := rec.removeRule(m); err != nil {
			stillPending = append(stillPending, m)
			deleteErr = formatDeleteFailure("reconcile", m, err)
			logger().Warn("routing-rule delete failed",
				"code", codeRoutingRuleDeleteFailed,
				"priority", m.Priority,
				"table", m.Table,
				"error", err,
			)
		}
	}
	rec.pendingDeletes = stillPending
	if len(stillPending) == 0 {
		rec.lastDeleteFailure = ""
	} else {
		rec.lastDeleteFailure = deleteErr
	}

	rec.owned = next
	if len(toAdd) > 0 || len(toDelete) > 0 {
		logger().Info("routing rules reconciled",
			"active", len(next),
			"added", len(toAdd),
			"removed", len(toDelete)-len(stillPending),
			"pending_deletes", len(stillPending),
		)
	}
	return nil
}

// shutdown deletes all rules owned by this reconciler plus any leaked rules in
// pendingDeletes, leaving kernel default rules (0, 32766, 32767), policyroute
// rules, and IPsec priority 30000 rules untouched. Any rule whose deletion fails
// stays recorded in pendingDeletes.
func (rec *routingRuleReconciler) shutdown() {
	rec.mu.Lock()
	owned := rec.owned
	pending := rec.pendingDeletes
	rec.owned = nil
	rec.pendingDeletes = nil
	rec.mu.Unlock()

	var stillPending []iprule.Mark
	var deleteErr string
	for _, item := range owned {
		if err := rec.removeRule(item.mark); err != nil {
			stillPending = append(stillPending, item.mark)
			deleteErr = formatDeleteFailure("shutdown", item.mark, err)
			logger().Warn("routing-rule shutdown delete failed",
				"code", codeRoutingRuleDeleteFailed,
				"name", item.rule.Name,
				"priority", item.mark.Priority,
				"table", item.mark.Table,
				"error", err,
			)
		}
	}
	for _, m := range pending {
		if hasOwnedMark(owned, m) {
			continue
		}
		if err := rec.removeRule(m); err != nil {
			stillPending = append(stillPending, m)
			deleteErr = formatDeleteFailure("shutdown", m, err)
			logger().Warn("routing-rule shutdown delete failed",
				"code", codeRoutingRuleDeleteFailed,
				"priority", m.Priority,
				"table", m.Table,
				"error", err,
			)
		}
	}

	rec.mu.Lock()
	for _, m := range stillPending {
		if !slices.Contains(rec.pendingDeletes, m) {
			rec.pendingDeletes = append(rec.pendingDeletes, m)
		}
	}
	if len(rec.pendingDeletes) == 0 {
		rec.lastDeleteFailure = ""
	} else if deleteErr != "" {
		rec.lastDeleteFailure = deleteErr
	}
	rec.mu.Unlock()
}

// doctorDeleteFindings answers the routing-rule-delete runtime doctor check.
// It returns nil when no failed rule deletions remain pending, or a warning
// naming the most recent failed rule deletion with a fix.
func (rec *routingRuleReconciler) doctorDeleteFindings() []rpc.DoctorCheckDiagnostic {
	rec.mu.Lock()
	msg := rec.lastDeleteFailure
	rec.mu.Unlock()
	if msg == "" {
		return nil
	}
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeRoutingRuleDeleteFailed,
		Severity: string(diagnostic.SeverityWarning),
		Message:  msg,
		Fix:      "inspect kernel rules with ip rule show and re-apply routing rule configuration",
	}}
}

func formatDeleteFailure(phase string, m iprule.Mark, err error) string {
	var tb textbuf.Buffer
	tb.Str("routing-rule ").Str(phase).
		Str(" delete failed for priority ").Int(int64(m.Priority)).
		Str(" table ").Uint32(m.Table).
		Str(": ").Err(err)
	return tb.String()
}

// activeRules returns a snapshot of the currently active routingRule entries in
// canonical (family, priority, name) order.
func (rec *routingRuleReconciler) activeRules() []routingRule {
	rec.mu.Lock()
	defer rec.mu.Unlock()

	out := make([]routingRule, len(rec.owned))
	for i := range rec.owned {
		out[i] = rec.owned[i].rule
	}
	return out
}

func hasOwnedMark(list []ownedRoutingRule, target iprule.Mark) bool {
	for i := range list {
		if list[i].mark == target {
			return true
		}
	}
	return false
}
