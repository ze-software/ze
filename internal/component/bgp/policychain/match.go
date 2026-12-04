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
// prefix fails, as absence is never a match. A check MUST NOT keep either
// past its return.
type MatchRoute struct {
	View   *policyview.View
	Prefix netip.Prefix
	// Reports is set when a check answering false refuses the route on a
	// live run (not a display-only Chain.Trace). A condition that counts the
	// routes it refuses does so only when Reports is set.
	Reports bool
	// Counted is set by a condition that counted its refusal in this run,
	// so a statement judging each NLRI entry counts one refusal per UPDATE.
	// runStatementMember clears it with the rest of the route at every run.
	Counted bool
	// Withdraw is set when the current NLRI entry comes from Withdrawn Routes
	// or MP_UNREACH_NLRI rather than an announcement.
	Withdraw bool
	// AcceptAction is true when the rule's action is accept, false otherwise.
	AcceptAction bool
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
