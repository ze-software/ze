// Design: docs/architecture/bgp/README.md -- in-process BGP inline prefix condition
// Related: statement.go -- registers compileBGPPrefixCondition on MatchConditions
// Related: match.go -- MatchRoute and per-prefix NLRI walk

package policychain

import (
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/policy"
)

// compileBGPPrefixCondition compiles the inline `when { prefix <member> { ge; le; } }`
// condition over one BGP NLRI prefix, resolving @group references through
// resolve. The compiled check allocates nothing.
func compileBGPPrefixCondition(value any, resolve policy.InstanceResolver) (policy.ConditionCheck[MatchRoute], error) {
	entries, err := policy.CompilePrefixEntries(value, resolve)
	if err != nil {
		return nil, err
	}
	return func(r *MatchRoute) (bool, error) {
		return policy.MatchesAnyPrefix(entries, r.Prefix), nil
	}, nil
}

// compileBGPNextHopCondition compiles `when { next-hop [ <member> ... ]; }`
// over a BGP UPDATE's NEXT_HOP or MP_REACH_NLRI next hop, including any
// overlay written by an earlier rule or chain member, resolving @group
// references through resolve. The check allocates nothing.
func compileBGPNextHopCondition(value any, resolve policy.InstanceResolver) (policy.ConditionCheck[MatchRoute], error) {
	prefixes, err := policy.CompileNextHopPrefixes("when next-hop", value, policy.LookupFromResolver(resolve))
	if err != nil {
		return nil, err
	}
	reader, err := policyview.ReaderFor(policy.FieldNextHop)
	if err != nil {
		return nil, fmt.Errorf("BUG: policychain: %w", err)
	}
	return func(r *MatchRoute) (bool, error) {
		val, err := r.View.Read(reader)
		if err != nil {
			return false, err
		}
		addr := nextHopAddrFromValue(val)
		if !addr.IsValid() {
			return false, nil
		}
		for _, p := range prefixes {
			if p.Contains(addr) {
				return true, nil
			}
		}
		return false, nil
	}, nil
}

// nextHopAddrFromValue extracts the IPv4 or global IPv6 next-hop address from
// a policyview FieldNextHop value without allocating.
func nextHopAddrFromValue(val policyview.Value) netip.Addr {
	if !val.Present() {
		return netip.Addr{}
	}
	if wire := val.Wire(); len(wire) == 4 {
		return netip.AddrFrom4([4]byte(wire))
	} else if len(wire) == 16 {
		return netip.AddrFrom16([16]byte(wire))
	}
	if mp := val.MPReach(); mp != nil {
		nh := mp.NextHopBytes()
		switch len(nh) {
		case 4:
			return netip.AddrFrom4([4]byte(nh))
		case 16, 32:
			return netip.AddrFrom16([16]byte(nh[:16]))
		}
	}
	return netip.Addr{}
}
