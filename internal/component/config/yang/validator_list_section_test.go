package yang

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// listSectionModule declares a top-level list beside a top-level container.
const listSectionModule = `module zone-conf {
    namespace "urn:ze:test:zone";
    prefix zn;
    list zone {
        key name;
        max-elements 2;
        leaf name { type string { length "1..4"; } }
        leaf id { type uint8 { range "1..9"; } mandatory true; }
    }
    container box { leaf id { type uint8; } }
}`

// TestValidateTreeAllModulesWalksATopLevelList proves a section that is a list
// is checked entry by entry.
//
// VALIDATES: the list key, a leaf of an entry, a mandatory leaf missing from
// an entry and the entry count are each checked, and Sections names the list.
// PREVENTS: the entry map read as the fields of one container, which matches
// no schema child and reports every entry as valid.
func TestValidateTreeAllModulesWalksATopLevelList(t *testing.T) {
	resolved, err := resolveModuleTexts(t, listSectionModule)
	require.NoError(t, err)
	v := NewValidator(resolved)
	assert.Equal(t, []string{"box", "zone"}, v.Sections())

	valid := map[string]any{"id": "1"}
	cases := []struct {
		name    string
		entries map[string]any
		path    string
		kind    ErrorType
	}{
		{"key", map[string]any{"toolong": valid}, "zone[toolong]", ErrTypeLength},
		{"leaf", map[string]any{"a": map[string]any{"id": "10"}}, "zone[a]/id", ErrTypeRange},
		{"mandatory", map[string]any{"a": map[string]any{}}, "zone[a]/id", ErrTypeMissing},
		{"count", map[string]any{"a": valid, "b": valid, "c": valid}, "zone", ErrTypeCardinality},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			errs := v.ValidateTreeAllModules("zone", tc.entries)
			require.Len(t, errs, 1)
			assert.Equal(t, tc.path, errs[0].Path)
			assert.Equal(t, tc.kind, errs[0].Type)
		})
	}

	assert.Empty(t, v.ValidateTreeAllModules("zone", map[string]any{"a": valid, "b": valid}))
}
