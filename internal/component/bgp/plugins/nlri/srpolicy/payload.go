// Design: docs/architecture/config/syntax.md -- segment routing policy fields.
// Related: config.go -- the segment grammar and binding label checks.

package srpolicy

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/ze-software/ze/internal/component/bgp/nlriconfig"
	"github.com/ze-software/ze/internal/component/bgp/plugins/nlri/srpolicy/yang"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	routeSchema       = nlriconfig.Payload(yang.ZeSrPolicyConf)
	segmentListSchema = routeSchema.DataChild(segmentListField)
	segmentSchema     = segmentListSchema.DataChild(segmentField)
)

const (
	bindingSID       = "binding-sid"
	bindingLabel     = "binding-label"
	bindingAddress   = "binding-address"
	bindingNull      = "binding-null"
	segmentListField = "segment-list"
	segmentField     = "segment"
	endpointBehavior = "endpoint-behavior"
)

// The dataplane a binding SID or a segment is written for: the word after
// binding-sid and after a segment type, and the leaf names of a segment.
const (
	dataplaneMPLS = "mpls"
	dataplaneSRv6 = "srv6"
)

var sidLengths = [...]string{"block-length", "node-length", "function-length", "argument-length"}

// parsePayload delegates the variable-length part of the grammar to the same
// segment reader as the route encoder. The two ordered lists retain each path
// and hop separately, including repeated hops.
func parsePayload(words []string) (*config.Tree, error) {
	tree := config.NewTree()
	paths := 0
	hasBindingSID := false
	for len(words) != 0 {
		key := words[0]
		words = words[1:]
		switch key {
		case bindingLabel, bindingAddress, bindingNull:
			return nil, fmt.Errorf("use %s mpls|srv6|null instead of %s", bindingSID, key)
		}
		if key == segmentListField {
			path, n, err := parseSegmentList(words)
			if err != nil {
				return nil, fmt.Errorf("segment-list: %w", err)
			}
			if len(path.segments) == 0 {
				return nil, fmt.Errorf("segment-list requires at least one segment")
			}
			paths++
			tree.AddListEntry(key, strconv.Itoa(paths), pathTree(path, words[0] == "weight"))
			words = words[n:]
			continue
		}
		if len(words) == 0 {
			return nil, fmt.Errorf("missing value for %s", key)
		}
		value := words[0]
		words = words[1:]
		if key == bindingSID {
			if hasBindingSID {
				return nil, errors.New("specify at most one binding-sid (mpls, srv6, or null)")
			}
			hasBindingSID = true
			switch value {
			case "null":
				key, value = bindingNull, "true"
			case dataplaneMPLS, dataplaneSRv6:
				if len(words) == 0 {
					return nil, fmt.Errorf("missing binding-sid %s value", value)
				}
				if value == dataplaneSRv6 {
					key = bindingAddress
					if _, err := parseBindingSIDSRv6(words[0]); err != nil {
						return nil, err
					}
				} else {
					key = bindingLabel
					label, err := strconv.ParseUint(words[0], 10, 32)
					if err != nil {
						return nil, fmt.Errorf("invalid binding-sid label: %w", err)
					}
					if err := checkBindingSIDLabel(label); err != nil {
						return nil, err
					}
				}
				value, words = words[0], words[1:]
			default:
				return nil, fmt.Errorf("unknown binding-sid %q, use mpls, srv6 or null", value)
			}
		}
		if err := nlriconfig.Set(tree, routeSchema, key, value); err != nil {
			return nil, err
		}
	}
	return tree, nil
}

// An absent weight and an explicit zero have the same numeric value but
// must remain distinct when the policy is shown again.
func pathTree(path srpSegmentList, weighted bool) *config.Tree {
	list := config.NewTree()
	var b textbuf.Buffer
	if weighted {
		list.Set("weight", b.Uint32(path.weight).String())
	}
	for i, hop := range path.segments {
		entry := config.NewTree()
		if hop.typeA {
			entry.Set(dataplaneMPLS, b.Reset().Uint32(hop.mplsLabel).String())
		} else {
			entry.Set(dataplaneSRv6, hop.srv6SID.String())
			if hop.hasEndpointBehavior {
				entry.Set(endpointBehavior, b.Reset().Uint16(hop.endpointBehavior).String())
				for j, name := range sidLengths {
					entry.Set(name, b.Reset().Uint8(hop.sidStructure[j]).String())
				}
			}
		}
		list.AddListEntry(segmentField, strconv.Itoa(i+1), entry)
	}
	return list
}

func formatPayload(tree *config.Tree) ([]string, error) {
	if err := nlriconfig.CheckChildren(tree, routeSchema); err != nil {
		return nil, err
	}
	bsidCount := 0
	for _, name := range []string{bindingLabel, bindingAddress, bindingNull} {
		if _, found := tree.Get(name); found {
			bsidCount++
		}
	}
	if bsidCount > 1 {
		return nil, errors.New("specify at most one binding-sid (binding-label, binding-address, or binding-null)")
	}
	var words []string
	for child := range routeSchema.DataChildren() {
		key := child.Name
		value, found := tree.Get(key)
		if !found {
			continue
		}
		switch key {
		case bindingNull:
			words = append(words, bindingSID, "null")
		case bindingLabel:
			words = append(words, bindingSID, dataplaneMPLS, value)
		case bindingAddress:
			words = append(words, bindingSID, dataplaneSRv6, value)
		default:
			words = append(words, key, value)
		}
	}
	for _, list := range tree.GetListOrdered(segmentListField) {
		if err := nlriconfig.CheckChildren(list.Value, segmentListSchema); err != nil {
			return nil, fmt.Errorf("segment-list %s: %w", list.Key, err)
		}
		words = append(words, segmentListField)
		if weight, found := list.Value.Get("weight"); found {
			words = append(words, "weight", weight)
		}
		segments := list.Value.GetListOrdered(segmentField)
		if len(segments) == 0 {
			return nil, fmt.Errorf("segment-list %s requires at least one segment", list.Key)
		}
		for _, entry := range segments {
			hop, err := segmentWords(entry.Value)
			if err != nil {
				return nil, fmt.Errorf("segment-list %s segment %s: %w", list.Key, entry.Key, err)
			}
			words = append(words, hop...)
		}
	}
	return words, nil
}

// Refuse an incomplete or conflicting set of independently edited fields.
// Writing only the valid subset would change the installed path on replay.
func segmentWords(tree *config.Tree) ([]string, error) {
	if err := nlriconfig.CheckChildren(tree, segmentSchema); err != nil {
		return nil, err
	}
	label, mpls := tree.Get(dataplaneMPLS)
	sid, srv6 := tree.Get(dataplaneSRv6)
	if mpls == srv6 {
		return nil, fmt.Errorf("specify one MPLS label or SRv6 SID")
	}
	behavior, present := tree.Get(endpointBehavior)
	words := []string{segmentField, "type-b", dataplaneSRv6, sid}
	if mpls {
		if present {
			return nil, fmt.Errorf("endpoint-behavior requires an SRv6 SID")
		}
		words = []string{segmentField, "type-a", dataplaneMPLS, label}
	}
	if present {
		words = append(words, endpointBehavior, behavior)
	}
	for _, name := range sidLengths {
		value, found := tree.Get(name)
		if found != present {
			return nil, fmt.Errorf("specify endpoint-behavior and all four SID lengths together")
		}
		if found {
			words = append(words, value)
		}
	}
	return words, nil
}
