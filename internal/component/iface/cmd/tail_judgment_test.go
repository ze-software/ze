package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

// These drive the dispatcher's one judgment of the words after a command
// (command.CanonicalLine) over the declarations this package's init()
// registers: the default selectors, the retired `brief`, and the value kinds of
// the `| limit` keys. The handlers read pipes only, so a word typed after the
// command is proven here, where it is now judged (AC-9, AC-11, AC-13 of
// spec-cli-command-rationalization-families).

// recordIfacePaths records the command paths the daemon's dispatcher records
// for this package's commands, so CanonicalLine knows them as commands.
func recordIfacePaths(t *testing.T) {
	t.Helper()
	for _, path := range []string{
		cmdShowInterface, cmdShowInterfaceRate, cmdShowInterfaceScan,
		cmdShowRoute, cmdShowNeighbor, cmdMonitorInterfaceRate,
	} {
		require.NoError(t, command.RegisterCommandPath(path))
	}
}

// canonicalLine answers CanonicalLine(input), failing the test on a refusal.
func canonicalLine(t *testing.T, input string) string {
	t.Helper()
	got, err := command.CanonicalLine(input)
	require.NoError(t, err, "CanonicalLine(%q)", input)
	return got
}

// refusedLine answers the refusal text of CanonicalLine(input), failing the
// test when the line is accepted.
func refusedLine(t *testing.T, input string) string {
	t.Helper()
	got, err := command.CanonicalLine(input)
	require.Error(t, err, "CanonicalLine(%q) accepted it as %q", input, got)
	return err.Error()
}

// TestIfaceDefaultSelectorRewritesTheWord asks whether one word typed after
// each command runs as its default `| limit` key, byte for byte as the pipe
// form, with the value in the canonical spelling its kind answers.
//
// VALIDATES: AC-9, `show interface eth0` runs as `show interface | limit name
// eth0`; the default keys of the census (name, prefix, family).
// PREVENTS: a handler reading a positional word, or the word dropped unseen.
func TestIfaceDefaultSelectorRewritesTheWord(t *testing.T) {
	recordIfacePaths(t)
	for input, want := range map[string]string{
		"show interface eth0":         "show interface | limit name eth0",
		"show interface eth0 | json":  "show interface | limit name eth0 | json",
		"show interface rate eth0":    "show interface rate | limit name eth0",
		"monitor interface rate eth0": "monitor interface rate | limit name eth0",
		"show route 10.0.0.0/8":       "show route | limit prefix 10.0.0.0/8",
		"show route default":          "show route | limit prefix default",
		"show route 2001:DB8::/32":    "show route | limit prefix 2001:db8::/32",
		"show neighbor ipv6":          "show neighbor | limit family ipv6",
	} {
		assert.Equal(t, want, canonicalLine(t, input), "CanonicalLine(%q)", input)
	}
}

// TestIfaceViewWordAndRetiredBrief asks whether the retired subcommands of
// `show interface` reach their replacements: `errors`, `counters` and
// `summary` are views and run as their pipes, and `brief`, which names no
// view, is refused with `| summary` as its fix and never taken as a name.
//
// VALIDATES: AC-3 and AC-9 (a view word runs its view), AC-11 (a one-word
// retired spelling the handler answered is a declared literal pattern).
// PREVENTS: `show interface brief` answered as an interface named brief.
func TestIfaceViewWordAndRetiredBrief(t *testing.T) {
	recordIfacePaths(t)
	for _, view := range []string{pipeOpErrors, pipeOpCounters, pipeOpSummary} {
		assert.Equal(t, "show interface | "+view, canonicalLine(t, "show interface "+view))
	}
	refusal := refusedLine(t, "show interface brief")
	assert.Contains(t, refusal, "brief was retired")
	assert.Contains(t, refusal, "\nfix: show interface | summary")
}

