// Design: docs/architecture/core-design.md -- in-process BGP policy statement and inline prefix condition
// Related: statement_ops.go -- BGP statement rule operations and inline community matchers
// Related: register.go -- registers BGP statement extensions and evaluators at init
// Related: chain.go -- DecisionAccept, Chain.run, and member compilation

package policychain

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/netip"
	"runtime/debug"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var stmtFilterLog = slogutil.LazyLogger("bgp.filter")

const (
	stmtKeyName    = "name"
	stmtKeyRule    = "rule"
	stmtKeyDefault = "default"
	stmtKeyWhen    = "when"
	stmtKeyAction  = "action"
)

// tentativeOverlayWire holds ring buffers used during tentative per-prefix
// multi-prefix statement evaluation so earlier members' overlaid slices in
// RunSets are never overwritten before EndOverlay(false) restores them.
type tentativeOverlayWire struct {
	comm     [2][]byte
	commNext uint8
	attr     attributeWire
}

// compiledStatement is one compiled policy statement for BGP policychain.
// Immutable after compileBGPStatement, so safe for concurrent use.
type compiledStatement struct {
	name        string
	rules       []compiledBGPRule
	stmtDefault policy.StatementDefault
	perPrefix   bool
	hasOps      bool
	prefix      policyview.Reader
	reports     []boundReport
}

// canAccept reports whether any rule or the statement default can return
// DecisionAccept.
func (s *compiledStatement) canAccept() bool {
	if s == nil {
		return false
	}
	if s.stmtDefault == policy.StatementDefaultAccept {
		return true
	}
	for i := range s.rules {
		if s.rules[i].action == policy.StatementActionAccept {
			return true
		}
	}
	return false
}

// compiledBGPRule is one ordered rule in a compiledStatement.
type compiledBGPRule struct {
	name              string
	when              *policy.Match[MatchRoute]
	inlineCommunities []inlineCommunityGroup
	ops               compiledRuleOps
	hasOps            bool
	readsPrefix       bool
	action            policy.StatementAction
}

// matches reports whether route satisfies every condition in r. It allocates
// nothing and fails closed on any malformed attribute read.
func (r *compiledBGPRule) matches(route *MatchRoute) (bool, error) {
	for i := range r.inlineCommunities {
		ok, err := r.inlineCommunities[i].matches(route.View)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
	}
	if r.when != nil {
		return r.when.Matches(route)
	}
	return true, nil
}

// registerBGPStatement registers BGP-only statement `when` and operation
// (`set`, `del`, `increment`, `decrement`) fields into policy's statement
// registry, registers the BGP statement evaluator, and wires the inline prefix
// condition into MatchConditions.
func registerBGPStatement() {
	// Inline BGP community conditions under `statement { rule { when { ... } } }`.
	policy.MustRegisterStatementWhenField(stmtAttrCommunity, []policy.Field{policy.FieldCommunity})
	policy.MustRegisterStatementWhenField(stmtAttrLargeCommunity, []policy.Field{policy.FieldLargeCommunity})
	policy.MustRegisterStatementWhenField(stmtAttrExtCommunity, []policy.Field{policy.FieldExtendedCommunity})

	// BGP `set`, `del`, `increment`, and `decrement` leaves under statement rules.
	for _, entry := range []struct {
		op    string
		leaf  string
		field policy.Field
	}{
		{policy.StatementOpSet, stmtAttrLocalPref, policy.FieldLocalPreference},
		{policy.StatementOpSet, stmtAttrMED, policy.FieldMED},
		{policy.StatementOpSet, stmtAttrOrigin, policy.FieldOrigin},
		{policy.StatementOpSet, stmtAttrNextHop, policy.FieldNextHop},
		{policy.StatementOpSet, stmtAttrASPathPrepend, policy.FieldASPath},
		{policy.StatementOpSet, stmtLeafCommAdd, policy.FieldCommunity},
		{policy.StatementOpSet, stmtLeafCommRemove, policy.FieldCommunity},
		{policy.StatementOpSet, stmtLeafLargeCommAdd, policy.FieldLargeCommunity},
		{policy.StatementOpSet, stmtLeafLargeCommRemove, policy.FieldLargeCommunity},
		{policy.StatementOpSet, stmtLeafExtCommAdd, policy.FieldExtendedCommunity},
		{policy.StatementOpSet, stmtLeafExtCommRemove, policy.FieldExtendedCommunity},
		{policy.StatementOpDel, stmtAttrMED, policy.FieldMED},
		{policy.StatementOpIncrement, stmtAttrLocalPref, policy.FieldLocalPreference},
		{policy.StatementOpIncrement, stmtAttrMED, policy.FieldMED},
		{policy.StatementOpIncrement, stmtAttrAIGP, policy.FieldAIGP},
		{policy.StatementOpDecrement, stmtAttrLocalPref, policy.FieldLocalPreference},
		{policy.StatementOpDecrement, stmtAttrMED, policy.FieldMED},
		{policy.StatementOpDecrement, stmtAttrAIGP, policy.FieldAIGP},
	} {
		policy.MustRegisterStatementOperationField(entry.op, entry.leaf, entry.field)
	}

	MustRegisterEvaluator(policy.StatementFilterType, rpc.OnErrorReject, compileBGPStatementEvaluator)
	MatchConditions.MustAdd(policy.PrefixCondition, compileBGPPrefixCondition)
}

