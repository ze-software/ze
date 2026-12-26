// Design: docs/architecture/l2tp/bng-5-pppoe.md -- VPP PPPoE session link hold and wake
// Related: link_hold.go -- raisePPPoESession, classifyPPPoERaiseError, session registry
// Related: session.go -- Connect, SetAdminUp, Close

package vpp

import (
	"context"
	"errors"
	"io"
	"net/netip"
	"sync"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ethernet_types"
	"go.fd.io/govpp/binapi/fib"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/memclnt"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature"
	zememclnt "github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/memclnt"
	pppoeapi "github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/pppoe"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

const (
	testArcIP4Unicast   = "ip4-unicast"
	testArcIP4Multicast = "ip4-multicast"
	testArcIP6Unicast   = "ip6-unicast"
	testArcIP6Multicast = "ip6-multicast"
	testSessionName     = "pppoe_session9"
	testLocalCIDR       = "192.0.2.1/32"
	testPeerCIDR        = "192.0.2.7/32"
)

func newClosedTestGates() map[string]bool {
	return map[string]bool{
		testArcIP4Unicast:   true,
		testArcIP4Multicast: true,
		testArcIP6Unicast:   true,
		testArcIP6Multicast: true,
	}
}

// holdFactoryHarness drives openWithOps and session API calls with a
// configurable created SwIfIndex and thread-safe request/gate recording.
type holdFactoryHarness struct {
	mu       sync.Mutex
	swIfIdx  uint32
	requests []api.Message
	gates    map[string]bool
	adminUp  bool
}

type holdFactoryStream struct {
	ctx      context.Context
	h        *holdFactoryHarness
	req      api.Message
	received int
}

func (s *holdFactoryStream) Context() context.Context { return s.ctx }
func (s *holdFactoryStream) SendMsg(m api.Message) error {
	s.h.mu.Lock()
	if s.req == nil {
		s.req = m
	}
	s.h.requests = append(s.h.requests, m)
	s.h.mu.Unlock()
	return nil
}

func (s *holdFactoryStream) RecvMsg() (api.Message, error) {
	s.received++
	s.h.mu.Lock()
	defer s.h.mu.Unlock()
	switch req := s.req.(type) {
	case *feature.FeatureIsEnabled:
		return &feature.FeatureIsEnabledReply{IsEnabled: s.h.gates[req.ArcName]}, nil
	case *feature.FeatureEnableDisable:
		if s.h.gates == nil {
			s.h.gates = make(map[string]bool)
		}
		s.h.gates[req.ArcName] = req.Enable
		return &feature.FeatureEnableDisableReply{}, nil
	case *interfaces.SwInterfaceGetTable:
		table := uint32(41)
		if req.IsIPv6 {
			table = 42
		}
		return &interfaces.SwInterfaceGetTableReply{VrfID: table}, nil
	case *fib.FibSourceDump:
		if s.received == 1 {
			return &fib.FibSourceDetails{Src: fib.FibSource{Name: routeSourceName, Priority: routeSourcePriority, ID: 17}}, nil
		}
		return &memclnt.ControlPingReply{}, nil
	case *pppoeapi.PppoeAddDelSession:
		return &pppoeapi.PppoeAddDelSessionReply{SwIfIndex: interface_types.InterfaceIndex(s.h.swIfIdx)}, nil
	case *pppoeapi.PppoeSessionDump:
		if s.received > 1 {
			return &zememclnt.ControlPingReply{}, nil
		}
		return &pppoeapi.PppoeSessionDetails{
			SwIfIndex:    interface_types.InterfaceIndex(s.h.swIfIdx),
			EncapIfIndex: 17,
			SessionID:    19,
			DecapVrfID:   41,
			ClientMac:    ethernet_types.MacAddress{2, 0, 0, 0, 0, 1},
			LocalMac:     ethernet_types.MacAddress{2, 0, 0, 0, 0, 2},
		}, nil
	case *interfaces.SwInterfaceDump:
		if s.received == 1 {
			return &interfaces.SwInterfaceDetails{SwIfIndex: interface_types.InterfaceIndex(s.h.swIfIdx), InterfaceName: testSessionName}, nil
		}
		return &memclnt.ControlPingReply{}, nil
	case *interfaces.SwInterfaceSetFlags:
		s.h.adminUp = req.Flags&interface_types.IF_STATUS_API_FLAG_ADMIN_UP != 0
		return &interfaces.SwInterfaceSetFlagsReply{}, nil
	case *interfaces.SwInterfaceSetTable:
		return &interfaces.SwInterfaceSetTableReply{}, nil
	case *interfaces.SwInterfaceSetMtu:
		return &interfaces.SwInterfaceSetMtuReply{}, nil
	case *ip.IPRouteAddDelV2:
		return &ip.IPRouteAddDelV2Reply{}, nil
	default:
		return nil, errors.New("unexpected holdFactoryHarness request")
	}
}

func (s *holdFactoryStream) Close() error { return nil }

func (h *holdFactoryHarness) binaryAPI() *binaryAPI {
	return &binaryAPI{open: func(ctx context.Context) (api.Stream, error) {
		return &holdFactoryStream{ctx: ctx, h: h}, nil
	}}
}

func (h *holdFactoryHarness) ops(hold *vppcomp.LinkHold, owner vppcomp.LinkOwner) factoryOps {
	client := h.binaryAPI()
	return factoryOps{
		access: func(context.Context, dataplane.Request) (preparedSessionAccess, error) {
			return preparedSessionAccess{
				api:      client,
				dpIndex:  17,
				mtu:      1500,
				localMAC: [6]byte{2, 0, 0, 0, 0, 2},
				release:  func() {},
			}, nil
		},
		socket: func(context.Context, dataplane.Request) (*controlSocket, error) {
			return newControlSocket(&ownerStream{done: make(chan struct{})}), nil
		},
		counters: func(*binaryAPI) counterReader {
			return func(uint32, time.Time) (api.InterfaceCounters, error) {
				return api.InterfaceCounters{}, errors.New("test stats unavailable")
			}
		},
		hold:  hold,
		owner: owner,
	}
}

func (h *holdFactoryHarness) snapshotRequests() []api.Message {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]api.Message, len(h.requests))
	copy(out, h.requests)
	return out
}

