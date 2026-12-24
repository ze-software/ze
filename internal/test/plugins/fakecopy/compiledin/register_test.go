// Design: docs/architecture/testing/runner-architecture.md -- a plugin that says which process answered

package compiledin

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/test/plugins/fakecopy"
)

// VALIDATES: ze loads fakecopy for its block, together with the two plugins
// that it depends on, and knows the command that the plugin declares.
// PREVENTS: a test of the start order in which fakecopy waits for nobody.
// MUTATION: remove Dependencies from the registration, and the resolved set is
// fakecopy alone.
func TestRegistrationLoadsItsDependencies(t *testing.T) {
	reg := registry.LookupWithoutYANG(fakecopy.Name)
	require.NotNil(t, reg)
	require.Equal(t, []string{"fakecopy"}, reg.ConfigRoots)
	require.Equal(t, fakecopy.Commands(fakecopy.Name), reg.Commands)

	for _, name := range []string{"fakecopy", "fakecopy-provider", "fakecopy-shared"} {
		require.NotNil(t, registry.LookupWithoutYANG(name), name)
	}
	require.ElementsMatch(t, []string{"fakecopy-provider", "fakecopy-shared"}, reg.Dependencies)
}
