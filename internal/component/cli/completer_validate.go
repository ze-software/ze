// Design: docs/architecture/config/yang-config-design.md — YANG value validation
// Overview: completer.go — YANG-driven completion engine

package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var errNoSchemaLoaded = errors.New("no schema loaded")

// IsConfigFalse reports whether any node in path has config false set.
// YANG config false is inherited: if a container is config false, all children are too.
func (c *Completer) IsConfigFalse(path []string) bool {
	return c.isConfigFalse(path)
}

// isConfigFalse checks if any node in the path has config false set.
// YANG config false is inherited: if a container is config false, all children are too.
func (c *Completer) isConfigFalse(path []string) bool {
	if c.schema == nil {
		return false
	}
	// Check each prefix of the path for config false
	for i := 1; i <= len(path); i++ {
		entry := c.getEntry(path[:i])
		if entry != nil && entry.Config == model.False {
			return true
		}
	}
	return false
}

// ValidateTokenPath walks the full token path (including list key values) against the schema.
// Unlike getEntry (which skips list keys silently), this enforces that every list has a key value.
// Returns an error naming the first invalid token; nil when the whole path is valid.
func (c *Completer) ValidateTokenPath(tokens []string) error {
	return c.validateTokenPath(tokens)
}

// validateTokenPath walks the full token path (including list key values) against the schema.
// Unlike getEntry (which skips list keys silently), this enforces that every list has a key value.
// Returns an error naming the first invalid token; nil when the whole path is valid.
func (c *Completer) validateTokenPath(tokens []string) error {
	if c.schema == nil {
		return errNoSchemaLoaded
	}
	if len(tokens) == 0 {
		return errEmptyPath
	}

	entry := c.findModuleEntry(tokens[0])
	if entry == nil {
		return fmt.Errorf("unknown path: %s", tokens[0])
	}

	for i := 1; i < len(tokens); i++ {
		part := tokens[i]
		children := effectiveChildren(entry)
		if len(children) == 0 {
			return fmt.Errorf("unknown path: %s", textbuf.Join(tokens[:i+1], " "))
		}
		child, ok := children[part]
		if !ok {
			return fmt.Errorf("unknown path: %s", textbuf.Join(tokens[:i+1], " "))
		}
		entry = child

		// If this is a list, the next token MUST open the entry address (a key
		// value, not an omitted-key schema child). A token whose spelling also
		// matches a child node is accepted as a key when it matches the list's
		// key leaf name or when the token after it proves it is a key (see
		// listRestStartsWithKey).
		if entry.IsList() {
			if i+1 >= len(tokens) {
				return fmt.Errorf("%s is a list — requires a key (e.g., %s <key> ...)", part, part)
			}
			if !listRestStartsWithKey(entry, tokens[i+1:]) {
				return fmt.Errorf("%s is a list — requires a key (e.g., %s <key> %s ...)", part, part, tokens[i+1])
			}
			// Next token opens the entry address: skip it, and a multi-leaf
			// key's `name value` pairs after it.
			i += config.ListAddressSpan(strings.Fields(entry.List.Key), tokens[i+1:], func(string) bool { return false })
		}
	}

	return nil
}

// listRestStartsWithKey reports whether rest[0] after a YANG list node opens an
// entry key rather than naming a child of the list with the key omitted.
//
// A token not among entry's children is always a key. A token matching a child
// of entry is still a key when entry is keyed and either:
//   - it equals entry's single key leaf name (e.g., `peer name description`), or
//   - a following token rest[1] names a child of entry itself and NOT a direct
//     child of the matched child node (e.g., `bus endpoint rib receive ...`,
//     where `rib` is both a child container of `endpoint` and the entry's key).
func listRestStartsWithKey(entry *model.Node, rest []string) bool {
	if len(rest) == 0 {
		return false
	}
	return !listRestOmitsKey(entry, rest)
}

func listRestOmitsKey(entry *model.Node, rest []string) bool {
	children := effectiveChildren(entry)
	child := children[rest[0]]
	if child == nil {
		return false
	}
	if entry.List == nil {
		return true
	}
	if entry.List.Key == "" {
		return true
	}
	if entry.List.Key == rest[0] {
		return false
	}
	if len(rest) >= 2 && children[rest[1]] != nil && effectiveChildren(child)[rest[1]] == nil {
		return false
	}
	return true
}

// getListKeyEntry returns the YANG entry for a list's first key leaf, the
// one the first value of an entry address is typed for.
// For example, peer list with key "address" returns the address leaf entry,
// and single-hop-session with key "peer vrf interface" returns peer.
func (c *Completer) getListKeyEntry(listPath []string) *model.Node {
	listEntry := c.getEntry(listPath)
	if !listEntry.IsList() {
		return nil
	}
	keys := strings.Fields(listEntry.List.Key)
	if len(keys) == 0 {
		return nil
	}
	return listEntry.Child(keys[0])
}

// valueSchema answers the config schema over the completer's own module set
// (config.SchemaOf), built once. The value and key checks judge with it, so a
// completer built over another set (a test's probe module) finds that set's
// nodes rather than the shipped schema's.
func (c *Completer) valueSchema() (*config.Schema, error) {
	c.valuesOnce.Do(func() {
		c.values, c.valuesErr = config.SchemaOf(c.schema)
	})
	return c.values, c.valuesErr
}

// keyRefusal answers the refusal of key as the first key of a new entry of
// the list at listPath, by the check the creator applies (EnsureListEntry,
// config.ValidateListKey), or nil when the list takes it. Completion offers a
// typed key as a new entry only when the creator would accept it.
func (c *Completer) keyRefusal(listPath []string, key string) error {
	schema, err := c.valueSchema()
	if err != nil {
		return err
	}
	list, isList := schema.LookupTokenPath(listPath).(*config.ListNode)
	if !isList {
		return fmt.Errorf("unknown list: %s", textbuf.Join(listPath, " "))
	}
	return config.ValidateListKey(list, listPath, key)
}
