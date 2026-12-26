// Design: docs/architecture/fib/fib-depth-4-srv6.md -- shared top-level SRv6 locator configuration
// Related: register.go -- candidate verifier registration for segment-routing/srv6
// Related: yang/ze-segment-routing-conf.yang -- top-level segment-routing YANG schema

// Package segmentrouting parses and validates shared top-level Segment Routing
// configuration, starting with SRv6 local locator prefixes.
package segmentrouting

import (
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// SectionRoot is the top-level YANG container name for Segment Routing.
	SectionRoot = "segment-routing"

	// SRv6Container is the SRv6 child container under segment-routing.
	SRv6Container = "srv6"

	// SRv6SectionPath is the config path delivered via ConfigReads for SRv6 settings.
	SRv6SectionPath = SectionRoot + "/" + SRv6Container

	// MinPrefixBits is the shortest allowed SRv6 locator prefix length.
	MinPrefixBits = 16

	// MaxPrefixBits is the longest allowed SRv6 locator prefix length.
	// Host offset 0 is reserved as the prefix network address, and
	// make-before-break SID replacement holds both old and replacement binding
	// SIDs simultaneously, so /127 (1 non-zero host) and /128 (0 non-zero
	// hosts) cannot serve SRv6 policies.
	MaxPrefixBits = 126

	locatorListKey    = "locator"
	locatorPrefixLeaf = "prefix"
	verifierName      = "segment-routing-srv6"
	placeholderName   = "<name>"
	placeholderPrefix = "<ipv6-prefix>"
)

type reservedRange struct {
	prefix netip.Prefix
	label  string
}

var reservedLocatorRanges = []reservedRange{
	{prefix: netip.MustParsePrefix("::/96"), label: "unspecified/loopback/IPv4-compatible"},
	{prefix: netip.MustParsePrefix("::ffff:0:0/96"), label: "IPv4-mapped"},
	{prefix: netip.MustParsePrefix("fe80::/10"), label: "link-local"},
	{prefix: netip.MustParsePrefix("ff00::/8"), label: "multicast"},
}

// Locator is a validated local SRv6 locator entry. Its fields are private so
// callers outside this package cannot construct or mutate an invalid locator.
// Safe for concurrent use.
type Locator struct {
	name   string
	prefix netip.Prefix
}

// Name returns the configured locator name.
func (l Locator) Name() string { return l.name }

// Prefix returns the validated canonical IPv6 CIDR prefix.
func (l Locator) Prefix() netip.Prefix { return l.prefix }

// LocatorSet is an immutable, deterministically ordered set of validated
// non-overlapping local SRv6 locators. The zero value represents no configured
// locators. Safe for concurrent use.
type LocatorSet struct {
	locators []Locator
	byName   map[string]Locator
}

// Len returns the number of configured locators.
func (s LocatorSet) Len() int { return len(s.locators) }

// Names returns all configured locator names in sorted order.
func (s LocatorSet) Names() []string {
	if len(s.locators) == 0 {
		return nil
	}
	names := make([]string, len(s.locators))
	for i, loc := range s.locators {
		names[i] = loc.name
	}
	return names
}

// All returns a copy of all configured locators in sorted name order.
func (s LocatorSet) All() []Locator {
	if len(s.locators) == 0 {
		return nil
	}
	return slices.Clone(s.locators)
}

// Lookup returns the locator with name, if present.
func (s LocatorSet) Lookup(name string) (Locator, bool) {
	loc, ok := s.byName[name]
	return loc, ok
}

// Single returns the sole configured locator when exactly one is present.
func (s LocatorSet) Single() (Locator, bool) {
	if len(s.locators) != 1 {
		return Locator{}, false
	}
	return s.locators[0], true
}

// Equal reports whether s and other contain the exact same locators.
func (s LocatorSet) Equal(other LocatorSet) bool {
	return slices.Equal(s.locators, other.locators)
}

// ValidateLocatorPrefix validates raw as a canonical IPv6 CIDR locator prefix
// within /16../126 and outside reserved ranges (::/96, ::ffff:0:0/96,
// fe80::/10, ff00::/8).
func ValidateLocatorPrefix(raw string) (netip.Prefix, error) {
	return validateLocatorPrefix("", raw)
}

