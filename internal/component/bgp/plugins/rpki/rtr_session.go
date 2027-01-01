// RFC: standards/rfc/short/rfc8210.md — Section 10, the router polls its caches in preference order
// RFC: standards/rfc/short/rfc8210.md — Section 6, the Refresh, Retry and Expire Intervals time the poll
// Design: docs/architecture/plugin/rib-storage-design.md — RTR session lifecycle
// Overview: rpki.go — plugin entry point managing sessions
// Related: rtr_pdu.go — PDU wire format used by session
package rpki

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var (
	errRtrCacheResetReceivedWillDo = errors.New("rtr: cache reset received, will do full sync")
	errRtrVersionDowngrade         = errors.New("rtr: version downgrade required")
	errRtrUnsupportedProtocol      = errors.New("rtr: unrecognized protocol version")
	errRtrDataExpired              = errors.New("rtr: serial response cannot update expired data")
	errRtrNoDataAvailable          = errors.New("rtr: cache has no data available")
)

// RTR session states.
const (
	sessionIdle      = "idle"
	sessionConnect   = "connect"
	sessionEstablish = "establish"
)

// Timer defaults, used until an End of Data PDU carries the cache's own values.
//
// RFC 8210 Section 6 gives each interval a default and a range, and states the default the
// router uses before a cache has spoken: "Refresh Interval ... Default: 3600 seconds",
// "Retry Interval ... Default: 600 seconds", "Expire Interval ... Default: 7200 seconds".
const (
	rtrIntervalRefreshDefault = 3600 * time.Second
	rtrIntervalRetryDefault   = 600 * time.Second
	rtrIntervalExpireDefault  = 7200 * time.Second
)

// RTRSession manages a single RTR connection to a cache server.
type RTRSession struct {
	address         string
	port            uint16
	preference      uint8
	sourceAddress   string
	networkInstance string
	vrf             *vrfSessionState
	dialFn          func(context.Context, *network.RealDialer, string) (net.Conn, error)
	tlsSettings     *rtrTLSSettings
	pkiConfig       *pki.PKIConfig

	conn      net.Conn
	state     string
	sessionID uint16
	serial    uint32
	version   uint8 // negotiated RTR protocol version (starts at rtrVersionMax)
	response  *rtrResponseIdentity

	// synced is true once an End of Data PDU has completed a sync on this session.
	// state cannot answer that question: it returns to "idle" between polls, and
	// "establish" only says a Cache Response arrived.
	synced bool

	// lastSync records when the most recent End of Data completed on this
	// session; nextRetry records when cacheGroup will retry this cache after a
	// failed attempt; lastSyncFailed tracks whether the most recent sync
	// attempt failed (serial may be stale). All guarded by mu.
	lastSync       time.Time
	nextRetry      time.Time
	lastSyncFailed bool

	// firstAttempt is when this session first asked its cache, zero until then.
	// It never moves, so a cache that accepts the connection and stays silent can
	// be told from one that was only just asked. Guarded by mu.
	firstAttempt time.Time

	// issues routes transient RTR error reports and panic-guard defects to the daemon.
	issues *issuequeue.Queue

	// fullSync is true while the query in flight is a Reset Query whose answer is the
	// cache's whole set, so its End of Data REPLACES the cached set instead of merging
	// into it. Set by startFullSync when the group switches cache, and by a Cache Reset
	// PDU, which says the cache cannot serve the delta this session asked for. Cleared
	// by the End of Data that consumed it.
	fullSync bool

	// Timing parameters from End of Data.
	refreshInterval time.Duration
	retryInterval   time.Duration
	expireInterval  time.Duration

	// pendingVRPs accumulates VRPs between Cache Response and End of Data.
	pendingVRPs []VRP
	pendingDels []VRP

	// pendingASPAs accumulates ASPA records between Cache Response and End of Data.
	pendingASPAs    []ASPARecord
	pendingASPADels []uint32

	// activeRouterKeys holds committed RFC 8210 Section 5.10 Router Keys for this session;
	// stagedRouterKeys holds the in-flight key set between Cache Response and End of Data.
	activeRouterKeys map[routerKeyRecord]struct{}
	stagedRouterKeys map[routerKeyRecord]struct{}

	mu             sync.Mutex
	stopCh         <-chan struct{}
	cache          *ROACache
	aspaCache      *aSPACache
	dataLease      *rtrDataLease
	dataGeneration uint64

	// onASPAChange is called after ASPA data changes at End of Data.
	// The argument is the set of customer ASNs that were modified.
	onASPAChange func([]uint32)

	// onROAChange is called after the ROA cache (VRP set) changes at End of Data, so tracked
	// routes can be re-validated for RFC 6811 Section 4 origin re-validation.
	onROAChange func()
}

// newRTRSession creates a new RTR session for the given cache server.
func newRTRSession(address string, port uint16, pref uint8, sourceAddress string, cache *ROACache, aspaCache *aSPACache, stopCh <-chan struct{}) *RTRSession {
	return &RTRSession{
		address:         address,
		port:            port,
		preference:      pref,
		sourceAddress:   sourceAddress,
		state:           sessionIdle,
		version:         rtrVersionMax,
		refreshInterval: rtrIntervalRefreshDefault,
		retryInterval:   rtrIntervalRetryDefault,
		expireInterval:  rtrIntervalExpireDefault,
		cache:           cache,
		aspaCache:       aspaCache,
		stopCh:          stopCh,
	}
}

