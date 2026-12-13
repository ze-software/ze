// Design: docs/architecture/config/transaction-protocol.md -- projected sections.
// Related: reload_compensation.go -- forward and reverse section selection.

package server

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	unrelatedGroup  = "unrelated"
	clearRoot       = "clear"
	sameRoot        = "same"
	secondRoot      = "second"
	projectionOwner = "guard"
	activePrefix    = "192.0.2.7/32"
	nextPrefix      = "2001:db8::/64"
)

func guardSnapshot(prefix string) map[string]any {
	return map[string]any{
		startupProjectedRoot: map[string]any{"allow": "@noc"},
		"policy": map[string]any{"address-group": map[string]any{
			"noc": map[string]any{"cidr": []string{prefix}},
		}},
		secondRoot: map[string]any{"value": "old"},
	}
}

func guardGroups(t *testing.T, snapshot map[string]any) map[string]any {
	t.Helper()
	policy, ok := snapshot["policy"].(map[string]any)
	require.True(t, ok)
	groups, ok := policy["address-group"].(map[string]any)
	require.True(t, ok)
	return groups
}

func requireProjectedReload(t *testing.T, responder *mockPluginResponder, calls int, want string) {
	t.Helper()
	responder.mu.Lock()
	defer responder.mu.Unlock()
	require.Equal(t, calls, responder.verifyCalls)
	require.Equal(t, calls, responder.applyCalls)
	require.NotEmpty(t, responder.verifySections)
	require.NotEmpty(t, responder.applySections)
	verify := responder.verifySections[0]
	apply := responder.applySections[0]
	require.Equal(t, startupProjectedRoot, verify.Root)
	require.Equal(t, verify.Root, apply.Root)
	if want == "[]" {
		require.Equal(t, want, verify.Resolved)
	} else {
		require.Contains(t, verify.Resolved, want)
	}
	require.Equal(t, verify.Resolved, apply.Resolved)
}

// VALIDATES: Each endpoint sees one effective change per affected root.
// PREVENTS: Sending the dependency itself or enrolling a different reader of the same root.
func TestExternalProjectionTransition(t *testing.T) {
	schema := startupProjectionSchema(t, projectionOwner)
	for _, change := range []string{"group", secondRoot, sameRoot, clearRoot, unrelatedGroup} {
		t.Run(change, func(t *testing.T) {
			plugins := []pluginDef{
				{name: projectionOwner, roots: []string{startupProjectedRoot, secondRoot}},
				{name: "observer", roots: []string{startupProjectedRoot}},
			}
			s := newTestReloadServer(t, &mockReloadReactor{tree: guardSnapshot(activePrefix)}, plugins)
			ctx, finish := s.newReloadAcceptance(t.Context(), schema, nil)
			defer finish(false) //nolint:errcheck // Cleanup on assertion failure.
			next := guardSnapshot(nextPrefix)
			want := nextPrefix
			switch change {
			case secondRoot:
				next[secondRoot] = map[string]any{"value": "new"}
			case sameRoot:
				next[startupProjectedRoot] = map[string]any{"allow": "192.0.2.9/32"}
				want = "192.0.2.9/32"
			case clearRoot:
				delete(next, startupProjectedRoot)
				want = "[]"
			case unrelatedGroup:
				next = guardSnapshot(activePrefix)
				guardGroups(t, next)["other"] = map[string]any{"cidr": []string{nextPrefix}}
			}
			require.NoError(t, s.ReloadConfig(ctx, next))
			require.NoError(t, finish(true))
			owner, observer := plugins[0].responder, plugins[1].responder
			switch change {
			case sameRoot, clearRoot:
				observer.mu.Lock()
				defer observer.mu.Unlock()
				require.Len(t, observer.applySections, 1)
				require.Empty(t, observer.applySections[0].Resolved)
			default:
				require.Zero(t, observer.getVerifyCalls())
				require.Zero(t, observer.getApplyCalls())
			}
			if change == unrelatedGroup {
				require.Zero(t, owner.getVerifyCalls())
				require.Zero(t, owner.getApplyCalls())
				return
			}
			requireProjectedReload(t, owner, 1, want)
			owner.mu.Lock()
			defer owner.mu.Unlock()
			if change == secondRoot {
				require.Equal(t, []string{startupProjectedRoot, secondRoot}, sectionRoots(owner.verifySections))
				require.Len(t, owner.applySections, 2)
				require.Equal(t, secondRoot, owner.applySections[1].Root)
				require.NotEmpty(t, owner.applySections[1].Changed)
			} else {
				require.Len(t, owner.verifySections, 1)
				require.Len(t, owner.applySections, 1)
			}
			switch change {
			case clearRoot:
				require.Equal(t, "{}", owner.verifySections[0].Data)
				require.NotEmpty(t, owner.applySections[0].Removed)
			case sameRoot:
				require.NotEmpty(t, owner.applySections[0].Changed)
			default:
				require.JSONEq(t, `{"test-guard":{"allow":"@noc"}}`, owner.verifySections[0].Data)
				require.Empty(t, owner.applySections[0].Changed)
				require.Empty(t, owner.applySections[0].Added)
				require.Empty(t, owner.applySections[0].Removed)
			}
		})
	}
}

