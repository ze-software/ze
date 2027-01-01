// Design: docs/architecture/config/environment.md -- auto-derived GNU CLI flags

//go:build ze_core

package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: the fix of a refused option names the verb that was typed after the
// option, and names start when no verb was typed or the word is no verb.
// PREVENTS: a refusal that tells an operator of `ze cli` to run `ze start`, and a
// fix that prints a word that can be a part of a secret value.
//
// MUTATION: pass startVerb in zeParseGlobalFlags, and the first three cases fail.
// Answer the word without the lookup in typedVerb, and the "no verb" case fails.
func TestOptionRefusalNamesTypedVerb(t *testing.T) {
	useOptionProbe(t)
	// The registry of a test binary holds no root that zeSetup adds.
	const verb = "ztest-option-verb"
	registry.MustRegisterRootHandler(verb, func(*registry.RuntimeContext, []string) int { return 0 },
		registry.Meta{ShortHelp: "root that an option is typed before", Mode: "offline"})

	const plain, vault = "--option-probe-plain", "--option-probe-vault"
	lastFix := func(t *testing.T, out string) string {
		t.Helper()
		fix, found := opererr.LastFix(strings.TrimSpace(out))
		require.True(t, found, "stderr: %s", out)
		return fix
	}
	cases := []struct {
		name string
		line []string
		verb string
	}{
		{"wrong value", []string{plain + "=edge { port x; }", verb}, verb},
		{"leading dash", []string{plain, "-x", verb}, verb},
		{"another option between", []string{vault + "=x", plain, "edge { port 7; }", verb}, verb},
		{"start", []string{vault + "=x", cmdStartName}, cmdStartName},
		{"no word", []string{vault + "=x"}, cmdStartName},
		{"no verb", []string{vault + "=x", optionLeakWord}, cmdStartName},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetOptions()
			var code int
			out := captureStderr(t, func() { _, code = zeParseGlobalFlags(tc.line) })
			assert.Equal(t, 1, code)
			assert.True(t, strings.HasSuffix(lastFix(t, out), " "+tc.verb), "stderr: %s", out)
			assert.NotContains(t, out, optionLeakWord)
		})
	}

	t.Run("after start", func(t *testing.T) {
		resetOptions()
		var code int
		out := captureStderr(t, func() { code = startOption(vault+"=x", verb) })
		assert.Equal(t, 1, code)
		assert.True(t, strings.HasSuffix(lastFix(t, out), " "+cmdStartName), "stderr: %s", out)
	})
}
