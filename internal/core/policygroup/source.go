// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: resolve.go -- static and live readers
// Related: typed.go -- typed policy group validation and resolution over Lookup

package policygroup

import (
	"errors"
	"net/netip"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	cidrNode   = "cidr"
	invertNode = "invert"
	none       = "none"
	groupPath  = "policy address-group "
)

// Lookup reads definitions from one immutable configuration snapshot.
// Safe for concurrent use when its backing lookup is safe.
type Lookup struct {
	read func(kind, name string) (map[string]any, bool)
}

// FromSection reads the policy section. A nil section signals missing delivery.
func FromSection(policy map[string]any) Lookup {
	if policy == nil {
		return Lookup{}
	}
	return FromLookupData(func(kind, name string) (map[string]any, bool) {
		groups, ok := policy[kind].(map[string]any)
		if !ok {
			return nil, false
		}
		group, found := groups[name].(map[string]any)
		return group, found
	})
}

// FromLookupData reads through a policy registry's LookupData method.
func FromLookupData(read func(kind, name string) (map[string]any, bool)) Lookup {
	return Lookup{read: read}
}

// Delivered distinguishes a missing section from a section without a definition.
func (l Lookup) Delivered() bool {
	return l.read != nil
}

// Group returns a read-only entry. Callers MUST check Delivered before
// interpreting a miss as an unknown name.
func (l Lookup) Group(kind, name string) (map[string]any, bool) {
	if !l.Delivered() {
		return nil, false
	}
	return l.read(kind, name)
}

// Resolver returns stored membership before inversion. It MUST be safe for
// concurrent use, leave the definition unchanged and report unavailable data
// as an error. An authoritative empty dataset is a successful empty slice.
type Resolver func(name string, group map[string]any) ([]netip.Prefix, error)

// SourceIdentity identifies the configured source of a sourced address-group.
// Kind names the registered source node, and exactly one of URL, DNSNames, or
// Key carries the canonical target for that source.
type SourceIdentity struct {
	Kind     string   `json:"kind"`
	URL      string   `json:"url,omitempty"`
	DNSNames []string `json:"dns-names,omitempty"`
	Key      string   `json:"key,omitempty"`
}

// Equal reports whether s and other name the same source kind and target.
func (s SourceIdentity) Equal(other SourceIdentity) bool {
	if s.Kind != other.Kind {
		return false
	}
	if s.URL != other.URL {
		return false
	}
	if s.Key != other.Key {
		return false
	}
	return slices.Equal(s.DNSNames, other.DNSNames)
}

// CanonicalKey returns a stable canonical string identifying s's source.
func (s SourceIdentity) CanonicalKey() string {
	var tb textbuf.Buffer
	if s.URL != "" {
		return tb.Str(s.Kind).Byte(':').Str(s.URL).String()
	}
	if len(s.DNSNames) > 0 {
		return tb.Str(s.Kind).Byte(':').Join(s.DNSNames, ",").String()
	}
	if s.Key != "" {
		return tb.Str(s.Kind).Byte(':').Str(s.Key).String()
	}
	return s.Kind
}

// Valid reports whether s carries a non-empty kind and exactly one well-formed
// target payload within dataset key bounds.
func (s SourceIdentity) Valid() bool {
	if s.Kind == "" {
		return false
	}
	if len(s.Kind) > datasetNameMax {
		return false
	}
	targets := 0
	if s.URL != "" {
		targets++
	}
	if len(s.DNSNames) > 0 {
		targets++
	}
	if s.Key != "" {
		targets++
	}
	if targets != 1 {
		return false
	}
	if slices.Contains(s.DNSNames, "") {
		return false
	}
	return len(s.CanonicalKey()) <= datasetSourceKeyMax
}

// SourceIdentityFunc extracts the canonical SourceIdentity from a configured
// address-group map for its registered source node. It MUST be safe for
// concurrent use and leave group unchanged.
type SourceIdentityFunc func(group map[string]any) (SourceIdentity, error)

// SourceIdentityWithSectionsFunc extracts the canonical SourceIdentity from a
// configured address-group map and any delivered extra config sections keyed by
// config root. It MUST be safe for concurrent use and leave group and
// extraSections unchanged.
type SourceIdentityWithSectionsFunc func(group map[string]any, extraSections map[string]map[string]any) (SourceIdentity, error)

type registeredSource struct {
	resolve        Resolver
	identity       SourceIdentityWithSectionsFunc
	isPacketSet    bool
	parsePacketSet PacketSetParser
}

var sources = struct {
	sync.RWMutex
	nodes  []string
	byNode map[string]registeredSource
}{byNode: make(map[string]registeredSource)}

var extraConfigReads = struct {
	sync.Mutex
	roots   []string
	readers []string
}{}

