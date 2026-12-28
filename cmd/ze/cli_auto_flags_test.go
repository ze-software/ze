// Design: docs/architecture/config/environment.md -- auto-derived GNU CLI flags, secret warnings, and uniqueness

//go:build ze_core

package main

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/paths"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// optionProbeYANG holds a list marked ze:no-override, a list with a secret two
// levels down, a list with none, and a presence container that holds a secret.
const optionProbeYANG = `module ze-option-probe-conf {
  yang-version 1.1;
  namespace "urn:ze:option-probe";
  prefix probe;
  import ze-extensions { prefix ze; }
  container option-probe {
    list template {
      key "name";
      ze:no-override;
      leaf name { type string; }
      leaf source { type string; ze:config-template; }
    }
    list server {
      key "name";
      leaf name { type string; }
      leaf port { type uint16; }
      list client {
        key "name";
        leaf name { type string; }
        leaf secret { type string; ze:sensitive; }
      }
    }
    list plain {
      key "name";
      leaf name { type string; }
      leaf port { type uint16; }
    }
    container vault {
      presence "The vault is open.";
      leaf key { type string; ze:sensitive; }
    }
  }
}`

// optionLeakWord is part of every value the tests below look for on stderr.
const optionLeakWord = "hunter2"

// resetOptions forgets the options and the environment a former case left.
func resetOptions() {
	env.ClearCLI()
	env.ResetCache()
	zeFlags = zeGlobalFlags{chaosRate: -1}
}

func useOptionProbe(t *testing.T) {
	t.Helper()
	t.Cleanup(yangtest.UseModule(t, "ze-option-probe-conf.yang", optionProbeYANG))
	t.Cleanup(resetOptions)
	resetOptions()
}

// startOption gives words to cmdStart, which refuses the option in them before
// it opens a store. The caller MUST pass only options that cmdStart refuses.
func startOption(words ...string) int {
	return cmdStart(words, nil, 0, -1, "", "", "", false, false)
}

// VALIDATES: AC-26. A refused option prints its name and never its value when
// the setting can hold a secret: a value of the wrong type, one that starts with
// a dash, and a word that is no boolean, before and after "start". A setting
// with no secret keeps its value in the refusal. The process-list warning is
// given for a list that holds a secret, and the record of an option that
// replaced a variable holds no value for such a list.
// PREVENTS: a client secret on the terminal and in the journal of a hub.
//
// MUTATION: return strconv.Quote(val) for a secret in shownOptionValue, and each
// secret case prints the value. Add err.Error() to the secret problem in
// applyDerivedCLIArg, and the wrong type case does. Pass false for --mcp-secret
// in cmdStart, and its dash case does. Keep env.SetCLI for a secret in
// applyDerivedCLIArg, and the record holds the value.
func TestCLIOverrideRefusalHidesValue(t *testing.T) {
	useOptionProbe(t)
	const (
		server = "--option-probe-server"
		plain  = "--option-probe-plain"
		vault  = "--option-probe-vault"
		wrong  = "edge { port " + optionLeakWord + "; }"
		dash   = "-" + optionLeakWord
	)
	cases := []struct {
		name   string
		words  []string
		hidden bool
	}{
		{"wrong type", []string{server + "=" + wrong}, true},
		{"wrong type, separate value", []string{server, wrong}, true},
		{"leading dash", []string{server + "=" + dash}, true},
		{"leading dash, separate value", []string{server, dash}, true},
		{"no boolean", []string{vault + "=" + optionLeakWord}, true},
		{"registered secret", []string{"--mcp-secret=" + dash}, true},
		{"registered secret, separate value", []string{"--mcp-secret", dash}, true},
		{"no secret, wrong type", []string{plain + "=" + wrong}, false},
		{"no secret, leading dash", []string{plain, dash}, false},
	}
	for _, tc := range cases {
		option, _, _ := strings.Cut(tc.words[0], "=")
		check := func(t *testing.T, code int, out string) {
			t.Helper()
			assert.Equal(t, 1, code)
			assert.Contains(t, out, option)
			assert.Equal(t, !tc.hidden, strings.Contains(out, optionLeakWord), "stderr: %s", out)
		}
		t.Run("before start: "+tc.name, func(t *testing.T) {
			resetOptions()
			var code int
			out := captureStderr(t, func() { _, code = zeParseGlobalFlags(append(slices.Clone(tc.words), "start")) })
			check(t, code, out)
		})
		t.Run("after start: "+tc.name, func(t *testing.T) {
			resetOptions()
			var code int
			out := captureStderr(t, func() { code = startOption(tc.words...) })
			check(t, code, out)
		})
	}

	t.Run("warning for an applied list", func(t *testing.T) {
		for option, warned := range map[string]bool{server: true, plain: false} {
			resetOptions()
			var code int
			out := captureStderr(t, func() {
				_, code = zeParseGlobalFlags([]string{option, "edge { port 7; }", "start"})
			})
			assert.Equal(t, 0, code, option)
			assert.True(t, env.HasCLI("ze."+strings.ReplaceAll(strings.TrimPrefix(option, "--"), "probe-", "probe.")), option)
			assert.Equal(t, warned, strings.Contains(out, "exposes it to other local users"), "%s: %s", option, out)
		}
	})

	t.Run("record of an option over a variable", func(t *testing.T) {
		const value = "edge { port 7; }"
		for _, tc := range []struct{ option, key, recorded string }{
			{server, "ze.option-probe.server", ""},
			{plain, "ze.option-probe.plain", value},
		} {
			t.Setenv(tc.key, "old { port 8; }")
			resetOptions()
			var code int
			captureStderr(t, func() { _, code = zeParseGlobalFlags([]string{tc.option, value, "start"}) })
			assert.Equal(t, 0, code, tc.option)
			assert.Equal(t, []env.CrossLayerOverride{{
				Key:             tc.key,
				WinningLayer:    "cli",
				OverriddenLayer: "env",
				Value:           tc.recorded,
				Secret:          tc.recorded == "",
			}}, env.CrossLayerOverrides(), tc.option)
		}
	})

	t.Run("no warning for a container's boolean", func(t *testing.T) {
		resetOptions()
		var code int
		out := captureStderr(t, func() { _, code = zeParseGlobalFlags([]string{vault, "start"}) })
		assert.Equal(t, 0, code)
		assert.Empty(t, out)
	})
}

