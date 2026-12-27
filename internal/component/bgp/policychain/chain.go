// Design: docs/architecture/core-design.md -- The in-process BGP chain, over the BGP route view
// Detail: sets.go -- the set fields a member answers
// Related: ../policyview/view.go -- the lazy view a member reads
//
// A BGP chain at `bgp import` or `bgp export` compiles its library members
// (filter types whose evaluator is registered here) into a Chain checked by
// the route-policy library (policy.CheckChain) and run in process over the
// lazy BGP view. A member answers pass or reject and the set fields it
// changes; the run folds the sets in chain order, applies a member's on-error
// when its read fails (a malformed attribute, AC-28) or when it sets a field
// it did not declare (D-9) or when its evaluation panics (judgeMember), and
// decides the rest with the chain's final.
//
// A member may also be a filter a plugin runs (external.go): it is sent the
// fields it declared over filter-update, read through the same view, and its
// sets fold beside the in-process members' sets.

package policychain

import (
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// CodeDoctorBGPFilterFailing identifies a live filter whose on-error policy decides a route.
const CodeDoctorBGPFilterFailing = "doctor-bgp-filter-failing"

var chainLogger = slogutil.LazyLoggerWithDesc("bgp.policy.chain", "BGP policy filter chain compiler and evaluator")

// Decision is one member's verdict on one route.
type Decision uint8

const (
	DecisionUnspecified Decision = iota
	// DecisionPass passes the route to the next member with the member's sets.
	DecisionPass
	// DecisionReject stops the chain: the route is rejected.
	DecisionReject
	// DecisionWithdraw stops the chain: the route is removed, treated as
	// withdrawn on import and withdrawn toward the destination on export.
	DecisionWithdraw
	// DecisionAccept stops the chain immediately after folding the member's
	// sets and accepts the route, bypassing later members and the chain's
	// final while still applying trailing auto-default next-hop on export.
	DecisionAccept
)

// Evaluator judges one route over the view, writing the fields it changes
// into sets. It MUST NOT keep view, a Value it read, or sets past its return,
// MUST NOT block, and MUST be safe for concurrent use: several goroutines run
// one compiled chain, each with its own view. An error fails the route under
// the member's on-error, and a read wrapping policyview.ErrMalformed is the
// usual one.
type Evaluator func(view *policyview.View, sets *Sets) (Decision, error)

// EvaluatorCompiler compiles one filter instance's config subtree into its
// Evaluator. resolve answers the config of another instance the subtree names
// (a match's prefix-list), from the same policy root. It MUST NOT change any
// state: a refused verify runs it.
type EvaluatorCompiler func(name string, instance map[string]any, resolve policy.InstanceResolver) (Evaluator, error)

type evaluatorRegistration struct {
	compile EvaluatorCompiler
	onError rpc.OnErrorPolicy
}

var evaluators = struct {
	mu    sync.RWMutex
	types map[string]evaluatorRegistration
}{types: map[string]evaluatorRegistration{}}

// MustRegisterEvaluator registers the in-process BGP evaluator of a filter
// type, with the on-error policy its members take when a run fails. filterType
// MUST already declare its fields (policy.MustRegisterFilterType). A second
// registration, or an unspecified on-error, is a Ze defect and panics.
func MustRegisterEvaluator(filterType string, onError rpc.OnErrorPolicy, compile EvaluatorCompiler) {
	if compile == nil {
		panic("BUG: policychain: nil evaluator compiler for " + filterType)
	}
	if onError != rpc.OnErrorReject && onError != rpc.OnErrorAccept {
		panic("BUG: policychain: evaluator for " + filterType + " registered without an on-error policy")
	}
	evaluators.mu.Lock()
	defer evaluators.mu.Unlock()
	if _, dup := evaluators.types[filterType]; dup {
		panic("BUG: policychain: second evaluator for " + filterType)
	}
	evaluators.types[filterType] = evaluatorRegistration{compile: compile, onError: onError}
}

// HasEvaluator reports whether filterType runs in process over the BGP view.
func HasEvaluator(filterType string) bool {
	evaluators.mu.RLock()
	defer evaluators.mu.RUnlock()
	_, ok := evaluators.types[filterType]
	return ok
}

func evaluatorTypes() string {
	evaluators.mu.RLock()
	defer evaluators.mu.RUnlock()
	if len(evaluators.types) == 0 {
		return "none is registered"
	}
	return strings.Join(slices.Sorted(maps.Keys(evaluators.types)), ", ")
}

// member is one compiled chain member.
type member struct {
	name       string
	filterType string
	evaluate   Evaluator
	// statement is set for an in-process policy statement member; Chain.run
	// evaluates its ordered rules with intra-statement overlays directly.
	statement *compiledStatement
	onError   rpc.OnErrorPolicy
	// settable holds the set kinds the member may write: the ones it declared
	// (policy.InstanceSets), which policy.CheckChain already bounded by what
	// the attachment allows, and the per-route intents its reads admit
	// (intentsOfReads). For an external member it holds what the attachment
	// allows, and its reply's sets are checked against its declaration as well.
	settable setMask
	// external is set for a filter a plugin runs; evaluate is nil then.
	external *externalMember
	// config is the instance's config subtree and resolved what its compiler
	// resolved beside it, both read-only: evaluate is compiled from them, and a
	// func cannot be compared, so sameDecisions compares these instead.
	config   map[string]any
	resolved []policy.Instance
	// readsRPKIValidation is true when this member evaluates rpki-validation-state,
	// so export chains run it in the post-egress validation pass (RFC 8893 Section 1).
	readsRPKIValidation bool
	// builtinNextHop records a compiled built-in next-hop engine step
	// (next-hop:auto, next-hop:self, next-hop:unchanged) for SameDecisions,
	// StaticNextHop, and HasAutoDefaultNextHop. Zero for non-builtin members.
	builtinNextHop NextHopIntent
}

// Chain is one compiled in-process BGP chain. Immutable after Compile, so safe
// for concurrent use; each run brings its own view and RunSets.
type Chain struct {
	attachment string
	members    []member
	final      policy.Final
	// unconfigured marks a chain compiled for a policy the operator never
	// configured (CompileUnconfigured): final is zero, and the session ends
	// the run (endFinal).
	unconfigured bool
	// hasPerPrefixStatement is true when at least one member is a compiled
	// statement whose rules read prefix, so a multi-prefix UPDATE may split
	// across rules with distinct attribute deltas.
	hasPerPrefixStatement bool
	// bases and the two readers serve Apply's increment and decrement.
	bases                Bases
	localPreference, med policyview.Reader
	// community serves the community overlay (overlayCommunity).
	community policyview.Reader
	// origin, nextHop, aigp, large and extended serve the attribute
	// overlays (overlayAttributes) and Apply's AIGP arithmetic.
	origin, nextHop, aigp, large, extended policyview.Reader
	// prefix serves the prefix overlay (overlayPrefix).
	prefix policyview.Reader
	// refused counts the routes a member failed under its on-error.
	refused atomic.Uint64
}

// Compile checks the chain's members at attachment through the route-policy
// library and compiles each instance member with its type's registered
// evaluator. An external member (Member.Plugin set) was judged against its
// plugin's declaration when the plugin declared (Stage 1), so Compile
// records it with what the attachment lets a filter set.
// A name the registry does not hold, a type with no evaluator, a field the
// attachment does not carry or allow, and a missing final are each refused by
// name. bases is what an increment or decrement of an absent attribute starts
// from (bgp defaults attribute).
func Compile(attachment string, reg *policy.Registry, members []Member, final policy.Final, bases Bases) (*Chain, error) {
	if final != policy.FinalAccept && final != policy.FinalReject {
		return nil, fmt.Errorf("%s: missing or invalid final; write filters [ NAME ]; final accept; or final deny", attachment)
	}
	return compileChain(attachment, reg, members, final, bases)
}

// CompileUnconfigured compiles the chain of a policy the operator never
// configured, whose members plugins inserted (bgp/config
// insertDeclaredFilters): it has no final, so a run that reaches the end is
// decided by the session as filterapi.UnconfiguredAccepts says (RFC 8212
// Section 3), the same answer the peer gives with no member at all.
func CompileUnconfigured(attachment string, reg *policy.Registry, members []Member, bases Bases) (*Chain, error) {
	chain, err := compileChain(attachment, reg, members, 0, bases)
	if err != nil {
		return nil, err
	}
	chain.unconfigured = true
	return chain, nil
}

// compileChain is Compile past the final's check; final is zero only for
// CompileUnconfigured, which marks the chain before any run.
func compileChain(attachment string, reg *policy.Registry, members []Member, final policy.Final, bases Bases) (*Chain, error) {
	names := make([]string, 0, len(members))
	for _, m := range members {
		if m.AutoDefault {
			if m.Plugin != "" {
				return nil, fmt.Errorf("%s: AutoDefault is valid only on built-in %q", attachment, BuiltinNextHopAuto)
			}
			if m.Name != BuiltinNextHopAuto {
				return nil, fmt.Errorf("%s: AutoDefault is valid only on built-in %q", attachment, BuiltinNextHopAuto)
			}
		}
		if m.Plugin != "" {
			continue
		}
		if _, builtin := BuiltinNextHopMode(m.Name); builtin {
			continue
		}
		names = append(names, m.Name)
	}
	if err := policy.CheckChain(attachment, reg, names); err != nil {
		return nil, err
	}
	chain := &Chain{attachment: attachment, members: make([]member, 0, len(members)), final: final, bases: bases}
	var err error
	if chain.localPreference, err = policyview.ReaderFor(policy.FieldLocalPreference); err != nil {
		return nil, fmt.Errorf("BUG: policychain: %w", err)
	}
	if chain.med, err = policyview.ReaderFor(policy.FieldMED); err != nil {
		return nil, fmt.Errorf("BUG: policychain: %w", err)
	}
	if chain.prefix, err = policyview.ReaderFor(policy.FieldPrefix); err != nil {
		return nil, fmt.Errorf("BUG: policychain: %w", err)
	}
	if chain.community, err = policyview.ReaderFor(policy.FieldCommunity); err != nil {
		return nil, fmt.Errorf("BUG: policychain: %w", err)
	}
	if err := chain.compileAttributeReaders(); err != nil {
		return nil, err
	}
	for _, m := range members {
		if m.Plugin != "" {
			reference := m.Plugin + ":" + m.Name
			chain.members = append(chain.members, member{
				name: reference, filterType: m.Plugin, settable: externalSettable(attachment, reference),
				external: &externalMember{
					plugin: m.Plugin, filter: m.Name,
					metaSettable:      metadataSettable(attachment, reference),
					numberSettable:    attributeNumbersSettable(attachment, reference, m.Plugin),
					treatmentSettable: treatmentsSettable(attachment, reference, m.Plugin),
				},
			})
			continue
		}
		if mode, builtin := BuiltinNextHopMode(m.Name); builtin {
			compiled, err := compileBuiltinNextHop(attachment, m, mode)
			if err != nil {
				return nil, err
			}
			chain.members = append(chain.members, compiled)
			continue
		}
		compiled, err := compileMember(attachment, reg, m.Name)
		if err != nil {
			return nil, err
		}
		if compiled.statement != nil && compiled.statement.perPrefix {
			chain.hasPerPrefixStatement = true
		}
		chain.members = append(chain.members, compiled)
	}
	return chain, nil
}

func compileMember(attachment string, reg *policy.Registry, name string) (member, error) {
	inst, ok := reg.Lookup(name)
	if !ok {
		return member{}, fmt.Errorf("%s: %q is not a filter defined under the %s root; define it, or name an existing one",
			attachment, name, policy.RootName)
	}
	evaluators.mu.RLock()
	registration, ok := evaluators.types[inst.Type]
	evaluators.mu.RUnlock()
	if !ok {
		return member{}, fmt.Errorf("%s filter %q (%s): the type has no in-process BGP evaluator (types that have one: %s)",
			attachment, name, inst.Type, evaluatorTypes())
	}
	sets, err := policy.InstanceSets(inst)
	if err != nil {
		return member{}, fmt.Errorf("%s: %w", attachment, err)
	}
	reads, err := policy.InstanceReads(inst)
	if err != nil {
		return member{}, fmt.Errorf("%s: %w", attachment, err)
	}
	var resolved []policy.Instance
	resolve := registryResolver(reg)
	trackingResolve := func(other, filterType string) (map[string]any, error) {
		config, resolveErr := resolve(other, filterType)
		if resolveErr == nil {
			resolved = append(resolved, policy.Instance{Name: other, Type: filterType, Config: config})
		}
		return config, resolveErr
	}
	if inst.Type == policy.StatementFilterType {
		stmt, stmtErr := compileBGPStatement(attachment, name, inst.Config, trackingResolve)
		if stmtErr != nil {
			return member{}, fmt.Errorf("%s filter %q (%s): %w", attachment, name, inst.Type, stmtErr)
		}
		return member{name: name, filterType: inst.Type, statement: stmt, onError: registration.onError,
			settable: maskOf(sets) | intentsOfReads(reads), config: inst.Config, resolved: resolved,
			readsRPKIValidation: slices.Contains(reads, policy.FieldRPKIValidationState)}, nil
	}
	evaluate, err := registration.compile(name, inst.Config, trackingResolve)
	if err != nil {
		return member{}, fmt.Errorf("%s filter %q (%s): %w", attachment, name, inst.Type, err)
	}
	return member{name: name, filterType: inst.Type, evaluate: evaluate, onError: registration.onError,
		settable: maskOf(sets) | intentsOfReads(reads), config: inst.Config, resolved: resolved,
		readsRPKIValidation: slices.Contains(reads, policy.FieldRPKIValidationState)}, nil
}

// sameDecisions reports whether m and other were compiled from the same instance
// and what it resolved, or name the same plugin filter under the same bounds. An
// external member's verdict is its plugin's own, so a change inside the plugin is
// invisible here.
func (m *member) sameDecisions(other *member) bool {
	if m.name != other.name || m.filterType != other.filterType {
		return false
	}
	if m.onError != other.onError || m.settable != other.settable {
		return false
	}
	if m.builtinNextHop != other.builtinNextHop {
		return false
	}
	if (m.external == nil) != (other.external == nil) {
		return false
	}
	if m.external != nil && *m.external != *other.external {
		return false
	}
	return reflect.DeepEqual(m.config, other.config) && reflect.DeepEqual(m.resolved, other.resolved)
}

// SameDecisions reports whether other was compiled from what c was. It reads no
// evaluator, which never compares equal, and not refused, a count of routes that
// says nothing of how the next one is judged and that a running chain is writing.
func (c *Chain) SameDecisions(other filterapi.LibraryChain) bool {
	chain, ok := other.(*Chain)
	if !ok {
		return false
	}
	if c == chain {
		return true
	}
	if c.final != chain.final {
		return false
	}
	if c.unconfigured != chain.unconfigured {
		return false
	}
	return c.SameMembers(chain)
}

// SameMembers reports whether other runs the members c runs, under the same
// attachment and bases, whatever final each was compiled under: SameDecisions
// without the final and without unconfigured, which only says which final the
// end of the chain reads.
func (c *Chain) SameMembers(other filterapi.LibraryChain) bool {
	chain, ok := other.(*Chain)
	if !ok {
		return false
	}
	if c == chain {
		return true
	}
	if c.attachment != chain.attachment {
		return false
	}
	if c.bases != chain.bases {
		return false
	}
	return slices.EqualFunc(c.members, chain.members, func(a, b member) bool { return a.sameDecisions(&b) })
}

// PossibleEditMembers names the active members permitted to make an applied
// change that could not be materialized. At that point a successful final
// verdict names no deciding member, and several members can have contributed.
func (c *Chain) PossibleEditMembers(folded *Sets) []string {
	var names []string
	for i := range c.members {
		m := &c.members[i]
		if m.settable&folded.written != 0 || (folded.numbersN > 0 && (m.external == nil || m.external.numberSettable != 0)) {
			names = append(names, m.name)
		}
	}
	return names
}

// NamesExternalFilter reports whether c runs filter of plugin as an external
// member. A compiled chain holds only active members (an inactive ref is never
// compiled), so an inactive ref never matches, and an in-process member, which
// has no external half, never does either.
func (c *Chain) NamesExternalFilter(plugin, filter string) bool {
	for i := range c.members {
		external := c.members[i].external
		if external == nil {
			continue
		}
		if external.plugin != plugin {
			continue
		}
		if external.filter == filter {
			return true
		}
	}
	return false
}

// ExternalFilters answers the external members of c in chain order. The caller
// owns the answer.
func (c *Chain) ExternalFilters() []filterapi.ExternalFilter {
	var filters []filterapi.ExternalFilter
	for i := range c.members {
		external := c.members[i].external
		if external == nil {
			continue
		}
		filters = append(filters, filterapi.ExternalFilter{Plugin: external.plugin, Filter: external.filter})
	}
	return filters
}

// CanAcceptEarly reports whether any member of c can return DecisionAccept and
// accept a route before the chain reaches its final disposition.
func (c *Chain) CanAcceptEarly() bool {
	if c == nil {
		return false
	}
	for i := range c.members {
		if c.members[i].statement != nil && c.members[i].statement.canAccept() {
			return true
		}
	}
	return false
}

// registryResolver answers, for a member's compiler, the config of the
// instance of filterType the member names, from the registry its chain
// compiles against. A name the registry does not hold, or holds as another
// type, is refused by name.
func registryResolver(reg *policy.Registry) policy.InstanceResolver {
	return func(name, filterType string) (map[string]any, error) {
		if cfg, ok := reg.LookupData(filterType, name); ok {
			return cfg, nil
		}
		inst, ok := reg.Lookup(name)
		if !ok {
			return nil, fmt.Errorf("%q is not a %s defined under the %s root; define policy %s %s, or name an existing one",
				name, filterType, policy.RootName, filterType, name)
		}
		if inst.Type != filterType {
			return nil, fmt.Errorf("%q is a %s, not a %s; name a %s defined under the %s root",
				name, inst.Type, filterType, filterType, policy.RootName)
		}
		return inst.Config, nil
	}
}

// OutcomeAction is the chain's verdict on one route.
type OutcomeAction uint8

const (
	OutcomeUnspecified OutcomeAction = iota
	OutcomeAccept
	OutcomeReject
	// OutcomeWithdraw removes the route: a member answered withdraw. The
	// caller MUST withdraw it (import: the announcements become withdrawals;
	// export: the route is withdrawn toward the destination) and MUST NOT read
	// it as a reject, which only stops the route.
	OutcomeWithdraw
)

// Outcome is one run's answer. Failed marks a reject that no filter decided:
// a member failed under a fail-closed on-error, so the caller drops the route
// rather than treating it as a policy reject (withdrawals stay under a final
// reject only when Failed is false). Member names the member that rejected or
// failed, empty when the final decided.
//
// Teardown is set when an external member asked the session be closed on an
// import route (NotifyCode and NotifySubcode as it answered them); the route
// is rejected. It is never set on export.
type Outcome struct {
	Action                    OutcomeAction
	Failed                    bool
	Member                    string
	Teardown                  bool
	NotifyCode, NotifySubcode uint8
}

// RunSets is the per-run scratch a caller owns beside its view: one member's
// sets and the chain's folded sets. One per goroutine, reused across runs.
type RunSets struct {
	member Sets
	folded Sets
	// communityWire holds the COMMUNITY value the overlay answers a later
	// member. Two buffers alternate, because each overlay is built from the
	// one before it. Each is bounded by the attribute plus the 16 values one
	// member adds, and keeps its storage across runs.
	communityWire [2][]byte
	communityNext uint8
	// attributes holds the values the attribute overlays answer
	// (overlayAttributes).
	attributes attributeWire
	// prefix holds the NLRI the prefix overlay answers a later member.
	prefix prefixOverlay
	// overlay journals a member until every overlay and the fold succeed.
	overlay overlayState
	// raw is the whole UPDATE body an external member's terminal rewrite
	// answered (D-4), set only when the run accepts with it (Raw).
	raw []byte
	// route is what an external member is sent beside the view; fields the
	// fields object it is sent, kept across runs.
	route  ExternalRoute
	fields []byte
	// call is the view an external member's call carries (memberView),
	// valid during that call only.
	call memberView
	// failures holds the member failures of the last live run (Failures),
	// at most one per member; its storage is kept across runs.
	failures []MemberFailure
	// stmtRoute, stmtTrace, stmtEntry, stmtSurviving, stmtDrops,
	// stmtTentative, and stmtRuleTraces are reusable scratch for in-process
	// statement evaluation. stmtRuleTraces is populated only on display runs.
	stmtRoute      MatchRoute
	stmtTrace      Sets
	stmtEntry      Sets
	stmtSurviving  Sets
	stmtDrops      [nlriSectionCount][]uint16
	stmtTentative  tentativeOverlayWire
	stmtRuleTraces []RuleTrace
	// stmtGrouped holds, by member index, each statement member's state
	// across the announced prefixes of one RunGrouped run
	// (resetGroupedStatements); its storage is kept across runs.
	stmtGrouped []groupedStatement
}

// SetRoute records what external members are sent for the next runs. The
// caller MUST clear it (SetRoute(ExternalRoute{})) before the RunSets is
// reused for another route's caller or returned to a pool, because Raw is
// borrowed.
func (r *RunSets) SetRoute(route ExternalRoute) {
	r.route = route
	if r.fields == nil {
		r.fields = make([]byte, 0, fieldsOctets)
	}
}

// Folded answers the sets the chain asked, valid until the next Run.
func (r *RunSets) Folded() *Sets { return &r.folded }

// Run judges the route view holds. view MUST have been Reset for this route;
// the caller Clears it after it has applied the folded sets. Run allocates
// nothing on the pass and reject paths.
func (c *Chain) Run(view *policyview.View, sets *RunSets) Outcome {
	return c.run(view, sets, nil)
}

// run is Run, and Trace when record is not nil: a display-only run that hands
// record each member's step and neither counts nor logs a failure.
func (c *Chain) run(view *policyview.View, sets *RunSets, record func(MemberTrace)) Outcome {
	sets.folded.Reset()
	sets.prefix.receivedSet = false
	sets.raw = nil
	clear(sets.failures) // drop the last run's errors before reusing the storage
	sets.failures = sets.failures[:0]
	for i := range c.members {
		m := &c.members[i]
		if sets.route.Readvertise && !c.readvertiseRuns(m, &sets.route) {
			continue
		}
		if sets.route.SkipReadvertise && c.readvertiseRuns(m, &sets.route) {
			continue
		}
		if sets.route.JudgeFinal && !c.judgesFinalRuns(m, &sets.route) {
			continue
		}
		if sets.route.SkipRPKIValidation && m.readsRPKIValidation {
			continue
		}
		if sets.route.JudgeRPKIValidation && !m.readsRPKIValidation {
			continue
		}
		if m.statement != nil {
			outcome, stop := c.runStatementMember(m, view, sets, record)
			if stop {
				return outcome
			}
			continue
		}
		sets.member.Reset()
		sets.member.display = record != nil
		sets.member.route = &sets.route
		decision, verdict, onError, err := c.judgeMember(m, view, sets, record)
		if m.external != nil {
			if err == nil && verdict.teardown && sets.route.Direction == directionImport {
				traceStep(record, m, TraceReject, nil, nil)
				return Outcome{Action: OutcomeReject, Member: m.name, Teardown: true,
					NotifyCode: verdict.notifyCode, NotifySubcode: verdict.notifySub}
			}
			if err == nil && verdict.raw != nil {
				// A raw answer is built from the route as the chain received it, so
				// it discards what this pass's earlier members set and, on a pass
				// over a rewritten body, the rewrite itself. Mode-only next-hop
				// intents (next-hop:self/unchanged/auto) are deferred until after
				// the raw override (D-3) and are preserved.
				if sets.folded.allowsRawOverride(sets.route.Direction) && !sets.route.BodyRewritten {
					return c.rawOutcome(i, m, verdict.raw, view, sets, record)
				}
				err = errExternalRawAfterSets
			}
		}
		// An external member's reply was judged set by set against its
		// declaration, its reads' intents and the attachment
		// (applyExternalSets), so only an in-process member's writes are
		// checked here.
		if err == nil && m.external == nil {
			err = m.refuseUndeclared(&sets.member)
		}
		if err == nil {
			err = decisionError(decision)
		}
		if err != nil {
			if c.failure(m, onError, err, sets, record) {
				return Outcome{Action: OutcomeReject, Failed: true, Member: m.name}
			}
			continue // fail-open: the member passes, and none of its sets apply
		}
		if decision == DecisionReject {
			traceStep(record, m, TraceReject, nil, nil)
			return Outcome{Action: OutcomeReject, Member: m.name}
		}
		if decision == DecisionWithdraw {
			sets.folded.Reset()
			traceStep(record, m, TraceWithdraw, nil, nil)
			return Outcome{Action: OutcomeWithdraw, Member: m.name}
		}
		if err := c.applyMemberOverlays(view, sets); err != nil {
			if c.failure(m, onError, err, sets, record) {
				return Outcome{Action: OutcomeReject, Failed: true, Member: m.name}
			}
			continue // fail-open: none of the member's sets apply
		}
		traceStep(record, m, TracePass, nil, &sets.member)
		if decision == DecisionAccept {
			if view.Session().IsExport() {
				if !view.Session().ExportKind().Known() {
					sets.folded.Reset()
					return Outcome{Action: OutcomeReject}
				}
			}
			if c.shouldFoldAutoDefaultNextHop(&sets.route) {
				sets.folded.nextHop = foldNextHopIntent(sets.folded.nextHop, NextHopIntent{
					Mode:        NextHopModeAuto,
					AutoDefault: true,
				})
				sets.folded.written |= setKindNextHop.bit()
			}
			return Outcome{Action: OutcomeAccept, Member: m.name}
		}
	}
	if sets.route.Readvertise {
		return Outcome{Action: OutcomeAccept}
	}
	if sets.route.JudgeFinal {
		return Outcome{Action: OutcomeAccept}
	}
	if sets.route.SkipRPKIValidation {
		return Outcome{Action: OutcomeAccept}
	}
	if sets.route.JudgeRPKIValidation && sets.route.PriorAccept {
		return Outcome{Action: OutcomeAccept}
	}
	switch c.endFinal(view) {
	case policy.FinalAccept:
		return Outcome{Action: OutcomeAccept}
	case policy.FinalReject:
		sets.folded.Reset()
		return Outcome{Action: OutcomeReject}
	}
	// Compile accepts only a verified final; anything else is a Ze defect,
	// and the run fails closed on it.
	return Outcome{Action: OutcomeReject, Failed: true}
}

// errMemberPanic is wrapped when a member's evaluation panicked.
var errMemberPanic = errors.New("panicked")

// judgeMember runs one member: its in-process evaluator, or its plugin's
// filter through judgeExternal. It answers the member's decision, an external
// member's verdict, the on-error that decides a failure, and the failure.
//
// A panic during the member's evaluation is a Ze defect (an evaluator, or the
// code that reads a plugin's reply), never a verdict. The member runs on the
// goroutine of the session or forward worker that judges the route, so the
// panic is recovered here and answered as the member's failure: the run then
// treats it as it treats a failed plugin call, under the member's on-error,
// and none of the member's sets apply. An external member that panics fails
// closed (on-error reject): its declared on-error is not known at that point.
// A live run (record nil) logs the stack; a display-only run does not log.
func (c *Chain) judgeMember(m *member, view *policyview.View, sets *RunSets, record func(MemberTrace)) (decision Decision, verdict externalVerdict, onError rpc.OnErrorPolicy, err error) {
	onError = m.onError
	if m.external != nil {
		onError = rpc.OnErrorReject
	}
	defer func() {
		recovered := recover()
		if recovered == nil {
			return
		}
		if record == nil {
			chainLogger().Error("policy filter panicked, failing it under its on-error",
				"code", CodeDoctorBGPFilterFailing, "fix", "ze show doctor",
				"attachment", c.attachment, "filter", m.name, "type", m.filterType,
				"panic", recovered, "stack", string(debug.Stack()))
		}
		decision, verdict = DecisionUnspecified, externalVerdict{}
		err = fmt.Errorf("%w: %v", errMemberPanic, recovered)
	}()
	if m.external != nil {
		verdict, onError, err = c.judgeExternal(m, view, sets)
		return verdict.decision, verdict, onError, err
	}
	if m.builtinNextHop.Mode != NextHopModeUnspecified {
		if nhErr := sets.member.NextHopMode(m.builtinNextHop.Mode, m.builtinNextHop.AutoDefault); nhErr != nil {
			return DecisionUnspecified, externalVerdict{}, onError, nhErr
		}
		return DecisionPass, externalVerdict{}, onError, nil
	}
	decision, err = m.evaluate(view, &sets.member)
	return decision, externalVerdict{}, onError, err
}

// readvertiseRuns reports whether m runs on the stale readvertise rail: an
// external member whose plugin's declaration opts in. An in-process member and
// a filter that does not opt in are passed over. A member whose declaration
// cannot be read (no caller, or its plugin has gone) runs, and fails under
// judgeExternal: whether it would have opted in is unknown, and the filter it
// stands for may be the one that withholds the stale route (RFC 9494 Section
// 4.3), so the rail fails closed rather than skip it.
func (c *Chain) readvertiseRuns(m *member, route *ExternalRoute) bool {
	if m.external == nil {
		return false
	}
	if route.Caller == nil {
		return true
	}
	decl, ok := route.Caller.FilterDeclaration(m.external.plugin, m.external.filter)
	if !ok {
		return true
	}
	return decl.Readvertise
}

// Readvertises reports whether a run of the stale readvertise rail would run
// any member of the chain through caller: the reactor takes the rail only for
// a destination whose export chain holds such a member.
func (c *Chain) Readvertises(caller ExternalCaller) bool {
	route := ExternalRoute{Caller: caller}
	for i := range c.members {
		if c.readvertiseRuns(&c.members[i], &route) {
			return true
		}
	}
	return false
}

// judgesFinalRuns reports whether m runs on a pass over a body the chain rewrote:
// an external member whose plugin's declaration asks for it. A member whose
// declaration cannot be read runs, and fails under judgeExternal, for the reason
// readvertiseRuns gives.
func (c *Chain) judgesFinalRuns(m *member, route *ExternalRoute) bool {
	if m.external == nil {
		return false
	}
	if route.Caller == nil {
		return true
	}
	decl, ok := route.Caller.FilterDeclaration(m.external.plugin, m.external.filter)
	// refuse-by-default: guards Chain.HoldsFinalJudge -- an undeclared external filter is assumed to judge the final body so final-judge guards never silently skip it
	if !ok {
		return true
	}
	return decl.JudgesFinal
}

// HoldsFinalJudge reports whether a pass over a rewritten body would run any member
// of the chain through caller.
func (c *Chain) HoldsFinalJudge(caller ExternalCaller) bool {
	route := ExternalRoute{Caller: caller}
	for i := range c.members {
		if c.judgesFinalRuns(&c.members[i], &route) {
			return true
		}
	}
	return false
}

// HoldsRPKIValidation reports whether any member in the chain evaluates
// rpki-validation-state so export chains defer those members to run after all
// non-validating egress policy and configuration (RFC 8893 Section 1).
func (c *Chain) HoldsRPKIValidation() bool {
	for i := range c.members {
		if c.members[i].readsRPKIValidation {
			return true
		}
	}
	return false
}

// RailEndsOnFinalJudge reports whether a run of the stale readvertise rail already
// gives the chain's final judge the last look: the rail runs one member, that member
// is the chain's only final judge, so nothing ran behind it and no pass is owed.
func (c *Chain) RailEndsOnFinalJudge(caller ExternalCaller) bool {
	route := ExternalRoute{Caller: caller}
	rail, judges, both := 0, 0, 0
	for i := range c.members {
		onRail, judge := c.readvertiseRuns(&c.members[i], &route), c.judgesFinalRuns(&c.members[i], &route)
		if onRail {
			rail++
		}
		if judge {
			judges++
		}
		if onRail && judge {
			both++
		}
	}
	return rail == 1 && judges == 1 && both == 1
}

// endFinal answers the final that decides a run reaching the end of the
// chain. An export without recorded kind cannot accept, including through a
// configured final. An unconfigured chain reads this run's direction and kind
// (RFC 8212 Section 3, policyview.Session.UnconfiguredAccepts).
func (c *Chain) endFinal(view *policyview.View) policy.Final {
	session := view.Session()
	if session.IsExport() {
		if !session.ExportKind().Known() {
			return policy.FinalReject
		}
	}
	if !c.unconfigured {
		return c.final
	}
	if session.UnconfiguredAccepts() {
		return policy.FinalAccept
	}
	return policy.FinalReject
}

// Raw answers the whole UPDATE body the last run accepted with, nil when no
// member rewrote it. The caller sends it in place of the received body and
// applies no sets; it is valid until the next run.
func (s *RunSets) Raw() []byte { return s.raw }

// rawOutcome ends the run on a member's whole-body rewrite: later members
// are not judged, and the chain's final still decides the route.
// A display-only run records the member's step as TraceRewrite, with the body
// it answered, before the final decides.
func (c *Chain) rawOutcome(index int, m *member, raw []byte, view *policyview.View, sets *RunSets, record func(MemberTrace)) Outcome {
	traceRewrite(record, m, raw)
	switch c.endFinal(view) {
	case policy.FinalAccept:
		if view.Session().IsExport() {
			for j := index + 1; j < len(c.members); j++ {
				nh := c.members[j].builtinNextHop
				if nh.Mode == NextHopModeUnspecified {
					continue
				}
				if nh.AutoDefault {
					continue
				}
				sets.folded.nextHop = foldNextHopIntent(sets.folded.nextHop, nh)
				sets.folded.written |= setKindNextHop.bit()
				sets.folded.nextHopAfterRaw = true
			}
		}
		sets.raw = raw
		return Outcome{Action: OutcomeAccept}
	case policy.FinalReject:
		sets.folded.Reset()
		return Outcome{Action: OutcomeReject}
	}
	return Outcome{Action: OutcomeReject, Failed: true}
}

// overlayNumeric resolves the member's numeric sets against what the view
// answers now (the route's value, or an earlier member's set), records each
// as a plain set, and overlays the view so a later member reads it
// (read-after-set). An increment or decrement of an absent attribute starts
// from the chain's base.
func (c *Chain) overlayNumeric(view *policyview.View, member *Sets) error {
	if member.written&setKindLocalPreference.bit() != 0 {
		value, err := resolveOnView(view, c.localPreference, member.localPreference, c.bases.LocalPreference)
		if err != nil {
			return fmt.Errorf("local-preference: %w", err)
		}
		member.localPreference = numericSet{replace: true, base: value}
		if err := view.SetNumber(c.localPreference, uint64(value)); err != nil {
			return fmt.Errorf("local-preference: %w", err)
		}
	}
	if member.written&setKindMED.bit() != 0 && member.med.remove {
		return c.overlayMEDRemove(view, member)
	}
	if member.written&setKindMED.bit() != 0 {
		value, err := resolveOnView(view, c.med, member.med, c.bases.MED)
		if err != nil {
			return fmt.Errorf("med: %w", err)
		}
		member.med = numericSet{replace: true, base: value}
		if err := view.SetNumber(c.med, uint64(value)); err != nil {
			return fmt.Errorf("med: %w", err)
		}
	}
	return nil
}

// overlayMEDRemove overlays the view with the member's MULTI_EXIT_DISC
// removal. A route with no MULTI_EXIT_DISC at this point, neither received
// nor set by an earlier member, has nothing to remove, and the removal is
// forgotten so the route is not rebuilt for an octet that is not there.
func (c *Chain) overlayMEDRemove(view *policyview.View, member *Sets) error {
	_, present, err := numberOf(view, c.med)
	if err != nil {
		return fmt.Errorf("med: %w", err)
	}
	if !present {
		member.written &^= setKindMED.bit()
		member.med = numericSet{}
		return nil
	}
	if err := view.SetWire(c.med, nil); err != nil {
		return fmt.Errorf("med: %w", err)
	}
	return nil
}

// applyMemberOverlays transactionally applies sets.member's overlays onto view
// and merges sets.member into sets.folded. On any error, view and scratch
// buffers are rolled back and sets.folded stays unchanged.
func (c *Chain) applyMemberOverlays(view *policyview.View, sets *RunSets) error {
	sets.overlay.begin(view, sets)
	err := c.overlayNumeric(view, &sets.member)
	if err == nil {
		err = c.overlayCommunity(view, sets)
	}
	if err == nil {
		err = c.overlayAttributes(view, sets)
	}
	if err == nil {
		err = c.overlayPrefix(view, sets)
	}
	if err == nil {
		err = overlayAttributeNumbers(view, &sets.member)
	}
	if err == nil {
		err = metadataWritable(view, &sets.member)
	}
	if err == nil {
		err = sets.folded.merge(&sets.member)
	}
	sets.overlay.end(view, sets, err == nil)
	if err == nil {
		writeMetadata(view, &sets.member)
	}
	return err
}

// overlayCommunity overlays the view's COMMUNITY with what the member's adds
// and removes make of it, so a later member reads the set value
// (read-after-set). The value is what the COMMUNITY handler writes for the
// same operations: the current values no remove names, in order, then the
// additions. It runs only for a member that changed communities, so a chain
// whose members set none reads the wire bytes and allocates nothing.
func (c *Chain) overlayCommunity(view *policyview.View, sets *RunSets) error {
	return c.overlayCommunityInto(view, &sets.member, &sets.communityWire, &sets.communityNext)
}

func (c *Chain) overlayCommunityInto(view *policyview.View, member *Sets, bufs *[2][]byte, next *uint8) error {
	if member.written&setKindCommunity.bit() == 0 {
		return nil
	}
	current, err := view.Read(c.community)
	if err != nil {
		return fmt.Errorf("community: %w", err)
	}
	buf := &bufs[*next]
	*next ^= 1
	out := (*buf)[:0]
	wire := current.Wire()
	// RFC 1997: "The attribute consists of a set of four octet values, each of which specify a community."
	for i := 0; i+4 <= len(wire); i += 4 {
		if !member.removesCommunity(binary.BigEndian.Uint32(wire[i:])) {
			out = append(out, wire[i:i+4]...)
		}
	}
	for _, community := range member.communityAdd[:member.communityAddN] {
		out = binary.BigEndian.AppendUint32(out, community)
	}
	*buf = out
	if err := view.SetWire(c.community, out); err != nil {
		return fmt.Errorf("community: %w", err)
	}
	return nil
}

// resolveOnView answers the value set gives the field reader reads.
func resolveOnView(view *policyview.View, reader policyview.Reader, set numericSet, base uint32) (uint32, error) {
	current, present, err := numberOf(view, reader)
	if err != nil {
		return 0, err
	}
	return set.resolve(current, present, base, true)
}

// Refused answers how many routes a member of this chain failed.
func (c *Chain) Refused() uint64 { return c.refused.Load() }

// errUndeclaredSet is wrapped when a member writes a field it did not declare.
var errUndeclaredSet = errors.New("sets a field the filter did not declare")

// refuseUndeclared fails a member whose writes leave its declared sets (D-9):
// none of that route's sets apply.
func (m *member) refuseUndeclared(sets *Sets) error {
	extra := sets.written &^ m.settable
	if extra == 0 {
		return nil
	}
	for kind := setKindLocalPreference; kind < setKindCount; kind++ {
		if extra&kind.bit() != 0 {
			return fmt.Errorf("%w: %s", errUndeclaredSet, setKindFields[kind])
		}
	}
	return errUndeclaredSet
}

func decisionError(decision Decision) error {
	switch decision {
	case DecisionPass, DecisionReject, DecisionWithdraw, DecisionAccept:
		return nil
	case DecisionUnspecified:
	}
	return fmt.Errorf("BUG: evaluator answered decision %d, not pass, reject, withdraw or accept", decision)
}

func (c *Chain) shouldFoldAutoDefaultNextHop(route *ExternalRoute) bool {
	if !c.HasAutoDefaultNextHop() {
		return false
	}
	if route.Readvertise {
		return false
	}
	if route.JudgeFinal {
		return false
	}
	if route.JudgeRPKIValidation {
		return false
	}
	return true
}

// failure answers whether a member failure rejects the route (fail-closed)
// rather than passing it on (fail-open). A live run (record nil) counts it
// and records it in sets for the caller to log; a display-only run hands it
// to record instead.
func (c *Chain) failure(m *member, onError rpc.OnErrorPolicy, err error, sets *RunSets, record func(MemberTrace)) bool {
	closed := onError != rpc.OnErrorAccept
	if record != nil {
		step := TraceFailOpen
		if closed {
			step = TraceFailClosed
		}
		traceStep(record, m, step, err, nil)
		return closed
	}
	c.refused.Add(1)
	countSetRefusal(m.name, err)
	// The caller logs it (RunSets.Failures): only the caller knows which
	// session's route failed, and a line without it names no session.
	sets.failures = append(sets.failures, MemberFailure{Attachment: c.attachment, Filter: m.name,
		Type: m.filterType, OnError: onError, Err: err})
	return closed
}

// MemberFailure is one member failure a live run met: the member, the
// on-error that decided the route, and why it failed. A run that rejects on
// it (on-error reject) ends with it; a fail-open run may hold several.
type MemberFailure struct {
	Attachment string
	Filter     string
	Type       string
	OnError    rpc.OnErrorPolicy
	Err        error
}

// Failures answers the member failures the last live Run met, in chain
// order, valid until the next Run. The chain counts each one (Chain.Refused)
// and logs none, so the caller MUST log each with the session it judged the
// route for. A display-only run (Trace) records none.
func (r *RunSets) Failures() []MemberFailure { return r.failures }

// directionImport is the direction an ExternalRoute names for a received
// route, the only one on which a teardown is honored.
const directionImport = "import"