// compileBGPStatementEvaluator satisfies EvaluatorCompiler so HasEvaluator
// recognizes StatementFilterType. Chain compilation calls compileBGPStatement
// directly with the attachment context so Chain.run can drive intra-statement
// overlays without heap allocations.
func compileBGPStatementEvaluator(name string, instance map[string]any, resolve policy.InstanceResolver) (Evaluator, error) {
	stmt, err := compileBGPStatement("", name, instance, resolve)
	if err != nil {
		return nil, err
	}
	return func(view *policyview.View, sets *Sets) (Decision, error) {
		sets.matchRoute = MatchRoute{View: view}
		defer func() { sets.matchRoute = MatchRoute{} }()
		for i := range stmt.rules {
			rule := &stmt.rules[i]
			matched, matchErr := rule.matches(&sets.matchRoute)
			if matchErr != nil {
				return DecisionUnspecified, matchErr
			}
			if !matched {
				continue
			}
			if rule.hasOps {
				if applyErr := rule.ops.applyTo(sets); applyErr != nil {
					return DecisionUnspecified, applyErr
				}
			}
			switch rule.action {
			case policy.StatementActionAccept:
				return DecisionAccept, nil
			case policy.StatementActionDeny:
				return DecisionReject, nil
			case policy.StatementActionNext:
				continue
			case policy.StatementActionContinue:
				return DecisionPass, nil
			case policy.StatementActionUnspecified:
				return DecisionUnspecified, errors.New("BUG: policychain: unspecified compiled statement rule action")
			default:
				panic("BUG: policychain: unknown compiled statement rule action")
			}
		}
		return statementDefaultDecision(stmt.stmtDefault), nil
	}, nil
}

// compileBGPStatement compiles one policy statement instance for attachment.
func compileBGPStatement(attachment, name string, instance map[string]any, resolve policy.InstanceResolver) (*compiledStatement, error) {
	ruleOrderKey := configorder.OrderKey(stmtKeyRule)
	for _, key := range slices.Sorted(maps.Keys(instance)) {
		switch key {
		case stmtKeyName, stmtKeyRule, stmtKeyDefault, ruleOrderKey:
		default:
			return nil, fmt.Errorf("statement %q: unknown key %q; use rule or default", name, key)
		}
	}

	stmtDefault, err := policy.ParseStatementDefault(instance[stmtKeyDefault])
	if err != nil {
		return nil, fmt.Errorf("statement %q: %w", name, err)
	}

	entries, err := configorder.Entries(instance, stmtKeyRule, stmtKeyName)
	if err != nil {
		return nil, fmt.Errorf("statement %q: %w", name, err)
	}

	prefixReader, err := policyview.ReaderFor(policy.FieldPrefix)
	if err != nil {
		return nil, fmt.Errorf("BUG: policychain: %w", err)
	}

	stmt := &compiledStatement{
		name:        name,
		rules:       make([]compiledBGPRule, 0, len(entries)),
		stmtDefault: stmtDefault,
		prefix:      prefixReader,
	}

	for _, entry := range entries {
		rule, ruleReports, ruleErr := compileBGPStatementRule(attachment, name, entry.Key, entry.Map, resolve)
		if ruleErr != nil {
			return nil, ruleErr
		}
		if rule.readsPrefix {
			stmt.perPrefix = true
		}
		if rule.hasOps {
			stmt.hasOps = true
		}
		stmt.rules = append(stmt.rules, rule)
		stmt.reports = append(stmt.reports, ruleReports...)
	}

	return stmt, nil
}

