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
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

// These drive the dispatcher's one judgment of the words after a command
// (command.CanonicalLine) over the declarations this package's init()
// registers: the default selectors and the value kinds of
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

// TestIfaceViewWordAndNameWord asks whether the one word after `show
// interface` runs a view when it names one (`errors`, `counters`, `summary`)
// and is otherwise the value of the default `name` selector: `brief`, which
// names no view, is an interface name like any other word, with no answer
// naming a former spelling.
//
// VALIDATES: AC-3 and AC-9 (a view word runs its view, any other word is the
// selector's value); the 2026-12-13 row of commands.md (a former spelling is
// recognized nowhere).
// PREVENTS: a view word read as an interface name, or a word that names no
// view answered by anything other than the `| limit name` rewrite.
func TestIfaceViewWordAndNameWord(t *testing.T) {
	recordIfacePaths(t)
	for _, view := range []string{pipeOpErrors, pipeOpCounters, pipeOpSummary} {
		assert.Equal(t, "show interface | "+view, canonicalLine(t, "show interface "+view))
	}
	assert.Equal(t, "show interface | limit name brief", canonicalLine(t, "show interface brief"))
	assert.Equal(t, "show interface | limit name brief | json", canonicalLine(t, "show interface brief | json"))
}

// TestIfaceLeftoverWordsRefused asks whether a word the default key's kind
// refuses, and two or more words, are refused by the dispatcher with the pipe
// form as the fix and what the kind expected as the why, and whether `show
// route limit 5`, whose first word is the keyed pipe operation `| limit` of
// `show route` followed by no key it declares, gets the leftover-word refusal
// rather than a pipe-form fix the partition would refuse.
//
// VALIDATES: AC-9 (two words refused with the `| limit` fix), AC-10 (the why
// says what the type expected); AC-120 (a keyed operation typed as an
// argument without a key is refused with a fix that runs); the 2026-12-13 row
// of commands.md (a former spelling gets the ordinary refusal, which names no
// former spelling).
// PREVENTS: a stray word answering every route or neighbor; `show route
// limit 5` taken as words of the command, dropped unseen, or answered with
// the fix `show route | limit 5`, which is itself refused.
func TestIfaceLeftoverWordsRefused(t *testing.T) {
	recordIfacePaths(t)
	refusal := refusedLine(t, "show route 10.0.0.0")
	assert.Contains(t, refusal, "A route prefix is an IP prefix")
	assert.Contains(t, refusal, "\nfix: show route | limit prefix 10.0.0.0/8")

	// `limit` is a keyed pipe operation of `show route`; `5` is no key it
	// declares, so the words are leftover and the fix is the default
	// selector's pipe form with the prefix kind's example.
	_, err := command.CanonicalLine("show route limit 5")
	refused, operatorError := errors.AsType[*opererr.Error](err)
	require.True(t, operatorError, "CanonicalLine(show route limit 5) answered %v, not an operator error", err)
	assert.Equal(t, `"show route limit 5" holds the words limit 5, which show route does not take`, refused.Problem())
	assert.Equal(t, "show route declares no argument or view that takes them; one word after it is the value of its default selector, never two or more", refused.Why())
	assert.Equal(t, "show route | limit prefix 10.0.0.0/8", refused.Fix())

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

// TestShowRouteDashLimitRefusedByTheDispatcher asks whether the undeclared
// `--limit` flag, which CanonicalLine leaves for the daemon, is refused by the
// daemon dispatcher before the `show route` handler runs, with a problem
// naming the flag, a why and a fix that is a command.
//
// VALIDATES: AC-3 (`show route`'s row cap is `| first <n>`, never a flag);
// ai/rules/user-facing-errors.md (problem, why, fix).
// PREVENTS: `show route --limit 50` reaching the handler, which reads pipes
// only and would answer up to its default cap as if no cap had been typed.
func TestShowRouteDashLimitRefusedByTheDispatcher(t *testing.T) {
	d := plugindispatch.NewDispatcher()
	ran := 0
	require.NoError(t, d.Register(cmdShowRoute,
		func(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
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
	assert.Contains(t, refusal, "Registered interface types are "+knownInterfaceTypesListed+"\n")
}

// knownInterfaceTypesListed is how a refusal lists the types Ze knows on a host
// that adds none of its own. It is written out, not derived, so a type that
// leaves the list is seen here.
const knownInterfaceTypesListed = "bond, bridge, cross-connect, dummy, ethernet, gre, gretap, ip6gre, ip6gretap, " +
	"ip6tnl, ipip, loopback, macvlan, ppp, sit, tunnel, veth, vlan, vrf, vxlan, wireguard, xfrm"

// TestIfaceInterfaceTypeJudgedWithNoInterfacePresent asks how `| limit type` is
// judged on a host whose backend lists no interface: a type Ze knows is
// accepted, and a word that names no type is refused listing the known ones.
//
// VALIDATES: AC-10 and AC-13 (the why says what the type expected, truthfully
// for a kind read in part from run-time state).
// PREVENTS: "unknown interface type bridge" from a Ze that configures bridges,
// and a mistyped type accepted because the host is empty.
func TestIfaceInterfaceTypeJudgedWithNoInterfacePresent(t *testing.T) {
	recordIfacePaths(t)
	installClassKStubBackend(t, []iface.InterfaceInfo{})
	for word := range strings.SplitSeq(knownInterfaceTypesListed, ", ") {
		line := "show interface | limit type " + word
		assert.Equal(t, line, canonicalLine(t, line))
	}
	_, err := command.CanonicalLine("show interface | limit type nosuchtype")
	refusal, operatorError := errors.AsType[*opererr.Error](err)
	require.True(t, operatorError, "CanonicalLine answered %v, not an operator error", err)
	assert.Equal(t, "unknown interface type nosuchtype", refusal.Problem())
	assert.Equal(t, "Registered interface types are "+knownInterfaceTypesListed, refusal.Why())
}

// interfaceNamesOfType answers the names `show interface | limit type <wanted>`
// lists from the installed backend, and requires an answer, not a refusal.
func interfaceNamesOfType(t *testing.T, wanted string) []string {
	t.Helper()
	resp, err := handleShowInterface(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyType, wanted}},
	}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status, "%s refused: %s", wanted, resp.Error)
	data, isMap := resp.Data.(plugin.Map)
	require.True(t, isMap, "answer is %T", resp.Data)
	rows, isList := data[fieldInterfaces].([]iface.InterfaceInfo)
	require.True(t, isList, "interfaces is %T", data[fieldInterfaces])
	names := make([]string, 0, len(rows))
	for i := range rows {
		names = append(names, rows[i].Name)
	}
	return names
}

// TestIfaceTypeTakesTheConfiguredWordAndTheLinkType lists, by each word an
// operator can type, the interfaces of a Linux host: a physical port and the
// loopback both have the link type "device".
//
// VALIDATES: the configuration's word finds what the kernel names otherwise
// (`ethernet` the port, `loopback` lo, `tunnel` a GRE), the link type still
// finds every link of it, and a known type the host lacks answers no rows. A
// VLAN and a macvlan, which carry a MAC as a port does, answer their own word
// and not `ethernet`.
// PREVENTS: `show interface | limit type ethernet` refused as an unknown type
// on a host whose Ethernet ports are up, or listing their VLANs and macvlans.
func TestIfaceTypeTakesTheConfiguredWordAndTheLinkType(t *testing.T) {
	recordIfacePaths(t)
	installClassKStubBackend(t, []iface.InterfaceInfo{
		{Name: "lo", Index: 1, Type: "device", State: "up", MTU: 65536},
		{Name: "enp1s0", Index: 2, Type: "device", MAC: "02:00:00:00:00:01", State: "up", MTU: 1500},
		{Name: "gre1", Index: 3, Type: "gre", State: "up", MTU: 1476},
		{Name: "enp1s0.100", Index: 4, Type: "vlan", VlanID: 100, MAC: "02:00:00:00:00:01", State: "up", MTU: 1500},
		{Name: "zv4-2-10", Index: 5, Type: "macvlan", MAC: "00:00:5e:00:01:0a", State: "up", MTU: 1500},
	})
	assert.Equal(t, []string{"enp1s0"}, interfaceNamesOfType(t, "ethernet"))
	assert.Equal(t, []string{"enp1s0"}, interfaceNamesOfType(t, "Ethernet"))
	assert.Equal(t, []string{"lo"}, interfaceNamesOfType(t, "loopback"))
	assert.Equal(t, []string{"lo", "enp1s0"}, interfaceNamesOfType(t, "device"))
	assert.Equal(t, []string{"gre1"}, interfaceNamesOfType(t, "tunnel"))
	assert.Equal(t, []string{"gre1"}, interfaceNamesOfType(t, "gre"))
	assert.Equal(t, []string{"enp1s0.100"}, interfaceNamesOfType(t, "vlan"))
	assert.Equal(t, []string{"zv4-2-10"}, interfaceNamesOfType(t, "macvlan"))
	assert.Empty(t, interfaceNamesOfType(t, "wireguard"))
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

// TestIfaceTypeNoInterfaceHasIsRefused asks what the handler answers for a
// `| limit type` value the dispatcher could not judge, because no backend was
// loaded when the line was read. Method: hand the handler the pipe operation
// as typed and compare its refusal, whole, with the one the dispatcher gives
// the same line when it can read the list.
//
// VALIDATES: a word that names no type Ze knows and no link type the host has
// is refused naming both sets, in the same words whoever judges it.
// PREVENTS: an empty list for a mistyped type, and one line refused or
// answered according to what loaded a backend before it.
func TestIfaceTypeNoInterfaceHasIsRefused(t *testing.T) {
	recordIfacePaths(t)
	installClassKStubBackend(t, []iface.InterfaceInfo{
		{Name: "lo", Index: 1, Type: "device", State: "up", MTU: 65536},
		{Name: "br0", Index: 2, Type: "Bridge", State: "up", MTU: 1500},
		{Name: "untyped0", Index: 3, State: "up", MTU: 1500},
	})
	// "ethernets" is one letter from a known type, and "untyped0" is a name.
	for _, wanted := range []string{"nosuchtype", "ethernets", "untyped0"} {
		resp, err := handleShowInterface(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyType, wanted}},
		}))
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status, "%s answered %v", wanted, resp.Data)
		assert.Equal(t, "unknown interface type "+wanted+
			"\nRegistered interface types are "+strings.Replace(knownInterfaceTypesListed, "dummy, ", "device, dummy, ", 1)+
			"\nfix: show interface | limit type device", resp.Error)
		assert.Equal(t, refusedLine(t, "show interface | limit type "+wanted), resp.Error)
	}
}

