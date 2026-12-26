// Design: docs/architecture/core-design.md -- The in-process BGP chain, a plugin's filter as a chain member
// Related: chain.go -- Run, which judges an external member through judgeExternal
// Related: external_intents.go -- the named intents of a reply's sets
// Related: ../policyview/fields_json.go -- AppendFields, the fields an external member is sent
//
// A chain member may be a filter a plugin runs, named `<plugin>:<filter>` in
// config. The chain sends it the fields it declared, read through the same
// view the in-process members read, so it sees every value an earlier member
// set (read-after-set, AC-13). Its answer's sets fold into the same Sets an
// in-process member writes, so both kinds produce the same UPDATE bytes
// (D-5). A set the filter did not declare, a field the attachment does not
// let a filter set, an action the field does not take and a value of the
// wrong shape each fail the route under the filter's on-error, and none of
// that route's sets apply (D-9).

package policychain

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Member names one chain member: a filter instance of the policy registry, a
// built-in engine next-hop step (next-hop:auto, next-hop:self,
// next-hop:unchanged), or, when Plugin is set, the filter Name that plugin
// declared at Stage 1.
type Member struct {
	Name   string
	Plugin string
	// AutoDefault marks the engine-appended trailing next-hop:auto step (D-2,
	// D-3, D-5). Valid only when Plugin is empty and Name is BuiltinNextHopAuto.
	AutoDefault bool
}

// ExternalDeclaration is what a plugin declared for one filter at Stage 1.
type ExternalDeclaration struct {
	// Reads holds vocabulary field names, and rpc.FilterFieldRaw for the raw
	// UPDATE body. A filter that declares none fails every route it is
	// asked to judge (errExternalNoReads).
	Reads []string
	// Sets holds the vocabulary fields the filter may set.
	Sets    []string
	OnError rpc.OnErrorPolicy
	// Readvertise is set when the filter opts into the stale readvertise
	// rail (rpc.FilterDecl.Readvertise).
	Readvertise bool
	// JudgesFinal is set when the filter runs again over a body the export
	// chain rewrote (rpc.FilterDecl.JudgesFinal).
	JudgesFinal bool
}

// ExternalCaller reaches the filters plugins run. It MUST be safe for
// concurrent use: every goroutine that runs a chain calls it.
type ExternalCaller interface {
	// FilterDeclaration answers what plugin declared for filter, ok false
	// when it has declared no such filter (it has not reached Stage 1, or
	// it has gone).
	FilterDeclaration(plugin, filter string) (ExternalDeclaration, bool)
	// CallFilter judges route by plugin's filter and answers its verdict:
	// through the plugin's typed filter slot, the view read in place, when the
	// plugin runs internal, and in a filter-update batch bounded by
	// rpc.FilterUpdateTimeout, the fields encoded, when it runs forked
	// (D-12). It MUST NOT keep route past its return.
	CallFilter(plugin string, route *rpc.FilterRoute) (*rpc.FilterUpdateOutput, error)
}

// ExternalRoute is what an external member needs beside the view: the caller,
// the direction and peer the message names, and the raw body a filter that
// declared rpc.FilterFieldRaw is sent. Raw is borrowed for the run; the
// caller MUST clear the route (SetRoute(ExternalRoute{})) before the RunSets
// returns to a pool.
type ExternalRoute struct {
	Caller          ExternalCaller
	NetworkInstance string // Network instance name, or "" for default
	Direction       string // "import" or "export"
	Peer            string
	PeerAS          uint32
	Raw             []byte
	// Readvertise marks a run of the stale readvertise rail (RFC 9494
	// Section 4.3): only the external members whose declaration opts in run,
	// every other member is passed over, and a route reaching the end of the
	// chain is accepted, since the operator's export policy already judged
	// the route when it was first advertised (Chain.readvertiseRuns).
	Readvertise bool
	// SkipReadvertise passes over exactly the members Readvertise runs. The
	// stale rail sets it for its run of the operator's members on a route the
	// current policy has not judged, then runs the opted members over the result,
	// so what they owe is not undone by a later member. With Readvertise also set
	// no member runs.
	SkipReadvertise bool
	// SkipRPKIValidation passes over members that evaluate rpki-validation-state
	// during the first egress policy pass so that all non-validating egress
	// policy (such as remove-private-as and AS_PATH edits) runs first
	// (RFC 8893 Section 1).
	SkipRPKIValidation bool
	// JudgeRPKIValidation runs only members that evaluate rpki-validation-state
	// over the post-policy body (with egress configuration applied to the
	// effective origin AS) and then applies the chain's final (RFC 8893 Section 1).
	JudgeRPKIValidation bool
	// PriorAccept records that the non-RPKI egress pass (SkipRPKIValidation)
	// already ended with an immediate DecisionAccept, so JudgeRPKIValidation
	// keeps that acceptance when every RPKI member passes rather than falling
	// into a rejecting chain final.
	PriorAccept bool
	// JudgeFinal marks a pass over a body the chain already rewrote: only the
	// external members whose declaration asks for it run, and a route reaching
	// the end of the pass is accepted, since the chain's final already decided it
	// (Chain.judgesFinalRuns). With Readvertise also set a member must declare
	// both, because a filter that does not opt into that rail is not run on it.
	JudgeFinal bool
	// BodyRewritten says the view holds a body other than Raw, the route as the
	// chain received it. A raw answer replaces the whole body from Raw, so here it
	// would discard the rewrite, and it is refused (errExternalRawAfterSets).
	BodyRewritten bool
}

