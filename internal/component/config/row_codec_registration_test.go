// Design: docs/architecture/config/syntax.md -- compact rows with named children.
package config_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	// TestPruneInactiveListEntry reads real update rows. Register the owner in
	// the external test package to avoid an import cycle through config.Tree.
	_ "github.com/ze-software/ze/internal/component/bgp/nlriconfig"
	"github.com/ze-software/ze/internal/component/config"
)

// VALIDATES: Every list in the compiled YANG schema that declares ze:row-codec
// resolves to a registered codec in config.HasRowCodec.
// PREVENTS: Shipping a YANG ze:row-codec declaration whose owner forgot to
// call config.RegisterRowCodec at startup.
func TestCompiledRowCodecsAreRegistered(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	audited := 0
	var walk func(parent config.ChildProvider, path string)
	walk = func(parent config.ChildProvider, path string) {
		for _, name := range parent.Children() {
			childPath := config.AppendPath(path, name)
			child := parent.Get(name)
			if list, ok := child.(*config.ListNode); ok && list.RowCodec != "" {
				audited++
				require.True(t, config.HasRowCodec(list.RowCodec),
					"schema list %s declares ze:row-codec %q which is not registered", childPath, list.RowCodec)
			}
			if cp, ok := child.(config.ChildProvider); ok {
				walk(cp, childPath)
			}
		}
	}
	walk(schema, "")
	require.Positive(t, audited, "expected at least one compiled list declaring ze:row-codec")
}
