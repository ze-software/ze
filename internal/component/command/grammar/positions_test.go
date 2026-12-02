package grammar

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
)

func positionTree(subject *command.Node) *command.Node {
	return &command.Node{Children: map[string]*command.Node{
		"show": {Children: map[string]*command.Node{"sample": subject}},
	}}
}

func TestPositionConflictsOptionalValueBesideChild(t *testing.T) {
	value, err := command.NewStringArg("prefix", nil, []*regexp.Regexp{regexp.MustCompile(`^[0-9]+$`)}, command.ArgOptions{})
	require.NoError(t, err)
	root := positionTree(&command.Node{
		WireMethod: "example:show", ArgDefs: []command.ArgDef{value},
		Children: map[string]*command.Node{"lookup": {WireMethod: "example:lookup"}},
	})
	require.Equal(t, []PositionConflict{{
		Prefix: "show sample", Value: "prefix", ValueCommand: "show sample",
		Keyword: "lookup", KeywordCommand: "show sample lookup",
	}}, PositionConflicts(root))
}

func TestPositionConflictsInheritedSlotAndLiteral(t *testing.T) {
	selector, err := command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true, Anchor: "sample"})
	require.NoError(t, err)
	children := map[string]*command.Node{
		"detail":  {WireMethod: "example:detail", ArgDefs: []command.ArgDef{selector}},
		"history": {WireMethod: "example:history", ArgDefs: []command.ArgDef{selector}},
	}
	base := positionTree(&command.Node{Children: children})
	require.Empty(t, PositionConflicts(base))

	children["list"] = &command.Node{
		WireMethod: "example:list", Inherit: command.ArgInheritNone,
	}
	conflicts := PositionConflicts(base)
	require.Len(t, conflicts, 2)
	for _, conflict := range conflicts {
		require.Equal(t, "show sample", conflict.Prefix)
		require.Equal(t, "list", conflict.Keyword)
		require.Equal(t, "selector", conflict.Value)
	}
}

func TestPositionConflictsClosedValuesShareKeywordSlot(t *testing.T) {
	enum, err := command.NewEnumArg("state", []string{"up", "down"}, command.ArgOptions{Mandatory: true})
	require.NoError(t, err)
	root := positionTree(&command.Node{
		WireMethod: "example:state", ArgDefs: []command.ArgDef{enum},
		Children: map[string]*command.Node{"detail": {WireMethod: "example:detail"}},
	})
	require.Empty(t, PositionConflicts(root))
}

func TestPositionConflictsReportsRequiredModifierBranch(t *testing.T) {
	argument, err := command.NewStringArg("name", nil, nil, command.ArgOptions{Mandatory: true})
	require.NoError(t, err)
	root := positionTree(&command.Node{
		WireMethod: "example:show",
		Children: map[string]*command.Node{
			"inspect": {Name: "inspect", Modifier: command.ModifierRequired, ArgDefs: []command.ArgDef{argument}},
			// A real child reinserts a mandatory value at the common prefix.
			"detail": {WireMethod: "example:detail", ArgDefs: []command.ArgDef{argument.WithAnchor("sample")}},
		},
	})
	require.Equal(t, []PositionConflict{{
		Prefix: "show sample", Value: "name", ValueCommand: "show sample detail",
		Keyword: "inspect", KeywordCommand: "show sample",
	}}, PositionConflicts(root))
}