// TestIfaceLeftoverWordsRefused asks whether a word the default key's kind
// refuses, and two or more words, are refused by the dispatcher with the pipe
// form as the fix and what the kind expected as the why, and whether the
// retired `show route limit <n>` gets its declared `| first <n>` fix.
//
// VALIDATES: AC-9 (two words refused with the `| limit` fix), AC-10 (the why
// says what the type expected), AC-3 and AC-11 (`show route`'s row cap is
// `| first <n>`; a retired spelling's any-word form copies no word).
// PREVENTS: a stray word answering every route or neighbor; `show route
// limit 5` answered with a fix that is itself refused.
func TestIfaceLeftoverWordsRefused(t *testing.T) {
	recordIfacePaths(t)
	refusal := refusedLine(t, "show route 10.0.0.0")
	assert.Contains(t, refusal, "A route prefix is an IP prefix")
	assert.Contains(t, refusal, "\nfix: show route | limit prefix 10.0.0.0/8")

	// The retired positional row cap is a declared retired spelling: its fix
	// is the `| first` pipe that replaced it, never `| limit`, which is not a
	// row cap and would be refused in turn. The count is not copied.
	_, err := command.CanonicalLine("show route limit 5")
	refused, operatorError := errors.AsType[*opererr.Error](err)
	require.True(t, operatorError, "CanonicalLine(show route limit 5) answered %v, not an operator error", err)
	assert.Equal(t, `"show route limit 5" is a retired spelling`, refused.Problem())
	assert.Equal(t, "the row cap of show route moved to the first pipe operation", refused.Why())
	assert.Equal(t, "show route | first <n>", refused.Fix())

	// A flag is no word of the command's grammar: CanonicalLine leaves it, and
	// the line, unchanged for the daemon dispatcher, which refuses every flag
	// (TestShowRouteDashLimitRefusedByTheDispatcher).
	assert.Equal(t, "show route --limit 50", canonicalLine(t, "show route --limit 50"))

	refusal = refusedLine(t, "show neighbor ipv5")
	assert.Contains(t, refusal, "Registered neighbor families are all, any, ipv4, ipv6")
	assert.Contains(t, refusal, "\nfix: show neighbor | limit family ipv4")

	refusal = refusedLine(t, "show neighbor ipv4 extra")
	assert.Contains(t, refusal, "\nfix: show neighbor | limit family ipv4")

	refusal = refusedLine(t, "show interface name eth0 detail")
	assert.Contains(t, refusal, "\nfix: show interface | limit name name1")
}

// TestIfaceStrayWordsRefusedBeforeTheHandler asks whether the words the
// handlers of `monitor interface rate` and `show interface scan` once refused
// themselves are refused by the dispatcher's judgment, on the one-shot line
// and on the stream line alike, with the pipe form as the fix and never a
// refused word in it.
//
// VALIDATES: AC-9 and AC-10. `monitor interface rate eth1 eth2` (two words
// for its one default key) is refused on the one-shot route (CanonicalLine)
// and on the stream route (ReadStreamLine, which every stream caller reads
// before GetStreamingHandlerRendered), with the `| limit name` fix; `show
// interface scan` declares no leaf and no default selector, so any word after
// it is refused. Replaces the handler refusals of monitorRateNames and
// handleShowInterfaceScan, deleted.
// PREVENTS: a stray word dropped unseen, so every interface is streamed or
// scanned as if no word had been typed.
func TestIfaceStrayWordsRefusedBeforeTheHandler(t *testing.T) {
	recordIfacePaths(t)
	rateLine := cmdMonitorInterfaceRate + " eth1 eth2"
	_, err := command.CanonicalLine(rateLine)
	refusal, operatorError := errors.AsType[*opererr.Error](err)
	require.True(t, operatorError, "CanonicalLine(%q) answered %v, not an operator error", rateLine, err)
	assert.Contains(t, refusal.Problem(), "does not take")
	assert.Equal(t, command.LimitFix(cmdMonitorInterfaceRate, fieldName), refusal.Fix())

	_, err = command.ReadStreamLine(rateLine, command.StreamRenderingEngine)
	streamRefusal, operatorError := errors.AsType[*opererr.Error](err)
	require.True(t, operatorError, "ReadStreamLine(%q) answered %v, not an operator error", rateLine, err)
	assert.Equal(t, refusal.Fix(), streamRefusal.Fix(), "the stream line is refused as the one-shot line is")

	scanLine := cmdShowInterfaceScan + " eth0"
	_, err = command.CanonicalLine(scanLine)
	refusal, operatorError = errors.AsType[*opererr.Error](err)
	require.True(t, operatorError, "CanonicalLine(%q) answered %v, not an operator error", scanLine, err)
	assert.Contains(t, refusal.Problem(), "does not take")
	assert.True(t, strings.HasPrefix(refusal.Fix(), cmdShowInterfaceScan), "fix %q does not start with the command", refusal.Fix())
	assert.NotContains(t, refusal.Fix(), "eth0")
}