func (h *holdFactoryHarness) isAdminUp() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.adminUp
}

func (h *holdFactoryHarness) gateClosed(arc string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.gates[arc]
}

// TestSessionWaitsForItsFilter proves AC-15 for a VPP PPPoE session: receive
// gates stay closed and no SwInterfaceSetFlags(ADMIN_UP) leaves while the link
// waits, NotifyWake fires, a closed session is never raised, and a reused
// sw_if_index loses the prior filtered mark and waits again.
//
// VALIDATES: AC-15 -- VPP PPPoE session waits with closed gates and admin-down until marked filtered.
// PREVENTS: subscriber traffic crossing a VPP PPPoE session before firewall ACLs are bound.
func TestSessionWaitsForItsFilter(t *testing.T) {
	hold := vppcomp.NewLinkHold()
	hold.SetDesiredHold(true)
	owner, err := hold.RegisterLinkRaiser(pppoeLinkOwnerName, raisePPPoESession)
	if err != nil {
		t.Fatalf("RegisterLinkRaiser: %v", err)
	}

	wakeCh, unsubWake := hold.SubscribeWake()
	t.Cleanup(unsubWake)

	h := &holdFactoryHarness{
		swIfIdx: 73,
		gates:   newClosedTestGates(),
	}
	conn := &vppcomp.Connector{}
	origNewRaiseAPI := newRaiseAPI
	newRaiseAPI = func(c *vppcomp.Connector) (*binaryAPI, error) {
		if c == nil {
			return nil, errPPPoERaiseNotConnected
		}
		return h.binaryAPI(), nil
	}
	t.Cleanup(func() { newRaiseAPI = origNewRaiseAPI })

	// Open an interface commit to verify the PPPoE session is OutsideCommit and
	// still visible as waiting outside the commit.
	hold.BeginOpenCommit()
	t.Cleanup(hold.EndOpenCommit)

	opened, err := openWithOps(context.Background(), factoryRequest(), h.ops(hold, owner))
	if err != nil {
		t.Fatalf("openWithOps: %v", err)
	}
	dp := opened.Dataplane()
	t.Cleanup(func() { _ = dp.Close() })

	if err := dp.AddAddressP2P(netip.MustParsePrefix(testLocalCIDR), netip.MustParsePrefix(testPeerCIDR)); err != nil {
		t.Fatalf("AddAddressP2P: %v", err)
	}
	if err := dp.Connect(); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	// Receive gates must remain closed while waiting.
	for _, arc := range []string{testArcIP4Unicast, testArcIP4Multicast} {
		if !h.gateClosed(arc) {
			t.Fatalf("gate %s opened before session was marked filtered", arc)
		}
	}

	if err := dp.SetAdminUp(); err != nil {
		t.Fatalf("SetAdminUp: %v", err)
	}
	if h.isAdminUp() {
		t.Fatal("session went admin up before being marked filtered")
	}
	if !hold.HasWaitingLinks(true) {
		t.Fatal("session must appear in waiting links outside an open commit")
	}
	select {
	case <-wakeCh:
	case <-time.After(time.Second):
		t.Fatal("SetAdminUp did not wake firewall subscribers via NotifyWake")
	}

	// Mark filtered and release: gates must open before admin-up.
	beforeRelease := len(h.snapshotRequests())
	ticket := hold.TakeTicket()
	hold.MarkFiltered(ticket, []uint32{73}, false)
	report := hold.ReleaseWaiting(conn, true)
	if len(report.Failures) != 0 || len(report.Raised) != 1 || report.Raised[0].SwIfIndex != 73 {
		t.Fatalf("ReleaseWaiting report = %+v, want index 73 raised", report)
	}
	if !h.isAdminUp() {
		t.Fatal("session did not go admin up after ReleaseWaiting")
	}
	for _, arc := range []string{testArcIP4Unicast, testArcIP4Multicast} {
		if h.gateClosed(arc) {
			t.Fatalf("gate %s stayed closed after ReleaseWaiting", arc)
		}
	}
	reqs := h.snapshotRequests()[beforeRelease:]
	lastGateOpen, firstAdminUp := -1, -1
	for i, m := range reqs {
		switch req := m.(type) {
		case *feature.FeatureEnableDisable:
			if !req.Enable {
				lastGateOpen = i
			}
		case *interfaces.SwInterfaceSetFlags:
			if req.Flags&interface_types.IF_STATUS_API_FLAG_ADMIN_UP != 0 && firstAdminUp < 0 {
				firstAdminUp = i
			}
		}
	}
	if lastGateOpen < 0 || firstAdminUp < 0 || lastGateOpen >= firstAdminUp {
		t.Fatalf("expected receive gates to open before admin-up; lastGateOpen=%d firstAdminUp=%d", lastGateOpen, firstAdminUp)
	}

	// Close session 1 (index 73), then open a new session reusing index 73:
	// the reused index MUST lose its prior filtered mark and wait again.
	if err := dp.Close(); err != nil {
		t.Fatalf("Close session 1: %v", err)
	}
	if lookupPPPoESession(73) != nil {
		t.Fatal("closed session remained in active session registry")
	}
	// Calling raisePPPoESession directly for a closed session sends no API calls.
	beforeClosedRaise := len(h.snapshotRequests())
	if res := raisePPPoESession(conn, vppcomp.WaitingLink{SwIfIndex: 73, Name: testSessionName, Owner: owner}); res.Outcome != vppcomp.RaiseUp {
		t.Fatalf("raise of closed session = %+v, want RaiseUp no-op", res)
	}
	if len(h.snapshotRequests()) != beforeClosedRaise {
		t.Fatal("raise of closed session sent unexpected API requests")
	}

	h2 := &holdFactoryHarness{
		swIfIdx: 73,
		gates:   newClosedTestGates(),
	}
	opened2, err := openWithOps(context.Background(), factoryRequest(), h2.ops(hold, owner))
	if err != nil {
		t.Fatalf("openWithOps reused index: %v", err)
	}
	dp2 := opened2.Dataplane()
	t.Cleanup(func() { _ = dp2.Close() })

	if !hold.ShouldWait(73) {
		t.Fatal("reused sw_if_index 73 kept the prior filtered mark")
	}
	if err := dp2.AddAddressP2P(netip.MustParsePrefix(testLocalCIDR), netip.MustParsePrefix("192.0.2.8/32")); err != nil {
		t.Fatalf("AddAddressP2P reused: %v", err)
	}
	if err := dp2.Connect(); err != nil {
		t.Fatalf("Connect reused: %v", err)
	}
	if !h2.gateClosed(testArcIP4Unicast) {
		t.Fatal("reused session opened receive gates before its own ACLs were marked")
	}
	if err := dp2.SetAdminUp(); err != nil {
		t.Fatalf("SetAdminUp reused: %v", err)
	}
	if h2.isAdminUp() {
		t.Fatal("reused session went admin up before its own ACLs were marked")
	}
}

