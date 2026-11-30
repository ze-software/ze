// Design: docs/architecture/l2tp/subscriber-session-model.md -- PPPoE lifecycle publication
//
// Goal: prove that a PPPoE teardown publishes the identifier pair the address
// pool allocated under, because that is what makes the release reachable.
// Method: drive Subsystem.handlePPPEvent, the entry point the driver's event
// consumer calls, and read the payload off a recording bus.
//
// The consumer half is proven in internal/component/l2tp/plugins/pool:
// TestPoolReleasesPPPoEAddressOnSessionDown releases on exactly the pair
// asserted here.

package pppoe

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/pkg/ze"
)

// recordBus is an EventBus that dispatches to in-process subscribers only,
// which is what the engine bus does for the pool plugin.
type recordBus struct {
	mu       sync.Mutex
	handlers map[string][]func(any)
}

var _ ze.EventBus = (*recordBus)(nil)

func newRecordBus() *recordBus {
	return &recordBus{handlers: make(map[string][]func(any))}
}

func (b *recordBus) Emit(namespace, eventType string, payload any) (int, error) {
	key := namespace + "/" + eventType
	b.mu.Lock()
	src := b.handlers[key]
	hs := make([]func(any), len(src))
	copy(hs, src)
	b.mu.Unlock()
	for _, h := range hs {
		h(payload)
	}
	return 0, nil
}

func (b *recordBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	key := namespace + "/" + eventType
	b.mu.Lock()
	b.handlers[key] = append(b.handlers[key], handler)
	b.mu.Unlock()
	return func() {}
}

// newTestSubsystem builds a subsystem holding one interface server, with the
// discovery socket closed (-1) so any PADT it sends fails harmlessly.
func newTestSubsystem(t *testing.T, bus ze.EventBus, ifIndex int) *Subsystem {
	t.Helper()
	logger := slog.Default()
	srv := &InterfaceServer{
		ifName:   "eth0",
		ifIndex:  ifIndex,
		sessions: newSessionTable("eth0", 0),
		acName:   "ze-test",
		discFD:   -1,
		logger:   logger,
	}
	return &Subsystem{
		logger:  logger,
		discFD:  -1,
		servers: map[int]*InterfaceServer{ifIndex: srv},
		bus:     bus,
	}
}

// VALIDATES: AC-1 -- a PPPoE session that comes up and goes down publishes
// subevents.SessionDown carrying the pool's allocation key.
// PREVENTS: regression to the state where PPPoE emitted a session-down whose
// Session left AccessIfIndex unset, so every consumer keyed on the PPP
// driver's request pair read (0, sid) and released nothing.
func TestPPPoESessionDownPublishesPoolKey(t *testing.T) {
	const ifIndex = 7
	const sid = uint16(42)

	bus := newRecordBus()
	sub := newTestSubsystem(t, bus, ifIndex)

	mac := net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x01}
	srv := sub.servers[ifIndex]
	if err := srv.sessions.Add(&Session{SID: sid, MAC: mac, IfName: "eth0", Opened: fixtureOpened(t, "ppp3")}); err != nil {
		t.Fatalf("seed session table: %v", err)
	}
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove(pppoeSessionID(ifIndex, sid)) })

	var down *subevents.SessionDownPayload
	subevents.SessionDown.Subscribe(bus, func(p *subevents.SessionDownPayload) { down = p })

	owner := fixtureCurrentStart(t, srv, srv.sessions.Lookup(sid), &fixtureCurrentStartConfig{method: ppp.AuthMethodNone, dual: false})
	owner.authenticate(t, &fixtureCurrentAuthConfig{username: ""})
	sub.handlePPPEvent(owner.up(t))
	if _, ok := subscriber.DefaultRegistry.Get(pppoeSessionID(ifIndex, sid)); !ok {
		t.Fatal("session-up did not register the session")
	}

	sub.handlePPPEvent(owner.down(t))

	if down == nil {
		t.Fatal("session-down published no subscriber event")
	}
	// The pool allocated under the pair ppp.EventIPRequest carried, which
	// startPPPoEPoolDrain forwards straight from the driver: (ifindex, sid).
	tunnelID, sessionID := down.Session.PPPKey()
	if tunnelID != uint16(ifIndex) || sessionID != sid {
		t.Fatalf("PPPKey = (%d, %d), want (%d, %d)", tunnelID, sessionID, ifIndex, sid)
	}
	if down.Session.AccessType != subscriber.AccessPPPoE {
		t.Fatalf("AccessType = %q, want %q", down.Session.AccessType, subscriber.AccessPPPoE)
	}
	if _, ok := subscriber.DefaultRegistry.Get(pppoeSessionID(ifIndex, sid)); ok {
		t.Fatal("session-down left the session in the registry")
	}
}

