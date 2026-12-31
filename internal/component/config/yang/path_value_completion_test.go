// Design: docs/architecture/api/commands.md -- completion walk over the real YANG tree agrees with MatchInvocationPath.
// Related: invocation_match.go, completer.go.

package yang_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	_ "github.com/ze-software/ze/internal/component/plugin/all"
)

// VALIDATES: spec-fleet-9 WP12a: across every registered command in the real
// YANG schema, TreeCompleter agrees with MatchInvocationPath on intermediate
// path values, offers `revert` after `request fleet divergence name <client>`,
// and offers `run`/`operate` after `request fleet command device <name>`.
func TestCompletionThroughPathValueYANGSchema(t *testing.T) {
	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	root := yang.BuildCommandTree(loader)
	require.NotNil(t, root)
	completer := command.NewTreeCompleter(root)

	// 1. Divergence command gains child completion after path value.
	divGot, err := completer.CompleteChecked("request fleet divergence name edge-01 ")
	require.NoError(t, err)
	divTexts := make([]string, len(divGot))
	for i, s := range divGot {
		divTexts[i] = s.Text
	}
	assert.Contains(t, divTexts, "revert")

	// 2. Relay device commands offer run and operate after device name.
	relayGot, err := completer.CompleteChecked("request fleet command device edge-01 ")
	require.NoError(t, err)
	relayTexts := make([]string, len(relayGot))
	for i, s := range relayGot {
		relayTexts[i] = s.Text
	}
	assert.Contains(t, relayTexts, "run")
	assert.Contains(t, relayTexts, "operate")

	// 3. Walk every registered command: any intermediate path-value line accepted
	// by MatchInvocationPath reaches the command node in CompleteChecked, and
	// every plain command retains its Explain and prefix completion.
	var walk func(parts []string, node *command.Node)
	walk = func(parts []string, node *command.Node) {
		if node == nil || node.Hidden {
			return
		}
		if node.WireMethod != "" && len(parts) >= 2 {
			path := strings.Join(parts, " ")
			if node.Description != "" {
				desc, ok := completer.Explain(path)
				assert.True(t, ok, "Explain(%q)", path)
				assert.Equal(t, node.Description, desc)
			}
			// Probe each intermediate keyword whose node does not already accept
			// an argument tail (WireMethod != ""); if MatchInvocationPath binds a
			// sample value there, CompleteChecked must pass through it to the next word.
			for idx := range len(parts) - 1 {
				if ancestor := command.FindNode(root, parts[:idx+1]); ancestor != nil && ancestor.WireMethod != "" {
					continue
				}
				if command.PathValueArg(parts[idx], parts, "sample-val-01", node.ArgDefs, nil) == nil {
					continue
				}
				probeTokens := slices.Concat(parts[:idx+1], []string{"sample-val-01"}, parts[idx+1:])
				_, _, matched := command.MatchInvocationPath(probeTokens, path, node.ArgDefs)
				if !matched {
					continue
				}
				nextWord := parts[idx+1]
				typedPrefix := strings.Join(probeTokens[:idx+2], " ") + " "
				childSugg, cErr := completer.CompleteChecked(typedPrefix)
				require.NoError(t, cErr, "CompleteChecked(%q)", typedPrefix)
				childNames := make([]string, len(childSugg))
				for i, s := range childSugg {
					childNames[i] = s.Text
				}
				assert.Contains(t, childNames, nextWord, "path value walk missed child %q after %q", nextWord, typedPrefix)
			}
		}
		for name, child := range node.Children {
			walk(append(slices.Clone(parts), name), child)
		}
	}
	walk(nil, root)
}
