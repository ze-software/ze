// Design: docs/architecture/l2tp/bng-5-pppoe.md -- PPPoE subsystem lifecycle
// Related: config.go -- Parameters consumed at Start
// Related: service.go -- PublishService / LookupService

package pppoe

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"sync"
	"syscall"

	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/l2tp"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/pacer"
	"github.com/ze-software/ze/internal/core/report"
	coreshaper "github.com/ze-software/ze/internal/core/shaper"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/ze"
)

var errPppoeSubsystemAlreadyStarted = errors.New("pppoe: subsystem already started")

var _ ze.Subsystem = (*Subsystem)(nil)

// openDiscoverySocketFn opens the discovery socket. Production uses
// openDiscoverySocketInNamespace. It is a var so that a test with no
// CAP_NET_RAW can start the real subsystem on a socket of its own.
var openDiscoverySocketFn = openDiscoverySocketInNamespace

var setDiscoveryRecvTimeoutFn = SetRecvTimeout
var readDiscoveryFrameFn = readDiscoveryFrame
var closeDiscoverySocketFn = closeDiscoverySocket

const SubsystemName = "pppoe"

// configRoot is the top-level configuration container the PPPoE access
// concentrator reads its settings from.
const configRoot = "pppoe"

// Subsystem is the ze.Subsystem implementation for PPPoE.
type Subsystem struct {
	params Parameters
	logger *slog.Logger

	lifecycleMu sync.Mutex
	// retainedStop forbids treating a joined runtime as running after refused cleanup failed.
	retainedStop bool
	// dispatchMu is held by the discovery reader for each frame it dispatches,
	// and by Reload while it swaps the server map (dispatchFrame). Order:
	// lifecycleMu, then dispatchMu, then mu.
	dispatchMu sync.Mutex
	// discoveryPaused is read/written only under dispatchMu during reload drain.
	discoveryPaused bool
	mu              sync.Mutex
	started         bool
	// startRefused says that Start answered an error and released what it had
	// opened. Reload then starts the subsystem instead of refusing.
	startRefused bool
	discFD       int
	servers      map[int]*InterfaceServer
	accesses     *accessConfiguration
	backend      dataplane.Backend
	pppDriver    *ppp.Driver
	readDone     chan struct{}
	eventDone    chan struct{}
	// relayWake is a coalesced hint; tables own every pending end.
	relayWake  chan struct{}
	drainDones []<-chan struct{}
	bus        ze.EventBus

	rateMu      sync.Mutex
	ratePending pppoeRateChange
	rateLast    pppoeRateChange
	rateNow     func() time.Time
	// routeObserver is owned by the running access lifecycle under lifecycleMu.
	// It MUST outlive every terminal subscriber notice, including stop retry.
	routeObserver *l2tp.SubscriberRouteSubscription

	// stop interrupts paced retries and is checked after each receive timeout.
	// discFD remains open until discovery and PPP event consumers have joined.
	stop  chan struct{}
	pacer pacer.Pacer // paces discoveryReader's retries after a failing read; owned solely by its own goroutine

	pendingAuth sync.Map // pendingAuthKey -> pendingAuthInfo
	// realmRelay holds the realm relays in flight (realm_relay.go). Set by
	// startLocked with the PPP driver, cleared by stopLocked after the
	// drains and the event consumer returned.
	realmRelay *realmRelay

	// lifecycleWatch tracks changing session-backend outages/adoptions.
	// lifecycleStop and lifecycleDone own its single background worker.
	lifecycleWatch *dataplane.LifecycleWatch
	lifecycleStop  chan struct{}
	lifecycleDone  chan struct{}
}

type pendingAuthKey struct {
	subscriberID string
	attempt      ppp.SessionAttempt
}

type pendingAuthInfo struct {
	username   string
	authMethod string
}

// NewSubsystem constructs a PPPoE subsystem from parsed Parameters.
func NewSubsystem(p Parameters) *Subsystem {
	return &Subsystem{
		params:    p,
		logger:    slogutil.Logger(SubsystemName),
		discFD:    -1,
		relayWake: make(chan struct{}, 1),
	}
}

func (s *Subsystem) Name() string { return SubsystemName }

// Start implements ze.Subsystem.
func (s *Subsystem) Start(ctx context.Context, bus ze.EventBus, _ ze.ConfigProvider) error {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.started {
		return errPppoeSubsystemAlreadyStarted
	}

	s.bus = bus
	if err := s.startLocked(ctx); err != nil {
		s.startRefused = true
		return err
	}
	s.started = true
	return nil
}

