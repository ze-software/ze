// Design: docs/architecture/core-design.md -- the in-process BGP chain, display-only trace
// Related: policy_dryrun.go -- PolicyDryRun, which runs a library chain here
// Related: filter_library.go -- runLibraryChain, the run this shares with the live path

package reactor

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
)

// libraryDryRun is the route and session one library dry-run judges.
type libraryDryRun struct {
	wireUpdate *wireu.WireUpdate
	payload    []byte
	ctxID      bgpctx.ContextID
	direction  string
	peer       string
	session    policyview.Session
	intent     libraryIntentContext
}

// traceLibraryChain runs a library chain for show policy test (D-11): the
// same runLibraryChain the live import and export steps run, in its
// display-only mode, and on export the same runFinalJudges, so the
// decision, the final and the rewritten UPDATE are the live path's, while no
// failure is counted or logged. A member that runs twice has two entries. Each
// member's trace entry is drawn from its step: a passing member's sets as text
// in delta, a failure's error, and in text-after the UPDATE as the chain
// rewrote it up to that member (libraryTraceText). It also answers the display
// of the UPDATE the chain leaves (before itself when the chain changed nothing,
// nil when it leaves none) and the attribute operations the run applied, as the
// dry-run's wire-changes.
func (r *Reactor) traceLibraryChain(library filterapi.LibraryChain, dry *libraryDryRun, before *routeDisplay) (PolicyChainResult, *routeDisplay, []plugin.PolicyTraceEntry, []string) {
	result, after, trace, wireChanges, _ := r.traceLibraryChainWithGroups(library, dry, before)
	return result, after, trace, wireChanges
}

