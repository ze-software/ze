// Design: docs/architecture/core-design.md — the in-process BGP chain, display-only trace
// Related: chain.go — Chain.run, which Trace shares with Run
// Related: sets.go — Sets, which AppendText renders

package policychain

import (
	"errors"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
)

// TraceStep is what one member did in a display-only run.
type TraceStep uint8

const (
	TraceUnspecified TraceStep = iota
	// TracePass: the member passed the route, and its sets folded.
	TracePass
	// TraceReject: the member rejected the route (a policy decision).
	TraceReject
	// TraceWithdraw: the member withdrew the route (a policy decision).
	TraceWithdraw
	// TraceFailClosed: the member failed, and its on-error rejected the route.
	TraceFailClosed
	// TraceFailOpen: the member failed, and its on-error passed the route on
	// with none of its sets.
	TraceFailOpen
	// TraceRewrite: the member rewrote the whole UPDATE body (an external
	// member's raw answer), which ends the run before the chain's final.
	// Raw holds the body it answered.
	TraceRewrite
)

// RuleTrace records one statement rule's evaluation during a display-only trace.
type RuleTrace struct {
	Statement string
	Rule      string
	Matched   bool
	Action    string
	Delta     string
	Prefix    string
}

// MemberTrace is one member's step of a display-only run.
type MemberTrace struct {
	// Name is the member's reference: the instance name, or plugin:filter.
	Name string
	Step TraceStep
	// Err is the failure of a TraceFailClosed or TraceFailOpen step.
	Err error
	// Sets is what a passing member asked, resolved as it folded; nil for
	// every other step. It is the run's scratch: valid only during the call.
	Sets *Sets
	// Rules holds per-rule evaluation steps for a policy statement member
	// during display-only Trace / RunGrouped calls; nil on live runs and
	// non-statement members.
	Rules []RuleTrace
	// Raw is the whole UPDATE body a TraceRewrite member answered, after
	// the member's framing check; nil for every other step. The reactor's
	// caller also validates and normalizes it before the member returns.
	// It is valid only during the call.
	Raw []byte
	// chain, view and run are the run this step belongs to, for Apply.
	chain *Chain
	view  *policyview.View
	run   *RunSets
}

// errTraceOutsideRun is answered by Apply on a MemberTrace no Trace recorded.
var errTraceOutsideRun = errors.New("policychain: a member trace applied outside the run that recorded it")

// Apply writes the sets the chain folded up to this step as ModAccumulator
// operations, as Chain.Apply writes them after an accepting run, and answers
// those folded sets: a passing member's included, a failed member's none. It
// is display only (show policy test renders each member's rewritten UPDATE),
// and valid only during the record call, as Sets is.
func (t MemberTrace) Apply(acc *filterapi.ModAccumulator) (*Sets, error) {
	if t.chain == nil {
		return nil, errTraceOutsideRun
	}
	return &t.run.folded, t.chain.Apply(t.view, t.run, acc)
}

// Trace judges the route view holds exactly as Run does, and hands record
// each member's step in order. It is display only (show policy test): a
// failure is neither counted in Refused nor logged, because no route was
// refused. The caller owns view and sets as for Run.
func (c *Chain) Trace(view *policyview.View, sets *RunSets, record func(MemberTrace)) Outcome {
	if record == nil {
		panic("BUG: policychain: Trace without a recorder")
	}
	return c.run(view, sets, func(step MemberTrace) {
		step.chain, step.view, step.run = c, view, sets
		record(step)
	})
}

// Only answers a chain of c's one member named name, under c's final, for
// show policy test's single-filter override: the text path's
// Policy.WithFilters keeps the final the same way. name is the member's
// reference, as MemberTrace.Name gives it. The chain is display only: it
// shares c's compiled member, and its Refused starts at zero. false when c
// holds no member of that name.
func (c *Chain) Only(name string) (*Chain, bool) {
	plain := name
	if _, after, ok := strings.Cut(name, ":"); ok {
		plain = after
	}
	for i := range c.members {
		tn := traceName(&c.members[i])
		if tn != name && (c.members[i].external != nil || tn != plain) {
			continue
		}
		hasPerPrefix := c.members[i].statement != nil && c.members[i].statement.perPrefix
		return &Chain{attachment: c.attachment, members: c.members[i : i+1 : i+1], final: c.final, unconfigured: c.unconfigured,
			hasPerPrefixStatement: hasPerPrefix, bases: c.bases,
			localPreference: c.localPreference, med: c.med, community: c.community, prefix: c.prefix,
			origin: c.origin, nextHop: c.nextHop, aigp: c.aigp, large: c.large, extended: c.extended}, true
	}
	return nil, false
}

// traceName is the reference a trace names m by: the instance name, or
// plugin:filter for an external member.
func traceName(m *member) string {
	if m.external != nil {
		return m.external.plugin + ":" + m.external.filter
	}
	return m.name
}

