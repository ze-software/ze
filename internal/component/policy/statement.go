// Design: docs/guide/route-policy.md -- composable policy statement and inline prefix condition
// Related: statement_fields.go -- registration-driven statement field vocabulary
// Related: register_match.go -- calls registerStatementType before registering conditions
// Related: match.go -- MustRegisterMatchCondition and CompileWhen
// Related: rib.go -- RouteEvaluator and RouteVerdict

package policy

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync"

	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/configvalue"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

// StatementFilterType is the ze:filter list of composable policy statements.
const StatementFilterType = "statement"

// The words of a rule's `action` leaf.
// enumeration: yang ze-policy-conf/policy/statement/rule/action
const (
	statementActionNameAccept   = "accept"
	statementActionNameDeny     = "deny"
	statementActionNameNext     = "next"
	statementActionNameContinue = "continue"
)

const (
	statementKeyName    = "name"
	statementKeyAction  = "action"
	statementKeyDefault = "default"

	routeSetLeafDistance   = "distance"
	routeSetLeafTag        = "tag"
	routeSetLeafMetric     = "metric"
	routeSetLeafMetricType = "metric-type"

	routeMetricTypeName1 = "type-1"
	routeMetricTypeName2 = "type-2"

	// routeMetricMax is the largest metric set metric accepts: the 24-bit metric
	// field of an OSPF AS-external LSA (RFC 2328 Appendix A.4.5). An IS-IS wide
	// metric is wider, so every value fits there too.
	routeMetricMax = 1<<24 - 1
)

// PrefixCondition is the inline prefix match condition (`when { prefix ... }`),
// shared by RouteConditions (Loc-RIB, redistribution, IGP export) and
// policychain.MatchConditions (BGP).
var PrefixCondition MatchCondition

// StatementAction is the decision taken when a statement rule's `when`
// conditions match a route. Zero is Unspecified and is refused at parse time.
type StatementAction uint8

const (
	// StatementActionUnspecified is the zero value; ParseStatementAction refuses it.
	StatementActionUnspecified StatementAction = iota
	// StatementActionAccept applies the rule's edits and accepts immediately across the chain.
	StatementActionAccept
	// StatementActionDeny drops the route immediately across the chain.
	StatementActionDeny
	// StatementActionNext applies the rule's edits and steps to the next rule
	// in the same statement (falling into statement default after the last rule).
	StatementActionNext
	// StatementActionContinue applies the rule's edits, exits the statement past
	// default, and advances to the next member in the filter chain.
	StatementActionContinue
)

// String returns the YANG spelling of a, for diagnostics and logs.
func (a StatementAction) String() string {
	switch a {
	case StatementActionAccept:
		return statementActionNameAccept
	case StatementActionDeny:
		return statementActionNameDeny
	case StatementActionNext:
		return statementActionNameNext
	case StatementActionContinue:
		return statementActionNameContinue
	case StatementActionUnspecified:
		return "unspecified"
	default:
		return "unknown"
	}
}

// ParseStatementAction parses a statement rule's mandatory `action` leaf.
// Absent or unrecognized values are refused; no default is invented.
func ParseStatementAction(raw any) (StatementAction, error) {
	if raw == nil {
		return StatementActionUnspecified, fmt.Errorf("missing mandatory action; set action accept, deny, next, or continue")
	}
	text, ok := raw.(string)
	if !ok {
		return StatementActionUnspecified, fmt.Errorf("action %v is %T; set action accept, deny, next, or continue", raw, raw)
	}
	switch text {
	case statementActionNameAccept:
		return StatementActionAccept, nil
	case statementActionNameDeny:
		return StatementActionDeny, nil
	case statementActionNameNext:
		return StatementActionNext, nil
	case statementActionNameContinue:
		return StatementActionContinue, nil
	default:
		return StatementActionUnspecified, fmt.Errorf("unknown action %q; use accept, deny, next, or continue", text)
	}
}

// StatementDefault is the disposition taken when evaluation walks past the
// last rule of a statement without hitting accept, deny, or continue.
type StatementDefault uint8

const (
	// StatementDefaultUnspecified is the zero value; compiled statements never hold it.
	StatementDefaultUnspecified StatementDefault = iota
	// StatementDefaultContinue passes the route (with any accumulated edits) to
	// the next member in the filter chain. This is the YANG default when omitted.
	StatementDefaultContinue
	// StatementDefaultAccept accepts the route immediately across the chain.
	StatementDefaultAccept
	// StatementDefaultDeny drops the route immediately across the chain.
	StatementDefaultDeny
)

// String returns the YANG spelling of d, for diagnostics and logs.
func (d StatementDefault) String() string {
	switch d {
	case StatementDefaultContinue:
		return statementActionNameContinue
	case StatementDefaultAccept:
		return statementActionNameAccept
	case StatementDefaultDeny:
		return statementActionNameDeny
	case StatementDefaultUnspecified:
		return "unspecified"
	default:
		return "unknown"
	}
}