// externalMember is the plugin side of a member.
type externalMember struct {
	plugin, filter string
	// metaSettable holds, one bit per policyview.Metadata slot, the metadata
	// fields the attachment lets this filter set (metadataSettable).
	metaSettable uint8
	// numberSettable holds, one bit per policyview.AttributeNumber slot, the
	// owner-registered attributes this filter may set
	// (attributeNumbersSettable).
	numberSettable uint8
	// treatmentSettable holds, one bit per policyview.Treatment, the
	// treatments the attachment lets this filter set (treatmentsSettable).
	treatmentSettable uint8
}

// fieldsOctets is the starting capacity of the fields object RunSets keeps:
// a prefix, an AS path and a few communities fit, and a larger route grows
// the slice once, then keeps it.
const fieldsOctets = 512

var (
	errExternalUndeclared = errors.New("the plugin declares no such filter: it has not started, or it stopped")
	errExternalNoReads    = errors.New("the filter declares no field it reads, so Ze has nothing to send it; " +
		"declare its reads (docs/plugin-development/protocol.md, \"The Route Fields of filter-update\")")
	errExternalRawUndeclared = errors.New("the filter answered a raw rewrite but does not declare it reads raw")
	errExternalRawBesideSets = errors.New("the filter answered a raw rewrite beside sets; a rewrite replaces the " +
		"whole body, so it carries no sets")
	errExternalRawMalformed = errors.New("the filter answered a raw rewrite shorter than the 4 octets of an " +
		"UPDATE body's two length fields")
	errExternalRawSections  = errors.New("the filter answered a raw rewrite whose section lengths run past the body")
	errExternalRawAfterSets = errors.New("the filter answered a raw rewrite of the received body after an " +
		"earlier filter of the chain changed the route, which the rewrite would discard")
	errExternalAction = errors.New("the filter answered an action that is neither accept, reject nor modify")
	errExternalSetsOn = errors.New("the filter answered sets without action modify")
)

// externalVerdict is what an external member's answer asks beside its sets.
// A teardown is honored on import only (Run): on export the decision stands.
type externalVerdict struct {
	decision              Decision
	teardown              bool
	notifyCode, notifySub uint8
	// raw is a whole-body rewrite (D-4): terminal, it ends the chain.
	raw []byte
}

// judgeExternal sends m's filter the route view holds and folds its answer's
// sets into sets. It answers the on-error that decides a failure: the
// declared one, or reject when the filter is not declared.
func (c *Chain) judgeExternal(m *member, view *policyview.View, run *RunSets) (externalVerdict, rpc.OnErrorPolicy, error) {
	route := &run.route
	if route.Caller == nil {
		return externalVerdict{}, rpc.OnErrorReject, errors.New("no plugin server reaches the filter")
	}
	decl, ok := route.Caller.FilterDeclaration(m.external.plugin, m.external.filter)
	if !ok {
		return externalVerdict{}, rpc.OnErrorReject, errExternalUndeclared
	}
	if len(decl.Reads) == 0 {
		// A text-era declaration (FilterDecl.Attributes, no Reads): the text
		// update it expects no longer exists, so the route fails closed
		// rather than reaching a filter that judges nothing.
		return externalVerdict{}, rpc.OnErrorReject, errExternalNoReads
	}
	header := rpc.FilterUpdateInput{
		NetworkInstance: route.NetworkInstance,
		Filter:          m.external.filter,
		Direction:       route.Direction,
		Peer:            route.Peer,
		PeerAS:          route.PeerAS,
	}
	run.call.begin(run, view, decl.Reads)
	defer run.call.end()
	call := rpc.ViewFilterRoute(&header, &run.call)
	out, err := route.Caller.CallFilter(m.external.plugin, &call)
	if err != nil {
		return externalVerdict{}, decl.OnError, err
	}
	verdict, err := externalAnswer(out, &decl, m.settable, m.external, &run.member, intentTarget{
		view: view, prefix: c.prefix, importSide: route.Direction == directionImport,
	})
	return verdict, decl.OnError, err
}