// VALIDATES: AC-26. An option for a list marked ze:no-override, or for one entry
// of it, is refused with exit 1, before and after "start", with "=" and with a
// separate value. The refusal names the option and where to write the entry, and
// no value. The steps that read the line before the refusal step over the option
// and its value. A misspelled option is refused with no value either.
// PREVENTS: a template text taken for the path of a configuration, or printed;
// and a crash directory made by root for a start that Ze refuses.
//
// MUTATION: answer CLIOptionUnknown for a marked list in LookupCLIConfigFlag,
// and every refused case fails. Skip no value for CLIOptionRefused in
// startConfigPath or shouldDeferCrashlogForRootStart, and the separate values
// are read. Remove the cut from unknownRootWord, and the look-alike shows it.
func TestCLIOverrideMarkedList(t *testing.T) {
	useOptionProbe(t)
	const secretText = "system { host " + optionLeakWord + "; }"

	for _, option := range []string{"--option-probe-template", "--option-probe-template-edge-source"} {
		for form, words := range map[string][]string{
			"=":        {option + "=" + secretText},
			"separate": {option, secretText},
			"dash":     {option, "-" + optionLeakWord},
		} {
			refused := func(t *testing.T, code int, out string) {
				t.Helper()
				assert.Equal(t, 1, code)
				assert.True(t, strings.HasPrefix(out, option+" cannot set the list option-probe template\n"), "stderr: %s", out)
				assert.Contains(t, out, "under option-probe")
				assert.NotContains(t, out, optionLeakWord)
				assert.Empty(t, env.CLIOverrideEntries())
			}
			t.Run(option+" "+form+" before start", func(t *testing.T) {
				resetOptions()
				var code int
				line := append(slices.Clone(words), "start")
				out := captureStderr(t, func() { _, code = zeParseGlobalFlags(line) })
				refused(t, code, out)
				assert.True(t, shouldDeferCrashlogForRootStart("ze", line, 0))
			})
			t.Run(option+" "+form+" after start", func(t *testing.T) {
				resetOptions()
				var code int
				out := captureStderr(t, func() { code = startOption(words...) })
				refused(t, code, out)
				assert.Empty(t, startConfigPath(words))
				assert.Equal(t, "router.conf", startConfigPath(append(slices.Clone(words), "router.conf")))
			})
		}
	}

	t.Run("the no form takes no value", func(t *testing.T) {
		resetOptions()
		var code int
		out := captureStderr(t, func() { _, code = zeParseGlobalFlags([]string{"--no-option-probe-template", "start"}) })
		assert.Equal(t, 1, code)
		assert.Contains(t, out, "--no-option-probe-template cannot set the list")
		assert.Equal(t, "router.conf", startConfigPath([]string{"--no-option-probe-template", "router.conf"}))
	})

	t.Run("look-alike", func(t *testing.T) {
		const typo = "--option-probe-templat"
		for _, words := range [][]string{{typo + "=" + secretText, "start"}, {typo, secretText, "start"}} {
			resetOptions()
			args, code := zeParseGlobalFlags(words)
			require.Equal(t, 0, code)
			require.Equal(t, words, args, "an unknown option ends the global options")
			out := captureStderr(t, func() { code = zeDispatch(args) })
			assert.Equal(t, 1, code)
			assert.True(t, strings.HasPrefix(out, "error: unknown command: "+typo+"\n"), "stderr: %s", out)
			assert.NotContains(t, out, optionLeakWord)
		}
	})
}

