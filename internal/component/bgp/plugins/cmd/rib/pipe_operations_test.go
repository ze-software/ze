// Design: docs/architecture/api/commands.md — command-owned pipe operations
// Related: rib.go — registerPipeFilters, the declarations this file pins

package rib

import (
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

// samePipeOperation compares two declared operations by name and argument
// words. Nil and empty argument lists differ on purpose: the partition answers
// nil for an operation with no argument on every branch (argumentWords,
// internal/component/command/pipe_partition.go), and a handler compares one
// value.
func samePipeOperation(a, b command.PipeOperation) bool {
	if a.Name != b.Name {
		return false
	}
	if (a.Args == nil) != (b.Args == nil) {
		return false
	}
	return slices.Equal(a.Args, b.Args)
}

// declaredNames answers the names of the operations a command path declares,
// sorted, as help and the partition resolve them.
func declaredNames(path string) []string {
	filters := command.PipeFiltersForCommand(path)
	names := make([]string, 0, len(filters))
	for _, filter := range filters {
		names = append(names, filter.Name)
	}
	slices.Sort(names)
	return names
}

// TestPeerRibDeclaresItsOperations holds unified `show bgp rib` to its Stage 3
// scope and keyed `limit` operations now that `show bgp peer rib` is retired
// into `show bgp rib | limit peer`, and confirms RIB route operations do not
// leak onto `show bgp` or retired `show bgp peer rib`.
//
// VALIDATES: Stage 3 AC-3 and AC-5 declaration and non-leakage invariants.
// PREVENTS: RIB route declarations leaking onto `show bgp`, or retired
// `show bgp peer rib` retaining a duplicate route declaration.
func TestPeerRibDeclaresItsOperations(t *testing.T) {
	ribOps := declaredNames(cmdRibShow)
	require.NotEmpty(t, ribOps, "%s declares no pipe operation", cmdRibShow)
	for _, scope := range []string{pipeOpReceived, pipeOpAdvertised, pipeOpSent, pipeOpSentReceived, pipeOpCandidates} {
		assert.Contains(t, ribOps, scope, "%s does not declare the scope %s", cmdRibShow, scope)
	}
	assert.Contains(t, ribOps, pipeOpLimit, "%s must declare limit", cmdRibShow)
	assert.NotContains(t, ribOps, fieldPeer, "%s must not declare retired bare peer filter", cmdRibShow)
	assert.Empty(t, declaredNames("show bgp peer rib"), "retired show bgp peer rib must declare no pipe operations")

	bgpOps := declaredNames("show bgp peer")
	for _, ribOnly := range []string{
		pipeOpReceived, pipeOpAdvertised, pipeOpSent, pipeOpSentReceived, pipeOpCandidates,
		pipeOpBest, pipeOpReason, pipeOpAdjRIBIn, pipeOpPrePolicy,
		pipeOpHistogram, pipeOpGraph, pipeOpTotals, pipeOpCIDROnly,
	} {
		assert.NotContains(t, bgpOps, ribOnly, "show bgp inherits RIB operation %s", ribOnly)
	}
}

// TestRibDeclaresTheWordsItsReadersAccept holds unified `show bgp rib` to its
// Stage 3 operation set: keyed `limit` with all 11 keys, `best`, `reason`,
// `adj-rib-in`, `pre-policy`, `status`, `summary`, `recursive`, `depth`, and
// no retired `aspath`, `detail`, or bare single-key filters.
//
// VALIDATES: Stage 3 AC-5 unified pipe declaration set on `show bgp rib`.
// PREVENTS: missing Stage 3 view/limit operations or lingering retired
// `aspath`/`detail` filters.
func TestRibDeclaresTheWordsItsReadersAccept(t *testing.T) {
	filters := command.PipeFiltersForCommand(cmdRibShow)
	byName := make(map[string]command.PipeFilter, len(filters))
	for _, f := range filters {
		byName[f.Name] = f
	}
	limitFilter, ok := byName[pipeOpLimit]
	require.True(t, ok, "%s must declare %s", cmdRibShow, pipeOpLimit)
	assert.Equal(t, command.ArgText, limitFilter.Argument)
	assert.ElementsMatch(t, []string{
		fieldPeer, "asn", fieldFamily, fieldPrefix, "exact", "covering", "longest-match",
		"path", "regexp", fieldCommunities, "community-list", "as-path-list", "protocol",
	}, limitFilter.Keys)

	routes := declaredNames(cmdRibShow)
	for _, name := range []string{
		pipeOpSent, pipeOpSentReceived, pipeOpBest, pipeOpReason,
		pipeOpAdjRIBIn, pipeOpPrePolicy, pipeOpStatus, pipeOpSummary,
		pipeOpRecursive, pipeOpDepth,
	} {
		assert.Contains(t, routes, name, "%s does not declare %s", cmdRibShow, name)
	}
	for _, retired := range []string{
		"aspath", "detail", fieldFamily, fieldPrefix, "exact", "covering", "longest-match",
		"path", "regexp", fieldCommunities, "community-list", "as-path-list",
	} {
		assert.NotContains(t, routes, retired, "%s must not declare retired operation %s", cmdRibShow, retired)
	}
}

// TestProtocolRibDeclaresItsOwnSet verifies that protocol filtering lives under
// `show bgp rib | limit protocol` and the retired `show bgp rib protocol` path
// declares no separate pipe operation set.
//
// VALIDATES: Stage 3 AC-5 retirement of `show bgp rib protocol` into
// `show bgp rib | limit protocol`.
// PREVENTS: a lingering separate `show bgp rib protocol` pipe declaration or a
// missing `protocol` key under `show bgp rib | limit`.
func TestProtocolRibDeclaresItsOwnSet(t *testing.T) {
	assert.Empty(t, declaredNames("show bgp rib protocol"), "retired show bgp rib protocol must declare no pipe operation")
	assert.Empty(t, declaredNames(cmdRibRPF), "%s must not inherit RIB route operations", cmdRibRPF)

	filters := command.PipeFiltersForCommand(cmdRibShow)
	var limitKeys []string
	for _, f := range filters {
		if f.Name == pipeOpLimit {
			limitKeys = f.Keys
			break
		}
	}
	require.NotEmpty(t, limitKeys, "%s must declare keyed %s", cmdRibShow, pipeOpLimit)
	assert.Contains(t, limitKeys, "protocol", "%s | %s must include the protocol key", cmdRibShow, pipeOpLimit)
}

// protocolDispatcher registers unified `show bgp rib` with a handler that
// records the declared PipeOperations it received.
func protocolDispatcher(t *testing.T) (*pluginserver.Dispatcher, *bool, *[]command.PipeOperation) {
	t.Helper()

	called := false
	var declared []command.PipeOperation
	handler := func(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		called = true
		declared = validated.PipeOperations()
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"count": 0}}, nil
	}
	d := pluginserver.NewDispatcher()
	if err := d.RegisterWithOptions(cmdRibShow, handler, "under test", pluginserver.RegisterOptions{}); err != nil {
		t.Fatal(err)
	}
	return d, &called, &declared
}

