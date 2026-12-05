// Design: docs/architecture/config/syntax.md — ze:required enforcement
// Related: yang_schema.go — YANG-to-schema conversion (parses ze:required)
// Related: schema.go — ListNode.Required field

package config

import (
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
