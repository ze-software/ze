// Design: docs/architecture/cli/command-completion.md -- offline YANG tool flags.
// Related: main.go -- parseTreeOptions and parseCompletionOptions own the filters.
// Related: yang_data.go -- the local-data handlers read the same flags.

package cli

import "github.com/ze-software/ze/internal/component/command/registry"

// The flags each YANG tool reads, declared once and keyed by both paths an
// operator types them after: the root spelling (`ze yang tree`) and the
// local-data path the local routes judge (`ze show yang tree`), so completion
// offers them on both and a flag neither declares is refused by name
// (command.RefuseUndeclaredFlags).
var (
	treeFlags = []registry.FlagSpec{
		{Name: flagCommands, Description: "show command nodes only", ValueHint: registry.FlagValueNone},
		{Name: flagConfig, Description: "show config nodes only", ValueHint: registry.FlagValueNone},
	}
	completionFlags = []registry.FlagSpec{
		{Name: "--" + leafCompletionDepth, Description: "minimum disambiguation depth to report (1-10)", ValueHint: registry.FlagValueText},
	}
	docFlags = []registry.FlagSpec{
		{Name: "--" + leafDocList, Description: "list all commands", ValueHint: registry.FlagValueNone},
	}
)

func init() {
	for _, tool := range []struct {
		name  string
		flags []registry.FlagSpec
	}{
		{subTree, treeFlags},
		{subCompletion, completionFlags},
		{subDoc, docFlags},
	} {
		registry.RegisterCommandFlags("yang "+tool.name, tool.flags)
		registry.RegisterCommandFlags("show yang "+tool.name, tool.flags)
	}
}