func compileBGPStatementRule(attachment, stmtName, ruleName string, ruleCfg map[string]any, resolve policy.InstanceResolver) (compiledBGPRule, []boundReport, error) {
	for _, key := range slices.Sorted(maps.Keys(ruleCfg)) {
		switch key {
		case stmtKeyName, stmtKeyWhen, policy.StatementOpSet, policy.StatementOpDel,
			policy.StatementOpIncrement, policy.StatementOpDecrement, stmtKeyAction:
		default:
			return compiledBGPRule{}, nil, fmt.Errorf(
				"statement %q rule %q: unknown key %q; use when, set, del, increment, decrement, or action",
				stmtName, ruleName, key)
		}
	}

	var cond *policy.Match[MatchRoute]
	var inlineComms []inlineCommunityGroup
	var reports []boundReport
	readsPrefix := false
	if rawWhen, present := ruleCfg[stmtKeyWhen]; present && rawWhen != nil {
		whenCfg, ok := rawWhen.(map[string]any)
		if !ok {
			return compiledBGPRule{}, nil, fmt.Errorf(
				"statement %q rule %q: when is %T, want a condition container",
				stmtName, ruleName, rawWhen)
		}
		var filteredWhen map[string]any
		var err error
		inlineComms, filteredWhen, err = parseInlineCommunities(stmtName, ruleName, whenCfg)
		if err != nil {
			return compiledBGPRule{}, nil, err
		}
		if len(filteredWhen) > 0 {
			compiled, err := policy.CompileWhen(MatchConditions, filteredWhen, resolve)
			if err != nil {
				return compiledBGPRule{}, nil, fmt.Errorf("statement %q rule %q: %w", stmtName, ruleName, err)
			}
			if compiled.Named() {
				cond = compiled
			}
			readsPrefix = slices.Contains(policy.MatchFields(filteredWhen, false), policy.FieldPrefix)
			reports, err = compileMatchReports(filteredWhen, resolve)
			if err != nil {
				return compiledBGPRule{}, nil, fmt.Errorf("statement %q rule %q: %w", stmtName, ruleName, err)
			}
		}
	}

	ops, hasOps, err := compileStatementRuleOps(attachment, stmtName, ruleName, ruleCfg)
	if err != nil {
		return compiledBGPRule{}, nil, err
	}

	action, err := policy.ParseStatementAction(ruleCfg[stmtKeyAction])
	if err != nil {
		return compiledBGPRule{}, nil, fmt.Errorf("statement %q rule %q: %w", stmtName, ruleName, err)
	}

	return compiledBGPRule{
		name:              ruleName,
		when:              cond,
		inlineCommunities: inlineComms,
		ops:               ops,
		hasOps:            hasOps,
		readsPrefix:       readsPrefix,
		action:            action,
	}, reports, nil
}

// statementDefaultDecision maps a compiled statement default into a member Decision.
func statementDefaultDecision(d policy.StatementDefault) Decision {
	switch d {
	case policy.StatementDefaultContinue:
		return DecisionPass
	case policy.StatementDefaultAccept:
		return DecisionAccept
	case policy.StatementDefaultDeny:
		return DecisionReject
	case policy.StatementDefaultUnspecified:
		return DecisionUnspecified
	default:
		panic("BUG: policychain: unknown compiled statement default")
	}
}

// runStatementMember executes one statement member in Chain.run with panic
// recovery, intra-statement overlays, and post-policy accept invariants.
// Returns (outcome, true) when the chain terminates, or (zero, false) to
// continue to the next member.
func (c *Chain) runStatementMember(m *member, view *policyview.View, sets *RunSets, record func(MemberTrace)) (outcome Outcome, stop bool) {
	var decision Decision
	var err error
	if record != nil {
		sets.stmtTrace.Reset()
		sets.stmtRuleTraces = sets.stmtRuleTraces[:0]
	}
	func() {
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
			decision = DecisionUnspecified
			err = fmt.Errorf("%w: %v", errMemberPanic, recovered)
		}()
		decision, err = c.runStatement(m, view, sets, record != nil)
	}()
	sets.stmtRoute = MatchRoute{} // view MUST NOT outlive the run

	if err == nil {
		err = decisionError(decision)
	}
	if err != nil {
		if c.failure(m, m.onError, err, sets, record) {
			sets.folded.Reset()
			return Outcome{Action: OutcomeReject, Failed: true, Member: m.name}, true
		}
		return Outcome{}, false
	}

	switch decision {
	case DecisionReject:
		sets.folded.Reset()
		traceStatementStep(record, m, TraceReject, nil, sets.stmtRuleTraces)
		return Outcome{Action: OutcomeReject, Member: m.name}, true
	case DecisionWithdraw:
		sets.folded.Reset()
		traceStatementStep(record, m, TraceWithdraw, nil, sets.stmtRuleTraces)
		return Outcome{Action: OutcomeWithdraw, Member: m.name}, true
	case DecisionPass:
		if record != nil {
			traceStatementStep(record, m, TracePass, &sets.stmtTrace, sets.stmtRuleTraces)
		}
		return Outcome{}, false
	case DecisionAccept:
		if record != nil {
			traceStatementStep(record, m, TracePass, &sets.stmtTrace, sets.stmtRuleTraces)
		}
		if view.Session().IsExport() {
			if !view.Session().ExportKind().Known() {
				sets.folded.Reset()
				return Outcome{Action: OutcomeReject}, true
			}
		}
		if c.shouldFoldAutoDefaultNextHop(&sets.route) {
			sets.folded.nextHop = foldNextHopIntent(sets.folded.nextHop, NextHopIntent{
				Mode:        NextHopModeAuto,
				AutoDefault: true,
			})
			sets.folded.written |= setKindNextHop.bit()
		}
		return Outcome{Action: OutcomeAccept, Member: m.name}, true
	case DecisionUnspecified:
	}
	return Outcome{Action: OutcomeReject, Failed: true, Member: m.name}, true
}