// startLocked brings up discovery for s.params: the discovery socket, the PPP
// driver, one InterfaceServer per resolved access interface, and the workers
// that serve them. A disabled configuration, or one naming no interface,
// starts nothing and answers nil: the subsystem is then started and idle, and
// a Reload can bring it up. A failed access preparation refuses the start and
// releases every unpublished lease before opening discovery.
//
// MUST be called with lifecycleMu and mu held, on a subsystem that is not
// running (readDone nil). Start calls it at boot, and Reload when a reload
// enables an idle subsystem.
func (s *Subsystem) startLocked(ctx context.Context) (err error) {
	if !s.params.Enabled {
		s.logger.Info("PPPoE subsystem disabled in config, skipping start")
		return nil
	}
	if len(s.params.Interfaces) == 0 {
		s.logger.Warn("PPPoE subsystem enabled but no interfaces configured, skipping start")
		return nil
	}

	backend, err := selectedSessionBackend()
	if err != nil {
		return err
	}
	watch, supported, err := backend.WatchLifecycle(s.bus)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			if watch != nil {
				watch.Close()
			}
		}
	}()
	accesses, err := prepareAccessConfiguration(ctx, backend, s.params.Interfaces, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, closeAccessConfiguration(accesses.accesses, nil))
		}
	}()
	fd, err := openDiscoverySocketFn(accesses.namespace)
	if err != nil {
		return opererr.Wrap(err, "PPPoE discovery socket could not be opened", "The selected access control devices cannot receive discovery traffic.", "ze doctor")
	}
	defer func() {
		if err != nil {
			closeDiscoverySocketFn(fd)
		}
	}()
	if err := setDiscoveryRecvTimeoutFn(fd, 100*time.Millisecond); err != nil {
		return fmt.Errorf("pppoe: discovery receive timeout: %w", err)
	}
	driver := ppp.NewProductionDriver(s.logger.With("component", "ppp"))
	if err := driver.Start(); err != nil {
		return fmt.Errorf("pppoe: start PPP driver: %w", err)
	}
	defer func() {
		if err != nil {
			driver.Stop()
		}
	}()

	// Asks for the discovery-refusal counters (metrics.go). The metrics
	// registry can arrive after this method returns, so the call registers a
	// hook rather than reading a registry.
	registerDiscoveryMetrics()

	servers := make(map[int]*InterfaceServer, len(s.params.Interfaces))
	for i := range s.params.Interfaces {
		ic := &s.params.Interfaces[i]
		srv, srvErr := s.newInterfaceServer(ic, &s.params, backend, accesses.accesses[ic.Name])
		if srvErr != nil {
			return srvErr
		}
		srv.discFD = fd
		srv.pppDriver = driver
		if supported && watch != nil {
			srv.admissionPermit = watch.Admission
		}
		servers[srv.ifIndex] = srv
		s.logger.Info("PPPoE interface configured", "interface", ic.Name, "ifindex", srv.ifIndex)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.servers = servers
	s.accesses = accesses
	s.backend = backend
	s.discFD = fd
	s.pppDriver = driver
	if supported && watch != nil {
		obs := watch.Snapshot()
		watch.Admit(obs)
		lifecycleStop := make(chan struct{})
		lifecycleDone := make(chan struct{})
		s.lifecycleWatch = watch
		s.lifecycleStop = lifecycleStop
		s.lifecycleDone = lifecycleDone
		go s.runLifecycleWorker(watch, lifecycleStop, lifecycleDone)
	}
	s.routeObserver = l2tp.StartSubscriberRouteObserver(
		s.logger, s.bus, subscriber.AccessPPPoE, routeProtocol, routeChange,
	)
	// RADIUS accounting reads a PPPoE session's counters through this source,
	// and a RADIUS Disconnect-Request ends a PPPoE session through this
	// handler; stopLocked unregisters both.
	subscriber.RegisterCounterSource(subscriber.AccessPPPoE, s.counterCapture)
	subscriber.RegisterDisconnectHandler(subscriber.AccessPPPoE, s.disconnectSubscriber)

	s.readDone = make(chan struct{})
	s.stop = make(chan struct{})
	go s.discoveryReader()

	if s.pppDriver != nil {
		authH := subscriber.GetAuthHandler()
		poolH := subscriber.GetPoolHandler()
		if authH == nil {
			s.logger.Warn("pppoe: no auth handler registered yet; a session arriving before one registers is refused")
		}
		if poolH == nil {
			s.logger.Error("pppoe: no pool handler registered; all IP requests will be rejected")
		}
		s.realmRelay = newRealmRelay(s.logger, s.pppDriver, s.realmSubscriber, s.endRelayedSession, s.releaseRelayedSession)
		s.drainDones = append(s.drainDones,
			startPPPoEAuthDrain(s.logger, s.pppDriver, subscriber.GetAuthHandler, s.bus, &s.pendingAuth, s.realmRelay),
			startPPPoEPoolDrain(s.logger, s.pppDriver, poolH, s.bus),
		)
		s.eventDone = make(chan struct{})
		go s.eventConsumer()
	}

	PublishService(s)
	return nil
}

// Stop implements ze.Subsystem.
func (s *Subsystem) Stop(ctx context.Context) error {
	s.lifecycleMu.Lock()
	watch, lStop, lDone := s.detachLifecycleLocked()
	if !s.started && lDone == nil {
		s.lifecycleMu.Unlock()
		return nil
	}
	s.lifecycleMu.Unlock()
	joinLifecycleWorker(watch, lStop, lDone)

	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if !s.started {
		return nil
	}
	return s.stopLocked(ctx)
}

