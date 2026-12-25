// Design: docs/architecture/meta/filter-community.md -- configured named strip sets.
// Related: reactor_notify.go, reactor_api_forward.go -- consuming filter paths.
package reactor

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_community"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Configure the actual plugin through its registered SDK runner, rather than
// substituting a callback that merely returns the operations this test expects.
// The returned transport hands each chain member call to that same plugin
// over its filter-update batch, as the plugin server does for a forked one.
// The engine end is muxed as the plugin server's is (ipc.NewMuxPluginConn):
// a plugin may send its own request before it answers the engine's call, as
// the definition notice a changing configure owes is.
func teConfigureCommunityFilter(t *testing.T) *teCommunityTransport {
	t.Helper()
	engine, pluginConn := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(engine, engine))
	conn := ipc.NewMuxPluginConn(mux)
	done := make(chan int, 1)
	runner := plugin.GetInternalPluginRunner("bgp-filter-community")
	require.NotNil(t, runner)
	go func() { done <- runner(pluginConn) }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	t.Cleanup(func() {
		_ = conn.Close()
		select {
		case <-done:
		case <-ctx.Done():
			t.Error("community plugin did not stop after closing its RPC connection")
		}
		select {
		case <-mux.Done():
		case <-ctx.Done():
			t.Error("the engine end's reader did not stop after closing its RPC connection")
		}
	})
	request, err := conn.ReadRequest(ctx)
	require.NoError(t, err)
	require.Equal(t, rpc.MethodDeclareRegistration, request.Method)
	var declared rpc.DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(request.Params, &declared))
	require.NoError(t, conn.SendResult(ctx, request.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))
	// The strip settings run only where the peer's chain names the member
	// (spec-filter-wire-6-stage-filters D-3, AC-11).
	peer := func(address, direction, strip string) map[string]any {
		chain, member := "import", "bgp-filter-community:ingress"
		if direction == "egress" {
			chain, member = "export", "bgp-filter-community:egress"
		}
		return map[string]any{
			"connection": map[string]any{"remote": map[string]any{"ip": address}},
			"filter": map[string]any{
				direction: map[string]any{"community": map[string]any{"strip": []any{strip}}},
				chain:     map[string]any{"filters": []any{member}},
			},
		}
	}
	cfg := map[string]any{
		"community": map[string]any{"extended": map[string]any{
			"encapsulation": map[string]any{"value": []any{"030c000000000002", "030c000000000008"}},
			"no-match":      map[string]any{"value": []any{"030c000000000009"}},
		}},
		"peer": map[string]any{
			"ingress-remove": peer("192.0.2.1", "ingress", "encapsulation"),
			"ingress-keep":   peer("192.0.2.1", "ingress", "no-match"),
			"egress-remove":  peer("192.0.2.2", "egress", "encapsulation"),
			"egress-keep":    peer("192.0.2.2", "egress", "no-match"),
		},
	}
	encoded, err := json.Marshal(cfg)
	require.NoError(t, err)
	_, err = conn.CallRPC(ctx, "ze-plugin-callback:configure", rpc.ConfigureInput{Sections: []rpc.ConfigSection{{Root: "bgp", Data: string(encoded)}}})
	require.NoError(t, err)
	request, err = conn.ReadRequest(ctx)
	require.NoError(t, err)
	require.Equal(t, "ze-plugin-engine:declare-capabilities", request.Method)
	require.NoError(t, conn.SendOK(ctx, request.ID))
	_, err = conn.CallRPC(ctx, "ze-plugin-callback:share-registry", map[string]any{"commands": []any{}})
	require.NoError(t, err)
	request, err = conn.ReadRequest(ctx)
	require.NoError(t, err)
	require.Equal(t, "ze-plugin-engine:ready", request.Method)
	require.NoError(t, conn.SendOK(ctx, request.ID))
	t.Cleanup(func() { teReconfigureEmpty(ctx, t, conn, mux) })
	return &teCommunityTransport{ctx: ctx, conn: conn, filters: declared.Filters}
}

