// Design: docs/architecture/core-design.md -- in-process BGP policy statement rule operations and inline community conditions
// Related: statement.go -- BGP statement compiler and evaluator
// Related: sets.go -- Sets, which rule operations write into
// Related: sets_attributes.go -- attribute sets and next-hop validation
// RFC: standards/rfc/short/rfc4271.md -- Section 5.1.4 and Section 9.1.2.2 restrict MED deletion to import chains
// RFC: standards/rfc/short/rfc1997.md -- COMMUNITIES attribute wire format
// RFC: standards/rfc/short/rfc4360.md -- EXTENDED COMMUNITIES attribute wire format
// RFC: standards/rfc/short/rfc8092.md -- LARGE COMMUNITIES attribute wire format

package policychain

import (
	"bytes"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	stmtAttrLocalPref       = "local-preference"
	stmtAttrMED             = "med"
	stmtAttrOrigin          = "origin"
	stmtAttrNextHop         = "next-hop"
	stmtAttrASPathPrepend   = "as-path-prepend"
	stmtAttrAIGP            = "aigp"
	stmtAttrCommunity       = "community"
	stmtAttrLargeCommunity  = "large-community"
	stmtAttrExtCommunity    = "extended-community"
	stmtLeafCommAdd         = "community-add"
	stmtLeafCommRemove      = "community-remove"
	stmtLeafLargeCommAdd    = "large-community-add"
	stmtLeafLargeCommRemove = "large-community-remove"
	stmtLeafExtCommAdd      = "extended-community-add"
	stmtLeafExtCommRemove   = "extended-community-remove"

	attachmentBGPExport = "bgp export"
)

// inlineCommunityWire holds one pre-parsed community value in wire octets so
// runtime matching scans the attribute bytes directly with zero allocations.
type inlineCommunityWire struct {
	value  [12]byte
	octets int
}

// inlineCommunityGroup checks that the route's community attribute of one kind
// carries at least one of values (OR within one leaf-list).
type inlineCommunityGroup struct {
	reader policyview.Reader
	values []inlineCommunityWire
}

// compiledNumericOp holds one pre-parsed numeric attribute edit for a rule.
type compiledNumericOp struct {
	action NumericAction
	value  uint32
	remove bool
}

// compiledRuleOps holds all pre-parsed BGP attribute edits for one statement
// rule, ready for zero-allocation application into Sets.
type compiledRuleOps struct {
	hasLocalPref    bool
	localPref       compiledNumericOp
	hasMED          bool
	med             compiledNumericOp
	hasOrigin       bool
	origin          attribute.Origin
	hasNextHop      bool
	nextHop         NextHopIntent
	hasAIGP         bool
	aigp            compiledNumericOp
	asPathPrepend   uint8
	communityAdd    []uint32
	communityRemove []uint32
	largeAdd        []attribute.LargeCommunity
	largeRemove     []attribute.LargeCommunity
	extendedAdd     []attribute.ExtendedCommunity
	extendedRemove  []attribute.ExtendedCommunity
	// logDelta caches the human-readable delta string emitted when bgp.filter
	// INFO logging is enabled so the hot path performs zero formatting work.
	logDelta string
}

// matches reports whether view carries any community in g.values. It allocates
// nothing and fails closed on a malformed attribute.
func (g *inlineCommunityGroup) matches(view *policyview.View) (bool, error) {
	attr, err := view.Read(g.reader)
	if err != nil {
		return false, err
	}
	if !attr.Present() {
		return false, nil
	}
	wire := attr.Wire()
	for i := range g.values {
		v := &g.values[i]
		if wireCarriesCommunity(wire, v.value[:v.octets]) {
			return true, nil
		}
	}
	return false, nil
}

// wireCarriesCommunity reports whether attr contains needle at an aligned
// community boundary.
//
// RFC 1997: "The attribute consists of a set of four octet values, each of
// which specify a community."
// RFC 4360 Section 2: "Two extended communities are declared equal only when
// all 8 octets of the community are equal."
// RFC 8092 Section 3: "Each BGP Large Community value is encoded as a 12-octet
// quantity, as follows:"
func wireCarriesCommunity(attr, needle []byte) bool {
	step := len(needle)
	for off := 0; off+step <= len(attr); off += step {
		if bytes.Equal(attr[off:off+step], needle) {
			return true
		}
	}
	return false
}

