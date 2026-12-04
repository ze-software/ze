package policychain

import (
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func init() {
	// The match filter type runs at a BGP chain over the conditions
	// MatchConditions holds (match.go). A check that cannot answer fails the
	// route closed, as it does at a Loc-RIB chain.
	MustRegisterEvaluator(policy.MatchFilterType, rpc.OnErrorReject, compileMatchEvaluator)
	// RFC 8893 Section 3: register the exact same rpki-validation-state match
	// condition primitive on BGP chains (ingress and egress) as RouteConditions
	// registers for redistribution.
	MatchConditions.MustAdd(policy.RPKIValidationStateCondition, compileBGPRPKIValidationState)
	MatchConditions.MustAdd(policy.NextHopCondition, compileBGPNextHopCondition)

	// Register BGP statement field extensions, statement evaluator, and inline
	// prefix condition (statement.go).
	registerBGPStatement()
}