// TestRaiseUsesTheConnectionOfTheMoment verifies that a PPPoE session created
// over connection A is raised over connection B (the connector passed to
// ReleaseWaiting), never over its stale creation connection.
//
// VALIDATES: spec-firewall-vpp-apply-before-connect -- PPPoE raise uses conn of the moment.
// PREVENTS: a raise failing on a closed manager connection after manager replacement.
func TestRaiseUsesTheConnectionOfTheMoment(t *testing.T) {
	hold := vppcomp.NewLinkHold()
	hold.SetDesiredHold(true)
	owner, err := hold.RegisterLinkRaiser(pppoeLinkOwnerName, raisePPPoESession)
	if err != nil {
		t.Fatalf("RegisterLinkRaiser: %v", err)
	}

	hA := &holdFactoryHarness{
		swIfIdx: 73,
		gates:   newClosedTestGates(),
	}
	hB := &holdFactoryHarness{
		swIfIdx: 73,
		gates:   newClosedTestGates(),
	}
	connA := &vppcomp.Connector{}
	connB := &vppcomp.Connector{}

	var raisedWith *vppcomp.Connector
	origNewRaiseAPI := newRaiseAPI
	newRaiseAPI = func(c *vppcomp.Connector) (*binaryAPI, error) {
		raisedWith = c
		if c == connB {
			return hB.binaryAPI(), nil
		}
		return nil, errors.New("unexpected connector used for raise")
	}
	t.Cleanup(func() { newRaiseAPI = origNewRaiseAPI })

	opened, err := openWithOps(context.Background(), factoryRequest(), hA.ops(hold, owner))
	if err != nil {
		t.Fatalf("openWithOps: %v", err)
	}
	dp := opened.Dataplane()
	t.Cleanup(func() { _ = dp.Close() })

	if err := dp.AddAddressP2P(netip.MustParsePrefix(testLocalCIDR), netip.MustParsePrefix(testPeerCIDR)); err != nil {
		t.Fatalf("AddAddressP2P: %v", err)
	}
	if err := dp.Connect(); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := dp.SetAdminUp(); err != nil {
		t.Fatalf("SetAdminUp: %v", err)
	}

	beforeA := len(hA.snapshotRequests())
	ticket := hold.TakeTicket()
	hold.MarkFiltered(ticket, []uint32{73}, false)
	report := hold.ReleaseWaiting(connB, true)
	if len(report.Failures) != 0 || len(report.Raised) != 1 {
		t.Fatalf("ReleaseWaiting over connB = %+v", report)
	}
	if raisedWith != connB || raisedWith == connA {
		t.Fatalf("raise used connector %p, want connB %p (not connA %p)", raisedWith, connB, connA)
	}
	if len(hA.snapshotRequests()) != beforeA {
		t.Fatal("stale creation connection A received requests during raise")
	}
	if !hB.isAdminUp() || hB.gateClosed(testArcIP4Unicast) {
		t.Fatal("connection B did not open gates and bring session admin up")
	}
}