// applyTo writes every operation in ops into sets without heap allocation.
func (ops *compiledRuleOps) applyTo(sets *Sets) error {
	if ops.hasLocalPref {
		if err := sets.LocalPreference(ops.localPref.action, ops.localPref.value); err != nil {
			return err
		}
	}
	if ops.hasMED {
		if ops.med.remove {
			sets.RemoveMED()
		} else if err := sets.MED(ops.med.action, ops.med.value); err != nil {
			return err
		}
	}
	if ops.hasOrigin {
		if err := sets.Origin(ops.origin); err != nil {
			return err
		}
	}
	if ops.hasNextHop {
		if ops.nextHop.Mode == NextHopModeExplicit {
			if err := sets.NextHop(ops.nextHop.Addr); err != nil {
				return err
			}
		} else if err := sets.NextHopMode(ops.nextHop.Mode, false); err != nil {
			return err
		}
	}
	if ops.hasAIGP {
		if err := sets.AIGP(ops.aigp.action, ops.aigp.value); err != nil {
			return err
		}
	}
	if ops.asPathPrepend > 0 {
		if err := sets.PrependASPath(ops.asPathPrepend); err != nil {
			return err
		}
	}
	for _, c := range ops.communityAdd {
		if err := sets.AddCommunity(c); err != nil {
			return err
		}
	}
	for _, c := range ops.communityRemove {
		if err := sets.RemoveCommunity(c); err != nil {
			return err
		}
	}
	for _, lc := range ops.largeAdd {
		if err := sets.AddLargeCommunity(lc); err != nil {
			return err
		}
	}
	for _, lc := range ops.largeRemove {
		if err := sets.RemoveLargeCommunity(lc); err != nil {
			return err
		}
	}
	for _, ec := range ops.extendedAdd {
		if err := sets.AddExtendedCommunity(ec); err != nil {
			return err
		}
	}
	for _, ec := range ops.extendedRemove {
		if err := sets.RemoveExtendedCommunity(ec); err != nil {
			return err
		}
	}
	return nil
}

// isExportAttachment reports whether attachment names a BGP export chain.
func isExportAttachment(attachment string) bool {
	if attachment == attachmentBGPExport {
		return true
	}
	return strings.HasSuffix(attachment, " export")
}

// parseInlineCommunities extracts and compiles BGP inline community leaf-lists
// (community, large-community, extended-community) from whenCfg and returns a
// filtered copy of whenCfg without those keys for policy.CompileWhen.
func parseInlineCommunities(stmtName, ruleName string, whenCfg map[string]any) ([]inlineCommunityGroup, map[string]any, error) {
	hasInline := false
	for _, key := range [...]string{stmtAttrCommunity, stmtAttrLargeCommunity, stmtAttrExtCommunity} {
		if _, ok := whenCfg[key]; ok {
			hasInline = true
			break
		}
	}
	if !hasInline {
		return nil, whenCfg, nil
	}

	specs := [...]struct {
		key   string
		kind  attribute.CommunityKind
		field policy.Field
	}{
		{stmtAttrCommunity, attribute.CommunityStandard, policy.FieldCommunity},
		{stmtAttrLargeCommunity, attribute.CommunityLarge, policy.FieldLargeCommunity},
		{stmtAttrExtCommunity, attribute.CommunityExtended, policy.FieldExtendedCommunity},
	}

	var groups []inlineCommunityGroup
	for _, sp := range specs {
		raw, present := whenCfg[sp.key]
		if !present {
			continue
		}
		texts, err := parseNonEmptyStringList(raw)
		if err != nil {
			return nil, nil, fmt.Errorf("statement %q rule %q: when %s: %w", stmtName, ruleName, sp.key, err)
		}
		reader, err := policyview.ReaderFor(sp.field)
		if err != nil {
			return nil, nil, fmt.Errorf("BUG: policychain: %w", err)
		}
		wires := make([]inlineCommunityWire, 0, len(texts))
		for _, text := range texts {
			wire, octets, err := attribute.CommunityWire(text, sp.kind)
			if err != nil {
				return nil, nil, fmt.Errorf("statement %q rule %q: when %s %q: %w", stmtName, ruleName, sp.key, text, err)
			}
			wires = append(wires, inlineCommunityWire{value: wire, octets: octets})
		}
		groups = append(groups, inlineCommunityGroup{reader: reader, values: wires})
	}

	filtered := make(map[string]any, len(whenCfg))
	for k, v := range whenCfg {
		if k == stmtAttrCommunity {
			continue
		}
		if k == stmtAttrLargeCommunity {
			continue
		}
		if k == stmtAttrExtCommunity {
			continue
		}
		filtered[k] = v
	}
	return groups, filtered, nil
}