// VALIDATES: AC-2, Assumption A-5 -- every EnvEntry registered in the full
// ze_core binary derives a unique GNU --<kebab> flag (and CLIAliases) with
// zero collisions against other entries or reserved universal flags, and
// launcher-only ze.version declares NoCLIFlag: true.
// PREVENTS: Startup panics or ambiguous flag routing across linked packages.
func TestAllRegisteredEnvEntriesDeriveUniqueCLIFlags(t *testing.T) {
	reserved := map[string]bool{
		"--help":             true,
		"--version":          true,
		"--extended-version": true,
		"--plugin":           true,
		"--web-only":         true,
		"--debug":            true,
		"--file":             true,
	}

	seen := make(map[string]string)
	entries := env.AllEntries()
	require.NotEmpty(t, entries)

	foundVersion := false
	for _, e := range entries {
		if e.Key == installlayout.EnvVersion {
			foundVersion = true
			assert.True(t, e.NoCLIFlag, "launcher-only ze.version must set NoCLIFlag: true")
			continue
		}
		flags := make([]string, 0, 2+len(e.CLIAliases)*2)
		if !e.NoCLIFlag {
			if derived := env.CLIFlagName(e.Key); derived != "" {
				flags = append(flags, derived)
				if e.Type == env.TypeBool {
					flags = append(flags, "--no-"+strings.TrimPrefix(derived, "--"))
				}
			}
		}
		for _, alias := range e.CLIAliases {
			flags = append(flags, alias)
			if e.Type == env.TypeBool && !strings.HasPrefix(alias, "--no-") {
				flags = append(flags, "--no-"+strings.TrimPrefix(alias, "--"))
			}
		}
		for _, flag := range flags {
			assert.False(t, reserved[flag], "key %s derived flag %s collides with reserved flag", e.Key, flag)
			if prev, dup := seen[flag]; dup {
				t.Errorf("flag %s claimed by both %s and %s", flag, prev, e.Key)
			}
			seen[flag] = e.Key
		}
	}
	assert.True(t, foundVersion, "full ze_core binary must link installlayout.EnvVersion")
}

