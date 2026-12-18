// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: source.go -- source selection and packet-set exclusivity
// Related: resolve.go -- prefix-only resolution refusing packet-set sources

package policygroup

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const packetSetTag = "packet-set"

// PacketSetSpec describes a kernel-resident address-group or address-pair-group
// source (such as a packet-learned dynamic set or an externally populated set).
type PacketSetSpec struct {
	Name     string
	Source   string
	Family   string // "ipv4" or "ipv6"
	Size     uint32
	Timeout  uint32 // seconds (0 = unset)
	Interval bool   // true when set uses interval matching (external default true)
	External bool   // true for externally managed sets (not packet-learned via add-to-group)
}

// PacketSetParser validates and parses a registered packet-set source node
// inside a policy address-group or address-pair-group definition into a
// PacketSetSpec. kind is KindAddress or KindAddressPair so diagnostics name
// the exact policy group kind. It MUST be safe for concurrent use and leave
// group unchanged.
type PacketSetParser func(kind, name string, group map[string]any) (PacketSetSpec, error)

// PacketSetResolution holds the typed resolution of an address list for
// consumers capable of matching kernel packet-learned sets alongside ordinary
// prefixes and stored-feed dependencies.
type PacketSetResolution struct {
	Resolution         Resolution
	StoredDependencies []string
	PacketSets         []PacketSetSpec
}

// RegisterPacketSetSource registers a packet-learned address-group source node
// (such as "dynamic") during init. Packet-set sources are mutually exclusive
// with cidr and stored-feed sources, refuse invert yes, and are rejected by
// prefixes-only readers. Safe for concurrent use.
func RegisterPacketSetSource(node string, parse PacketSetParser) error {
	if node == "" {
		return errors.New("address group packet-set source requires a node name")
	}
	if parse == nil {
		return errors.New("address group packet-set source requires a parser")
	}
	sources.Lock()
	defer sources.Unlock()
	switch node {
	case cidrNode, invertNode, "name":
		return errors.New("reserved address group node " + node)
	}
	if _, found := sources.byNode[node]; found {
		return errors.New("duplicate address group source " + node)
	}
	sources.byNode[node] = registeredSource{
		isPacketSet:    true,
		parsePacketSet: parse,
	}
	sources.nodes = append(sources.nodes, node)
	slices.Sort(sources.nodes)
	return nil
}

// IsPacketSetSource reports whether node is registered as a packet-set source.
// Safe for concurrent use.
func IsPacketSetSource(node string) bool {
	if node == "" {
		return false
	}
	sources.RLock()
	entry, found := sources.byNode[node]
	sources.RUnlock()
	if !found {
		return false
	}
	return entry.isPacketSet
}

// ParsePacketSet inspects group and returns its PacketSetSpec when it uses a
// registered packet-set source. Placeholders, cidr groups, and stored-feed
// groups return (PacketSetSpec{}, false, nil). Invalid definitions (including
// invert yes on a dynamic group) return an error.
func ParsePacketSet(name string, group map[string]any) (PacketSetSpec, bool, error) {
	d, err := inspect(name, group)
	if err != nil {
		return PacketSetSpec{}, false, err
	}
	if !d.isPacketSet {
		return PacketSetSpec{}, false, nil
	}
	return d.packetSet, true, nil
}