// TestShowRouteDashLimitRefusedByTheDispatcher asks whether the retired
// `--limit` flag, which CanonicalLine leaves for the daemon, is refused by the
// daemon dispatcher before the `show route` handler runs, with a problem
// naming the flag, a why and a fix that is a command.
//
// VALIDATES: AC-3 (`show route`'s row cap is `| first <n>`, never a flag);
// ai/rules/user-facing-errors.md (problem, why, fix).
// PREVENTS: `show route --limit 50` reaching the handler, which reads pipes
// only and would answer up to its default cap as if no cap had been typed.
func TestShowRouteDashLimitRefusedByTheDispatcher(t *testing.T) {
	d := pluginserver.NewDispatcher()
	ran := 0
	require.NoError(t, d.Register(cmdShowRoute,
		func(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
			ran++
			return handleShowRoute(ctx, validated)
		}, "Show the kernel routing table"))

	resp, err := d.Dispatch(nil, "show route --limit 50")
	refusal, operatorError := errors.AsType[*opererr.Error](err)
	require.True(t, operatorError, "Dispatch(show route --limit 50) answered %v, not an operator error", err)
	assert.Equal(t, `unexpected flag "--limit"`, refusal.Problem())
	assert.Contains(t, refusal.Why(), "flags are interpreted by the client, not the daemon")
	assert.Equal(t, `show command help "show route"`, refusal.Fix())
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Equal(t, refusal.Error(), resp.Error)
	assert.Zero(t, ran, "the show route handler ran for a line holding a flag")

	// The same dispatcher runs the handler for the line without the flag, so
	// the zero above is the refusal's doing, not a handler it cannot reach.
	_, err = d.Dispatch(nil, cmdShowRoute)
	require.NoError(t, err)
	assert.Equal(t, 1, ran, "the show route handler did not run for the bare command")
}

// TestIfaceLimitValuesJudgedByKind asks whether a `| limit` value is judged by
// its key's kind before any handler runs: accepted as its handler accepted it,
// in canonical spelling, and refused with the kind's problem, why and fix.
//
// VALIDATES: AC-11 and AC-13 for `show route | limit prefix`, `show neighbor
// | limit family` and `show interface | limit type`.
// PREVENTS: a second operator refusal in the handler, or a value the handler
// refused accepted by the kind.
func TestIfaceLimitValuesJudgedByKind(t *testing.T) {
	recordIfacePaths(t)
	assert.Equal(t, "show route | limit prefix default", canonicalLine(t, "show route | limit prefix default"))
	refusal := refusedLine(t, "show route | limit prefix 10.0.0.0")
	assert.Contains(t, refusal, "invalid route prefix in | limit prefix")
	assert.Contains(t, refusal, "\nfix: show route | limit prefix 10.0.0.0/8")
	refusedLine(t, "show route | limit prefix DEFAULT")

	refusal = refusedLine(t, "show neighbor | limit family foo")
	assert.Contains(t, refusal, "unknown neighbor family foo")
	assert.Contains(t, refusal, "Registered neighbor families are all, any, ipv4, ipv6")
	refusedLine(t, "show neighbor | limit family IPV6")

	installClassKStubBackend(t, []iface.InterfaceInfo{
		{Name: "eth0", Index: 1, Type: "ethernet", State: "up", MTU: 1500},
		{Name: "br0", Index: 2, Type: "bridge", State: "up", MTU: 1500},
	})
	assert.Equal(t, "show interface | limit type bridge", canonicalLine(t, "show interface | limit type BRIDGE"))
	refusal = refusedLine(t, "show interface | limit type zz-not-an-interface-type")
	assert.Contains(t, refusal, "unknown interface type zz-not-an-interface-type")
	assert.Contains(t, refusal, "Registered interface types are bridge, ethernet")
}

