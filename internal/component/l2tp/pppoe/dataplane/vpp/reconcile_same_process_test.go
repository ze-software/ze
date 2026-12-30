// Design: docs/architecture/l2tp/bng-5-pppoe.md -- SameProcess VPP reconciliation
// Related: reconcile.go, reconcile_map.go, prepare.go -- generation-pinned process leases

package vpp

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/memclnt"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature"
	zememclnt "github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/memclnt"
	pppoeapi "github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/pppoe"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

type fakeProcessLease struct {
	mu      sync.Mutex
	id      uint64
	failErr error
	closed  int
}

func (l *fakeProcessLease) SameProcess(other processLease) (bool, error) {
	if l == nil {
		return false, errors.New("fake lease is nil")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.failErr != nil {
		return false, l.failErr
	}
	peer, ok := other.(*fakeProcessLease)
	if !ok || peer == nil {
		return false, errors.New("incompatible fake lease")
	}
	peer.mu.Lock()
	defer peer.mu.Unlock()
	if peer.failErr != nil {
		return false, peer.failErr
	}
	return l.id == peer.id, nil
}

func (l *fakeProcessLease) Close() error {
	l.mu.Lock()
	l.closed++
	l.mu.Unlock()
	return nil
}

func (l *fakeProcessLease) closeCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closed
}

type sameProcessWire struct {
	mu          sync.Mutex
	sessionRows []*pppoeapi.PppoeSessionDetails
	ifaceName   string
	bindings    map[uint32]uint32
	failSetIP   bool
	failRemove  bool
	adminCalls  int
	ipCalls     int
	sessionDels int
	bindingDels int
}

type sameProcessStream struct {
	ctx     context.Context
	wire    *sameProcessWire
	replies []api.Message
}

func (s *sameProcessStream) Context() context.Context { return s.ctx }

func (s *sameProcessStream) SendMsg(message api.Message) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	s.wire.mu.Lock()
	defer s.wire.mu.Unlock()
	switch req := message.(type) {
	case *pppoeapi.PppoeSessionDump:
		matchAll := uint32(req.SwIfIndex) == noInterface
		for _, row := range s.wire.sessionRows {
			if matchAll || uint32(req.SwIfIndex) == uint32(row.SwIfIndex) {
				s.replies = append(s.replies, row)
			}
		}
		s.replies = append(s.replies, &zememclnt.ControlPingReply{})
	case *interfaces.SwInterfaceDump:
		if s.wire.ifaceName != "" && len(s.wire.sessionRows) > 0 && uint32(req.SwIfIndex) == uint32(s.wire.sessionRows[0].SwIfIndex) {
			s.replies = append(s.replies, &interfaces.SwInterfaceDetails{
				SwIfIndex:     req.SwIfIndex,
				InterfaceName: s.wire.ifaceName,
			})
		}
		s.replies = append(s.replies, &memclnt.ControlPingReply{})
	case *interfaces.SwInterfaceSetFlags:
		s.wire.adminCalls++
		s.replies = append(s.replies, &interfaces.SwInterfaceSetFlagsReply{})
	case *feature.FeatureIsEnabled:
		if s.wire.failSetIP {
			return errors.New("feature read failed during quarantine")
		}
		s.replies = append(s.replies, &feature.FeatureIsEnabledReply{IsEnabled: true})
	case *feature.FeatureEnableDisable:
		if s.wire.failSetIP {
			return errors.New("feature disable failed during quarantine")
		}
		s.wire.ipCalls++
		s.replies = append(s.replies, &feature.FeatureEnableDisableReply{})
	case *pppoeapi.PppoeAddDelSession:
		if !req.IsAdd {
			if s.wire.failRemove {
				return errors.New("session remove failed")
			}
			s.wire.sessionDels++
			s.wire.sessionRows = nil
		}
		s.replies = append(s.replies, &pppoeapi.PppoeAddDelSessionReply{})
	case *pppoeapi.PppoeCpBindingDump:
		idx := uint32(req.SwIfIndex)
		dp := interface_types.InterfaceIndex(noInterface)
		cp := interface_types.InterfaceIndex(noInterface)
		retval := int32(api.INVALID_INTERFACE)
		for k, v := range s.wire.bindings {
			if idx == k || idx == v {
				dp = interface_types.InterfaceIndex(k)
				cp = interface_types.InterfaceIndex(v)
				retval = 0
				break
			}
		}
		s.replies = append(s.replies, &pppoeapi.PppoeCpBindingDetails{
			Retval:      retval,
			DpSwIfIndex: dp,
			CpSwIfIndex: cp,
		}, &zememclnt.ControlPingReply{})
	case *pppoeapi.PppoeAddDelCp:
		if req.IsAdd == 0 {
			s.wire.bindingDels++
			delete(s.wire.bindings, uint32(req.DpSwIfIndex))
		} else {
			if s.wire.bindings == nil {
				s.wire.bindings = make(map[uint32]uint32)
			}
			s.wire.bindings[uint32(req.DpSwIfIndex)] = uint32(req.CpSwIfIndex)
		}
		s.replies = append(s.replies, &pppoeapi.PppoeAddDelCpReply{})
	case *memclnt.ControlPing, *zememclnt.ControlPing:
	default:
		return errors.New("unexpected binapi message " + req.GetMessageName())
	}
	return nil
}