// compileStatementRuleOps parses and validates set, del, increment, and
// decrement blocks for one BGP statement rule, enforcing mutual-exclusion and
// attachment-direction rules.
func compileStatementRuleOps(attachment, stmtName, ruleName string, ruleCfg map[string]any) (compiledRuleOps, bool, error) {
	var ops compiledRuleOps
	hasOps := false

	var lpOpKind, medOpKind, aigpOpKind string

	if rawSet, present := ruleCfg[policy.StatementOpSet]; present && rawSet != nil {
		setCfg, ok := rawSet.(map[string]any)
		if !ok {
			return compiledRuleOps{}, false, fmt.Errorf("statement %q rule %q: set is %T, want an attribute container", stmtName, ruleName, rawSet)
		}
		setAny, setLP, setMED, err := parseStatementSetBlock(attachment, stmtName, ruleName, setCfg, &ops)
		if err != nil {
			return compiledRuleOps{}, false, err
		}
		if setAny {
			hasOps = true
		}
		if setLP {
			lpOpKind = policy.StatementOpSet
		}
		if setMED {
			medOpKind = policy.StatementOpSet
		}
	}

	if rawDel, present := ruleCfg[policy.StatementOpDel]; present && rawDel != nil {
		delCfg, ok := rawDel.(map[string]any)
		if !ok {
			return compiledRuleOps{}, false, fmt.Errorf("statement %q rule %q: del is %T, want an attribute container", stmtName, ruleName, rawDel)
		}
		delMED, err := parseStatementDelBlock(attachment, stmtName, ruleName, delCfg)
		if err != nil {
			return compiledRuleOps{}, false, err
		}
		if delMED {
			if medOpKind != "" {
				return compiledRuleOps{}, false, conflictOpError(stmtName, ruleName, policy.StatementOpDel, medOpKind, stmtAttrMED)
			}
			medOpKind = policy.StatementOpDel
			ops.hasMED = true
			ops.med = compiledNumericOp{remove: true}
			hasOps = true
		}
	}

	if rawInc, present := ruleCfg[policy.StatementOpIncrement]; present && rawInc != nil {
		incCfg, ok := rawInc.(map[string]any)
		if !ok {
			return compiledRuleOps{}, false, fmt.Errorf("statement %q rule %q: increment is %T, want an attribute container", stmtName, ruleName, rawInc)
		}
		incAny, err := parseStatementIncDecBlock(stmtName, ruleName, policy.StatementOpIncrement, NumericActionIncrement, incCfg, &ops, &lpOpKind, &medOpKind, &aigpOpKind)
		if err != nil {
			return compiledRuleOps{}, false, err
		}
		if incAny {
			hasOps = true
		}
	}

	if rawDec, present := ruleCfg[policy.StatementOpDecrement]; present && rawDec != nil {
		decCfg, ok := rawDec.(map[string]any)
		if !ok {
			return compiledRuleOps{}, false, fmt.Errorf("statement %q rule %q: decrement is %T, want an attribute container", stmtName, ruleName, rawDec)
		}
		decAny, err := parseStatementIncDecBlock(stmtName, ruleName, policy.StatementOpDecrement, NumericActionDecrement, decCfg, &ops, &lpOpKind, &medOpKind, &aigpOpKind)
		if err != nil {
			return compiledRuleOps{}, false, err
		}
		if decAny {
			hasOps = true
		}
	}

	if hasOps {
		ops.logDelta = formatRuleLogDelta(&ops)
	}
	return ops, hasOps, nil
}

