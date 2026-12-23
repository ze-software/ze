package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
)

// sharedRouterIDReactor builds a reactor under the given policy, over an empty
// report bus.
func sharedRouterIDReactor(t *testing.T, policy SharedRouterIDPolicy) *Reactor {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	r := New(&Config{SharedRouterID: policy})
	r.eventDispatcher = nil
	return r
}

// sharedRouterIDWarnings returns the peers the bus holds a shared router-id
// warning for.
func sharedRouterIDWarnings(t *testing.T) []string {
	t.Helper()
	var peers []string
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Code == codeDoctorBGPRouterIDShared {
			peers = append(peers, warnings[i].Subject)
		}
	}
	return peers
}

// TestSharedRouterIDDefaultAcceptsAndWarns verifies what Ze does when the
// configuration does not say whether two peers of one AS may share a router-id.
//
// VALIDATES: a zero Config accepts the second peer, and raises one warning that
// names both peers, the AS, the router-id and the fix. The same router-id in
// another AS raises none.
// PREVENTS: the old default, which refused one router's IPv6 session because
// its IPv4 session was up.
func TestSharedRouterIDDefaultAcceptsAndWarns(t *testing.T) {
	r := sharedRouterIDReactor(t, (&Config{}).SharedRouterID)

	_, err := claimPeer(t, r, "192.0.2.1", 65001, 0x01020304)
	require.NoError(t, err)
	_, err = claimPeer(t, r, "192.0.2.3", 65002, 0x01020304)
	require.NoError(t, err)
	require.Empty(t, sharedRouterIDWarnings(t), "one peer per AS shares nothing")

	_, err = claimPeer(t, r, "192.0.2.2", 65001, 0x01020304)
	require.NoError(t, err, "the default must accept the second session")

	warnings := report.Warnings()
	require.Len(t, warnings, 1)
	require.Equal(t, codeDoctorBGPRouterIDShared, warnings[0].Code)
	require.Equal(t, "192.0.2.2", warnings[0].Subject)
	require.Equal(t, fixSharedRouterID, warnings[0].Fix)
	require.Equal(t, map[string]any{
		"router-id": "1.2.3.4", "other-peer": "192.0.2.1", "peer-as": uint32(65001),
	}, warnings[0].Detail)
}

// TestSharedRouterIDExplicitPoliciesDoNotWarn verifies that both explicit
// values are an answer, so neither leaves a warning.
//
// VALIDATES: true accepts the second peer, false refuses it, and the bus stays
// empty under both.
// PREVENTS: a warning whose fix the operator already applied.
func TestSharedRouterIDExplicitPoliciesDoNotWarn(t *testing.T) {
	for _, policy := range []SharedRouterIDPolicy{SharedRouterIDAccept, SharedRouterIDRefuse} {
		r := sharedRouterIDReactor(t, policy)
		_, err := claimPeer(t, r, "192.0.2.1", 65001, 0x01020304)
		require.NoError(t, err)

		_, err = claimPeer(t, r, "192.0.2.2", 65001, 0x01020304)
		if policy == SharedRouterIDAccept {
			require.NoError(t, err)
		} else {
			var conflict *routerIDConflictError
			require.ErrorAs(t, err, &conflict)
		}
		require.Empty(t, sharedRouterIDWarnings(t), "policy %d", policy)
	}
}

// TestSharedRouterIDWarningEndsWithTheSession verifies when the warning clears.
//
// VALIDATES: ending the first holder leaves the second peer's warning, and
// ending the second peer clears it, through both release paths.
// PREVENTS: a warning about a session that no longer exists.
func TestSharedRouterIDWarningEndsWithTheSession(t *testing.T) {
	releases := map[string]func(*Peer){
		"session": func(p *Peer) { p.releaseSessionRouterIDClaim(p.currentSession()) },
		"peer":    (*Peer).releaseRouterIDClaim,
	}
	for name, release := range releases {
		t.Run(name, func(t *testing.T) {
			r := sharedRouterIDReactor(t, SharedRouterIDUnset)
			first, err := claimPeer(t, r, "192.0.2.1", 65001, 0x01020304)
			require.NoError(t, err)
			second, err := claimPeer(t, r, "192.0.2.2", 65001, 0x01020304)
			require.NoError(t, err)

			release(first)
			require.Equal(t, []string{"192.0.2.2"}, sharedRouterIDWarnings(t))
			owner, held := r.routerIDs.holder(65001, 0x01020304)
			require.True(t, held, "the second peer still holds the router-id")
			require.Same(t, second, owner)

			release(second)
			require.Empty(t, sharedRouterIDWarnings(t))
			_, held = r.routerIDs.holder(65001, 0x01020304)
			require.False(t, held)
		})
	}
}