func (c *Chain) runStatement(m *member, view *policyview.View, sets *RunSets, display bool) (Decision, error) {
	stmt := m.statement
	if !stmt.perPrefix {
		dec, err := c.runStatementDirect(m, stmt, view, sets, netip.Prefix{}, display)
		if err == nil && stmt.reporting(display) {
			stmt.report(&sets.stmtRoute, sets, dec, 0, 0, nil)
		}
		return dec, err
	}
	return c.runStatementPerPrefix(m, stmt, view, sets, display)
}

func ruleReportsRefusal(ruleAction policy.StatementAction, stmtDefault policy.StatementDefault, display bool) bool {
	if display {
		return false
	}
	if ruleAction == policy.StatementActionAccept {
		return true
	}
	return ruleAction == policy.StatementActionContinue && stmtDefault == policy.StatementDefaultDeny
}

// runStatementDirect evaluates stmt's rules in order against view (and prefix
// when valid), applying each matched rule's overlay immediately onto view and
// sets.folded so subsequent `action next` rules see prior edits with zero heap
// allocations.
func (c *Chain) runStatementDirect(m *member, stmt *compiledStatement, view *policyview.View, sets *RunSets, prefix netip.Prefix, display bool) (Decision, error) {
	counted := sets.stmtRoute.counted // false at a member's start (runStatementMember clears the route)
	sets.stmtRoute = MatchRoute{View: view, Prefix: prefix, counted: counted}
	var prefixLabel string
	if display && prefix.IsValid() {
		prefixLabel = prefix.String()
	}
	for i := range stmt.rules {
		rule := &stmt.rules[i]
		sets.stmtRoute.Reports = ruleReportsRefusal(rule.action, stmt.stmtDefault, display)
		matched, err := rule.matches(&sets.stmtRoute)
		if err != nil {
			return DecisionUnspecified, err
		}
		if !matched {
			if display {
				sets.stmtRuleTraces = append(sets.stmtRuleTraces, RuleTrace{
					Statement: stmt.name,
					Rule:      rule.name,
					Matched:   false,
					Action:    rule.action.String(),
					Prefix:    prefixLabel,
				})
			}
			continue
		}
		var ruleDelta string
		if rule.hasOps {
			if err := c.applyStatementRuleOps(m, rule, view, sets, display); err != nil {
				return DecisionUnspecified, err
			}
			if display {
				ruleDelta = string(sets.member.AppendText(nil))
			}
		}
		if display {
			sets.stmtRuleTraces = append(sets.stmtRuleTraces, RuleTrace{
				Statement: stmt.name,
				Rule:      rule.name,
				Matched:   true,
				Action:    rule.action.String(),
				Delta:     ruleDelta,
				Prefix:    prefixLabel,
			})
		}
		switch rule.action {
		case policy.StatementActionAccept:
			return DecisionAccept, nil
		case policy.StatementActionDeny:
			return DecisionReject, nil
		case policy.StatementActionNext:
			continue
		case policy.StatementActionContinue:
			return DecisionPass, nil
		case policy.StatementActionUnspecified:
			return DecisionUnspecified, errors.New("BUG: policychain: unspecified statement rule action")
		default:
			panic("BUG: policychain: unknown statement rule action")
		}
	}
	if display {
		sets.stmtRuleTraces = append(sets.stmtRuleTraces, RuleTrace{
			Statement: stmt.name,
			Rule:      stmtKeyDefault,
			Matched:   true,
			Action:    stmt.stmtDefault.String(),
			Prefix:    prefixLabel,
		})
	}
	return statementDefaultDecision(stmt.stmtDefault), nil
}