func (s *sameProcessStream) RecvMsg() (api.Message, error) {
	if len(s.replies) == 0 {
		return nil, errors.New("no mock reply queued")
	}
	reply := s.replies[0]
	s.replies = s.replies[1:]
	return reply, nil
}

func (*sameProcessStream) Close() error { return nil }

func newLeasedBinaryAPI(conn *vppcomp.Connector, gen uint64, lease processLease, wire *sameProcessWire) *binaryAPI {
	client := &binaryAPI{
		connector:  conn,
		generation: gen,
		lease:      lease,
		open: func(ctx context.Context) (api.Stream, error) {
			return &sameProcessStream{ctx: ctx, wire: wire}, nil
		},
	}
	client.leaseRefs.Store(1)
	return client
}

func isolateGlobalReconcileState(t *testing.T) {
	t.Helper()
	isolateReconciliation(t)
	<-preparedVPPMaps.gate
	savedEntries := make(map[controlMapKey]controlMapEntry, len(preparedVPPMaps.entries))
	maps.Copy(savedEntries, preparedVPPMaps.entries)
	preparedVPPMaps.entries = make(map[controlMapKey]controlMapEntry)
	preparedVPPMaps.gate <- struct{}{}
	t.Cleanup(func() {
		<-preparedVPPMaps.gate
		for k := range preparedVPPMaps.entries {
			clearMapReconciliation(k)
		}
		preparedVPPMaps.entries = savedEntries
		preparedVPPMaps.gate <- struct{}{}
	})
}

const sameProcessTestSID uint16 = 19

func retainPendingSession(t *testing.T, client *binaryAPI, owner *session) {
	t.Helper()
	mac := [6]byte{2, 0, 0, 0, 0, byte(sameProcessTestSID)}
	reservation, err := reserveMAC(mac, client)
	if err != nil {
		t.Fatal(err)
	}
	req := dataplane.Request{
		AccessName:    "wan",
		Device:        "Ethernet0",
		ControlDevice: "cp0",
		SessionID:     sameProcessTestSID,
		PeerMAC:       mac,
	}
	mutation := pendingMutation{
		api:     client,
		request: req,
		table:   41,
		access:  11,
		local:   [6]byte{2, 1, 1, 1, 1, 1},
		session: owner,
		failure: errors.New("disconnect interrupted cleanup"),
	}
	reservation.retain(mutation)
	item := retainedSession{reservation: reservation, mutation: reservation.pending}
	t.Cleanup(func() { releaseRetainedSession(item) })
}

func fullMatchSessionRow() *pppoeapi.PppoeSessionDetails {
	return &pppoeapi.PppoeSessionDetails{
		SwIfIndex:    73,
		EncapIfIndex: 11,
		SessionID:    sameProcessTestSID,
		ClientMac:    [6]byte{2, 0, 0, 0, 0, byte(sameProcessTestSID)},
		LocalMac:     [6]byte{2, 1, 1, 1, 1, 1},
		DecapVrfID:   41,
	}
}

