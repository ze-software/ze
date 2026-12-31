// Design: docs/architecture/l2tp/bng-5-pppoe.md -- OD-2 backend failure lifecycle
// Related: subsystem_lifecycle.go, server.go, register_doctor_codes.go

package pppoe

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/ze"
)

var lifecycleBackendSeq atomic.Int64

type lifecycleAccessOwner struct {
	t       *testing.T
	mu      sync.Mutex
	closed  int
	onOpen  func(context.Context, dataplane.Request) (dataplane.OpenedSession, error)
	onClose func() error
}

func (o *lifecycleAccessOwner) Open(ctx context.Context, req dataplane.Request) (dataplane.OpenedSession, error) {
	if o.onOpen != nil {
		return o.onOpen(ctx, req)
	}
	return fixtureOpened(o.t, "ppp-lifecycle"), nil
}

func (o *lifecycleAccessOwner) Close() error {
	o.mu.Lock()
	o.closed++
	fn := o.onClose
	o.mu.Unlock()
	if fn != nil {
		return fn()
	}
	return nil
}

func (o *lifecycleAccessOwner) closeCount() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.closed
}

func stubLifecycleDiscoverySockets(t *testing.T) {
	t.Helper()
	prevOpen := openDiscoverySocketFn
	prevTimeout := setDiscoveryRecvTimeoutFn
	prevRead := readDiscoveryFrameFn
	prevClose := closeDiscoverySocketFn
	t.Cleanup(func() {
		openDiscoverySocketFn = prevOpen
		setDiscoveryRecvTimeoutFn = prevTimeout
		readDiscoveryFrameFn = prevRead
		closeDiscoverySocketFn = prevClose
		clearBackendLost()
	})
	openDiscoverySocketFn = func(string) (int, error) { return 999, nil }
	setDiscoveryRecvTimeoutFn = func(int, time.Duration) error { return nil }
	readDiscoveryFrameFn = func(int, []byte) (int, int, error) {
		time.Sleep(10 * time.Millisecond)
		return 0, 0, syscall.EAGAIN
	}
	closeDiscoverySocketFn = func(int) {}
}

type lifecycleHarness struct {
	sub            *Subsystem
	watch          *dataplane.LifecycleWatch
	bus            *recordBus
	signals        dataplane.LifecycleSignals
	backendName    string
	prepareCalls   atomic.Int32
	reconcileCalls atomic.Int32
}