func (c *Chain) applyStatementRuleOps(m *member, rule *compiledBGPRule, view *policyview.View, sets *RunSets, display bool) error {
	sets.member.Reset()
	sets.member.display = display
	sets.member.route = &sets.route
	if err := rule.ops.applyTo(&sets.member); err != nil {
		return err
	}
	if err := m.refuseUndeclared(&sets.member); err != nil {
		return err
	}
	if err := c.applyMemberOverlays(view, sets); err != nil {
		return err
	}
	if display {
		return sets.stmtTrace.merge(&sets.member)
	}
	logModifyApply(m, rule)
	return nil
}

// logModifyApply writes the modify apply line of rule, a rule of m whose
// operations applied on a live run, when the line is on. A statement that
// judges the UPDATE whole writes it once per matched rule, on the chain's
// whole-UPDATE run (applyStatementRuleOps) and on its per-prefix run
// (reportGroupedStatements, for the rules that applied on the first prefix
// the member judged) alike.
func logModifyApply(m *member, rule *compiledBGPRule) {
	if rule.ops.logDelta == "" {
		return
	}
	if lg := stmtFilterLog(); lg.Enabled(context.Background(), slog.LevelInfo) {
		lg.Info("modify apply", "filter", m.name, "rule", rule.name, "delta", rule.ops.logDelta)
	}
}

// runStatementPerPrefix evaluates a prefix-reading statement against the
// prefixes an UPDATE announces. Single-prefix UPDATEs take the direct
// zero-allocation path; multi-prefix and FlowSpec UPDATEs evaluate each entry
// with tentative overlays so rule edits never bleed across entries.
//
// A withdrawn prefix (the body Withdrawn Routes, MP_UNREACH_NLRI) is never
// judged, counted or dropped, here as on the per-prefix run (Chain.RunGrouped):
// the statement's rules read the UPDATE's path attributes, which describe the
// announced destinations only, and a withdrawal the policy dropped would leave
// the route it names in place. An UPDATE that announces nothing passes.
//
// RFC 4271 Section 4.3: "All path attributes contained in a given UPDATE message
// apply to all destinations carried in the NLRI field of the UPDATE
// message."
//
// RFC 4271 Section 9: "If the UPDATE message contains a non-empty WITHDRAWN ROUTES field,
// the previously advertised routes, whose destinations (expressed as IP
// prefixes) are contained in this field, SHALL be removed from the
// Adj-RIB-In."
func (c *Chain) runStatementPerPrefix(m *member, stmt *compiledStatement, view *policyview.View, sets *RunSets, display bool) (Decision, error) {
	announced, err := view.Read(stmt.prefix)
	if err != nil {
		return DecisionUnspecified, err
	}
	bodyNLRI := announced.Wire()
	mpReach := announced.MPReach()

	prefix, single, empty, err := singlePrefixEntry(view, bodyNLRI, mpReach)
	if err != nil {
		return DecisionUnspecified, err
	}
	if empty {
		return DecisionPass, nil
	}
	if single {
		dec, runErr := c.runStatementDirect(m, stmt, view, sets, prefix, display)
		if runErr == nil && stmt.reporting(display) {
			one := [1]netip.Prefix{prefix}
			accepted, rejected := 1, 0
			if dec == DecisionReject {
				accepted, rejected = 0, 1
			}
			stmt.report(&sets.stmtRoute, sets, dec, accepted, rejected, one[:])
		}
		return dec, runErr
	}
	return c.runStatementMultiPrefix(m, stmt, view, sets, bodyNLRI, mpReach, display)
}

