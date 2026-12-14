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

var sources = struct {
	sync.RWMutex
	nodes  []string
	byNode map[string]Resolver
}{byNode: make(map[string]Resolver)}

// RegisterSource adds a node owned by a linked source during init.
// Safe for concurrent use. Readers never hold the lock during resolution.
func RegisterSource(node string, resolve Resolver) error {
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
	sources.byNode[node] = resolve
	sources.nodes = append(sources.nodes, node)
	slices.Sort(sources.nodes)
	return nil
}

type definition struct {
	node     string
	members  []string
	inverted bool
	resolve  Resolver
}

// Source validates source selection and inversion without reading a live
// dataset. The empty node denotes a preconfigured placeholder.
func Source(name string, group map[string]any) (string, error) {
	d, err := inspect(name, group)
	return d.node, err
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
	defer sources.RUnlock()
	for _, node := range sources.nodes {
		if _, present := group[node]; !present {
			continue
		}
		if d.node != "" {
			return definition{}, opererr.New(
				tb.Str(groupPath).Str(name).Str(" has both ").Str(d.node).Str(" and ").Str(node).String(),
				"An address group can have only one source of members.",
				tb.Reset().Str("delete ").Str(groupPath).Str(name).Byte(' ').Str(node).Str(" or delete ").Str(groupPath).Str(name).Byte(' ').Str(d.node).String(),
			)
		}
		d.node = node
		d.resolve = sources.byNode[node]
	}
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
	if d.inverted && (d.node == "" || slices.Contains(d.members, none)) {
		return definition{}, opererr.New(
			tb.Str(groupPath).Str(name).Str(" cannot invert an empty group or none").String(),
			"Inversion needs a source of addresses to identify the families to invert.",
			tb.Reset().Str("delete ").Str(groupPath).Str(name).Str(" invert or supply address members").String(),
		)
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
