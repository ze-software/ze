// Design: docs/architecture/core-design.md -- in-process BGP inline prefix condition
// Related: statement.go -- registers compileBGPPrefixCondition on MatchConditions
// Related: match.go -- MatchRoute and per-prefix NLRI walk

package policychain

import "github.com/ze-software/ze/internal/component/policy"

// compileBGPPrefixCondition compiles the inline `when { prefix <cidr> { ge; le; } }`
// condition over one BGP NLRI prefix. The compiled check allocates nothing.
func compileBGPPrefixCondition(value any, _ policy.InstanceResolver) (policy.ConditionCheck[MatchRoute], error) {
	entries, err := policy.CompilePrefixEntries(value)
	if err != nil {
		return nil, err
	}
	return func(r *MatchRoute) (bool, error) {
		return policy.MatchesAnyPrefix(entries, r.Prefix), nil
	}, nil
}