// singlePrefixEntry checks whether the UPDATE announces zero entries
// (End-of-RIB, or withdrawals alone) or exactly one plain/labeled CIDR entry
// in a single announcing section. The withdrawn sections are not counted: a
// statement judges none of their entries (runStatementPerPrefix).
func singlePrefixEntry(
	view *policyview.View,
	bodyNLRI []byte,
	mpReach wireu.MPReachWire,
) (prefix netip.Prefix, single, empty bool, err error) {
	var nlri []byte
	var fam family.Family
	sections := 0

	if len(bodyNLRI) > 0 {
		sections++
		nlri, fam = bodyNLRI, family.IPv4Unicast
	}
	if mpReach != nil {
		mpBytes := mpReach.NLRIBytes()
		if len(mpBytes) > 0 {
			sections++
			nlri, fam = mpBytes, mpReach.Family()
		}
	}

	if sections == 0 {
		return netip.Prefix{}, false, true, nil
	}
	if sections != 1 {
		return netip.Prefix{}, false, false, nil
	}

	cidrFamily, labeled := isCIDRStatementSAFI(fam.SAFI)
	if !cidrFamily {
		return netip.Prefix{}, false, false, nil
	}

	addPath, err := view.AddPath(fam)
	if err != nil {
		return netip.Prefix{}, false, false, err
	}
	cursor := wireu.NewCIDRCursor(nlri, addPath)
	_, cidr, _, more := cursor.Next()
	if !more {
		if cursor.Bad() {
			return netip.Prefix{}, false, false, errors.Join(policyview.ErrMalformed, fmt.Errorf("the %s NLRI does not frame", fam))
		}
		return netip.Prefix{}, false, true, nil
	}
	_, _, _, second := cursor.Next()
	if second {
		return netip.Prefix{}, false, false, nil
	}
	if cursor.Bad() {
		return netip.Prefix{}, false, false, errors.Join(policyview.ErrMalformed, fmt.Errorf("the %s NLRI does not frame", fam))
	}

	bits, octets := int(cidr[0]), cidr[1:]
	if labeled {
		// RFC 8277 Section 2.3: an announced entry carries its label stack.
		var framed bool
		if bits, octets, framed = nlrisplit.LabeledPrefix(cidr, false); !framed {
			return netip.Prefix{}, false, false, errors.Join(policyview.ErrMalformed, errMatchLabelFraming)
		}
	}
	p, ok := cidrPrefix(bits, octets, fam.AFI == family.AFIIPv4)
	if !ok {
		return netip.Prefix{}, false, false, errors.Join(policyview.ErrMalformed, errMatchCIDRFraming)
	}
	return p, true, false, nil
}

// stmtTally is one statement's judgement over the NLRI entries of one UPDATE,
// as its decision line reads it: the entries it accepted and rejected, and,
// while the line is on (collecting), the judged entries in walk order. The
// chain's whole-UPDATE walk (multiPrefixWalk) and its per-prefix walk
// (Chain.RunGrouped) each fill one, so both write the same line. NOT safe for
// concurrent use.
type stmtTally struct {
	collecting        bool
	judged            []netip.Prefix
	accepted          int
	rejected          int
	survivingDecision Decision
}

// judge records that prefix reached the statement, in walk order.
func (t *stmtTally) judge(prefix netip.Prefix) {
	if t.collecting {
		t.judged = append(t.judged, prefix)
	}
}

// reject counts one entry the statement refused.
func (t *stmtTally) reject() { t.rejected++ }

// survive counts one entry the statement let through with dec, and answers
// whether it is the first. Survivors whose decisions differ pass.
func (t *stmtTally) survive(dec Decision) (first bool) {
	t.accepted++
	if t.accepted == 1 {
		t.survivingDecision = dec
		return true
	}
	if t.survivingDecision != dec {
		t.survivingDecision = DecisionPass
	}
	return false
}

// decision answers the statement's decision on the UPDATE: the decision its
// survivors share, reject when it refused every entry it judged, and pass
// when it judged none.
func (t *stmtTally) decision() Decision {
	if t.accepted > 0 {
		return t.survivingDecision
	}
	if t.rejected > 0 {
		return DecisionReject
	}
	return DecisionPass
}

// report writes stmt's decision line for decision over the tallied entries,
// when the line is on. route is the route the statement judged.
func (t *stmtTally) report(stmt *compiledStatement, route *MatchRoute, sets *RunSets, decision Decision) {
	if t.collecting {
		stmt.report(route, sets, decision, t.accepted, t.rejected, t.judged)
	}
}

// multiPrefixWalk holds per-call state for runStatementMultiPrefix.
type multiPrefixWalk struct {
	chain   *Chain
	m       *member
	stmt    *compiledStatement
	view    *policyview.View
	sets    *RunSets
	display bool
	tally   stmtTally
	whole   bool
}

