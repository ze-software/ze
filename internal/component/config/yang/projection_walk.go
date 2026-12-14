// Design: docs/architecture/config/yang-config-design.md -- external reference projections.
// Related: projection.go -- schema paths and callbacks held by the plan.

package yang

import (
	"errors"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
)

type projectionRecord struct {
	Source string              `json:"source"`
	Path   []projectionSegment `json:"path"`
	Values []projectionValue   `json:"values"`
}

type projectionSegment struct {
	Module string          `json:"module"`
	Name   string          `json:"name"`
	Keys   []projectionKey `json:"keys,omitempty"`
}

type projectionKey struct {
	Module string `json:"module"`
	Name   string `json:"name"`
	Value  string `json:"value"`
}

type projectionValue struct {
	Position int    `json:"position"`
	Token    string `json:"token"`
	ProjectionAnswer
}

type projectionWalk struct {
	validator *Validator
	records   []projectionRecord
}

type projectionInstance struct {
	data map[string]any
	path []projectionSegment
}

func (p projectionPath) failure(problem string) error {
	return opererr.New("Cannot resolve "+p.qualified,
		problem, "Contact your Ze maintainer for a corrected build.")
}

// project follows only the data nodes of this path. Keep each list's
// siblings together until its key has been resolved.
func (w *projectionWalk) project(path projectionPath, snapshot map[string]any) error {
	var section map[string]any
	if raw, present := snapshot[path.source.read]; present {
		var valid bool
		section, valid = raw.(map[string]any)
		if !valid {
			return path.failure("The dependency " + quoted(path.source.read) + " is not a section")
		}
	}
	parents := []projectionInstance{{data: snapshot}}
	leaf := path.nodes[len(path.nodes)-1]
	for i, cursor := range path.nodes[:len(path.nodes)-1] {
		node := cursor.Node()
		keys := listKeys(cursor)
		keyIndex := -1
		if i == len(path.nodes)-2 {
			keyIndex = slices.Index(keys, leaf.Node().Name)
		}
		var next []projectionInstance
		for _, parent := range parents {
			raw, present := parent.data[node.Name]
			if !present {
				continue
			}
			if !node.IsList() {
				data, valid := raw.(map[string]any)
				if !valid {
					return path.failure("Expected a container at " + quoted(node.Name))
				}
				next = append(next, parent.child(cursor, data, nil))
				continue
			}
			entries, err := parent.entries(cursor, keys)
			if err != nil {
				return opererr.Wrap(err, "Cannot resolve "+path.qualified,
					"Ze needs every list key and its position to identify the selected values",
					"Contact your Ze maintainer for a corrected build.")
			}
			if keyIndex < 0 {
				next = append(next, entries...)
				continue
			}
			tokens := make([]string, len(entries))
			for j, entry := range entries {
				tokens[j] = entry.path[len(entry.path)-1].Keys[keyIndex].Value
			}
			if err := w.emit(path, section, parent.child(cursor, nil, nil), tokens, entries); err != nil {
				return err
			}
		}
		parents = next
	}
	for _, parent := range parents {
		raw, present := parent.data[leaf.Node().Name]
		if !present {
			continue
		}
		tokens := leafValuesOf(leaf, raw)
		if !projectionTokensIntact(raw, len(tokens)) {
			return path.failure("The delivered value contains a token that is not a string")
		}
		if err := w.emit(path, section, parent.child(leaf, nil, nil), tokens, nil); err != nil {
			return err
		}
	}
	return nil
}

// LeafList omits non-string items. Such an omission would move later
// ordinals, so compare with the delivered size before selecting branches.
func projectionTokensIntact(raw any, count int) bool {
	switch values := raw.(type) {
	case string:
		return count == 1
	case []string:
		return count == len(values)
	case []any:
		return count == len(values)
	default:
		return false
	}
}

func (p projectionInstance) child(cursor Cursor, data map[string]any, keys []projectionKey) projectionInstance {
	node := cursor.Node()
	segment := projectionSegment{Module: node.Module, Name: node.Name, Keys: keys}
	return projectionInstance{data: data, path: append(slices.Clip(p.path), segment)}
}