func formatRuleLogDelta(ops *compiledRuleOps) string {
	var tb textbuf.Buffer
	appendSep := func() {
		if tb.Len() > 0 {
			tb.Byte(' ')
		}
	}
	appendNum := func(name string, op compiledNumericOp) {
		appendSep()
		if op.remove {
			tb.Str(name).Str("-remove")
			return
		}
		tb.Str(name).Byte(' ')
		switch op.action {
		case NumericActionIncrement:
			tb.Byte('+').Uint(uint64(op.value))
		case NumericActionDecrement:
			tb.Byte('-').Uint(uint64(op.value))
		case NumericActionSet, NumericActionUnspecified:
			tb.Uint(uint64(op.value))
		}
	}
	if ops.hasLocalPref {
		appendNum(stmtAttrLocalPref, ops.localPref)
	}
	if ops.hasMED {
		appendNum(stmtAttrMED, ops.med)
	}
	if ops.hasOrigin {
		appendSep()
		tb.Str(stmtAttrOrigin).Byte(' ').Str(ops.origin.String())
	}
	if ops.hasNextHop {
		appendSep()
		tb.Str(stmtAttrNextHop).Byte(' ')
		if ops.nextHop.Addr.IsValid() {
			tb.Str(ops.nextHop.Addr.String())
		} else {
			tb.Str(ops.nextHop.Mode.String())
		}
	}
	if ops.asPathPrepend > 0 {
		appendSep()
		tb.Str(stmtAttrASPathPrepend).Byte(' ').Uint(uint64(ops.asPathPrepend))
	}
	if ops.hasAIGP {
		appendNum(stmtAttrAIGP, ops.aigp)
	}
	for _, c := range ops.communityAdd {
		appendSep()
		tb.Str(stmtLeafCommAdd).Byte(' ').Uint(uint64(c >> 16)).Byte(':').Uint(uint64(c & 0xffff))
	}
	for _, c := range ops.communityRemove {
		appendSep()
		tb.Str(stmtLeafCommRemove).Byte(' ').Uint(uint64(c >> 16)).Byte(':').Uint(uint64(c & 0xffff))
	}
	for _, c := range ops.largeAdd {
		appendSep()
		tb.Str(stmtLeafLargeCommAdd).Byte(' ').Str(c.String())
	}
	for _, c := range ops.largeRemove {
		appendSep()
		tb.Str(stmtLeafLargeCommRemove).Byte(' ').Str(c.String())
	}
	for _, c := range ops.extendedAdd {
		appendSep()
		tb.Str(stmtLeafExtCommAdd).Byte(' ').Str(c.String())
	}
	for _, c := range ops.extendedRemove {
		appendSep()
		tb.Str(stmtLeafExtCommRemove).Byte(' ').Str(c.String())
	}
	return tb.String()
}