// captureAPI must call RetainProcessForGeneration, refuse when process lease
// retention fails, and retain the returned lease until references release.
func TestCaptureAPIRetainsProcessLease(t *testing.T) {
	prevConn := activeConnectorFn
	prevWait := waitAPIConnectedFn
	prevGen := connectionGenerationFn
	prevRetain := retainProcessForGenerationFn
	t.Cleanup(func() {
		activeConnectorFn = prevConn
		waitAPIConnectedFn = prevWait
		connectionGenerationFn = prevGen
		retainProcessForGenerationFn = prevRetain
	})

	conn := &vppcomp.Connector{}
	activeConnectorFn = func() *vppcomp.Connector { return conn }
	waitAPIConnectedFn = func(context.Context, *vppcomp.Connector, time.Duration) error { return nil }
	connectionGenerationFn = func(*vppcomp.Connector) (uint64, error) { return 7, nil }

	wantErr := errors.New("pidfd retain failed")
	retainProcessForGenerationFn = func(*vppcomp.Connector, uint64) (processLease, error) {
		return nil, wantErr
	}
	if got, err := captureAPI(t.Context()); !errors.Is(err, wantErr) || got != nil {
		t.Fatalf("captureAPI error=(%v, %v), want %v", got, err, wantErr)
	}

	fake := &fakeProcessLease{id: 100}
	retainProcessForGenerationFn = func(gotConn *vppcomp.Connector, gen uint64) (processLease, error) {
		if gotConn != conn || gen != 7 {
			return nil, errors.New("unexpected connector or generation")
		}
		return fake, nil
	}
	client, err := captureAPI(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if client.lease != fake || client.generation != 7 || client.connector != conn {
		t.Fatalf("captured client=%+v, want lease=%v gen=7", client, fake)
	}
	client.releaseLeaseRef()
	if fake.closeCount() != 1 {
		t.Fatalf("lease closeCount=%d, want 1", fake.closeCount())
	}
}

// Form 1 reconnect to a new API generation of the same VPP process reconciles
// retained sessions via the current API after full identity verification.
func TestReconcileSameProcessReconnectCleansRetainedSession(t *testing.T) {
	isolateGlobalReconcileState(t)
	conn := &vppcomp.Connector{}
	leaseOld := &fakeProcessLease{id: 42}
	leaseCur := &fakeProcessLease{id: 42}
	wire := &sameProcessWire{
		sessionRows: []*pppoeapi.PppoeSessionDetails{fullMatchSessionRow()},
		ifaceName:   "pppoe0.73",
	}
	oldAPI := newLeasedBinaryAPI(conn, 1, leaseOld, wire)
	oldAPI.open = func(context.Context) (api.Stream, error) {
		return nil, errors.New("stale generation 1 stream used instead of current generation 2")
	}
	current := newLeasedBinaryAPI(conn, 2, leaseCur, wire)
	defer current.releaseLeaseRef()

	owner := &session{
		identity:      ppp.SessionIdentity{InterfaceName: "pppoe0.73", NativeIndex: 73},
		api:           oldAPI,
		leaseRetained: oldAPI.retainLeaseRef(),
		socket:        newControlSocket(&ownerStream{done: make(chan struct{})}),
		tables:        [2]uint32{41, 42},
		sid:           19,
		mac:           [6]byte{2, 0, 0, 0, 0, 19},
		routes:        make(map[sessionRoute]struct{}),
		addresses:     make(map[netip.Prefix]sessionRoute),
		closed:        true,
	}
	retainPendingSession(t, oldAPI, owner)
	_ = owner.socket.Close()
	if owner.leaseRetained {
		owner.leaseRetained = false
		oldAPI.releaseLeaseRef()
	}
	oldAPI.releaseLeaseRef()

	status, err := reconcileWithAPI(t.Context(), current)
	if err != nil {
		t.Fatal(err)
	}
	if status.PendingSessions != 0 || len(macReservations.held) != 0 {
		t.Fatalf("status=%+v held=%d, want clean reconciliation", status, len(macReservations.held))
	}
	if wire.sessionDels != 1 || wire.adminCalls == 0 {
		t.Fatalf("wire deletes=%d adminCalls=%d, want session removed over current API", wire.sessionDels, wire.adminCalls)
	}
	if leaseOld.closeCount() != 1 {
		t.Fatalf("old lease closeCount=%d, want 1", leaseOld.closeCount())
	}
}

// Form 1 reconnect to the same VPP process cleans up an owned unreferenced
// control-map binding from the previous API generation using current.
func TestReconcileSameProcessRemovesOwnedControlMap(t *testing.T) {
	isolateGlobalReconcileState(t)
	conn := &vppcomp.Connector{}
	leaseOld := &fakeProcessLease{id: 55}
	leaseCur := &fakeProcessLease{id: 55}
	wire := &sameProcessWire{bindings: map[uint32]uint32{11: 42}}
	oldAPI := newLeasedBinaryAPI(conn, 1, leaseOld, wire)
	oldAPI.open = func(context.Context) (api.Stream, error) {
		return nil, errors.New("stale generation 1 stream used")
	}
	current := newLeasedBinaryAPI(conn, 2, leaseCur, wire)
	defer current.releaseLeaseRef()

	key := controlMapKey{connector: conn, generation: 1, pair: controlPair{dataplane: 11, control: 42}}
	oldAPI.retainLeaseRef()
	<-preparedVPPMaps.gate
	preparedVPPMaps.entries[key] = &controlMapLeaseState{api: oldAPI, owned: true, references: 0}
	preparedVPPMaps.gate <- struct{}{}
	oldAPI.releaseLeaseRef()

	status, err := reconcileWithAPI(t.Context(), current)
	if err != nil {
		t.Fatal(err)
	}
	if status.PendingAccesses != 0 || wire.bindingDels != 1 {
		t.Fatalf("status=%+v bindingDels=%d, want control map deleted", status, wire.bindingDels)
	}
	if leaseOld.closeCount() != 1 {
		t.Fatalf("old lease closeCount=%d, want 1", leaseOld.closeCount())
	}
}

// Different physical VPP process (SameProcess returns false, nil) must refuse
// cleanup against the new generation and keep retained state intact.
func TestReconcileDifferentProcessRefusesCleanup(t *testing.T) {
	isolateGlobalReconcileState(t)
	conn := &vppcomp.Connector{}
	leaseOld := &fakeProcessLease{id: 100}
	leaseCur := &fakeProcessLease{id: 200}
	wire := &sameProcessWire{
		sessionRows: []*pppoeapi.PppoeSessionDetails{fullMatchSessionRow()},
		ifaceName:   "pppoe0.73",
		bindings:    map[uint32]uint32{11: 42},
	}
	oldAPI := newLeasedBinaryAPI(conn, 1, leaseOld, wire)
	current := newLeasedBinaryAPI(conn, 2, leaseCur, wire)
	defer current.releaseLeaseRef()

	owner := &session{
		identity:  ppp.SessionIdentity{InterfaceName: "pppoe0.73", NativeIndex: 73},
		api:       oldAPI,
		socket:    newControlSocket(&ownerStream{done: make(chan struct{})}),
		tables:    [2]uint32{41, 42},
		sid:       19,
		mac:       [6]byte{2, 0, 0, 0, 0, 19},
		routes:    make(map[sessionRoute]struct{}),
		addresses: make(map[netip.Prefix]sessionRoute),
		closed:    true,
	}
	retainPendingSession(t, oldAPI, owner)
	key := controlMapKey{connector: conn, generation: 1, pair: controlPair{dataplane: 11, control: 42}}
	oldAPI.retainLeaseRef()
	<-preparedVPPMaps.gate
	preparedVPPMaps.entries[key] = &controlMapLeaseState{api: oldAPI, owned: true, references: 0}
	preparedVPPMaps.gate <- struct{}{}

	status, err := reconcileWithAPI(t.Context(), current)
	if err == nil {
		t.Fatal("expected refusal when physical VPP process changed")
	}
	if status.PendingSessions != 1 || status.PendingAccesses != 1 {
		t.Fatalf("status=%+v, want retained session and access preserved", status)
	}
	if wire.sessionDels != 0 || wire.bindingDels != 0 || wire.adminCalls != 0 {
		t.Fatalf("wire=%+v, cleanup touched new process on SameProcess=false", wire)
	}
}

// SameProcess returning an error must fail closed without touching native state.
func TestReconcileComparisonErrorRetains(t *testing.T) {
	isolateGlobalReconcileState(t)
	conn := &vppcomp.Connector{}
	leaseOld := &fakeProcessLease{id: 100, failErr: errors.New("pidfd revoked")}
	leaseCur := &fakeProcessLease{id: 100}
	wire := &sameProcessWire{
		sessionRows: []*pppoeapi.PppoeSessionDetails{fullMatchSessionRow()},
		ifaceName:   "pppoe0.73",
	}
	oldAPI := newLeasedBinaryAPI(conn, 1, leaseOld, wire)
	current := newLeasedBinaryAPI(conn, 2, leaseCur, wire)
	defer current.releaseLeaseRef()

	owner := &session{
		identity:  ppp.SessionIdentity{InterfaceName: "pppoe0.73", NativeIndex: 73},
		api:       oldAPI,
		socket:    newControlSocket(&ownerStream{done: make(chan struct{})}),
		tables:    [2]uint32{41, 42},
		sid:       19,
		mac:       [6]byte{2, 0, 0, 0, 0, 19},
		routes:    make(map[sessionRoute]struct{}),
		addresses: make(map[netip.Prefix]sessionRoute),
		closed:    true,
	}
	retainPendingSession(t, oldAPI, owner)

	status, err := reconcileWithAPI(t.Context(), current)
	if err == nil {
		t.Fatal("expected error when SameProcess fails")
	}
	if status.PendingSessions != 1 || wire.sessionDels != 0 || wire.adminCalls != 0 {
		t.Fatalf("status=%+v wire=%+v, expected strict retention on comparison error", status, wire)
	}
}

// Identity mismatch (interface name changed at retained SwIfIndex) must refuse
// cleanup even on the same physical VPP process.
func TestReconcileSameProcessIdentityMismatchRetains(t *testing.T) {
	isolateGlobalReconcileState(t)
	conn := &vppcomp.Connector{}
	leaseOld := &fakeProcessLease{id: 77}
	leaseCur := &fakeProcessLease{id: 77}
	wire := &sameProcessWire{
		sessionRows: []*pppoeapi.PppoeSessionDetails{fullMatchSessionRow()},
		ifaceName:   "pppoe0.99",
	}
	oldAPI := newLeasedBinaryAPI(conn, 1, leaseOld, wire)
	current := newLeasedBinaryAPI(conn, 2, leaseCur, wire)
	defer current.releaseLeaseRef()

	owner := &session{
		identity:  ppp.SessionIdentity{InterfaceName: "pppoe0.73", NativeIndex: 73},
		api:       oldAPI,
		socket:    newControlSocket(&ownerStream{done: make(chan struct{})}),
		tables:    [2]uint32{41, 42},
		sid:       19,
		mac:       [6]byte{2, 0, 0, 0, 0, 19},
		routes:    make(map[sessionRoute]struct{}),
		addresses: make(map[netip.Prefix]sessionRoute),
		closed:    true,
	}
	retainPendingSession(t, oldAPI, owner)

	status, err := reconcileWithAPI(t.Context(), current)
	if err == nil {
		t.Fatal("expected refusal when interface name at retained index changed")
	}
	if status.PendingSessions != 1 || wire.sessionDels != 0 || wire.adminCalls != 0 {
		t.Fatalf("status=%+v wire=%+v, expected no cleanup after identity mismatch", status, wire)
	}
}

// E-1 Option B: on a same-process reconnect with an owned control mapping and
// exact full-field readback (unset ClientIP), reconcile quarantines, deletes
// the orphaned unknown creation, and frees the MAC reservation.
func TestReconcileUnknownCreationForm1OptionBCleansFullMatch(t *testing.T) {
	isolateGlobalReconcileState(t)
	conn := &vppcomp.Connector{}
	leaseOld := &fakeProcessLease{id: 88}
	leaseCur := &fakeProcessLease{id: 88}
	wire := &sameProcessWire{
		sessionRows: []*pppoeapi.PppoeSessionDetails{fullMatchSessionRow()},
	}
	oldAPI := newLeasedBinaryAPI(conn, 1, leaseOld, wire)
	current := newLeasedBinaryAPI(conn, 2, leaseCur, wire)
	defer current.releaseLeaseRef()

	key := controlMapKey{connector: conn, generation: 2, pair: controlPair{dataplane: 11, control: 42}}
	current.retainLeaseRef()
	<-preparedVPPMaps.gate
	preparedVPPMaps.entries[key] = &controlMapLeaseState{api: current, owned: true, references: 1}
	preparedVPPMaps.gate <- struct{}{}

	retainPendingSession(t, oldAPI, nil)

	status, err := reconcileWithAPI(t.Context(), current)
	if err != nil {
		t.Fatal(err)
	}
	if status.PendingSessions != 0 || len(macReservations.held) != 0 {
		t.Fatalf("status=%+v held=%d, expected MAC reservation freed after E-1 Option B delete", status, len(macReservations.held))
	}
	if wire.adminCalls == 0 || wire.sessionDels != 1 {
		t.Fatalf("wire=%+v, expected quarantine + single delete", wire)
	}
}

// E-1 fail-closed guards: missing/borrowed/unconfirmed control mapping,
// mismatched fields, non-zero ClientIP, duplicate rows, or quarantine failure
// must retain the MAC without deleting the VPP session.
func TestReconcileUnknownCreationRefusesPartialOrUnowned(t *testing.T) {
	cases := []struct {
		name      string
		setupMaps func(conn *vppcomp.Connector, current *binaryAPI)
		rows      func() []*pppoeapi.PppoeSessionDetails
		failSetIP bool
	}{
		{
			name:      "no_control_map",
			setupMaps: func(*vppcomp.Connector, *binaryAPI) {},
			rows: func() []*pppoeapi.PppoeSessionDetails {
				return []*pppoeapi.PppoeSessionDetails{fullMatchSessionRow()}
			},
		},
		{
			name: "borrowed_control_map",
			setupMaps: func(conn *vppcomp.Connector, current *binaryAPI) {
				key := controlMapKey{connector: conn, generation: 2, pair: controlPair{dataplane: 11, control: 42}}
				preparedVPPMaps.entries[key] = &controlMapLeaseState{api: current, owned: false, references: 1}
			},
			rows: func() []*pppoeapi.PppoeSessionDetails {
				return []*pppoeapi.PppoeSessionDetails{fullMatchSessionRow()}
			},
		},
		{
			name: "unconfirmed_control_map",
			setupMaps: func(conn *vppcomp.Connector, current *binaryAPI) {
				key := controlMapKey{connector: conn, generation: 2, pair: controlPair{dataplane: 11, control: 42}}
				preparedVPPMaps.entries[key] = &controlMapUnconfirmed{api: current, failure: errors.New("unconfirmed")}
			},
			rows: func() []*pppoeapi.PppoeSessionDetails {
				return []*pppoeapi.PppoeSessionDetails{fullMatchSessionRow()}
			},
		},
		{
			name: "nonzero_client_ip",
			setupMaps: func(conn *vppcomp.Connector, current *binaryAPI) {
				key := controlMapKey{connector: conn, generation: 2, pair: controlPair{dataplane: 11, control: 42}}
				preparedVPPMaps.entries[key] = &controlMapLeaseState{api: current, owned: true, references: 1}
			},
			rows: func() []*pppoeapi.PppoeSessionDetails {
				row := fullMatchSessionRow()
				row.ClientIP = ip_types.NewAddress(net.IPv4(10, 0, 0, 2))
				return []*pppoeapi.PppoeSessionDetails{row}
			},
		},
		{
			name: "mismatched_local_mac",
			setupMaps: func(conn *vppcomp.Connector, current *binaryAPI) {
				key := controlMapKey{connector: conn, generation: 2, pair: controlPair{dataplane: 11, control: 42}}
				preparedVPPMaps.entries[key] = &controlMapLeaseState{api: current, owned: true, references: 1}
			},
			rows: func() []*pppoeapi.PppoeSessionDetails {
				row := fullMatchSessionRow()
				row.LocalMac = [6]byte{2, 9, 9, 9, 9, 9}
				return []*pppoeapi.PppoeSessionDetails{row}
			},
		},
		{
			name: "duplicate_rows",
			setupMaps: func(conn *vppcomp.Connector, current *binaryAPI) {
				key := controlMapKey{connector: conn, generation: 2, pair: controlPair{dataplane: 11, control: 42}}
				preparedVPPMaps.entries[key] = &controlMapLeaseState{api: current, owned: true, references: 1}
			},
			rows: func() []*pppoeapi.PppoeSessionDetails {
				return []*pppoeapi.PppoeSessionDetails{fullMatchSessionRow(), fullMatchSessionRow()}
			},
		},
		{
			name: "quarantine_failure",
			setupMaps: func(conn *vppcomp.Connector, current *binaryAPI) {
				key := controlMapKey{connector: conn, generation: 2, pair: controlPair{dataplane: 11, control: 42}}
				preparedVPPMaps.entries[key] = &controlMapLeaseState{api: current, owned: true, references: 1}
			},
			rows: func() []*pppoeapi.PppoeSessionDetails {
				return []*pppoeapi.PppoeSessionDetails{fullMatchSessionRow()}
			},
			failSetIP: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isolateGlobalReconcileState(t)
			conn := &vppcomp.Connector{}
			leaseOld := &fakeProcessLease{id: 88}
			leaseCur := &fakeProcessLease{id: 88}
			wire := &sameProcessWire{
				sessionRows: tc.rows(),
				failSetIP:   tc.failSetIP,
			}
			oldAPI := newLeasedBinaryAPI(conn, 1, leaseOld, wire)
			current := newLeasedBinaryAPI(conn, 2, leaseCur, wire)
			defer current.releaseLeaseRef()

			<-preparedVPPMaps.gate
			tc.setupMaps(conn, current)
			preparedVPPMaps.gate <- struct{}{}

			retainPendingSession(t, oldAPI, nil)

			status, err := reconcileWithAPI(t.Context(), current)
			if err == nil {
				t.Fatal("expected refusal for E-1 guard failure")
			}
			if status.PendingSessions != 1 || wire.sessionDels != 0 {
				t.Fatalf("status=%+v dels=%d, expected retained reservation and zero deletes", status, wire.sessionDels)
			}
		})
	}
}

