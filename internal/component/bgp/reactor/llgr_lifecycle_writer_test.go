// Design: docs/architecture/plugin/rib-storage-design.md -- received lifecycle and sent projection.
// Related: peer_ready_producer_test.go -- running RIB SDK and real command dispatcher.
package reactor

import (
	"encoding/json"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/raw" // The RIB's update-route replay dispatches to a command this registers.
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestLLGREORWriterKeepsRefreshedRoute separates received refresh, destination
// write, and asynchronous sent projection. The EOR command is the exact command
// dispatched by GR.handleEOREvent; the running RIB must withdraw only the stale
// path, never the refreshed one. Another source's newer writer receipt remains
// a separate control: an obsolete projection must not authorize its removal.
//
// Production onMessageBatchReceived enqueues independent subscribers without
// joining their handlers. Therefore the RIB can apply a fresh received UPDATE
// before RS has submitted its forward. No socket timing or sleeps choose these
// schedules; every sent event below is a snapshot of the actual final callback.
func TestLLGREORWriterKeepsRefreshedRoute(t *testing.T) {
	for _, schedule := range []string{"before-forward", "before-projection", "after-projection", "other-source", "shared-generation"} {
		t.Run(schedule, func(t *testing.T) {
			const owner = "bgp-rib"
			f := ownershipRailNew(t, nil)
			shared := schedule == "shared-generation"
			beforeForward := schedule == "before-forward" || shared
			if shared {
				ctx := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv4Unicast: true})
				ctxID, err := bgpctx.Registry.Register(ctx)
				require.NoError(t, err)
				f.ctxID = ctxID
				f.destination.sendCtx.Store(ctx)
				f.destination.sendCtxID = ctxID
				f.destination.session.setSendCtxID(ctxID)
				f.destination.session.negotiated = forwardFixtureNegotiation(f.destination)
				f.destination.refreshForwardFacts()
			}
			for _, ingress := range []*Peer{f.source, f.other} {
				addTestPeerBusGrant(ingress.settings, sourceLeaseGrant(owner))
			}
			f.destination.settings.Bus = testBusSelectedDest(owner)
			api, proc := readyProducerServer(t, f.r, owner, routepolicy.PluginName, "bgp-gr")
			// The physical peer predates the server in this fixture. Publish its
			// configured dissemination owner before the first state or writer call.
			f.destination.refreshForwardFacts()
			snapshot := f.destination.selectedOwnerSnapshot()
			require.NotNil(t, snapshot)
			require.NoError(t, snapshot.err)
			require.Equal(t, owner, snapshot.owner.Name())
			gr := api.server.ProcessManager().Get("bgp-gr")
			require.NotNil(t, gr)
			grCommand := func(command string, args ...string) json.RawMessage {
				t.Helper()
				out, err := gr.Bridge().DispatchCommandArgs(t.Context(), command, args, "")
				require.NoError(t, err)
				require.NotNil(t, out)
				defer out.TransportComplete()
				require.Equal(t, rpc.StatusDone, out.Status, out.Error)
				require.Empty(t, out.Error)
				return out.Data
			}
			// Publish the actual physical source actor before its received events.
			// Attached observers acquire source state, never a replay completion.
			sourceUp := func(ingress *Peer, original *Session) {
				captureRecoveryFixtureOrigin(t, ingress, original, f.ctxID)
				require.NoError(t, proc.Bridge().DeliverStructured([]any{&rpc.StructuredEvent{
					PeerAddress: ingress.Settings().Address.String(), PeerOwner: ingress.sourceOwner,
					ConnectionID: original.connectionID, DestinationSession: original.initialReplay.Load(),
					EventType: rpc.EventKindState, State: rpc.SessionStateUp, Reason: rpc.ReasonAttached,
				}}))
			}
			for _, ingress := range []*Peer{f.source, f.other} {
				sourceUp(ingress, ingress.currentSession())
			}
			originalDestination := f.destination.currentSession()
			destinationOwner := f.destination.sourceOwner
			destinationSession := originalDestination.initialReplay.Load()
			f.destination.resetAPISync([]string{owner})
			raiseTestReplayFence(f.destination, owner)
			token := f.destination.initialReplayToken()
			require.NoError(t, proc.Bridge().DeliverStructured([]any{&rpc.StructuredEvent{
				PeerAddress: f.destination.Settings().Address.String(), PeerOwner: destinationOwner,
				ConnectionID: originalDestination.connectionID, DestinationSession: destinationSession,
				EventType: rpc.EventKindState, State: rpc.SessionStateUp, InitialReplay: token,
			}}))
			readyProducerAwait(t, api, token, false)

			// The callback returns immediately, like asynchronous sent delivery.
			// Snapshot owns every borrowed byte before the writer reuses its body.
			type sentResult struct {
				message bgptypes.RawMessage
				err     error
			}
			sent := make(chan sentResult, 16)
			f.r.messageReceiver = &testMessageReceiver{onSent: func(_ plugin.PeerInfo, msg bgptypes.RawMessage) {
				msg.WireUpdate = msg.WireUpdate.Snapshot()
				msg.RawBytes = msg.WireUpdate.Payload()
				msg.Meta = maps.Clone(msg.Meta)
				msg.SentPathSources = slices.Clone(msg.SentPathSources)
				attrs, err := msg.WireUpdate.Attrs()
				msg.AttrsWire = attrs
				sent <- sentResult{message: msg, err: err}
			}}
			f.destination.session.SetMessageCallback(f.r.capturedMessageReceiver)
			deliverSent := func(msg bgptypes.RawMessage) {
				require.NoError(t, proc.Bridge().DeliverStructured([]any{&rpc.StructuredEvent{
					PeerAddress: f.destination.Settings().Address.String(), PeerAS: rpc.RemoteASOf(f.destination.PeerAS()), EventType: rpc.EventKindUpdate,
					Direction: rpc.DirectionSent, MessageID: msg.MessageID, RawMessage: &msg,
					PeerOwner: destinationOwner, ConnectionID: originalDestination.connectionID, DestinationSession: destinationSession,
					SourcePeerStr: msg.SourcePeerStr, SourceID: msg.SourceID, Meta: msg.Meta,
				}}))
			}
			nextSent := func() bgptypes.RawMessage {
				select {
				case result := <-sent:
					require.NoError(t, result.err)
					return result.message
				case <-time.After(5 * time.Second):
					t.Fatal("actual final writer did not publish the expected sent event")
					return bgptypes.RawMessage{}
				}
			}
			drainSent := func() {
				forwardSocketBarrier(t, f.r)
				f.flush(t)
				for {
					select {
					case result := <-sent:
						require.NoError(t, result.err)
						deliverSent(result.message)
					default:
						return
					}
				}
			}
			receive := func(source *Peer, raw []byte, fingerprint byte) *ReceivedUpdate {
				// RFC 4271 Section 4.3: each input carries native NLRIs and MED.
				original := source.currentSession()
				update := f.publish(t, source, f.ctxID, ownershipRailBody(family.IPv4Unicast, false, raw, fingerprint))
				attrs, err := update.WireUpdate.Attrs()
				require.NoError(t, err)
				require.NoError(t, proc.Bridge().DeliverStructured([]any{&rpc.StructuredEvent{
					PeerAddress: source.Settings().Address.String(), PeerAS: rpc.RemoteASOf(source.PeerAS()), EventType: rpc.EventKindUpdate,
					Direction: rpc.DirectionReceived, MessageID: update.WireUpdate.MessageID(),
					PeerOwner: update.SourceOwner, SourceReceipt: update.SourceReceipt, ConnectionID: original.connectionID,
					RawMessage: &bgptypes.RawMessage{WireUpdate: update.WireUpdate, AttrsWire: attrs, MessageID: update.WireUpdate.MessageID(),
						SourceOwner: update.SourceOwner, SourceReceipt: update.SourceReceipt, SourceConnectionID: original.connectionID,
						SourceID: uint32(source.SourceID()), SourcePolicyEpoch: update.SourcePolicyEpoch},
				}}))
				return update
			}
			forward := func(update *ReceivedUpdate) bgptypes.RawMessage {
				require.NoError(t, api.ForwardUpdatesDirect([]uint64{update.WireUpdate.MessageID()},
					[]netip.AddrPort{f.destination.Settings().PeerKey()}, owner, plugin.OperatorSender()))
				forwardSocketBarrier(t, f.r)
				return nextSent()
			}

			freshRaw := []byte{24, 10, 0, 0}
			staleRaw := []byte{24, 10, 0, 2}
			var oldFresh, oldStale bgptypes.RawMessage
			if shared {
				// RFC 7911 Section 3: both received path IDs belong to ONE
				// UPDATE generation; refreshing zero must not preserve stale 17.
				freshRaw = pathsLimitNLRI(0, "10.0.0.0/24")
				staleRaw = pathsLimitNLRI(17, "10.0.0.0/24")
				oldFresh = forward(receive(f.source, append(slices.Clone(freshRaw), staleRaw...), 1))
				oldStale = oldFresh
				deliverSent(oldFresh)
			} else {
				oldFresh = forward(receive(f.source, freshRaw, 1))
				deliverSent(oldFresh)
				oldStale = forward(receive(f.source, staleRaw, 2))
				deliverSent(oldStale)
			}
			initial := ownershipRailRead(t, f.conn.written(), f.destination.sendCtx.Load())
			require.Len(t, initial, 2)
			freshPath, stalePath := initial[0].path, initial[1].path
			require.Equal(t, oldFresh.MessageID, llgrWriterReceipt(t, f, freshRaw, freshPath, f.source))
			require.Equal(t, oldStale.MessageID, llgrWriterReceipt(t, f, staleRaw, stalePath, f.source))

			source := f.source.Settings().Address.String()
			// GR retains and marks the physical source that sent these routes,
			// then readvertises to all other owners. Keep this identity across
			// the reconnect so EOR cannot purge its successor's refreshed route.
			originalOwner := strconv.FormatUint(f.source.sourceOwner, 10)
			originalConnection := strconv.FormatUint(f.source.currentSession().connectionID, 10)
			sourceCommand := func(command string, args ...string) json.RawMessage {
				t.Helper()
				scope := []string{"owner", originalOwner, "connection", originalConnection}
				return grCommand(command, append(scope, args...)...)
			}
			sourceCommand("request bgp rib source retain-routes", "on-down", "families", "ipv4/unicast")
			sourceCommand("request bgp rib source mark-stale", "restart-time", "0", "stale-level", "2", "family", "ipv4/unicast")
			sourceCommand("request bgp rib source attach-community", "family", "ipv4/unicast", "community", "ffff0006")
			grCommand("clear bgp rib out-excluding-owner", "owner", originalOwner, "family", "ipv4/unicast")
			drainSent()
			require.Len(t, ownershipRailRead(t, f.conn.written(), f.destination.sendCtx.Load()), 4)
			// LLGR replay must preserve, not manufacture, logical writer receipts.
			require.Equal(t, oldFresh.MessageID, llgrWriterReceipt(t, f, freshRaw, freshPath, f.source))
			require.Equal(t, oldStale.MessageID, llgrWriterReceipt(t, f, staleRaw, stalePath, f.source))
			baseline := len(f.conn.written())

			// A retained source reconnects without replacing its Peer incarnation.
			f.source.advanceForwardGeneration()
			reconnected := recoveryFixtureSession(t, f.source, f.ctxID)
			sourceUp(f.source, reconnected)
			fresh := receive(f.source, freshRaw, 3)
			var pending []bgptypes.RawMessage
			var freshSent bgptypes.RawMessage
			if !beforeForward {
				freshSent = forward(fresh)
				if schedule == "before-projection" {
					pending = append(pending, freshSent)
				} else {
					deliverSent(freshSent)
				}
			}
			var replacement bgptypes.RawMessage
			if schedule == "other-source" {
				replacement = forward(receive(f.other, staleRaw, 4))
				pending = append(pending, replacement)
			}
			before := llgrWriterReceipt(t, f, freshRaw, freshPath, f.source)
			t.Logf("fresh received=%d; old sent projection=%d; actual fresh writer=%d; stale sent=%d",
				fresh.WireUpdate.MessageID(), oldFresh.MessageID, before, oldStale.MessageID)

			// This is GR.handleEOREvent's real registered command, not a mocked
			// lifecycle callback. Fresh received state is already applied, while
			// forward/projection progress is selected independently above.
			data := sourceCommand("request bgp rib source purge-stale", "family", "ipv4/unicast")
			var result struct {
				Purged     int    `json:"purged"`
				Owner      string `json:"peer-owner"`
				Connection string `json:"connection-id"`
			}
			require.NoError(t, json.Unmarshal(data, &result))
			require.Equal(t, originalOwner, result.Owner)
			require.Equal(t, originalConnection, result.Connection)
			require.Equal(t, 1, result.Purged)
			drainSent()
			rows := llgrWriterRoutes(t, api.server, "received", source)
			require.Len(t, rows, 1)
			require.Equal(t, "10.0.0.0/24", rows[0].Prefix)
			if shared {
				require.True(t, rows[0].Attributes.AddPath)
				require.Zero(t, rows[0].Attributes.PathID)
			}
			require.Zero(t, rows[0].Attributes.StaleLevel)

			// Release delayed work only AFTER the EOR action has reached its
			// actual writer. A later reannouncement cannot excuse a transient
			// forbidden withdrawal of the refreshed prefix.
			if beforeForward {
				freshSent = forward(fresh)
				deliverSent(freshSent)
			}
			for _, msg := range pending {
				deliverSent(msg)
			}
			drainSent()
			wire := ownershipRailRead(t, f.conn.written()[baseline:], f.destination.sendCtx.Load())
			freshAnnounces, freshWithdraws, staleWithdraws := 0, 0, 0
			for _, event := range wire {
				if event.key == initial[0].key && event.path == freshPath {
					if event.withdraw {
						freshWithdraws++
					} else {
						require.Equal(t, byte(3), event.origin)
						freshAnnounces++
					}
				}
				if event.key == initial[1].key && event.path == stalePath && event.withdraw {
					staleWithdraws++
				}
			}
			require.Equal(t, 1, freshAnnounces, "actual refreshed announcement must reach the destination")
			require.Zero(t, freshWithdraws, "EOR must never withdraw a refreshed received path, including before its forward is submitted")
			require.Equal(t, freshSent.MessageID, llgrWriterReceipt(t, f, freshRaw, freshPath, f.source))
			if schedule == "other-source" {
				require.Zero(t, staleWithdraws, "old source cleanup must not remove the newer other-source owner")
				require.Equal(t, replacement.MessageID, llgrWriterReceipt(t, f, staleRaw, stalePath, f.other))
			} else {
				require.Equal(t, 1, staleWithdraws, "the unrefreshed owner must actually be withdrawn, not just deleted from RIB")
				require.Zero(t, llgrWriterReceipt(t, f, staleRaw, stalePath, nil))
			}
			sentRows := llgrWriterRoutes(t, api.server, "advertised", f.destination.Settings().Address.String())
			wantSent := 1
			if schedule == "other-source" {
				wantSent = 2
			}
			require.Len(t, sentRows, wantSent, "delayed feedback must not resurrect the purged sent path")
		})
	}
}