// RegisterExtraConfigRead registers an additional read-only config root that
// consumers of sourced address-groups must receive alongside policy, and
// returns the plugins already registered as readers (RegisterExtraConfigReader).
//
// The caller MUST add root to each returned plugin from its own init(), with
// registry.AddConfigRead and storage.AddRestoreInputSelectorRoot: the plugin
// registry seals when main starts, and this package cannot import it. Each pair
// of a reader and a root is returned once, to whichever of the two registers
// second, so the order packages initialize in does not matter. An empty root,
// or one already registered, returns no reader. Safe for concurrent use.
func RegisterExtraConfigRead(root string) []string {
	if root == "" {
		return nil
	}
	extraConfigReads.Lock()
	defer extraConfigReads.Unlock()
	if slices.Contains(extraConfigReads.roots, root) {
		return nil
	}
	extraConfigReads.roots = append(extraConfigReads.roots, root)
	slices.Sort(extraConfigReads.roots)
	return slices.Clone(extraConfigReads.readers)
}

// RegisterExtraConfigReader registers plugin as a consumer of sourced
// address-groups, and returns the extra config roots already registered. The
// caller MUST add each returned root to plugin, as RegisterExtraConfigRead says,
// after it registered plugin and its restore input selector. An empty name, or
// one already registered, returns no root. Safe for concurrent use.
func RegisterExtraConfigReader(plugin string) []string {
	if plugin == "" {
		return nil
	}
	extraConfigReads.Lock()
	defer extraConfigReads.Unlock()
	if slices.Contains(extraConfigReads.readers, plugin) {
		return nil
	}
	extraConfigReads.readers = append(extraConfigReads.readers, plugin)
	slices.Sort(extraConfigReads.readers)
	return slices.Clone(extraConfigReads.roots)
}

// ExtraConfigReads returns a sorted copy of all extra config roots registered
// by sourced address-group owners.
// Safe for concurrent use.
func ExtraConfigReads() []string {
	extraConfigReads.Lock()
	defer extraConfigReads.Unlock()
	return slices.Clone(extraConfigReads.roots)
}

// RegisterSource adds a node owned by a linked source during init.
// Safe for concurrent use. Readers never hold the lock during resolution.
func RegisterSource(node string, resolve Resolver) error {
	return RegisterSourceWithIdentity(node, resolve, nil)
}

// RegisterSourceWithIdentity adds a node owned by a linked source during init,
// with an optional identity extractor used to match stored pointers against
// candidate configuration. Safe for concurrent use.
func RegisterSourceWithIdentity(node string, resolve Resolver, identity SourceIdentityFunc) error {
	var withSections SourceIdentityWithSectionsFunc
	if identity != nil {
		withSections = func(group map[string]any, _ map[string]map[string]any) (SourceIdentity, error) {
			return identity(group)
		}
	}
	return RegisterSourceWithSectionsIdentity(node, resolve, withSections)
}