// externalAnswer maps one reply onto a decision and the member's sets.
func externalAnswer(out *rpc.FilterUpdateOutput, decl *ExternalDeclaration, settable setMask, member *externalMember, sets *Sets, target intentTarget) (externalVerdict, error) {
	verdict := externalVerdict{teardown: out.Teardown, notifyCode: out.NotifyCode, notifySub: out.NotifySubcode}
	switch out.Action {
	case rpc.FilterAccept, rpc.FilterReject, rpc.FilterWithdraw:
		if len(out.Sets) > 0 {
			return verdict, errExternalSetsOn
		}
		verdict.decision = DecisionPass
		if out.Action == rpc.FilterReject {
			verdict.decision = DecisionReject
		}
		if out.Action == rpc.FilterWithdraw {
			verdict.decision = DecisionWithdraw
		}
		return verdict, nil
	case rpc.FilterModify:
		if len(out.Raw) > 0 {
			return rawAnswer(verdict, out, decl)
		}
		if err := applyExternalSets(sets, decl, settable, member, out.Sets, target); err != nil {
			return verdict, refusedSet{err: err}
		}
		verdict.decision = DecisionPass
		return verdict, nil
	case rpc.FilterUnspecified:
	}
	return verdict, errExternalAction
}

// rawAnswer checks a whole-body rewrite (D-4): the filter declared raw, the
// answer carries no sets, and both UPDATE sections stay inside the body.
//
// RFC 4271 Section 4.3: "Withdrawn Routes Length:" and "Total Path Attribute
// Length:" are each a 2-octet unsigned integer, so an UPDATE body is at least
// 4 octets. The engine caller pairs the framing check and applies its
// mandatory wire normalization before the answer reaches this member
// (reactor libraryCaller, decodeFilterRawOverride).
func rawAnswer(verdict externalVerdict, out *rpc.FilterUpdateOutput, decl *ExternalDeclaration) (externalVerdict, error) {
	if !slices.Contains(decl.Reads, rpc.FilterFieldRaw) {
		return verdict, errExternalRawUndeclared
	}
	if len(out.Sets) > 0 {
		return verdict, errExternalRawBesideSets
	}
	if len(out.Raw) < 4 {
		return verdict, errExternalRawMalformed
	}
	if _, err := wire.ParseUpdateSections(out.Raw); err != nil {
		return verdict, errExternalRawSections
	}
	verdict.decision = DecisionPass
	verdict.raw = out.Raw
	return verdict, nil
}

// applyExternalSets writes a reply's sets through the Sets methods an
// in-process member calls (D-5). The first refused set fails the route, and
// the caller discards the member's Sets, so none of the route's sets apply.
// target is what the named intents resolve against.
func applyExternalSets(sets *Sets, decl *ExternalDeclaration, settable setMask, member *externalMember, replies []rpc.FilterSet, target intentTarget) error {
	readIntents := externalIntentsOfReads(decl.Reads)
	for i := range replies {
		set := &replies[i]
		if m, ok := policyview.MetadataNamed(set.Field); ok {
			if err := applyExternalMetadata(sets, decl, member.metaSettable, m, set); err != nil {
				return err
			}
			continue
		}
		if t, ok := policyview.TreatmentNamed(set.Field); ok {
			if err := applyExternalTreatment(sets, decl, member.treatmentSettable, t, set); err != nil {
				return err
			}
			continue
		}
		if attr, ok := policyview.AttributeNumberNamed(set.Field); ok {
			if err := applyExternalAttributeNumber(sets, decl, member.numberSettable, attr, set); err != nil {
				return err
			}
			continue
		}
		kind, ok := kindNamed(set.Field)
		if !ok || readIntents&kind.bit() == 0 {
			if err := externalMaySet(decl, settable, set.Field, kind, ok); err != nil {
				return err
			}
		}
		if err := applyExternalSet(sets, kind, set, target); err != nil {
			return fmt.Errorf("%s %s: %w", set.Field, set.Action, err)
		}
	}
	return nil
}

