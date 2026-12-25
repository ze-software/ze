// Design: docs/architecture/config/yang-config-design.md -- single suggestion with comment shown before applied
// Related: model_keys.go -- handleTab, handleEnter, isCommentedSuggestion

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
)

const singleSuggestionProbeModule = `module ze-test-single-suggestion-conf {
    namespace "urn:ze:test:single-suggestion:conf";
    prefix tss;
    import ze-types { prefix zt; }
    import ze-extensions { prefix ze; }

    revision 2026-01-01 { description "Probe module for single commented suggestion Tab handling."; }

    container probe-single {
        leaf server {
            type string;
            ze:validate "probe-single-commented";
        }
        leaf plain {
            type string;
            ze:validate "probe-single-plain";
        }
        list resolver {
            key "address";
            leaf address {
                type zt:ip-address;
                ze:validate "probe-key-commented";
            }
        }
    }
}`

func singleSuggestionModel(t *testing.T) *Model {
	t.Helper()

	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleSources(yang.RegisteredCompiledModules()...))
	require.NoError(t, loader.AddModuleFromText("ze-test-single-suggestion-conf", singleSuggestionProbeModule))
	resolved, err := loader.Resolve()
	require.NoError(t, err)

	reg := yang.NewValidatorRegistry()
	config.RegisterValidators(reg)
	reg.Register("probe-single-commented", yang.CustomValidator{
		CompleteFn: func() []string { return []string{"pool.example.net"} },
		DescribeFn: func(value string) string {
			if value == "pool.example.net" {
				return "Example pool. Run by volunteers"
			}
			return ""
		},
	})
	reg.Register("probe-single-plain", yang.CustomValidator{
		CompleteFn: func() []string { return []string{"bare-token"} },
	})
	reg.Register("probe-key-commented", yang.CustomValidator{
		CompleteFn: func() []string { return []string{"8.8.8.8", "1.1.1.1"} },
		DescribeFn: func(value string) string {
			switch value {
			case "8.8.8.8":
				return "Google. No filtering"
			case "1.1.1.1":
				return "Cloudflare. No filtering"
			default:
				return ""
			}
		},
	})

	m := newTestModel(t)
	m.completer = &Completer{schema: resolved, registry: reg}
	m.SetMode(ModeConfig)
	return m
}

func pressEnter(t *testing.T, m *Model) Model {
	t.Helper()
	next, _ := m.handleEnter()
	updated, ok := next.(Model)
	require.True(t, ok, "handleEnter must return a Model")
	return updated
}

// VALIDATES: spec-no-built-in-servers AC-18 -- in the terminal editor, when a
// single suggestion with a comment remains, the first Tab shows it with its
// comment and the second Tab or Enter writes it; command words and comment-less
// values still complete at once on the first Tab.
// PREVENTS: Tab silently applying a single server suggestion before the
// operator sees who runs it.
func TestSingleSuggestionShownBeforeApplied(t *testing.T) {
	t.Run("single commented leaf suggestion: Tab shows, second Tab applies", func(t *testing.T) {
		m := singleSuggestionModel(t)
		m.textInput.SetValue("set probe-single server ")
		m.updateCompletions()
		require.Len(t, m.Completions(), 1)
		assert.True(t, m.Completions()[0].Suggested)

		first := pressTab(t, m)
		assert.True(t, first.showDropdown, "first Tab must show the single commented suggestion")
		assert.Equal(t, 0, first.selected)
		assert.Equal(t, "set probe-single server ", first.InputValue(), "first Tab must not apply yet")
		hint, _ := first.warningText()
		assert.Contains(t, hint, "Example pool. Run by volunteers")

		second := pressTab(t, &first)
		assert.False(t, second.showDropdown)
		assert.Equal(t, "set probe-single server pool.example.net ", second.InputValue())
	})

	t.Run("single commented leaf suggestion: Tab shows, Enter applies", func(t *testing.T) {
		m := singleSuggestionModel(t)
		m.textInput.SetValue("set probe-single server ")
		m.updateCompletions()

		first := pressTab(t, m)
		assert.True(t, first.showDropdown)
		assert.Equal(t, "set probe-single server ", first.InputValue())

		afterEnter := pressEnter(t, &first)
		assert.False(t, afterEnter.showDropdown)
		assert.Equal(t, "set probe-single server pool.example.net ", afterEnter.InputValue())
	})

	t.Run("single commented list-key suggestion with ghost text: Tab shows before applying", func(t *testing.T) {
		m := singleSuggestionModel(t)
		m.textInput.SetValue("set probe-single resolver 8.8.8")
		m.updateCompletions()
		require.Len(t, m.Completions(), 1)
		assert.True(t, m.Completions()[0].Suggested)
		assert.Equal(t, ".8", m.GhostText())

		first := pressTab(t, m)
		assert.True(t, first.showDropdown, "first Tab must open dropdown instead of auto-applying ghost text")
		assert.Equal(t, "set probe-single resolver 8.8.8", first.InputValue())
		hint, _ := first.warningText()
		assert.Contains(t, hint, "Google. No filtering")

		second := pressTab(t, &first)
		assert.False(t, second.showDropdown)
		assert.Equal(t, "set probe-single resolver 8.8.8.8 ", second.InputValue())
	})

	t.Run("single suggestion with no comment still completes at once", func(t *testing.T) {
		m := singleSuggestionModel(t)
		m.textInput.SetValue("set probe-single plain ")
		m.updateCompletions()
		require.Len(t, m.Completions(), 1)
		assert.False(t, m.Completions()[0].Suggested)

		first := pressTab(t, m)
		assert.False(t, first.showDropdown)
		assert.Equal(t, "set probe-single plain bare-token ", first.InputValue())
	})

	t.Run("single keyword still completes at once", func(t *testing.T) {
		m := singleSuggestionModel(t)
		m.textInput.SetValue("set probe-single serv")
		m.updateCompletions()
		require.Len(t, m.Completions(), 1)
		assert.False(t, m.Completions()[0].Suggested)

		first := pressTab(t, m)
		assert.False(t, first.showDropdown)
		assert.Equal(t, "set probe-single server ", first.InputValue())
	})
}
