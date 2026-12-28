// Design: docs/architecture/config/yang-config-design.md -- redistribution evaluator
// Design: docs/architecture/core-design.md -- redistribution evaluator
// Related: route.go -- RedistRoute, ImportRule, evaluate
// Related: registry.go -- source registry for protocol lookup

package redistribute

import (
	"slices"
	"sync"
	"sync/atomic"

	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

// global is the singleton evaluator, set by SetGlobal during startup.
// Protocols call Global() to get the evaluator for route acceptance checks.
var global atomic.Pointer[Evaluator]

// SetGlobal installs the evaluator as the global singleton.
// Called from config loading after parsing redistribute rules.
func SetGlobal(ev *Evaluator) {
	global.Store(ev)
}

// Global returns the global evaluator, or nil if redistribution is not configured.
func Global() *Evaluator {
	return global.Load()
}

// Evaluator holds the redistribution import rules of every routing table and
// evaluates routes against them. A rule judges only the routes of its own table.
// Thread-safe: rules are swapped atomically on config reload.
type Evaluator struct {
	mu              sync.RWMutex
	rules           []ImportRule
	instanceImports []InstanceImportRule
}

// NewEvaluator creates a redistribution evaluator with the given import rules.
func NewEvaluator(rules []ImportRule) *Evaluator {
	return &Evaluator{rules: rules}
}

// NewEvaluatorWithImports creates a redistribution evaluator holding both
// intra-instance protocol import rules and cross-instance import rules.
func NewEvaluatorWithImports(rules []ImportRule, imports []InstanceImportRule) *Evaluator {
	return &Evaluator{rules: rules, instanceImports: imports}
}

// Reload replaces the import rules (called on config reload).
func (e *Evaluator) Reload(rules []ImportRule) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rules = rules
}

// ReloadWithImports replaces both intra-instance rules and cross-instance
// import rules atomically.
func (e *Evaluator) ReloadWithImports(rules []ImportRule, imports []InstanceImportRule) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rules = rules
	e.instanceImports = imports
}

// Accept checks whether a route should be imported into the given protocol.
// Returns true if any import rule accepts the route without creating a loop,
// with the sets the accepting rule's chain applied.
//
// importingProtocol MUST name a protocol. An empty name panics.
func (e *Evaluator) Accept(route *RedistRoute, importingProtocol string) (ribpolicy.Sets, bool) {
	// Guarded here as well as in ImportRule.Accept. An empty rule list never
	// runs that loop, so the callee's guard alone would let a caller with no
	// importing protocol read back a silent false.
	mustNameImportingProtocol(importingProtocol)
	e.mu.RLock()
	defer e.mu.RUnlock()
	return evaluate(route, e.rules, importingProtocol)
}

// Imports answers whether some rule imports route's source into
// importingProtocol, whatever its chain decides. A route Accept refuses while
// Imports answers true is one a chain rejected; with no such rule nothing
// imports the route at all, which is not a chain's verdict.
//
// importingProtocol MUST name a protocol. An empty name panics, as in Accept.
func (e *Evaluator) Imports(route *RedistRoute, importingProtocol string) bool {
	mustNameImportingProtocol(importingProtocol)
	e.mu.RLock()
	defer e.mu.RUnlock()
	for i := range e.rules {
		if e.rules[i].covers(route, importingProtocol) {
			return true
		}
	}
	return false
}

// Rules returns a copy of the current import rules (for diagnostics/CLI). A
// compiled chain is immutable, so the copy shares it.
func (e *Evaluator) Rules() []ImportRule {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]ImportRule, len(e.rules))
	for i, r := range e.rules {
		out[i] = ImportRule{
			Table:       r.Table,
			Source:      r.Source,
			Destination: r.Destination,
			Filters:     slices.Clone(r.Filters),
			Final:       r.Final,
			Chain:       r.Chain,
		}
	}
	return out
}

// HasDestination reports whether any rule of the routing table feeds the given
// destination protocol in that table.
// A rule with an empty Destination is destination-agnostic and matches every
// destination. The redistribute orchestrator calls this on a BGP peer-up to
// skip firing a replay request when no import feeds BGP.
//
// dest MUST name a protocol. An empty name panics: a destination IS the
// importing protocol, so an unnamed one carries the same ambiguity Accept
// refuses, and a false here silently cancels a replay.
func (e *Evaluator) HasDestination(table uint32, dest string) bool {
	mustNameImportingProtocol(dest)
	e.mu.RLock()
	defer e.mu.RUnlock()
	for i := range e.rules {
		if e.rules[i].Table != table {
			continue
		}
		if e.rules[i].Destination == "" || e.rules[i].Destination == dest {
			return true
		}
	}
	return false
}

// InstanceImports returns a copy of the current cross-instance import rules.
func (e *Evaluator) InstanceImports() []InstanceImportRule {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]InstanceImportRule, len(e.instanceImports))
	for i := range e.instanceImports {
		r := &e.instanceImports[i]
		out[i] = InstanceImportRule{
			TargetInstance: r.TargetInstance,
			TargetTable:    r.TargetTable,
			SourceInstance: r.SourceInstance,
			SourceTable:    r.SourceTable,
			IPv4: InstanceImportFamily{
				Enabled: r.IPv4.Enabled,
				Filters: slices.Clone(r.IPv4.Filters),
				Final:   r.IPv4.Final,
				Chain:   r.IPv4.Chain,
			},
			IPv6: InstanceImportFamily{
				Enabled: r.IPv6.Enabled,
				Filters: slices.Clone(r.IPv6.Filters),
				Final:   r.IPv6.Final,
				Chain:   r.IPv6.Chain,
			},
		}
	}
	return out
}

// HasAnyInstanceImport reports whether any cross-instance import rule is configured.
func (e *Evaluator) HasAnyInstanceImport() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.instanceImports) > 0
}

// AcceptInstanceImport evaluates whether a route from sourceTable should leak
// into targetTable, returning the accepting chain's Sets when accepted.
func (e *Evaluator) AcceptInstanceImport(sourceTable, targetTable uint32, route ribpolicy.Route) (ribpolicy.Sets, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	for i := range e.instanceImports {
		rule := &e.instanceImports[i]
		if rule.SourceTable != sourceTable {
			continue
		}
		if rule.TargetTable != targetTable {
			continue
		}
		if sets, ok := rule.Accept(route); ok {
			return sets, true
		}
	}
	return ribpolicy.Sets{}, false
}