// ParseStatementDefault parses a statement's optional `default` leaf. An
// omitted (nil) value defaults to StatementDefaultContinue per the YANG schema;
// any other unrecognized value is refused.
func ParseStatementDefault(raw any) (StatementDefault, error) {
	if raw == nil {
		return StatementDefaultContinue, nil
	}
	text, ok := raw.(string)
	if !ok {
		return StatementDefaultUnspecified, fmt.Errorf("default %v is %T; use continue, accept, or deny", raw, raw)
	}
	switch text {
	case statementActionNameContinue:
		return StatementDefaultContinue, nil
	case statementActionNameAccept:
		return StatementDefaultAccept, nil
	case statementActionNameDeny:
		return StatementDefaultDeny, nil
	default:
		return StatementDefaultUnspecified, fmt.Errorf("unknown default %q; use continue, accept, or deny", text)
	}
}

// compiledRouteRule is one precompiled rule evaluated over a ribpolicy.Route.
type compiledRouteRule struct {
	when    *RouteMatch
	sets    ribpolicy.Sets
	hasSets bool
	action  StatementAction
}

// routeViewPool recycles heap-backed *ribpolicy.Route scratch values so
// RouteEvaluator closures pass a pointer into ConditionCheck[ribpolicy.Route]
// without allocating per route on the Loc-RIB insert hot path.
var routeViewPool = sync.Pool{
	New: func() any { return new(ribpolicy.Route) },
}

