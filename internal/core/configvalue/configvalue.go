// Design: docs/architecture/config/syntax.md -- the shapes a delivered config value takes
//
// Package configvalue reads a YANG leaf-list or a YANG list out of the config
// map that Tree.ToMap produces (internal/component/config/tree.go).
//
// It exists because that map does not hold what the node type suggests, and
// four readers guessed wrong. A leaf-list is not always a slice: ToMap omits it
// at zero active members, collapses it to a bare string at exactly one, and
// emits a slice only at two or more. A list is never a slice at any count: it
// is a map of list key to entry, and the key is not repeated inside the entry.
//
// Delivery adds one more shape. An in-process component receives the map from
// ToMap unchanged, so a multi-member leaf-list reaches it as a []string. A
// plugin receives the same map marshaled to JSON, so the same leaf-list
// reaches it as a []any. Both are the producer's, and both are read here.
//
// The failure this removes is silent. A reader that asserts []any on such a
// value gets a failed assertion rather than an error, so the operator's setting
// is discarded with no message anywhere: the option works when they write two
// values and vanishes when they write one.
package configvalue

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// LeafList coerces a YANG leaf-list value into its members, in the order the
// producer emitted them. It accepts every shape Tree.ToMap and the JSON
// delivery after it can produce: a bare string for one member, a []string for
// several in process, and a []any for several over JSON.
//
// It returns nil for an absent value, an empty value, and a value of any other
// type, because every caller reads nil as "the operator configured nothing". A
// lone empty string is that case too: one empty member and an unset leaf are
// indistinguishable once ToMap has collapsed the leaf-list to a scalar.
//
// Every member of a slice is kept, the empty string included. A reader that
// rejects an empty member MUST do it in its own validation, where it can name
// the leaf: dropping the member here would be the silent discard this package
// exists to end, and it would answer differently on the two delivery paths.
// The returned slice is never aliased to the caller's.
//
// Safe for concurrent use.
func LeafList(v any) []string {
	switch list := v.(type) {
	case string:
		if list == "" {
			return nil
		}
		return []string{list}
	case []string:
		if len(list) == 0 {
			return nil
		}
		members := make([]string, len(list))
		copy(members, list)
		return members
	case []any:
		members := make([]string, 0, len(list))
		for _, item := range list {
			s, ok := item.(string)
			if !ok {
				continue
			}
			members = append(members, s)
		}
		if len(members) == 0 {
			return nil
		}
		return members
	}
	return nil
}

// ListEntry is one entry of a YANG list. Key is the value of the list key leaf,
// which Tree.ToMap uses as the map key and does not repeat inside Fields, so
// looking the key leaf up in Fields finds nothing.
type ListEntry struct {
	// Key is the entry's key in the delivered map: the value of the list's key
	// leaf as the operator wrote it, except for an entry delivered under a
	// generated storage key, whose written key EntryKey answers.
	Key string
	// Fields holds the entry's other leaves. It is the delivered map rather
	// than a copy, so a caller MUST NOT write to it.
	Fields map[string]any
}

// ListEntries coerces a YANG list value into its entries, sorted by key so that
// two reads of one config produce one order. Tree.ToMap emits a list as a map
// of key to entry at every count, one included, so this reads that map and
// nothing else.
//
// It returns nil for an absent value and for a value of any other type. An
// entry whose body is not a map is skipped rather than reported, because
// Tree.ToMap cannot produce one.
//
// A list declared `ordered-by user` MUST NOT be read here, because sorting by
// key substitutes the alphabet for the order the operator wrote and a
// first-match-wins list then evaluates in an order nobody chose. Read such a
// list with configorder.Entries (internal/core/configorder), which carries the
// delivered order and refuses a multi-entry list that arrives without one.
//
// Safe for concurrent use.
func ListEntries(v any) []ListEntry {
	byKey, ok := v.(map[string]any)
	if !ok || len(byKey) == 0 {
		return nil
	}
	entries := make([]ListEntry, 0, len(byKey))
	for key, body := range byKey {
		fields, ok := body.(map[string]any)
		if !ok {
			continue
		}
		entries = append(entries, ListEntry{Key: key, Fields: fields})
	}
	if len(entries) == 0 {
		return nil
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Key < entries[j].Key })
	return entries
}

// ListKeyField is the reserved key under which a delivered list entry carries
// the key the operator wrote, when the entry is delivered under a key of its
// own. A list holds one entry per key, so the config tree stores a second
// entry written under a key the list already holds (two `update` blocks, two
// `ipv4/unicast add ...` lines of one `nlri` block) under a generated storage
// key, and the lowered map keys the entry by that storage key. The storage key
// is opaque: its spelling says nothing, and a key the operator wrote can end
// the way a generated one does. The record says which key the entry was
// written under. No YANG node name starts with `!` (RFC 7950 Section 6.2), so
// the record never shadows a field the entry holds.
const ListKeyField = "!list-key"

// ListKeyRecord answers the written key value holds when value has the shape
// of the ListKeyField record: an array holding that one key as a string. The
// second return is false for any other shape.
//
// Safe for concurrent use.
func ListKeyRecord(value any) (string, bool) {
	record, isArray := value.([]any)
	if !isArray {
		return "", false
	}
	if len(record) != 1 {
		return "", false
	}
	written, isString := record[0].(string)
	return written, isString
}