// externalMaySet refuses a reply's set of a field the filter did not declare
// it sets, that no BGP chain can set, or that the attachment does not let a
// filter set. kind and known are what kindNamed answered for field.
func externalMaySet(decl *ExternalDeclaration, settable setMask, field string, kind setKind, known bool) error {
	if !slices.Contains(decl.Sets, field) {
		return fmt.Errorf("%w: %s", errUndeclaredSet, field)
	}
	if !known {
		return fmt.Errorf("sets %q, which no BGP chain can set", field)
	}
	if settable&kind.bit() == 0 {
		return fmt.Errorf("sets %s, which a filter at this attachment may not set", field)
	}
	return nil
}

// externalIntentsOfReads answers the per-route intents a plugin filter's
// declared reads admit, as intentsOfReads does for an in-process member: a
// filter that reads prefix may answer a prefix remove, one that reads family
// a family remove, with no set declaration (D-5).
func externalIntentsOfReads(reads []string) setMask {
	var mask setMask
	for _, kind := range [...]setKind{setKindPrefix, setKindFamily} {
		if slices.Contains(reads, setKindFields[kind].String()) {
			mask |= kind.bit()
		}
	}
	return mask
}

func applyExternalSet(sets *Sets, kind setKind, set *rpc.FilterSet, target intentTarget) error {
	switch kind {
	case setKindMED:
		if set.Action == rpc.FilterSetActionRemove {
			return removeMED(sets, target)
		}
		return applyNumericSet(sets, kind, set)
	case setKindLocalPreference, setKindAIGP:
		return applyNumericSet(sets, kind, set)
	case setKindOrigin, setKindNextHop, setKindLargeCommunity, setKindExtendedCommunity:
		return applyAttributeSet(sets, kind, set, target)
	case setKindCommunity:
		community, err := communityValue(set.Value)
		if err != nil {
			return err
		}
		switch set.Action {
		case rpc.FilterSetActionAdd:
			return sets.AddCommunity(community)
		case rpc.FilterSetActionRemove:
			return sets.RemoveCommunity(community)
		case rpc.FilterSetActionSet, rpc.FilterSetActionIncrement, rpc.FilterSetActionDecrement,
			rpc.FilterSetActionPrepend:
		}
		return errors.New("the field takes add or remove")
	case setKindASPath:
		return applyASPathIntent(sets, set)
	case setKindPrefix:
		return applyPrefixIntent(sets, set, target)
	case setKindFamily:
		return applyFamilyIntent(sets, set)
	case setKindUnspecified, setKindCount:
	}
	return fmt.Errorf("BUG: policychain: set kind %d has no external form", kind)
}

// kindNamed answers the set kind whose vocabulary field is named name.
func kindNamed(name string) (setKind, bool) {
	for kind := setKindLocalPreference; kind < setKindCount; kind++ {
		if setKindFields[kind].String() == name {
			return kind, true
		}
	}
	return setKindUnspecified, false
}

// numericActionOf maps the open wire action onto a numeric action.
func numericActionOf(action rpc.FilterSetAction) (NumericAction, bool) {
	switch action {
	case rpc.FilterSetActionSet:
		return NumericActionSet, true
	case rpc.FilterSetActionIncrement:
		return NumericActionIncrement, true
	case rpc.FilterSetActionDecrement:
		return NumericActionDecrement, true
	case rpc.FilterSetActionAdd, rpc.FilterSetActionRemove, rpc.FilterSetActionPrepend:
	}
	return NumericActionUnspecified, false
}

// communityValue reads a community string, the shape the UPDATE event's attr
// map writes ("65000:100").
func communityValue(value []byte) (uint32, error) {
	text, ok := plainString(value)
	if !ok {
		return 0, errors.New("the value is not a community string such as \"65000:100\"")
	}
	community, err := attribute.ParseCommunity(text)
	if err != nil {
		return 0, err
	}
	return community, nil
}

// externalSettable answers the kinds the attachment lets a filter set, the
// mask an external member's writes are checked against beside its own
// declaration (D-9). policy.CheckDeclaredFilter makes the judgement Stage 1
// made of the declaration, field by field.
func externalSettable(attachment, reference string) setMask {
	var mask setMask
	for kind := setKindLocalPreference; kind < setKindCount; kind++ {
		if policy.CheckDeclaredFilter(attachment, reference, nil, []string{setKindFields[kind].String()}) == nil {
			mask |= kind.bit()
		}
	}
	return mask
}