// teReconfigureEmpty sends the post-ready configure that empties the bgp root,
// and serves the plugin's requests while that call waits, as the plugin
// server's mux does. Emptying the root removes both community definitions the
// egress member reads, so the plugin owes the reactor one
// bgp:filter-definition-changed naming that member at phase apply before it
// answers (filterapi.DefinitionPublisher, process-protocol.md "Export filter
// definition change"). A request of any other method fails the test and is
// refused, so the configure still ends.
func teReconfigureEmpty(ctx context.Context, t *testing.T, conn *ipc.PluginConn, mux *rpc.MuxConn) {
	t.Helper()
	answered := make(chan error, 1)
	go func() {
		_, err := conn.CallRPC(ctx, "ze-plugin-callback:configure", rpc.ConfigureInput{Sections: []rpc.ConfigSection{{Root: "bgp", Data: "{}"}}})
		answered <- err
	}()
	// A failed assertion below ends this function before the configure is
	// answered: closing the connection ends that call, and the wait joins its
	// goroutine.
	waiting := true
	defer func() {
		if waiting {
			_ = conn.Close() //nolint:errcheck // the test already failed; the close only ends the pending call
			<-answered       //nolint:errcheck // the test already failed; draining only joins the pending call goroutine
		}
	}()
	var notices []bgpevents.FilterDefinitionChanged
	for waiting {
		select {
		case err := <-answered:
			waiting = false
			require.NoError(t, err)
		case request, open := <-mux.Requests():
			require.True(t, open, "the engine end stopped reading before the plugin answered configure")
			if request.Method != rpc.MethodEmitEvent {
				t.Errorf("the plugin sent %s while it was configured, want only %s", request.Method, rpc.MethodEmitEvent)
				require.NoError(t, conn.SendError(ctx, request.ID, "no "+request.Method+" is expected while configuring"))
				continue
			}
			var emit rpc.EmitEventInput
			require.NoError(t, json.Unmarshal(request.Params, &emit))
			require.Equal(t, bgpevents.Namespace, emit.Namespace)
			require.Equal(t, bgpevents.EventFilterDefinitionChanged, emit.EventType)
			require.Empty(t, emit.Direction)
			require.Empty(t, emit.PeerAddress)
			var notice bgpevents.FilterDefinitionChanged
			require.NoError(t, json.Unmarshal([]byte(emit.Event), &notice))
			notices = append(notices, notice)
			require.NoError(t, conn.SendResult(ctx, request.ID, &rpc.EmitEventOutput{}))
		}
	}
	want := bgpevents.FilterDefinitionChanged{Refs: []string{"bgp-filter-community:egress"}, Phase: bgpevents.FilterDefinitionPhaseApply}
	require.Equal(t, []bgpevents.FilterDefinitionChanged{want}, notices)
}

// teCommunityTransport is the plugin server's side of one internal plugin
// run over its RPC connection: the declarations are what the plugin declared
// at Stage 1, and each chain member call is one filter-update batch the
// plugin's own evaluator answers. Safe for concurrent use: the mux routes
// each answer to its call by id.
type teCommunityTransport struct {
	ctx     context.Context
	conn    *ipc.PluginConn
	filters []rpc.FilterDecl
}

func (c *teCommunityTransport) decl(pluginName, filterName string) (rpc.FilterDecl, bool) {
	if pluginName != "bgp-filter-community" {
		return rpc.FilterDecl{}, false
	}
	for i := range c.filters {
		if c.filters[i].Name == filterName {
			return c.filters[i], true
		}
	}
	return rpc.FilterDecl{}, false
}

func (c *teCommunityTransport) FilterReads(pluginName, filterName string) []string {
	decl, _ := c.decl(pluginName, filterName)
	return decl.Reads
}

func (c *teCommunityTransport) FilterDeclaration(pluginName, filterName string) ([]string, []string, rpc.OnErrorPolicy, bool) {
	decl, ok := c.decl(pluginName, filterName)
	return decl.Reads, decl.Sets, decl.OnError, ok
}

func (c *teCommunityTransport) FilterOnError(pluginName, filterName string) rpc.OnErrorPolicy {
	decl, _ := c.decl(pluginName, filterName)
	return decl.OnError
}

func (c *teCommunityTransport) FilterReadvertise(pluginName, filterName string) (bool, bool) {
	decl, ok := c.decl(pluginName, filterName)
	return decl.Readvertise, ok
}

func (c *teCommunityTransport) FilterJudgesFinal(pluginName, filterName string) (bool, bool) {
	decl, ok := c.decl(pluginName, filterName)
	return decl.JudgesFinal, ok
}