// cacheGroup polls the configured RTR cache servers in preference order and loads data from
// one of them at a time.
//
// RFC 8210 Section 10: "The client router attempts to establish a session with each potential
// serving cache in preference order and then starts to load data from the most preferred cache
// to which it can connect and authenticate." The same section defines the leaf an operator
// sets: "Preference: An unsigned integer denoting the router's preference to connect to that
// cache; the lower the value, the more preferred."
//
// It owns one goroutine. The caller creates the group, starts Run in that goroutine, and stops
// it by closing the stop channel the sessions carry; the caller MUST wait for Run to return
// before it reads the sessions for anything but a Snapshot. Not safe for concurrent use: only
// that goroutine calls poll and probe.
type cacheGroup struct {
	// sessions holds the configured cache servers, most preferred first. newCacheGroup's
	// one caller establishes that order.
	sessions []*RTRSession

	// holder is the session whose data the ROA and ASPA caches carry, nil until the first
	// sync completes. A round won by any other session replaces that data rather than
	// merging into it: RFC 8210 Section 10 says caches "simply cannot be rigorously
	// synchronous", so one cache's serial says nothing about another cache's set.
	holder *RTRSession

	// retryAt holds, for the session at the same index, when its Retry Interval runs out
	// after its last failed attempt. The zero time is a session that has not failed. poll and
	// probe both read it, so no path asks a cache again before its own Retry Interval runs out,
	// and probe asks a more-preferred cache again as soon as it does.
	retryAt []time.Time

	vrfWake        chan struct{}
	vrfResetMu     sync.Mutex
	vrfReset       map[string]struct{}
	vrfAddrWake    chan struct{}
	vrfAddrResetMu sync.Mutex
	vrfAddrReset   map[string]struct{}

	stopCh <-chan struct{}
}

// newCacheGroup creates the group over sessions, which MUST be ordered most preferred first.
func newCacheGroup(sessions []*RTRSession, stopCh <-chan struct{}) *cacheGroup {
	if len(sessions) != 0 {
		sessions[0].mu.Lock()
		lease := sessions[0].dataLeaseLocked()
		sessions[0].mu.Unlock()
		for _, session := range sessions[1:] {
			session.mu.Lock()
			session.dataLease = lease
			session.mu.Unlock()
		}
	}
	return &cacheGroup{
		sessions:     sessions,
		retryAt:      make([]time.Time, len(sessions)),
		vrfWake:      make(chan struct{}, 1),
		vrfReset:     make(map[string]struct{}),
		vrfAddrWake:  make(chan struct{}, 1),
		vrfAddrReset: make(map[string]struct{}),
		stopCh:       stopCh,
	}
}

func (g *cacheGroup) wakeVRF(instance string) {
	inst := normalizeNetworkInstance(instance)
	g.vrfResetMu.Lock()
	if g.vrfReset == nil {
		g.vrfReset = make(map[string]struct{})
	}
	g.vrfReset[inst] = struct{}{}
	g.vrfResetMu.Unlock()
	if g.vrfWake == nil {
		return
	}
	select {
	case g.vrfWake <- struct{}{}:
	default:
	}
}

func (g *cacheGroup) drainVRFReset() []string {
	g.vrfResetMu.Lock()
	defer g.vrfResetMu.Unlock()
	if len(g.vrfReset) == 0 {
		return nil
	}
	out := make([]string, 0, len(g.vrfReset))
	for inst := range g.vrfReset {
		out = append(out, inst)
	}
	clear(g.vrfReset)
	return out
}

func (g *cacheGroup) resetVRFRetry(instances []string) {
	for i, s := range g.sessions {
		if slices.Contains(instances, normalizeNetworkInstance(s.networkInstance)) {
			g.retryAt[i] = time.Time{}
		}
	}
}

func (g *cacheGroup) wakeVRFIfRetrying(instance string) {
	inst := normalizeNetworkInstance(instance)
	g.vrfAddrResetMu.Lock()
	if g.vrfAddrReset == nil {
		g.vrfAddrReset = make(map[string]struct{})
	}
	g.vrfAddrReset[inst] = struct{}{}
	g.vrfAddrResetMu.Unlock()
	if g.vrfAddrWake == nil {
		return
	}
	select {
	case g.vrfAddrWake <- struct{}{}:
	default:
	}
}

func (g *cacheGroup) drainVRFAddrReset() []string {
	g.vrfAddrResetMu.Lock()
	defer g.vrfAddrResetMu.Unlock()
	if len(g.vrfAddrReset) == 0 {
		return nil
	}
	out := make([]string, 0, len(g.vrfAddrReset))
	for inst := range g.vrfAddrReset {
		out = append(out, inst)
	}
	clear(g.vrfAddrReset)
	return out
}