// VALIDATES: AC-1, Choice C-2, R-3 -- passing a Secret: true option on argv
// (--mcp-secret, --token / --managed-token) prints an immediate stderr warning
// about process-list visibility recommending env var or config without echoing
// the secret value, and redacts the value from CrossLayerOverrides.
// PREVENTS: Secret values leaking into stderr warnings or cross-layer logs.
func TestCLISecretFlagWarnsWithoutEchoingValue(t *testing.T) {
	savedFlags := zeFlags
	t.Cleanup(func() {
		zeFlags = savedFlags
		env.ClearCLI()
		env.ResetCache()
	})

	const (
		mcpSecretVal    = "super-secret-mcp-991827"
		managedTokenVal = "super-secret-managed-445566"
		envOldMCPSecret = "old-env-mcp-secret"
	)

	t.Setenv("ZE_MCP_SECRET", envOldMCPSecret)
	env.ClearCLI()
	env.ResetCache()
	zeFlags = zeGlobalFlags{chaosRate: -1}

	r, w, err := os.Pipe()
	require.NoError(t, err)
	origStderr := os.Stderr
	os.Stderr = w

	args, code := zeParseGlobalFlags([]string{
		"--mcp-secret", mcpSecretVal,
		"--token", managedTokenVal,
		"start",
	})

	require.NoError(t, w.Close())
	os.Stderr = origStderr
	captured, readErr := io.ReadAll(r)
	require.NoError(t, readErr)
	require.NoError(t, r.Close())

	require.Equal(t, 0, code)
	require.Equal(t, []string{"start"}, args)

	stderr := string(captured)
	assert.Contains(t, stderr, "--mcp-secret")
	assert.Contains(t, stderr, "ZE_MCP_SECRET")
	assert.Contains(t, stderr, "--token")
	assert.Contains(t, stderr, "ZE_MANAGED_TOKEN")
	assert.Contains(t, stderr, "process listings")
	assert.NotContains(t, stderr, mcpSecretVal, "secret value must never be echoed on stderr")
	assert.NotContains(t, stderr, managedTokenVal, "secret value must never be echoed on stderr")

	assert.Equal(t, mcpSecretVal, env.Get("ze.mcp.secret"))
	assert.Equal(t, managedTokenVal, env.Get("ze.managed.token"))

	overrides := env.CrossLayerOverrides()
	require.NotEmpty(t, overrides)
	for _, o := range overrides {
		if o.Key == "ze.mcp.secret" {
			assert.True(t, o.Secret)
			assert.Empty(t, o.Value, "CrossLayerOverride must redact Secret values")
		}
	}
}

// VALIDATES: AC-1, AC-2, Choices C-1 and C-4 -- auto-derived GNU flags accept
// --flag=value, --no-<bool>, dynamic --log-<subsystem> from slogutil catalog,
// reject dash-leading values, stop at -- and first operand, and reject removed
// --mcp-token.
// PREVENTS: Regression to hand-wired flags, dash-leading value injection, or
// retaining the removed --mcp-token spelling.
func TestCLIGroupRulesDynamicLogFlagsAndRemovedMCPToken(t *testing.T) {
	savedFlags := zeFlags
	t.Cleanup(func() {
		zeFlags = savedFlags
		env.ClearCLI()
		env.ResetCache()
	})

	const dynamicKey = "ze.test.auto.derived.option"
	env.MustRegister(env.EnvEntry{
		Key:         dynamicKey,
		Type:        env.TypeString,
		Description: "Dynamic test option verifying zero-wiring CLI derivation",
	})
	slogutil.RegisterSubsystem("test.dynamic.sub", "Dynamic subsystem test entry")

	t.Run("equals form, bool negation, dynamic log flag, and new EnvEntry", func(t *testing.T) {
		t.Setenv("ZE_LOG_TEST_DYNAMIC_SUB", "warn")
		env.ClearCLI()
		env.ResetCache()
		zeFlags = zeGlobalFlags{chaosRate: -1}

		args, code := zeParseGlobalFlags([]string{
			"--test-auto-derived-option=derived-ok",
			"--no-flight-recorder",
			"--no-color",
			"--log-test-dynamic-sub", "debug",
			"--", "--literal-operand",
		})
		require.Equal(t, 0, code)
		assert.Equal(t, []string{"--literal-operand"}, args)
		assert.Equal(t, "derived-ok", env.Get(dynamicKey))
		assert.False(t, env.GetBool("ze.flight-recorder", true))
		assert.False(t, env.GetBool("ze.log.color", true))
		assert.Equal(t, "debug", env.Get("ze.log.test.dynamic.sub"))
	})

	t.Run("stops at first non-option operand", func(t *testing.T) {
		env.ClearCLI()
		env.ResetCache()
		zeFlags = zeGlobalFlags{chaosRate: -1}

		args, code := zeParseGlobalFlags([]string{
			"--config-file", "first.conf",
			"start",
			"--config-file", "second.conf",
		})
		require.Equal(t, 0, code)
		assert.Equal(t, []string{"start", "--config-file", "second.conf"}, args)
		assert.Equal(t, "first.conf", env.Get(paths.ConfigFileKey))
	})

	t.Run("rejects dash-leading values", func(t *testing.T) {
		env.ClearCLI()
		zeFlags = zeGlobalFlags{chaosRate: -1}

		_, code := zeParseGlobalFlags([]string{"--config-file", "-bad", "start"})
		assert.NotEqual(t, 0, code)

		_, code = zeParseGlobalFlags([]string{"--config-file=-bad", "start"})
		assert.NotEqual(t, 0, code)
	})

	t.Run("removed --mcp-token is not parsed as a global flag", func(t *testing.T) {
		env.ClearCLI()
		zeFlags = zeGlobalFlags{chaosRate: -1}

		args, code := zeParseGlobalFlags([]string{"--mcp-token", "secret", "start"})
		assert.Equal(t, 0, code)
		assert.Equal(t, []string{"--mcp-token", "secret", "start"}, args,
			"--mcp-token must not be consumed by zeParseGlobalFlags")
		assert.Empty(t, zeFlags.mcpToken)
	})
}

