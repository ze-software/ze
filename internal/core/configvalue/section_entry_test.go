package configvalue

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// VALIDATES: Section unwraps the block of one network instance for the root the
// plugin declared, and answers nil for an emptied block and for a list that
// holds several entries.
// PREVENTS: a plugin looking up a literal "*" key, finding nothing, and keeping
// every default without a message.
// MUTATION: remove the "*" branch in Section and the first case turns red.
func TestSectionCrossesOneListEntry(t *testing.T) {
	const root = "network/instance/*/static"
	wrap := func(instances map[string]any) map[string]any {
		return map[string]any{"network": map[string]any{"instance": instances}}
	}
	red := map[string]any{"static": map[string]any{"route": "a"}}
	require.Equal(t, map[string]any{"route": "a"}, Section(root, wrap(map[string]any{"red": red})))
	require.Nil(t, Section(root, map[string]any{}))
	require.Nil(t, Section(root, wrap(map[string]any{"red": red, "blue": red})))
}
