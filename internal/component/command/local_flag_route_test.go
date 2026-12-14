package command

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	// flagRoutePath declares no leaf and no flag.
	flagRoutePath = "show flagroute"
	// flagRouteRestPath declares one optional rest-of-line leaf, `path`.
	flagRouteRestPath = "show flagrest"
	// flagRouteRestLeaf is the keyword of that leaf.
	flagRouteRestLeaf = "path"
)

// flagRouteDefs installs, for one test, the definition source the routes
// read: none for flagRoutePath, and the rest-of-line leaf flagRouteRestLeaf
// for flagRouteRestPath.
func flagRouteDefs(t *testing.T) {
	t.Helper()
	rest := mustArgDef(NewStringArg(flagRouteRestLeaf, nil, nil, ArgOptions{Rest: true}))
	replaced := ReplaceArgDefSourceForTest(func(path string) ([]ArgDef, error) {
		if path == flagRouteRestPath {
			return []ArgDef{rest}, nil
		}
		return nil, nil
	})
	t.Cleanup(func() { ReplaceArgDefSourceForTest(replaced) })
}

// recordingHandler answers a plain local handler that records the value the
// route judged, and whether it ran.
func recordingHandler(judged *ValidatedArgs, ran *bool) LocalHandler {
	return func(validated ValidatedArgs) int {
		*judged = validated
		*ran = true
		return 0
	}
}

// assertJSONFlagRefused asserts stderr holds the refusal of `--json` typed
// after flagRoutePath: the flag by name and the command's help as the fix,
// the ordinary refusal of any undeclared flag, naming no pipe in its place.
func assertJSONFlagRefused(t *testing.T, stderr string) {
	t.Helper()
	assert.Contains(t, stderr, `unexpected flag "--json"`)
	assert.Contains(t, stderr, `fix: show command help "`+flagRoutePath+`"`)
	assert.NotContains(t, stderr, flagRoutePath+" | json", "the refusal names a spelling in place of the flag")
}

// TestLocalRoutesRefuseAnUndeclaredFlag asks whether each local route refuses
// a flag the command does not declare, by name, before any handler runs, with
// the command's help as the fix, the same for a flag that once rendered a format.
//
// VALIDATES: judgeLocalArgs (the `ze <verb>` route, through InvokeLocal, with
// and without a typed chain), ServeLocal (`ze cli -c`) and
// ServeOfflineDataWithOptions (the daemon-down fallback) each answer
// `show flagroute --json` with exit 1, no answer, the handler not run, and
// `fix: show command help "show flagroute"`.
// PREVENTS: a route handing an undeclared flag to its handler, which drops it
// in silence unless the handler refuses it itself, one handler at a time.
func TestLocalRoutesRefuseAnUndeclaredFlag(t *testing.T) {
	flagRouteDefs(t)

	t.Run("judgeLocalArgs, the ze verb route", func(t *testing.T) {
		for _, args := range [][]string{{"--json"}, {"eth0", "--json"}, {"--json", "| json"}} {
			var judged ValidatedArgs
			ran := false
			var code int
			stderr := captureStderr(t, func() { code = InvokeLocal(flagRoutePath, recordingHandler(&judged, &ran), args) })
			assert.Equal(t, 1, code, "ze %s %q", flagRoutePath, args)
			assert.False(t, ran, "ze %s %q ran the handler", flagRoutePath, args)
			assertJSONFlagRefused(t, stderr)
		}
	})

	t.Run("ServeLocal, the local data route", func(t *testing.T) {
		ran := false
		t.Cleanup(AddLocalDataForTest(flagRoutePath, func(ValidatedArgs) LocalAnswer {
			ran = true
			return LocalAnswer{Payload: map[string]any{"answer": "ran"}}
		}))
		var answer string
		var code int
		var served bool
		stderr := captureStderr(t, func() { answer, code, served = ServeLocal(flagRoutePath+" --json", "") })
		require.True(t, served, "no local data route served %s", flagRoutePath)
		assert.Equal(t, 1, code)
		assert.Empty(t, answer)
		assert.False(t, ran, "the handler ran for an undeclared flag")
		assertJSONFlagRefused(t, stderr)
	})

	t.Run("ServeOfflineDataWithOptions, the offline fallback route", func(t *testing.T) {
		ResetLocalForTest()
		t.Cleanup(ResetLocalForTest)
		ran := false
		MustRegisterOfflineDataFallback(flagRoutePath, func(ValidatedArgs, DaemonUnanswered) LocalAnswer {
			ran = true
			return LocalAnswer{Payload: map[string]any{"answer": "ran"}}
		})
		unanswered := func() DaemonUnanswered { return NewDaemonUnanswered("the daemon is not running", "ze start") }
		var answer string
		var code int
		var served bool
		stderr := captureStderr(t, func() {
			answer, code, served = ServeOfflineDataWithOptions(flagRoutePath+" --json", "", RenderOptions{}, unanswered)
		})
		require.True(t, served, "no offline fallback served %s", flagRoutePath)
		assert.Equal(t, 1, code)
		assert.Empty(t, answer)
		assert.False(t, ran, "the fallback ran for an undeclared flag")
		assertJSONFlagRefused(t, stderr)
	})
}