// TestIfaceInterfaceTypeRefusedWithNoInterfacePresent asks whether `| limit
// type` on a host whose backend lists no interface is refused with a why that
// says no interface type is present now. The interface-type kind enumerates
// the types of the interfaces present at run time, so a build registers none
// of them, and a why naming the build would be false.
//
// VALIDATES: AC-10 and AC-13 (the why says what the type expected, truthfully
// for a kind read from run-time state).
// PREVENTS: "No interface types are registered in this build" on a host that
// simply has no interface yet.
func TestIfaceInterfaceTypeRefusedWithNoInterfacePresent(t *testing.T) {
	recordIfacePaths(t)
	installClassKStubBackend(t, []iface.InterfaceInfo{})
	_, err := command.CanonicalLine("show interface | limit type bridge")
	refusal, operatorError := errors.AsType[*opererr.Error](err)
	require.True(t, operatorError, "CanonicalLine answered %v, not an operator error", err)
	assert.Equal(t, "unknown interface type bridge", refusal.Problem())
	assert.Equal(t, "No interface types are present now", refusal.Why())
}

// TestIfaceUnknownInterfaceNameRefused asks whether `| limit name` naming an
// interface the backend does not hold is refused listing the ones it holds,
// with a pasteable fix naming one of them.
//
// VALIDATES: AC-13's name-kind exception: the owner refuses a name it does not
// hold, listing the names it holds.
// PREVENTS: an unknown interface answered with a backend error that names none.
func TestIfaceUnknownInterfaceNameRefused(t *testing.T) {
	installClassKStubBackend(t, []iface.InterfaceInfo{
		{Name: "eth0", Index: 1, Type: "ethernet", State: "up", MTU: 1500},
		{Name: "br0", Index: 2, Type: "bridge", State: "up", MTU: 1500},
	})
	resp, err := handleShowInterface(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{fieldName, "nosuch0"}},
	}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, `unknown interface "nosuch0"`)
	assert.Contains(t, resp.Error, "the interfaces on this host are br0, eth0")
	assert.Contains(t, resp.Error, "\nfix: show interface | limit name br0")
}

// TestIfaceValueKindsAcceptWhatTheHandlersAccepted pins each kind this package
// registers to the values its key's handler accepted and refused before the
// judgment moved: `show route` parsed with netip.ParsePrefix and took default
// as typed; `show neighbor` took the words iface.ParseNeighborFamily takes.
//
// VALIDATES: AC-13, no widening and no narrowing.
// PREVENTS: a kind that drifts from the handler it replaced.
func TestIfaceValueKindsAcceptWhatTheHandlersAccepted(t *testing.T) {
	for _, value := range []string{"default", "10.0.0.0/8", "10.0.0.1/8", "::/0", "2001:db8::/32"} {
		_, verdict, _ := checkRoutePrefix(value)
		assert.Equal(t, command.ValueAccepted, verdict, "route-prefix %q", value)
	}
	for _, value := range []string{"10.0.0.0", "10.0.0.0/33", "::/129", "not-a-cidr", "Default", ""} {
		_, verdict, _ := checkRoutePrefix(value)
		assert.NotEqual(t, command.ValueAccepted, verdict, "route-prefix %q", value)
	}
	for _, value := range iface.NeighborFamilyTokens() {
		_, verdict, _ := checkNeighborFamily(value)
		assert.Equal(t, command.ValueAccepted, verdict, "neighbor-family %q", value)
	}
	for _, value := range []string{"IPV4", "ipv5", "inet", ""} {
		_, verdict, _ := checkNeighborFamily(value)
		assert.NotEqual(t, command.ValueAccepted, verdict, "neighbor-family %q", value)
	}
}