func parseStatementSetBlock(attachment, stmtName, ruleName string, setCfg map[string]any, ops *compiledRuleOps) (hasOps, setLP, setMED bool, err error) {
	for _, key := range slices.Sorted(maps.Keys(setCfg)) {
		raw := setCfg[key]
		if raw == nil {
			continue
		}
		switch key {
		case stmtAttrLocalPref:
			v, parseErr := parseBoundedUint32(raw, 0, ^uint32(0))
			if parseErr != nil {
				return false, false, false, fmt.Errorf("statement %q rule %q: set %s %v is out of range; set an integer from 0 to 4294967295", stmtName, ruleName, key, raw)
			}
			ops.hasLocalPref = true
			ops.localPref = compiledNumericOp{action: NumericActionSet, value: v}
			hasOps, setLP = true, true
		case stmtAttrMED:
			v, parseErr := parseBoundedUint32(raw, 0, ^uint32(0))
			if parseErr != nil {
				return false, false, false, fmt.Errorf("statement %q rule %q: set %s %v is out of range; set an integer from 0 to 4294967295", stmtName, ruleName, key, raw)
			}
			ops.hasMED = true
			ops.med = compiledNumericOp{action: NumericActionSet, value: v}
			hasOps, setMED = true, true
		case stmtAttrOrigin:
			text, ok := raw.(string)
			if !ok {
				return false, false, false, fmt.Errorf("statement %q rule %q: set origin %v is %T; set igp, egp, or incomplete", stmtName, ruleName, raw, raw)
			}
			origin, valid := attribute.OriginFromText(text)
			if !valid {
				return false, false, false, fmt.Errorf("statement %q rule %q: set origin %q is invalid; set igp, egp, or incomplete", stmtName, ruleName, text)
			}
			ops.hasOrigin = true
			ops.origin = origin
			hasOps = true
		case stmtAttrNextHop:
			intent, parseErr := parseStatementNextHop(attachment, stmtName, ruleName, raw)
			if parseErr != nil {
				return false, false, false, parseErr
			}
			ops.hasNextHop = true
			ops.nextHop = intent
			hasOps = true
		case stmtAttrASPathPrepend:
			v, parseErr := parseBoundedUint32(raw, 1, ASPathPrependMax)
			if parseErr != nil {
				return false, false, false, fmt.Errorf("statement %q rule %q: set %s %v is outside 1 to %d", stmtName, ruleName, key, raw, ASPathPrependMax)
			}
			ops.asPathPrepend = uint8(v) //nolint:gosec // G115: bounded within 1..ASPathPrependMax (32)
			hasOps = true
		case stmtLeafCommAdd:
			vals, parseErr := parseStandardCommunityList(stmtName, ruleName, key, raw)
			if parseErr != nil {
				return false, false, false, parseErr
			}
			ops.communityAdd = vals
			hasOps = true
		case stmtLeafCommRemove:
			vals, parseErr := parseStandardCommunityList(stmtName, ruleName, key, raw)
			if parseErr != nil {
				return false, false, false, parseErr
			}
			ops.communityRemove = vals
			hasOps = true
		case stmtLeafLargeCommAdd:
			vals, parseErr := parseLargeCommunityList(stmtName, ruleName, key, raw)
			if parseErr != nil {
				return false, false, false, parseErr
			}
			ops.largeAdd = vals
			hasOps = true
		case stmtLeafLargeCommRemove:
			vals, parseErr := parseLargeCommunityList(stmtName, ruleName, key, raw)
			if parseErr != nil {
				return false, false, false, parseErr
			}
			ops.largeRemove = vals
			hasOps = true
		case stmtLeafExtCommAdd:
			vals, parseErr := parseExtCommunityList(stmtName, ruleName, key, raw)
			if parseErr != nil {
				return false, false, false, parseErr
			}
			ops.extendedAdd = vals
			hasOps = true
		case stmtLeafExtCommRemove:
			vals, parseErr := parseExtCommunityList(stmtName, ruleName, key, raw)
			if parseErr != nil {
				return false, false, false, parseErr
			}
			ops.extendedRemove = vals
			hasOps = true
		default:
			return false, false, false, fmt.Errorf(
				"statement %q rule %q: set %s changes an attribute that a BGP route does not carry; remove set %s from rule %q or attach this statement to a Loc-RIB/IGP chain",
				stmtName, ruleName, key, key, ruleName)
		}
	}
	return hasOps, setLP, setMED, nil
}

