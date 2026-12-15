// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: source.go -- source selection and lookup

package policygroup

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Contribution is one ordered projection value. Kind is the projection
// wire tag. HasIPv4 and HasIPv6 describe membership before inversion,
// including a fully covered family whose complement has no prefixes.
type Contribution struct {
	Token    string
	Kind     string
	Source   string
	Inverted bool
	HasIPv4  bool
	HasIPv6  bool
	IPv4     []netip.Prefix
	IPv6     []netip.Prefix
}

// Resolution preserves both the flattened families and the original tokens.
// Group names omit @. EmptyComplements lists groups with no remaining address
// after inversion of all their represented families.
type Resolution struct {
	IPv4             []netip.Prefix
	IPv6             []netip.Prefix
	LiteralNone      bool
	NobodyGroups     []string
	EmptyGroups      []string
	EmptyComplements []string
	Values           []Contribution
}

const (
	literalTag = "literal"
	noneTag    = "literal-none"
	groupTag   = "group"
	nobodyTag  = "group-none"
	emptyTag   = "empty-group"
)

// Resolve expands a present address list, including live sources. Callers
// MUST pass all sibling tokens together so a placeholder has its context.
func Resolve(leaf string, members []string, lookup Lookup) (Resolution, error) {
	return resolveList(leaf, members, lookup, true)
}

// ResolveStatic expands only commit-time sources, refusing a live source
// before attempting to read its dataset.
func ResolveStatic(leaf string, members []string, lookup Lookup) (Resolution, error) {
	return resolveList(leaf, members, lookup, false)
}

func resolveList(leaf string, members []string, lookup Lookup, live bool) (Resolution, error) {
	if len(members) == 0 {
		return Resolution{}, EmptyListError(leaf)
	}
	literals, err := classifyList(leaf, members, true)
	if err != nil {
		return Resolution{}, err
	}
	result := Resolution{Values: make([]Contribution, len(members))}
	for i, token := range members {
		value := &result.Values[i]
		value.Token = token
		if token == none {
			result.LiteralNone = true
			value.Kind = noneTag
			continue
		}
		if name, reference := strings.CutPrefix(token, "@"); reference {
			if err := value.expand(leaf, name, lookup, live); err != nil {
				return Resolution{}, err
			}
			switch value.Kind {
			case emptyTag:
				result.EmptyGroups = append(result.EmptyGroups, name)
			case nobodyTag:
				result.NobodyGroups = append(result.NobodyGroups, name)
			case groupTag:
				if value.Inverted && (value.HasIPv4 || value.HasIPv6) && len(value.IPv4)+len(value.IPv6) == 0 {
					result.EmptyComplements = append(result.EmptyComplements, name)
				}
			}
		} else {
			value.Kind = literalTag
			value.add(literals[i])
		}
		result.IPv4 = append(result.IPv4, value.IPv4...)
		result.IPv6 = append(result.IPv6, value.IPv6...)
	}
	if len(result.EmptyGroups) == len(members) {
		return Resolution{}, OnlyEmptyError(leaf, result.EmptyGroups)
	}
	return result, nil
}

// classifyList keeps positions aligned with the original tokens so that
// only literal siblings can change the host-bit correction.
func classifyList(leaf string, members []string, references bool) ([]netip.Prefix, error) {
	prefixes := make([]netip.Prefix, len(members))
	firstHostBits := -1
	for i, member := range members {
		if member == none {
			if len(members) != 1 {
				return nil, NoneBesideMembersError(leaf)
			}
			continue
		}
		if name, reference := strings.CutPrefix(member, "@"); reference {
			if !references {
				return nil, NestedGroupError(leaf, name)
			}
			continue
		}
		p, hostBits, err := Classify(leaf, member)
		if err != nil {
			return nil, err
		}
		prefixes[i] = p
		if hostBits && firstHostBits < 0 {
			firstHostBits = i
		}
	}
	if i := firstHostBits; i >= 0 {
		return nil, HostBitsError(leaf, members[i], prefixes[i], Covered(prefixes, i))
	}
	return prefixes, nil
}

func (c *Contribution) expand(leaf, name string, lookup Lookup, live bool) error {
	if !lookup.Delivered() {
		return opererr.New(
			"The policy section was not delivered to this process.",
			"Address group references require the policy definitions.",
			"declare policy among the roots this process reads",
		)
	}
	group, ok := lookup.Group("address-group", name)
	if !ok {
		return UnknownGroupError(leaf, name)
	}
	d, err := inspect(name, group)
	if err != nil {
		return err
	}
	c.Source = d.node
	c.Inverted = d.inverted
	if d.isPacketSet {
		return PacketSetUnsupportedError(leaf, name, d.node)
	}
	return c.expandDefinition(leaf, name, group, d, live)
}

func (c *Contribution) expandDefinition(leaf, name string, group map[string]any, d definition, live bool) error {
	c.Kind = groupTag
	var tb textbuf.Buffer
	var prefixes []netip.Prefix
	var err error
	switch d.node {
	case "":
		c.Kind = emptyTag
		return nil
	case cidrNode:
		if slices.Equal(d.members, []string{none}) {
			c.Kind = nobodyTag
			return nil
		}
		prefixes, err = classifyList(tb.Str(groupPath).Str(name).Str(" cidr").String(), d.members, false)
		if err != nil {
			return err
		}
	default:
		if !live {
			return opererr.New(
				tb.Str(leaf).Str(" names @").Str(name).Str(" with source ").Str(d.node).String(),
				"its members change without a commit, and this leaf reads only the commit",
				tb.Reset().Str("name a group with cidr members, or remove @").Str(name).String(),
			)
		}
		prefixes, err = d.resolve(name, group)
		if err != nil {
			return opererr.Wrap(err,
				tb.Str(groupPath).Str(name).Str(" cannot read ").Str(d.node).String(),
				"The source has no usable membership.",
				tb.Reset().Str("restore the ").Str(d.node).Str(" source for ").Str(name).Str(" and retry").String(),
			)
		}
	}
	for _, prefix := range prefixes {
		if !prefix.IsValid() {
			return invalidSourcePrefix(name, d.node)
		}
		if prefix != prefix.Masked() {
			return invalidSourcePrefix(name, d.node)
		}
		c.add(prefix)
	}
	if c.Inverted {
		c.IPv4 = complement(c.IPv4)
		c.IPv6 = complement(c.IPv6)
	}
	return nil
}

func invalidSourcePrefix(name, source string) error {
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str(groupPath).Str(name).Str(" received an invalid prefix from ").Str(source).String(),
		"Every resolved address must be a network prefix with host bits clear.",
		tb.Reset().Str("correct the ").Str(source).Str(" data for ").Str(name).Str(" and retry").String(),
	)
}

func (c *Contribution) add(prefix netip.Prefix) {
	if prefix.Addr().Is4() {
		c.HasIPv4 = true
		c.IPv4 = append(c.IPv4, prefix)
		return
	}
	c.HasIPv6 = true
	c.IPv6 = append(c.IPv6, prefix)
}