func (g *cacheGroup) resetVRFRetryIfFailed(instances []string) (wokeHolder, wokeAny bool) {
	for i, s := range g.sessions {
		if !slices.Contains(instances, normalizeNetworkInstance(s.networkInstance)) {
			continue
		}
		if g.retryAt[i].IsZero() {
			continue
		}
		g.retryAt[i] = time.Time{}
		wokeAny = true
		if s == g.holder {
			wokeHolder = true
		}
	}
	return wokeHolder, wokeAny
}

// Run polls the caches until the stop channel closes.
//
// The loop has no other bound, and that is the decision: a router polls its caches for as long
// as it runs. Two clocks drive it. A full round (poll) runs when the delay the previous round
// returned has passed: the holder's Refresh Interval, or, when no cache answered, the time until
// the first of them may be asked again.
// In between, while a more-preferred cache than the holder has failed, a probe (probe) asks that
// cache again when its own Retry Interval runs out, which is the same section's "When a
// more-preferred cache becomes available, if resources allow, it would be prudent for the client
// to start fetching from that cache." A probe that takes the load restarts the full-round clock
// on the new holder's Refresh Interval.
func (g *cacheGroup) Run() {
	if len(g.sessions) == 0 {
		return
	}

	pollAt := time.Now()
	for {
		wake, probing := pollAt, false
		if probeAt, ok := g.nextProbe(); ok {
			if probeAt.Before(pollAt) {
				wake, probing = probeAt, true
			}
		}

		select {
		case <-g.stopCh:
			return
		case <-g.vrfWake:
			instances := g.drainVRFReset()
			if len(instances) == 0 {
				continue
			}
			g.resetVRFRetry(instances)
			probing = g.holder != nil && !slices.Contains(instances, normalizeNetworkInstance(g.holder.networkInstance))
		case <-g.vrfAddrWake:
			instances := g.drainVRFAddrReset()
			if len(instances) == 0 {
				continue
			}
			wokeHolder, wokeAny := g.resetVRFRetryIfFailed(instances)
			if !wokeAny {
				continue
			}
			probing = g.holder != nil && !wokeHolder
		case <-time.After(time.Until(wake)):
		}

		if !probing {
			pollAt = time.Now().Add(g.poll())
			continue
		}
		if delay, won := g.probe(); won {
			pollAt = time.Now().Add(delay)
		}
	}
}

// poll runs one round over the caches and returns how long to wait before the next one.
//
// The first cache that completes a sync ends the round and its Refresh Interval times the next
// one. A cache still inside its Retry Interval is passed over as if it had failed, so the round
// falls through to the next cache: RFC 8210 Section 6, "The router SHOULD NOT retry sooner than
// indicated by this parameter." The holder's Refresh Interval can be far shorter than another
// cache's Retry Interval, so without the skip a round would ask a cache that failed early.
//
// When no cache answers, the next round runs when the first of them may be asked again: the
// Retry Interval of a cache that failed in this round, or what is left of the Retry Interval of
// a cache passed over. Every cache is then either asked in that round or still inside its Retry
// Interval, so no round passes over a cache that may be asked.
func (g *cacheGroup) poll() time.Duration {
	delay, delaySet := rtrIntervalRetryDefault, false
	for i, s := range g.sessions {
		if s.stopped() {
			return delay
		}

		var wait time.Duration
		pending := time.Until(g.retryAt[i])
		switch {
		case pending > 0:
			wait = pending
		case g.load(i):
			return s.pollDelay(true)
		default:
			wait = s.pollDelay(false)
		}
		if !delaySet || wait < delay {
			delay, delaySet = wait, true
		}
	}

	setSessionsActive(0)
	return delay
}

// nextProbe returns when the first cache more preferred than the holder may be asked again, and
// false when no cache is more preferred than the holder, or no cache holds the data at all.
func (g *cacheGroup) nextProbe() (time.Time, bool) {
	var earliest time.Time
	found := false
	for i, s := range g.sessions {
		if s == g.holder {
			return earliest, found
		}
		if !found || g.retryAt[i].Before(earliest) {
			earliest, found = g.retryAt[i], true
		}
	}
	return time.Time{}, false
}

// probe asks the caches more preferred than the holder whose Retry Interval has run out, most
// preferred first, and returns the winner's Refresh Interval and true when one of them took the
// load. It returns false, and the holder keeps the load, when none did.
//
// The holder itself is never asked, so a probe never polls it early. RFC 8210 Section 6: "The
// router SHOULD NOT poll the cache sooner than indicated by this parameter." A cache still inside
// its Retry Interval is skipped, by the same section: "The router SHOULD NOT retry sooner than
// indicated by this parameter."
func (g *cacheGroup) probe() (time.Duration, bool) {
	now := time.Now()
	for i, s := range g.sessions {
		if s == g.holder {
			return 0, false
		}
		if s.stopped() {
			return 0, false
		}
		if now.Before(g.retryAt[i]) {
			continue
		}
		if g.load(i) {
			return s.pollDelay(true), true
		}
	}
	return 0, false
}