// TestIfaceTypeWithNothingInItsViewIsAnswered asks whether `| limit type
// bridge | errors` is answered with no rows when the host has a bridge and no
// bridge has an error counter.
//
// VALIDATES: the type refusal reads the interfaces the type matches, never the
// rows its view shows.
// PREVENTS: a clean host refused as having no interface of a type it has.
func TestIfaceTypeWithNothingInItsViewIsAnswered(t *testing.T) {
	installClassKStubBackend(t, []iface.InterfaceInfo{
		{Name: "br0", Index: 2, Type: "bridge", State: "up", MTU: 1500, Stats: &iface.InterfaceStats{RxPackets: 1}},
	})
	resp, err := handleShowInterface(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyType, "bridge"}},
		{Name: pipeOpErrors},
	}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status, "refused: %s", resp.Error)
	data, isMap := resp.Data.(plugin.Map)
	require.True(t, isMap, "answer is %T", resp.Data)
	assert.Equal(t, []map[string]any{}, data[fieldInterfaces])
}

// TestIfaceTypeOnAHostWithNoInterface asks what the handler answers for
// `| limit type` when the backend lists no interface at all.
//
// VALIDATES: a type Ze knows answers no rows, and a word that names no type is
// refused in the dispatcher's words.
// PREVENTS: an empty list for a mistyped type, and a known type called unknown.
func TestIfaceTypeOnAHostWithNoInterface(t *testing.T) {
	recordIfacePaths(t)
	installClassKStubBackend(t, []iface.InterfaceInfo{})
	assert.Empty(t, interfaceNamesOfType(t, "bridge"))

	resp, err := handleShowInterface(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyType, "nosuchtype"}},
	}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "unknown interface type nosuchtype\nRegistered interface types are "+knownInterfaceTypesListed+"\nfix: ")
	assert.Equal(t, refusedLine(t, "show interface | limit type nosuchtype"), resp.Error)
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
