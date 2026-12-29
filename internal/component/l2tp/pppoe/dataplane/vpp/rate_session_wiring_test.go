// Design: docs/architecture/l2tp/bng-5-pppoe.md -- session-owned VPP policer teardown
// VALIDATES: VPP session factory exposes local policer policy and teardown orders features before delete.
package vpp

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ethernet_types"
	"go.fd.io/govpp/binapi/fib"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/memclnt"
	"go.fd.io/govpp/binapi/policer"
	"go.fd.io/govpp/binapi/policer_types"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature"
	zememclnt "github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/memclnt"
	pppoeapi "github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/pppoe"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

type wiredPolicerEntry struct {
	name   string
	config policer_types.PolicerConfig
}

type wiredSessionRecorder struct {
	requests    []api.Message
	gates       map[string]bool
	policers    map[uint32]wiredPolicerEntry
	clientMAC   ethernet_types.MacAddress
	nextPolicer uint32
	failUnbind  bool
	failDelete  bool
	retainCalls int
	retainedErr error
}

func newWiredSessionRecorder() *wiredSessionRecorder {
	return &wiredSessionRecorder{
		gates: map[string]bool{
			"ip4-unicast|ip4-not-enabled":   true,
			"ip4-multicast|ip4-not-enabled": true,
			"ip6-unicast|ip6-not-enabled":   true,
			"ip6-multicast|ip6-not-enabled": true,
		},
		policers: make(map[uint32]wiredPolicerEntry),
	}
}

func (r *wiredSessionRecorder) open(ctx context.Context) (api.Stream, error) {
	return &wiredSessionStream{ctx: ctx, r: r}, nil
}

type wiredSessionStream struct {
	ctx      context.Context
	r        *wiredSessionRecorder
	request  api.Message
	received int
}

func (s *wiredSessionStream) Context() context.Context { return s.ctx }
func (s *wiredSessionStream) SendMsg(message api.Message) error {
	if s.request == nil {
		s.request = message
	}
	s.r.requests = append(s.r.requests, message)
	return nil
}

func (s *wiredSessionStream) RecvMsg() (api.Message, error) {
	s.received++
	switch req := s.request.(type) {
	case *feature.FeatureIsEnabled:
		return &feature.FeatureIsEnabledReply{IsEnabled: s.r.gates[req.ArcName+"|"+req.FeatureName]}, nil
	case *feature.FeatureEnableDisable:
		s.r.gates[req.ArcName+"|"+req.FeatureName] = req.Enable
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
		if req.IsAdd {
			s.r.clientMAC = req.ClientMac
		}
		return &pppoeapi.PppoeAddDelSessionReply{SwIfIndex: 73}, nil
	case *pppoeapi.PppoeSessionDump:
		if s.received > 1 {
			return &zememclnt.ControlPingReply{}, nil
		}
		return &pppoeapi.PppoeSessionDetails{
			SwIfIndex:    73,
			EncapIfIndex: 17,
			SessionID:    19,
			DecapVrfID:   41,
			ClientMac:    s.r.clientMAC,
			LocalMac:     ethernet_types.MacAddress{2, 0, 0, 0, 0, 2},
		}, nil
	case *interfaces.SwInterfaceDump:
		if s.received == 1 {
			return &interfaces.SwInterfaceDetails{SwIfIndex: 73, InterfaceName: "pppoe_session9"}, nil
		}
		return &memclnt.ControlPingReply{}, nil
	case *interfaces.SwInterfaceSetFlags:
		return &interfaces.SwInterfaceSetFlagsReply{}, nil
	case *interfaces.SwInterfaceSetTable:
		return &interfaces.SwInterfaceSetTableReply{}, nil
	case *interfaces.SwInterfaceSetMtu:
		return &interfaces.SwInterfaceSetMtuReply{}, nil
	case *ip.SwInterfaceIP4EnableDisable:
		return &ip.SwInterfaceIP4EnableDisableReply{}, nil
	case *ip.SwInterfaceIP6EnableDisable:
		return &ip.SwInterfaceIP6EnableDisableReply{}, nil
	case *ip.IPRouteAddDelV2:
		return &ip.IPRouteAddDelV2Reply{}, nil
	case *policer.PolicerAdd:
		id := s.r.nextPolicer
		s.r.nextPolicer++
		s.r.policers[id] = wiredPolicerEntry{name: req.Name, config: req.Infos}
		return &policer.PolicerAddReply{PolicerIndex: id}, nil
	case *policer.PolicerDumpV2:
		if s.received > 1 {
			return &memclnt.ControlPingReply{}, nil
		}
		entry, ok := s.r.policers[req.PolicerIndex]
		if !ok {
			return &memclnt.ControlPingReply{}, nil
		}
		return &policer.PolicerDetails{
			Name:          entry.name,
			Cir:           entry.config.Cir,
			Eir:           entry.config.Eir,
			Cb:            entry.config.Cb,
			Eb:            entry.config.Eb,
			RateType:      entry.config.RateType,
			RoundType:     entry.config.RoundType,
			Type:          entry.config.Type,
			ColorAware:    entry.config.ColorAware,
			ConformAction: entry.config.ConformAction,
			ExceedAction:  entry.config.ExceedAction,
			ViolateAction: entry.config.ViolateAction,
		}, nil
	case *policer.PolicerInputV2:
		if !req.Apply && s.r.failUnbind {
			return &policer.PolicerInputV2Reply{Retval: -1}, nil
		}
		return &policer.PolicerInputV2Reply{}, nil
	case *policer.PolicerOutputV2:
		if !req.Apply && s.r.failUnbind {
			return &policer.PolicerOutputReply{Retval: -1}, nil
		}
		return &policer.PolicerOutputReply{}, nil
	case *policer.PolicerDel:
		if s.r.failDelete {
			return &policer.PolicerDelReply{Retval: -1}, nil
		}
		delete(s.r.policers, req.PolicerIndex)
		return &policer.PolicerDelReply{}, nil
	default:
		return nil, errors.New("unexpected VPP API request")
	}
}