// Prepare must reconcile retained same-process resources before acquiring a
// fresh control-map lease on the new generation.
func TestPrepareReconcilesRetainedFirst(t *testing.T) {
	isolateGlobalReconcileState(t)
	conn := &vppcomp.Connector{}
	leaseOld := &fakeProcessLease{id: 99}
	leaseCur := &fakeProcessLease{id: 99}
	wire := &sameProcessWire{
		bindings: map[uint32]uint32{11: 42},
	}
	oldAPI := newLeasedBinaryAPI(conn, 1, leaseOld, wire)
	current := newLeasedBinaryAPI(conn, 2, leaseCur, wire)

	oldKey := controlMapKey{connector: conn, generation: 1, pair: controlPair{dataplane: 11, control: 42}}
	oldAPI.retainLeaseRef()
	<-preparedVPPMaps.gate
	preparedVPPMaps.entries[oldKey] = &controlMapLeaseState{api: oldAPI, owned: true, references: 0}
	preparedVPPMaps.gate <- struct{}{}
	oldAPI.releaseLeaseRef()

	binding := iface.NewTestBinding("wan", "Ethernet0.100", "vpp", 11)
	binding.OperMAC = "02:01:01:01:01:01"
	binding.MTU = 1600
	pair := iface.LCPPair{
		DataplaneIndex:    11,
		ControlPlaneIndex: 42,
		LinuxIndex:        73,
		ControlDevice:     "cp0.100",
		Namespace:         "dataplane",
	}
	control := controlLink{name: "cp0.100", index: 73, mac: [6]byte{2, 1, 1, 1, 1, 1}, mtu: 1500}
	preps := &accessPreparations{records: make(map[string]*accessPreparation)}

	access, err := prepareAccess(t.Context(), "wan", accessPreparationOps{
		resolve:   func(context.Context, string) (iface.Binding, iface.LCPPair, error) { return binding, pair, nil },
		control:   func(context.Context, iface.LCPPair) (controlLink, error) { return control, nil },
		api:       func(context.Context) (*binaryAPI, error) { return current, nil },
		reconcile: reconcileWithAPI,
	}, preps, preparedVPPMaps)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = access.Close() })
	if wire.bindingDels != 1 {
		t.Fatalf("bindingDels=%d, want retained control map removed before new acquire", wire.bindingDels)
	}
}