// fixtureRIBCommand runs the fixture's own inspection or setup through the
// operator's command line and returns its answer document, through
// llgrWriterDispatch. The fixture issues it as the operator: no plugin's
// registration declares sending these commands to its own command owner, so
// the bus send gate refuses a plugin identity before the owner is asked
// (checkEngineOpBusSendCLI, plugin/server/bus_op_gate.go).
func fixtureRIBCommand(t *testing.T, srv *pluginserver.Server, command string, args ...string) json.RawMessage {
	t.Helper()
	response, err := llgrWriterDispatch(t, srv, command, args...)
	return llgrWriterAnswer(t, response, err)
}

// llgrWriterDispatch sends the command line an operator types to the entry
// the operator command surfaces call (Dispatcher.Dispatch,
// cmd/ze/hub/main_servers.go), so the line is accounted and authorized before
// its owner is asked, as an operator's is. Dispatcher.ForwardToPlugin is the
// hand-off a builtin makes after that admission and does neither. An argument
// the line grammar would drop, split, quote or pipe is refused rather than
// sent as another command.
func llgrWriterDispatch(t *testing.T, srv *pluginserver.Server, command string, args ...string) (*plugin.Response, error) {
	t.Helper()
	for _, arg := range args {
		require.NotEmpty(t, arg, "an empty argument does not survive the operator's command line")
		require.False(t, strings.ContainsAny(arg, " \t\"'\\|"), "argument %q does not survive the operator's command line", arg)
	}
	line := strings.Join(append([]string{command}, args...), " ")
	return srv.Dispatcher().Dispatch(llgrWriterOperator(t, srv), line)
}