// registerStatementType registers the statement filter type, its non-BGP
// operation fields, its per-instance field declaration, and its Loc-RIB route
// evaluator before any match condition calls MustRegisterMatchCondition.
func registerStatementType() {
	MustRegisterFilterType(StatementFilterType, nil, nil)
	MustRegisterStatementOperationField(StatementOpSet, routeSetLeafDistance, FieldDistance)
	MustRegisterStatementOperationField(StatementOpSet, routeSetLeafTag, FieldTag)
	MustRegisterStatementOperationField(StatementOpSet, routeSetLeafMetric, FieldMetric)
	MustRegisterStatementOperationField(StatementOpSet, routeSetLeafMetricType, FieldMetricType)
	MustRegisterInstanceFields(StatementFilterType, statementInstanceFields)
	MustRegisterRouteEvaluator(StatementFilterType, compileStatementRouteEvaluator)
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

// compileStatementRouteEvaluator compiles one policy statement instance into a
// zero-allocation RouteEvaluator for Loc-RIB, IGP export, and redistribution
// chains.
func compileStatementRouteEvaluator(name string, instance map[string]any, resolve InstanceResolver) (RouteEvaluator, error) {
	ruleOrderKey := configorder.OrderKey(statementKeyRule)
	for _, key := range slices.Sorted(maps.Keys(instance)) {
		switch key {
		case statementKeyName, statementKeyRule, statementKeyDefault, ruleOrderKey:
		default:
			return nil, fmt.Errorf("statement %q: unknown key %q; use rule or default", name, key)
		}
	}

	stmtDefault, err := ParseStatementDefault(instance[statementKeyDefault])
	if err != nil {
		return nil, fmt.Errorf("statement %q: %w", name, err)
	}

	entries, err := configorder.Entries(instance, statementKeyRule, statementKeyName)
	if err != nil {
		return nil, fmt.Errorf("statement %q: %w", name, err)
	}

	rules := make([]compiledRouteRule, 0, len(entries))
	hasWhen := false
	for _, entry := range entries {
		compiled, err := compileStatementRouteRule(name, entry.Key, entry.Map, resolve)
		if err != nil {
			return nil, err
		}
		if compiled.when != nil {
			hasWhen = true
		}
		rules = append(rules, compiled)
	}

	if !hasWhen {
		return func(r ribpolicy.Route) RouteResult {
			return evaluateStatementRouteNoWhen(rules, stmtDefault)
		}, nil
	}
	return func(r ribpolicy.Route) RouteResult {
		view, _ := routeViewPool.Get().(*ribpolicy.Route)
		*view = r
		res := evaluateStatementRoute(rules, stmtDefault, view)
		*view = ribpolicy.Route{}
		routeViewPool.Put(view)
		return res
	}, nil
}

func compileStatementRouteRule(stmtName, ruleName string, ruleCfg map[string]any, resolve InstanceResolver) (compiledRouteRule, error) {
	for _, key := range slices.Sorted(maps.Keys(ruleCfg)) {
		switch key {
		case statementKeyName, statementKeyWhen, StatementOpSet, statementKeyAction:
		case StatementOpDel, StatementOpIncrement, StatementOpDecrement:
			return compiledRouteRule{}, fmt.Errorf(
				"statement %q rule %q: %s holds BGP attribute operations that a Loc-RIB, IGP, or redistributed route does not carry; "+
					"remove %s from rule %q or attach this statement only to a BGP chain",
				stmtName, ruleName, key, key, ruleName)
		default:
			return compiledRouteRule{}, fmt.Errorf(
				"statement %q rule %q: unknown key %q; use when, set, or action",
				stmtName, ruleName, key)
		}
	}

	var cond *RouteMatch
	if rawWhen, present := ruleCfg[statementKeyWhen]; present && rawWhen != nil {
		whenCfg, ok := rawWhen.(map[string]any)
		if !ok {
			return compiledRouteRule{}, fmt.Errorf(
				"statement %q rule %q: when is %T, want a condition container",
				stmtName, ruleName, rawWhen)
		}
		compiled, err := CompileWhen(RouteConditions, whenCfg, resolve)
		if err != nil {
			return compiledRouteRule{}, fmt.Errorf("statement %q rule %q: %w", stmtName, ruleName, err)
		}
		if compiled.Named() {
			cond = compiled
		}
	}

	var sets ribpolicy.Sets
	hasSets := false
	if rawSet, present := ruleCfg[StatementOpSet]; present && rawSet != nil {
		setCfg, ok := rawSet.(map[string]any)
		if !ok {
			return compiledRouteRule{}, fmt.Errorf(
				"statement %q rule %q: set is %T, want an attribute container",
				stmtName, ruleName, rawSet)
		}
		parsedSets, anySet, err := parseStatementRouteSets(stmtName, ruleName, setCfg)
		if err != nil {
			return compiledRouteRule{}, err
		}
		sets, hasSets = parsedSets, anySet
	}

	action, err := ParseStatementAction(ruleCfg[statementKeyAction])
	if err != nil {
		return compiledRouteRule{}, fmt.Errorf("statement %q rule %q: %w", stmtName, ruleName, err)
	}

	return compiledRouteRule{
		when:    cond,
		sets:    sets,
		hasSets: hasSets,
		action:  action,
	}, nil
}

func parseStatementRouteSets(stmtName, ruleName string, setCfg map[string]any) (ribpolicy.Sets, bool, error) {
	var sets ribpolicy.Sets
	hasSets := false
	for _, key := range slices.Sorted(maps.Keys(setCfg)) {
		raw := setCfg[key]
		switch key {
		case routeSetLeafDistance:
			distance, err := parseBoundedUint(raw, 0, 255)
			if err != nil {
				return ribpolicy.Sets{}, false, fmt.Errorf(
					"statement %q rule %q: set distance %v is out of range; set an integer from 0 to 255",
					stmtName, ruleName, raw)
			}
			sets.Distance, sets.HasDistance = uint8(distance), true //nolint:gosec // G115: bounded within 0..255
			hasSets = true
		case routeSetLeafTag:
			tag, err := parseBoundedUint(raw, 0, uint64(^uint32(0)))
			if err != nil {
				return ribpolicy.Sets{}, false, fmt.Errorf(
					"statement %q rule %q: set tag %v is out of range; set an integer from 0 to 4294967295",
					stmtName, ruleName, raw)
			}
			sets.Tag, sets.HasTag = uint32(tag), true //nolint:gosec // G115: bounded within 0..MaxUint32
			hasSets = true
		case routeSetLeafMetric:
			metric, err := parseBoundedUint(raw, 0, routeMetricMax)
			if err != nil {
				return ribpolicy.Sets{}, false, fmt.Errorf(
					"statement %q rule %q: set metric %v is out of range; set an integer from 0 to 16777215",
					stmtName, ruleName, raw)
			}
			sets.Metric, sets.HasMetric = uint32(metric), true //nolint:gosec // G115: bounded within 0..16777215
			hasSets = true
		case routeSetLeafMetricType:
			text, ok := raw.(string)
			if !ok {
				return ribpolicy.Sets{}, false, fmt.Errorf(
					"statement %q rule %q: set metric-type %v is %T; set type-1 or type-2",
					stmtName, ruleName, raw, raw)
			}
			switch text {
			case routeMetricTypeName1:
				sets.MetricType = ribpolicy.ExternalMetricType1
			case routeMetricTypeName2:
				sets.MetricType = ribpolicy.ExternalMetricType2
			default:
				return ribpolicy.Sets{}, false, fmt.Errorf(
					"statement %q rule %q: set metric-type %q is invalid; set type-1 or type-2",
					stmtName, ruleName, text)
			}
			hasSets = true
		default:
			return ribpolicy.Sets{}, false, fmt.Errorf(
				"statement %q rule %q: set %s changes an attribute that a Loc-RIB, IGP, or redistributed route does not carry; "+
					"remove set %s from rule %q or attach this statement only to a BGP chain",
				stmtName, ruleName, key, key, ruleName)
		}
	}
	return sets, hasSets, nil
}

// parseBoundedUint parses a non-negative integer from YANG string delivery,
// JSON float64, or Go integer types and checks that it lies within [minVal, maxVal].
func parseBoundedUint(raw any, minVal, maxVal uint64) (uint64, error) {
	if text, ok := raw.(string); ok {
		parsed, err := strconv.ParseUint(text, 10, 64)
		if err != nil {
			return 0, err
		}
		return checkUintBounds(parsed, minVal, maxVal)
	}
	if v, ok := configvalue.Int(raw); ok {
		if v < 0 {
			return 0, fmt.Errorf("negative value %d", v)
		}
		return checkUintBounds(uint64(v), minVal, maxVal)
	}
	switch n := raw.(type) {
	case int:
		if n < 0 {
			return 0, fmt.Errorf("negative value %d", n)
		}
		return checkUintBounds(uint64(n), minVal, maxVal)
	case int64:
		if n < 0 {
			return 0, fmt.Errorf("negative value %d", n)
		}
		return checkUintBounds(uint64(n), minVal, maxVal)
	case uint8:
		return checkUintBounds(uint64(n), minVal, maxVal)
	case uint32:
		return checkUintBounds(uint64(n), minVal, maxVal)
	case uint64:
		return checkUintBounds(n, minVal, maxVal)
	default:
		return 0, fmt.Errorf("not an integer")
	}
}

func checkUintBounds(val, minVal, maxVal uint64) (uint64, error) {
	if val < minVal {
		return 0, fmt.Errorf("below %d", minVal)
	}
	if val > maxVal {
		return 0, fmt.Errorf("above %d", maxVal)
	}
	return val, nil
}

func evaluateStatementRoute(rules []compiledRouteRule, stmtDefault StatementDefault, r *ribpolicy.Route) RouteResult {
	var sets ribpolicy.Sets
	for i := range rules {
		rule := &rules[i]
		if rule.when != nil {
			matches, err := rule.when.Matches(r)
			if err != nil {
				// Fail closed if a condition cannot judge the route.
				return RouteResult{Verdict: RouteVerdictDeny}
			}
			if !matches {
				continue
			}
		}
		if rule.hasSets {
			sets = sets.Override(rule.sets)
			if rule.sets.HasTag {
				r.Tag, r.HasTag = rule.sets.Tag, true
			}
			if rule.sets.HasMetric {
				r.Metric = rule.sets.Metric
			}
		}
		switch rule.action {
		case StatementActionAccept:
			return RouteResult{Verdict: RouteVerdictAccept, Sets: sets}
		case StatementActionDeny:
			return RouteResult{Verdict: RouteVerdictDeny}
		case StatementActionNext:
			continue
		case StatementActionContinue:
			return RouteResult{Verdict: RouteVerdictContinue, Sets: sets}
		case StatementActionUnspecified:
			return RouteResult{Verdict: RouteVerdictUnspecified}
		default:
			panic("BUG: policy: unknown compiled statement action")
		}
	}
	return applyStatementDefault(stmtDefault, sets)
}

func evaluateStatementRouteNoWhen(rules []compiledRouteRule, stmtDefault StatementDefault) RouteResult {
	var sets ribpolicy.Sets
	for i := range rules {
		rule := &rules[i]
		if rule.hasSets {
			sets = sets.Override(rule.sets)
		}
		switch rule.action {
		case StatementActionAccept:
			return RouteResult{Verdict: RouteVerdictAccept, Sets: sets}
		case StatementActionDeny:
			return RouteResult{Verdict: RouteVerdictDeny}
		case StatementActionNext:
			continue
		case StatementActionContinue:
			return RouteResult{Verdict: RouteVerdictContinue, Sets: sets}
		case StatementActionUnspecified:
			return RouteResult{Verdict: RouteVerdictUnspecified}
		default:
			panic("BUG: policy: unknown compiled statement action")
		}
	}
	return applyStatementDefault(stmtDefault, sets)
}

func applyStatementDefault(stmtDefault StatementDefault, sets ribpolicy.Sets) RouteResult {
	switch stmtDefault {
	case StatementDefaultContinue:
		return RouteResult{Verdict: RouteVerdictContinue, Sets: sets}
	case StatementDefaultAccept:
		return RouteResult{Verdict: RouteVerdictAccept, Sets: sets}
	case StatementDefaultDeny:
		return RouteResult{Verdict: RouteVerdictDeny}
	case StatementDefaultUnspecified:
		return RouteResult{Verdict: RouteVerdictUnspecified}
	default:
		panic("BUG: policy: unknown compiled statement default")
	}
}
