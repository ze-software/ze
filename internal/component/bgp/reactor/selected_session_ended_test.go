// Design: docs/architecture/api/process-protocol.md -- the ended-session cause of a selected call.
// Related: reactor_api_selected.go -- selectedDestination and endedByWriter, the producers of that cause.
package reactor

import (
	"bufio"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// selectedEndedCalls submits one route batch and one refresh marker for the
// fixture's captured session, and returns what each answered.
func selectedEndedCalls(t *testing.T, fixture *selectedWriterFixture, input rpc.SelectRefreshInput) map[string]error {
	t.Helper()
	route := fixture.route(t, 1, "192.0.2.79", 0, false)
	fixture.mu.Lock()
	fixture.cut = route.Revision
	fixture.current[string(route.KeyNLRI)] = route.Revision
	fixture.mu.Unlock()
	batch, err := plugin.NewSelectedBatch(rpc.SelectRoutesInput{Destination: input.Destination,
		DestinationSession: input.DestinationSession, Routes: []rpc.SelectedRoute{route}})
	require.NoError(t, err)
	_, routesErr := fixture.api.SelectRoutes(t.Context(), batch, fixture.owner)
	request, err := plugin.NewSelectedRefresh(input)
	require.NoError(t, err)
	_, refreshErr := fixture.api.SelectRefresh(t.Context(), request, fixture.owner)
	return map[string]error{"select-routes": routesErr, "select-refresh": refreshErr}
}

// VALIDATES: both selected operations name the ended-session cause when no
// established session carries the captured token: the session's FSM left
// Established, before and after the peer published that (its DOWN is announced
// after both), the session is gone, or a successor replaced it.
// PREVENTS: a deciding process that cannot tell an ended destination from a
// refusal worth retrying, and waits for a DOWN queued behind its own work.
func TestSelectedCallsNameAnEndedDestinationSession(t *testing.T) {
	for name, end := range map[string]func(*selectedWriterFixture) error{
		"session left Established": func(f *selectedWriterFixture) error {
			return f.peer.session.fsm.Event(fsm.EventManualStop)
		},
		"peer published the end": func(f *selectedWriterFixture) error {
			err := f.peer.session.fsm.Event(fsm.EventManualStop)
			f.peer.state.Store(int32(PeerStateConnecting))
			return err
		},
		"session detached": func(f *selectedWriterFixture) error {
			f.peer.session = nil
			return nil
		},
		"successor took the key": func(f *selectedWriterFixture) error {
			f.peer.session.initialReplay.Store(72)
			return nil
		},
		"a failed write closed the connection": func(f *selectedWriterFixture) error {
			f.peer.session.writeMu.Lock()
			defer f.peer.session.writeMu.Unlock()
			f.peer.session.retireWrite(errInjectedWrite)
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			fixture, input := selectedRefreshFixture(t)
			require.NoError(t, end(fixture))
			for operation, err := range selectedEndedCalls(t, fixture, input) {
				require.ErrorIs(t, err, rpc.ErrSelectedSessionEnded, operation)
				require.ErrorIs(t, err, rpc.ErrTargetSessionRetired, operation)
			}
			require.Empty(t, fixture.conn.written())
		})
	}
}

// brokenPipeWriter fails every write, as a socket the peer closed does.
type brokenPipeWriter struct{}

func (brokenPipeWriter) Write([]byte) (int, error) { return 0, syscall.EPIPE }

// VALIDATES: the selected call whose own write loses the connection answers the
// ended-session cause, with the write's error beside it, while the session's FSM
// still reads Established.
// PREVENTS: an announcement refused because the peer closed its session as the
// route was being written. The deciding process read the plain write error as a
// refusal of the route, instead of passing over a session that holds nothing.
func TestSelectedCallThatLosesTheConnectionNamesTheEndedSession(t *testing.T) {
	t.Run("select-routes", func(t *testing.T) {
		fixture, input := selectedRefreshFixture(t)
		fixture.peer.session.bufWriter = bufio.NewWriter(brokenPipeWriter{})
		answers := selectedEndedCalls(t, fixture, input)
		require.Equal(t, fsm.StateEstablished, fixture.peer.session.fsm.State())
		require.ErrorIs(t, answers["select-routes"], syscall.EPIPE)
		require.ErrorIs(t, answers["select-routes"], rpc.ErrSelectedSessionEnded)
	})
	t.Run("select-refresh", func(t *testing.T) {
		fixture, input := selectedRefreshFixture(t)
		fixture.peer.session.bufWriter = bufio.NewWriter(brokenPipeWriter{})
		request, err := plugin.NewSelectedRefresh(input)
		require.NoError(t, err)
		_, err = fixture.api.SelectRefresh(t.Context(), request, fixture.owner)
		require.Equal(t, fsm.StateEstablished, fixture.peer.session.fsm.State())
		require.ErrorIs(t, err, syscall.EPIPE)
		require.ErrorIs(t, err, rpc.ErrSelectedSessionEnded)
	})
}

// VALIDATES: a peer state other than Established refuses both operations without
// the ended-session cause while the matched session's own FSM is Established.
// PREVENTS: the peer's state standing in for the session's. A teardown moves the
// peer to Connecting before its session's FSM leaves Established
// (Peer.runQueuedTeardown), and an ended-session cause given in between would
// release the sources of routes the session still holds.
func TestSelectedCallsDoNotCallAnEstablishedSessionEndedByPeerState(t *testing.T) {
	fixture, input := selectedRefreshFixture(t)
	fixture.peer.state.Store(int32(PeerStateConnecting))
	require.Equal(t, fsm.StateEstablished, fixture.peer.session.fsm.State())
	for operation, err := range selectedEndedCalls(t, fixture, input) {
		require.ErrorIs(t, err, errAdjOutSession, operation)
		require.NotErrorIs(t, err, rpc.ErrSelectedSessionEnded, operation)
	}
	require.Empty(t, fixture.conn.written())
}

// VALIDATES: a changed owner snapshot refuses both operations without the
// ended-session cause, because the captured session is still established.
// PREVENTS: a reload that republishes the snapshot retiring the deciding
// process's worker for a live session, whose later routes would never be sent.
func TestSelectedCallsDoNotCallAChangedOwnerSnapshotEnded(t *testing.T) {
	fixture, input := selectedRefreshFixture(t)
	fixture.peer.selectedOwnerSnapshot().session = &Session{}
	for operation, err := range selectedEndedCalls(t, fixture, input) {
		require.ErrorIs(t, err, errAdjOutSession, operation)
		require.NotErrorIs(t, err, rpc.ErrSelectedSessionEnded, operation)
	}
	require.Empty(t, fixture.conn.written())
}