// ParseCandidate extracts and validates all active SRv6 locators from a
// top-level configuration map (either a whole candidate tree from
// Tree.ToPluginMap or a wrapped segment-routing/srv6 ConfigSection payload).
func ParseCandidate(candidate map[string]any) (LocatorSet, error) {
	if len(candidate) == 0 {
		return LocatorSet{}, nil
	}
	active := config.PluginConfigMap(candidate)
	rawSR, present := active[SectionRoot]
	// refuse-by-default: guards verifyCandidate -- a config with no segment-routing block declares no SRv6 locators
	if !present {
		return LocatorSet{}, nil
	}
	if rawSR == nil {
		return LocatorSet{}, nil
	}
	srMap, ok := rawSR.(map[string]any)
	if !ok {
		return LocatorSet{}, locatorError(
			"segment-routing configuration block is malformed",
			"segment-routing must be a configuration container",
			"set segment-routing srv6 locator "+placeholderName+" prefix "+placeholderPrefix,
		)
	}
	rawSRv6, present := srMap[SRv6Container]
	// refuse-by-default: guards verifyCandidate -- a segment-routing block with no srv6 container declares no SRv6 locators
	if !present {
		return LocatorSet{}, nil
	}
	if rawSRv6 == nil {
		return LocatorSet{}, nil
	}
	srv6Map, ok := rawSRv6.(map[string]any)
	if !ok {
		return LocatorSet{}, locatorError(
			"segment-routing srv6 configuration block is malformed",
			"segment-routing srv6 must be a configuration container",
			"set segment-routing srv6 locator "+placeholderName+" prefix "+placeholderPrefix,
		)
	}
	return ParseSRv6Section(srv6Map)
}

// ParseSRv6Section parses and validates the locator list inside an unwrapped
// segment-routing/srv6 container map. It validates every locator prefix and
// refuses any pairwise overlapping prefixes.
func ParseSRv6Section(section map[string]any) (LocatorSet, error) {
	if len(section) == 0 {
		return LocatorSet{}, nil
	}
	rawLocators, present := section[locatorListKey]
	// refuse-by-default: guards ParseCandidate -- an srv6 container with no locator list declares no SRv6 locators
	if !present {
		return LocatorSet{}, nil
	}
	if rawLocators == nil {
		return LocatorSet{}, nil
	}
	if _, isMap := rawLocators.(map[string]any); !isMap {
		return LocatorSet{}, locatorError(
			"segment-routing srv6 locator list is malformed",
			"segment-routing srv6 locator must be a keyed list of named locator entries",
			"set segment-routing srv6 locator "+placeholderName+" prefix "+placeholderPrefix,
		)
	}

	entries := configvalue.ListEntries(rawLocators)
	if len(entries) == 0 {
		return LocatorSet{}, nil
	}

	locators := make([]Locator, 0, len(entries))
	byName := make(map[string]Locator, len(entries))
	for _, entry := range entries {
		name, err := configvalue.EntryKey(entry.Key, entry.Fields)
		if err != nil {
			return LocatorSet{}, locatorError(
				"segment-routing srv6 locator entry has an invalid list key",
				err.Error(),
				"set segment-routing srv6 locator "+placeholderName+" prefix "+placeholderPrefix,
			)
		}
		if strings.TrimSpace(name) == "" {
			return LocatorSet{}, locatorError(
				"segment-routing srv6 locator name is empty",
				"every SRv6 locator must have a non-empty name",
				"set segment-routing srv6 locator "+placeholderName+" prefix "+placeholderPrefix,
			)
		}
		if _, duplicate := byName[name]; duplicate {
			return LocatorSet{}, locatorError(
				locatorSubject(name)+" is defined more than once",
				"each SRv6 locator name must be unique",
				"delete segment-routing srv6 locator "+name,
			)
		}

		rawPrefix, hasPrefix := entry.Fields[locatorPrefixLeaf]
		if !hasPrefix {
			return LocatorSet{}, locatorError(
				locatorSubject(name)+" has no prefix",
				"every SRv6 locator requires a canonical IPv6 CIDR prefix",
				locatorFix(name, placeholderPrefix),
			)
		}
		if rawPrefix == nil {
			return LocatorSet{}, locatorError(
				locatorSubject(name)+" has no prefix",
				"every SRv6 locator requires a canonical IPv6 CIDR prefix",
				locatorFix(name, placeholderPrefix),
			)
		}
		prefixText, isString := rawPrefix.(string)
		if !isString {
			return LocatorSet{}, locatorError(
				locatorSubject(name)+" prefix is not a string",
				"an SRv6 locator prefix must be a canonical IPv6 CIDR string such as 2001:db8:96::/64",
				locatorFix(name, placeholderPrefix),
			)
		}

		prefix, err := validateLocatorPrefix(name, prefixText)
		if err != nil {
			return LocatorSet{}, err
		}
		loc := Locator{name: name, prefix: prefix}
		locators = append(locators, loc)
		byName[name] = loc
	}

	slices.SortFunc(locators, func(a, b Locator) int {
		return strings.Compare(a.name, b.name)
	})

	for i := range locators {
		for j := i + 1; j < len(locators); j++ {
			if !locators[i].prefix.Overlaps(locators[j].prefix) {
				continue
			}
			var problem textbuf.Buffer
			problem.Str(locatorSubject(locators[i].name)).
				Str(" (").Str(locators[i].prefix.String()).
				Str(") overlaps locator ").Str(locators[j].name).
				Str(" (").Str(locators[j].prefix.String()).Byte(')')
			return LocatorSet{}, locatorError(
				problem.String(),
				"SRv6 locator prefixes must be disjoint so local binding SIDs never collide across locators",
				locatorFix(locators[j].name, placeholderPrefix),
			)
		}
	}

	return LocatorSet{
		locators: locators,
		byName:   maps.Clone(byName),
	}, nil
}