// RegisterSourceWithSectionsIdentity adds a node owned by a linked source
// during init, with an optional identity extractor that also reads extra
// config sections keyed by config root. Safe for concurrent use.
func RegisterSourceWithSectionsIdentity(node string, resolve Resolver, identity SourceIdentityWithSectionsFunc) error {
	if node == "" {
		return errors.New("address group source requires a node name")
	}
	if resolve == nil {
		return errors.New("address group source requires a resolver")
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
	sources.byNode[node] = registeredSource{resolve: resolve, identity: identity}
	sources.nodes = append(sources.nodes, node)
	slices.Sort(sources.nodes)
	return nil
}

// RegisteredSourceNodes returns a sorted copy of registered non-cidr source
// node names. Safe for concurrent use.
func RegisteredSourceNodes() []string {
	sources.RLock()
	defer sources.RUnlock()
	return slices.Clone(sources.nodes)
}

type definition struct {
	node           string
	members        []string
	inverted       bool
	resolve        Resolver
	identity       SourceIdentityWithSectionsFunc
	isPacketSet    bool
	parsePacketSet PacketSetParser
	packetSet      PacketSetSpec
}

// Source validates source selection and inversion without reading a live
// dataset. The empty node denotes a preconfigured placeholder.
func Source(name string, group map[string]any) (string, error) {
	d, err := inspect(name, group)
	return d.node, err
}

// IsSourced reports whether the address-group definition uses a registered
// stored-feed member source (such as url, dns, or country). Packet-set sources
// (such as dynamic) return (sourceNode, false, nil); callers distinguish them
// with IsPacketSetSource(sourceNode). When err is nil, sourceNode holds the
// detected source node name ("" for a placeholder, "cidr" for written prefixes,
// or the registered source node).
func IsSourced(name string, group map[string]any) (sourceNode string, sourced bool, err error) {
	d, err := inspect(name, group)
	if err != nil {
		return "", false, err
	}
	if d.node == "" {
		return "", false, nil
	}
	if d.node == cidrNode {
		return d.node, false, nil
	}
	if d.isPacketSet {
		return d.node, false, nil
	}
	return d.node, true, nil
}

// SourceIdentityFromNode inspects group and extracts its SourceIdentity when
// it uses a registered non-cidr source. For placeholders and cidr groups it
// returns (SourceIdentity{}, false, nil). If the registered source carries no
// identity extractor, it returns an error.
func SourceIdentityFromNode(name string, group map[string]any) (SourceIdentity, bool, error) {
	return SourceIdentityFromNodeWithSections(name, group, nil)
}

// SourceIdentityFromNodeWithSections inspects group and extracts its
// SourceIdentity using any delivered extra config sections keyed by config
// root. For placeholders and cidr groups it returns (SourceIdentity{}, false,
// nil). If the registered source carries no identity extractor, it returns an
// error.
func SourceIdentityFromNodeWithSections(name string, group map[string]any, extraSections map[string]map[string]any) (SourceIdentity, bool, error) {
	d, err := inspect(name, group)
	if err != nil {
		return SourceIdentity{}, false, err
	}
	if d.node == "" {
		return SourceIdentity{}, false, nil
	}
	if d.node == cidrNode {
		return SourceIdentity{}, false, nil
	}
	if d.isPacketSet {
		return SourceIdentity{}, false, nil
	}
	if d.identity == nil {
		var tb textbuf.Buffer
		return SourceIdentity{}, false, opererr.New(
			tb.Str(groupPath).Str(name).Str(" source ").Str(d.node).Str(" has no registered identity extractor").String(),
			"Every sourced address-group type must declare its source identity.",
			tb.Reset().Str("register ").Str(d.node).Str(" with RegisterSourceWithIdentity").String(),
		)
	}
	id, err := d.identity(group, extraSections)
	if err != nil {
		return SourceIdentity{}, false, err
	}
	if !id.Valid() {
		var tb textbuf.Buffer
		return SourceIdentity{}, false, opererr.New(
			tb.Str(groupPath).Str(name).Str(" source ").Str(d.node).Str(" produced an invalid source identity").String(),
			"A source identity must name its kind and one non-empty target.",
			tb.Reset().Str("check the ").Str(d.node).Str(" configuration for ").Str(name).String(),
		)
	}
	return id, true, nil
}

func inspect(name string, group map[string]any) (definition, error) {
	var d definition
	var tb textbuf.Buffer
	if raw, ok := group[cidrNode]; ok {
		d.members = configvalue.LeafList(raw)
		if raw == "" {
			// The scalar represents one malformed token. Leave its
			// diagnosis to the same rule that checks a slice member.
			d.members = []string{""}
		}
		if !validMembers(raw, len(d.members)) {
			return definition{}, opererr.New(
				tb.Str(groupPath).Str(name).Str(" has invalid cidr members").String(),
				"Every member must be an address, a prefix or none.",
				tb.Reset().Str("delete ").Str(groupPath).Str(name).Str(" cidr, then set ").Str(groupPath).Str(name).Str(" cidr <prefix>").String(),
			)
		}
		if len(d.members) > 0 {
			d.node = cidrNode
		}
	}
	sources.RLock()
	for _, node := range sources.nodes {
		if _, present := group[node]; !present {
			continue
		}
		if d.node != "" {
			sources.RUnlock()
			return definition{}, opererr.New(
				tb.Str(groupPath).Str(name).Str(" has both ").Str(d.node).Str(" and ").Str(node).String(),
				"An address group can have only one source of members.",
				tb.Reset().Str("delete ").Str(groupPath).Str(name).Byte(' ').Str(node).Str(" or delete ").Str(groupPath).Str(name).Byte(' ').Str(d.node).String(),
			)
		}
		entry := sources.byNode[node]
		d.node = node
		d.resolve = entry.resolve
		d.identity = entry.identity
		d.isPacketSet = entry.isPacketSet
		d.parsePacketSet = entry.parsePacketSet
	}
	sources.RUnlock()
	if raw, present := group[invertNode]; present {
		switch raw {
		case "yes", true:
			d.inverted = true
		case "no", false:
			d.inverted = false
		default:
			return definition{}, opererr.New(
				tb.Str(groupPath).Str(name).Str(" has invalid invert").String(),
				"invert accepts yes or no.",
				tb.Reset().Str("delete ").Str(groupPath).Str(name).Str(" invert").String(),
			)
		}
	}
	if d.inverted {
		if d.isPacketSet {
			return definition{}, DynamicInvertError(name, d.node)
		}
		if d.node == "" {
			return definition{}, opererr.New(
				tb.Str(groupPath).Str(name).Str(" cannot invert an empty group or none").String(),
				"Inversion needs a source of addresses to identify the families to invert.",
				tb.Reset().Str("delete ").Str(groupPath).Str(name).Str(" invert or supply address members").String(),
			)
		}
		if slices.Contains(d.members, none) {
			return definition{}, opererr.New(
				tb.Str(groupPath).Str(name).Str(" cannot invert an empty group or none").String(),
				"Inversion needs a source of addresses to identify the families to invert.",
				tb.Reset().Str("delete ").Str(groupPath).Str(name).Str(" invert or supply address members").String(),
			)
		}
	}
	if d.isPacketSet {
		spec, err := d.parsePacketSet(KindAddress, name, group)
		if err != nil {
			return definition{}, err
		}
		d.packetSet = spec
	}
	return d, nil
}

// validMembers detects a malformed delivery that LeafList
// would otherwise discard, while allowing a genuine zero-length list.
func validMembers(raw any, count int) bool {
	switch v := raw.(type) {
	case string:
		return count == 1
	case []string:
		return count == len(v)
	case []any:
		return count == len(v)
	default:
		return false
	}
}
