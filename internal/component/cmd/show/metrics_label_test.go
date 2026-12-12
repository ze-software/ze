// Design: docs/architecture/api/commands.md -- per-command declarations judged by the dispatcher
// Related: register_limit_kinds.go -- the default selector declared on show metrics alone

package show

import (
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/cmd/show/yang"
	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/config/yang"
)

// VALIDATES: the default selector of `show metrics` is declared on the command
// path alone, and `show metrics label`, the ze:modifier "repeat" group of
// `show metrics`, holds none, so the group keyword is never read as a command
// of its own; a line typing the group twice still resolves to `show metrics`,
// keeps the group words in its command part, and hands `| limit name` to the
// command as its declared operation.
// PREVENTS: a per-command declaration keyed on a modifier group as if the group
// were a command.
func TestShowMetricsLabelGroupIsNoCommand(t *testing.T) {
	selector, found := command.DefaultSelectorForCommand(cmdShowMetrics)
	require.True(t, found, "show metrics declares no default selector")
	require.Equal(t, "| limit name", selector.String())

	_, found = command.DefaultSelectorForCommand("show metrics label")
	require.False(t, found, "the modifier group label of show metrics holds a default selector, as if it were a command")

	line, err := command.ReadDispatchLine("show metrics label a b label c d | limit name ze_up")
	require.NoError(t, err)
	require.NoError(t, line.ResidualRefusal())
	require.Equal(t, "show metrics label a b label c d", line.Command())
	require.Equal(t,
		[]command.PipeOperation{{Name: pipeOpLimit, Args: []string{limitKeyName, "ze_up"}}},
		line.DeclaredOperations())
}