// traceStep hands record one member's step, and does nothing on a live run.
func traceStep(record func(MemberTrace), m *member, step TraceStep, err error, sets *Sets) {
	if record == nil {
		return
	}
	record(MemberTrace{Name: traceName(m), Step: step, Err: err, Sets: sets})
}

// traceStatementStep hands record one statement member's step together with
// its per-rule trace entries, and does nothing on a live run.
func traceStatementStep(record func(MemberTrace), m *member, step TraceStep, sets *Sets, rules []RuleTrace) {
	if record == nil {
		return
	}
	var copied []RuleTrace
	if len(rules) > 0 {
		copied = make([]RuleTrace, len(rules))
		copy(copied, rules)
	}
	record(MemberTrace{Name: traceName(m), Step: step, Sets: sets, Rules: copied})
}

// traceRewrite hands record a member's whole-body rewrite, and does nothing
// on a live run.
func traceRewrite(record func(MemberTrace), m *member, raw []byte) {
	if record == nil {
		return
	}
	record(MemberTrace{Name: traceName(m), Step: TraceRewrite, Raw: raw})
}

// AppendText appends the sets as one line of text for an operator, in the
// directive words the text filter answer uses where one exists:
// "local-preference 200 med 50 community add 65001:100 as-path-prepend 2".
// A numeric set is shown resolved when the chain resolved it (a passing
// member's sets), else as its action. It is display only, never parsed back.
func (s *Sets) AppendText(buf []byte) []byte {
	if s.written&setKindLocalPreference.bit() != 0 {
		buf = appendNumericText(buf, "local-preference", s.localPreference.replace, uint64(s.localPreference.base), s.localPreference.delta)
	}
	if s.written&setKindMED.bit() != 0 && s.med.remove {
		buf = appendWord(buf, "med remove")
	} else if s.written&setKindMED.bit() != 0 {
		buf = appendNumericText(buf, "med", s.med.replace, uint64(s.med.base), s.med.delta)
	}
	for _, community := range s.communityRemove[:s.communityRemN] {
		buf = appendCommunityText(appendWord(buf, "community remove"), community)
	}
	for _, community := range s.communityAdd[:s.communityAddN] {
		buf = appendCommunityText(appendWord(buf, "community add"), community)
	}
	switch s.intents.removePrivate {
	case RemovePrivateStrip:
		buf = appendWord(buf, "remove-private-as")
	case RemovePrivatePeerAS:
		buf = appendWord(buf, "remove-private-as replace-peer")
	case RemovePrivateUnspecified:
	}
	if s.intents.prepend > 0 {
		buf = strconv.AppendUint(appendWord(buf, "as-path-prepend "), uint64(s.intents.prepend), 10)
	}
	for section := NLRISectionAnnounce; section < nlriSectionCount; section++ {
		for _, offset := range s.intents.drops[section] {
			buf = appendWord(buf, "nlri drop")
			buf = append(buf, ' ')
			buf = append(buf, nlriSectionWords[section]...)
			buf = strconv.AppendUint(append(buf, " offset "...), uint64(offset), 10)
		}
	}
	for _, fam := range s.intents.families[:s.intents.familiesN] {
		buf = append(appendWord(buf, "family strip "), fam.String()...)
	}
	return s.appendAttributesText(buf)
}

// nlriSectionWords names each section in AppendText.
var nlriSectionWords = [nlriSectionCount]string{
	NLRISectionAnnounce:  "announce",
	NLRISectionWithdrawn: "withdrawn",
	NLRISectionMPReach:   "mp-reach",
	NLRISectionMPUnreach: "mp-unreach",
}

// appendWord appends word, with a separating space after earlier text.
func appendWord(buf []byte, word string) []byte {
	if len(buf) > 0 {
		buf = append(buf, ' ')
	}
	return append(buf, word...)
}

// appendNumericText renders the field's own replacement width: LOCAL_PREF and
// MED supply their base, and AIGP supplies its eight-octet metric.
func appendNumericText(buf []byte, name string, replace bool, base uint64, delta int64) []byte {
	buf = appendWord(buf, name)
	if replace {
		if delta == 0 {
			return strconv.AppendUint(append(buf, ' '), base, 10)
		}
		buf = strconv.AppendUint(append(buf, " set "...), base, 10)
	}
	if delta >= 0 {
		return strconv.AppendInt(append(buf, " increment "...), delta, 10)
	}
	return strconv.AppendInt(append(buf, " decrement "...), -delta, 10)
}

// appendCommunityText appends " ASN:value", RFC 1997's display form.
func appendCommunityText(buf []byte, community uint32) []byte {
	buf = strconv.AppendUint(append(buf, ' '), uint64(community>>16), 10)
	return strconv.AppendUint(append(buf, ':'), uint64(community&0xffff), 10)
}