func (c *teCommunityTransport) CallFilterUpdate(_ context.Context, _ string, route *rpc.FilterRoute) (*rpc.FilterUpdateOutput, error) {
	input, err := route.Input()
	if err != nil {
		return nil, err
	}
	answer, err := c.conn.CallRPC(c.ctx, "ze-plugin-callback:filter-update", rpc.FilterUpdateBatchInput{Routes: []rpc.FilterUpdateInput{input}})
	if err != nil {
		return nil, err
	}
	var batch rpc.FilterUpdateBatchOutput
	if err := json.Unmarshal(answer, &batch); err != nil {
		return nil, err
	}
	if len(batch.Verdicts) != 1 {
		return nil, fmt.Errorf("filter-update answered %d verdicts for one route", len(batch.Verdicts))
	}
	return &batch.Verdicts[0], nil
}

// RFC requirement: RFC9012-11-9 positive -- configured exact-value ingress stripping removes both received Encapsulation ECs before dispatch and subsequent export.
// RFC requirement: RFC9012-11-9 negative -- a populated no-match ingress policy preserves the identical Encapsulation EC input; unrelated RT, route attributes and NLRI survive both policies.
func TestRFC9012ConfiguredEncapsulationECIngress(t *testing.T) {
	transport := teConfigureCommunityFilter(t)
	for _, remove := range []bool{false, true} {
		t.Run(map[bool]string{false: "preserve", true: "remove"}[remove], func(t *testing.T) {
			teEncapsulationFilterRoundTrip(t, transport, true, remove)
		})
	}
}

// RFC requirement: RFC9012-11-10 positive -- configured destination stripping reaches the registered Extended Communities handler and removes both Encapsulation ECs from actual outgoing UPDATE bytes.
// RFC requirement: RFC9012-11-10 negative -- a destination with populated no-match policy receives both original Encapsulation ECs; unrelated RT, route attributes and NLRI survive both policies.
func TestRFC9012ConfiguredEncapsulationECEgress(t *testing.T) {
	transport := teConfigureCommunityFilter(t)
	for _, remove := range []bool{false, true} {
		t.Run(map[bool]string{false: "preserve", true: "remove"}[remove], func(t *testing.T) {
			teEncapsulationFilterRoundTrip(t, transport, false, remove)
		})
	}
}

// teCommunityChain answers the policy of a peer chain naming the one member
// bgp-filter-community:<filter>, compiled as config compiles every BGP chain
// (bgp/config compileLibraryChain): a library chain at attachment whose
// external member is sent the fields the filter declared and whose sets the
// chain applies. A text-chain policy (mustPolicy alone) would drop the
// member's sets, and no configured peer runs one.
func teCommunityChain(t *testing.T, attachment, filter string) filterapi.Policy {
	t.Helper()
	reg, err := routepolicy.NewRegistry()
	require.NoError(t, err)
	members := []policychain.Member{{Name: filter, Plugin: "bgp-filter-community"}}
	chain, err := policychain.Compile(attachment, reg, members, routepolicy.FinalAccept, policychain.Bases{})
	require.NoError(t, err)
	return mustPolicy(t, []routepolicy.Ref{{Name: "bgp-filter-community:" + filter}}, routepolicy.FinalAccept).WithLibrary(chain)
}