func (r *Reactor) traceLibraryChainWithGroups(library filterapi.LibraryChain, dry *libraryDryRun, before *routeDisplay) (PolicyChainResult, *routeDisplay, []plugin.PolicyTraceEntry, []string, []plugin.PolicyDryRunGroup) {
	var trace []plugin.PolicyTraceEntry
	textBefore := before.text()
	traced := dry
	record := func(step policychain.MemberTrace) {
		entry := libraryTraceEntry(step)
		text, err := r.libraryTraceText(step, traced, textBefore)
		entry.TextAfter = text
		if err != nil && entry.Error == "" {
			entry.Error = err.Error()
		}
		trace = append(trace, entry)
	}
	rpkiExport := dry.direction == directionExport && r.holdsRPKIValidation(library)
	firstIntent := dry.intent
	firstIntent.skipRPKIValidation = rpkiExport
	res := r.runLibraryChain(library, dry.wireUpdate, dry.payload, &dry.session, firstIntent,
		dry.direction, "", dry.peer, record)
	if dry.direction == directionExport && res.rewrote() {
		// A member of the pass over the rewritten body is shown over that body.
		rewritten := *dry
		rewritten.payload = res.modifiedPayload
		if res.modifiedPayload != nil {
			rewritten.wireUpdate = wireu.NewWireUpdate(res.modifiedPayload, dry.ctxID)
			traced = &rewritten
			if shown, err := displayUpdate(rewritten.wireUpdate); err == nil {
				textBefore = shown.text()
			}
		}
		// RFC 9494 Section 4.3
		res = r.runFinalJudges(library, res, dry.payload, dry.ctxID, &dry.session, dry.intent, "", dry.peer, record)
	}
	if rpkiExport {
		if res.rewrote() && res.modifiedPayload != nil {
			rewritten := *dry
			rewritten.payload = res.modifiedPayload
			rewritten.wireUpdate = wireu.NewWireUpdate(res.modifiedPayload, dry.ctxID)
			traced = &rewritten
			if shown, err := displayUpdate(rewritten.wireUpdate); err == nil {
				textBefore = shown.text()
			}
		}
		// RFC 8893 Section 1: post-egress RPKI validation runs after non-validating
		// egress policy and final judges in dry-run just as on the live path.
		res = r.runPostEgressRPKIValidation(library, res, dry.payload, dry.ctxID, &dry.session, dry.intent, "", dry.peer, record)
	}
	outcome := res.outcome
	if outcome.Action == policychain.OutcomeWithdraw {
		result, after := dryRunWithdrawal(dry)
		return result, after, trace, nil, nil
	}
	if outcome.Teardown {
		return PolicyChainResult{Action: PolicyReject, Teardown: true,
			NotifyCode: outcome.NotifyCode, NotifySubcode: outcome.NotifySubcode}, nil, trace, nil, nil
	}
	if outcome.Action != policychain.OutcomeAccept {
		return PolicyChainResult{Action: PolicyReject, Failed: outcome.Failed}, nil, trace, nil, nil
	}
	if res.failed {
		return PolicyChainResult{Action: PolicyReject, Failed: true}, nil, trace, nil, nil
	}
	hasSplit := len(res.extraGroups) > 0 || len(res.deniedPrefixes) > 0
	if hasSplit {
		result, after, wireChanges, groups, ok := renderDryRunSplitGroups(&res, dry, before)
		if !ok {
			return PolicyChainResult{Action: PolicyReject, Failed: true}, nil, trace, nil, nil
		}
		return result, after, trace, wireChanges, groups
	}
	if res.modifiedPayload == nil {
		return PolicyChainResult{Action: PolicyAccept, Text: textBefore}, before, trace, nil, nil
	}
	after, err := displayUpdate(wireu.NewWireUpdate(res.modifiedPayload, dry.ctxID))
	if err != nil {
		return PolicyChainResult{Action: PolicyReject, Failed: true}, nil, trace, nil, nil
	}
	if len(res.removals) == 0 {
		return PolicyChainResult{Action: PolicyAccept, Text: after.text()}, &after, trace, res.wireChanges, nil
	}
	var text []byte
	var removedNLRI []byte
	for _, body := range res.removals {
		removed, displayErr := displayUpdate(wireu.NewWireUpdate(body, dry.ctxID))
		if displayErr != nil {
			return PolicyChainResult{Action: PolicyReject, Failed: true}, nil, trace, nil, nil
		}
		if len(text) != 0 {
			text = append(text, '\n')
		}
		text = removed.appendText(text)
		removedNLRI = append(append(removedNLRI, ' '), removed.nlri...)
	}
	text = after.appendText(append(text, '\n'))
	after.nlri = append(removedNLRI, after.nlri...)
	return PolicyChainResult{Action: PolicyAccept, Text: string(text)}, &after, trace, res.wireChanges, nil
}

// renderDryRunSplitGroups builds the dry-run groups, combined text-after, and
// deduplicated wire-changes when a multi-prefix UPDATE splits across rules.
func renderDryRunSplitGroups(res *libraryResult, dry *libraryDryRun, before *routeDisplay) (PolicyChainResult, *routeDisplay, []string, []plugin.PolicyDryRunGroup, bool) {
	beforeText := before.text()
	all := make([]libraryGroupResult, 0, 1+len(res.extraGroups))
	all = append(all, libraryGroupResult{
		modifiedPayload: res.modifiedPayload,
		wireChanges:     res.wireChanges,
		prefixes:        res.primaryPrefixes,
	})
	all = append(all, res.extraGroups...)

	groups := make([]plugin.PolicyDryRunGroup, 0, len(all)+1)
	var text []byte
	var allWireChanges []string
	var firstAfter *routeDisplay

	for _, body := range res.removals {
		removed, err := displayUpdate(wireu.NewWireUpdate(body, dry.ctxID))
		if err != nil {
			return PolicyChainResult{}, nil, nil, nil, false
		}
		if len(text) != 0 {
			text = append(text, '\n')
		}
		text = removed.appendText(text)
	}

	for i := range all {
		grp := &all[i]
		var shown routeDisplay
		if grp.modifiedPayload != nil {
			var err error
			shown, err = displayUpdate(wireu.NewWireUpdate(grp.modifiedPayload, dry.ctxID))
			if err != nil {
				return PolicyChainResult{}, nil, nil, nil, false
			}
		} else {
			shown = *before
		}
		if firstAfter == nil {
			cp := shown
			firstAfter = &cp
		}
		shownText := shown.text()
		if len(text) != 0 {
			text = append(text, '\n')
		}
		text = append(text, shownText...)
		verdict := dryRunActionAccept
		if len(grp.wireChanges) > 0 || shownText != beforeText {
			verdict = dryRunActionModify
		}
		for _, wc := range grp.wireChanges {
			if !slices.Contains(allWireChanges, wc) {
				allWireChanges = append(allWireChanges, wc)
			}
		}
		if len(grp.prefixes) > 0 {
			groups = append(groups, plugin.PolicyDryRunGroup{
				Prefixes:    grp.prefixes,
				Verdict:     verdict,
				TextAfter:   shownText,
				WireChanges: grp.wireChanges,
			})
		}
	}
	if len(res.deniedPrefixes) > 0 {
		groups = append(groups, plugin.PolicyDryRunGroup{
			Prefixes: res.deniedPrefixes,
			Verdict:  "deny",
		})
	}
	return PolicyChainResult{Action: PolicyAccept, Text: string(text)}, firstAfter, allWireChanges, groups, true
}

