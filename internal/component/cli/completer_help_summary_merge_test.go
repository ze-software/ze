// Design: docs/architecture/config/yang-config-design.md -- help on shared containers.
// Detail: completer.go -- entryShortHelp reads the linked node's summary.

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
)

// The augmenter sorts before the owner. Each module supplies help for its own
// nodes, and one owner deliberately leaves its container's summary empty.
const (
	summaryProbeAugment = `module ze-test-aaa-help-conf {
    namespace "urn:ze:test-aaa-help:conf";
    prefix tah;
    import ze-extensions { prefix ze; }
    import ze-test-zzz-help-conf { prefix owner; }

    augment "/owner:help-probe-written" {
        leaf attached { type string; ze:help "A leaf the plugin attaches."; }
    }
    augment "/owner:help-probe-silent" {
        leaf attached { type string; ze:help "A leaf the plugin attaches."; }
    }
}`

	summaryProbeOwner = `module ze-test-zzz-help-conf {
    namespace "urn:ze:test-zzz-help:conf";
    prefix tzh;
    import ze-extensions { prefix ze; }

    container help-probe-written {
        ze:help "What the node itself is.";
        leaf owned { type string; ze:help "A leaf the owning module declares."; }
    }
    container help-probe-silent {
        leaf owned { type string; ze:help "A leaf the owning module declares."; }
    }
}`
)

func summaryProbeCompleter(t *testing.T) *Completer {
	t.Helper()
	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleSources(yang.RegisteredCompiledModules()...))
	require.NoError(t, loader.AddModuleFromText("ze-test-aaa-help-conf.yang", summaryProbeAugment))
	require.NoError(t, loader.AddModuleFromText("ze-test-zzz-help-conf.yang", summaryProbeOwner))
	resolved, err := loader.Resolve()
	require.NoError(t, err)
	require.NoError(t, config.CheckYANGSchema(resolved))
	return &Completer{schema: resolved}
}

// summaryOf returns the one-line help on the row the operator would select.
func summaryOf(t *testing.T, c *Completer, input, node string) string {
	t.Helper()
	for _, row := range c.Complete(nil, input, nil) {
		if row.Text == node {
			return row.ShortHelp
		}
	}
	t.Fatalf("no completion row for %q after %q", node, input)
	return ""
}

// VALIDATES: AC-6 of spec-config-yang-one-definer-per-node. The owner supplies
// each root's exact help and both modules' child summaries survive linking.
// PREVENTS: The augmenter replacing the owner's root summary, or a silent
// root showing help that belongs to one of its children.
func TestCompletionShowsOwnerAndAugmentSummaries(t *testing.T) {
	c := summaryProbeCompleter(t)
	for _, tc := range []struct {
		root string
		help string
	}{
		{"help-probe-written", "What the node itself is."},
		{"help-probe-silent", ""},
	} {
		t.Run(tc.root, func(t *testing.T) {
			assert.Equal(t, tc.help, summaryOf(t, c, "set ", tc.root))
			input := "set " + tc.root + " "
			assert.Equal(t, "A leaf the owning module declares.", summaryOf(t, c, input, "owned"))
			assert.Equal(t, "A leaf the plugin attaches.", summaryOf(t, c, input, "attached"))
		})
	}
}