func validateLocatorPrefix(name, raw string) (netip.Prefix, error) {
	subject := locatorSubject(name)
	prefix, err := netip.ParsePrefix(raw)
	if err != nil {
		var problem textbuf.Buffer
		problem.Str(subject).Str(" prefix ").Str(raw).Str(" is not a valid IPv6 CIDR prefix")
		return netip.Prefix{}, locatorError(
			problem.String(),
			"an SRv6 locator prefix must be written in canonical IPv6 CIDR notation such as 2001:db8:96::/64",
			locatorFix(name, placeholderPrefix),
		)
	}
	if !prefix.Addr().Is6() {
		var problem textbuf.Buffer
		problem.Str(subject).Str(" prefix ").Str(raw).Str(" is not an IPv6 prefix")
		return netip.Prefix{}, locatorError(
			problem.String(),
			"SRv6 locators allocate IPv6 binding SIDs and require an IPv6 CIDR prefix",
			locatorFix(name, placeholderPrefix),
		)
	}
	if prefix.Addr().Zone() != "" {
		var problem textbuf.Buffer
		problem.Str(subject).Str(" prefix ").Str(raw).Str(" includes an IPv6 zone identifier")
		return netip.Prefix{}, locatorError(
			problem.String(),
			"SRv6 locator prefixes must be global IPv6 CIDR prefixes without interface zone identifiers",
			locatorFix(name, placeholderPrefix),
		)
	}
	if prefix.Addr().Is4In6() {
		var problem textbuf.Buffer
		problem.Str(subject).Str(" prefix ").Str(raw).Str(" uses IPv4-mapped IPv6 address space")
		return netip.Prefix{}, locatorError(
			problem.String(),
			"local SRv6 binding SIDs must not come from IPv4-mapped ::ffff:0:0/96 space",
			locatorFix(name, placeholderPrefix),
		)
	}

	masked := prefix.Masked()
	if prefix != masked {
		var problem textbuf.Buffer
		problem.Str(subject).Str(" prefix ").Str(raw).
			Str(" has host bits set (canonical prefix is ").Str(masked.String()).Byte(')')
		return netip.Prefix{}, locatorError(
			problem.String(),
			"locator prefixes must use the canonical network address with all host bits zero",
			locatorFix(name, masked.String()),
		)
	}

	bits := prefix.Bits()
	if bits < MinPrefixBits {
		var problem textbuf.Buffer
		problem.Str(subject).Str(" prefix ").Str(prefix.String()).Str(" is shorter than /16")
		return netip.Prefix{}, locatorError(
			problem.String(),
			"SRv6 locator prefixes must be between /16 and /126 to avoid spanning broad global or reserved address space",
			locatorFix(name, placeholderPrefix),
		)
	}
	if bits > MaxPrefixBits {
		var problem textbuf.Buffer
		problem.Str(subject).Str(" prefix ").Str(prefix.String()).Str(" is longer than /126")
		return netip.Prefix{}, locatorError(
			problem.String(),
			"host offset 0 is reserved and make-before-break binding SID replacement holds two binding SIDs at once, so /127 and /128 cannot serve SRv6 policies",
			locatorFix(name, placeholderPrefix),
		)
	}

	for _, reserved := range reservedLocatorRanges {
		if !prefix.Overlaps(reserved.prefix) {
			continue
		}
		var problem, why textbuf.Buffer
		problem.Str(subject).Str(" prefix ").Str(prefix.String()).
			Str(" overlaps reserved IPv6 range ").Str(reserved.prefix.String()).
			Str(" (").Str(reserved.label).Byte(')')
		why.Str("local SRv6 binding SIDs must not come from ").Str(reserved.label).Str(" space")
		return netip.Prefix{}, locatorError(
			problem.String(),
			why.String(),
			locatorFix(name, placeholderPrefix),
		)
	}

	return prefix, nil
}

func verifyCandidate(_, candidate map[string]any) error {
	_, err := ParseCandidate(candidate)
	return err
}

func locatorSubject(name string) string {
	if name == "" {
		return "segment-routing srv6 locator"
	}
	var tb textbuf.Buffer
	return tb.Str("segment-routing srv6 locator ").Str(name).String()
}

func locatorFix(name, prefix string) string {
	target := name
	if target == "" {
		target = placeholderName
	}
	var tb textbuf.Buffer
	return tb.Str("set segment-routing srv6 locator ").Str(target).Str(" prefix ").Str(prefix).String()
}

func locatorError(problem, why, fix string) error {
	return opererr.New(problem, why, fix)
}