// dryRunWithdrawal shows a member's withdraw verdict as the live import and
// export paths apply it (ingressChainWithdrawal, egressInjectedWithdrawal): the
// route's announcements as withdrawals, under the dry run's context. An UPDATE
// naming two MP families is withdrawn as two UPDATEs (buildWithdrawalPayloads),
// shown one per line in the order they are sent; the display it answers holds
// both UPDATEs' NLRI blocks, for changed-attrs. Display only: it allocates the
// rendered text. A body the conversion refuses, or a withdrawal whose
// attributes do not parse, is a failed reject with no display, as the live
// paths drop or suppress it.
func dryRunWithdrawal(dry *libraryDryRun) (PolicyChainResult, *routeDisplay) {
	buf := make([]byte, 2*(len(dry.payload)+4))
	first, second := buf[:len(dry.payload)+4], buf[len(dry.payload)+4:]
	firstN, secondN := buildWithdrawalPayloads(dry.payload, first, second, bgpctx.Registry.Get(dry.ctxID))
	if firstN == 0 {
		return PolicyChainResult{Action: PolicyReject, Failed: true}, nil
	}
	shown, err := displayUpdate(wireu.NewWireUpdate(first[:firstN], dry.ctxID))
	if err != nil {
		return PolicyChainResult{Action: PolicyReject, Failed: true}, nil
	}
	text := shown.appendText(nil)
	if secondN > 0 {
		next, nextErr := displayUpdate(wireu.NewWireUpdate(second[:secondN], dry.ctxID))
		if nextErr != nil {
			return PolicyChainResult{Action: PolicyReject, Failed: true}, nil
		}
		text = next.appendText(append(text, '\n'))
		shown.nlri = append(append(shown.nlri, ' '), next.nlri...)
	}
	return PolicyChainResult{Action: PolicyAccept, Withdrawn: true, Text: string(text)}, &shown
}

// libraryTraceText renders the UPDATE as the chain rewrote it up to step,
// for the step's text-after: after a passing or failed-open member the folded sets so
// far (a failed member's none), rebuilt through rewriteLibrary, the builder
// the chain's result takes; after a member that rewrote the whole body that
// body (libraryRewriteText); after a member that rejected no text, as the text
// path's rejecting entry. Display only: it allocates the rendered text. An
// error says why the sets so far cannot be rendered, and the text is empty.
func (r *Reactor) libraryTraceText(step policychain.MemberTrace, dry *libraryDryRun, textBefore string) (string, error) {
	switch step.Step {
	case policychain.TraceReject, policychain.TraceWithdraw, policychain.TraceFailClosed:
		return "", nil
	case policychain.TraceRewrite:
		return libraryRewriteText(step.Raw, dry, textBefore)
	case policychain.TracePass, policychain.TraceFailOpen:
	case policychain.TraceUnspecified:
		panic("BUG: reactor: a library trace step is unspecified")
	}
	var mods filterapi.ModAccumulator
	folded, err := step.Apply(&mods)
	if err != nil {
		return "", errors.Join(errTraceRender, err)
	}
	if folded.Empty() {
		return textBefore, nil
	}
	rewrite := r.rewriteLibrary(&mods, folded, dry.wireUpdate, dry.payload, dry.intent)
	if rewrite.nlriRefused {
		return "", errors.New("the NLRI changes up to this filter cannot be applied: " + rewrite.refusal.reason)
	}
	if rewrite.modFail.failed() {
		return "", errors.New("the changes up to this filter cannot be applied: " + rewrite.modFail.String())
	}
	if rewrite.payload == nil {
		return textBefore, nil
	}
	shown, err := displayUpdate(wireu.NewWireUpdate(rewrite.payload, dry.ctxID))
	if err != nil {
		return "", errors.Join(errTraceRender, err)
	}
	return shown.text(), nil
}