func (c *Chain) runStatementMultiPrefix(
	m *member,
	stmt *compiledStatement,
	view *policyview.View,
	sets *RunSets,
	bodyNLRI []byte,
	mpReach wireu.MPReachWire,
	display bool,
) (Decision, error) {
	sets.stmtSurviving.Reset()
	for section := range sets.stmtDrops {
		sets.stmtDrops[section] = sets.stmtDrops[section][:0]
	}
	w := multiPrefixWalk{
		chain:   c,
		m:       m,
		stmt:    stmt,
		view:    view,
		sets:    sets,
		display: display,
		tally:   stmtTally{collecting: stmt.reporting(display)},
	}

	if err := w.section(NLRISectionAnnounce, family.IPv4Unicast, bodyNLRI); err != nil {
		return DecisionUnspecified, err
	}
	if mpReach != nil {
		if err := w.section(NLRISectionMPReach, mpReach.Family(), mpReach.NLRIBytes()); err != nil {
			return DecisionUnspecified, err
		}
	}
	// The withdrawn sections are not walked (runStatementPerPrefix): the
	// tally and the drops below name announced entries only.

	if w.whole {
		w.tally.report(stmt, &sets.stmtRoute, sets, DecisionReject)
		return DecisionReject, nil
	}
	if w.tally.accepted == 0 {
		dec := w.tally.decision()
		w.tally.report(stmt, &sets.stmtRoute, sets, dec)
		return dec, nil
	}

	sets.member.copyFrom(&sets.stmtSurviving)
	sets.member.display = display
	sets.member.route = &sets.route
	for section := NLRISectionAnnounce; section < nlriSectionCount; section++ {
		for _, off := range sets.stmtDrops[section] {
			if err := sets.member.DropNLRI(section, off); err != nil {
				return DecisionUnspecified, err
			}
		}
	}
	if !sets.member.Empty() {
		if err := m.refuseUndeclared(&sets.member); err != nil {
			return DecisionUnspecified, err
		}
		if err := c.applyMemberOverlays(view, sets); err != nil {
			return DecisionUnspecified, err
		}
		if display {
			if err := sets.stmtTrace.merge(&sets.member); err != nil {
				return DecisionUnspecified, err
			}
		}
	}
	dec := w.tally.decision()
	w.tally.report(stmt, &sets.stmtRoute, sets, dec)
	return dec, nil
}

func isCIDRStatementSAFI(safi family.SAFI) (ok, labeled bool) {
	if safi == family.SAFIUnicast {
		return true, false
	}
	if safi == family.SAFIMulticast {
		return true, false
	}
	if safi == family.SAFIMPLSLabel {
		return true, true
	}
	return false, false
}

func (w *multiPrefixWalk) section(section NLRISection, fam family.Family, nlri []byte) error {
	if len(nlri) == 0 {
		return nil
	}
	addPath, err := w.view.AddPath(fam)
	if err != nil {
		return err
	}
	if cidrFamily, labeled := isCIDRStatementSAFI(fam.SAFI); cidrFamily {
		return w.cidrSection(section, fam, nlri, addPath, labeled)
	}
	if nlrisplit.IsFlowSpec(fam) {
		return w.flowSpecSection(fam, nlri, addPath)
	}
	return nil
}

// cidrSection judges each entry of one announcing section (the body NLRI or
// MP_REACH_NLRI), and records the entries the statement refuses as drops of
// that section. It MUST NOT be called for a withdrawn section.
func (w *multiPrefixWalk) cidrSection(section NLRISection, fam family.Family, nlri []byte, addPath, labeled bool) error {
	cursor := wireu.NewCIDRCursor(nlri, addPath)
	for {
		_, cidr, start, more := cursor.Next()
		if !more {
			break
		}
		bits, octets := int(cidr[0]), cidr[1:]
		if labeled {
			// RFC 8277 Section 2.3: an announced entry carries its label stack.
			var framed bool
			if bits, octets, framed = nlrisplit.LabeledPrefix(cidr, false); !framed {
				return errors.Join(policyview.ErrMalformed, errMatchLabelFraming)
			}
		}
		prefix, ok := cidrPrefix(bits, octets, fam.AFI == family.AFIIPv4)
		if !ok {
			return errors.Join(policyview.ErrMalformed, errMatchCIDRFraming)
		}
		w.tally.judge(prefix)
		dec, err := w.chain.evalPrefixRulesTentative(w.m, w.stmt, w.view, w.sets, prefix, w.display)
		if err != nil {
			return err
		}
		if dec == DecisionReject {
			w.tally.reject()
			w.sets.stmtDrops[section] = append(w.sets.stmtDrops[section], uint16(start)) //nolint:gosec // G115: offset in an UPDATE body, at most 65535 octets
			continue
		}
		w.recordSurviving(dec)
	}
	if cursor.Bad() {
		return errors.Join(policyview.ErrMalformed, fmt.Errorf("the %s NLRI does not frame", fam))
	}
	return nil
}

func (w *multiPrefixWalk) flowSpecSection(fam family.Family, nlri []byte, addPath bool) error {
	var judgeErr error
	_, err := nlrisplit.SplitFlowSpec(nlri, addPath, func(one []byte) bool {
		if addPath {
			one = one[4:]
		}
		destination := nlrisplit.FlowSpecDestination(fam, one)
		if !destination.IsValid() {
			w.whole = true
			return true
		}
		w.tally.judge(destination)
		dec, evalErr := w.chain.evalPrefixRulesTentative(w.m, w.stmt, w.view, w.sets, destination, w.display)
		if evalErr != nil {
			judgeErr = evalErr
			return false
		}
		if dec == DecisionReject {
			w.tally.reject()
			w.whole = true
			return true
		}
		w.recordSurviving(dec)
		return true
	})
	if judgeErr != nil {
		return judgeErr
	}
	if err != nil {
		w.whole = true
	}
	return nil
}

