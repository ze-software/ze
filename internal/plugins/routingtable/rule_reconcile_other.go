// Design: docs/architecture/policyroute/policy-routing.md -- non-Linux iprule.Mark encoding for routing rule
// Related: rule_reconcile.go -- reconciler transaction logic

//go:build !linux

package routingtable

import "github.com/ze-software/ze/internal/core/iprule"

func toIPRuleMark(r routingRule) iprule.Mark {
	return iprule.Mark{
		Priority: int(r.Priority),
		Mark:     r.Mark,
		Mask:     r.MarkMask,
		Table:    r.TableID,
		Family:   int(r.Family),
		IifName:  r.InputInterface,
	}
}