// libraryRewriteText renders a member's whole-body rewrite for its
// text-after: the body checked by decodeFilterRawOverride, the check the
// live run makes before it sends the body, then shown as the chain leaves
// it. An empty answer changes nothing, as on the live run. Display only.
func libraryRewriteText(raw []byte, dry *libraryDryRun, textBefore string) (string, error) {
	override, err := decodeFilterRawOverride(raw)
	if err != nil {
		return "", errors.Join(errTraceRender, err)
	}
	if override == nil {
		return textBefore, nil
	}
	shown, err := displayUpdate(wireu.NewWireUpdate(override, dry.ctxID))
	if err != nil {
		return "", errors.Join(errTraceRender, err)
	}
	return shown.text(), nil
}

// errTraceRender is joined to why a member's rewritten UPDATE cannot be shown.
var errTraceRender = errors.New("the UPDATE as rewritten up to this filter cannot be shown")

// libraryMember answers the library chain of the one member ref names, for a
// single-filter override (Chain.Only); false when the chain holds none.
func libraryMember(library filterapi.LibraryChain, ref string) (filterapi.LibraryChain, bool) {
	chain, ok := library.(*policychain.Chain)
	if !ok {
		panic("BUG: reactor: a policy's library chain is not a *policychain.Chain")
	}
	only, ok := chain.Only(ref)
	if !ok {
		return nil, false
	}
	return only, true
}

// libraryTraceEntry renders one member's step as a dry-run trace entry.
func libraryTraceEntry(step policychain.MemberTrace) plugin.PolicyTraceEntry {
	entry := plugin.PolicyTraceEntry{Filter: step.Name, Canonical: step.Name}
	if _, filter, ok := strings.Cut(step.Name, ":"); ok {
		entry.Filter = filter
	}
	switch step.Step {
	case policychain.TracePass:
		entry.Action = dryRunActionAccept
		if step.Sets != nil && !step.Sets.Empty() {
			entry.Action = dryRunActionModify
			entry.Delta = string(step.Sets.AppendText(nil))
		}
	case policychain.TraceReject, policychain.TraceFailClosed:
		entry.Action = dryRunActionReject
	case policychain.TraceWithdraw:
		entry.Action = dryRunActionWithdraw
	case policychain.TraceRewrite:
		// The member rewrote the body: a modify with no sets to show, its
		// text-after the body it answered (libraryRewriteText).
		entry.Action = dryRunActionModify
	case policychain.TraceFailOpen:
		entry.Action = dryRunActionAccept
	case policychain.TraceUnspecified:
		panic("BUG: reactor: a library trace step is unspecified")
	}
	if step.Err != nil {
		entry.Error = step.Err.Error()
	}
	if len(step.Rules) > 0 {
		entry.Rules = make([]plugin.PolicyRuleTrace, len(step.Rules))
		for i, rt := range step.Rules {
			entry.Rules[i] = plugin.PolicyRuleTrace{
				Statement: rt.Statement,
				Rule:      rt.Rule,
				Matched:   rt.Matched,
				Action:    rt.Action,
				Delta:     rt.Delta,
				Prefix:    rt.Prefix,
			}
		}
	}
	return entry
}
