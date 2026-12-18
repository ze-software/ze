// Design: docs/architecture/api/commands.md -- config archive command argument
package yang_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	_ "github.com/ze-software/ze/internal/plugins/config-archive-cmd/yang"
)

// TestArchiveCommandDeclaresItsName judges what an operator types after
// request config archive against the shipped model, as the dispatcher does
// before it calls the handler.
//
// VALIDATES: the archive block name is accepted bare and after its keyword, the
// leaf the handler reads carries it, and a call without it is refused.
// PREVENTS: `request config archive <name>` refused as a word the command does
// not take, because the model declares no argument while the handler needs one.
func TestArchiveCommandDeclaresItsName(t *testing.T) {
	loader, err := configyang.DefaultLoader()
	require.NoError(t, err, "load the embedded YANG modules")
	defs := configyang.PathToArgDefs(loader)["request config archive"]
	require.Len(t, defs, 1, "the model declares the archive block name and nothing else")

	for _, tokens := range [][]string{{"offsite"}, {"name", "offsite"}} {
		validated, err := command.ValidateArgs(tokens, defs, nil)
		require.NoError(t, err, "%v", tokens)
		name, found := validated.Value("name")
		require.True(t, found, "%v", tokens)
		assert.Equal(t, "offsite", name, "%v", tokens)
	}

	_, err = command.ValidateArgs(nil, defs, nil)
	require.Error(t, err, "the handler has no default archive block")
}