// VALIDATES: AC-1 -- a session torn down before it reached session-up still
// publishes, because IPCP has already taken an address for it.
// PREVENTS: a leak on the NCP-failure path, where the registry holds no entry
// and a registry-gated publication would emit nothing at all.
func TestPPPoESessionDownPublishesWithoutSessionUp(t *testing.T) {
	const ifIndex = 9
	const sid = uint16(11)

	bus := newRecordBus()
	sub := newTestSubsystem(t, bus, ifIndex)

	var down *subevents.SessionDownPayload
	subevents.SessionDown.Subscribe(bus, func(p *subevents.SessionDownPayload) { down = p })

	server := sub.servers[ifIndex]
	session := &Session{SID: sid, Opened: fixtureOpened(t, "ppp-before-up"), State: StateSession}
	if err := server.sessions.Add(session); err != nil {
		t.Fatal(err)
	}
	owner := fixtureCurrentStart(t, server, session, &fixtureCurrentStartConfig{method: ppp.AuthMethodNone, dual: true})
	owner.authenticate(t, &fixtureCurrentAuthConfig{username: ""})
	sub.handlePPPEvent(owner.down(t))

	if down == nil {
		t.Fatal("session-down with no registry entry published no subscriber event")
	}
	tunnelID, sessionID := down.Session.PPPKey()
	if tunnelID != uint16(ifIndex) || sessionID != sid {
		t.Fatalf("PPPKey = (%d, %d), want (%d, %d)", tunnelID, sessionID, ifIndex, sid)
	}
}

// TestPPPoESessionUpCarriesRadiusRates checks that a PPPoE subscriber's RADIUS
// rate profile reaches the session, and through it the shaper.
//
// subscriber.Session.DownloadRate and UploadRate had no producer at all: no
// assignment existed anywhere, so PPPoE always handed the shaper a zero pair
// and the RADIUS Filter-Id an operator's server returned changed nothing. The
// RADIUS handler stores the profile under (ifindex, session-id), which is the
// pair this event carries, so the lookup needs no new plumbing.
func TestPPPoESessionUpCarriesRadiusRates(t *testing.T) {
	const ifIndex = 21
	const sid = uint16(84)

	bus := newRecordBus()
	sub := newTestSubsystem(t, bus, ifIndex)

	mac := net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x02}
	srv := sub.servers[ifIndex]
	if err := srv.sessions.Add(&Session{SID: sid, MAC: mac, IfName: "eth0", Opened: fixtureOpened(t, "ppp5")}); err != nil {
		t.Fatalf("seed session table: %v", err)
	}
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove(pppoeSessionID(ifIndex, sid)) })

	l2tp.StoreSessionMetadata(subscriber.SessionID(subscriber.AccessPPPoE, uint64(ifIndex), sid), &l2tp.AuthMetadata{FilterID: "rate:20mbit/5mbit"})
	t.Cleanup(func() { l2tp.ClearSessionMetadata(subscriber.SessionID(subscriber.AccessPPPoE, uint64(ifIndex), sid)) })

	// The shaper reads the rates from the session-up publication.
	var shaped struct {
		iface    string
		download uint64
		upload   uint64
	}
	subevents.SessionUp.Subscribe(bus, func(p *subevents.SessionUpPayload) {
		shaped.iface, shaped.download, shaped.upload = p.Session.PppInterface, p.Session.DownloadRate, p.Session.UploadRate
	})

	owner := fixtureCurrentStart(t, srv, srv.sessions.Lookup(sid), &fixtureCurrentStartConfig{method: ppp.AuthMethodNone, dual: false})
	owner.authenticate(t, &fixtureCurrentAuthConfig{username: ""})
	sub.handlePPPEvent(owner.up(t))

	sess, ok := subscriber.DefaultRegistry.Get(pppoeSessionID(ifIndex, sid))
	if !ok {
		t.Fatal("session-up did not register the session")
	}
	if sess.DownloadRate != 20_000_000 {
		t.Errorf("Session.DownloadRate = %d, want 20000000", sess.DownloadRate)
	}
	if sess.UploadRate != 5_000_000 {
		t.Errorf("Session.UploadRate = %d, want 5000000", sess.UploadRate)
	}
	if shaped.iface != "ppp5" {
		t.Fatalf("session-up published for %q, want ppp5", shaped.iface)
	}
	if shaped.download != 20_000_000 || shaped.upload != 5_000_000 {
		t.Fatalf("session-up published rates %d/%d, want 20000000/5000000", shaped.download, shaped.upload)
	}
}

