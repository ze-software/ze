// Design: docs/architecture/core-design.md -- multi-prefix BGP UPDATE grouping across statement rules
// Related: statement.go -- compiledStatement, rule evaluation, and per-prefix helpers
// Related: sets.go -- Sets.Equal and DropNLRI
// Related: chain.go -- Chain.run, RunSets, and overlay folding

package policychain

import (
	"errors"
	"fmt"
	"net/netip"
	"runtime/debug"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// PrefixGroup is one partition of accepted announced prefixes from a
// multi-prefix UPDATE that produced identical folded Sets.
type PrefixGroup struct {
	// Outcome is the accepting Outcome of this group.
	Outcome Outcome
	// Sets holds the folded attribute edits plus the DropNLRI offsets of all
	// announced prefixes outside this group.
	Sets Sets
	// Prefixes lists the accepted CIDR prefixes in this group.
	Prefixes []netip.Prefix
	// NextHop is the folded next-hop intent for this group.
	NextHop NextHopIntent
	// Treatments is the forwarding treatments mask for this group.
	Treatments uint8
	// NextHopAfterRaw records D-3 raw-override next-hop provenance.
	NextHopAfterRaw bool
}

// GroupedOutcome is the result of Chain.RunGrouped on a multi-prefix UPDATE.
type GroupedOutcome struct {
	// Outcome is the overall chain Outcome (OutcomeAccept when at least one
	// accepted group or surviving withdrawal exists; OutcomeReject or
	// OutcomeWithdraw when all announcements are denied or withdrawn).
	Outcome Outcome
	// Groups holds one PrefixGroup per distinct folded attribute delta,
	// capped strictly to the announced prefix count of the received UPDATE.
	Groups []PrefixGroup
	// DeniedSets holds DropNLRI offsets of all denied announced prefixes so
	// the reactor can build deniedPayload with pre-policy attributes on import.
	DeniedSets Sets
	// DeniedPrefixes lists the denied CIDR prefixes for dry-run display.
	DeniedPrefixes []netip.Prefix
	// HasDenied reports whether at least one announced prefix was denied.
	HasDenied bool
}

// announcedEntry is one CIDR NLRI entry decoded from an UPDATE's announced sections.
type announcedEntry struct {
	section NLRISection
	fam     family.Family
	offset  uint16
	prefix  netip.Prefix
}

// NeedsPrefixSplit reports whether view and sets can produce divergent
// per-prefix outcomes requiring grouped UPDATE evaluation. It allocates
// nothing and returns false immediately when the chain holds no active
// prefix-reading statement or when the UPDATE announces at most one CIDR prefix.
func (c *Chain) NeedsPrefixSplit(view *policyview.View, sets *RunSets) bool {
	if !c.hasPerPrefixStatement {
		return false
	}
	if !c.hasActivePerPrefixStatement(&sets.route) {
		return false
	}
	multi, err := hasMultipleAnnouncedCIDR(view, c.prefix)
	// refuse-by-default: guards Chain.RunGrouped -- malformed NLRI falls through to Chain.Run which enforces member on-error.
	if err != nil {
		return false
	}
	return multi
}

func (c *Chain) hasActivePerPrefixStatement(route *ExternalRoute) bool {
	for i := range c.members {
		m := &c.members[i]
		if !c.memberRunsInPass(m, route) {
			continue
		}
		if m.statement != nil && m.statement.perPrefix {
			return true
		}
	}
	return false
}

func (c *Chain) memberRunsInPass(m *member, route *ExternalRoute) bool {
	if route.Readvertise && !c.readvertiseRuns(m, route) {
		return false
	}
	if route.SkipReadvertise && c.readvertiseRuns(m, route) {
		return false
	}
	if route.JudgeFinal && !c.judgesFinalRuns(m, route) {
		return false
	}
	if route.SkipRPKIValidation && m.readsRPKIValidation {
		return false
	}
	if route.JudgeRPKIValidation && !m.readsRPKIValidation {
		return false
	}
	return true
}

// hasMultipleAnnouncedCIDR checks with zero allocations whether view carries
// at least two CIDR entries across legacy NLRI and MP_REACH_NLRI.
func hasMultipleAnnouncedCIDR(view *policyview.View, prefixReader policyview.Reader) (bool, error) {
	announced, err := view.Read(prefixReader)
	if err != nil {
		return false, err
	}
	count := 0
	bodyNLRI := announced.Wire()
	if len(bodyNLRI) > 0 {
		n, countErr := countCIDREntriesUpToTwo(view, family.IPv4Unicast, bodyNLRI, false)
		if countErr != nil {
			return false, countErr
		}
		count += n
		if count >= 2 {
			return true, nil
		}
	}
	if mpReach := announced.MPReach(); mpReach != nil {
		fam := mpReach.Family()
		cidrFamily, _ := isCIDRStatementSAFI(fam.SAFI)
		if !cidrFamily {
			return false, nil
		}
		mpBytes := mpReach.NLRIBytes()
		if len(mpBytes) > 0 {
			n, countErr := countCIDREntriesUpToTwo(view, fam, mpBytes, false)
			if countErr != nil {
				return false, countErr
			}
			count += n
			if count >= 2 {
				return true, nil
			}
		}
	}
	return false, nil
}

func countCIDREntriesUpToTwo(view *policyview.View, fam family.Family, nlri []byte, _ bool) (int, error) {
	addPath, err := view.AddPath(fam)
	if err != nil {
		return 0, err
	}
	cursor := wireu.NewCIDRCursor(nlri, addPath)
	count := 0
	for count < 2 {
		_, _, _, more := cursor.Next()
		if !more {
			break
		}
		count++
	}
	if cursor.Bad() {
		return 0, errors.Join(policyview.ErrMalformed, fmt.Errorf("the %s NLRI does not frame", fam))
	}
	return count, nil
}

// RunGrouped evaluates c per announced CIDR prefix when NeedsPrefixSplit is
// true, partitioning accepted prefixes by identical folded Sets (Sets.Equal)
// and collecting denied prefixes for import deniedPayload extraction.
//
// Returns (zero, false) with zero allocations whenever the fast single-UPDATE
// path applies (no active prefix-reading statement, <= 1 announced prefix,
// non-CIDR MP_REACH_NLRI, malformed NLRI, or a whole-UPDATE raw override).
// The caller then runs Chain.Run or Chain.Trace as usual.
func (c *Chain) RunGrouped(view *policyview.View, sets *RunSets, record func(MemberTrace)) (GroupedOutcome, bool) {
	if !c.NeedsPrefixSplit(view, sets) {
		return GroupedOutcome{}, false
	}
	entries, hasWithdrawals, ok := collectAnnouncedCIDREntries(view, c.prefix)
	if !ok {
		return GroupedOutcome{}, false
	}
	if len(entries) < 2 {
		return GroupedOutcome{}, false
	}

	sets.folded.Reset()
	sets.prefix.receivedSet = false
	sets.raw = nil
	clear(sets.failures)
	sets.failures = sets.failures[:0]

	display := record != nil
	var memberTraces []groupedMemberTrace
	if display {
		memberTraces = make([]groupedMemberTrace, len(c.members))
	}

	type groupAcc struct {
		outcome     Outcome
		sets        Sets
		keptIndices []int
	}
	// Strictly bounded by len(entries): at most one group per received prefix.
	groups := make([]groupAcc, 0, min(len(entries), 4))
	var deniedIndices []int
	var withdrawIndices []int
	var lastRejectOutcome Outcome
	var lastWithdrawOutcome Outcome
	anyFailed := false

	for idx, entry := range entries {
		out, entrySets, rawAbort := c.evalSinglePrefixChain(view, sets, entry, display, memberTraces)
		if rawAbort {
			return GroupedOutcome{}, false
		}
		if out.Teardown {
			if display {
				c.emitGroupedMemberTraces(view, sets, record, memberTraces)
			}
			return GroupedOutcome{Outcome: out}, true
		}
		if out.Failed {
			anyFailed = true
			lastRejectOutcome = out
			deniedIndices = append(deniedIndices, idx)
			continue
		}
		if out.Action == OutcomeWithdraw {
			withdrawIndices = append(withdrawIndices, idx)
			lastWithdrawOutcome = out
			continue
		}
		if out.Action != OutcomeAccept {
			deniedIndices = append(deniedIndices, idx)
			lastRejectOutcome = out
			continue
		}

		// Collapse identical attribute deltas into one group.
		matchedGroup := -1
		for g := range groups {
			if groups[g].sets.Equal(&entrySets) {
				matchedGroup = g
				break
			}
		}
		if matchedGroup >= 0 {
			groups[matchedGroup].keptIndices = append(groups[matchedGroup].keptIndices, idx)
			continue
		}
		var cloned Sets
		cloned.copyFrom(&entrySets)
		groups = append(groups, groupAcc{
			outcome:     out,
			sets:        cloned,
			keptIndices: []int{idx},
		})
	}

	if display {
		c.emitGroupedMemberTraces(view, sets, record, memberTraces)
	}

	if anyFailed {
		return GroupedOutcome{Outcome: lastRejectOutcome}, true
	}
	if len(withdrawIndices) > 0 && len(groups) == 0 {
		return GroupedOutcome{Outcome: lastWithdrawOutcome}, true
	}

	// All announced prefixes denied: preserve explicit withdrawals if present,
	// otherwise return clean rejection.
	if len(groups) == 0 {
		if hasWithdrawals {
			built, err := buildWithdrawalOnlyGroup(entries, sets)
			if err != nil {
				c.refused.Add(1)
				sets.failures = append(sets.failures, MemberFailure{Attachment: c.attachment, OnError: rpc.OnErrorReject, Err: err})
				return GroupedOutcome{Outcome: Outcome{Action: OutcomeReject, Failed: true}}, true
			}
			return built, true
		}
		return GroupedOutcome{Outcome: lastRejectOutcome}, true
	}

	built, err := buildAcceptedGroups(view, sets, entries, deniedIndices, withdrawIndices, func(g int) (Outcome, *Sets, []int) {
		return groups[g].outcome, &groups[g].sets, groups[g].keptIndices
	}, len(groups))
	if err != nil {
		c.refused.Add(1)
		sets.failures = append(sets.failures, MemberFailure{Attachment: c.attachment, OnError: rpc.OnErrorReject, Err: err})
		return GroupedOutcome{Outcome: Outcome{Action: OutcomeReject, Failed: true}}, true
	}
	return built, true
}

func buildWithdrawalOnlyGroup(entries []announcedEntry, sets *RunSets) (GroupedOutcome, error) {
	var dropAll Sets
	var denied Sets
	deniedPrefixes := make([]netip.Prefix, 0, len(entries))
	for _, entry := range entries {
		if err := dropAll.DropNLRI(entry.section, entry.offset); err != nil {
			return GroupedOutcome{}, err
		}
		if err := denied.DropNLRI(entry.section, entry.offset); err != nil {
			return GroupedOutcome{}, err
		}
		deniedPrefixes = append(deniedPrefixes, entry.prefix)
	}
	sets.folded.copyFrom(&dropAll)
	return GroupedOutcome{
		Outcome:        Outcome{Action: OutcomeAccept},
		Groups:         []PrefixGroup{{Outcome: Outcome{Action: OutcomeAccept}, Sets: dropAll}},
		DeniedSets:     denied,
		DeniedPrefixes: deniedPrefixes,
		HasDenied:      true,
	}, nil
}

func buildAcceptedGroups(
	view *policyview.View,
	sets *RunSets,
	entries []announcedEntry,
	deniedIndices, withdrawIndices []int,
	groupAt func(int) (Outcome, *Sets, []int),
	groupCount int,
) (GroupedOutcome, error) {
	var deniedSets Sets
	var deniedPrefixes []netip.Prefix
	hasDenied := len(deniedIndices)+len(withdrawIndices) > 0
	if hasDenied {
		deniedPrefixes = make([]netip.Prefix, 0, len(deniedIndices)+len(withdrawIndices))
		for _, idx := range deniedIndices {
			entry := entries[idx]
			if err := deniedSets.DropNLRI(entry.section, entry.offset); err != nil {
				return GroupedOutcome{}, err
			}
			deniedPrefixes = append(deniedPrefixes, entry.prefix)
		}
		for _, idx := range withdrawIndices {
			entry := entries[idx]
			if err := deniedSets.DropNLRI(entry.section, entry.offset); err != nil {
				return GroupedOutcome{}, err
			}
			deniedPrefixes = append(deniedPrefixes, entry.prefix)
		}
	}

	outGroups := make([]PrefixGroup, groupCount)
	for g := range groupCount {
		grpOutcome, grpSets, keptIndices := groupAt(g)
		var groupSets Sets
		groupSets.copyFrom(grpSets)
		prefixes := make([]netip.Prefix, 0, len(keptIndices))
		for _, idx := range keptIndices {
			prefixes = append(prefixes, entries[idx].prefix)
		}
		for idx, entry := range entries {
			if slices.Contains(keptIndices, idx) {
				continue
			}
			if err := groupSets.DropNLRI(entry.section, entry.offset); err != nil {
				return GroupedOutcome{}, err
			}
		}
		if groupSets.metaN > 0 && view.MetadataWritable() {
			writeMetadata(view, &groupSets)
		}
		outGroups[g] = PrefixGroup{
			Outcome:         grpOutcome,
			Sets:            groupSets,
			Prefixes:        prefixes,
			NextHop:         groupSets.NextHopIntent(),
			Treatments:      groupSets.Treatments(),
			NextHopAfterRaw: groupSets.NextHopAfterRaw(),
		}
	}

	sets.folded.copyFrom(&outGroups[0].Sets)
	return GroupedOutcome{
		Outcome:        outGroups[0].Outcome,
		Groups:         outGroups,
		DeniedSets:     deniedSets,
		DeniedPrefixes: deniedPrefixes,
		HasDenied:      hasDenied,
	}, nil
}

// groupedMemberTrace accumulates display-only trace state per chain member
// across all announced prefixes of a grouped evaluation.
type groupedMemberTrace struct {
	ran      bool
	passed   bool
	rejected bool
	withdrew bool
	failed   bool
	failOpen bool
	err      error
	sets     Sets
	hasSets  bool
	rules    []RuleTrace
}

func (c *Chain) emitGroupedMemberTraces(view *policyview.View, sets *RunSets, record func(MemberTrace), traces []groupedMemberTrace) {
	for i := range c.members {
		t := &traces[i]
		if !t.ran {
			continue
		}
		m := &c.members[i]
		var step TraceStep
		var stepSets *Sets
		switch {
		case t.failed:
			step = TraceFailClosed
		case t.failOpen:
			step = TraceFailOpen
		case t.withdrew && !t.passed:
			step = TraceWithdraw
		case t.rejected && !t.passed:
			step = TraceReject
		default:
			step = TracePass
			if t.hasSets {
				stepSets = &t.sets
			}
		}
		var copiedRules []RuleTrace
		if len(t.rules) > 0 {
			copiedRules = make([]RuleTrace, len(t.rules))
			copy(copiedRules, t.rules)
		}
		record(MemberTrace{
			Name:  traceName(m),
			Step:  step,
			Err:   t.err,
			Sets:  stepSets,
			Rules: copiedRules,
			chain: c,
			view:  view,
			run:   sets,
		})
	}
}

func collectAnnouncedCIDREntries(view *policyview.View, prefixReader policyview.Reader) (entries []announcedEntry, hasWithdrawals, ok bool) {
	announced, err := view.Read(prefixReader)
	if err != nil {
		return nil, false, false
	}
	withdrawn, mpUnreach, err := view.Withdrawn()
	if err != nil {
		return nil, false, false
	}
	hasWithdrawals = len(withdrawn) > 0 || (mpUnreach != nil && len(mpUnreach.WithdrawnBytes()) > 0)

	bodyNLRI := announced.Wire()
	if len(bodyNLRI) > 0 {
		entries, err = appendSectionCIDREntries(entries, view, NLRISectionAnnounce, family.IPv4Unicast, bodyNLRI, false)
		if err != nil {
			return nil, false, false
		}
	}
	if mpReach := announced.MPReach(); mpReach != nil {
		fam := mpReach.Family()
		cidrFamily, labeled := isCIDRStatementSAFI(fam.SAFI)
		if !cidrFamily {
			return nil, false, false
		}
		mpBytes := mpReach.NLRIBytes()
		if len(mpBytes) > 0 {
			entries, err = appendSectionCIDREntries(entries, view, NLRISectionMPReach, fam, mpBytes, labeled)
			if err != nil {
				return nil, false, false
			}
		}
	}
	return entries, hasWithdrawals, true
}

func appendSectionCIDREntries(entries []announcedEntry, view *policyview.View, section NLRISection, fam family.Family, nlri []byte, labeled bool) ([]announcedEntry, error) {
	addPath, err := view.AddPath(fam)
	if err != nil {
		return nil, err
	}
	cursor := wireu.NewCIDRCursor(nlri, addPath)
	for {
		_, cidr, start, more := cursor.Next()
		if !more {
			break
		}
		bits, octets := int(cidr[0]), cidr[1:]
		if labeled {
			// RFC 8277 Section 2.3, Section 2.4
			var framed bool
			if bits, octets, framed = nlrisplit.LabeledPrefix(cidr, false); !framed {
				return nil, errors.Join(policyview.ErrMalformed, errMatchLabelFraming)
			}
		}
		prefix, valid := cidrPrefix(bits, octets, fam.AFI == family.AFIIPv4)
		if !valid {
			return nil, errors.Join(policyview.ErrMalformed, errMatchCIDRFraming)
		}
		entries = append(entries, announcedEntry{
			section: section,
			fam:     fam,
			offset:  uint16(start), //nolint:gosec // G115: offset in an UPDATE body, at most 65535 octets
			prefix:  prefix,
		})
	}
	if cursor.Bad() {
		return nil, errors.Join(policyview.ErrMalformed, fmt.Errorf("the %s NLRI does not frame", fam))
	}
	return entries, nil
}

// evalSinglePrefixChain runs c.members in order for one announced CIDR entry,
// isolating all overlays inside a transaction rolled back before returning.
func (c *Chain) evalSinglePrefixChain(
	view *policyview.View,
	sets *RunSets,
	entry announcedEntry,
	display bool,
	traces []groupedMemberTrace,
) (outcome Outcome, folded Sets, rawAbort bool) {
	var topOverlay policyview.Overlay
	view.BeginOverlay(&topOverlay)
	defer view.EndOverlay(false)

	sets.stmtTentative.commNext = 0
	sets.stmtTentative.attr.largeNext = 0
	sets.stmtTentative.attr.extNext = 0

	for i := range c.members {
		m := &c.members[i]
		if !c.memberRunsInPass(m, &sets.route) {
			continue
		}
		if display {
			traces[i].ran = true
		}

		if m.statement != nil {
			dec, err := c.evalStatementMemberForPrefix(m, view, sets, entry.prefix, display, &folded, traces, i)
			if err == nil {
				err = decisionError(dec)
			}
			if err != nil {
				if c.recordGroupedFailure(m, m.onError, err, sets, display, traces, i) {
					return Outcome{Action: OutcomeReject, Failed: true, Member: m.name}, Sets{}, false
				}
				continue
			}
			switch dec {
			case DecisionReject:
				if display {
					traces[i].rejected = true
				}
				return Outcome{Action: OutcomeReject, Member: m.name}, Sets{}, false
			case DecisionWithdraw:
				if display {
					traces[i].withdrew = true
				}
				return Outcome{Action: OutcomeWithdraw, Member: m.name}, Sets{}, false
			case DecisionPass:
				if display {
					traces[i].passed = true
				}
				continue
			case DecisionAccept:
				if display {
					traces[i].passed = true
				}
				outcome := c.finishGroupedAccept(m.name, view, sets, &folded)
				return outcome, folded, false
			case DecisionUnspecified:
				return Outcome{Action: OutcomeReject, Failed: true, Member: m.name}, Sets{}, false
			}
			continue
		}

		sets.member.Reset()
		sets.member.display = display
		sets.member.route = &sets.route
		decision, verdict, onError, err := c.judgeMember(m, view, sets, nil)
		if m.external != nil {
			if err == nil && verdict.teardown && sets.route.Direction == directionImport {
				if display {
					traces[i].rejected = true
				}
				return Outcome{Action: OutcomeReject, Member: m.name, Teardown: true,
					NotifyCode: verdict.notifyCode, NotifySubcode: verdict.notifySub}, Sets{}, false
			}
			if err == nil && verdict.raw != nil {
				// Whole-UPDATE raw override cannot split per prefix; hand back
				// to the standard Chain.Run path.
				return Outcome{}, Sets{}, true
			}
		}
		if err == nil && m.external == nil {
			err = m.refuseUndeclared(&sets.member)
		}
		if err == nil {
			err = decisionError(decision)
		}
		if err != nil {
			if c.recordGroupedFailure(m, onError, err, sets, display, traces, i) {
				return Outcome{Action: OutcomeReject, Failed: true, Member: m.name}, Sets{}, false
			}
			continue
		}
		if decision == DecisionReject {
			if display {
				traces[i].rejected = true
			}
			return Outcome{Action: OutcomeReject, Member: m.name}, Sets{}, false
		}
		if decision == DecisionWithdraw {
			if display {
				traces[i].withdrew = true
			}
			return Outcome{Action: OutcomeWithdraw, Member: m.name}, Sets{}, false
		}
		// If a non-statement member dropped this specific prefix or stripped
		// its family, this prefix is rejected while surviving prefixes continue.
		if sets.member.StripsFamily(entry.fam) {
			if display {
				traces[i].rejected = true
			}
			return Outcome{Action: OutcomeReject, Member: m.name}, Sets{}, false
		}
		if slices.Contains(sets.member.NLRIDrops(entry.section), entry.offset) {
			if display {
				traces[i].rejected = true
			}
			return Outcome{Action: OutcomeReject, Member: m.name}, Sets{}, false
		}
		// Clear NLRI drops for other prefixes before overlaying attribute edits.
		for sec := range sets.member.intents.drops {
			sets.member.intents.drops[sec] = sets.member.intents.drops[sec][:0]
		}
		sets.member.written &^= setKindPrefix.bit()

		if err := c.applyTentativeOverlayAndMerge(view, sets, &folded); err != nil {
			if c.recordGroupedFailure(m, onError, err, sets, display, traces, i) {
				return Outcome{Action: OutcomeReject, Failed: true, Member: m.name}, Sets{}, false
			}
			continue
		}
		if display {
			traces[i].passed = true
			if !sets.member.Empty() && !traces[i].hasSets {
				traces[i].sets.copyFrom(&sets.member)
				traces[i].hasSets = true
			}
		}
		if decision == DecisionAccept {
			outcome := c.finishGroupedAccept(m.name, view, sets, &folded)
			return outcome, folded, false
		}
	}

	if sets.route.Readvertise {
		return Outcome{Action: OutcomeAccept}, folded, false
	}
	if sets.route.JudgeFinal {
		return Outcome{Action: OutcomeAccept}, folded, false
	}
	if sets.route.SkipRPKIValidation {
		return Outcome{Action: OutcomeAccept}, folded, false
	}
	if sets.route.JudgeRPKIValidation && sets.route.PriorAccept {
		return Outcome{Action: OutcomeAccept}, folded, false
	}
	switch c.endFinal(view) {
	case policy.FinalAccept:
		return Outcome{Action: OutcomeAccept}, folded, false
	case policy.FinalReject:
		return Outcome{Action: OutcomeReject}, Sets{}, false
	}
	return Outcome{Action: OutcomeReject, Failed: true}, Sets{}, false
}

func (c *Chain) finishGroupedAccept(memberName string, view *policyview.View, sets *RunSets, folded *Sets) Outcome {
	if view.Session().IsExport() {
		if !view.Session().ExportKind().Known() {
			folded.Reset()
			return Outcome{Action: OutcomeReject}
		}
	}
	if c.shouldFoldAutoDefaultNextHop(&sets.route) {
		folded.nextHop = foldNextHopIntent(folded.nextHop, NextHopIntent{
			Mode:        NextHopModeAuto,
			AutoDefault: true,
		})
		folded.written |= setKindNextHop.bit()
	}
	return Outcome{Action: OutcomeAccept, Member: memberName}
}

func (c *Chain) recordGroupedFailure(m *member, onError rpc.OnErrorPolicy, err error, sets *RunSets, display bool, traces []groupedMemberTrace, idx int) bool {
	if display {
		closed := onError != rpc.OnErrorAccept
		if closed {
			traces[idx].failed = true
		} else {
			traces[idx].failOpen = true
		}
		if traces[idx].err == nil {
			traces[idx].err = err
		}
		return closed
	}
	return c.failure(m, onError, err, sets, nil)
}

// evalStatementMemberForPrefix evaluates one statement member against prefix
// inside an active per-prefix overlay transaction, recovering panics and
// recording per-rule traces when display is true.
func (c *Chain) evalStatementMemberForPrefix(
	m *member,
	view *policyview.View,
	sets *RunSets,
	prefix netip.Prefix,
	display bool,
	folded *Sets,
	traces []groupedMemberTrace,
	memberIdx int,
) (decision Decision, err error) {
	defer func() {
		recovered := recover()
		if recovered == nil {
			return
		}
		if !display {
			chainLogger().Error("policy filter panicked, failing it under its on-error",
				"code", CodeDoctorBGPFilterFailing, "fix", "ze show doctor",
				"attachment", c.attachment, "filter", m.name, "type", m.filterType,
				"panic", recovered, "stack", string(debug.Stack()))
		}
		decision = DecisionUnspecified
		err = fmt.Errorf("%w: %v", errMemberPanic, recovered)
	}()

	stmt := m.statement
	sets.stmtRoute = MatchRoute{View: view, Prefix: prefix}
	defer func() { sets.stmtRoute = MatchRoute{} }()

	var prefixLabel string
	if display && prefix.IsValid() {
		prefixLabel = prefix.String()
	}

	var stmtAccum Sets
	for i := range stmt.rules {
		rule := &stmt.rules[i]
		sets.stmtRoute.AcceptAction = rule.action == policy.StatementActionAccept
		matched, matchErr := rule.matches(&sets.stmtRoute)
		if matchErr != nil {
			return DecisionUnspecified, matchErr
		}
		if !matched {
			if display {
				traces[memberIdx].rules = append(traces[memberIdx].rules, RuleTrace{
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
			if opErr := rule.ops.applyTo(&sets.member); opErr != nil {
				return DecisionUnspecified, opErr
			}
			if opErr := m.refuseUndeclared(&sets.member); opErr != nil {
				return DecisionUnspecified, opErr
			}
			if opErr := c.applyTentativeOverlayAndMerge(view, sets, folded); opErr != nil {
				return DecisionUnspecified, opErr
			}
			if display {
				ruleDelta = string(sets.member.AppendText(nil))
				if mergeErr := stmtAccum.merge(&sets.member); mergeErr != nil {
					return DecisionUnspecified, mergeErr
				}
			}
		}
		if display {
			traces[memberIdx].rules = append(traces[memberIdx].rules, RuleTrace{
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
			recordGroupedStmtSets(display, traces, memberIdx, &stmtAccum)
			return DecisionAccept, nil
		case policy.StatementActionDeny:
			return DecisionReject, nil
		case policy.StatementActionNext:
			continue
		case policy.StatementActionContinue:
			recordGroupedStmtSets(display, traces, memberIdx, &stmtAccum)
			return DecisionPass, nil
		case policy.StatementActionUnspecified:
			return DecisionUnspecified, errors.New("BUG: policychain: unspecified statement rule action")
		default:
			panic("BUG: policychain: unknown statement rule action")
		}
	}
	if display {
		traces[memberIdx].rules = append(traces[memberIdx].rules, RuleTrace{
			Statement: stmt.name,
			Rule:      stmtKeyDefault,
			Matched:   true,
			Action:    stmt.stmtDefault.String(),
			Prefix:    prefixLabel,
		})
	}
	defDec := statementDefaultDecision(stmt.stmtDefault)
	if defDec == DecisionPass || defDec == DecisionAccept {
		recordGroupedStmtSets(display, traces, memberIdx, &stmtAccum)
	}
	return defDec, nil
}

func recordGroupedStmtSets(display bool, traces []groupedMemberTrace, memberIdx int, accum *Sets) {
	if !display {
		return
	}
	if accum.Empty() {
		return
	}
	if traces[memberIdx].hasSets {
		return
	}
	traces[memberIdx].sets.copyFrom(accum)
	traces[memberIdx].hasSets = true
}

func (c *Chain) applyTentativeOverlayAndMerge(view *policyview.View, sets *RunSets, folded *Sets) error {
	if err := c.overlayNumeric(view, &sets.member); err != nil {
		return err
	}
	if err := c.overlayCommunityInto(view, &sets.member, &sets.stmtTentative.comm, &sets.stmtTentative.commNext); err != nil {
		return err
	}
	if err := c.overlayAttributesInto(view, &sets.member, &sets.stmtTentative.attr); err != nil {
		return err
	}
	if err := overlayAttributeNumbers(view, &sets.member); err != nil {
		return err
	}
	if err := metadataWritable(view, &sets.member); err != nil {
		return err
	}
	if err := folded.merge(&sets.member); err != nil {
		return err
	}
	for i := range sets.member.metaN {
		if err := folded.SetMetadata(sets.member.meta[i].field, sets.member.meta[i].value); err != nil {
			return err
		}
	}
	return nil
}
