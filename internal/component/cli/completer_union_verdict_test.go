// Design: docs/architecture/config/yang-config-design.md -- parse-time validation.
// Related: completer.go -- ValidateValueAtPath
// Related: config/leaf_value.go -- validateUnionValue

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// TestUnionVerdictOnMergedDeclaration compares the editor, parser and YANG
// value validator for a union leaf attached across two modules. Each case
// exercises an enum or one side of the numeric member's range.
func TestUnionVerdictOnMergedDeclaration(t *testing.T) {
	const owner = `module ze-union-first-conf {
  namespace "urn:ze-union-first-conf";
  prefix first;
  container union-probe { description "Owning declaration of the container."; }
}`
	const augment = `module ze-union-second-conf {
  namespace "urn:ze-union-second-conf";
  prefix second;
  import ze-union-first-conf { prefix first; }
  augment "/first:union-probe" {
    leaf port {
      description "Augmented declaration of the port.";
      type union {
        type enumeration { enum auto; }
        type uint16 { range "10..20"; }
      }
    }
  }
}`
	t.Cleanup(yangtest.UseModules(t,
		yangtest.Source{File: "ze-union-first-conf.yang", Text: owner},
		yangtest.Source{File: "ze-union-second-conf.yang", Text: augment},
	))
	c := newTestCompleter(t)
	path := []string{"union-probe", "port"}
	entry := c.getEntry(path)
	require.NotNil(t, entry)
	assert.Equal(t, "ze-union-second-conf", entry.Module)
	assert.Equal(t, "Augmented declaration of the port.", entry.Description)
	root := c.getEntry([]string{"union-probe"})
	require.NotNil(t, root)
	assert.Equal(t, "ze-union-first-conf", root.Module)
	assert.Equal(t, "Owning declaration of the container.", root.Description)
	schema, err := c.valueSchema()
	require.NoError(t, err)
	validator := configyang.NewValidator(c.schema)
	for _, tc := range []struct {
		value string
		valid bool
	}{
		{value: "auto", valid: true},
		{value: "10", valid: true},
		{value: "20", valid: true},
		{value: "9"},
		{value: "21"},
		{value: "autoo"},
		{value: "bogus"},
	} {
		t.Run(tc.value, func(t *testing.T) {
			editorErr := c.ValidateValueAtPath(path, tc.value)
			yangErr := validator.ValidateValue("union-probe/port", configyang.NodeCursor(entry), entry.Type, tc.value)
			_, parserErr := config.NewParser(schema).Parse("union-probe { port " + tc.value + "; }")
			assert.Equal(t, tc.valid, editorErr == nil, "editor: %v", editorErr)
			assert.Equal(t, tc.valid, yangErr == nil, "YANG: %v", yangErr)
			assert.Equal(t, tc.valid, parserErr == nil, "parser: %v", parserErr)
			if !tc.valid {
				assert.Contains(t, editorErr.Error(), "auto")
				assert.Contains(t, editorErr.Error(), "uint16")
			}
		})
	}
}
