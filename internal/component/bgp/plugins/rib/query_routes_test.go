// Design: docs/architecture/plugin/rib-storage-design.md — the hidden query-routes command
// Related: rib.go — commandDecls, the declaration of request bgp rib query-routes
// Related: rib_commands.go — cmdShowRIB, registerPipelineCommand
// Related: rib_pipeline.go — scopeKeywords, parsePipelineOperations

package rib

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// declByName returns bgp-rib's declaration of one command, and false when
// bgp-rib declares no command of that name.
func declByName(name string) (found bool, addressFields, examples int) {
	decls := commandDecls()
	for i := range decls {
		if decls[i].Name == name {
			return true, len(decls[i].AddressFields), len(decls[i].Examples)
		}
	}
	return false, 0, 0
}

// TestQueryRoutesHiddenCommandDeclared proves bgp-rib serves BGP's table
// under the hidden plugin command request bgp rib query-routes, answered
// from the declared pipe list, and that the declaration carries no operator
// rendering: a provider line renders by its provider's hidden RPC.
//
// VALIDATES: AC-1 (a), (b) and (d).
// PREVENTS: the table served under a deleted spelling, or the declaration
// keeping the best-peer address field and the show bgp rib examples.
func TestQueryRoutesHiddenCommandDeclared(t *testing.T) {
	assert.Equal(t, "request bgp rib query-routes", cmdShowRIB)

	found, addressFields, examples := declByName(cmdShowRIB)
	require.True(t, found, "bgp-rib declares request bgp rib query-routes")
	assert.Zero(t, addressFields, "the hidden command declares no address field")
	assert.Zero(t, examples, "the hidden command declares no example")

	r := newTestRIBManager(t)
	status, _, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe("count")...)
	require.NoError(t, err)
	assert.Equal(t, statusDone, status, "the pipeline answers under the hidden name")

	module, err := os.ReadFile("yang/ze-rib-api.yang")
	require.NoError(t, err)
	assert.Contains(t, string(module), "rpc query-routes {")
	assert.NotContains(t, string(module), "rpc show {")
}

// TestQueryRoutesDeclaredByRIBAlone proves bgp-rib declares no operator path
// for BGP's table and not the bgp provider's hidden RPC, which bgp-cmd-rib
// registers engine-side.
//
// VALIDATES: AC-1, AC-2: no show bgp rib, show bgp rib rpf or provider-query
// declaration in bgp-rib.
// PREVENTS: two declarations of one command name across the two plugins.
func TestQueryRoutesDeclaredByRIBAlone(t *testing.T) {
	for _, name := range []string{"show bgp rib", "show bgp rib rpf", "request bgp rib provider-query"} {
		found, _, _ := declByName(name)
		assert.False(t, found, "bgp-rib declares %q", name)
	}
}

// TestRPFLookupGone proves bgp-rib no longer answers the RPF lookup: the
// longest match in the system Loc-RIB is sysrib's show rib rpf.
//
// VALIDATES: AC-7, no show bgp rib rpf entry in bgp-rib's dispatch table.
// PREVENTS: a second RPF producer beside sysrib's.
func TestRPFLookupGone(t *testing.T) {
	r := newTestRIBManager(t)

	status, _, err := r.handleCommand("show bgp rib rpf", "", []string{"ipv4/multicast", "224.1.2.5"})
	assert.Equal(t, statusError, status)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown command")
}

// TestSentScopeWordGone proves advertised is the one scope word for the
// routes sent: sent is no scope, so a sent handed to the hidden command is
// refused, never read as a scope.
//
// VALIDATES: AC-6, bgp-rib's half.
// PREVENTS: a former spelling still answering beside advertised.
func TestSentScopeWordGone(t *testing.T) {
	_, isScope := scopeKeywords["sent"]
	assert.False(t, isScope, "sent is no scope word")

	_, _, _, _, problem := parsePipelineOperations(ribPipe("sent"))
	require.NotEmpty(t, problem, "sent is refused")
	assert.Contains(t, problem, "sent")

	scope, _, _, _, problem := parsePipelineOperations(ribPipe("advertised"))
	require.Empty(t, problem)
	assert.Equal(t, scopeSent, scope)
}

// TestDefaultScopeReceived proves a line that names no scope reads the
// received routes, the whole table included, while the inspection reads and
// a provenance expansion over a lookup walk keep reading the candidates.
//
// VALIDATES: AC-18 (C-9) at parsePipelineOperations.
// PREVENTS: a bare show rib bgp answering the advertised rows too; red before
// the change on the whole-table case, which answered sent-received.
func TestDefaultScopeReceived(t *testing.T) {
	tests := []struct {
		name  string
		words []string
		want  string
	}{
		{"whole table", nil, scopeReceived},
		{"whole table with a filter", []string{"limit", "family", "ipv4/unicast"}, scopeReceived},
		{"lookup walk", []string{"limit", "exact", "192.0.2.0/24"}, scopeReceived},
		{"community-list inspection", []string{"limit", "community-list", "edge"}, scopeCandidates},
		{"as-path-list inspection", []string{"limit", "as-path-list", "edge"}, scopeCandidates},
		{"provenance over a lookup", []string{"limit", "exact", "192.0.2.0/24", "recursive"}, scopeCandidates},
		{"provenance over the whole table", []string{"recursive"}, scopeReceived},
		{"named sent-received", []string{"sent-received"}, scopeSentReceived},
		{"named advertised", []string{"advertised"}, scopeSent},
		{"named received", []string{"received"}, scopeReceived},
	}
	for _, tt := range tests {
		t.Run(strings.ReplaceAll(tt.name, " ", "-"), func(t *testing.T) {
			scope, _, _, _, problem := parsePipelineOperations(ribPipe(tt.words...))
			require.Empty(t, problem)
			assert.Equal(t, tt.want, scope)
		})
	}
}
