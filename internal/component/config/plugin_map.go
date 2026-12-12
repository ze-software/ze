// Design: docs/architecture/config/transaction-protocol.md -- reconstruct delivered config sections
// Related: tree.go -- ToPluginMap; internal/core/configorder -- delivered list order
package config

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/configvalue"
)

// TreeFromPluginMap reconstructs containers and keyed lists from the shape
// ToPluginMap delivers, before or after JSON transport. A map whose children
// are all maps exposes both views because the wire shape does not distinguish
// a container from a keyed list. Delivered list order is retained; an absent
// order is never invented for a multi-entry list. The caller MUST NOT mutate m
// until this call returns.
// It also reconstructs what the lowerings carry beside the data: the private
// inactive member intent of ToRunningMap, and the
// written key of each list entry stored under a generated key, and refuses
// that record in any shape but its own, as configvalue.EntryKey does. The
// caller MUST use ActiveConfigMap before exposing that running projection as
// public configuration; reconstruction MUST restore intent after ordinary keys.
func TreeFromPluginMap(m map[string]any) (*Tree, error) {
	type pendingMap struct {
		source    map[string]any
		target    *Tree
		entryKeys bool
	}
	root := NewTree()
	pending := []pendingMap{{source: m, target: root}}
	// Each map in the finite decoded config is visited once. An explicit queue
	// keeps externally supplied nesting off the call stack.
	for next := 0; next < len(pending); next++ {
		item := pending[next]
		for key, value := range item.source {
			if IsInactiveMemberMetadata(key, value) {
				continue
			}
			// The list that holds this entry restores its written key below.
			if _, private := writtenListKeyOf(key, value); private {
				continue
			}
			// A record in any other shape is refused, as configvalue.EntryKey
			// refuses it: read as a leaf it would put a key nobody wrote into
			// play. A map is a list entry that happens to be keyed so.
			if key == configvalue.ListKeyField {
				if _, entry := value.(map[string]any); !entry {
					return nil, errMalformedListKeyRecord(value)
				}
			}
			// Order belongs beside the list. Inside the list, @noc and noc
			// can both be entry keys, each with its own object.
			if !item.entryKeys {
				if listName, ok := strings.CutPrefix(key, configorder.KeyPrefix); ok {
					if _, ok := item.source[listName].(map[string]any); !ok {
						return nil, fmt.Errorf("%s: order has no keyed list", key)
					}
					continue
				}
			}
			switch v := value.(type) {
			case string:
				item.target.Set(key, v)
				// A string can also be a singleton leaf-list; retain both views.
				item.target.AppendValue(key, v)
			case float64:
				item.target.Set(key, strconv.FormatFloat(v, 'f', -1, 64))
			case bool:
				item.target.Set(key, strconv.FormatBool(v))
			case map[string]any:
				child := NewTree()
				item.target.SetContainer(key, child)
				entries := 0
				allMaps := true
				for name, entry := range v {
					if IsInactiveMemberMetadata(name, entry) {
						continue
					}
					if _, private := writtenListKeyOf(name, entry); private {
						continue
					}
					entries++
					if _, ok := entry.(map[string]any); !ok {
						allMaps = false
						break
					}
				}
				if entries == 0 {
					allMaps = false
				}
				// An entry the tree stored under a generated key carries the
				// key it was written under (ToPluginMap, ToRunningMap).
				for name, entry := range v {
					entryMap, isMap := entry.(map[string]any)
					if !isMap {
						continue
					}
					written, recorded := writtenListKeyOf(configvalue.ListKeyField, entryMap[configvalue.ListKeyField])
					if !recorded {
						continue
					}
					item.target.setListEntryKeyLocked(key, name, written)
				}
				ordered := false
				if !item.entryKeys {
					_, ordered = item.source[configorder.OrderKey(key)]
				}
				if ordered {
					entries, err := configorder.Entries(item.source, key, "")
					if err != nil {
						return nil, err
					}
					for _, entry := range entries {
						item.target.listOrder[key] = append(item.target.listOrder[key], entry.Key)
					}
				}
				// Only a complete delivered order or a single entry identifies
				// the entry map. A container can also hold only objects.
				pending = append(pending, pendingMap{
					source: v, target: child, entryKeys: allMaps && (ordered || entries == 1),
				})
				if !allMaps {
					continue
				}
				// Both trees are private until return. The queued visit fills
				// this shared map, so the two views reference the same entries.
				item.target.lists[key] = child.containers
				if entries == 1 {
					if !ordered {
						for name, entry := range v {
							if IsInactiveMemberMetadata(name, entry) {
								continue
							}
							if _, private := writtenListKeyOf(name, entry); private {
								continue
							}
							item.target.listOrder[key] = []string{name}
						}
					}
				}
			case []string:
				if len(v) == 0 {
					item.target.KeepEmptyList(key)
				}
				for _, entry := range v {
					item.target.AppendValue(key, entry)
				}
			case []any:
				if len(v) == 0 {
					item.target.KeepEmptyList(key)
				}
				for index, entry := range v {
					text, ok := entry.(string)
					if !ok {
						return nil, fmt.Errorf("%s[%d]: expected string, got %T", key, index, entry)
					}
					item.target.AppendValue(key, text)
				}
			default:
				return nil, fmt.Errorf("%s: unsupported plugin config value %T", key, value)
			}
		}
		// MUST follow ordinary keys: their AppendValue calls must not
		// reactivate or duplicate a member restored from private intent.
		if err := restoreRunningMembers(item.source, item.target); err != nil {
			return nil, err
		}
	}
	return root, nil
}

// errMalformedListKeyRecord refuses a configvalue.ListKeyField whose value is
// not the record ListKeyRecord reads.
func errMalformedListKeyRecord(value any) error {
	return fmt.Errorf("config map field %s holds %v, which is not the key a list entry was written under: "+
		"the field MUST be an array holding that one key, such as [\"192.0.2.1\"]; "+
		"fix the program that built the map to write that array, or to leave the field out "+
		"for an entry stored under the key it was written under", configvalue.ListKeyField, value)
}