// load runs one attempt to take the data from the session at index i, and reports whether that
// session now holds it. A session that is not the holder is asked for its whole set. A failed
// attempt starts the session's Retry Interval in retryAt.
//
// Both callers walk the sessions most preferred first and stop at the first one that loads, so
// every cache ahead of this one has failed in this round or is still inside its Retry Interval.
func (g *cacheGroup) load(i int) bool {
	s := g.sessions[i]
	if s != g.holder {
		s.startFullSync()
	}

	err := s.syncOnce()
	if errors.Is(err, errRtrCacheResetReceivedWillDo) {
		// RFC 8210 Section 8.3: "If there are no more-preferred caches, it MUST issue a Reset
		// Query and get an entire new load from the cache."
		// No cache ahead of this one is available, so the Reset Query goes to this cache now.
		// handlePDU cleared the serial, so this query is the Reset Query. The bound is one per
		// attempt: a second Cache Reset fails the attempt, so a cache that answers every query
		// with Cache Reset cannot hold the round in a loop.
		err = s.syncOnce()
	}
	if err != nil {
		retryAt := time.Now().Add(s.pollDelay(false))
		g.retryAt[i] = retryAt
		s.markSyncFailed(retryAt)
		logger().Warn("rtr: cache did not answer, trying the next one in preference order",
			"code", codeDoctorRPKICacheDown,
			"address", s.address, "preference", s.preference, "retry-at", retryAt.UTC().Format(time.RFC3339), "error", err)
		return false
	}

	g.retryAt[i] = time.Time{}
	g.holder = s
	if s.Snapshot().Synced {
		setSessionsActive(1)
	} else {
		setSessionsActive(0)
	}
	return true
}

// syncOnce runs one connect-query-sync cycle against this cache and closes the connection
// behind it.
//
// A version downgrade is not a failure of the cache, so it costs the cache no turn in the
// preference order: RFC 8210 Section 7 has the router retry at the lower version. The retry
// count is bounded by the version range, because connectAndSync asks for a downgrade only
// while the session version is above rtrVersionMin and lowers it each time.
func (s *RTRSession) syncOnce() error {
	s.markAttemptStarted(time.Now())
	err := errRtrVersionDowngrade
	for range rtrVersionMax - rtrVersionMin + 1 {
		err = s.connectAndSync()
		s.close()
		if !errors.Is(err, errRtrVersionDowngrade) {
			return err
		}
	}
	return err
}

// markAttemptStarted records when this session first asked its cache. A later
// attempt leaves the record alone. Safe for concurrent use.
func (s *RTRSession) markAttemptStarted(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.firstAttempt.IsZero() {
		s.firstAttempt = now
	}
}

// startFullSync makes this session's next query a Reset Query and has its End of Data replace
// the cached set instead of merging into it.
//
// RFC 8210 Section 10: "If the client decides to switch to a new cache, it SHOULD retain the
// data from the previous cache until it has a full set of data from one or more other caches."
// The replacement happens inside the End of Data handler, under one lock, so the previous
// cache's data stays live for every validation until the new full set is there to take over.
func (s *RTRSession) startFullSync() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.serial = 0
	s.fullSync = true
}

// stopped reports whether the stop channel has been closed.
func stopped(stopCh <-chan struct{}) bool {
	select {
	case <-stopCh:
		return true
	default:
		return false
	}
}

// pollDelay returns how long to wait before the next Serial Query or Reset Query.
//
// RFC 8210 Section 6: the Refresh Interval "tells the router how long to wait before
// next attempting to poll the cache", and its countdown "starts upon receipt of the
// containing End Of Data PDU". The Retry Interval "tells the router how long to wait
// before retrying a failed Serial Query or Reset Query", and its countdown "starts
// upon failure of the query". Waiting the retry interval after a sync completed polls
// the cache more often than the cache asked for: against a cache sending refresh 3600
// and retry 600, six times more often.
//
// A query that failed takes the retry interval whatever a previous End of Data said,
// which also covers the same section's "if the router has never issued a successful
// query against a particular cache, it SHOULD retry periodically using the default
// Retry Interval".
func (s *RTRSession) pollDelay(synced bool) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if synced {
		return s.refreshInterval
	}
	return s.retryInterval
}

// stopped reports whether this session's stop channel has been closed.
func (s *RTRSession) stopped() bool {
	return stopped(s.stopCh)
}