func startLifecycleHarness(
	t *testing.T,
	onPrepare func(attempt int32, owner *lifecycleAccessOwner) error,
	onOpen func(context.Context, dataplane.Request) (dataplane.OpenedSession, error),
) *lifecycleHarness {
	t.Helper()
	stubLifecycleDiscoverySockets(t)
	h := &lifecycleHarness{
		bus:         newRecordBus(),
		backendName: fmt.Sprintf("lifecycle-test-%d", lifecycleBackendSeq.Add(1)),
	}
	sigCh := make(chan dataplane.LifecycleSignals, 1)
	err := dataplane.RegisterSessionDataplane(
		h.backendName,
		func(_ context.Context, name string) (dataplane.Access, error) {
			attempt := h.prepareCalls.Add(1)
			owner := &lifecycleAccessOwner{t: t, onOpen: onOpen}
			if onPrepare != nil {
				if err := onPrepare(attempt, owner); err != nil {
					return nil, err
				}
			}
			return dataplane.NewAccess(dataplane.AccessInfo{
				Device:           "dp-" + name,
				ControlDevice:    "cp-" + name,
				Namespace:        "",
				DiscoveryIfIndex: 7,
				HWAddr:           [6]byte{2, 0, 0, 0, 0, 7},
				MTU:              1500,
			}, owner)
		},
		func(_ ze.EventBus, signals dataplane.LifecycleSignals) (func(), error) {
			select {
			case sigCh <- signals:
			default:
			}
			return func() {}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := dataplane.RegisterSessionReconciler(h.backendName, func(context.Context) error {
		h.reconcileCalls.Add(1)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	backend, err := dataplane.LookupSessionDataplane(h.backendName)
	if err != nil {
		t.Fatal(err)
	}
	selectAccessConfigurationBackend(t, backend)

	sub := NewSubsystem(Parameters{
		Enabled:       true,
		ACName:        "ze-ac",
		AllowNoAuth:   true,
		AuthMethod:    ppp.AuthMethodNone,
		CookieTimeout: 60 * time.Second,
		PADIRateLimit: 100,
		Interfaces: []InterfaceConfig{{
			Name:              "eth0",
			MaxSessions:       64,
			MaxSessionsPerMAC: 4,
		}},
	})
	if err := sub.Start(t.Context(), h.bus, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sub.Stop(context.Background()); err != nil {
			t.Errorf("subsystem stop failed: %v", err)
		}
	})
	h.sub = sub
	sub.lifecycleMu.Lock()
	h.watch = sub.lifecycleWatch
	sub.lifecycleMu.Unlock()
	select {
	case h.signals = <-sigCh:
	case <-time.After(2 * time.Second):
		t.Fatal("lifecycle subscription never received signals")
	}
	return h
}

func waitForCondition(t *testing.T, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func buildSignedPADR(srv *InterfaceServer, clientMAC [EthALen]byte) *Packet {
	cookie := GenerateCookie(srv.cookieKey, srv.hwAddr[:], clientMAC[:], nil)
	return &Packet{
		Code:   CodePADR,
		SID:    0,
		SrcMAC: clientMAC,
		DstMAC: srv.hwAddr,
		Tags: []Tag{
			{Type: TagServiceName, Value: nil},
			{Type: TagACCookie, Value: cookie},
			{Type: TagHostUniq, Value: []byte("host-uniq")},
		},
	}
}

func countDiscoveryCode(frames [][]byte, code uint8) int {
	n := 0
	for _, raw := range frames {
		pkt, err := ParseDiscovery(raw)
		if err == nil && pkt.Code == code {
			n++
		}
	}
	return n
}

func countAcceptedPADS(frames [][]byte) int {
	n := 0
	for _, raw := range frames {
		pkt, err := ParseDiscovery(raw)
		if err == nil && pkt.Code == CodePADS && pkt.SID != 0 {
			n++
		}
	}
	return n
}

func (h *lifecycleHarness) currentServer() *InterfaceServer {
	h.sub.mu.Lock()
	defer h.sub.mu.Unlock()
	return h.sub.servers[7]
}

func (h *lifecycleHarness) discoveryPaused() bool {
	h.sub.dispatchMu.Lock()
	defer h.sub.dispatchMu.Unlock()
	return h.sub.discoveryPaused
}

// Form 1 (Hold -> Resumed) and Form 2 (Lost -> Ready) must invoke the
// backend's registered Reconcile hook and re-open admission cleanly.
func TestPPPoEVPPReconcileOnReconnect(t *testing.T) {
	h := startLifecycleHarness(t, nil, nil)
	if h.reconcileCalls.Load() != 0 {
		t.Fatalf("unexpected reconcileCalls=%d at start", h.reconcileCalls.Load())
	}

	// Form 1: Hold -> Resumed reconciles in background and re-admits.
	h.signals.Hold()
	waitForCondition(t, "Form 1 Hold", func() bool {
		return h.watch.Snapshot().Held()
	})
	h.signals.Resumed()
	waitForCondition(t, "Form 1 Reconcile + Admit", func() bool {
		return h.reconcileCalls.Load() >= 1 && h.watch.Snapshot().Admitted()
	})

	// Form 2: Lost -> Ready drains, reconciles before preparing accesses, clears doctor warning.
	h.signals.Lost()
	waitForCondition(t, "Form 2 drain + doctor-pppoe-backend-lost", func() bool {
		return h.currentServer() == nil && len(checkBackendLost(diagnostic.DoctorCheckContext{})) == 1
	})
	h.signals.Ready()
	waitForCondition(t, "Form 2 Reconcile + recovery", func() bool {
		return h.reconcileCalls.Load() >= 2 && h.currentServer() != nil && h.watch.Snapshot().Admitted()
	})
	if diags := checkBackendLost(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Fatalf("expected doctor-pppoe-backend-lost cleared after recovery, got %+v", diags)
	}
}

// A backend loss delivered mid-PADR (during openSession) must fence
// publication and emit zero PADS frames.
func TestLossDuringPADRPublishesNoPADS(t *testing.T) {
	inOpen := make(chan struct{})
	releaseOpen := make(chan struct{})
	h := startLifecycleHarness(t, nil, func(_ context.Context, _ dataplane.Request) (dataplane.OpenedSession, error) {
		close(inOpen)
		<-releaseOpen
		return fixtureOpened(t, "ppp-mid-padr"), nil
	})

	srv := h.currentServer()
	var framesMu sync.Mutex
	var sentFrames [][]byte
	srv.sendFrameFn = func(frame []byte) {
		framesMu.Lock()
		sentFrames = append(sentFrames, append([]byte(nil), frame...))
		framesMu.Unlock()
	}

	padr := buildSignedPADR(srv, [EthALen]byte{0x02, 0x10, 0x00, 0x00, 0x00, 0x01})
	padrDone := make(chan struct{})
	go func() {
		defer close(padrDone)
		srv.HandleDiscovery(padr)
	}()

	<-inOpen
	h.signals.Lost()
	close(releaseOpen)
	<-padrDone

	framesMu.Lock()
	padsCount := countDiscoveryCode(sentFrames, CodePADS)
	framesMu.Unlock()
	if padsCount != 0 {
		t.Fatalf("published %d PADS frames after mid-PADR backend loss", padsCount)
	}
	waitForCondition(t, "post-loss drain clears mid-PADR admission", func() bool {
		return h.currentServer() == nil && srv.sessions.Count() == 0
	})
}

// Ready arriving while Form 2 session drain is still running must wait until
// every session teardown (without PADT) and access close finishes before preparing recovery accesses.
func TestReadyBeforeDrainFinishesWaits(t *testing.T) {
	allowAccessClose := make(chan struct{})
	drainClosingAccess := make(chan struct{})
	var onceClose sync.Once
	h := startLifecycleHarness(t, func(attempt int32, owner *lifecycleAccessOwner) error {
		if attempt == 1 {
			owner.onClose = func() error {
				onceClose.Do(func() { close(drainClosingAccess) })
				<-allowAccessClose
				return nil
			}
		}
		return nil
	}, nil)

	srv := h.currentServer()
	var padts atomic.Int32
	srv.sendFrameFn = func(frame []byte) {
		if pkt, err := ParseDiscovery(frame); err == nil && pkt.Code == CodePADT {
			padts.Add(1)
		}
	}
	downs := make(chan *subevents.SessionDownPayload, 2)
	subevents.SessionDown.Subscribe(h.bus, func(p *subevents.SessionDownPayload) { downs <- p })

	sess := &Session{
		SubscriberID: pppoeSessionID(srv.ifIndex, 17),
		SID:          17,
		MAC:          net.HardwareAddr{0x02, 0x20, 0x00, 0x00, 0x00, 0x11},
		IfName:       "eth0",
		Opened:       fixtureOpened(t, "ppp-drain-wait"),
	}
	if err := srv.sessions.Add(sess); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove(sess.SubscriberID) })

	fOwner := fixtureCurrentStart(t, srv, sess, &fixtureCurrentStartConfig{method: ppp.AuthMethodNone, dual: false})
	fOwner.authenticate(t, &fixtureCurrentAuthConfig{username: "alice"})
	h.sub.handlePPPEvent(fOwner.up(t))

	stopForward := make(chan struct{})
	forwardDone := make(chan struct{})
	t.Cleanup(func() {
		close(stopForward)
		<-forwardDone
	})
	go func() {
		defer close(forwardDone)
		for {
			select {
			case <-stopForward:
				return
			case ev, ok := <-fOwner.driver.EventsOut():
				if !ok {
					return
				}
				h.sub.handlePPPEvent(ev)
			}
		}
	}()

	h.signals.Lost()
	<-drainClosingAccess
	h.signals.Ready()

	time.Sleep(60 * time.Millisecond)
	if got := h.prepareCalls.Load(); got != 1 {
		t.Fatalf("recovery called Prepare before drain finished (prepareCalls=%d)", got)
	}
	close(allowAccessClose)

	waitForCondition(t, "recovery Prepare runs after drain finishes", func() bool {
		return h.prepareCalls.Load() == 2 && h.currentServer() != nil
	})
	if padts.Load() != 0 {
		t.Fatalf("sent %d PADT frames during Form 2 backend loss drain, want 0", padts.Load())
	}
	select {
	case down := <-downs:
		if down.Cause != l2tpevents.TerminateCauseLostService {
			t.Fatalf("SessionDown Cause=%d, want TerminateCauseLostService (%d)", down.Cause, l2tpevents.TerminateCauseLostService)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SessionDown after Form 2 drain")
	}
}

// A second Lost arriving while recoverBackend is preparing accesses must abort
// publication, close the newly prepared access, keep discovery paused, and wait for the next Ready.
func TestSecondLossDuringRecoveryRefusesAdmission(t *testing.T) {
	var ownerMu sync.Mutex
	var secondOwner *lifecycleAccessOwner
	var h *lifecycleHarness
	h = startLifecycleHarness(t, func(attempt int32, owner *lifecycleAccessOwner) error {
		if attempt == 2 {
			ownerMu.Lock()
			secondOwner = owner
			ownerMu.Unlock()
			h.signals.Lost()
		}
		return nil
	}, nil)

	h.signals.Lost()
	waitForCondition(t, "first outage drained", func() bool {
		return h.currentServer() == nil
	})

	h.signals.Ready()
	waitForCondition(t, "second loss closed aborted recovery access", func() bool {
		ownerMu.Lock()
		owner := secondOwner
		ownerMu.Unlock()
		return owner != nil && owner.closeCount() == 1
	})
	if h.currentServer() != nil || !h.discoveryPaused() {
		t.Fatalf("recovery admitted server despite second Lost: server=%v paused=%v", h.currentServer(), h.discoveryPaused())
	}

	h.signals.Ready()
	waitForCondition(t, "third recovery succeeds", func() bool {
		return h.prepareCalls.Load() == 3 && h.currentServer() != nil && !h.discoveryPaused()
	})
}

// Form 1 (Hold -> Resumed) fences new PADRs without tearing down existing
// sessions, then re-opens admission after reconciliation completes.
func TestForm1HoldAndAdoptKeepsSessionsAlive(t *testing.T) {
	h := startLifecycleHarness(t, nil, nil)
	srv := h.currentServer()

	var framesMu sync.Mutex
	var sentFrames [][]byte
	srv.sendFrameFn = func(frame []byte) {
		framesMu.Lock()
		sentFrames = append(sentFrames, append([]byte(nil), frame...))
		framesMu.Unlock()
	}

	sess := &Session{
		SubscriberID: pppoeSessionID(srv.ifIndex, 21),
		SID:          21,
		MAC:          net.HardwareAddr{0x02, 0x30, 0x00, 0x00, 0x00, 0x01},
		IfName:       "eth0",
		Opened:       fixtureOpened(t, "ppp-form1"),
	}
	if err := srv.sessions.Add(sess); err != nil {
		t.Fatal(err)
	}

	h.signals.Hold()
	waitForCondition(t, "Form 1 Hold active", func() bool {
		return h.watch.Snapshot().Held()
	})

	padrHeld := buildSignedPADR(srv, [EthALen]byte{0x02, 0x30, 0x00, 0x00, 0x00, 0x02})
	srv.HandleDiscovery(padrHeld)

	if srv.sessions.Lookup(21) == nil || srv.sessions.Count() != 1 {
		t.Fatalf("existing session torn down or new session admitted during Form 1 Hold (count=%d)", srv.sessions.Count())
	}
	framesMu.Lock()
	padsWhileHeld := countAcceptedPADS(sentFrames)
	framesMu.Unlock()
	if padsWhileHeld != 0 {
		t.Fatalf("expected 0 accepted PADS during Form 1 Hold, got %d", padsWhileHeld)
	}
	if diags := checkBackendLost(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Fatalf("Form 1 Hold unexpectedly raised doctor-pppoe-backend-lost: %+v", diags)
	}

	h.signals.Resumed()
	waitForCondition(t, "Form 1 Adopted completes Reconcile + Admit", func() bool {
		return h.reconcileCalls.Load() >= 1 && h.watch.Snapshot().Admitted()
	})

	padrResumed := buildSignedPADR(srv, [EthALen]byte{0x02, 0x30, 0x00, 0x00, 0x00, 0x03})
	srv.HandleDiscovery(padrResumed)

	framesMu.Lock()
	padsAfterAdopt := countAcceptedPADS(sentFrames)
	framesMu.Unlock()
	if padsAfterAdopt != 1 || srv.sessions.Count() != 2 {
		t.Fatalf("after Form 1 Adopt: pads=%d sessions=%d, want 1 and 2", padsAfterAdopt, srv.sessions.Count())
	}
}

// Clean Form 2 backend loss drain must emit codeDoctorPPPoEBackendLost to the
// subsystem log even when session and access closes return no error.
func TestDrainForBackendLossLogsDoctorCode(t *testing.T) {
	t.Cleanup(clearBackendLost)
	var logBuf bytes.Buffer
	sub := NewSubsystem(Parameters{})
	sub.logger = slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	stop := make(chan struct{})
	sub.lifecycleStop = stop

	if !sub.drainForBackendLoss(stop) {
		t.Fatal("drainForBackendLoss returned false for active lifecycle stop")
	}
	if !strings.Contains(logBuf.String(), codeDoctorPPPoEBackendLost) {
		t.Fatalf("clean drainForBackendLoss log missing %q: %s", codeDoctorPPPoEBackendLost, logBuf.String())
	}
}
