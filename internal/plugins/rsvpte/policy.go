// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- local reservation authorization.
// Design: docs/architecture/config/yang-config-design.md -- Address group membership.
// Related: admission.go -- separate bandwidth admission decision.
package rsvpte

import (
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	reservationPolicyKey   = "reservation-policy"
	reservationRuleKey     = "rule"
	reservationSenderKey   = "sender-prefix"
	reservationEndpointKey = "endpoint-prefix"
)

// reservationSideKind distinguishes the explicit states of one reservation
// policy address selector (sender-prefix or endpoint-prefix).
type reservationSideKind uint8

const (
	sideMatchUnspecified reservationSideKind = iota
	// sideMatchAny means the leaf was omitted, so this side matches any IPv4
	// address.
	sideMatchAny
	// sideMatchNobody means the leaf resolved to explicit nobody (literal none,
	// a group holding cidr [ none ], or an IPv4-represented empty complement),
	// so this side never matches any address.
	sideMatchNobody
	// sideMatchPrefixes means the leaf resolved to one or more canonical IPv4
	// prefixes, so this side matches when the address is in any of them.
	sideMatchPrefixes
)

type reservationSideMatch struct {
	kind     reservationSideKind
	prefixes []netip.Prefix
}

// reservationPolicy authorizes network addresses for local RSVP reservations.
// It does not authenticate users or interpret POLICY_DATA credentials. The zero
// value permits reservations, as configurations without a policy did before.
// Parsed policies are immutable and safe for concurrent use.
type reservationPolicy struct {
	rules       []reservationPolicyRule
	defaultDeny bool
}

type reservationPolicyRule struct {
	sender   reservationSideMatch
	endpoint reservationSideMatch
	deny     bool
}

func (m reservationSideMatch) matches(addr netip.Addr) bool {
	switch m.kind {
	case sideMatchAny:
		return true
	case sideMatchNobody:
		return false
	case sideMatchPrefixes:
		for _, prefix := range m.prefixes {
			if prefix.Contains(addr) {
				return true
			}
		}
		return false
	case sideMatchUnspecified:
		panic("BUG: rsvpte: uninitialized reservation side match kind")
	default:
		panic("BUG: rsvpte: unexpected reservation side match kind")
	}
}

// allows applies the first matching rule, in ascending numeric index order.
// Callers MUST also pass bandwidth admission before installing a reservation.
func (p reservationPolicy) allows(sender, endpoint netip.Addr) bool {
	for _, rule := range p.rules {
		if !rule.sender.matches(sender) {
			continue
		}
		if !rule.endpoint.matches(endpoint) {
			continue
		}
		return !rule.deny
	}
	return !p.defaultDeny
}

// parseReservationPolicy consumes the unwrapped rsvp-te root. It validates the
// keyed list before rsvpteList, which otherwise skips malformed entries.
func parseReservationPolicy(tree map[string]any, lookup policygroup.Lookup) (reservationPolicy, error) {
	var pol reservationPolicy
	raw, exists := tree[reservationPolicyKey]
	// refuse-by-default: guards parseConfigSections -- an omitted reservation-policy container keeps the default permit policy.
	if !exists {
		return pol, nil
	}
	settings, ok := raw.(map[string]any)
	if !ok {
		return reservationPolicy{}, fmt.Errorf("%s: expected a container", reservationPolicyKey)
	}
	ruleOrderKey := configorder.OrderKey(reservationRuleKey)
	for key := range settings {
		switch key {
		case "default-action", reservationRuleKey, ruleOrderKey:
		default:
			return reservationPolicy{}, fmt.Errorf("%s: unknown setting %q", reservationPolicyKey, key)
		}
	}
	if action, exists := settings["default-action"]; exists {
		deny, err := parseReservationPolicyAction(action)
		if err != nil {
			return reservationPolicy{}, fmt.Errorf("%s default-action: %w", reservationPolicyKey, err)
		}
		pol.defaultDeny = deny
	}
	raw, exists = settings[reservationRuleKey]
	// refuse-by-default: guards parseConfigSections -- a reservation-policy container without rules applies its default-action alone.
	if !exists {
		return pol, nil
	}
	rules, ok := raw.(map[string]any)
	if !ok {
		return reservationPolicy{}, fmt.Errorf("%s %s: expected a keyed list", reservationPolicyKey, reservationRuleKey)
	}
	for key, raw := range rules {
		index, err := parseReservationPolicyIndex(key)
		if err != nil {
			return reservationPolicy{}, fmt.Errorf("%s %s %q: %w", reservationPolicyKey, reservationRuleKey, key, err)
		}
		rule, ok := raw.(map[string]any)
		if !ok {
			return reservationPolicy{}, fmt.Errorf("%s %s %q: expected a container", reservationPolicyKey, reservationRuleKey, key)
		}
		if value, exists := rule["index"]; exists {
			embedded, err := parseReservationPolicyIndex(value)
			if err != nil {
				return reservationPolicy{}, fmt.Errorf("%s %s %q index: %w", reservationPolicyKey, reservationRuleKey, key, err)
			}
			if embedded != index {
				return reservationPolicy{}, fmt.Errorf("%s %s %q: index disagrees with list key", reservationPolicyKey, reservationRuleKey, key)
			}
		}
	}
	entries := rsvpteList(rules, true)
	pol.rules = make([]reservationPolicyRule, 0, len(entries))
	for _, entry := range entries {
		rule, err := parseReservationPolicyRule(entry.key, entry.data, lookup)
		if err != nil {
			return reservationPolicy{}, err
		}
		pol.rules = append(pol.rules, rule)
	}
	return pol, nil
}

