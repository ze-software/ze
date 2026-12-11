// Design: docs/architecture/api/commands.md -- the name, path and partial leaves of the command help and complete commands take the rest of the line.
// Related: help.go -- handleBgpCommandHelp and handleBgpCommandComplete serve show command help and complete.

package cmd

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/config/yang" // Registers the model's argument definitions every route judges against.
	"github.com/ze-software/ze/internal/component/plugin"
	_ "github.com/ze-software/ze/internal/core/ipc/yang" // Registers ze-system-cmd and ze-plugin-cmd.
	"github.com/ze-software/ze/internal/core/opererr"
	_ "github.com/ze-software/ze/internal/plugins/meta/yang" // Registers ze-command-meta-cmd.
)

// TestCommandHelpAndCompleteTakeTheRestOfTheLine pins what the model binds for
// the six command help and complete commands.
//
// VALIDATES: the name, path and partial leaves carry ze:rest-of-line, so every
// word after the command is the value, typed bare, after its keyword, or as
// one quoted word, and a word naming a leaf stays a word of the value. The
// tokens stay the words as typed, which the shared handlers read.
// PREVENTS: a multi-word command name or partial line left as words past the
// declared grammar, which the dispatcher's leftover-word refusal refuses, or
// a word of it read as a keyword of the command.
// MUTATION: removing ze:rest-of-line from any of the six leaves, or the path
// and partial leaves of show command help and complete, turns its case red.
func TestCommandHelpAndCompleteTakeTheRestOfTheLine(t *testing.T) {
	cases := []struct {
		name   string
		path   string
		tokens []string
		leaf   string
		want   string
	}{
		{"show help bare", cmdShowCommandHelp, []string{"show", "bgp", "rib"}, "path", "show bgp rib"},
		{"show help keyword", cmdShowCommandHelp, []string{"path", "show", "bgp", "rib"}, "path", "show bgp rib"},
		{"show help quoted", cmdShowCommandHelp, []string{"show bgp rib"}, "path", "show bgp rib"},
		{"show complete keyword", cmdShowCommandComplete, []string{"partial", "show", "fixture"}, "partial", "show fixture"},
		{"show complete args form", cmdShowCommandComplete, []string{"args", "show", "bgp", "partial"}, "partial", "args show bgp partial"},
		{"system help keyword", "system command help", []string{"name", "system", "command", "help"}, "name", "system command help"},
		{"system help word naming the leaf", "system command help", []string{"show", "bgp", "name"}, "name", "show bgp name"},
		{"system complete args form", "system command complete", []string{"args", "request", "peer", "partial"}, "partial", "args request peer partial"},
		{"plugin help bare", "plugin command help", []string{"bgp", "rib", "name"}, "name", "bgp rib name"},
		{"plugin complete keyword", "plugin command complete", []string{"partial", "bgp", "ri"}, "partial", "bgp ri"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			validated, err := command.ValidateModelArgs(tc.path, tc.tokens, nil)
			require.NoError(t, err, "%s %q", tc.path, tc.tokens)
			value, typed := validated.Keyed(tc.leaf)
			require.True(t, typed, "%s bound no %s", tc.path, tc.leaf)
			assert.Equal(t, tc.want, value)
			assert.Equal(t, tc.tokens, validated.Tokens(), "the words as typed reach the handler")
		})
	}
}

// TestShowCommandHelpLooksUpTheWholePath proves the handler of show command
// help looks up every word of an unquoted path, not its first word.
//
// VALIDATES: a path of several words, judged by the model as a route does,
// reaches the lookup whole: with no dispatcher, the refusal names the whole
// path.
// PREVENTS: the help of the first word answered for a longer path.
func TestShowCommandHelpLooksUpTheWholePath(t *testing.T) {
	validated, err := command.ValidateModelArgs(cmdShowCommandHelp, []string{"show", "nothing", "here"}, nil)
	require.NoError(t, err)

	resp, err := handleBgpCommandHelp(nil, validated)
	require.Error(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal is an operator error, got %T: %v", err, err)
	assert.Equal(t, "unknown command: show nothing here", refusal.Problem())
}