// TestProtocolRibRefusesScopeOperation verifies that retired bare filters
// (`aspath`, `detail`, bare `peer`, bare `family`) on `show bgp rib` refuse
// before the handler runs, that the retired subpaths `protocol <protocol>` and
// `best status` are refused through the real dispatch with their pipe
// replacement, and that a lone `status` or `best` runs as its view.
//
// VALIDATES: Stage 3 AC-5 dispatch refusal of retired filters and retired
// paths, and the view-word rewrite (AC-9), through Dispatcher.Dispatch.
// PREVENTS: retired bare filters or retired subcommands reaching the RIB
// handler or failing without naming their Stage 3 pipe replacement, and a
// view word reaching the handler as a word.
func TestProtocolRibRefusesScopeOperation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input string
		badOp string
	}{
		{"aspath", cmdRibShow + " | aspath 65001", "aspath"},
		{"detail", cmdRibShow + " | detail", "detail"},
		{"bare_peer", cmdRibShow + " | peer 192.0.2.1", fieldPeer},
		{"bare_family", cmdRibShow + " | family ipv4/unicast", fieldFamily},
	} {
		t.Run("filter_"+tc.name, func(t *testing.T) {
			d, called, _ := protocolDispatcher(t)

			_, err := d.Dispatch(&pluginserver.CommandContext{}, tc.input)
			require.Error(t, err, "retired filter %s was accepted", tc.badOp)
			assert.Contains(t, err.Error(), tc.badOp, "the refusal does not name the operation")
			assert.Contains(t, err.Error(), "valid:", "the refusal does not name the valid set")
			assert.Contains(t, err.Error(), pipeOpLimit, "the valid set does not hold limit")
			assert.False(t, *called, "the handler ran on a refused filter")
		})
	}

	// A former path is refused by the dispatcher's line reader before the
	// handler runs: two words the command does not take, and a view word typed
	// inside a longer line, whose fix pipes it.
	for _, tc := range []struct {
		name    string
		input   string
		wantFix string
	}{
		{"protocol", cmdRibShow + " protocol " + tailTestProtocol, ""},
		{"best_status", cmdRibShow + " best status", "show bgp rib | best | status"},
	} {
		t.Run("retired_"+tc.name, func(t *testing.T) {
			d, called, _ := protocolDispatcher(t)
			resp, err := d.Dispatch(&pluginserver.CommandContext{}, tc.input)
			require.Error(t, err, "retired path %q was accepted", tc.input)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			var oe *opererr.Error
			require.True(t, errors.As(err, &oe), "retired path refusal must be an opererr")
			assert.NotEmpty(t, oe.Problem())
			assert.NotEmpty(t, oe.Fix())
			if tc.wantFix != "" {
				assert.Equal(t, tc.wantFix, oe.Fix())
			}
			assert.False(t, *called, "the handler ran on a retired path")
		})
	}

	// A lone view word is no longer retired: the line reader runs it as its
	// view, so the handler receives the view as a declared operation and
	// never a word (AC-9, the view-word row of commands.md).
	for _, view := range []string{pipeOpStatus, pipeOpBest} {
		t.Run("view_"+view, func(t *testing.T) {
			d, called, declared := protocolDispatcher(t)
			_, err := d.Dispatch(&pluginserver.CommandContext{}, cmdRibShow+" "+view)
			require.NoError(t, err)
			require.True(t, *called, "the view word did not reach the handler as its view")
			want := []command.PipeOperation{{Name: view}}
			assert.True(t, slices.EqualFunc(*declared, want, samePipeOperation),
				"the handler received %v, want %v", *declared, want)
		})
	}
}

// TestProtocolRibHandsItsOperationsToTheHandler is the positive case beside the
// refusal: `show bgp rib | limit protocol <protocol> | limit peer 192.0.2.1 |
// count` delivers its declared PipeOperations to the handler in the exact
// order typed. The protocol is the one this test binary registers
// (tailTestProtocol): the route-protocol kind judges the value, and `bmp` is
// registered by bgp-rib, which this package does not link.
func TestProtocolRibHandsItsOperationsToTheHandler(t *testing.T) {
	d, called, declared := protocolDispatcher(t)

	resp, err := d.Dispatch(&pluginserver.CommandContext{},
		cmdRibShow+" | limit protocol "+tailTestProtocol+" | limit peer 192.0.2.1 | count")
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.True(t, *called, "the handler did not run")
	want := []command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{"protocol", tailTestProtocol}},
		{Name: pipeOpLimit, Args: []string{fieldPeer, "192.0.2.1"}},
		{Name: pipeOpCount},
	}
	assert.True(t, slices.EqualFunc(*declared, want, samePipeOperation),
		"the handler received %v, want %v", *declared, want)
}