func parseReservationPolicyRule(ruleKey string, settings map[string]any, lookup policygroup.Lookup) (reservationPolicyRule, error) {
	rule := reservationPolicyRule{
		sender:   reservationSideMatch{kind: sideMatchAny},
		endpoint: reservationSideMatch{kind: sideMatchAny},
	}
	for key := range settings {
		switch key {
		case "index", reservationSenderKey, reservationEndpointKey, "action":
		default:
			return reservationPolicyRule{}, fmt.Errorf("%s %s %q: unknown setting %q", reservationPolicyKey, reservationRuleKey, ruleKey, key)
		}
	}
	deny, err := parseReservationPolicyAction(settings["action"])
	if err != nil {
		return reservationPolicyRule{}, fmt.Errorf("%s %s %q action: %w", reservationPolicyKey, reservationRuleKey, ruleKey, err)
	}
	rule.deny = deny
	if value, exists := settings[reservationSenderKey]; exists {
		side, err := parseReservationPolicySide(formatReservationPolicyLeaf(ruleKey, reservationSenderKey), value, lookup)
		if err != nil {
			return reservationPolicyRule{}, err
		}
		rule.sender = side
	}
	if value, exists := settings[reservationEndpointKey]; exists {
		side, err := parseReservationPolicySide(formatReservationPolicyLeaf(ruleKey, reservationEndpointKey), value, lookup)
		if err != nil {
			return reservationPolicyRule{}, err
		}
		rule.endpoint = side
	}
	return rule, nil
}

func parseReservationPolicyAction(value any) (bool, error) {
	switch value {
	case "permit":
		return false, nil
	case "deny":
		return true, nil
	default:
		return false, fmt.Errorf("expected permit or deny, got %v", value)
	}
}

// parseReservationPolicyIndex rejects alternate spellings so two map keys can
// never name the same position. uint16 also bounds the number of policy rules.
func parseReservationPolicyIndex(value any) (uint16, error) {
	index, ok := rsvpteNumber(value)
	if !ok || math.IsNaN(index) || index < 0 || index > math.MaxUint16 || index != math.Trunc(index) {
		return 0, fmt.Errorf("expected an integer index from 0 to 65535, got %v", value)
	}
	if text, ok := value.(string); ok {
		if text != strconv.FormatUint(uint64(index), 10) {
			return 0, fmt.Errorf("expected a canonical decimal index, got %q", text)
		}
	}
	return uint16(index), nil
}

func formatReservationPolicyLeaf(ruleKey, field string) string {
	var tb textbuf.Buffer
	return tb.Str(Namespace).Byte(' ').Str(reservationPolicyKey).Byte(' ').
		Str(reservationRuleKey).Byte(' ').Str(configtext.QuoteCommandWord(ruleKey)).
		Byte(' ').Str(field).String()
}

