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

// registerBGPStatement registers BGP-only statement `when` and operation
// (`set`, `del`, `increment`, `decrement`) fields into policy's statement
// registry, registers the BGP statement evaluator, and wires the inline prefix
// condition into MatchConditions.
func registerBGPStatement() {
	// Inline BGP community conditions under `statement { rule { when { ... } } }`.
	policy.MustRegisterStatementWhenField("community", []policy.Field{policy.FieldCommunity})
	policy.MustRegisterStatementWhenField("large-community", []policy.Field{policy.FieldLargeCommunity})
	policy.MustRegisterStatementWhenField("extended-community", []policy.Field{policy.FieldExtendedCommunity})

	// BGP `set` leaves under `statement { rule { set { ... } } }`.
	for _, entry := range []struct {
		op    string
		leaf  string
		field policy.Field
	}{
		{policy.StatementOpSet, "local-preference", policy.FieldLocalPreference},
		{policy.StatementOpSet, "med", policy.FieldMED},
		{policy.StatementOpSet, "origin", policy.FieldOrigin},
		{policy.StatementOpSet, "next-hop", policy.FieldNextHop},
		{policy.StatementOpSet, "as-path-prepend", policy.FieldASPath},
		{policy.StatementOpSet, "community-add", policy.FieldCommunity},
		{policy.StatementOpSet, "community-remove", policy.FieldCommunity},
		{policy.StatementOpSet, "large-community-add", policy.FieldLargeCommunity},
		{policy.StatementOpSet, "large-community-remove", policy.FieldLargeCommunity},
		{policy.StatementOpSet, "extended-community-add", policy.FieldExtendedCommunity},
		{policy.StatementOpSet, "extended-community-remove", policy.FieldExtendedCommunity},
		{policy.StatementOpDel, "med", policy.FieldMED},
		{policy.StatementOpIncrement, "local-preference", policy.FieldLocalPreference},
		{policy.StatementOpIncrement, "med", policy.FieldMED},
		{policy.StatementOpIncrement, "aigp", policy.FieldAIGP},
		{policy.StatementOpDecrement, "local-preference", policy.FieldLocalPreference},
		{policy.StatementOpDecrement, "med", policy.FieldMED},
		{policy.StatementOpDecrement, "aigp", policy.FieldAIGP},
	} {
		policy.MustRegisterStatementOperationField(entry.op, entry.leaf, entry.field)
	}

	MustRegisterEvaluator(policy.StatementFilterType, rpc.OnErrorReject, stubStatementBGPEvaluator)
	MatchConditions.MustAdd(policy.PrefixCondition, compileBGPPrefixCondition)
}

func stubStatementBGPEvaluator(_ string, _ map[string]any, _ policy.InstanceResolver) (Evaluator, error) {
	return nil, errStatementBGPNotImplemented
}
