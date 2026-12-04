// Design: docs/architecture/core-design.md -- in-process BGP policy statement and inline prefix condition
// Related: register.go -- registers BGP statement extensions and evaluators at init
// Related: chain.go -- DecisionAccept and Chain.run

package policychain

import (
	"errors"

	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var errStatementBGPNotImplemented = errors.New("policychain: BGP statement evaluator not implemented")

// registerBGPStatement extends policy.StatementFilterType with BGP-only read
// and set fields and registers the BGP statement evaluator and inline prefix
// condition check.
func registerBGPStatement() {
	policy.MustExtendStatementReads([]policy.Field{
		policy.FieldCommunity,
		policy.FieldLargeCommunity,
		policy.FieldExtendedCommunity,
	})
	policy.MustExtendStatementSets([]policy.Field{
		policy.FieldLocalPreference,
		policy.FieldMED,
		policy.FieldOrigin,
		policy.FieldNextHop,
		policy.FieldASPath,
		policy.FieldCommunity,
		policy.FieldLargeCommunity,
		policy.FieldExtendedCommunity,
		policy.FieldAIGP,
	})
	MustRegisterEvaluator(policy.StatementFilterType, rpc.OnErrorReject, stubStatementBGPEvaluator)
	MatchConditions.MustAdd(policy.PrefixCondition, compileBGPPrefixCondition)
}

func stubStatementBGPEvaluator(_ string, _ map[string]any, _ policy.InstanceResolver) (Evaluator, error) {
	return nil, errStatementBGPNotImplemented
}
