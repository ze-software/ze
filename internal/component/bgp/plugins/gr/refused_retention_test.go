// Design: docs/guide/graceful-restart.md -- what bgp-gr does when bgp-rib refuses a retention.
// Related: gr.go -- retainPeerFamilies, dropRefusedRetention and emitRetention.
// Related: retention_event_test.go -- the verdict of a retention that bgp-rib applied.
package gr

import (
	"context"
	"encoding/json"
	"net"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const retainRoutesCommand = "request bgp rib source retain-routes"

// refusedRetention is a bgp-gr whose commands an engine answers. The hooks of the
// other tests of this package cannot refuse a command.
type refusedRetention struct {
	gp       *grPlugin
	refuse   bool     // answer an error to retain-routes
	commands []string // every command sent, in order
	verdicts []retention.Verdict
	cleanups []string // the validation-cleanup payloads
}

func newRefusedRetention(t *testing.T) *refusedRetention {
	t.Helper()
	gp, _, _ := newDoctorTestGRPlugin(t)
	r := &refusedRetention{gp: gp}
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchCommandArgs(func(_ context.Context, command string, _ []string, _ string) (*rpc.DispatchCommandOutput, error) {
		r.commands = append(r.commands, command)
		if r.refuse {
			if command == retainRoutesCommand {
				return &rpc.DispatchCommandOutput{Status: "error", Error: "no lease on that session"}, nil
			}
		}
		return &rpc.DispatchCommandOutput{Status: "done"}, nil
	})
	bridge.SetReady()
	engine, producer := net.Pipe()
	gp.sdk = sdk.NewWithConn("gr-refused-retention", rpc.NewBridgedConn(producer, bridge))
	t.Cleanup(func() {
		require.NoError(t, gp.sdk.Close())
		require.NoError(t, engine.Close())
	})
	gp.emitHook = func(payload string) {
		var verdict retention.Verdict
		require.NoError(t, json.Unmarshal([]byte(payload), &verdict))
		r.verdicts = append(r.verdicts, verdict)
	}
	gp.cleanupHook = func(payload string) { r.cleanups = append(r.cleanups, payload) }
	return r
}

// down ends connection of the fixture's peer with no NOTIFICATION, and answers the
// families of the one verdict that bgp-gr published for it.
func (r *refusedRetention) down(t *testing.T, connection uint64) []string {
	t.Helper()
	r.commands, r.verdicts, r.cleanups = nil, nil, nil
	source := grFixtureSource(t, testPeer, 701, connection)
	if _, sent := r.gp.sentLLGRFamilies[source.owner]; !sent {
		r.gp.recordSentLLGR(source, nil) // The OPEN Ze sent makes the connection the current one.
	}
	r.gp.handleStructuredState(source, rpc.SessionStateDown, rpc.ReasonTCPFailure)
	require.Len(t, r.verdicts, 1, "one verdict per DOWN")
	require.Equal(t, connection, r.verdicts[0].ConnectionID)
	return r.verdicts[0].Families
}

// TestRefusedRetainPublishesEmptyVerdict loses a graceful peer while bgp-rib refuses
// to retain its routes. bgp-rib does so when it holds no lease on the session, when
// it is gone, and when its queued events outlast the time limit of the command.
//
// VALIDATES: AC-27 (x) and AC-31 (d) of the graceful restart defects. After a refused
// retain-routes the verdict names no family, the cycle and its timers are gone, and no
// mark is sent. After an applied one the verdict names the retained families.
// PREVENTS: bgp-rr and bgp-rs keeping routes at a client that nothing ever removes.
func TestRefusedRetainPublishesEmptyVerdict(t *testing.T) {
	t.Run("applied", func(t *testing.T) {
		r := newRefusedRetention(t)
		r.gp.peerCaps[701] = testCap(120, famIPv4)
		require.Equal(t, []string{"ipv4/unicast"}, r.down(t, 41))
		require.Equal(t, []string{retainRoutesCommand, cmdRIBSourceMarkStale}, r.commands)
		require.True(t, r.gp.state.peerActive(grFixtureSource(t, testPeer, 701, 41)))
	})
	t.Run("refused", func(t *testing.T) {
		r := newRefusedRetention(t)
		r.refuse = true
		r.gp.peerCaps[701] = testCap(120, famIPv4)
		require.Empty(t, r.down(t, 41), "the verdict names families that bgp-rib did not retain")
		require.Equal(t, []string{retainRoutesCommand}, r.commands, "a refused retention has nothing to mark")
		require.False(t, r.gp.state.peerActive(grFixtureSource(t, testPeer, 701, 41)), "the cycle outlived its refusal")
	})
	// The first connection's routes are in their long-lived period when the second one
	// is lost. bgp-adj-rib-in keeps them until a cleanup event names that connection.
	t.Run("refused at a second loss", func(t *testing.T) {
		r := newRefusedRetention(t)
		long := func(connection uint64) {
			source := grFixtureSource(t, testPeer, 701, connection)
			gr := testCap(0, famIPv4)
			gr.connectionID = connection
			r.gp.peerCaps[701] = gr
			r.gp.peerLLGRCaps[701] = &llgrPeerCap{connectionID: connection,
				Families: []llgrCapFamily{{Family: family.IPv4Unicast, ForwardState: true, LLST: 600}}}
			declareLocalLLGR(r.gp, source, family.IPv4Unicast)
		}
		long(41)
		require.Equal(t, []string{"ipv4/unicast"}, r.down(t, 41), "control: the first loss is retained")
		long(42)
		r.gp.handleStructuredState(grFixtureSource(t, testPeer, 701, 42), rpc.SessionStateUp, "")
		require.True(t, r.gp.state.peerActive(grFixtureSource(t, testPeer, 701, 41)), "control: the long-lived period goes on after the return")

		r.refuse = true
		require.Empty(t, r.down(t, 42), "the verdict names families that bgp-rib did not retain")
		require.False(t, slices.Contains(r.commands, cmdRIBSourceMarkStale), "a refused retention has nothing to mark: %v", r.commands)
		require.False(t, r.gp.state.peerActive(grFixtureSource(t, testPeer, 701, 42)), "the cycle outlived its refusal")
		want, err := retention.EncodeCleanup(701, 41, testPeer, nil, false)
		require.NoError(t, err)
		require.Equal(t, []string{want}, r.cleanups, "the first connection's rows have no other end")
	})
}