// stopLocked stops discovery and the PPP driver and joins every worker
// startLocked started, leaving the subsystem not started. Remaining published
// admissions receive PADT while discovery and their access generation live.
// MUST be called with lifecycleMu held and mu not held,
// because the workers it joins take mu.
func (s *Subsystem) stopLocked(ctx context.Context) error {
	if s.retainedStop && s.pppDriver != nil {
		if err := s.pppDriver.RetryPendingNativeRelease(ctx); err != nil {
			return err
		}
	}
	PublishService(nil)
	s.logger.Info("PPPoE subsystem stopping")

	if s.stop != nil {
		select {
		case <-s.stop:
		default:
			close(s.stop)
		}
	}
	if s.readDone != nil {
		<-s.readDone
	}

	if s.pppDriver != nil {
		s.pppDriver.Stop()
	}
	if s.eventDone != nil {
		<-s.eventDone
	}

	for _, done := range s.drainDones {
		<-done
	}
	s.drainDones = nil
	if s.realmRelay != nil {
		s.realmRelay.stopAll()
		s.realmRelay = nil
	}
	// Service relays have no PPP worker to release their admissions. Local
	// PPP workers are joined now, so their final writes have finished too.
	if err := s.closeAdmissions(ctx); err != nil {
		s.retainedStop = true
		return err
	}
	if s.routeObserver != nil {
		s.routeObserver.Stop()
		s.routeObserver = nil
	}
	subscriber.UnregisterCounterSource(subscriber.AccessPPPoE)
	subscriber.UnregisterDisconnectHandler(subscriber.AccessPPPoE)
	s.clearPendingRateTransactions()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.discFD >= 0 {
		closeDiscoverySocketFn(s.discFD)
		s.discFD = -1
	}
	clearBackendLost()
	var accessErr error
	if s.accesses != nil {
		accessErr = closeAccessConfiguration(s.accesses.accesses, nil)
	}
	s.accesses = nil
	s.backend = nil

	s.pppDriver = nil
	s.readDone = nil
	s.eventDone = nil
	s.stop = nil
	s.servers = nil
	s.started = false
	s.retainedStop = false
	return accessReleaseError(accessErr)
}

// selectedSessionBackend refuses unavailable selections; the access
// concentrator never loads a default interface backend or tries a fallback.
func selectedSessionBackend() (dataplane.Backend, error) {
	backend, err := dataplane.LookupSessionDataplane(iface.ActiveBackendName())
	if err != nil {
		return nil, opererr.Wrap(err, "The selected interface backend cannot terminate PPPoE sessions",
			"PPPoE requires a registered session data plane for the active interface backend.", "ze doctor")
	}
	return backend, nil
}

// discoveryReader is the one goroutine that reads the shared AF_PACKET
// discovery socket for every configured access interface (opened once in
// Start; readDiscoveryFrame dispatches by ifindex from recvfrom, see
// bng-5-pppoe.md). A read error that is neither "socket closed" nor
// recovered by the next attempt is logged, counted on
// ze_pppoe_discovery_read_errors_total (metrics.go), and paced by s.pacer,
// so a discovery socket that fails forever costs a bounded slice of a core
// rather than all of it -- and because this one goroutine dispatches for
// every interface, a delay here is a delay on discovery for all of them,
// which is why the pacer's ceiling is short. The pacer's wait observes
// s.stop, closed by Stop before joining workers. The receive timeout bounds
// cancellation while the socket is idle; its descriptor remains valid until
// the reader and PPP event consumer have both returned.
func (s *Subsystem) discoveryReader() {
	defer close(s.readDone)

	buf := make([]byte, EthMaxLen)
	for {
		select {
		case <-s.stop:
			return
		default:
		}
		n, ifindex, err := readDiscoveryFrameFn(s.discFD, buf)
		if err != nil {
			if errors.Is(err, errSocketClosed) {
				return
			}
			if errors.Is(err, syscall.EAGAIN) {
				continue
			}
			// Not closed, so this is an error the loop cannot classify:
			// it may clear on the next read or it may persist. Log it
			// and count it before pacing the retry, so a socket that
			// never recovers is visible in the log and on the counter
			// rather than only in CPU use.
			s.logger.Debug("pppoe: discovery read error", "error", err)
			countDiscoveryReadError()
			if s.pacer.Wait(s.stop) {
				return
			}
			continue
		}
		s.pacer.Succeed()
		if n < MinDiscFrame {
			continue
		}
		s.dispatchFrame(ifindex, buf[:n])
	}
}

// dispatchFrame hands one discovery frame to the server of the interface it
// arrived on. It holds dispatchMu across the lookup and the handler, so a
// Reload that swaps or removes a server waits for the frame in flight: no
// session is admitted on an interface after Reload has closed it, and no
// server is copied while the reader writes its admission state.
func (s *Subsystem) dispatchFrame(ifindex int, frame []byte) {
	s.dispatchMu.Lock()
	defer s.dispatchMu.Unlock()
	if s.discoveryPaused {
		return
	}

	s.mu.Lock()
	srv := s.servers[ifindex]
	s.mu.Unlock()
	if srv == nil {
		return
	}
	s.dispatchDiscovery(srv, frame)
}

func pppoeSessionID(ifindex int, sid uint16) string {
	return subscriber.SessionID(subscriber.AccessPPPoE, uint64(ifindex), sid)
}

func (s *Subsystem) eventConsumer() {
	defer close(s.eventDone)

	// The driver closes its events only after discovery and PPP workers stop.
	// Service callbacks retain work in the bounded access tables.
	for {
		select {
		case ev, open := <-s.pppDriver.EventsOut():
			if !open {
				s.drainServiceRelayEnds()
				return
			}
			s.handlePPPEvent(ev)
		case <-s.relayWake:
			s.drainServiceRelayEnds()
		}
	}
}

