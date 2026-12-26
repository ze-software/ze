// Design: docs/architecture/config/yang-config-design.md -- ze:keyword-only on the artifact commands

package yang_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"

	_ "github.com/ze-software/ze/internal/plugins/config-cli/yang" // The model that declares the artifact commands.
)

// artifactNode is one artifact command of the model.
type artifactNode struct {
	path []string
	node *command.Node
}

// artifactNodes answers every command at or below node, the node at path,
// whose wire method is an artifact operation. The model's depth bounds the
// recursion.
func artifactNodes(path []string, node *command.Node) []artifactNode {
	var found []artifactNode
	if strings.HasPrefix(node.WireMethod, "ze-config:artifact-") {
		found = append(found, artifactNode{path, node})
	}
	for name, child := range node.Children {
		found = append(found, artifactNodes(append(slices.Clone(path), name), child)...)
	}
	return found
}

// TestArtifactUsageNamesEachKeyword reads the usage of every artifact command,
// types it with a value for each `<x>`, and dispatches the line.
//
// VALIDATES: each value of the usage follows its own keyword, and the printed
// form gives every leaf its value.
// PREVENTS: usage such as `set <name> <text>`, whose bare words the artifact
// commands refuse.
func TestArtifactUsageNamesEachKeyword(t *testing.T) {
	identity := strings.Repeat("ab", 32)
	values := map[string]string{
		"artifact": identity, "transfer": identity, "text": identity, "base": identity, "review": identity,
		"name": "edge1.conf", "offset": "0", "revision": "1", "key": "meta/sample", "content": "AAAA",
	}
	loader, err := configyang.DefaultLoader()
	require.NoError(t, err, "load the embedded YANG modules")
	argDefs := configyang.PathToArgDefs(loader)
	commands := artifactNodes(nil, configyang.BuildCommandTree(loader))
	require.NotEmpty(t, commands, "the model declares no artifact command")

	for _, artifact := range commands {
		path := strings.Join(artifact.path, " ")
		t.Run(path, func(t *testing.T) {
			var line []string
			typed := map[string]string{}
			for _, token := range command.Usage(artifact.path, artifact.node) {
				if token.Kind == command.UsageKeyword {
					line = append(line, token.Text)
				}
				if token.Kind != command.UsageValue {
					continue // The command runs without every other kind.
				}
				require.NotEmpty(t, line)
				assert.Equal(t, token.Text, line[len(line)-1], "usage prints <%s> after another word", token.Text)
				value, known := values[token.Text]
				require.True(t, known, "add a sample value for the leaf %s", token.Text)
				typed[token.Text] = value
				line = append(line, value)
			}

			var bound command.ValidatedArgs
			d := plugindispatch.NewDispatcher()
			require.NoError(t, d.RegisterWithOptions(path, func(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
				bound = validated
				return &plugin.Response{Status: plugin.StatusDone}, nil
			}, "under test", plugindispatch.RegisterOptions{ArgDefs: argDefs[path]}))
			resp, err := d.Dispatch(&plugindispatch.CommandContext{}, strings.Join(line, " "))
			require.NoError(t, err, "the printed form is refused: %q", line)
			require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
			assert.Empty(t, bound.PositionalTokens(), "the artifact handlers refuse a word no keyword introduced")
			for leaf, value := range typed {
				got, keyed := bound.Keyed(leaf)
				assert.True(t, keyed, "%s reached the handler with no keyword", leaf)
				assert.Equal(t, value, got, leaf)
			}
		})
	}
}
