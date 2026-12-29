// Design: docs/architecture/plugin/rib-storage-design.md -- the pending desired store and which attached community raises the level
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3, a stale route and LLGR_STALE on a route that is further advertised
// Related: rib_replay_pending.go -- markPendingOwnerStaleLocked and attachPendingOwnerCommunityLocked
// Related: rib_commands.go -- markStaleCommand
// Related: rib_commands_community.go -- attachCommunityCommand
// Related: rfc9494_pending_desired_llgr_test.go -- the source commands over the same store, and the fixture

package rib

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
)

// operatorMarkPending runs the operator's mark-stale on the source's address.
func operatorMarkPending(t *testing.T, r *RIBManager, levelAndFamily ...string) {
	t.Helper()
	args := append([]string{attachLevelAddress.String(), "0"}, levelAndFamily...)
	status, _, err := r.handleCommand("request bgp rib mark-stale", "*", args)
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
}

// operatorAttachPending runs the operator's attach-community on the source's address.
func operatorAttachPending(t *testing.T, r *RIBManager, community string) {
	t.Helper()
	status, _, err := r.handleCommand("request bgp rib attach-community", "*",
		[]string{attachLevelAddress.String(), "ipv4/unicast", community})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
}

// TestOperatorMarkReachesPolicyWithheldRoute withdraws a route from a neighbor
// by export policy, has the operator mark its source stale at level 2 and attach
// LLGR_STALE, and then lets policy permit the route.
//
// VALIDATES: RFC 9494 Section 4.3 on the two operator commands: the restore
// offers the route at stale level 2 with LLGR_STALE, as a sent copy has them.
// PREVENTS: a route policy held back leaving as a fresh one to a neighbor
// without LLGR, because only the source commands reached the pending row.
//
// RFC naming: untagged -- the engine is a stub, so the test shows what bgp-rib offers and not what a neighbor receives.
func TestOperatorMarkReachesPolicyWithheldRoute(t *testing.T) {
	restores := map[string]func(t *testing.T, r *RIBManager){
		"route-refresh": refreshPendingLLGR,
		"clear-out-excluding-owner": func(t *testing.T, r *RIBManager) {
			t.Helper()
			status, _, err := r.handleCommand("clear bgp rib out-excluding-owner", "*", []string{"owner", "999", "family", "ipv4/unicast"})
			require.NoError(t, err)
			require.Equal(t, statusDone, status)
		},
	}
	for name, restore := range restores {
		t.Run(name, func(t *testing.T) {
			r, pk := pendingLLGRRIB(t)
			offers := pendingLLGREngine(t, r)
			operatorMarkPending(t, r, "2")
			operatorAttachPending(t, r, "ffff0006")

			restore(t, r)

			require.Len(t, *offers, 1, "the permitted route is offered once")
			offer := (*offers)[0]
			require.Equal(t, storage.DepreferenceThreshold, offer.Meta[bgptypes.ReplayStaleLevelMeta])
			require.Equal(t, appendAttr(packTestRouteAttrs(&Route{NextHop: "192.0.2.9"}), 8, 0xc0, pendingLLGRCommunity),
				pendingLLGROffered(t, offer), "the restore offers LLGR_STALE")
			restored, present := r.ribOut.Get(pendingLLGRDestination, family.IPv4Unicast, pk.entry.key)
			require.True(t, present, "the committed restore is a sent copy")
			require.Equal(t, storage.DepreferenceThreshold, restored.StaleLevel)
		})
	}

	// mark-stale alone: the level is what makes llgr-egress judge the route.
	t.Run("mark-alone", func(t *testing.T) {
		r, _ := pendingLLGRRIB(t)
		offers := pendingLLGREngine(t, r)
		operatorMarkPending(t, r, "2")

		refreshPendingLLGR(t, r)

		require.Len(t, *offers, 1)
		require.Equal(t, storage.DepreferenceThreshold, (*offers)[0].Meta[bgptypes.ReplayStaleLevelMeta])
	})
}