// TestLocalRoutesHandTheHelpFlagsToTheHandler asks whether the help flags,
// which every command answers and none declares, reach the handler on the
// local routes rather than being refused as undeclared.
//
// VALIDATES: `--help` and `-h` pass judgeLocalArgs and ServeLocal as tokens
// the handler reads, while an undeclared flag beside them is still refused.
// PREVENTS: the route refusal answering `ze show diagnostic --help` with
// "unexpected flag" instead of the usage page its handler draws.
func TestLocalRoutesHandTheHelpFlagsToTheHandler(t *testing.T) {
	flagRouteDefs(t)

	for _, help := range []string{"--help", "-h"} {
		var judged ValidatedArgs
		ran := false
		code := InvokeLocal(flagRoutePath, recordingHandler(&judged, &ran), []string{help})
		assert.Equal(t, 0, code, "ze %s %s", flagRoutePath, help)
		require.True(t, ran, "ze %s %s did not reach the handler", flagRoutePath, help)
		assert.Equal(t, []string{help}, judged.Tokens())
	}

	var served ValidatedArgs
	t.Cleanup(AddLocalDataForTest(flagRoutePath, func(validated ValidatedArgs) LocalAnswer {
		served = validated
		return LocalUsage(0, "usage\n")
	}))
	var code int
	var handled bool
	captureStderr(t, func() { _, code, handled = ServeLocal(flagRoutePath+" --help", "") })
	require.True(t, handled)
	assert.Equal(t, 0, code)
	assert.Equal(t, []string{"--help"}, served.Tokens())

	var judged ValidatedArgs
	ran := false
	stderr := captureStderr(t, func() {
		code = InvokeLocal(flagRoutePath, recordingHandler(&judged, &ran), []string{"--help", "--json"})
	})
	assert.Equal(t, 1, code)
	assert.False(t, ran)
	assertJSONFlagRefused(t, stderr)
}

// TestLocalRouteKeepsAFlagInsideRestOfLine asks whether a flag-shaped word a
// rest-of-line leaf takes reaches the handler as that leaf's text, while the
// same words typed after a command with no such leaf are refused.
//
// VALIDATES: `show flagrest path --x` binds `--x` to the rest-of-line leaf
// `path`, by its keyword and positionally, on the `ze <verb>` route;
// `show flagroute path --x` refuses `--x` by name with the command's help.
// PREVENTS: the route refusal cutting free text short (`show command help
// path --x`), or the exemption reaching a command that declares no
// rest-of-line leaf.
func TestLocalRouteKeepsAFlagInsideRestOfLine(t *testing.T) {
	flagRouteDefs(t)

	for _, args := range [][]string{{flagRouteRestLeaf, "--x"}, {"--x"}} {
		var judged ValidatedArgs
		ran := false
		var code int
		stderr := captureStderr(t, func() { code = InvokeLocal(flagRouteRestPath, recordingHandler(&judged, &ran), args) })
		require.Equal(t, 0, code, "ze %s %q refused: %s", flagRouteRestPath, args, stderr)
		require.True(t, ran)
		text, bound := judged.Keyed(flagRouteRestLeaf)
		assert.True(t, bound, "ze %s %q bound no %s", flagRouteRestPath, args, flagRouteRestLeaf)
		assert.Equal(t, "--x", text)
	}

	var judged ValidatedArgs
	ran := false
	var code int
	stderr := captureStderr(t, func() {
		code = InvokeLocal(flagRoutePath, recordingHandler(&judged, &ran), []string{flagRouteRestLeaf, "--x"})
	})
	assert.Equal(t, 1, code)
	assert.False(t, ran)
	assert.Contains(t, stderr, `unexpected flag "--x"`)
	assert.Contains(t, stderr, `fix: show command help "`+flagRoutePath+`"`)
}

// TestUndeclaredFlagRefusalNamesTheHelp asks whether a flag the command does
// not declare, typed alone or with
// `=value`, is refused by its name on the route with the command's help as
// its fix.
//
// VALIDATES: `show flagroute --old` and `--old=1` are refused as `--old`, with
// the why that the command declares no such flag and the fix
// `show command help "show flagroute"`, through RefuseUndeclaredFlags and
// InvokeLocal: a former flag spelling gets this ordinary refusal (the
// 2026-12-13 row of docs/architecture/api/commands.md).
// PREVENTS: the `=value` reaching the refusal's echo, or a handler running
// for a flag nothing reads.
func TestUndeclaredFlagRefusalNamesTheHelp(t *testing.T) {
	flagRouteDefs(t)
	const why = flagRoutePath + " declares no flag --old, so no handler would read it"
	const fix = `show command help "` + flagRoutePath + `"`

	for _, flag := range []string{"--old", "--old=1"} {
		refusal := RefuseUndeclaredFlags(flagRoutePath, []string{flag})
		require.NotNil(t, refusal, "%s accepted", flag)
		assert.Equal(t, `unexpected flag "--old"`, refusal.Problem())
		assert.Equal(t, why, refusal.Why())
		assert.Equal(t, fix, refusal.Fix())
	}

	var judged ValidatedArgs
	ran := false
	var code int
	stderr := captureStderr(t, func() { code = InvokeLocal(flagRoutePath, recordingHandler(&judged, &ran), []string{"--old"}) })
	assert.Equal(t, 1, code)
	assert.False(t, ran)
	assert.Contains(t, stderr, "fix: "+fix)
}