func parseStatementNextHop(attachment, stmtName, ruleName string, raw any) (NextHopIntent, error) {
	text, ok := raw.(string)
	if !ok {
		return NextHopIntent{}, fmt.Errorf("statement %q rule %q: set next-hop %v is %T; set self, unchanged, auto, or an IPv4/global IPv6 address", stmtName, ruleName, raw, raw)
	}
	if text == "" {
		return NextHopIntent{}, fmt.Errorf("statement %q rule %q: set next-hop is empty; set self, unchanged, auto, or an IPv4/global IPv6 address", stmtName, ruleName)
	}
	if mode, isMode := nextHopModeKeyword(text); isMode {
		if isImportAttachment(attachment) {
			var problem, why, fix textbuf.Buffer
			problem.Str("statement ").Quoted(stmtName).Str(" rule ").Quoted(ruleName).
				Str(" sets next-hop ").Quoted(text).Str(" on import chain ").Str(attachment)
			why.Str("next-hop ").Str(text).Str(" is an egress-only rewriting mode and cannot run on a BGP import chain")
			fix.Str("move statement ").Quoted(stmtName).Str(" to an export chain, or set an explicit IPv4 or global IPv6 next-hop address in rule ").Quoted(ruleName)
			return NextHopIntent{}, opererr.New(problem.String(), why.String(), fix.String())
		}
		return NextHopIntent{Mode: mode}, nil
	}
	addr, err := netip.ParseAddr(text)
	if err != nil {
		return NextHopIntent{}, fmt.Errorf("statement %q rule %q: set next-hop %q is not a valid IP address or mode (expected self, unchanged, auto, IPv4, or global IPv6 address)", stmtName, ruleName, text)
	}
	if err := validateExplicitNextHop(addr); err != nil {
		return NextHopIntent{}, fmt.Errorf("statement %q rule %q: set %w", stmtName, ruleName, err)
	}
	return NextHopIntent{Mode: NextHopModeExplicit, Addr: addr}, nil
}

func parseStatementDelBlock(attachment, stmtName, ruleName string, delCfg map[string]any) (bool, error) {
	delMED := false
	for _, key := range slices.Sorted(maps.Keys(delCfg)) {
		if key != stmtAttrMED {
			return false, fmt.Errorf("statement %q rule %q: del: unknown key %q (allowed: med)", stmtName, ruleName, key)
		}
		present, err := parsePresenceBool(delCfg[key])
		if err != nil {
			return false, fmt.Errorf("statement %q rule %q: del med: %w", stmtName, ruleName, err)
		}
		if !present {
			continue
		}
		// RFC 4271 Section 5.1.4: "If a BGP speaker is configured to remove the
		// MULTI_EXIT_DISC attribute from a route, then this removal MUST be done
		// prior to determining the degree of preference of the route and prior
		// to performing route selection (Decision Process phases 1 and 2)."
		// RFC 4271 Section 9.1.2.2 prohibits comparing EBGP MED in route
		// selection and subsequently stripping it on export.
		if isExportAttachment(attachment) {
			var problem, why, fix textbuf.Buffer
			problem.Str("statement ").Quoted(stmtName).Str(" rule ").Quoted(ruleName).
				Str(" configures del { med; } on export chain ").Str(attachment)
			why.Str("RFC 4271 Section 5.1.4 and Section 9.1.2.2 require MULTI_EXIT_DISC deletion to run on import before route selection, never on export")
			fix.Str("delete policy statement ").Str(stmtName).Str(" rule ").Str(ruleName).Str(" del med")
			return false, opererr.New(problem.String(), why.String(), fix.String())
		}
		delMED = true
	}
	return delMED, nil
}

