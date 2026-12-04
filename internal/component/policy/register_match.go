// Design: docs/guide/route-policy.md -- policy statements and shared match conditions
// Related: match.go -- the condition registry
// Related: match_route.go -- the route checks registered here

package policy

import (
	"github.com/ze-software/ze/internal/component/config"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

// RPKIValidationStateCondition is the match condition for RPKI origin
// validation state (RFC 8893 Section 3), shared by RouteConditions (redistribution)
// and policychain.MatchConditions (BGP ingress and egress).
var RPKIValidationStateCondition MatchCondition

// NextHopCondition is the match condition for next-hop prefix membership,
// shared by RouteConditions (Loc-RIB) and policychain.MatchConditions (BGP).
var NextHopCondition MatchCondition

func init() {
	// Register statement before any condition calls MustRegisterMatchCondition,
	// which extends statement's declared read fields.
	registerStatementType()

	// Retired policy filter blocks: match and standalone modify are replaced by
	// composable in-process policy statements.
	config.MustRegisterRetiredLeaf(
		[]string{RootName},
		"match",
		nil,
		"policy { statement <name> { rule <name> { when { ... } action ...; } } }",
	)
	config.MustRegisterRetiredLeaf(
		[]string{RootName},
		"modify",
		nil,
		"policy { statement <name> { rule <name> { set { ... } action ...; } } }",
	)

	// The built-in conditions over the route view's own fields, each keyed
	// by the field it reads.
	for _, c := range []struct {
		field   Field
		source  bool
		compile ConditionCompiler[ribpolicy.Route]
	}{
		{FieldFamily, false, compileRouteFamily},
		{FieldProtocol, true, compileRouteProtocol},
		{FieldNextHop, false, compileRouteNextHop},
		{FieldInterface, false, compileRouteInterface},
		{FieldMetric, false, compileRouteMetric},
		{FieldTag, true, compileRouteTag},
		{FieldLevel, true, compileRouteLevel},
		{FieldRouteType, true, compileRouteRouteType},
	} {
		cond := MustRegisterMatchCondition(c.field.name, []Field{c.field}, c.source)
		RouteConditions.MustAdd(cond, c.compile)
		if c.field == FieldNextHop {
			NextHopCondition = cond
		}
	}

	// RFC 8893 Section 3: "BGP implementations supporting RPKI-based origin
	// validation MUST provide the same policy configuration primitives for
	// decisions based on the validation state available for use in ingress,
	// redistribution, and egress policies."
	// Declares FieldPrefix alongside FieldRPKIValidationState so BGP chains
	// evaluate validation state per NLRI prefix.
	RPKIValidationStateCondition = MustRegisterMatchCondition(
		FieldRPKIValidationState.name,
		[]Field{FieldPrefix, FieldRPKIValidationState},
		false,
	)
	RouteConditions.MustAdd(RPKIValidationStateCondition, compileRouteRPKIValidationState)

	// Inline prefix condition (`when { prefix <cidr> { ge; le; } }`), shared
	// by RouteConditions (Loc-RIB, redistribution, IGP export) and BGP
	// policychain.MatchConditions.
	PrefixCondition = MustRegisterMatchCondition(
		FieldPrefix.name,
		[]Field{FieldPrefix, FieldFamily},
		false,
	)
	RouteConditions.MustAdd(PrefixCondition, compileRoutePrefixCondition)
}