func (s *wiredSessionStream) Close() error { return nil }

func openWiredVPPSession(t *testing.T, rec *wiredSessionRecorder, request dataplane.Request) dataplane.OpenedSession {
	t.Helper()
	client := &binaryAPI{
		open: rec.open,
	}
	ops := factoryOps{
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
				return api.InterfaceCounters{}, errors.New("unavailable")
			}
		},
		hold: vppcomp.NewLinkHold(),
	}
	opened, err := openWithOps(context.Background(), request, ops)
	if err != nil {
		t.Fatal(err)
	}
	return opened
}

// TestVPPFactoryExposesLocalRatePolicyAndOrdersTeardown proves openWithOps
// attaches a LocalRatePolicy for RateOwnerCommand, applies both directional
// policers, and on Close disables policer features and deletes policers before
// deleting the VPP session interface (AC-15).
func TestVPPFactoryExposesLocalRatePolicyAndOrdersTeardown(t *testing.T) {
	rec := newWiredSessionRecorder()
	req := factoryRequest()
	req.PeerMAC[5] = 41
	opened := openWiredVPPSession(t, rec, req)
	local, ok := opened.RatePolicy().(subscriber.LocalRatePolicy)
	if !ok {
		t.Fatalf("RatePolicy() = %T, want subscriber.LocalRatePolicy", opened.RatePolicy())
	}
	if local.Owner().Command() != RateOwnerCommand {
		t.Fatalf("Owner().Command() = %q, want %q", local.Owner().Command(), RateOwnerCommand)
	}

	handle, ok := opened.Dataplane().(*session)
	if !ok {
		t.Fatalf("Dataplane() = %T, want *session", opened.Dataplane())
	}
	if err := handle.AddAddressP2P(netip.MustParsePrefix("192.0.2.1/32"), netip.MustParsePrefix("192.0.2.9/32")); err != nil {
		t.Fatal(err)
	}
	rates, err := subscriber.NewRates(10_000_000, 5_000_000)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := local.Prepare(t.Context(), rates)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := handle.Connect(); err != nil {
		t.Fatal(err)
	}

	rec.requests = nil
	if err := handle.Close(); err != nil {
		t.Fatal(err)
	}

	var firstFeatureOff, lastPolicerDel, routeDel, sessionDel int
	firstFeatureOff, lastPolicerDel, routeDel, sessionDel = -1, -1, -1, -1
	for i, msg := range rec.requests {
		switch m := msg.(type) {
		case *feature.FeatureEnableDisable:
			if !m.Enable && m.FeatureName == "policer-input" && firstFeatureOff == -1 {
				firstFeatureOff = i
			}
		case *policer.PolicerDel:
			lastPolicerDel = i
		case *ip.IPRouteAddDelV2:
			if !m.IsAdd {
				routeDel = i
			}
		case *pppoeapi.PppoeAddDelSession:
			if !m.IsAdd {
				sessionDel = i
			}
		}
	}
	if firstFeatureOff < 0 || lastPolicerDel < 0 || routeDel < 0 || sessionDel < 0 {
		t.Fatalf("missing teardown step: featureOff=%d policerDel=%d routeDel=%d sessionDel=%d",
			firstFeatureOff, lastPolicerDel, routeDel, sessionDel)
	}
	if firstFeatureOff >= lastPolicerDel || lastPolicerDel >= routeDel || routeDel >= sessionDel {
		t.Fatalf("invalid teardown order: featureOff=%d policerDel=%d routeDel=%d sessionDel=%d",
			firstFeatureOff, lastPolicerDel, routeDel, sessionDel)
	}
}