// connectAndSync authenticates the selected transport and runs the RTR protocol.
func (s *RTRSession) connectAndSync() error {
	var vrfCtx context.Context
	if s.vrf != nil {
		var absent bool
		vrfCtx, absent = s.vrf.context()
		if absent {
			return vrffollow.ErrNoDevice
		}
	}

	addr := net.JoinHostPort(s.address, strconv.Itoa(int(s.port)))
	dialer := &network.RealDialer{
		Timeout: 30 * time.Second,
		Device:  network.NormalizeDevice(s.networkInstance),
	}
	src, err := network.ParseSourceAddress(s.sourceAddress)
	if err != nil {
		return err
	}
	if err := dialer.SetSourceAddress(src); err != nil {
		return err
	}

	// The dial and TLS handshake share one bounded, cancellable attempt. A
	// stopped session must not wait for an unauthenticated peer to finish TLS.
	baseCtx := context.Background()
	if vrfCtx != nil {
		baseCtx = vrfCtx
	}
	dialCtx, cancelDial := context.WithTimeout(baseCtx, 30*time.Second)
	defer cancelDial()
	go func() {
		select {
		case <-s.stopCh:
			cancelDial()
		case <-dialCtx.Done():
		}
	}()

	var conn net.Conn
	if s.dialFn != nil {
		conn, err = s.dialFn(dialCtx, dialer, addr)
	} else {
		conn, err = dialer.DialContext(dialCtx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("connect %s: %w", addr, err)
	}

	s.mu.Lock()
	if s.stopped() {
		s.mu.Unlock()
		_ = conn.Close()
		return context.Canceled
	}
	if vrfCtx != nil && vrfCtx.Err() != nil {
		s.mu.Unlock()
		_ = conn.Close()
		return context.Canceled
	}
	s.conn = conn
	s.state = sessionConnect
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.state = sessionIdle
		s.mu.Unlock()
	}()
	if s.tlsSettings != nil {
		secure, err := s.startTLS(dialCtx, conn)
		if err != nil {
			_ = conn.Close()
			return err
		}
		conn = secure
		s.mu.Lock()
		s.conn = conn
		s.mu.Unlock()
	}
	cancelDial()

	// Send initial query with current negotiated version.
	s.prepareQuery()
	buf := make([]byte, pduSerialQueryLen)
	if s.serial == 0 {
		n := writeResetQuery(buf, 0, s.version)
		if _, err := conn.Write(buf[:n]); err != nil {
			return fmt.Errorf("write reset query: %w", err)
		}
	} else {
		n := writeSerialQuery(buf, 0, s.version, s.sessionID, s.serial)
		if _, err := conn.Write(buf[:n]); err != nil {
			return fmt.Errorf("write serial query: %w", err)
		}
	}

	// Read and process PDUs until End of Data or error.
	return s.readLoop(conn)
}

// What one load of a cache may take. The group asks no other cache while a load
// runs, and keeps each record it reads until the End of Data, so a cache that sends
// records or Serial Notifies for ever would hold both. The whole RPKI has under a
// million records.
const (
	rtrLoadMax     = 15 * time.Minute
	rtrLoadPDUsMax = 5_000_000
)

// errRtrLoadTooLong ends a load with more than rtrLoadPDUsMax PDUs.
var errRtrLoadTooLong = errors.New("rtr: the cache sent 5000000 PDUs and no End of Data")

// readLoop reads PDUs from the connection until End of Data or error.
//
// It is the RTR session's network-input task, so its panic boundary sits here,
// once per sync and never per PDU: a Ze defect a cache's PDU reaches is logged,
// counted and crash-recorded by rpkiPanics().read, the cache gets an Error Report
// Internal Error (reportInternalError), and readLoop returns the panic as its
// error. syncOnce then closes the connection and cacheGroup.load fails the
// attempt, so the next cache in preference order takes the load and this one is
// asked again after its Retry Interval.
func (s *RTRSession) readLoop(conn net.Conn) (readErr error) {
	var inFlight pduInFlight
	defer rpkiPanics().read.Contain(
		func() taskguard.Context { return s.describeRead(inFlight) },
		func(contained *taskguard.Panic) {
			// RFC 8210 Section 5.11, Section 12
			s.reportInternalError(conn, inFlight)
			readErr = contained
		})

	headerBuf := make([]byte, pduHeaderLen)

	ends := time.Now().Add(rtrLoadMax)
	for received := 0; ; received++ {
		if received >= rtrLoadPDUsMax {
			return errRtrLoadTooLong
		}
		// Bound an idle read separately from the published data's lease. A
		// received PDU may extend this deadline, never the payload lifetime, and
		// never the time the whole load has.
		deadline := time.Now().Add(s.expireInterval)
		if deadline.After(ends) {
			deadline = ends
		}
		if err := conn.SetReadDeadline(deadline); err != nil {
			return fmt.Errorf("set deadline: %w", err)
		}

		if _, err := io.ReadFull(conn, headerBuf); err != nil {
			return fmt.Errorf("read header: %w", err)
		}

		hdr, err := parseHeader(headerBuf)
		if err != nil {
			return err
		}
		inFlight = pduInFlight{header: hdr, parsed: true}

		// Read remaining bytes.
		remaining := int(hdr.Length) - pduHeaderLen
		if remaining < 0 || remaining > 65536 {
			return fmt.Errorf("rtr: invalid PDU length: %d", hdr.Length)
		}

		var pduBuf []byte
		if remaining > 0 {
			pduBuf = make([]byte, int(hdr.Length))
			copy(pduBuf, headerBuf)
			if _, err := io.ReadFull(conn, pduBuf[pduHeaderLen:]); err != nil {
				return fmt.Errorf("read PDU body: %w", err)
			}
		} else {
			pduBuf = headerBuf
		}

		// RFC 8210 Sections 5.8 and 8.1: the stream must open its payload
		// sequence with Cache Response before a payload can reach the handler.
		err = s.checkStreamSequence(hdr, pduBuf)
		var done bool
		if err == nil {
			done, err = s.handlePDU(hdr, pduBuf)
		}
		if err != nil {
			return s.handleResponseError(conn, hdr, pduBuf, err)
		}
		if done {
			return nil
		}
	}
}