func parseStatementIncDecBlock(
	stmtName, ruleName, opName string,
	action NumericAction,
	block map[string]any,
	ops *compiledRuleOps,
	lpOpKind, medOpKind, aigpOpKind *string,
) (bool, error) {
	hasOps := false
	for _, key := range slices.Sorted(maps.Keys(block)) {
		raw := block[key]
		if raw == nil {
			continue
		}
		switch key {
		case stmtAttrLocalPref:
			v, err := parseBoundedUint32(raw, 1, ^uint32(0))
			if err != nil {
				return false, fmt.Errorf("statement %q rule %q: %s %s %v must be an integer from 1 to 4294967295", stmtName, ruleName, opName, key, raw)
			}
			if *lpOpKind != "" {
				return false, conflictOpError(stmtName, ruleName, opName, *lpOpKind, key)
			}
			*lpOpKind = opName
			ops.hasLocalPref = true
			ops.localPref = compiledNumericOp{action: action, value: v}
			hasOps = true
		case stmtAttrMED:
			v, err := parseBoundedUint32(raw, 1, ^uint32(0))
			if err != nil {
				return false, fmt.Errorf("statement %q rule %q: %s %s %v must be an integer from 1 to 4294967295", stmtName, ruleName, opName, key, raw)
			}
			if *medOpKind != "" {
				return false, conflictOpError(stmtName, ruleName, opName, *medOpKind, key)
			}
			*medOpKind = opName
			ops.hasMED = true
			ops.med = compiledNumericOp{action: action, value: v}
			hasOps = true
		case stmtAttrAIGP:
			v, err := parseBoundedUint32(raw, 1, ^uint32(0))
			if err != nil {
				return false, fmt.Errorf("statement %q rule %q: %s %s %v must be an integer from 1 to 4294967295", stmtName, ruleName, opName, key, raw)
			}
			if *aigpOpKind != "" {
				return false, conflictOpError(stmtName, ruleName, opName, *aigpOpKind, key)
			}
			*aigpOpKind = opName
			ops.hasAIGP = true
			ops.aigp = compiledNumericOp{action: action, value: v}
			hasOps = true
		default:
			return false, fmt.Errorf("statement %q rule %q: %s: unsupported attribute %q (allowed: local-preference, med, aigp)", stmtName, ruleName, opName, key)
		}
	}
	return hasOps, nil
}

func conflictOpError(stmtName, ruleName, opA, opB, attr string) error {
	return fmt.Errorf("statement %q rule %q: %s %s conflicts with %s %s (mutually exclusive)", stmtName, ruleName, opA, attr, opB, attr)
}

func parseStandardCommunityList(stmtName, ruleName, leaf string, raw any) ([]uint32, error) {
	texts, err := parseNonEmptyStringList(raw)
	if err != nil {
		return nil, fmt.Errorf("statement %q rule %q: set %s: %w", stmtName, ruleName, leaf, err)
	}
	if len(texts) > communitiesMax {
		return nil, fmt.Errorf("statement %q rule %q: set %s: %w", stmtName, ruleName, leaf, ErrTooManyCommunities)
	}
	out := make([]uint32, 0, len(texts))
	for _, s := range texts {
		c, err := attribute.ParseCommunity(s)
		if err != nil {
			return nil, fmt.Errorf("statement %q rule %q: set %s %q: %w", stmtName, ruleName, leaf, s, err)
		}
		out = append(out, c)
	}
	return out, nil
}

func parseLargeCommunityList(stmtName, ruleName, leaf string, raw any) ([]attribute.LargeCommunity, error) {
	texts, err := parseNonEmptyStringList(raw)
	if err != nil {
		return nil, fmt.Errorf("statement %q rule %q: set %s: %w", stmtName, ruleName, leaf, err)
	}
	if len(texts) > communitiesMax {
		return nil, fmt.Errorf("statement %q rule %q: set %s: %w", stmtName, ruleName, leaf, ErrTooManyCommunities)
	}
	out := make([]attribute.LargeCommunity, 0, len(texts))
	for _, s := range texts {
		c, err := attribute.ParseLargeCommunity(s)
		if err != nil {
			return nil, fmt.Errorf("statement %q rule %q: set %s %q: %w", stmtName, ruleName, leaf, s, err)
		}
		out = append(out, c)
	}
	return out, nil
}

func parseExtCommunityList(stmtName, ruleName, leaf string, raw any) ([]attribute.ExtendedCommunity, error) {
	texts, err := parseNonEmptyStringList(raw)
	if err != nil {
		return nil, fmt.Errorf("statement %q rule %q: set %s: %w", stmtName, ruleName, leaf, err)
	}
	if len(texts) > communitiesMax {
		return nil, fmt.Errorf("statement %q rule %q: set %s: %w", stmtName, ruleName, leaf, ErrTooManyCommunities)
	}
	out := make([]attribute.ExtendedCommunity, 0, len(texts))
	for _, s := range texts {
		c, err := attribute.ParseSingleExtCommunity(s)
		if err != nil {
			return nil, fmt.Errorf("statement %q rule %q: set %s %q: %w", stmtName, ruleName, leaf, s, err)
		}
		out = append(out, c)
	}
	return out, nil
}