// handlePPPEvent applies one PPP driver lifecycle event: it updates the
// shared subscriber registry and publishes the matching event on the
// subscriber namespace, where the address pool, accounting and shaping
// consumers read it. An established session's renegotiation is the exception:
// its EventSessionParamsChanged changes no subscriber fact and publishes
// nothing. eventConsumer calls it for every event the driver produces, one at
// a time.
func (s *Subsystem) handlePPPEvent(ev ppp.Event) {
	switch e := ev.(type) {
	case ppp.EventLCPUp:
		// An opened LCP can request an address again, so the session's end
		// owes its subscriber session-down again (onSessionDown).
		if server, session, found := s.sessionForControl(e.Control, e.SessionID); found {
			server.sessions.reopenNetwork(session)
		}
		if !s.liveAdmission(e.Control, e.SessionID) {
			e.Control.Cancel()
		}
	case ppp.EventLCPDown:
		server, session, found := s.sessionForControl(e.Control, e.SessionID)
		if !found {
			e.Control.Cancel()
			return
		}
		if e.NetworkPhase {
			// RFC 2866 Section 5.10 value 1, the cause L2TP's
			// notifyNetworkLifetimeDown names for the same end: the peer
			// left LCP Opened before the session was established.
			s.withdrawSubscriber(server, e.Control, session, e.NetworkLifetime, e.Reason, l2tpevents.TerminateCauseUserRequest)
			server.sessions.recordNetworkWithdrawn(session)
		}
		if !s.liveAdmission(e.Control, e.SessionID) {
			e.Cancel()
			return
		}
		e.Acknowledge()
	case ppp.EventSessionUp:
		s.onSessionUp(e)
	case ppp.EventSessionParamsChanged:
		s.onSessionParamsChanged(e)
	case ppp.EventSessionIPAssigned:
		s.onSessionIPAssigned(e)
	case ppp.EventSessionIPReleased:
		s.onSessionIPReleased(e)
	case ppp.EventSessionDown:
		s.onSessionDown(e)
	case ppp.EventSessionRejected:
		if e.ExistingSession {
			return
		}
		server, session, found := s.sessionForAttempt(e.Attempt, e.SessionID)
		if !found {
			return
		}
		s.finishRejectedAdmission(server, session, e)
	case ppp.EventEchoRTT:
		// PPPoE keeps no CQM state: only the L2TP reactor relays echo
		// round-trip times. One arrives per LCP Echo-Reply, so it must
		// never reach the defect arm below.
	case ppp.EventEchoUnsupported:
		// PPPoE counts no echo loss, so it has nothing to correct.
	default:
		s.reportUnhandledPPPEvent(ev)
	}
}

// pppEventReportSubject is the runtime doctor subject of an unhandled event.
const pppEventReportSubject = "ppp event dispatch"

// reportUnhandledPPPEvent reports a ppp.Event type handlePPPEvent has no case
// for, then the event is ignored. Only a Ze defect produces one: the sealed
// ppp.Event set gained a type and this switch did not.
func (s *Subsystem) reportUnhandledPPPEvent(ev ppp.Event) {
	const problem = "PPPoE ignored a PPP event it has no handler for"
	const fix = "ze show doctor"
	eventType := pppEventTypeName(ev)
	s.logger.Warn(problem, "code", diagnostic.CodeDoctorInternalDefect, "fix", fix, "type", eventType)
	report.RaiseWarningFix(SubsystemName, diagnostic.CodeDoctorInternalDefect, pppEventReportSubject,
		problem, fix, map[string]any{"type": eventType})
}

// pppEventTypeName names the event's Go type, as the %T verb does.
func pppEventTypeName(ev ppp.Event) string {
	if ev == nil {
		return "<nil>"
	}
	return reflect.TypeOf(ev).String()
}

// onSessionIPReleased removes one family from the registered session after
// its NCP left Opened, then publishes the release, which the route observer
// reads to withdraw that family's routes. The other family and the session
// stay. The next assignment of the family sets the fields again.
func (s *Subsystem) onSessionIPReleased(e ppp.EventSessionIPReleased) {
	if !e.Control.Active() {
		return
	}
	family := e.Family.NoticeFamily()
	sess, ok := s.subscriberSession(e.Control, e.SessionID)
	if !ok {
		return
	}
	subevents.ClearReleasedFamily(&sess, family)
	subscriber.DefaultRegistry.Add(&sess)
	if s.bus == nil {
		return
	}
	if _, err := subevents.SessionIPReleased.Emit(s.bus, &subevents.SessionIPReleasedPayload{
		Session:         sess,
		Family:          family,
		NetworkLifetime: e.NetworkLifetime,
	}); err != nil {
		s.logger.Warn("pppoe: subscriber session-ip-released emit failed",
			"code", diagnostic.CodeDoctorInternalDefect, "fix", "ze show doctor", "error", err)
	}
}