// ResolveWithPacketSets expands a present address list for readers capable of
// matching kernel packet-learned sets alongside ordinary prefixes and stored
// feeds. Packet-set descriptors are deduplicated in written order, and stored
// feed dependencies are sorted and deduplicated.
func ResolveWithPacketSets(leaf string, members []string, lookup Lookup) (PacketSetResolution, error) {
	if len(members) == 0 {
		return PacketSetResolution{}, EmptyListError(leaf)
	}
	literals, err := classifyList(leaf, members, true)
	if err != nil {
		return PacketSetResolution{}, err
	}
	out := PacketSetResolution{
		Resolution: Resolution{Values: make([]Contribution, len(members))},
	}
	seenPacketSets := make(map[string]struct{})
	seenStored := make(map[string]struct{})

	for i, token := range members {
		value := &out.Resolution.Values[i]
		value.Token = token
		if token == none {
			out.Resolution.LiteralNone = true
			value.Kind = noneTag
			continue
		}
		if name, reference := strings.CutPrefix(token, "@"); reference {
			spec, isPacketSet, storedDep, err := expandWithPacketSet(value, leaf, name, lookup)
			if err != nil {
				return PacketSetResolution{}, err
			}
			if isPacketSet {
				if _, dup := seenPacketSets[spec.Name]; !dup {
					seenPacketSets[spec.Name] = struct{}{}
					out.PacketSets = append(out.PacketSets, spec)
				}
				continue
			}
			if storedDep {
				if _, dup := seenStored[name]; !dup {
					seenStored[name] = struct{}{}
					out.StoredDependencies = append(out.StoredDependencies, name)
				}
			}
			switch value.Kind {
			case emptyTag:
				out.Resolution.EmptyGroups = append(out.Resolution.EmptyGroups, name)
			case nobodyTag:
				out.Resolution.NobodyGroups = append(out.Resolution.NobodyGroups, name)
			case groupTag:
				if value.Inverted && (value.HasIPv4 || value.HasIPv6) && len(value.IPv4)+len(value.IPv6) == 0 {
					out.Resolution.EmptyComplements = append(out.Resolution.EmptyComplements, name)
				}
			}
		} else {
			value.Kind = literalTag
			value.add(literals[i])
		}
		out.Resolution.IPv4 = append(out.Resolution.IPv4, value.IPv4...)
		out.Resolution.IPv6 = append(out.Resolution.IPv6, value.IPv6...)
	}
	if len(out.Resolution.EmptyGroups) == len(members) {
		return PacketSetResolution{}, OnlyEmptyError(leaf, out.Resolution.EmptyGroups)
	}
	slices.Sort(out.StoredDependencies)
	return out, nil
}

func expandWithPacketSet(c *Contribution, leaf, name string, lookup Lookup) (PacketSetSpec, bool, bool, error) {
	if !lookup.Delivered() {
		return PacketSetSpec{}, false, false, opererr.New(
			"The policy section was not delivered to this process.",
			"Address group references require the policy definitions.",
			"declare policy among the roots this process reads",
		)
	}
	group, ok := lookup.Group("address-group", name)
	if !ok {
		return PacketSetSpec{}, false, false, UnknownGroupError(leaf, name)
	}
	d, err := inspect(name, group)
	if err != nil {
		return PacketSetSpec{}, false, false, err
	}
	c.Source = d.node
	c.Inverted = d.inverted
	if d.isPacketSet {
		c.Kind = packetSetTag
		switch d.packetSet.Family {
		case "ipv4":
			c.HasIPv4 = true
		case "ipv6":
			c.HasIPv6 = true
		}
		return d.packetSet, true, false, nil
	}
	storedDep := d.node != "" && d.node != cidrNode
	if err := c.expandDefinition(leaf, name, group, d, true); err != nil {
		return PacketSetSpec{}, false, false, err
	}
	return PacketSetSpec{}, false, storedDep, nil
}

// DynamicInvertError builds the Decision 13 operator refusal when a dynamic
// (packet-set) address group sets invert yes.
func DynamicInvertError(name, sourceNode string) error {
	var tb textbuf.Buffer
	problem := tb.Str(groupPath).Str(name).Str(" combines invert yes with ").Str(sourceNode).String()
	why := "Linux nf_tables negated set lookup (NFT_LOOKUP_F_INV) matches every packet when a dynamic set is empty and provides no atomic packet-path check for set->nelems > 0 against live expiries, so inverting a dynamic group would match everyone when empty."
	fix := tb.Reset().Str("delete ").Str(groupPath).Str(name).Str(" invert, or replace ").Str(sourceNode).Str(" with a non-dynamic source such as cidr, dns, url, or country").String()
	return opererr.New(problem, why, fix)
}

// PacketSetUnsupportedError builds the operator refusal when a prefixes-only
// reader encounters a packet-set (dynamic or external) address group.
func PacketSetUnsupportedError(leaf, name, sourceNode string) error {
	var tb textbuf.Buffer
	problem := tb.Str(leaf).Str(" names @").Str(name).Str(" with packet-set source ").Str(sourceNode).String()
	why := tb.Reset().Str("Address group ").Str(name).Str(" lives only in a kernel firewall set (").Str(sourceNode).
		Str(") and has no static or stored prefix list for ").Str(leaf).Byte('.').String()
	fix := tb.Reset().Str("use a literal prefix or a cidr, dns, url, or country address group, or delete ").Str(leaf).Str(" @").Str(name).String()
	return opererr.New(problem, why, fix)
}
