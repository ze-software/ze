// Design: docs/architecture/config/syntax.md — ze:required enforcement
// Related: yang_schema.go — YANG-to-schema conversion (parses ze:required)
// Related: schema.go — ListNode.Required field

package config

import (
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// RequiredViolation reports a missing ze:required field on a list entry.
type RequiredViolation struct {
	AnchorPath string   // schema path to the list (e.g., "bgp/peer")
	EntryKey   string   // list entry key as the operator wrote it (e.g., "london")
	FieldPath  string   // missing descendant path (e.g., "connection/remote/ip")
	SetHint    string   // suggested set command, each list entry addressed as in Path
	Path       []string // instance path words; a list entry is named by its storage key, the address a set line reaches it by
	BGPPeer    bool     // the entry is a BGP peer of a network instance (CheckRequiredBesideBGP)
}

// writtenEntryKey answers the key the entry a lowered map holds under
// storageKey was written under. An entry written under a key its list already
// held is lowered under a generated key, and ToPluginMap and ToRunningMap put
// the written key beside its fields (configvalue.ListKeyField). ToMap carries
// no such record, so for a map it lowered the answer is storageKey.
func writtenEntryKey(storageKey string, entry map[string]any) string {
	if written, recorded := configvalue.ListKeyRecord(entry[configvalue.ListKeyField]); recorded {
		return written
	}
	return storageKey
}

// CheckRequired walks the schema for ListNodes carrying ze:required and
// validates that each present config instance has the required descendant.
// Operates on map[string]any: the output of Tree.ToPluginMap, whose record of
// the key a repeat was written under names the entry in EntryKey (Tree.ToMap
// carries none, so a repeat is named by its storage key), or ResolveBGPTree.
func CheckRequired(schema *Schema, data map[string]any) []RequiredViolation {
	if schema == nil || len(data) == 0 {
		return nil
	}
	var violations []RequiredViolation
	walkRequired(schema.root, data, "", nil, &violations)
	return violations
}

// CheckRequiredBesideBGP is CheckRequired without the top-level bgp block, whose peers
// the BGP engine judges. A peer of a network instance is in the answer, and marked. The
// setting that its group or the bgp level of the instance gives it is no violation.
func CheckRequiredBesideBGP(schema *Schema, data map[string]any) []RequiredViolation {
	beside := maps.Clone(data)
	delete(beside, bgpBlockRoot)
	var violations []RequiredViolation
	for _, violation := range CheckRequired(schema, beside) {
		levels, field, ofPeer := instancePeerLevels(beside, violation.Path)
		violation.BGPPeer = ofPeer
		inherited := func(level map[string]any) bool { return hasNestedMapValue(level, field) }
		if ofPeer && slices.ContainsFunc(levels, inherited) {
			continue
		}
		violations = append(violations, violation)
	}
	return violations
}

// instancePeerLevels answers the levels a BGP peer of a network instance inherits from,
// its bgp block and its group, and the path of the setting below the peer. words is
// `network instance <name> bgp [group <name>] peer <name> <setting...>`, and any other
// path answers false.
func instancePeerLevels(data map[string]any, words []string) (levels []map[string]any, field []string, ofPeer bool) {
	prefix := BGPPathPrefix("*")
	if len(words) < len(prefix) {
		return nil, nil, false
	}
	for i, word := range prefix {
		if word != "*" && word != words[i] {
			return nil, nil, false
		}
	}
	at := data
	for _, word := range words[:len(prefix)] {
		at, _ = at[word].(map[string]any) // absent reads as an empty level: a peer below it was found
	}
	levels = append(levels, at)
	rest := words[len(prefix):]
	if len(rest) > 2 && rest[0] == "group" {
		groups, _ := at["group"].(map[string]any)
		group, _ := groups[rest[1]].(map[string]any)
		levels, rest = append(levels, group), rest[2:]
	}
	if len(rest) > 2 && rest[0] == "peer" {
		return levels, rest[2:], true
	}
	return nil, nil, false
}

func walkRequired(node Node, data map[string]any, path string, words []string, violations *[]RequiredViolation) {
	switch n := node.(type) {
	case *ContainerNode:
		for _, name := range n.order {
			child := n.children[name]
			childPath := appendRequiredPath(path, name)
			childData, ok := data[name].(map[string]any)
			if !ok {
				continue
			}
			walkRequired(child, childData, childPath, append(slices.Clone(words), name), violations)
		}

	case *ListNode:
		checkListRequired(n, data, path, words, violations)
		for _, entryKey := range sortedAnyMapKeys(data) {
			entryData, ok := data[entryKey].(map[string]any)
			if !ok {
				continue
			}
			for _, name := range n.order {
				child := n.children[name]
				childPath := appendRequiredPath(path, name)
				childData, ok := entryData[name].(map[string]any)
				if !ok {
					continue
				}
				childWords := append(slices.Clone(words), ListKeyTokens(n, entryKey)...)
				childWords = append(childWords, name)
				walkRequired(child, childData, childPath, childWords, violations)
			}
		}
	}
}

func checkListRequired(listNode *ListNode, data map[string]any, anchorPath string, words []string, violations *[]RequiredViolation) {
	if len(listNode.Required) == 0 {
		return
	}

	entryKeys := sortedAnyMapKeys(data)
	for _, entryKey := range entryKeys {
		entryData, ok := data[entryKey].(map[string]any)
		if !ok {
			continue
		}
		for _, reqPath := range listNode.Required {
			if len(reqPath) == 0 || reqPath[0] == "" {
				continue
			}
			if !hasNestedMapValue(entryData, reqPath) {
				fieldStr := textbuf.Join(reqPath, "/")
				var tb textbuf.Buffer
				setting := append(slices.Clone(words), ListKeyTokens(listNode, entryKey)...)
				setting = append(setting, reqPath...)
				tb.Str("set")
				for _, word := range setting {
					tb.Byte(' ').Str(configtext.QuoteCommandWord(word))
				}
				*violations = append(*violations, RequiredViolation{
					AnchorPath: anchorPath,
					EntryKey:   writtenEntryKey(entryKey, entryData),
					FieldPath:  fieldStr,
					SetHint:    tb.Str(" <value>").String(),
					Path:       setting,
				})
			}
		}
	}
}

func hasNestedMapValue(m map[string]any, path []string) bool {
	current := m
	for i, key := range path {
		val, exists := current[key]
		if !exists {
			return false
		}
		if i == len(path)-1 {
			s, ok := val.(string)
			return !ok || s != ""
		}
		next, ok := val.(map[string]any)
		if !ok {
			return false
		}
		current = next
	}
	return false
}

// HasNonBGPRequired reports whether any list outside the "bgp" subtree
// carries ze:required fields. Callers use this to skip the ToMap cost
// when no non-BGP required fields exist.
func HasNonBGPRequired(schema *Schema) bool {
	if schema == nil || schema.root == nil {
		return false
	}
	for _, name := range schema.root.order {
		if name == string(ConfigTypeBGP) {
			continue
		}
		if hasRequiredInSubtree(schema.root.children[name]) {
			return true
		}
	}
	return false
}

func hasRequiredInSubtree(node Node) bool {
	switch n := node.(type) {
	case *ContainerNode:
		for _, name := range n.order {
			if hasRequiredInSubtree(n.children[name]) {
				return true
			}
		}
	case *ListNode:
		if len(n.Required) > 0 {
			return true
		}
		for _, name := range n.order {
			if hasRequiredInSubtree(n.children[name]) {
				return true
			}
		}
	}
	return false
}

func appendRequiredPath(prefix, name string) string {
	if prefix == "" {
		return name
	}
	var tb textbuf.Buffer
	return tb.Str(prefix).Byte('/').Str(name).String()
}

func sortedAnyMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