type faultRaiseStream struct {
	ctx   context.Context
	req   api.Message
	reply func(context.Context, api.Message) (api.Message, error)
}

func (s *faultRaiseStream) Context() context.Context      { return s.ctx }
func (s *faultRaiseStream) SendMsg(m api.Message) error   { s.req = m; return nil }
func (s *faultRaiseStream) RecvMsg() (api.Message, error) { return s.reply(s.ctx, s.req) }
func (s *faultRaiseStream) Close() error                  { return nil }

// TestUnansweredRaiseIsAMissingAnswer exercises the real binaryAPI.exchange
// deadline and stream silence path for raising a waiting PPPoE session.
//
// VALIDATES: AC-20, AC-21 -- silent stream at setIP or setAdmin yields RaiseNoAnswer,
// broken stream yields RaiseNotConnected, and VPP API error yields RaiseRefused.
// PREVENTS: a missing answer during PPPoE raise being misclassified as a refusal or disconnect.
func TestUnansweredRaiseIsAMissingAnswer(t *testing.T) {
	origTimeout := raiseTimeout
	raiseTimeout = 40 * time.Millisecond
	t.Cleanup(func() { raiseTimeout = origTimeout })

	makeWaitingSession := func(t *testing.T, idx uint32) vppcomp.WaitingLink {
		t.Helper()
		stream := &ownerStream{done: make(chan struct{})}
		rec := &sessionRecorder{gates: newClosedTestGates()}
		s := &session{
			identity:  ppp.SessionIdentity{InterfaceName: testSessionName, NativeIndex: idx},
			api:       &binaryAPI{open: rec.open},
			socket:    newControlSocket(stream),
			tables:    [2]uint32{41, 42},
			source:    17,
			sid:       19,
			mac:       [6]byte{2, 0, 0, 0, 0, byte(idx)},
			routes:    make(map[sessionRoute]struct{}),
			addresses: make(map[netip.Prefix]sessionRoute),
			ready:     true,
			release:   func() {},
			retain:    func(error) {},
		}
		peer := netip.MustParsePrefix(testPeerCIDR)
		local := netip.MustParsePrefix(testLocalCIDR)
		s.addresses[local] = sessionRoute{destination: peer}
		registerPPPoESession(s)
		t.Cleanup(func() {
			unregisterPPPoESession(s)
			_ = stream.Close()
		})
		return vppcomp.WaitingLink{SwIfIndex: idx, Name: s.identity.InterfaceName, Owner: pppoeLinkOwner, OutsideCommit: true}
	}

	conn := &vppcomp.Connector{}

	t.Run("silent stream until deadline at setIP gate", func(t *testing.T) {
		link := makeWaitingSession(t, 81)
		orig := newRaiseAPI
		newRaiseAPI = func(*vppcomp.Connector) (*binaryAPI, error) {
			return &binaryAPI{open: func(ctx context.Context) (api.Stream, error) {
				return &faultRaiseStream{ctx: ctx, reply: func(ctx context.Context, _ api.Message) (api.Message, error) {
					<-ctx.Done()
					return nil, ctx.Err()
				}}, nil
			}}, nil
		}
		t.Cleanup(func() { newRaiseAPI = orig })

		res := raisePPPoESession(conn, link)
		if res.Outcome != vppcomp.RaiseNoAnswer {
			t.Fatalf("outcome = %s (%v), want RaiseNoAnswer", res.Outcome, res.Err)
		}
		if !errors.Is(res.Err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want context.DeadlineExceeded", res.Err)
		}
	})

	t.Run("silent stream until deadline at setAdmin up", func(t *testing.T) {
		link := makeWaitingSession(t, 82)
		gates := map[string]bool{testArcIP4Unicast: true, testArcIP4Multicast: true}
		orig := newRaiseAPI
		newRaiseAPI = func(*vppcomp.Connector) (*binaryAPI, error) {
			return &binaryAPI{open: func(ctx context.Context) (api.Stream, error) {
				return &faultRaiseStream{ctx: ctx, reply: func(ctx context.Context, req api.Message) (api.Message, error) {
					switch m := req.(type) {
					case *feature.FeatureIsEnabled:
						return &feature.FeatureIsEnabledReply{IsEnabled: gates[m.ArcName]}, nil
					case *feature.FeatureEnableDisable:
						gates[m.ArcName] = m.Enable
						return &feature.FeatureEnableDisableReply{}, nil
					case *interfaces.SwInterfaceSetFlags:
						<-ctx.Done()
						return nil, ctx.Err()
					default:
						return nil, errors.New("unexpected request")
					}
				}}, nil
			}}, nil
		}
		t.Cleanup(func() { newRaiseAPI = orig })

		res := raisePPPoESession(conn, link)
		if res.Outcome != vppcomp.RaiseNoAnswer {
			t.Fatalf("outcome = %s (%v), want RaiseNoAnswer", res.Outcome, res.Err)
		}
		if !errors.Is(res.Err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want context.DeadlineExceeded", res.Err)
		}
	})

	t.Run("deadline expires before second call is sent", func(t *testing.T) {
		link := makeWaitingSession(t, 83)
		gates := map[string]bool{testArcIP4Unicast: false, testArcIP4Multicast: false}
		orig := newRaiseAPI
		newRaiseAPI = func(*vppcomp.Connector) (*binaryAPI, error) {
			return &binaryAPI{open: func(ctx context.Context) (api.Stream, error) {
				return &faultRaiseStream{ctx: ctx, reply: func(ctx context.Context, req api.Message) (api.Message, error) {
					if m, ok := req.(*feature.FeatureIsEnabled); ok {
						if m.ArcName == testArcIP4Multicast {
							<-ctx.Done()
						}
						return &feature.FeatureIsEnabledReply{IsEnabled: gates[m.ArcName]}, nil
					}
					return nil, errors.New("unexpected request after expired deadline")
				}}, nil
			}}, nil
		}
		t.Cleanup(func() { newRaiseAPI = orig })

		res := raisePPPoESession(conn, link)
		if res.Outcome != vppcomp.RaiseNoAnswer {
			t.Fatalf("outcome = %s (%v), want RaiseNoAnswer when deadline expired before setAdmin", res.Outcome, res.Err)
		}

		// Also prove that when exchange refuses to send because ctx is already
		// past deadline (apiRequestNotSentError wrapping DeadlineExceeded),
		// classifyPPPoERaiseError still reports RaiseNoAnswer, not RaiseNotConnected.
		expiredCtx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()
		apiClient := &binaryAPI{open: func(ctx context.Context) (api.Stream, error) {
			t.Fatal("open must not be called when ctx deadline already expired")
			return nil, errors.New("unreachable")
		}}
		err := apiClient.setAdmin(expiredCtx, 83, true)
		if !requestWasNotSent(err) {
			t.Fatalf("expected apiRequestNotSentError on expired ctx, got %v", err)
		}
		res = classifyPPPoERaiseError(expiredCtx, err)
		if res.Outcome != vppcomp.RaiseNoAnswer {
			t.Fatalf("expired-before-send outcome = %s (%v), want RaiseNoAnswer", res.Outcome, res.Err)
		}
	})

	t.Run("broken stream before deadline is RaiseNotConnected", func(t *testing.T) {
		link := makeWaitingSession(t, 84)
		orig := newRaiseAPI
		newRaiseAPI = func(*vppcomp.Connector) (*binaryAPI, error) {
			return &binaryAPI{open: func(ctx context.Context) (api.Stream, error) {
				return &faultRaiseStream{ctx: ctx, reply: func(context.Context, api.Message) (api.Message, error) {
					return nil, io.EOF
				}}, nil
			}}, nil
		}
		t.Cleanup(func() { newRaiseAPI = orig })

		res := raisePPPoESession(conn, link)
		if res.Outcome != vppcomp.RaiseNotConnected {
			t.Fatalf("outcome = %s (%v), want RaiseNotConnected on io.EOF", res.Outcome, res.Err)
		}

		// Stream open failure before SendMsg is also RaiseNotConnected.
		newRaiseAPI = func(*vppcomp.Connector) (*binaryAPI, error) {
			return &binaryAPI{open: func(context.Context) (api.Stream, error) {
				return nil, core.ErrNotConnected
			}}, nil
		}
		res = raisePPPoESession(conn, link)
		if res.Outcome != vppcomp.RaiseNotConnected {
			t.Fatalf("outcome = %s (%v), want RaiseNotConnected on open error", res.Outcome, res.Err)
		}

		// Nil connector is RaiseNotConnected.
		res = raisePPPoESession(nil, link)
		if res.Outcome != vppcomp.RaiseNotConnected {
			t.Fatalf("outcome = %s (%v), want RaiseNotConnected on nil connector", res.Outcome, res.Err)
		}
	})

	t.Run("VPP API refusal is RaiseRefused", func(t *testing.T) {
		link := makeWaitingSession(t, 85)
		gates := map[string]bool{testArcIP4Unicast: false, testArcIP4Multicast: false}
		orig := newRaiseAPI
		newRaiseAPI = func(*vppcomp.Connector) (*binaryAPI, error) {
			return &binaryAPI{open: func(ctx context.Context) (api.Stream, error) {
				return &faultRaiseStream{ctx: ctx, reply: func(_ context.Context, req api.Message) (api.Message, error) {
					switch m := req.(type) {
					case *feature.FeatureIsEnabled:
						return &feature.FeatureIsEnabledReply{IsEnabled: gates[m.ArcName]}, nil
					case *interfaces.SwInterfaceSetFlags:
						return &interfaces.SwInterfaceSetFlagsReply{Retval: -6}, nil
					default:
						return nil, errors.New("unexpected request")
					}
				}}, nil
			}}, nil
		}
		t.Cleanup(func() { newRaiseAPI = orig })

		res := raisePPPoESession(conn, link)
		if res.Outcome != vppcomp.RaiseRefused {
			t.Fatalf("outcome = %s (%v), want RaiseRefused on VPP retval", res.Outcome, res.Err)
		}
	})
}