// handleResponseError classifies a stream or PDU failure, revokes cached data
// when required, sends an Error Report PDU (except for an Error Report PDU),
// and closes the transport before running any joined revalidation callbacks.
func (s *RTRSession) handleResponseError(conn net.Conn, hdr rTRHeader, pduBuf []byte, err error) error {
	// RFC 8210 Sections 5.1, 5.11, 7, and 12.
	if code, classified := rtrResponseErrorCode(hdr, err); classified {
		// RFC 8210 Section 5.1; draft-ietf-sidrops-8210bis Section 12.
		if notify := s.revokeResponseData(err, code); notify != nil {
			// MUST close before the joined callbacks, which can wait for
			// route revalidation. Defers run in reverse registration order.
			defer notify()
			defer conn.Close() //nolint:errcheck // The protocol or write error remains authoritative; close releases the failed transport.
		}
		// RFC 8210 Section 5.11: "An Error Report PDU MUST NOT be sent for an Error Report PDU."
		if hdr.Type != pduErrorRpt {
			report := make([]byte, 16+len(pduBuf))
			n := writeErrorReport(report, s.version, code, pduBuf)
			if deadlineErr := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); deadlineErr != nil {
				return errors.Join(err, deadlineErr)
			}
			if _, writeErr := conn.Write(report[:n]); writeErr != nil {
				return errors.Join(err, writeErr)
			}
		}
	}
	return err
}

// handlePDU processes a single RTR PDU. Returns true when session sync is complete.
func (s *RTRSession) handlePDU(hdr rTRHeader, buf []byte) (bool, error) {
	// RFC 8210 Sections 5.1, 5.5, 5.8, and 7.
	if err := s.checkResponseIdentity(hdr); err != nil {
		return false, err
	}
	// Section 7: unrecognized versions require downgrade or Error Report 4
	// and termination. Serial Notify is ignored during initial synchronization
	// regardless of its version; Error Reports must not elicit Error Reports.
	if hdr.Type != pduSerialNotify && hdr.Type != pduErrorRpt {
		if hdr.Version < rtrVersionMin || hdr.Version > rtrVersionMax {
			return false, errRtrUnsupportedProtocol
		}
	}
	switch hdr.Type {
	case pduCacheResp:
		s.mu.Lock()
		s.sessionID = hdr.SessionID
		s.version = hdr.Version
		s.response = &rtrResponseIdentity{version: hdr.Version, sessionID: hdr.SessionID}
		s.state = sessionEstablish
		s.pendingVRPs = nil
		s.pendingDels = nil
		s.pendingASPAs = nil
		s.pendingASPADels = nil
		s.stagedRouterKeys = nil
		s.mu.Unlock()
		return false, nil

	case pduIPv4Prefix:
		vrp, announce, err := parseIPv4Prefix(buf)
		if err != nil {
			return false, err
		}
		s.mu.Lock()
		if announce {
			s.pendingVRPs = append(s.pendingVRPs, vrp)
		} else {
			s.pendingDels = append(s.pendingDels, vrp)
		}
		s.mu.Unlock()
		return false, nil

	case pduIPv6Prefix:
		vrp, announce, err := parseIPv6Prefix(buf)
		if err != nil {
			return false, err
		}
		s.mu.Lock()
		if announce {
			s.pendingVRPs = append(s.pendingVRPs, vrp)
		} else {
			s.pendingDels = append(s.pendingDels, vrp)
		}
		s.mu.Unlock()
		return false, nil

	case pduASPA:
		if s.version < 2 {
			return false, fmt.Errorf("rtr: ASPA PDU received in v%d session (protocol violation)", s.version)
		}
		rec, announce, err := parseASPAPDU(buf)
		if err != nil {
			return false, err
		}
		s.mu.Lock()
		if announce {
			s.pendingASPAs = append(s.pendingASPAs, rec)
		} else {
			s.pendingASPADels = append(s.pendingASPADels, rec.CustomerAS)
		}
		s.mu.Unlock()
		return false, nil

	case pduEndOfData:
		params, err := parseEndOfData(buf)
		if err != nil {
			return false, err
		}
		applied, err := s.applyEndOfData(params, time.Now())
		if err != nil {
			return false, err
		}
		announced, withdrawn := applied.announced, applied.withdrawn
		aspaAnnounced, aspaWithdrawn := applied.aspaAnnounced, applied.aspaWithdrawn
		aspaChanged, fullSync := applied.aspaChanged, applied.fullSync

		// Notify ASPA change callback (re-validation trigger).
		if len(aspaChanged) > 0 && s.onASPAChange != nil {
			s.onASPAChange(aspaChanged)
		}

		// Notify ROA change callback (RFC 6811 Section 4: re-validate installed routes when the
		// VRP set changes). Any announce or withdraw can flip a covering prefix's state, and a
		// full sync swapped the whole set, so it can flip one even when this cache sent no
		// prefix at all.
		if (fullSync || announced > 0 || withdrawn > 0) && s.onROAChange != nil {
			s.onROAChange()
		}

		if m := rpkiMetricsPtr.Load(); m != nil {
			v4, v6 := s.cache.Count()
			m.vrpsCached.Set(float64(v4 + v6))
		}

		logger().Info("rtr: sync complete",
			"address", s.address,
			"serial", params.SerialNumber,
			"announced", announced,
			"withdrawn", withdrawn,
			"aspa-announced", aspaAnnounced,
			"aspa-withdrawn", aspaWithdrawn,
			"refresh", params.RefreshInterval)
		return true, nil

	case pduCacheReset:
		// The cache cannot serve the delta this session asked for, so the next query is a
		// Reset Query and its answer is the whole set. It replaces what ze holds rather
		// than merging into it: the records this session withdrew while ze was away would
		// otherwise stay valid forever, with nothing left to withdraw them.
		s.mu.Lock()
		s.serial = 0
		s.fullSync = true
		s.mu.Unlock()
		return true, errRtrCacheResetReceivedWillDo

	case pduSerialNotify:
		// Ignore during sync per RFC 8210 Section 7.
		return false, nil

	case pduErrorRpt:
		errCode := hdr.SessionID // Error code is in bytes 2-3.
		// 8210bis Section 7: retry at the cache's advertised version C,
		// never at a guessed version or one this cache has already rejected.
		if errCode == errUnsupportedVersion {
			if hdr.Version < rtrVersionMin || hdr.Version >= s.version {
				return false, fmt.Errorf("rtr: no supported common version with cache version %d", hdr.Version)
			}
			s.mu.Lock()
			s.version = hdr.Version
			// Serial numbers and session IDs belong to the negotiated version.
			// Fetch a complete lower-version set; no ASPAs survive a v1 sync.
			s.serial = 0
			s.fullSync = true
			s.mu.Unlock()
			logger().Info("rtr: version downgrade", "address", s.address, "new-version", s.version)
			return false, errRtrVersionDowngrade
		}
		if errCode == errNoDataAvail {
			// Section 8.4: leave this response and try the next cache. If none
			// answers, the group retries with a Reset Query, not an old serial.
			s.mu.Lock()
			s.serial = 0
			s.fullSync = true
			s.mu.Unlock()
			s.logNonFatalErrorReport(errCode)
			return false, errRtrNoDataAvailable
		}
		if isFatalError(errCode) {
			return false, fmt.Errorf("rtr: fatal error code %d from cache", errCode)
		}
		s.logNonFatalErrorReport(errCode)
		return false, nil

	case pduRouterKey:
		// RFC 8210 Section 5.10: parse Router Key PDU and detect duplicates
		// comparing Subject Public Key values as well as SKIs and ASNs.
		rec, announce, err := parseRouterKeyPDU(buf)
		if err != nil {
			return false, err
		}
		if err := s.applyStagedRouterKey(rec, announce); err != nil {
			return false, err
		}
		return false, nil
	}

	return false, fmt.Errorf("rtr: unknown PDU type %d", hdr.Type)
}