func teEncapsulationFilterRoundTrip(t *testing.T, transport *teCommunityTransport, ingress, remove bool) {
	t.Helper()
	encap := []byte{3, 12, 0, 0, 0, 0, 0, 2, 3, 12, 0, 0, 0, 0, 0, 8}
	rt := []byte{0, 2, 0xfd, 0xe9, 0, 0, 0, 7}
	ext := slices.Concat(encap, rt)
	attrs := []byte{
		0x40, 1, 1, 0,
		0x40, 2, 6, 2, 1, 0, 0, 0xfd, 0xea,
		0x40, 3, 4, 192, 0, 2, 1,
	}
	body := makeUpdateBody(nil, slices.Concat(attrs, makeAttr(0xc0, 16, ext)), []byte{24, 10, 30, 0})
	source, _ := tePropagationPeer(t, "192.0.2.1", 65002, family.IPv4Unicast)
	destination, socket := tePropagationPeer(t, "192.0.2.2", 65001, family.IPv4Unicast)
	suffix := "keep"
	if remove {
		suffix = "remove"
	}
	// The member runs as a chain member of the configured side only: the
	// reactor's chain step, the peer's chain naming the member, and the
	// plugin's evaluator behind its filter-update batch.
	chainStep := []orderedIngressStep{{name: policyChainStepName, stage: filterapi.FilterStagePeerChain, policyChain: true}}
	var ingressSteps []orderedIngressStep
	var egressSteps []orderedEgressStep
	if ingress {
		source.Settings().Name = "ingress-" + suffix
		source.settings.ImportPolicy = teCommunityChain(t, "bgp import", "ingress")
		ingressSteps = chainStep
	} else {
		destination.Settings().Name = "egress-" + suffix
		destination.settings.ExportPolicy = teCommunityChain(t, "bgp export", "egress")
		egressSteps = buildOrderedEgressSteps()
	}
	source.refreshForwardFacts()
	destination.refreshForwardFacts()
	cache := newRecentUpdateCache(16)
	t.Cleanup(cache.Stop)
	cache.RegisterConsumer("tunnel-forwarder")
	r := &Reactor{
		clock: source.clock, config: &Config{LocalAS: 65001},
		peers:         map[netip.AddrPort]*Peer{source.Settings().PeerKey(): source, destination.Settings().PeerKey(): destination},
		recentUpdates: cache, attrModHandlers: attrModHandlersWithDefaults(),
		filterTransportSeam: transport, orderedIngressSteps: ingressSteps, orderedEgressSteps: egressSteps,
	}
	source.SetReactor(r)
	destination.SetReactor(r)
	publishTestBusGraph(t, r)
	r.fwdPool = newFwdPool(fwdBatchHandler, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
	r.fwdPool.registerOutgoingPool(fwdKey{peerAddr: destination.Settings().PeerKey()}, 4096)
	t.Cleanup(r.fwdPool.Stop)
	assertBody := func(got, wantExt []byte) {
		sections, err := wire.ParseUpdateSections(got)
		require.NoError(t, err)
		require.Equal(t, []byte{24, 10, 30, 0}, sections.NLRI(got))
		require.Empty(t, sections.Withdrawn(got))
		count, value := countAttrCode(sections.Attrs(got), uint8(attribute.AttrExtCommunity))
		require.Equal(t, 1, count)
		require.Equal(t, wantExt, value)
		for _, code := range []uint8{1, 2, 3} {
			_, want := countAttrCode(attrs, code)
			count, value := countAttrCode(sections.Attrs(got), code)
			require.Equal(t, 1, count)
			require.Equal(t, want, value)
		}
	}
	var id uint64
	r.setMessageReceiver(&testDeliveryReceiver{consumerCount: 1, onReceived: func(_ plugin.PeerInfo, msg bgptypes.RawMessage) {
		id = msg.MessageID
		want := ext
		if ingress && remove {
			want = rt
		}
		assertBody(msg.WireUpdate.Payload(), want)
	}})
	source.advanceForwardGeneration()
	source.session.SetSourceID(source.SourceID())
	require.NoError(t, source.session.captureSourceReceipt(source, &sourceReceipts))
	t.Cleanup(source.session.closeSourceReceipt)
	source.session.onMessageReceived = source.session.sourceMessageCallback(r.capturedMessageReceiver)
	header := message.Header{Type: msgtype.TypeUPDATE, Length: uint16(message.HeaderLen + len(body))}
	err, kept := source.session.processMessage(&header, body, BufHandle{ID: noPoolBufID, Buf: body})
	require.NoError(t, err)
	require.True(t, kept)
	require.NotZero(t, id)
	sel, err := selector.Parse(destination.Settings().Address.String())
	require.NoError(t, err)
	require.NoError(t, (&reactorAPIAdapter{r: r}).ForwardUpdate(sel, id, "tunnel-forwarder", plugin.SenderOf(keytest.Default("tunnel-forwarder"))))
	forwardSocketBarrier(t, r)
	bodies := aigpSocketBodies(t, socket)
	require.Len(t, bodies, 1)
	want := ext
	if remove {
		want = rt
	}
	assertBody(bodies[0], want)
	downstream, _ := tePropagationPeer(t, "192.0.2.9", 65001, family.IPv4Unicast)
	received := 0
	downstream.session.onMessageReceived = func(_ *Session, _ netip.Addr, typ msgtype.MessageType, _ []byte, wu *wireu.WireUpdate, _ bgpctx.ContextID, _ rpc.MessageDirection, _ BufHandle, _ map[string]any, _ string, _ uint64) bool {
		received++
		require.Equal(t, msgtype.TypeUPDATE, typ)
		assertBody(wu.Payload(), want)
		return false
	}
	header.Length = uint16(message.HeaderLen + len(bodies[0]))
	err, kept = downstream.session.processMessage(&header, bodies[0], BufHandle{ID: noPoolBufID, Buf: bodies[0]})
	require.NoError(t, err)
	require.False(t, kept)
	require.Equal(t, 1, received)
}
