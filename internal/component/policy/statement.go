// Design: docs/guide/route-policy.md -- composable policy statement and inline prefix condition
// Related: register_match.go -- calls registerStatementType before registering conditions
// Related: match.go -- MustRegisterMatchCondition extends statement reads alongside match
// Related: rib.go -- RouteEvaluator and RouteVerdict

package policy

import "errors"

// StatementFilterType is the ze:filter list of composable policy statements.
const StatementFilterType = "statement"

// PrefixCondition is the inline prefix match condition (`when { prefix ... }`),
// shared by RouteConditions (Loc-RIB, redistribution, IGP export) and
// policychain.MatchConditions (BGP).
var PrefixCondition MatchCondition

var errStatementNotImplemented = errors.New("policy: statement evaluator not implemented")

// registerStatementType registers the statement filter type, its per-instance
// field declaration, and its Loc-RIB route evaluator before any match
// condition calls MustRegisterMatchCondition.
func registerStatementType() {
	MustRegisterFilterType(StatementFilterType, nil, []Field{
		FieldDistance,
		FieldTag,
		FieldMetric,
		FieldMetricType,
	})
	MustRegisterInstanceFields(StatementFilterType, stubStatementInstanceFields)
	MustRegisterRouteEvaluator(StatementFilterType, stubStatementRouteEvaluator)
}

// MustExtendStatementReads adds reads to the fields StatementFilterType
// declares it may read, called from a subsystem's init() (such as BGP
// policychain) so policy never imports that subsystem.
func MustExtendStatementReads(reads []Field) {
	vocab.mustExtendFilterTypeReads(StatementFilterType, reads)
}

// MustExtendStatementSets adds sets to the fields StatementFilterType declares
// it may set, called from a subsystem's init() (such as BGP policychain) so
// policy never imports that subsystem.
func MustExtendStatementSets(sets []Field) {
	vocab.mustExtendFilterTypeSets(StatementFilterType, sets)
}

func stubStatementInstanceFields(_ map[string]any) (reads, sets []Field) {
	return nil, nil
}

func stubStatementRouteEvaluator(_ string, _ map[string]any, _ InstanceResolver) (RouteEvaluator, error) {
	return nil, errStatementNotImplemented
}