// VALIDATES: A late rejection sends the original resolution with the original data.
// PREVENTS: Applying the candidate a second time or dropping group-only restoration.
func TestProjectionCompensation(t *testing.T) {
	plugins := []pluginDef{{name: projectionOwner, roots: []string{startupProjectedRoot}}}
	s := newTestReloadServer(t, &mockReloadReactor{tree: guardSnapshot(activePrefix)}, plugins)
	ctx, finish := s.newReloadAcceptance(t.Context(), startupProjectionSchema(t, projectionOwner), nil)
	defer finish(false) //nolint:errcheck // Cleanup on assertion failure.
	require.NoError(t, s.ReloadConfig(ctx, guardSnapshot(nextPrefix)))
	requireProjectedReload(t, plugins[0].responder, 1, nextPrefix)
	require.NoError(t, finish(false))
	requireProjectedReload(t, plugins[0].responder, 2, activePrefix)
}

// VALIDATES: A failed resolution stops the entire reload before plugin callbacks.
// PREVENTS: Applying an unrelated edit when a referenced definition disappeared.
func TestExternalProjectionRefusal(t *testing.T) {
	plugins := []pluginDef{
		{name: projectionOwner, roots: []string{startupProjectedRoot}},
		{name: "other", roots: []string{secondRoot}},
	}
	s := newTestReloadServer(t, &mockReloadReactor{tree: guardSnapshot(activePrefix)}, plugins)
	ctx, finish := s.newReloadAcceptance(t.Context(), startupProjectionSchema(t, projectionOwner), nil)
	defer finish(false) //nolint:errcheck // Cleanup on assertion failure.
	next := guardSnapshot(nextPrefix)
	delete(next, "policy")
	next[secondRoot] = map[string]any{"value": "new"}
	require.ErrorContains(t, s.ReloadConfig(ctx, next), "@noc")
	require.NoError(t, finish(false))
	for _, endpoint := range plugins {
		require.Zero(t, endpoint.responder.getVerifyCalls())
		require.Zero(t, endpoint.responder.getApplyCalls())
	}
}

// VALIDATES: A projection-only participant can refuse verify or trigger apply rollback.
// PREVENTS: Publishing a changed group after its consumer refused the new answers.
func TestExternalProjectionRejection(t *testing.T) {
	schema := startupProjectionSchema(t, projectionOwner)
	for _, phase := range []string{"verify", "apply"} {
		t.Run(phase, func(t *testing.T) {
			const failure = "guard refused replacement"
			plugins := []pluginDef{{name: projectionOwner, roots: []string{startupProjectedRoot}}}
			if phase == "verify" {
				plugins[0].verifyResp = &rpc.ConfigVerifyOutput{Status: rpc.StatusError, Error: failure}
			} else {
				plugins[0].applyResp = &rpc.ConfigApplyOutput{Status: rpc.StatusError, Error: failure}
			}
			reactor := &mockReloadReactor{tree: guardSnapshot(activePrefix)}
			s := newTestReloadServer(t, reactor, plugins)
			ctx, finish := s.newReloadAcceptance(t.Context(), schema, nil)
			defer finish(false) //nolint:errcheck // Cleanup on assertion failure.
			require.ErrorContains(t, s.ReloadConfig(ctx, guardSnapshot(nextPrefix)), failure)
			require.NoError(t, finish(false))
			reactor.mu.Lock()
			defer reactor.mu.Unlock()
			require.Nil(t, reactor.setTree)
			owner := plugins[0].responder
			require.Equal(t, 1, owner.getVerifyCalls())
			if phase == "verify" {
				require.Zero(t, owner.getApplyCalls())
				return
			}
			requireProjectedReload(t, owner, 1, nextPrefix)
			require.Equal(t, 1, owner.getRollbackCalls())
		})
	}
}

// VALIDATES: A polarity-only change replaces the represented family and is reversible.
// PREVENTS: Treating an inverted full family as absent or adding the missing family.
func TestExternalGroupInversion(t *testing.T) {
	schema := startupProjectionSchema(t, projectionOwner)
	for _, tc := range []struct {
		prefix, complement string
	}{
		{"0.0.0.0/1", `["128.0.0.0/1"]`},
		{"0.0.0.0/0", "[]"},
	} {
		t.Run(tc.prefix, func(t *testing.T) {
			plugins := []pluginDef{{name: projectionOwner, roots: []string{startupProjectedRoot}}}
			s := newTestReloadServer(t, &mockReloadReactor{tree: guardSnapshot(tc.prefix)}, plugins)
			ctx, finish := s.newReloadAcceptance(t.Context(), schema, nil)
			defer finish(false) //nolint:errcheck // Cleanup on assertion failure.
			next := guardSnapshot(tc.prefix)
			noc, ok := guardGroups(t, next)["noc"].(map[string]any)
			require.True(t, ok)
			noc["invert"] = "yes"
			require.NoError(t, s.ReloadConfig(ctx, next))
			owner := plugins[0].responder
			requireProjectedReload(t, owner, 1, `"ipv4":`+tc.complement)
			requireProjectedReload(t, owner, 1, `"ipv6":[]`)
			requireProjectedReload(t, owner, 1, `"inverted":true`)
			requireProjectedReload(t, owner, 1, `"has-ipv4":true`)
			requireProjectedReload(t, owner, 1, `"has-ipv6":false`)
			require.NoError(t, finish(false))
			requireProjectedReload(t, owner, 2, tc.prefix)
			requireProjectedReload(t, owner, 2, `"inverted":false`)
		})
	}
}
