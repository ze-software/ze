package configvalue

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEntryKeyReadsTheWrittenKey reads the key of a delivered list entry with
// and without the ListKeyField record, before and after JSON transport.
//
// VALIDATES: an entry delivered under a generated storage key answers the key
// its record holds; an entry with no record answers its storage key verbatim,
// a key that ends in `#` and digits included.
// PREVENTS: a reader taking `ipv4/unicast#1` for the family of a repeated
// `nlri` line, or shortening a key the operator wrote as `edge#3` to `edge`.
func TestEntryKeyReadsTheWrittenKey(t *testing.T) {
	for _, tc := range []struct {
		name       string
		storageKey string
		entry      map[string]any
		want       string
	}{
		{"a repeat answers its written key", "ipv4/unicast#1", map[string]any{ListKeyField: []any{"ipv4/unicast"}, "content": "add 10.0.1.0/24"}, "ipv4/unicast"},
		{"a key the operator wrote is kept whatever it ends with", "edge#3", map[string]any{"content": "x"}, "edge#3"},
		{"a plain key is kept", "ipv4/unicast", map[string]any{"content": "add 10.0.0.0/24"}, "ipv4/unicast"},
		{"an entry with no fields is kept", "default", nil, "default"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := EntryKey(tc.storageKey, tc.entry)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)

			// The same entry after JSON transport, the shape a forked plugin reads.
			encoded, err := json.Marshal(tc.entry)
			require.NoError(t, err)
			var decoded map[string]any
			require.NoError(t, json.Unmarshal(encoded, &decoded))
			got, err = EntryKey(tc.storageKey, decoded)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

// TestEntryKeyRefusesAMalformedRecord feeds EntryKey the reserved field in
// every shape other than the record.
//
// VALIDATES: a reserved field that is not an array of one string is an error.
// PREVENTS: a malformed record answering the storage key, a key nobody wrote.
func TestEntryKeyRefusesAMalformedRecord(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value any
	}{
		{"a bare string", "ipv4/unicast"},
		{"an empty array", []any{}},
		{"two keys", []any{"ipv4/unicast", "ipv6/unicast"}},
		{"a non-string key", []any{1.0}},
		{"a map", map[string]any{"key": "ipv4/unicast"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := EntryKey("ipv4/unicast#1", map[string]any{ListKeyField: tc.value})
			require.Error(t, err)
			assert.Contains(t, err.Error(), ListKeyField)
			assert.Contains(t, err.Error(), "ipv4/unicast#1")

			_, recorded := ListKeyRecord(tc.value)
			assert.False(t, recorded)
		})
	}
}