// subscriberSession preserves completed NCPs while the remaining NCPs run.
func (s *Subsystem) subscriberSession(control ppp.SessionControl, sid uint16) (subscriber.Session, bool) {
	server, session, live := s.sessionForControl(control, sid)
	if !live {
		return subscriber.Session{}, false
	}
	snap, live := server.sessions.snapshotAdmission(session)
	if !live || snap.State == StateTeardown {
		return subscriber.Session{}, false
	}
	ifindex := snap.AccessIfIndex
	id := snap.SubscriberID
	sess, found := subscriber.DefaultRegistry.Get(id)
	if !found {
		sess = subscriber.Session{
			ID: id, AccessType: subscriber.AccessPPPoE, State: subscriber.StateConfiguring,
			PPPoESID: sid, AccessIfIndex: ifindex,
		}
	}
	sess.MAC = snap.MAC
	sess.AccessInterface = snap.IfName
	sess.ServiceName = snap.ServiceName
	sess.PppInterface = snap.Identity.InterfaceName
	sess.PppIfIndex = snap.Identity.NativeIndex
	sess.RateOwner = snap.RateOwner
	if val, ok := s.pendingAuth.Load(pendingAuthFor(control)); ok {
		info, valid := val.(pendingAuthInfo)
		if !valid {
			s.logger.Error("pppoe: invalid pending authentication state", "ifindex", ifindex, "session", sid)
			return subscriber.Session{}, false
		}

		if !found {
			sess.Username = info.username
		}
		sess.AuthMethod = info.authMethod
	}
	return sess, true
}

// onSessionUp records a session that has completed LCP, authentication and
// every enabled NCP, then publishes it.
func (s *Subsystem) onSessionUp(e ppp.EventSessionUp) {
	if !e.Control.Active() {
		e.Control.Cancel()
		return
	}
	sess, found := s.subscriberSession(e.Control, e.SessionID)
	if !found {
		e.Control.Cancel()
		return
	}
	wasActive := sess.State == subscriber.StateActive
	sess.State = subscriber.StateActive
	if !wasActive {
		sess.ActivatedAt = time.Now()
	}
	s.pendingAuth.Delete(pendingAuthFor(e.Control))
	if sess.DownloadRate == 0 {
		if sess.UploadRate == 0 {
			var shaperPolicy string
			if server, _, live := s.sessionForControl(e.Control, e.SessionID); live {
				shaperPolicy = server.shaperPolicy
			}
			if down, up, ok := snapshotRatesForSession(shaperPolicy, sess.ID); ok {
				sess.DownloadRate = down
				sess.UploadRate = up
			}
		}
	}

	subscriber.DefaultRegistry.Add(&sess)
	if !wasActive {
		subscriber.RecordSessionUp(subscriber.AccessPPPoE)
		// RFC 2865 Section 5.27: "This Attribute sets the maximum number of
		// seconds of service to be provided to the user before termination
		// of the session or prompt." Ze counts it from the session's first
		// activation, as the L2TP reactor's startSessionTimeouts does.
		// RFC 2865 Section 5.28: "This Attribute sets the maximum number of
		// consecutive seconds of idle connection allowed to the user before
		// termination of the session or prompt." The idle timer reads the
		// receive counter of the session's data-plane handle.
		if server, session, live := s.sessionForControl(e.Control, e.SessionID); live {
			s.armRADIUSTimers(server, session, sess.ID, sess.PppInterface, func(string) (uint64, error) {
				counters, err := e.Control.Counters()
				return counters.RxBytes, err
			})
		}
	}

	// The shaper, CoS and accounting read the session's rates from this
	// session-up publication (subevents.SessionUp).
	if s.bus == nil {
		return
	}
	if _, err := subevents.SessionUp.Emit(s.bus, &subevents.SessionUpPayload{
		Session: sess,
	}); err != nil {
		s.logger.Warn("pppoe: subscriber session-up emit failed", "error", err)
	}
}

// onSessionParamsChanged accepts an established session's LCP renegotiation.
// PPP applied the renegotiated MTU and MRU to pppN itself, kept the session's
// identity, addresses and network lifetime, and published each reopened
// family's release and assignment, which onSessionIPReleased and
// onSessionIPAssigned already carried to the registry and the bus. The PPPoE
// session record holds no LCP parameter, so nothing is recorded and nothing is
// published: a second session-up would make every consumer act again on a
// session it already holds. A worker the subsystem no longer admits is
// canceled, as an LCP-up for one is.
func (s *Subsystem) onSessionParamsChanged(e ppp.EventSessionParamsChanged) {
	if !s.liveAdmission(e.Control, e.SessionID) {
		e.Control.Cancel()
		return
	}
	s.logger.Info("pppoe: PPP session renegotiated", "session", e.SessionID, "mtu", e.MTU)
}