// TestVPPSessionRetainsSessionWhenPolicerCleanupFails verifies that an unbind
// or policer-delete failure keeps the VPP session interface and calls retain
// instead of deleting the interface underneath live policer objects (AC-15, AC-23).
func TestVPPSessionRetainsSessionWhenPolicerCleanupFails(t *testing.T) {
	for _, tc := range []struct {
		name string
		fail func(*wiredSessionRecorder)
	}{
		{name: "unbind-fails", fail: func(r *wiredSessionRecorder) { r.failUnbind = true }},
		{name: "delete-fails", fail: func(r *wiredSessionRecorder) { r.failDelete = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := newWiredSessionRecorder()
			sess := &session{
				identity:  ppp.SessionIdentity{InterfaceName: "pppoe_session9", NativeIndex: 73},
				api:       &binaryAPI{open: rec.open},
				socket:    newControlSocket(&ownerStream{done: make(chan struct{})}),
				tables:    [2]uint32{41, 42},
				source:    17,
				sid:       19,
				mac:       [6]byte{2, 0, 0, 0, 0, 42},
				routes:    make(map[sessionRoute]struct{}),
				addresses: make(map[netip.Prefix]sessionRoute),
				release:   func() {},
				retain: func(err error) {
					rec.retainCalls++
					rec.retainedErr = err
				},
			}
			cmd, err := subscriber.NewRateOwnerCommand(RateOwnerCommand)
			if err != nil {
				t.Fatal(err)
			}
			policy, native, err := newPolicerRatePolicy(cmd, 73, "ze-pppoe/s73-19", sess.api)
			if err != nil {
				t.Fatal(err)
			}
			sess.rates = native
			rates, err := subscriber.NewRates(4_000_000, 2_000_000)
			if err != nil {
				t.Fatal(err)
			}
			tx, err := policy.Prepare(t.Context(), rates)
			if err != nil {
				t.Fatal(err)
			}
			if err := tx.Apply(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}

			tc.fail(rec)
			rec.requests = nil
			err = sess.Close()
			if err == nil {
				t.Fatal("expected Close error when policer cleanup fails")
			}
			if rec.retainCalls != 1 || rec.retainedErr == nil {
				t.Fatalf("expected retain to be called once, calls=%d err=%v", rec.retainCalls, rec.retainedErr)
			}
			for _, msg := range rec.requests {
				if del, ok := msg.(*pppoeapi.PppoeAddDelSession); ok && !del.IsAdd {
					t.Fatal("deleted VPP session interface while policer cleanup failed")
				}
			}
		})
	}
}

// TestVPPSessionProcessExitRetiresPolicerSlots proves process-exit cleanup
// retires policer ownership without issuing VPP API calls.
func TestVPPSessionProcessExitRetiresPolicerSlots(t *testing.T) {
	rec := newWiredSessionRecorder()
	client := &binaryAPI{open: rec.open}
	sess := &session{
		identity:  ppp.SessionIdentity{InterfaceName: "pppoe_session9", NativeIndex: 73},
		api:       client,
		socket:    newControlSocket(&ownerStream{done: make(chan struct{})}),
		tables:    [2]uint32{41, 42},
		source:    17,
		sid:       19,
		mac:       [6]byte{2, 0, 0, 0, 0, 43},
		routes:    make(map[sessionRoute]struct{}),
		addresses: make(map[netip.Prefix]sessionRoute),
		release:   func() {},
		retain:    func(error) { rec.retainCalls++ },
	}
	cmd, err := subscriber.NewRateOwnerCommand(RateOwnerCommand)
	if err != nil {
		t.Fatal(err)
	}
	policy, native, err := newPolicerRatePolicy(cmd, 73, "ze-pppoe/s73-19", sess.api)
	if err != nil {
		t.Fatal(err)
	}
	sess.rates = native
	rates, err := subscriber.NewRates(4_000_000, 2_000_000)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := policy.Prepare(t.Context(), rates)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	client.retired.Store(true)
	rec.requests = nil
	if err := sess.Close(); err != nil {
		t.Fatalf("unexpected error on exited VPP close: %v", err)
	}
	if len(rec.requests) != 0 {
		t.Fatalf("exited VPP close issued API requests: %v", rec.requests)
	}
	if !native.released() {
		t.Fatal("process exit did not clear policer slots")
	}
	if rec.retainCalls != 0 {
		t.Fatalf("process exit should not retain cleanup, retainCalls=%d", rec.retainCalls)
	}
}
