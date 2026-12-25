// Design: docs/architecture/config/yang-config-design.md -- list key completion offers registered suggestions
// Related: completer.go -- listKeyCompletions, suggestionKeyVocabulary

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
)

const listKeySuggestionProbeModule = `module ze-test-list-key-suggestions-conf {
    namespace "urn:ze:test:list-key-suggestions:conf";
    prefix tlks;
    import ze-types { prefix zt; }
    import ze-extensions { prefix ze; }

    revision 2026-01-01 { description "Probe module for list-key suggestion completion."; }

    container probe-dns {
        list resolver {
            key "address";
            ordered-by user;
            leaf address {
                type zt:ip-address;
                ze:validate "probe-known-dns";
            }
            leaf label {
                type string;
            }
        }
    }
}`

func listKeySuggestionCompleter(t *testing.T) (*Completer, *config.Schema) {
	t.Helper()

	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleSources(yang.RegisteredCompiledModules()...))
	require.NoError(t, loader.AddModuleFromText("ze-test-list-key-suggestions-conf", listKeySuggestionProbeModule))
	resolved, err := loader.Resolve()
	require.NoError(t, err)

	reg := yang.NewValidatorRegistry()
	config.RegisterValidators(reg)
	reg.Register("probe-known-dns", yang.CustomValidator{
		CompleteFn: func() []string {
			return []string{"8.8.8.8", "1.1.1.1", "9.9.9.9"}
		},
		DescribeFn: func(value string) string {
			switch value {
			case "8.8.8.8":
				return "Google. No filtering"
			case "1.1.1.1":
				return "Cloudflare. No filtering"
			case "9.9.9.9":
				return "Quad9. Blocks malware"
			default:
				return ""
			}
		},
	})

	schema, err := config.SchemaOf(resolved)
	require.NoError(t, err)
	return &Completer{schema: resolved, registry: reg}, schema
}

// VALIDATES: spec-no-built-in-servers AC-17, AC-19 -- list key completion offers
// registered key suggestions with comments after `*` and existing config entries,
// omits keys already written, and still accepts unlisted valid keys.
// PREVENTS: list-keyed server settings hiding known servers or rejecting custom ones.
func TestListKeyOffersSuggestions(t *testing.T) {
	c, schema := listKeySuggestionCompleter(t)

	// 1. Empty config: `*`, then suggestions in declaration order with comments.
	emptyComps := c.Complete(nil, "set probe-dns resolver ", nil)
	require.Len(t, emptyComps, 4)
	assert.Equal(t, "*", emptyComps[0].Text)
	assert.False(t, emptyComps[0].Suggested)
	assert.Equal(t, []string{"*", "8.8.8.8", "1.1.1.1", "9.9.9.9"}, completionTexts(emptyComps))
	assert.Equal(t, "Google. No filtering", emptyComps[1].ShortHelp)
	assert.True(t, emptyComps[1].Suggested)
	assert.Equal(t, completionListKey, emptyComps[1].Type)
	assert.Equal(t, "Cloudflare. No filtering", emptyComps[2].ShortHelp)
	assert.True(t, emptyComps[2].Suggested)
	assert.Equal(t, "Quad9. Blocks malware", emptyComps[3].ShortHelp)
	assert.True(t, emptyComps[3].Suggested)

	// 2. Existing custom entry + one written suggestion: `*`, existing entries
	// first, then remaining suggestions omitting the already-written key.
	tree, err := config.NewParser(schema).Parse(`
probe-dns {
    resolver 192.0.2.53 { label local; }
    resolver 8.8.8.8 { label primary; }
}
`)
	require.NoError(t, err)
	withExisting := c.Complete(tree, "set probe-dns resolver ", nil)
	assert.Equal(t, []string{"*", "192.0.2.53", "8.8.8.8", "1.1.1.1", "9.9.9.9"}, completionTexts(withExisting))
	assert.False(t, withExisting[1].Suggested, "existing custom entry must not be flagged as a suggestion")
	assert.False(t, withExisting[2].Suggested, "already-written entry must be offered as existing, not duplicated as a suggestion")
	assert.Equal(t, "Cloudflare. No filtering", withExisting[3].ShortHelp)
	assert.True(t, withExisting[3].Suggested)
	assert.Equal(t, "Quad9. Blocks malware", withExisting[4].ShortHelp)
	assert.True(t, withExisting[4].Suggested)

	// 3. Single existing entry still lists remaining suggestions (no nil auto-select).
	oneEntryTree, err := config.NewParser(schema).Parse(`
probe-dns {
    resolver 8.8.8.8 { label primary; }
}
`)
	require.NoError(t, err)
	withOne := c.Complete(oneEntryTree, "set probe-dns resolver ", nil)
	assert.Equal(t, []string{"*", "8.8.8.8", "1.1.1.1", "9.9.9.9"}, completionTexts(withOne))

	// 4. Prefix narrows to a single suggestion carrying its comment and Suggested flag.
	narrowed := c.Complete(nil, "set probe-dns resolver 1.1.", nil)
	require.Len(t, narrowed, 1)
	assert.Equal(t, "1.1.1.1", narrowed[0].Text)
	assert.Equal(t, "Cloudflare. No filtering", narrowed[0].ShortHelp)
	assert.True(t, narrowed[0].Suggested)

	// 5. Unlisted valid IP is accepted; invalid key still warns.
	unlisted := c.Complete(nil, "set probe-dns resolver 198.51.100.53", nil)
	require.Len(t, unlisted, 1)
	assert.Equal(t, "198.51.100.53", unlisted[0].Text)
	assert.Equal(t, completionListKey, unlisted[0].Type)
	assert.False(t, unlisted[0].Suggested)

	invalid := c.Complete(nil, "set probe-dns resolver not-an-ip", nil)
	require.Len(t, invalid, 1)
	assert.Equal(t, "warning", invalid[0].Type)
}