// onSessionIPAssigned adds the addresses one completed NCP negotiated to the
// registered session, then publishes the updated snapshot.
// The consumer MUST acknowledge after synchronous publication completes, before
// PPP can enable forwarding.
func (s *Subsystem) onSessionIPAssigned(e ppp.EventSessionIPAssigned) {
	if !e.Control.Active() {
		e.Control.Cancel()
		return
	}

	if e.Peer.IsValid() && !e.Peer.Is4() || !e.Peer.IsValid() && e.InterfaceID == [8]byte{} {
		s.logger.Warn("pppoe: invalid IP-assigned event", "address", e.Peer, "session", e.SessionID)
		e.Cancel()
		return
	}
	sess, ok := s.subscriberSession(e.Control, e.SessionID)
	if !ok {
		e.Cancel()
		return
	}
	if err := s.retainNetworkCounters(e, sess.ID); err != nil {
		return // refused and reported; the assignment is canceled
	}
	if err := s.installLocalRate(e.Control, e.SessionID, &sess); err != nil {
		e.Cancel()
		return
	}
	sess.Username = e.Username

	if e.Peer.Is4() {
		sess.IPv4Addr = e.Peer
		sess.DNSPrimary = e.DNSPrimary
		sess.DNSSecondary = e.DNSSecondary
	}
	if e.InterfaceID != [8]byte{} {
		sess.IPv6InterfaceID = e.InterfaceID
	}
	subscriber.DefaultRegistry.Add(&sess)

	if s.bus != nil {
		if _, err := subevents.SessionIPAssigned.Emit(s.bus, &subevents.SessionIPAssignedPayload{
			Session:         sess,
			Address:         e.Peer,
			FramedRoutes:    e.FramedRoutes,
			NetworkLifetime: e.NetworkLifetime,
			// RADIUS accounting measures every record from PPP's baseline and
			// reports the subscriber MAC as Calling-Station-Id (RFC 2865
			// Section 5.31), the form the realm relay sends as the L2TP
			// Calling Number.
			BaselineCounters: e.BaselineCounters,
			CallingStationID: sess.MAC.String(),
		}); err != nil {
			s.logger.Warn("pppoe: subscriber session-ip-assigned emit failed", "error", err)
		}
	}
	if !s.liveAdmission(e.Control, e.SessionID) {
		e.Cancel()
		return
	}
	e.Acknowledge()
}

// assignmentReportSubject is the runtime doctor subject of a refused assignment.
const assignmentReportSubject = "pppoe address assignment"

// retainNetworkCounters captures the PPP counter receipt of the network
// lifetime e opens, before the assignment is published, and keeps it with the
// admission for the PPPoE counter source; a later assignment on the same
// lifetime (the other family, an established session's renegotiation) keeps
// the receipt already held. A receipt PPP could not hand over is a Ze defect:
// PPP prepares it before publication. The assignment is then canceled before
// anything is published, so forwarding is never enabled, and the refusal is
// logged and raised under doctor-internal-defect, as the L2TP reactor's
// handleSessionIPAssigned does. It answers the refusal, after canceling the
// assignment; nil means the receipt is held and the caller publishes.
func (s *Subsystem) retainNetworkCounters(e ppp.EventSessionIPAssigned, subscriberID string) error {
	server, session, found := s.sessionForControl(e.Control, e.SessionID)
	if !found {
		e.Cancel()
		return errCounterSessionGone
	}
	if server.sessions.heldCounterNetwork(session, e.NetworkLifetime) {
		return nil
	}
	receipt, err := e.Control.CaptureNetworkCounters(e.NetworkLifetime)
	if err != nil {
		e.Cancel() // The ready assignment ACK MUST NOT enable forwarding.
		const problem = "PPPoE refused a subscriber address assignment"
		const why = "Ze could not retain this network's original counters, so forwarding remains disabled"
		const fix = "ze show doctor"
		refusal := opererr.Wrap(err, problem, why, fix)
		s.logger.Warn(refusal.Error(), "code", diagnostic.CodeDoctorInternalDefect, "fix", fix,
			"interface", session.IfName, "pppoe-session", e.SessionID,
			detailSubscriberID, subscriberID, "error", err)
		report.RaiseWarningFix(SubsystemName, diagnostic.CodeDoctorInternalDefect,
			assignmentReportSubject, problem+": "+why, fix,
			map[string]any{"interface": session.IfName, "pppoe-session": e.SessionID,
				detailSubscriberID: subscriberID, "cause": err.Error()})
		return refusal
	}
	server.sessions.retainCounterReceipt(session, e.NetworkLifetime, receipt)
	return nil
}

// rateInstallSubject is the runtime doctor subject of a refused local policer install.
const rateInstallSubject = "pppoe rate install"
const detailSubscriberID = "subscriber-id"

func hasDirectRADIUSRate(meta *l2tp.AuthMetadata) bool {
	if meta.DownloadRate > 0 {
		return true
	}
	return meta.UploadRate > 0
}

func snapshotRatesForSession(shaperPolicy, subscriberID string) (down, up uint64, ok bool) {
	meta := l2tp.LoadSessionMetadata(subscriberID)
	if meta != nil {
		if meta.ShaperPolicy != "" {
			if pol, found := coreshaper.Lookup(meta.ShaperPolicy); found {
				return pol.DownloadRate, pol.UploadRateOrDefault(), true
			}
			// refuse-by-default: guards onSessionUp -- unknown policy yields no snapshot rate
			return 0, 0, false
		}
		if hasDirectRADIUSRate(meta) {
			down, up = meta.DownloadRate, meta.UploadRate
			if shaperPolicy != "" {
				if pol, found := coreshaper.Lookup(shaperPolicy); found {
					if down == 0 {
						down = pol.DownloadRate
					}
					if up == 0 {
						up = pol.UploadRateOrDefault()
					}
				}
			}
			return down, up, true
		}
		if meta.FilterID != "" {
			if d, u, parsed := traffic.ParseFilterIDRate(meta.FilterID); parsed {
				return d, u, true
			}
		}
	}
	if shaperPolicy == "" {
		// refuse-by-default: guards onSessionUp -- unconfigured PPPoE interface with no RADIUS rate yields no snapshot rate
		return 0, 0, false
	}
	pol, found := coreshaper.Lookup(shaperPolicy)
	if !found {
		return 0, 0, false
	}
	return pol.DownloadRate, pol.UploadRateOrDefault(), true
}