// parseReservationPolicySide resolves one present sender-prefix or
// endpoint-prefix value through policygroup.ResolveStatic and enforces
// RSVP-TE's IPv4-only address family rule.
//
// Contribution.HasIPv4 is checked before EmptyComplements / empty IPv4 slices
// so a nonempty IPv6-only value or group (including `cidr [ ::/0 ]; invert
// yes;`) is refused as having no IPv4 member, whereas `none`, `@nobody`, and
// IPv4-represented empty complements (`cidr [ 0.0.0.0/0 ]; invert yes;`) become
// sideMatchNobody.
func parseReservationPolicySide(leaf string, value any, lookup policygroup.Lookup) (reservationSideMatch, error) {
	text, ok := value.(string)
	if !ok {
		return reservationSideMatch{}, refuseInvalidReservationSide(leaf)
	}
	if text == "" {
		return reservationSideMatch{}, refuseInvalidReservationSide(leaf)
	}
	res, err := policygroup.ResolveStatic(leaf, []string{text}, lookup)
	if err != nil {
		return reservationSideMatch{}, err
	}
	if res.LiteralNone {
		return reservationSideMatch{kind: sideMatchNobody}, nil
	}
	if len(res.NobodyGroups) > 0 {
		return reservationSideMatch{kind: sideMatchNobody}, nil
	}
	contrib := res.Values[0]
	if !contrib.HasIPv4 {
		return reservationSideMatch{}, refuseNoIPv4Member(leaf, text)
	}
	if len(contrib.IPv4) == 0 {
		return reservationSideMatch{kind: sideMatchNobody}, nil
	}
	return reservationSideMatch{
		kind:     sideMatchPrefixes,
		prefixes: canonicalIPv4Prefixes(contrib.IPv4),
	}, nil
}

func refuseInvalidReservationSide(leaf string) error {
	var tb textbuf.Buffer
	problem := tb.Str(leaf).Str(" must be an IPv4 prefix, bare IPv4 host, @address-group, or none").String()
	fix := tb.Reset().Str("set ").Str(leaf).Str(" <ipv4-prefix|@group|none>").String()
	return opererr.New(
		problem,
		"RSVP-TE reservation policy matches IPv4 addresses only.",
		fix,
	)
}

func refuseNoIPv4Member(leaf, text string) error {
	var tb textbuf.Buffer
	if name, isRef := strings.CutPrefix(text, "@"); isRef {
		problem := tb.Str(leaf).Str(" names @").Str(name).Str(", which has no IPv4 member").String()
		fix := tb.Reset().Str("set policy address-group ").Str(configtext.QuoteCommandWord(name)).
			Str(" cidr <ipv4-prefix>, or set ").Str(leaf).Str(" <ipv4-prefix>").String()
		return opererr.New(
			problem,
			"RSVP-TE reservation policy matches IPv4 addresses only.",
			fix,
		)
	}
	problem := tb.Str(leaf).Byte(' ').Quoted(text).Str(" is not an IPv4 address or prefix").String()
	fix := tb.Reset().Str("set ").Str(leaf).Str(" <ipv4-prefix>").String()
	return opererr.New(
		problem,
		"RSVP-TE reservation policy matches IPv4 addresses only.",
		fix,
	)
}

func canonicalIPv4Prefixes(in []netip.Prefix) []netip.Prefix {
	out := slices.Clone(in)
	slices.SortFunc(out, func(a, b netip.Prefix) int {
		if cmp := a.Addr().Compare(b.Addr()); cmp != 0 {
			return cmp
		}
		return a.Bits() - b.Bits()
	})
	return slices.Clip(slices.Compact(out))
}

// validateRSVPTEReservationPolicy is the scoped original-tree validator for
// rsvp-te. Shared member, reference, and definition errors are deferred to the
// whole-tree reference walk so startup preserves ExcludedBlock.LeftOut cause
// propagation; static-only source refusals and RSVP-TE's IPv4-only family rule
// run here over the resolved members.
func validateRSVPTEReservationPolicy(tree *config.Tree) error {
	if tree == nil {
		return nil
	}
	rsvpTree := tree.GetContainer(Namespace)
	if rsvpTree == nil {
		return nil
	}
	if rsvpTree.IsInactive() {
		return nil
	}
	polTree := rsvpTree.GetContainer(reservationPolicyKey)
	if polTree == nil {
		return nil
	}
	if polTree.IsInactive() {
		return nil
	}
	rules := polTree.GetListOrdered(reservationRuleKey)
	if len(rules) == 0 {
		return nil
	}
	lookup := policy.LookupFromPolicyTree(tree.GetContainer(policy.RootName))
	for _, entry := range rules {
		if entry.Value == nil {
			continue
		}
		if entry.Value.IsInactive() {
			continue
		}
		ruleKey := polTree.ListEntryKey(reservationRuleKey, entry.Key)
		ruleMap := entry.Value.ToPluginMap()
		for _, field := range []string{reservationSenderKey, reservationEndpointKey} {
			raw, exists := ruleMap[field]
			if !exists {
				continue
			}
			text, ok := raw.(string)
			if !ok {
				continue
			}
			leaf := formatReservationPolicyLeaf(ruleKey, field)
			if policy.DeferAddressValidationToReferenceWalk(leaf, []string{text}, lookup, false) {
				continue
			}
			if _, err := parseReservationPolicySide(leaf, text, lookup); err != nil {
				return err
			}
		}
	}
	return nil
}