// EntryKey answers the key the operator wrote for the list entry delivered
// under storageKey: the key its ListKeyField record holds, or storageKey when
// the entry carries no record. A reader that compares an entry's key with a
// value (a family, a name) compares this key, and never parses the storage
// key.
//
// It returns an error when the entry carries the reserved field in any shape
// other than the record, because a producer that wrote one cannot have meant
// the storage key, and answering it would put a key nobody wrote into play.
//
// Safe for concurrent use.
func EntryKey(storageKey string, entry map[string]any) (string, error) {
	value, recorded := entry[ListKeyField]
	// refuse-by-default: guards ListKeyField -- an entry with no record is stored under the key the operator wrote, so its storage key is the answer, not a stand-in for one
	if !recorded {
		return storageKey, nil
	}
	written, valid := ListKeyRecord(value)
	if !valid {
		return "", fmt.Errorf("list entry %q: %s is %v, want an array holding the one key the entry was written under", storageKey, ListKeyField, value)
	}
	return written, nil
}

// Bool coerces a YANG boolean leaf into its value.
//
// A plain leaf arrives as the STRING the operator wrote, at both ends of the
// delivery. Tree.values is a map[string]string and (*Tree).toMap copies it
// through unchanged, so an in-process component and a plugin both read "true"
// rather than true. A Go bool is accepted anyway, because a test that builds
// its own map is the one caller that can hold one, and refusing it there would
// teach the test a shape the daemon never sends.
//
// The second return says whether a value was read. A caller that gets false
// keeps its own default; it MUST NOT read the first return, which is the zero
// value and is indistinguishable from a configured false.
//
// A reader that asserts .(bool) on the delivered map never succeeds, so the
// operator's setting is discarded with no message anywhere. That is the failure
// this function ends, and it is the same one LeafList ends for a leaf-list.
func Bool(v any) (bool, bool) {
	switch value := v.(type) {
	case bool:
		return value, true
	case string:
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return false, false
		}
		return parsed, true
	default:
		return false, false
	}
}

// Int coerces a YANG integer leaf into its value, over the same delivery shapes
// as Bool: the decimal STRING the operator wrote, at both ends.
//
// A float64 is accepted as well, and it is the shape any number takes once a
// map has been through encoding/json. No Ze producer puts a number in a
// delivered config today, and accepting one costs a branch rather than a
// silence: were a producer to start, the alternative is this function
// answering false and every caller keeping its default with nothing logged.
//
// A float is accepted only when it is a whole number in range, because a YANG
// integer leaf has no fractional value and rounding one would answer a question
// the operator never asked.
//
// The second return says whether a value was read, and the first MUST NOT be
// read when it is false: zero is a legal setting for many leaves, so a caller
// cannot tell a configured zero from an absent leaf any other way.
func Int(v any) (int64, bool) {
	switch value := v.(type) {
	case float64:
		if value != math.Trunc(value) {
			return 0, false
		}
		// The upper bound is written as the negated minimum, not as MaxInt64.
		// MaxInt64 is 2^63-1, which float64 cannot hold: converting it for the
		// comparison rounds it UP to 2^63, so a value of exactly 2^63 passes
		// the test and int64() then converts a number no int64 holds. That
		// conversion is implementation-defined, and it answers 2^63-1 on arm64
		// and -2^63 on amd64: a wrong value labeled valid, differently on each
		// machine. MinInt64 is -2^63 and IS exactly representable, so its
		// negation is the first float64 above the range and >= refuses it.
		if value < math.MinInt64 || value >= -float64(math.MinInt64) {
			return 0, false
		}
		return int64(value), true
	case string:
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

// Section unwraps a config section delivered to a plugin, given the ConfigRoot
// the plugin declared.
//
// A section arrives wrapped in its FULL path, one map per segment:
// ExtractConfigSubtree (internal/component/config/plugin_verify.go) wraps the
// extracted node outward for every segment, so a plugin declaring the root
// "fib/kernel" receives {"fib":{"kernel":{...}}} rather than the inner object.
// A reader that indexes the delivered map by leaf name finds nothing, keeps
// every default, and logs nothing: the silent discard this package exists to
// end, one level up from the type assertions LeafList and Bool answer.
//
// A "*" inside the root crosses a list. Such a section holds the block of one
// entry (its NetworkInstance field names which), so "*" stands for the one key
// the list holds, and a list that holds several is not such a section.
//
// It returns nil when the wrapper does not hold the declared path, which is
// what a section carrying a different root looks like. A single-segment root
// still wraps, so "storage" arrives as {"storage":{...}} and unwraps here too.
//
// Five plugins hand-roll this walk today, each with its own error per level
// (parseFibVPPConfigSection is the fullest). They are unmigrated: this is the
// one declaration for a caller that wants it.
func Section(root string, delivered map[string]any) map[string]any {
	// "*" asks for the whole tree, and ExtractConfigSubtree returns it
	// UNWRAPPED for that root. Walking it would look up a literal "*" key and
	// answer nil, which is the silent-then-refusing failure this helper ends.
	if root == "*" {
		return delivered
	}
	current := delivered
	for segment := range strings.SplitSeq(root, "/") {
		if segment == "" {
			continue
		}
		if segment == "*" && len(current) == 1 {
			for key := range current {
				segment = key
			}
		}
		next, ok := current[segment].(map[string]any)
		if !ok {
			return nil
		}
		current = next
	}
	return current
}