// VALIDATES: AC-22 / D-13 -- two PPPoE accesses whose Linux indexes 2 and
// 65538 share their low 16 bits each admit a session with PPPoE session ID 7
// on one shared PPP driver. Preparation admits both accesses, both sessions
// come up, each reads its own RADIUS profile from the metadata store, and
// tearing one down publishes the pool release for that session alone while
// the other stays registered, keeps its profile and its PPP worker still
// answers LCP.
// PREVENTS: a key cut to PPP's 16-bit tunnel label, under which both sessions
// share the pair (2, 7): preparation refused the higher index, the driver
// would refuse the second session as an existing one, the second profile
// would overwrite the first, and one teardown would release both addresses.
// The pool consumer half is TestPoolReleasesPPPoEAddressOnSessionDown in
// internal/component/l2tp/plugins/pool, which releases by Session.ID alone.
func TestPPPoEIfIndexAbove16BitsKeepsDistinctSessions(t *testing.T) {
	// 65538 = 65536 + 2: both indexes carry the PPP tunnel label 2, which the
	// PPPKey comparison below confirms on the registered sessions.
	const lowIndex, highIndex = 2, 65538
	const sid = uint16(7)

	lowAccess := accessConfigurationFixture(t, &accessConfigurationOwner{}, "low", "dataplane", lowIndex)
	highAccess := accessConfigurationFixture(t, &accessConfigurationOwner{}, "high", "dataplane", highIndex)
	backend := accessConfigurationBackend(t, func(_ context.Context, name string) (dataplane.Access, error) {
		if name == "low" {
			return lowAccess, nil
		}
		return highAccess, nil
	})
	prepared, err := prepareAccessConfiguration(context.Background(), backend, []InterfaceConfig{{Name: "low"}, {Name: "high"}}, nil)
	if err != nil {
		t.Fatalf("accesses with indexes %d and %d refused: %v", lowIndex, highIndex, err)
	}
	t.Cleanup(func() {
		if err := closeAccessConfiguration(prepared.accesses, nil); err != nil {
			t.Error(err)
		}
	})

	bus := newRecordBus()
	sub := &Subsystem{logger: slog.Default(), discFD: -1, bus: bus, servers: make(map[int]*InterfaceServer)}
	for _, name := range []string{"low", "high"} {
		srv, err := sub.newInterfaceServer(&InterfaceConfig{Name: name}, &Parameters{}, backend, prepared.accesses[name])
		if err != nil {
			t.Fatal(err)
		}
		sub.servers[srv.ifIndex] = srv
	}
	low, high := sub.servers[lowIndex], sub.servers[highIndex]
	if low == nil {
		t.Fatalf("no server holds index %d", lowIndex)
	}
	if high == nil {
		t.Fatalf("no server holds index %d", highIndex)
	}

	lowID, highID := pppoeSessionID(lowIndex, sid), pppoeSessionID(highIndex, sid)
	if lowID == highID {
		t.Fatalf("both sessions got subscriber ID %q", lowID)
	}
	l2tp.StoreSessionMetadata(lowID, &l2tp.AuthMetadata{FilterID: "rate:20mbit/5mbit"})
	l2tp.StoreSessionMetadata(highID, &l2tp.AuthMetadata{FilterID: "rate:40mbit/10mbit"})
	t.Cleanup(func() {
		l2tp.ClearSessionMetadata(lowID)
		l2tp.ClearSessionMetadata(highID)
		subscriber.DefaultRegistry.Remove(lowID)
		subscriber.DefaultRegistry.Remove(highID)
	})

	var downs []string
	subevents.SessionDown.Subscribe(bus, func(p *subevents.SessionDownPayload) { downs = append(downs, p.Session.ID) })

	// Registered before any fixture, so every attempt is canceled before the
	// shared driver stops.
	driver := ppp.NewProductionDriver(slog.Default())
	if err := driver.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Stop)

	// Each session finishes coming up before the next starts: both fixtures
	// read the shared driver's event channels.
	bringUp := func(srv *InterfaceServer, identity string, macLow byte) *fixtureCurrentPPP {
		t.Helper()
		mac := net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, macLow}
		if err := srv.sessions.Add(&Session{SID: sid, MAC: mac, IfName: srv.ifName, Opened: fixtureOpened(t, identity)}); err != nil {
			t.Fatalf("seed %s session table: %v", srv.ifName, err)
		}
		owner := fixtureCurrentStart(t, srv, srv.sessions.Lookup(sid), &fixtureCurrentStartConfig{method: ppp.AuthMethodNone, driver: driver})
		owner.authenticate(t, &fixtureCurrentAuthConfig{username: ""})
		sub.handlePPPEvent(owner.up(t))
		return owner
	}
	lowOwner := bringUp(low, "ppp-low", 0x01)
	highOwner := bringUp(high, "ppp-high", 0x02)

	lowSession, ok := subscriber.DefaultRegistry.Get(lowID)
	if !ok {
		t.Fatalf("session %q was not registered", lowID)
	}
	highSession, ok := subscriber.DefaultRegistry.Get(highID)
	if !ok {
		t.Fatalf("session %q was not registered", highID)
	}
	lowLabels, lowSID := lowSession.PPPKey()
	highLabels, highSID := highSession.PPPKey()
	if lowLabels != highLabels || lowSID != highSID {
		t.Fatalf("labels (%d, %d) and (%d, %d) differ, so the test proves no isolation", lowLabels, lowSID, highLabels, highSID)
	}
	if lowSession.AccessIfIndex != lowIndex {
		t.Fatalf("low AccessIfIndex = %d, want %d", lowSession.AccessIfIndex, lowIndex)
	}
	if highSession.AccessIfIndex != highIndex {
		t.Fatalf("high AccessIfIndex = %d, want %d", highSession.AccessIfIndex, highIndex)
	}
	if lowSession.DownloadRate != 20_000_000 {
		t.Fatalf("low DownloadRate = %d, want 20000000 from its own profile", lowSession.DownloadRate)
	}
	if highSession.DownloadRate != 40_000_000 {
		t.Fatalf("high DownloadRate = %d, want 40000000 from its own profile", highSession.DownloadRate)
	}

	sub.handlePPPEvent(lowOwner.down(t))

	if len(downs) != 1 {
		t.Fatalf("session-down published for %v, want only %q", downs, lowID)
	}
	if downs[0] != lowID {
		t.Fatalf("session-down released %q, want %q", downs[0], lowID)
	}
	if _, ok := subscriber.DefaultRegistry.Get(lowID); ok {
		t.Fatalf("session %q stayed registered after its teardown", lowID)
	}
	kept, ok := subscriber.DefaultRegistry.Get(highID)
	if !ok {
		t.Fatalf("tearing down %q removed %q", lowID, highID)
	}
	if kept.State != subscriber.StateActive {
		t.Fatalf("session %q state = %q, want %q", highID, kept.State, subscriber.StateActive)
	}
	meta := l2tp.LoadSessionMetadata(highID)
	if meta == nil {
		t.Fatalf("tearing down %q dropped the profile of %q", lowID, highID)
	}
	if meta.FilterID != "rate:40mbit/10mbit" {
		t.Fatalf("session %q profile Filter-Id = %q, want its own", highID, meta.FilterID)
	}
	if high.sessions.Lookup(sid) == nil {
		t.Fatalf("tearing down %q removed the session row of access %q", lowID, high.ifName)
	}
	// The remaining session's PPP worker on the shared driver still runs:
	// RFC 1661 Section 5.8 answers an Echo-Request in Opened with an
	// Echo-Reply. The Magic-Number is zero because none was negotiated.
	highOwner.send(t, ppp.ProtoLCP, ppp.LCPEchoRequest, 0x51, []byte{0, 0, 0, 0})
	highOwner.read(t, ppp.ProtoLCP, ppp.LCPEchoReply)
}

