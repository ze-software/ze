// Design: docs/architecture/config/yang-config-design.md -- generated schema registration and linking.

package all

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
)

// VALIDATES: The process schema exposes every generated module registered by
// the actual daemon composition, with its main and included source records.
// PREVENTS: A selected schema or the source shown by its consumers disappearing
// during linking.
func TestLinkedSchemaHoldsEveryLinkedModule(t *testing.T) {
	linked, err := configyang.DefaultLoader()
	require.NoError(t, err)

	registered := configyang.RegisteredCompiledModules()
	want := make([]string, 0, len(registered))
	for _, declaration := range registered {
		want = append(want, declaration.Name)
		module, found := linked.Module(declaration.Name)
		require.True(t, found, "missing registered module %s", declaration.Name)
		require.Equal(t, declaration.Namespace, module.Namespace, declaration.Name)
		require.True(t, slices.Equal(declaration.Sources, module.Sources),
			"linked source table differs for %s", declaration.Name)

		require.NotEmpty(t, declaration.Sources, declaration.Name)
		main := declaration.Sources[0]
		require.Equal(t, declaration.Name, main.Name)
		require.NotEmpty(t, main.Text, declaration.Name)
		source, found := linked.ModuleSource(declaration.Name)
		require.True(t, found, "no main source for %s", declaration.Name)
		require.True(t, main == source, "linked main source differs for %s", declaration.Name)
	}
	require.Contains(t, want, "ze-types")
	require.Contains(t, want, "ze-extensions")
	require.Contains(t, want, "ze-system-conf")
	slices.Sort(want)

	// The participant module is synthesized by the linker from registered
	// targets and has no generated registration of its own.
	got := slices.DeleteFunc(linked.ModuleNames(), func(name string) bool { return name == "ze-bus-participants" })
	require.Equal(t, want, got)
}