func resolveLocalSessionRates(shaperPolicy, subscriberID string) (down, up uint64, hasRate bool, err error) {
	meta := l2tp.LoadSessionMetadata(subscriberID)
	if meta != nil {
		if meta.RateRefusal != "" {
			return 0, 0, false, errors.New(meta.RateRefusal)
		}
		if meta.ShaperPolicy != "" {
			pol, ok := coreshaper.Lookup(meta.ShaperPolicy)
			if !ok {
				return 0, 0, false, fmt.Errorf("unknown policy shaper %q", meta.ShaperPolicy)
			}
			if pol.Mode != coreshaper.ModePolicer {
				return 0, 0, false, fmt.Errorf("policy shaper %q uses mode %s, which the PPPoE local dataplane cannot enforce", meta.ShaperPolicy, pol.Mode.String())
			}
			return pol.DownloadRate, pol.UploadRateOrDefault(), true, nil
		}
		if hasDirectRADIUSRate(meta) {
			down, up = meta.DownloadRate, meta.UploadRate
			if shaperPolicy != "" {
				pol, ok := coreshaper.Lookup(shaperPolicy)
				if !ok {
					return 0, 0, false, fmt.Errorf("unknown configured policy shaper %q", shaperPolicy)
				}
				if pol.Mode != coreshaper.ModePolicer {
					return 0, 0, false, fmt.Errorf("policy shaper %q uses mode %s, which the PPPoE local dataplane cannot enforce", shaperPolicy, pol.Mode.String())
				}
				if down == 0 {
					down = pol.DownloadRate
				}
				if up == 0 {
					up = pol.UploadRateOrDefault()
				}
			}
			return down, up, true, nil
		}
		if meta.FilterID != "" {
			if d, u, parsed := traffic.ParseFilterIDRate(meta.FilterID); parsed {
				return d, u, true, nil
			}
		}
	}
	if shaperPolicy == "" {
		// refuse-by-default: guards installLocalRate -- unconfigured PPPoE interface with no RADIUS rate runs unpoliced
		return 0, 0, false, nil
	}
	pol, ok := coreshaper.Lookup(shaperPolicy)
	if !ok {
		return 0, 0, false, fmt.Errorf("unknown configured policy shaper %q", shaperPolicy)
	}
	if pol.Mode != coreshaper.ModePolicer {
		return 0, 0, false, fmt.Errorf("policy shaper %q uses mode %s, which the PPPoE local dataplane cannot enforce", shaperPolicy, pol.Mode.String())
	}
	return pol.DownloadRate, pol.UploadRateOrDefault(), true, nil
}

// installLocalRate installs the session's local rate policy (for backends such
// as VPP that enforce per-session policers on the data-plane handle) before
// onSessionIPAssigned acknowledges forwarding.
func (s *Subsystem) installLocalRate(control ppp.SessionControl, sid uint16, sess *subscriber.Session) error {
	server, session, found := s.sessionForControl(control, sid)
	if !found {
		return errCounterSessionGone
	}
	return s.installLocalRateForSession(server, session, sess)
}