// TestGlobalsReadSharedRouterID verifies the parser that startup and reload
// both run.
//
// VALIDATES: an absent leaf, true and false are three different policies, and
// any other value is refused with a fix.
// PREVENTS: a value Ze cannot read silently choosing a policy.
func TestGlobalsReadSharedRouterID(t *testing.T) {
	cases := map[string]struct {
		session map[string]any
		want    SharedRouterIDPolicy
	}{
		"absent": {map[string]any{}, SharedRouterIDUnset},
		"true":   {map[string]any{"allow-shared-router-id": "true"}, SharedRouterIDAccept},
		"false":  {map[string]any{"allow-shared-router-id": "false"}, SharedRouterIDRefuse},
	}
	for name, c := range cases {
		globals, err := GlobalsFromTree(map[string]any{"session": c.session})
		require.NoError(t, err, name)
		require.Equal(t, c.want, globals.SharedRouterID, name)
	}

	_, err := GlobalsFromTree(map[string]any{"session": map[string]any{"allow-shared-router-id": "maybe"}})
	require.ErrorContains(t, err, "allow-shared-router-id must be true or false")
	require.ErrorContains(t, err, fixSharedRouterID)
}

// TestReloadAppliesSharedRouterID verifies that a reload changes the policy
// without a restart.
//
// VALIDATES: a reload to true clears the standing warning, a reload to false
// puts the refusing policy in force, a reload that drops the leaf returns to
// the default, and none of them restarts a running peer.
// PREVENTS: a commit that reports success and changes nothing until a restart.
func TestReloadAppliesSharedRouterID(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true, RouterID: 0x01020304, LocalAS: 65000})
	r.SetTreeReloadFunc(testTreeReload(t))
	require.NoError(t, r.Start())
	defer r.Stop()

	adapter := &reactorAPIAdapter{r: r}
	reload := func(value string) {
		tree := routerIDTree(t, "1.2.3.4")
		// The global AS is written every time, so the leaf is the only change.
		session := map[string]any{"asn": map[string]any{"local": "65000"}}
		if value != "" {
			session["allow-shared-router-id"] = value
		}
		tree["session"] = session
		require.NoError(t, adapter.ApplyConfigDiff(configRoot(tree)))
	}
	reload("")
	running := peerByAddr(t, r, "10.0.0.1")
	require.Equal(t, SharedRouterIDUnset, r.sharedRouterIDPolicy())
	running.warnRouterIDShared(running.Settings().Address, 65001, 0x01020304)
	require.Equal(t, []string{"10.0.0.1"}, sharedRouterIDWarnings(t))

	reload("true")
	require.Equal(t, SharedRouterIDAccept, r.sharedRouterIDPolicy())
	require.Empty(t, sharedRouterIDWarnings(t), "the operator answered the warning")

	reload("false")
	require.Equal(t, SharedRouterIDRefuse, r.sharedRouterIDPolicy())

	reload("")
	require.Equal(t, SharedRouterIDUnset, r.sharedRouterIDPolicy())
	require.Same(t, running, peerByAddr(t, r, "10.0.0.1"), "a policy change must not restart a session")
}

// TestSharedRouterIDRefusalSeesPeersAcceptedBefore verifies that peers claim
// under every policy.
//
// VALIDATES: after the policy moves from accept to refuse, a new peer is
// refused against a peer that Ze accepted under the old policy.
// PREVENTS: a policy that skips the claim, which a later refusal cannot see.
func TestSharedRouterIDRefusalSeesPeersAcceptedBefore(t *testing.T) {
	r := newClaimReactor(t, true)
	_, err := claimPeer(t, r, "192.0.2.1", 65001, 0x01020304)
	require.NoError(t, err)

	r.setGlobals(Globals{SharedRouterID: SharedRouterIDRefuse})
	_, err = claimPeer(t, r, "192.0.2.2", 65001, 0x01020304)
	var conflict *routerIDConflictError
	require.ErrorAs(t, err, &conflict)
}