// TestOperatorMarkPendingScope checks which pending rows the operator commands
// change: every connection of each owner at the address, in the family named.
//
// VALIDATES: the owner-wide form of the pending-row helpers.
// PREVENTS: a command that changes another neighbor's row, a fresh row or a
// family it did not name, and one that reports a missed row as done.
//
// RFC naming: untagged -- it judges the scope of two commands, which the RFC does not define.
func TestOperatorMarkPendingScope(t *testing.T) {
	t.Run("owner-and-connection", func(t *testing.T) {
		r, pk := pendingLLGRRIB(t)
		held, present := r.ribOut.Get(attachLevelDestination, family.IPv4Unicast, attachLevelSentKey(attachLevelStale))
		require.True(t, present)
		held.StaleLevel = 1
		otherOwner, otherConnection := held, held
		otherOwner.SourceOwner = attachLevelCompetitor
		otherConnection.SourceConnectionID = attachLevelConnection - 1
		foreign := storePendingLLGR(t, r, attachLevelSentKey(62), otherOwner)
		earlier := storePendingLLGR(t, r, attachLevelSentKey(63), otherConnection)

		operatorMarkPending(t, r, "2")
		operatorAttachPending(t, r, "ffff0006")

		for _, own := range []replayPendingKey{pk, earlier} {
			level, input := pendingLLGRRow(t, r, own)
			require.Equal(t, storage.DepreferenceThreshold, level, "%s", own.entry.key.Prefix)
			require.Contains(t, string(input), string(pendingLLGRCommunity), "%s", own.entry.key.Prefix)
		}
		level, input := pendingLLGRRow(t, r, foreign)
		require.Equal(t, uint8(1), level, "another neighbor's row keeps its level")
		require.NotContains(t, string(input), string(pendingLLGRCommunity))
	})

	t.Run("family", func(t *testing.T) {
		r, pk := pendingLLGRRIB(t)
		operatorMarkPending(t, r, "2", "ipv6/unicast")
		level, _ := pendingLLGRRow(t, r, pk)
		require.Equal(t, storage.StaleLevelFresh, level, "another family's mark leaves the row")
		operatorMarkPending(t, r, "2", "ipv4/unicast")
		level, _ = pendingLLGRRow(t, r, pk)
		require.Equal(t, storage.DepreferenceThreshold, level)
	})

	t.Run("each-command", func(t *testing.T) {
		r, pk := pendingLLGRRIB(t)
		plain := packTestRouteAttrs(&Route{NextHop: "192.0.2.9"})

		operatorAttachPending(t, r, "ffff0006")
		level, input := pendingLLGRRow(t, r, pk)
		require.Equal(t, storage.StaleLevelFresh, level, "a fresh row is skipped")
		require.Equal(t, plain, input)

		operatorMarkPending(t, r, "1")
		operatorAttachPending(t, r, "fde80064")
		level, input = pendingLLGRRow(t, r, pk)
		require.Equal(t, uint8(1), level, "an ordinary community leaves the level")
		require.Equal(t, appendAttr(plain, 8, 0xc0, []byte{0xfd, 0xe8, 0x00, 0x64}), input)

		operatorAttachPending(t, r, "ffff0006")
		level, _ = pendingLLGRRow(t, r, pk)
		require.Equal(t, storage.DepreferenceThreshold, level, "LLGR_STALE raises the level")
	})

	t.Run("refused", func(t *testing.T) {
		r, pk := pendingLLGRRIB(t)
		operatorMarkPending(t, r, "1")
		replacePendingLLGRInput(t, r, pk, unwalkableSentAttrs())

		status, _, err := r.handleCommand("request bgp rib attach-community", "*",
			[]string{attachLevelAddress.String(), "ipv4/unicast", "ffff0006"})

		require.Equal(t, statusError, status)
		refusal, isOperatorError := errors.AsType[*opererr.Error](err)
		require.True(t, isOperatorError, "the refusal is an operator error: %v", err)
		require.Contains(t, refusal.Problem(), "0 received, 1 sent to neighbors")
	})
}