// recordSurviving counts one entry the statement let through, and keeps the
// first survivor's edits as the edits every survivor carries.
func (w *multiPrefixWalk) recordSurviving(dec Decision) {
	if w.tally.survive(dec) {
		w.sets.stmtSurviving.copyFrom(&w.sets.stmtEntry)
	}
}

// evalPrefixRulesTentative evaluates stmt's rules for one prefix using
// tentative overlays that are always rolled back before returning, so prefix
// edits never bleed across entries in a multi-prefix UPDATE. Accumulated edits
// for this prefix are left in sets.stmtEntry.
func (c *Chain) evalPrefixRulesTentative(
	m *member,
	stmt *compiledStatement,
	view *policyview.View,
	sets *RunSets,
	prefix netip.Prefix,
	display bool,
) (Decision, error) {
	sets.stmtEntry.Reset()
	counted := sets.stmtRoute.counted
	sets.stmtRoute = MatchRoute{View: view, Prefix: prefix, counted: counted}

	overlaid := false
	if stmt.hasOps {
		view.BeginOverlay(&sets.overlay.view)
		overlaid = true
		sets.stmtTentative.commNext = 0
		sets.stmtTentative.attr.largeNext = 0
		sets.stmtTentative.attr.extNext = 0
	}
	rollback := func() {
		if overlaid {
			view.EndOverlay(false)
			overlaid = false
		}
	}

	var prefixLabel string
	if display && prefix.IsValid() {
		prefixLabel = prefix.String()
	}

	for i := range stmt.rules {
		rule := &stmt.rules[i]
		sets.stmtRoute.Reports = ruleReportsRefusal(rule.action, stmt.stmtDefault, display)
		matched, err := rule.matches(&sets.stmtRoute)
		if err != nil {
			rollback()
			return DecisionUnspecified, err
		}
		if !matched {
			if display {
				sets.stmtRuleTraces = append(sets.stmtRuleTraces, RuleTrace{
					Statement: stmt.name,
					Rule:      rule.name,
					Matched:   false,
					Action:    rule.action.String(),
					Prefix:    prefixLabel,
				})
			}
			continue
		}
		var ruleDelta string
		if rule.hasOps {
			sets.member.Reset()
			sets.member.display = display
			sets.member.route = &sets.route
			if err := rule.ops.applyTo(&sets.member); err != nil {
				rollback()
				return DecisionUnspecified, err
			}
			if err := m.refuseUndeclared(&sets.member); err != nil {
				rollback()
				return DecisionUnspecified, err
			}
			if err := c.overlayNumeric(view, &sets.member); err != nil {
				rollback()
				return DecisionUnspecified, err
			}
			if err := c.overlayCommunityInto(view, &sets.member, &sets.stmtTentative.comm, &sets.stmtTentative.commNext); err != nil {
				rollback()
				return DecisionUnspecified, err
			}
			if err := c.overlayAttributesInto(view, &sets.member, &sets.stmtTentative.attr); err != nil {
				rollback()
				return DecisionUnspecified, err
			}
			if err := sets.stmtEntry.merge(&sets.member); err != nil {
				rollback()
				return DecisionUnspecified, err
			}
			if display {
				ruleDelta = string(sets.member.AppendText(nil))
			}
		}
		if display {
			sets.stmtRuleTraces = append(sets.stmtRuleTraces, RuleTrace{
				Statement: stmt.name,
				Rule:      rule.name,
				Matched:   true,
				Action:    rule.action.String(),
				Delta:     ruleDelta,
				Prefix:    prefixLabel,
			})
		}
		switch rule.action {
		case policy.StatementActionAccept:
			rollback()
			return DecisionAccept, nil
		case policy.StatementActionDeny:
			rollback()
			return DecisionReject, nil
		case policy.StatementActionNext:
			continue
		case policy.StatementActionContinue:
			rollback()
			return DecisionPass, nil
		case policy.StatementActionUnspecified:
			rollback()
			return DecisionUnspecified, errors.New("BUG: policychain: unspecified statement rule action")
		default:
			rollback()
			panic("BUG: policychain: unknown statement rule action")
		}
	}
	if display {
		sets.stmtRuleTraces = append(sets.stmtRuleTraces, RuleTrace{
			Statement: stmt.name,
			Rule:      stmtKeyDefault,
			Matched:   true,
			Action:    stmt.stmtDefault.String(),
			Prefix:    prefixLabel,
		})
	}
	rollback()
	return statementDefaultDecision(stmt.stmtDefault), nil
}