// llgrWriterOperator is the command context of an operator surface.
func llgrWriterOperator(t *testing.T, srv *pluginserver.Server) *plugindispatch.CommandContext {
	t.Helper()
	return &plugindispatch.CommandContext{Server: srv, RequestContext: t.Context(), Sender: plugin.OperatorSender()}
}

// llgrWriterAnswer requires a completed answer and returns its JSON document.
func llgrWriterAnswer(t *testing.T, response *plugin.Response, err error) json.RawMessage {
	t.Helper()
	require.NoError(t, err)
	require.NotNil(t, response)
	defer response.TransportComplete()
	var document json.RawMessage
	if response.Data != nil {
		// Marshaling walks a streamed answer once and publishes its outcome,
		// so the status and error are read only after it.
		document, err = json.Marshal(response.Data)
		require.NoError(t, err)
	}
	require.Equal(t, plugin.StatusDone, response.Status, response.Error)
	require.Empty(t, response.Error)
	return document
}

type llgrWriterRoute struct {
	Prefix     string `json:"prefix"`
	Attributes struct {
		AddPath    bool   `json:"add-path"`
		PathID     uint32 `json:"path-id"`
		StaleLevel uint8  `json:"stale-level"`
	} `json:"attributes"`
}

// llgrWriterRoutes reads one peer's routes through the operator's command line,
// pipe chain included.
func llgrWriterRoutes(t *testing.T, srv *pluginserver.Server, direction, peer string) []llgrWriterRoute {
	t.Helper()
	var result struct {
		Routes []llgrWriterRoute `json:"routes"`
	}
	require.NoError(t, json.Unmarshal(fixtureRIBCommand(t, srv, "show rib bgp | limit peer "+peer+" | "+direction), &result))
	return result.Routes
}

// llgrWriterReceipt reads the actual Session-bound writer table, never the RIB
// projection. A nil source asks for absence, not for an unrestricted owner.
func llgrWriterReceipt(t *testing.T, f *ownershipRailFixture, raw []byte, sentPath uint32, source *Peer) uint64 {
	t.Helper()
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	var path fwdPathKey
	addPath := f.destination.sendCtx.Load().AddPath(family.IPv4Unicast)
	if addPath {
		raw = raw[4:]
	}
	require.NoError(t, fwdPathKeyFor(&path, family.IPv4Unicast, sentPath, raw, false, scratch[:]))
	f.destination.adjOut.mu.Lock()
	defer f.destination.adjOut.mu.Unlock()
	entry := f.destination.adjOut.routes[adjOutKey{path: path, addPath: addPath}]
	if source == nil {
		require.Nil(t, entry)
		return 0
	}
	require.NotNil(t, entry)
	require.Same(t, source, entry.owner.source)
	require.NotZero(t, entry.revision)
	return entry.revision
}
