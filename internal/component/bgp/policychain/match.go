// Design: docs/guide/route-policy.md -- policy statement conditions
// Design: docs/architecture/core-design.md -- the in-process BGP chain
// Related: register.go -- registers BGP condition checks
// Related: statement.go -- in-process BGP statement evaluator
//
// BGP condition route view and shared NLRI prefix helpers used by compiled
// policy statements over MatchConditions.

package policychain

import (
	"errors"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/policy"
)

// MatchRoute is the route a BGP match condition judges: the UPDATE's view,
// and the one NLRI prefix under judgement. Prefix is valid only for a rule
// whose conditions read prefix; a condition that reads it on an invalid
// prefix fails, as absence is never a match. Prefix is always a prefix the
// UPDATE announces (the body NLRI, MP_REACH_NLRI): a statement never hands a
// condition a withdrawn prefix (runStatementPerPrefix), so no check has to
// tell a withdrawal apart. A check MUST NOT keep either past its return.
type MatchRoute struct {
	View   *policyview.View
	Prefix netip.Prefix
	// Reports is set when a check answering false refuses the route on a
	// live run (not a display-only Chain.Trace). A condition counts the routes
	// it refuses through CountRefusal, which counts only when Reports is set.
	Reports bool
	// counted is set once a refusal was counted for the member's UPDATE, so
	// a statement judging each NLRI entry counts one refusal per UPDATE.
	// runStatementMember clears it with the rest of the route at every run.
	counted bool
	// parking is set on Chain.RunGrouped's per-prefix pass: the refusal is
	// parked in parked and counted only once that pass decides the UPDATE
	// (reportGroupedStatements). A pass that hands the UPDATE back to
	// Chain.Run drops it, and the run that decides the UPDATE counts.
	parking bool
	parked  RefusalCounter
}

// RefusalCounter is the counter a condition counts its refusals on.
type RefusalCounter interface{ Inc() }

// CountRefusal counts one refusal of the route on counter: only on a live
// run that reports refusals (Reports), and once per UPDATE for a member. A
// condition calls it when its check answers false.
func (r *MatchRoute) CountRefusal(counter RefusalCounter) {
	if !r.Reports {
		return
	}
	if r.counted {
		return
	}
	r.counted = true
	if r.parking {
		r.parked = counter
		return
	}
	counter.Inc()
}

// MatchConditions holds the checks of the match conditions a BGP chain can
// judge. Each condition's package adds its check from init().
var MatchConditions = policy.NewConditions[MatchRoute]("a BGP UPDATE")

var (
	errMatchCIDRFraming  = errors.New("an NLRI entry is longer than its family's address")
	errMatchLabelFraming = errors.New("a labeled NLRI entry's label field runs past its length")
)

// cidrPrefix answers the prefix of bits bits that octets carries, its
// trailing bits masked off; false when bits exceeds the address. For a CIDR
// entry (Length, then the prefix octets) bits is Length and octets follow it;
// for a labeled entry both are read past the label field.
//
//	+0 Length(1) +1 Prefix(ceil(Length/8))
func cidrPrefix(bits int, octets []byte, is4 bool) (netip.Prefix, bool) {
	var addr [16]byte
	if is4 {
		if bits > 32 {
			return netip.Prefix{}, false
		}
		copy(addr[:4], octets)
		return netip.PrefixFrom(netip.AddrFrom4([4]byte(addr[:4])), bits).Masked(), true
	}
	if bits > 128 {
		return netip.Prefix{}, false
	}
	copy(addr[:], octets)
	return netip.PrefixFrom(netip.AddrFrom16(addr), bits).Masked(), true
}
