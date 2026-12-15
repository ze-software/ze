// Design: docs/architecture/config/yang-config-design.md -- references on shared types.
// Related: reference_source.go -- one answer per leaf, source and parent.

package yang

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/configvalue"
)

// ContextReferenceSource follows the same contract as ReferenceSource and
// also receives the read-only context of the leaf being checked or completed.
type ContextReferenceSource func(root map[string]any, at []string, ctx ReferenceContext) ReferenceAnswer

// ReferenceContext describes one leaf position for one source.
type ReferenceContext struct {
	Leaf  *model.Node
	IsKey bool
	// ReadsSourcedAddressGroups reports whether the leaf carries
	// ze:sourced-address-group-reader.
	ReadsSourcedAddressGroups bool
	// ReadsPacketSetAddressGroups reports whether the leaf carries
	// ze:packet-set-address-group-reader.
	ReadsPacketSetAddressGroups bool
	// PacketSetTargetOnly reports whether the leaf carries
	// ze:packet-set-address-group-target.
	PacketSetTargetOnly bool
	// SchemaOnly asks only for EmptyList. The root is nil and every
	// ancestor list has an empty key in the data path.
	SchemaOnly bool
	// Completion asks for Names. A source with Check can omit them otherwise.
	Completion bool
	// FirstKey identifies the first entry selecting this source for this
	// key. Different composite keys can hold the same value at this leaf.
	FirstKey bool
	// LeafListSize counts all members, even those on other union branches.
	LeafListSize int
	// SiblingCount counts all sibling values at this position, even those on
	// other union branches: every member for a leaf-list and every entry
	// holding this key for a list key.
	SiblingCount int
	// Values are the values this source checks, including the current value.
	// A key sees the values of that key across the list in delivered order.
	// An unordered list without delivery order supplies keys in lexical order.
	Values []string
	// LeftOut answers the earlier refusal of a definition at a data path.
	// A nil function, or a nil result, means no exclusion.
	LeftOut func(path []string) error
}

type referenceKeys struct {
	first  string
	total  int
	values []string
}

// sourceContext selects values by the same branch rule as checkValue.
func (w *referenceWalk) sourceContext(leaf Cursor, name string, frames []dataNode) (ReferenceContext, error) {
	node := leaf.Node()
	ctx := ReferenceContext{
		Leaf:                        node,
		ReadsSourcedAddressGroups:   HasSourcedAddressGroupReader(node),
		ReadsPacketSetAddressGroups: HasPacketSetAddressGroupReader(node),
		PacketSetTargetOnly:         HasPacketSetAddressGroupTarget(node),
		LeftOut:                     w.leftOut,
		Completion:                  w.completion,
	}
	parent := frames[len(frames)-1]
	var keys []string
	if len(parent.entries) != 0 {
		keys = listKeys(parent.entries[0])
	}
	ctx.IsKey = slices.Contains(keys, ctx.Leaf.Name)
	if ctx.IsKey {
		list := parent.entries[0].Node()
		container := frames[len(frames)-2]
		cacheKey := sourceKey{name: name, parent: container.id, leaf: ctx.Leaf}
		selected, cached := w.sourceKeys[cacheKey]
		if !cached {
			var err error
			selected, err = w.referenceKeyValues(container.data, list, leaf, name, len(keys) == 1)
			if err != nil {
				return ReferenceContext{}, err
			}
			w.sourceKeys[cacheKey] = selected
		}
		ctx.Values = selected.values
		ctx.SiblingCount = selected.total
		ctx.FirstKey = len(selected.values) != 0 && selected.first == parent.key
		return ctx, nil
	}
	items := leafValuesOf(leaf, parent.data[ctx.Leaf.Name])
	if ctx.Leaf.IsLeafList() {
		ctx.LeafListSize = len(items)
		ctx.SiblingCount = len(items)
	}
	for _, value := range items {
		if w.v.ReferenceForValue(leaf, value) == name {
			ctx.Values = append(ctx.Values, value)
		}
	}
	return ctx, nil
}

// referenceKeyValues reads a key stored in the entry, or the map key of a
// single-key list when its field was omitted during lowering.
func (w *referenceWalk) referenceKeyValues(container map[string]any, list *model.Node, leaf Cursor, source string, single bool) (referenceKeys, error) {
	key := leaf.Node().Name
	var selected referenceKeys
	add := func(mapKey string, fields map[string]any) {
		value, ok := fields[key].(string)
		if !ok {
			if !single {
				return
			}
			value = mapKey
		}
		selected.total++
		if w.v.ReferenceForValue(leaf, value) != source {
			return
		}
		if len(selected.values) == 0 {
			selected.first = mapKey
		}
		selected.values = append(selected.values, value)
	}
	_, delivered := container[configorder.OrderKey(list.Name)]
	if delivered || list.List.OrderedByUser {
		entries, err := configorder.Entries(container, list.Name, key)
		if err != nil {
			return referenceKeys{}, err
		}
		for _, entry := range entries {
			add(entry.Key, entry.Map)
		}
	} else {
		for _, entry := range configvalue.ListEntries(container[list.Name]) {
			add(entry.Key, entry.Fields)
		}
	}
	return selected, nil
}

// RejectsEmptyLeafList tells schema construction whether to retain a present
// list after its last value is removed. Deleting the leaf still removes it.
func RejectsEmptyLeafList(leaf Cursor) bool {
	if !leaf.Node().IsLeafList() {
		return false
	}
	sources := ReferenceSources(leaf.Node())
	if len(sources) == 0 {
		return false
	}
	var at []string
	for node := leaf; node.Node() != nil; node = dataParent(node) {
		if node.Node().IsList() {
			at = append(at, "")
		}
		at = append(at, node.Node().Name)
	}
	slices.Reverse(at)
	ctx := ReferenceContext{
		Leaf:                        leaf.Node(),
		ReadsSourcedAddressGroups:   HasSourcedAddressGroupReader(leaf.Node()),
		ReadsPacketSetAddressGroups: HasPacketSetAddressGroupReader(leaf.Node()),
		PacketSetTargetOnly:         HasPacketSetAddressGroupTarget(leaf.Node()),
		SchemaOnly:                  true,
	}
	for _, name := range sources {
		source, held := referenceSources[name]
		if held && source(nil, at, ctx).EmptyList != nil {
			return true
		}
	}
	return false
}