func parseNonEmptyStringList(raw any) ([]string, error) {
	switch v := raw.(type) {
	case string:
		if v == "" {
			return nil, fmt.Errorf("empty value is not allowed")
		}
		return []string{v}, nil
	case []string:
		if len(v) == 0 {
			return nil, fmt.Errorf("list must contain at least one value")
		}
		if slices.Contains(v, "") {
			return nil, fmt.Errorf("empty value is not allowed")
		}
		return v, nil
	case []any:
		if len(v) == 0 {
			return nil, fmt.Errorf("list must contain at least one value")
		}
		out := make([]string, 0, len(v))
		for _, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("list item %v is %T, want string", item, item)
			}
			if s == "" {
				return nil, fmt.Errorf("empty value is not allowed")
			}
			out = append(out, s)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unexpected value type %T, want string or list of strings", raw)
	}
}

const (
	stmtPresenceTrue  = "true"
	stmtPresenceFalse = "false"
)

func parsePresenceBool(raw any) (bool, error) {
	switch v := raw.(type) {
	case bool:
		return v, nil
	case string:
		switch v {
		case stmtPresenceTrue:
			return true, nil
		case stmtPresenceFalse:
			return false, nil
		default:
			return false, fmt.Errorf("invalid presence value %q", v)
		}
	default:
		return false, fmt.Errorf("unexpected presence value %v (%T)", raw, raw)
	}
}

func parseBoundedUint32(raw any, minVal, maxVal uint32) (uint32, error) {
	if text, ok := raw.(string); ok {
		parsed, err := strconv.ParseUint(text, 10, 32)
		if err != nil {
			return 0, err
		}
		return checkUint32Bounds(uint32(parsed), minVal, maxVal) //nolint:gosec // G115: bounded by ParseUint 32-bit
	}
	if v, ok := configvalue.Int(raw); ok {
		if v < 0 {
			return 0, fmt.Errorf("negative value %d", v)
		}
		if uint64(v) > uint64(maxVal) {
			return 0, fmt.Errorf("above %d", maxVal)
		}
		return checkUint32Bounds(uint32(v), minVal, maxVal) //nolint:gosec // G115: bounds-checked above
	}
	switch n := raw.(type) {
	case float64:
		if n < 0 {
			return 0, fmt.Errorf("negative value %v", n)
		}
		if n > float64(maxVal) {
			return 0, fmt.Errorf("above %d", maxVal)
		}
		if n != float64(uint32(n)) {
			return 0, fmt.Errorf("non-integer value %v", n)
		}
		return checkUint32Bounds(uint32(n), minVal, maxVal)
	case int:
		if n < 0 {
			return 0, fmt.Errorf("negative value %d", n)
		}
		if uint64(n) > uint64(maxVal) {
			return 0, fmt.Errorf("above %d", maxVal)
		}
		return checkUint32Bounds(uint32(n), minVal, maxVal) //nolint:gosec // G115: bounds-checked above
	case int64:
		if n < 0 {
			return 0, fmt.Errorf("negative value %d", n)
		}
		if uint64(n) > uint64(maxVal) {
			return 0, fmt.Errorf("above %d", maxVal)
		}
		return checkUint32Bounds(uint32(n), minVal, maxVal) //nolint:gosec // G115: bounds-checked above
	case uint8:
		return checkUint32Bounds(uint32(n), minVal, maxVal)
	case uint16:
		return checkUint32Bounds(uint32(n), minVal, maxVal)
	case uint32:
		return checkUint32Bounds(n, minVal, maxVal)
	case uint64:
		if n > uint64(maxVal) {
			return 0, fmt.Errorf("above %d", maxVal)
		}
		return checkUint32Bounds(uint32(n), minVal, maxVal) //nolint:gosec // G115: bounds-checked above
	default:
		return 0, fmt.Errorf("not an integer (%T)", raw)
	}
}

func checkUint32Bounds(val, minVal, maxVal uint32) (uint32, error) {
	if val < minVal {
		return 0, fmt.Errorf("below %d", minVal)
	}
	if val > maxVal {
		return 0, fmt.Errorf("above %d", maxVal)
	}
	return val, nil
}