func (s *Subsystem) installLocalRateForSession(server *InterfaceServer, session *Session, sess *subscriber.Session) error {
	policy := server.sessions.ratePolicyFor(session)
	local, ok := policy.(subscriber.LocalRatePolicy)
	// refuse-by-default: guards onSessionIPAssigned -- remote-policy backends shape at SessionUp instead of pre-forwarding policers
	if !ok {
		return nil
	}
	if local == nil {
		return nil
	}
	if server.sessions.isLocalRateInstalled(session) {
		return nil
	}
	down, up, hasRate, err := resolveLocalSessionRates(server.shaperPolicy, sess.ID)
	if err != nil {
		return s.reportLocalRateInstallError(session, sess.ID, err)
	}
	// refuse-by-default: guards onSessionIPAssigned -- neither RADIUS nor PPPoE config selected a subscriber rate
	if !hasRate {
		return nil
	}
	rates, err := subscriber.NewDirectionalRates(down, up)
	if err != nil {
		return s.reportLocalRateInstallError(session, sess.ID, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := local.Prepare(ctx, rates)
	if err != nil {
		if tx != nil {
			rbCtx, rbCancel := context.WithTimeout(context.Background(), 5*time.Second)
			err = errors.Join(err, tx.Rollback(rbCtx))
			rbCancel()
		}
		return s.reportLocalRateInstallError(session, sess.ID, err)
	}
	if err := tx.Apply(ctx); err != nil {
		rbCtx, rbCancel := context.WithTimeout(context.Background(), 5*time.Second)
		err = errors.Join(err, tx.Rollback(rbCtx))
		rbCancel()
		return s.reportLocalRateInstallError(session, sess.ID, err)
	}
	if err := tx.Commit(); err != nil {
		rbCtx, rbCancel := context.WithTimeout(context.Background(), 5*time.Second)
		err = errors.Join(err, tx.Rollback(rbCtx))
		rbCancel()
		return s.reportLocalRateInstallError(session, sess.ID, err)
	}
	server.sessions.markLocalRateInstalled(session)
	sess.DownloadRate = down
	sess.UploadRate = up
	return nil
}

func (s *Subsystem) reportLocalRateInstallError(session *Session, subscriberID string, cause error) error {
	const problem = "PPPoE refused a subscriber rate policy"
	const why = "Ze could not confirm the data-plane policers, so forwarding remains disabled"
	const fix = "ze show doctor"
	refusal := opererr.Wrap(cause, problem, why, fix)
	s.logger.Warn(refusal.Error(), "code", diagnostic.CodeDoctorInternalDefect, "fix", fix,
		"interface", session.IfName, "pppoe-session", session.SID,
		detailSubscriberID, subscriberID, "error", cause)
	report.RaiseWarningFix(SubsystemName, diagnostic.CodeDoctorInternalDefect,
		rateInstallSubject, problem+": "+why, fix,
		map[string]any{"interface": session.IfName, "pppoe-session": session.SID,
			detailSubscriberID: subscriberID, "cause": cause.Error()})
	return refusal
}

// onSessionDown publishes the teardown and sends the PADT that ends the
// PPPoE session on the wire.
//
// The event is published even when the registry holds no session: an address
// can be allocated before its NCP completes. One ended network lifetime
// publishes one subscriber session-down: when an LCP-down already published
// it and LCP has not opened since, the registry holds nothing and no address
// can have been requested for the subscriber, so nothing is published again.
func (s *Subsystem) onSessionDown(e ppp.EventSessionDown) {
	server, session, found := s.sessionForControl(e.Control, e.SessionID)
	if !found {
		e.Control.Cancel()
		return
	}
	// PPP names NAS Request for every stop it is asked for; an end the
	// subsystem started itself (a received PADT) recorded its own cause first.
	cause := e.Cause
	if recorded, found := server.sessions.endCauseOf(session); found {
		cause = recorded
	}
	if !server.sessions.publishPPPTerminal(session, e.Control.Attempt(), func() {
		// PPP refused the whole RADIUS profile, so no assignment carried it to
		// the route observer. Reported before the session-down, so a reader of
		// that event finds the report.
		if e.FramedRoutesRefused > 0 {
			l2tp.ReportFramedRouteRefusal(s.logger, &subscriber.Session{
				ID: session.SubscriberID, AccessType: subscriber.AccessPPPoE,
				PPPoESID: session.SID, AccessIfIndex: session.AccessIfIndex,
			}, e.FramedRoutesRefused)
		}
		if s.realmRelay != nil {
			s.realmRelay.subscriberGone(e.Control.Attempt())
		}
		if server.sessions.networkWithdrawnOf(session) {
			if _, registered := subscriber.DefaultRegistry.Get(session.SubscriberID); !registered {
				return // the LCP-down published this network lifetime's session-down
			}
		}
		s.withdrawSubscriber(server, e.Control, session, e.NetworkLifetime, e.Reason, cause)
	}) {
		return
	}
	s.invalidateRateSession(session.SubscriberID)
	server.handleSessionDown(session)
}

// withdrawSubscriber releases a network lifetime without closing its transport.
// The caller MUST supply the admission already matched to the original control.
// cause is the RFC 2866 Section 5.10 value the subscriber session-down carries.
// The session's RADIUS timers end with it; the next activation arms its own.
func (s *Subsystem) withdrawSubscriber(server *InterfaceServer, control ppp.SessionControl, session *Session, network l2tpevents.NetworkLifetime, reason string, cause l2tpevents.TerminateCause) {
	server.sessions.stopRADIUSTimers(session)
	s.pendingAuth.Delete(pendingAuthFor(control))
	s.withdrawSubscriberIdentity(session, network, reason, cause)
}

// withdrawSubscriberIdentity uses only an identity retained by the exact
// admission. Rejected attempts have no admitted control. cause is what
// RADIUS accounting reports as the Stop's Acct-Terminate-Cause;
// TerminateCauseUnspecified reports NAS Error.
func (s *Subsystem) withdrawSubscriberIdentity(session *Session, network l2tpevents.NetworkLifetime, reason string, cause l2tpevents.TerminateCause) {
	id := session.SubscriberID
	sess, found := subscriber.DefaultRegistry.Get(id)
	if !found {
		sess = subscriber.Session{
			ID: id, AccessType: subscriber.AccessPPPoE,
			PPPoESID: session.SID, AccessIfIndex: session.AccessIfIndex,
		}
	}
	wasActive := sess.State == subscriber.StateActive
	sess.State = subscriber.StateTerminating
	subscriber.DefaultRegistry.Remove(id)
	if wasActive {
		subscriber.RecordSessionDown(subscriber.AccessPPPoE)
	}
	if s.bus != nil {
		if _, err := subevents.SessionDown.Emit(s.bus, &subevents.SessionDownPayload{
			Session:         sess,
			Reason:          reason,
			Cause:           cause,
			NetworkLifetime: network,
		}); err != nil {
			s.logger.Warn("pppoe: subscriber session-down emit failed", "error", err)
		}
	}
	l2tp.ClearSessionMetadata(sess.ID)
}
