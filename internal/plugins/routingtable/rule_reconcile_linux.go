// Design: docs/architecture/policyroute/policy-routing.md -- Linux iprule.Mark encoding for routing rule
// Related: rule_reconcile.go -- reconciler transaction logic

//go:build linux

package routingtable

import (
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/iprule"
)

func toIPRuleMark(r routingRule) iprule.Mark {
	var family int
	switch r.Family {
	case RuleFamilyIPv4:
		family = unix.AF_INET
	case RuleFamilyIPv6:
		family = unix.AF_INET6
	case RuleFamilyUnspecified:
		panic("BUG: routingtable: unspecified RuleFamily reached reconciler")
	default:
		panic("BUG: routingtable: invalid RuleFamily reached reconciler")
	}
	return iprule.Mark{
		Priority: int(r.Priority),
		Mark:     r.Mark,
		Mask:     r.MarkMask,
		Table:    r.TableID,
		Family:   family,
		IifName:  r.InputInterface,
	}
}
