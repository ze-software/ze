// Design: docs/guide/route-policy.md -- registration-driven statement field registry
// Related: statement.go -- statement filter type and Loc-RIB/IGP route evaluator
// Related: fields.go -- CheckChain and MustRegisterInstanceFields
// Related: match.go -- MatchFields for shared when conditions

package policy

import (
	"maps"
	"slices"
	"sync"
)

// The four rule attribute-operation container names under `policy { statement <name> { rule <name> } }`.
const (
	StatementOpSet       = "set"
	StatementOpDel       = "del"
	StatementOpIncrement = "increment"
	StatementOpDecrement = "decrement"
)

const (
	statementKeyRule = "rule"
	statementKeyWhen = "when"
)

var statementOps = [...]string{
	StatementOpSet,
	StatementOpDel,
	StatementOpIncrement,
	StatementOpDecrement,
}

type statementOpKey struct {
	op   string
	leaf string
}

// statementFieldRegistry maps registered rule `when` and operation leaves to
// the route fields they read and set. Written from init(), read at config
// validation and compile time. Safe for concurrent use.
var statementFieldRegistry = struct {
	mu       sync.RWMutex
	opFields map[statementOpKey]Field
	whenKeys map[string][]Field
}{
	opFields: make(map[statementOpKey]Field),
	whenKeys: make(map[string][]Field),
}

// MustRegisterStatementOperationField registers that leaf under operation
// container op ("set", "del", "increment", or "decrement") inside a statement
// rule writes field, and extends StatementFilterType's declared settable
// fields with field. Called from init() by each subsystem that owns the leaf
// (Loc-RIB/IGP in policy, BGP in policychain) so policy never enumerates BGP
// leaves. Panics on invalid arguments or duplicate registration.
func MustRegisterStatementOperationField(op, leaf string, field Field) {
	if !isStatementOp(op) {
		panic("BUG: policy: statement operation field registered with unknown op " + op)
	}
	if leaf == "" {
		panic("BUG: policy: statement operation field for " + op + " registered with an empty leaf")
	}
	if field.name == "" {
		panic("BUG: policy: statement operation field " + op + "." + leaf + " registered with a zero field")
	}
	// Extend StatementFilterType first so an unregistered field panics before
	// mutating the operation map and without nesting vocabulary locks.
	MustExtendStatementSets([]Field{field})

	key := statementOpKey{op: op, leaf: leaf}
	statementFieldRegistry.mu.Lock()
	defer statementFieldRegistry.mu.Unlock()
	if _, dup := statementFieldRegistry.opFields[key]; dup {
		panic("BUG: policy: statement operation field " + op + "." + leaf + " registered twice")
	}
	statementFieldRegistry.opFields[key] = field
}

// MustRegisterStatementWhenField registers a statement-only `when` condition
// leaf (such as BGP inline community leaf-lists) and extends
// StatementFilterType's declared read fields with reads. Panics on invalid
// arguments or duplicate registration.
func MustRegisterStatementWhenField(leaf string, reads []Field) {
	if leaf == "" {
		panic("BUG: policy: statement when field registered with an empty leaf")
	}
	if len(reads) == 0 {
		panic("BUG: policy: statement when field " + leaf + " reads no route field")
	}
	MustExtendStatementReads(reads)

	statementFieldRegistry.mu.Lock()
	defer statementFieldRegistry.mu.Unlock()
	if _, dup := statementFieldRegistry.whenKeys[leaf]; dup {
		panic("BUG: policy: statement when field " + leaf + " registered twice")
	}
	statementFieldRegistry.whenKeys[leaf] = slices.Clone(reads)
}

func isStatementOp(op string) bool {
	switch op {
	case StatementOpSet, StatementOpDel, StatementOpIncrement, StatementOpDecrement:
		return true
	default:
		return false
	}
}

// statementInstanceFields computes the union of all fields read by every rule's
// `when` block and all fields written by every rule's `set`/`del`/`increment`/
// `decrement` blocks in a statement instance. CheckChain uses this to refuse
// mis-attached statements statically (for example BGP fields on Loc-RIB/OSPF
// or Loc-RIB distance on BGP).
func statementInstanceFields(instance map[string]any) (reads, sets []Field) {
	if len(instance) == 0 {
		return nil, nil
	}
	forEachRuleMap(instance[statementKeyRule], func(ruleMap map[string]any) {
		if whenCfg, ok := ruleMap[statementKeyWhen].(map[string]any); ok {
			for _, f := range MatchFields(whenCfg, false) {
				reads = appendUniqueField(reads, f)
			}
			for _, f := range statementWhenFieldsFor(whenCfg) {
				reads = appendUniqueField(reads, f)
			}
		}
		for _, op := range statementOps {
			opCfg, ok := ruleMap[op].(map[string]any)
			if !ok {
				continue
			}
			for _, f := range statementOperationFieldsFor(op, opCfg) {
				sets = appendUniqueField(sets, f)
			}
		}
	})
	return reads, sets
}

// forEachRuleMap visits every rule body under instance["rule"] in deterministic
// order, accepting both the map shape produced by Tree.ToPluginMap and the
// RFC 7951 slice-of-maps shape.
func forEachRuleMap(raw any, visit func(ruleMap map[string]any)) {
	switch rules := raw.(type) {
	case map[string]any:
		for _, name := range slices.Sorted(maps.Keys(rules)) {
			if ruleMap, ok := rules[name].(map[string]any); ok {
				visit(ruleMap)
			}
		}
	case []any:
		for _, item := range rules {
			if ruleMap, ok := item.(map[string]any); ok {
				visit(ruleMap)
			}
		}
	}
}

func statementWhenFieldsFor(whenCfg map[string]any) []Field {
	statementFieldRegistry.mu.RLock()
	defer statementFieldRegistry.mu.RUnlock()
	var reads []Field
	for _, key := range slices.Sorted(maps.Keys(whenCfg)) {
		fields, ok := statementFieldRegistry.whenKeys[key]
		if !ok {
			continue
		}
		for _, f := range fields {
			reads = appendUniqueField(reads, f)
		}
	}
	return reads
}

func statementOperationFieldsFor(op string, opCfg map[string]any) []Field {
	statementFieldRegistry.mu.RLock()
	defer statementFieldRegistry.mu.RUnlock()
	var sets []Field
	for _, leaf := range slices.Sorted(maps.Keys(opCfg)) {
		field, ok := statementFieldRegistry.opFields[statementOpKey{op: op, leaf: leaf}]
		if !ok {
			continue
		}
		sets = appendUniqueField(sets, field)
	}
	return sets
}

func appendUniqueField(fields []Field, f Field) []Field {
	if slices.Contains(fields, f) {
		return fields
	}
	return append(fields, f)
}