// subsystemLog is a log sink the subsystem writes while the test reads it, so
// every access holds the lock.
type subsystemLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *subsystemLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *subsystemLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// countingBus counts every publication on top of recordBus's dispatch.
type countingBus struct {
	*recordBus
	mu    sync.Mutex
	emits int
}

func (b *countingBus) Emit(namespace, eventType string, payload any) (int, error) {
	b.mu.Lock()
	b.emits++
	b.mu.Unlock()
	return b.recordBus.Emit(namespace, eventType, payload)
}

func (b *countingBus) published() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.emits
}

// TestPPPoESessionParamsChangedHandledInPlace proves the PPPoE half of AC-6:
// the EventSessionParamsChanged PPP sends after an established session's LCP
// renegotiation reaches its own case, publishes nothing, leaves the registered
// session (its state and first ActivatedAt) as session-up left it, and keeps
// the admitted worker running.
// VALIDATES: handlePPPEvent handles EventSessionParamsChanged in place.
// PREVENTS: the event falling into the internal-defect arm, and a second
// subscriber session-up for a session every consumer already holds.
// MUTATION: removing the case logs "PPPoE ignored a PPP event it has no
// handler for" under doctor-internal-defect.
func TestPPPoESessionParamsChangedHandledInPlace(t *testing.T) {
	const ifIndex = 23
	const sid = uint16(86)

	bus := &countingBus{recordBus: newRecordBus()}
	sub := newTestSubsystem(t, bus, ifIndex)
	logs := &subsystemLog{}
	sub.logger = slog.New(slog.NewTextHandler(logs, nil))

	srv := sub.servers[ifIndex]
	mac := net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x03}
	if err := srv.sessions.Add(&Session{SID: sid, MAC: mac, IfName: "eth0", Opened: fixtureOpened(t, "ppp6")}); err != nil {
		t.Fatalf("seed session table: %v", err)
	}
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove(pppoeSessionID(ifIndex, sid)) })

	owner := fixtureCurrentStart(t, srv, srv.sessions.Lookup(sid), &fixtureCurrentStartConfig{method: ppp.AuthMethodNone, dual: false})
	owner.authenticate(t, &fixtureCurrentAuthConfig{username: ""})
	up := owner.up(t)
	sub.handlePPPEvent(up)
	before, ok := subscriber.DefaultRegistry.Get(pppoeSessionID(ifIndex, sid))
	if !ok {
		t.Fatal("session-up did not register the session")
	}
	published := bus.published()

	sub.handlePPPEvent(ppp.EventSessionParamsChanged{
		Birth: up.Birth, SubscriberID: up.SubscriberID, Control: up.Control,
		TunnelID: up.TunnelID, SessionID: up.SessionID, MTU: up.MTU - 8,
	})

	if got := bus.published(); got != published {
		t.Fatalf("a renegotiation published %d events, want none", got-published)
	}
	after, ok := subscriber.DefaultRegistry.Get(pppoeSessionID(ifIndex, sid))
	if !ok {
		t.Fatal("a renegotiation removed the registered session")
	}
	if after.State != subscriber.StateActive {
		t.Fatalf("registry state = %s, want %s", after.State, subscriber.StateActive)
	}
	if !after.ActivatedAt.Equal(before.ActivatedAt) {
		t.Fatalf("registry ActivatedAt = %v, want the first activation %v", after.ActivatedAt, before.ActivatedAt)
	}
	if !up.Control.Active() {
		t.Fatal("a renegotiation of an admitted session canceled its worker")
	}
	if strings.Contains(logs.String(), "no handler for") {
		t.Fatalf("EventSessionParamsChanged reached the internal-defect arm: %s", logs.String())
	}
}