// VALIDATES: User Story #2, AC-1, AC-3 -- passing --system-dns-timeout 3 on
// argv overrides ZE_SYSTEM_DNS_TIMEOUT=8 and `system { dns { timeout 5; } }`,
// logs INFO for the cross-layer override, and emits zero WARN/doctor findings.
// PREVENTS: YANG-derived --<config-path> options failing to reach the config
// tree or emitting false warnings.
func TestConfigPathOverridePrecedenceAndInfoLogging(t *testing.T) {
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)
	t.Cleanup(func() { zeFlags = zeGlobalFlags{chaosRate: -1} })

	env.ClearCLI()
	t.Setenv("ZE_SYSTEM_DNS_TIMEOUT", "8")
	env.ResetCache()
	zeFlags = zeGlobalFlags{chaosRate: -1}

	args, code := zeParseGlobalFlags([]string{"--system-dns-timeout", "3", "start"})
	require.Equal(t, 0, code)
	assert.Equal(t, []string{"start"}, args)

	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewParser(schema).Parse("system { dns { timeout 5; } }")
	require.NoError(t, err)

	findings := config.ApplyConfigPathOverrides(tree, schema)
	for _, f := range findings {
		if f.Key == "ze.system.dns.timeout" {
			t.Fatalf("unexpected finding for normal cross-layer override: %+v", f)
		}
	}

	got, ok := tree.GetContainer("system").GetContainer("dns").Get("timeout")
	require.True(t, ok)
	assert.Equal(t, "3", got)

	var logBuf bytes.Buffer
	bootLog := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	config.ReportBootEnvironmentScan(bootLog, schema)
	assert.Contains(t, logBuf.String(), "level=INFO")
	assert.Contains(t, logBuf.String(), "ze.system.dns.timeout")
	assert.NotContains(t, logBuf.String(), "level=WARN")
}

// VALIDATES: AC-2, Choice C-4 -- dynamic --log-<subsystem> CLI options derive
// both leaf subsystem names and dot-separated parent prefixes (e.g.
// --log-bgp-filter from bgp.filter.*), matching ze.log.<prefix> semantics.
// PREVENTS: parent-prefix log CLI options being rejected as unknown flags.
func TestParentPrefixLogSubsystemCLIFlag(t *testing.T) {
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)
	t.Cleanup(func() { zeFlags = zeGlobalFlags{chaosRate: -1} })

	slogutil.RegisterSubsystem("test.parent.leaf", "Test nested subsystem for parent prefix CLI derivation")
	env.ClearCLI()
	zeFlags = zeGlobalFlags{chaosRate: -1}

	args, code := zeParseGlobalFlags([]string{"--log-test-parent", "debug", "start"})
	require.Equal(t, 0, code)
	assert.Equal(t, []string{"start"}, args)
	assert.Equal(t, "debug", env.Get("ze.log.test.parent"))
	assert.True(t, env.HasCLI("ze.log.test.parent"))
}
