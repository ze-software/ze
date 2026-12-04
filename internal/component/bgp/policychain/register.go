package policychain

import "github.com/ze-software/ze/internal/component/policy"

func init() {
	// RFC 8893 Section 3: register the exact same rpki-validation-state match
	// condition primitive on BGP chains (ingress and egress) as RouteConditions
	// registers for redistribution.
	MatchConditions.MustAdd(policy.RPKIValidationStateCondition, compileBGPRPKIValidationState)
	MatchConditions.MustAdd(policy.NextHopCondition, compileBGPNextHopCondition)

	// Register BGP statement field extensions, statement evaluator, and inline
	// prefix condition (statement.go).
	registerBGPStatement()
}