// markSyncFailed records that the latest poll/sync attempt for this cache
// failed and stores when cacheGroup will retry it. Safe for concurrent use.
func (s *RTRSession) markSyncFailed(retryAt time.Time) {
	s.mu.Lock()
	s.lastSyncFailed = true
	s.nextRetry = retryAt
	s.mu.Unlock()
}

// logNonFatalErrorReport logs a non-fatal RTR Error Report PDU from the cache
// with the RTR error code under "error-code" and the doctor code under "code",
// and raises a transient error event to the daemon (AC-65).
func (s *RTRSession) logNonFatalErrorReport(errCode uint16) {
	cache := net.JoinHostPort(s.address, strconv.Itoa(int(s.port)))
	subject := fitReportText(cache, rpc.ReportSubjectMax)
	var tb textbuf.Buffer
	tb.Str("rtr: cache ").Str(cache).
		Str(" sent non-fatal Error Report PDU (error code ").Uint16(errCode).
		Str("); sync against this cache could not complete and will retry or fail over.")
	msg := fitReportText(tb.String(), rpc.ReportMessageMax)
	reportErr := s.issues.RaiseError(codeDoctorRPKICacheErrorReport, subject, msg, fixShowRPKI, func(cbErr error) {
		logger().Warn("rtr: failed to report cache error report to daemon",
			"code", codeDoctorRPKICacheErrorReport,
			"address", s.address,
			"error-code", errCode,
			"error", cbErr)
	})
	logger().Warn("rtr: non-fatal error from cache",
		"address", s.address, "error-code", errCode, "code", codeDoctorRPKICacheErrorReport,
		issuequeue.Outcome(reportErr))
}

// endOfDataApplied is what applyEndOfData changed, for the callbacks, the metric and the log
// line handlePDU runs once both locks are released.
type endOfDataApplied struct {
	announced, withdrawn         int
	aspaAnnounced, aspaWithdrawn int
	aspaChanged                  []uint32
	fullSync                     bool
}

