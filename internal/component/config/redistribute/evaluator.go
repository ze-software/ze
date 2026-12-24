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
	mu    sync.RWMutex
	rules []ImportRule
}

// NewEvaluator creates a redistribution evaluator with the given import rules.
func NewEvaluator(rules []ImportRule) *Evaluator {
	return &Evaluator{rules: rules}
}

// Reload replaces the import rules (called on config reload).
func (e *Evaluator) Reload(rules []ImportRule) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rules = rules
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