func (p projectionInstance) entries(list Cursor, keys []string) ([]projectionInstance, error) {
	node := list.Node()
	if len(keys) == 0 {
		return nil, errors.New("the list " + quoted(node.Name) + " has no key")
	}
	var entries []configorder.Entry
	_, delivered := p.data[configorder.OrderKey(node.Name)]
	if delivered || node.List.OrderedByUser {
		ordered, err := configorder.Entries(p.data, node.Name, keys[0])
		if err != nil {
			return nil, err
		}
		entries = ordered
	} else {
		raw, ok := p.data[node.Name].(map[string]any)
		if !ok {
			return nil, invalidProjectionList(list)
		}
		for _, entry := range configvalue.ListEntries(raw) {
			entries = append(entries, configorder.Entry{Key: entry.Key, Map: entry.Fields})
		}
		if len(entries) != len(raw) {
			return nil, invalidProjectionList(list)
		}
	}
	instances := make([]projectionInstance, 0, len(entries))
	for _, entry := range entries {
		key, err := configvalue.EntryKey(entry.Key, entry.Map)
		if err != nil {
			return nil, err
		}
		item := dataNode{entries: []Cursor{list}, key: key, data: entry.Map}
		var values []projectionKey
		for _, name := range keys {
			leaf := list.DataChild(name)
			if !leaf.Valid() {
				return nil, invalidProjectionList(list)
			}
			value, found := listEntryKey(item, name)
			if !found {
				value, found = leaf.Node().SingleDefaultValue()
				if !found {
					return nil, invalidProjectionList(list)
				}
			}
			values = append(values, projectionKey{Module: leaf.Node().Module, Name: name, Value: value})
		}
		instances = append(instances, p.child(list, entry.Map, values))
	}
	return instances, nil
}

func invalidProjectionList(list Cursor) error {
	return errors.New("invalid entries in " + list.Path())
}

func (p projectionInstance) command() string {
	var words []string
	for _, segment := range p.path {
		words = append(words, segment.Name)
		for i, key := range segment.Keys {
			if i > 0 {
				words = append(words, key.Name)
			}
			words = append(words, configtext.QuoteCommandWord(key.Value))
		}
	}
	return strings.Join(words, " ")
}

func (w *projectionWalk) emit(path projectionPath, section map[string]any, at projectionInstance, tokens []string, entries []projectionInstance) error {
	leaf := path.nodes[len(path.nodes)-1]
	ctx := ReferenceContext{Leaf: leaf.Node(), IsKey: entries != nil}
	if ctx.Leaf.IsLeafList() {
		ctx.LeafListSize = len(tokens)
		ctx.SiblingCount = len(tokens)
	}
	if ctx.IsKey {
		ctx.SiblingCount = len(tokens)
	}
	var positions []int
	for i, token := range tokens {
		if w.validator.ReferenceForValue(leaf, token) == path.name {
			ctx.Values = append(ctx.Values, token)
			positions = append(positions, i)
		}
	}
	if len(positions) == 0 {
		switch {
		case len(tokens) != 0, ctx.IsKey:
			return nil
		}
	}
	answers, err := path.source.resolve(section, at.command(), ctx)
	if err != nil {
		return err
	}
	if len(answers) != len(positions) {
		return path.failure("The number of resolved values differs from the number of selected tokens")
	}
	record := projectionRecord{Source: path.name, Path: at.path}
	for i, position := range positions {
		answer := answers[i]
		if answer.Kind == "" {
			return path.failure("A resolved value has no kind")
		}
		if !canonicalNetworks(answer.IPv4, 32) {
			return path.failure("A resolved IPv4 prefix is not a canonical IPv4 network")
		}
		if !canonicalNetworks(answer.IPv6, 128) {
			return path.failure("A resolved IPv6 prefix is not a canonical IPv6 network")
		}
		if answer.IPv4 == nil {
			answer.IPv4 = []netip.Prefix{}
		}
		if answer.IPv6 == nil {
			answer.IPv6 = []netip.Prefix{}
		}
		value := projectionValue{Position: position, Token: tokens[position], ProjectionAnswer: answer}
		if ctx.IsKey {
			instance := entries[position].child(leaf, nil, nil)
			w.records = append(w.records, projectionRecord{Source: path.name, Path: instance.path, Values: []projectionValue{value}})
			continue
		}
		record.Values = append(record.Values, value)
	}
	if len(record.Values) != 0 {
		w.records = append(w.records, record)
	}
	return nil
}

func canonicalNetworks(prefixes []netip.Prefix, addressBits int) bool {
	for _, prefix := range prefixes {
		if prefix.Addr().BitLen() != addressBits {
			return false
		}
		if prefix.Masked() != prefix {
			return false
		}
	}
	return true
}