// applyEndOfData commits the records this sync accumulated and the End of Data's parameters,
// under the session lock and the data lease's lock, both released by defer: a panic inside a
// cache update, which the read task's boundary contains, MUST NOT leave either held, or the
// connection close behind it and every later sync sharing the lease would block forever.
func (s *RTRSession) applyEndOfData(params endOfDataParams, received time.Time) (endOfDataApplied, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lease := s.dataLeaseLocked()
	lease.mu.Lock()
	defer lease.mu.Unlock()

	// An overdue timer may not have run yet. A serial delta cannot renew
	// a base whose absolute lifetime ended before this EOD arrived.
	expired := !lease.deadline.IsZero() && !received.Before(lease.deadline)
	if !s.fullSync && (s.dataGeneration != lease.generation || expired) {
		s.serial = 0
		s.fullSync = true
		return endOfDataApplied{}, errRtrDataExpired
	}
	s.serial = params.SerialNumber
	s.synced = true
	s.lastSync = received
	s.lastSyncFailed = false
	s.nextRetry = time.Time{}
	s.response = nil
	if params.RefreshInterval > 0 {
		s.refreshInterval = time.Duration(params.RefreshInterval) * time.Second
	}
	if params.RetryInterval > 0 {
		s.retryInterval = time.Duration(params.RetryInterval) * time.Second
	}
	if params.ExpireInterval > 0 {
		s.expireInterval = time.Duration(params.ExpireInterval) * time.Second
	}
	// Apply the accumulated VRPs. A Reset Query is answered with the cache's whole
	// set, so its End of Data REPLACES what ze holds; a Serial Query is answered with
	// a delta against the set ze already has. Both run under the lock this function
	// holds, so no validation reads a half-applied set.
	applied := endOfDataApplied{
		announced:     len(s.pendingVRPs),
		withdrawn:     len(s.pendingDels),
		aspaAnnounced: len(s.pendingASPAs),
		aspaWithdrawn: len(s.pendingASPADels),
		fullSync:      s.fullSync,
	}
	s.fullSync = false
	if applied.fullSync {
		lease.generation++
		s.cache.Replace(s.pendingVRPs)
	} else {
		s.cache.ApplyDelta(s.pendingDels, s.pendingVRPs)
	}
	s.pendingVRPs = nil
	s.pendingDels = nil

	// Apply the accumulated ASPA records, the same two ways. Only a full sync replaces
	// the whole set. A delta replaces no record but the one for each customer it names,
	// draft-ietf-sidrops-8210bis Section 5.12: "Receipt of an ASPA PDU announcement with
	// the announce/withdraw flag set to 1 when the router already has an ASPA PDU with
	// the same Customer Autonomous System Number from that cache replaces the previous
	// one."
	if s.aspaCache != nil {
		if applied.fullSync {
			applied.aspaChanged = s.aspaCache.Replace(s.pendingASPAs)
		} else if applied.aspaAnnounced > 0 || applied.aspaWithdrawn > 0 {
			applied.aspaChanged = s.aspaCache.changedCustomers(s.pendingASPADels, s.pendingASPAs)
			s.aspaCache.ApplyDelta(s.pendingASPADels, s.pendingASPAs)
		}
	}
	s.pendingASPAs = nil
	s.pendingASPADels = nil
	s.commitRouterKeysLocked(applied.fullSync)
	s.dataGeneration = lease.generation
	lease.renewLocked(received, s.expireInterval)
	return applied, nil
}

// close cleans up the session connection.
func (s *RTRSession) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != nil {
		_ = s.conn.Close()
		s.conn = nil
	}
	s.state = sessionIdle
}

// SessionSnapshot holds a point-in-time copy of session diagnostic fields.
type SessionSnapshot struct {
	Address    string
	Port       uint16
	Preference uint8
	State      string
	// Synced reports a completed sync whose published data has not expired.
	Synced bool
	// Stale reports that the latest sync attempt failed or the cached serial
	// expired, so this cache is not currently in sync (AC-64).
	Stale bool
	// FirstAttempt is when the session first asked its cache, zero until then.
	FirstAttempt    time.Time
	LastSync        time.Time
	NextRetry       time.Time
	Version         uint8
	SessionID       uint16
	Serial          uint32
	RefreshInterval time.Duration
	RetryInterval   time.Duration
	ExpireInterval  time.Duration
}

// Snapshot returns a point-in-time copy of diagnostic fields.
func (s *RTRSession) Snapshot() SessionSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	leaseCurrent := s.dataLease == nil || s.dataLease.current(s.dataGeneration)
	return SessionSnapshot{
		Address:         s.address,
		Port:            s.port,
		Preference:      s.preference,
		State:           s.state,
		Synced:          s.synced && leaseCurrent,
		Stale:           s.lastSyncFailed || (s.synced && !leaseCurrent),
		FirstAttempt:    s.firstAttempt,
		LastSync:        s.lastSync,
		NextRetry:       s.nextRetry,
		Version:         s.version,
		SessionID:       s.sessionID,
		Serial:          s.serial,
		RefreshInterval: s.refreshInterval,
		RetryInterval:   s.retryInterval,
		ExpireInterval:  s.expireInterval,
	}
}
