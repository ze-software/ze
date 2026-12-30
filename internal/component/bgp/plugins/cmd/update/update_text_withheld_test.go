// Design: docs/architecture/api/commands.md -- the withdrawal answer this test reads
// Related: update_text.go -- handleUpdateText, which turns the reactor's reason into a warning
//
// RFC 4271 Section 4.3 identifies a withdrawn route "in the context of the BGP
// speaker - BGP speaker connection to which it has been previously advertised",
// so the API rail writes no withdrawal to a connection that has advertised
// nothing (reactor.withdrawBatchFromPeers). The reactor reports that as
// route.ErrWithdrawWithheld.
//
// This file pins what the COMMAND does with it. The reactor test proves the
// bytes stay off the wire; nothing proved the operator still reads `done` and
// still learns which peer went unwritten, and an ExaBGP script blocked on that
// answer is the caller who pays for a wrong one.

package update

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/route"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// TestHandleUpdateTextWithheldWithdrawalIsDoneAndNamed drives the answer an
// ExaBGP script reads for the first withdrawal of a session.
//
// The command DID what it asked for: the route the peer never held is not on
// it, and no UPDATE was owed. So the answer is `done` and the script is
// released. A zero UPDATE count with a bare `done` and no reason would be the
// silent no-op this rail must never produce (ai/rules/principles.md), so the
// reason rides on the answer as a warning that names the peer.
//
// VALIDATES: route.ErrWithdrawWithheld from the reactor answers `done`, counts
// the withdrawal, and carries a warning naming the family and the peer (AC-7).
// PREVENTS: the reason being answered as an `error`, which makes an ExaBGP
// script read a failure for a command that did what it asked; and the reason
// being dropped, which is the silent no-op.
func TestHandleUpdateTextWithheldWithdrawalIsDoneAndNamed(t *testing.T) {
	reactor := &mockReactorBatch{
		withdrawError: fmt.Errorf("%w: ipv4/unicast, peers 10.0.0.2", route.ErrWithdrawWithheld),
	}
	ctx := &plugindispatch.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "10.0.0.2",
	}

	resp, err := handleUpdateText(ctx, []string{"nlri", "del", "1.1.0.0/24"})

	require.NoError(t, err, "a withheld withdrawal is not a command failure")
	require.NotNil(t, resp)
	assert.Equal(t, "done", resp.Status, "the script is released, as it is for any other command")

	result, ok := resp.Data.(*plugin.RouteResult)
	require.True(t, ok, "the answer carries the route result the warning rides on")
	assert.Equal(t, uint32(1), result.Withdrawn, "the command took the route back")
	require.Len(t, result.Warnings, 1, "the reason reaches the operator")
	assert.Contains(t, result.Warnings[0], "10.0.0.2", "and it names the peer nothing was written to")
	assert.Contains(t, result.Warnings[0], "withdrawal withheld")
}

// TestHandleUpdateTextHeldForRIBWithdrawalIsDoneAndNamed verifies Item 15 /
// AC-16: a direct withdrawal held back because the RIB's selected route holds
// the prefix on the peer returns `done` with a warning naming the peer, prefix,
// and RIB ownership, never a hard failure and never rewritten into
// route.ErrWithdrawWithheld.
//
// VALIDATES: route.ErrWithdrawHeldForRIB from the reactor answers `done`,
// counts the withdrawal, and preserves its distinct RIB-held warning text.
// PREVENTS: a RIB-held direct withdrawal failing the command or conflating
// route.ErrWithdrawHeldForRIB with route.ErrWithdrawWithheld.
func TestHandleUpdateTextHeldForRIBWithdrawalIsDoneAndNamed(t *testing.T) {
	reactor := &mockReactorBatch{
		withdrawError: fmt.Errorf("%w: ipv4/unicast, peer 10.0.0.2, prefix 1.1.0.0/24", route.ErrWithdrawHeldForRIB),
	}
	ctx := &plugindispatch.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "10.0.0.2",
	}

	resp, err := handleUpdateText(ctx, []string{"nlri", "del", "1.1.0.0/24"})

	require.NoError(t, err, "a RIB-held direct withdrawal is a warning on done, not a command failure")
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	result, ok := resp.Data.(*plugin.RouteResult)
	require.True(t, ok, "the answer carries the route result the warning rides on")
	assert.Equal(t, uint32(1), result.Withdrawn)
	require.Len(t, result.Warnings, 1)
	assert.Contains(t, result.Warnings[0], "10.0.0.2")
	assert.Contains(t, result.Warnings[0], "1.1.0.0/24")
	assert.Contains(t, result.Warnings[0], "RIB's selected route")
	assert.NotContains(t, result.Warnings[0], "withdrawal withheld", "must stay distinct from ErrWithdrawWithheld")
}

// TestHandleUpdateTextStillOwedDepartureIsDoneAndNamed runs the departure command of
// bgp-rr and bgp-rs toward a client that cannot take the withdrawal yet.
//
// VALIDATES: route.ErrWithdrawStillOwed from the reactor answers `done`, counts the
// withdrawal, and carries a warning that names the family and the peer.
// PREVENTS: an error for routes that the engine withdraws by itself. The forwarding
// plugin kept a debt for it, and that debt stopped its work toward every client.
func TestHandleUpdateTextStillOwedDepartureIsDoneAndNamed(t *testing.T) {
	reactor := &mockReactorBatch{
		withdrawError: fmt.Errorf("%w: ipv4/unicast, peers 10.0.0.2", route.ErrWithdrawStillOwed),
	}
	ctx := &plugindispatch.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "10.0.0.2",
		Meta:   map[string]any{"recovery-source": "10.0.0.9", "recovery-source-owner": "7", "recovery-generation": "3"},
	}

	resp, err := handleUpdateText(ctx, []string{"nlri", "del", "1.1.0.0/24"})

	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	result, ok := resp.Data.(*plugin.RouteResult)
	require.True(t, ok)
	assert.Empty(t, result.Failure)
	assert.Equal(t, uint32(1), result.Withdrawn)
	require.Len(t, result.Warnings, 1)
	assert.Contains(t, result.Warnings[0], "withdraw ipv4/unicast: withdrawal not sent yet")
	assert.Contains(t, result.Warnings[0], "10.0.0.2")
}
