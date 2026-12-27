// Design: docs/features/interfaces.md -- NTP client plugin
// Related: poll.go -- how long the worker waits between two rounds
// Related: pace.go -- when one server may be asked again
// Related: learned.go -- the servers DHCP named
// Related: session.go -- what goes from one worker to the next
// Related: query.go -- how one server is asked

// Package ntp implements a lightweight NTP client plugin for ze.
// It queries configured NTP servers, sets the system clock via
// Settimeofday, writes to the hardware RTC when available, and
// persists time in the managed store for recovery on devices without RTC.
//
// The plugin subscribes to DHCP lease events to discover NTP servers
// via option 42. Configured servers take priority over DHCP-discovered ones.
package ntp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/beevik/ntp"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/network"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	ntpevents "github.com/ze-software/ze/internal/plugins/ntp/events"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	fixShowDoctor         = "ze show doctor"
	fixShowSystemNTP      = "ze show system ntp"
	subjectClockSynced    = "clock-synced"
	subjectRTCDevice      = "/dev/rtc0"
	subjectLastTime       = "last-time"
	subjectDHCPLeaseEvent = "dhcp-lease-event"
	subjectDNSServers     = "dns-servers"
	subjectNoServerSource = "server"

	dhcpEventWarnInterval = time.Minute
	minRaiseRetryWindow   = time.Minute

	// slewThresholdMsMax is the largest slew-threshold the configuration takes,
	// and so the largest offset Ze ever asks the kernel to slew.
	slewThresholdMsMax = 1000
)

var (
	errEmptyServerAddress                    = errors.New("empty server address")
	errServerAddressContainsControlCharacter = errors.New("server address contains control character")
	errServerUnsynchronized                  = errors.New(lastErrorUnsynchronized)
)

// loggerPtr is the package-level logger, disabled by default.
var loggerPtr atomic.Pointer[slog.Logger]

// Test seams: ntpQueryFn is the per-server NTP query and setClockFn is the
// platform clock setter. They are variables (not direct calls) so unit tests
// can drive doSync/stopAndWait without real network I/O or a privileged
// Settimeofday. Matches the radiusAdminProbe seam convention in the radius
// component. Production code leaves them at their real implementations.
var (
	ntpQueryFn             = queryServer
	ntpQueryFromFn         = queryServerFrom
	ntpQueryFromInDeviceFn = queryServerFromContext
	setClockFn             = setClock
	slewClockFn            = slewClock
	setRTCFn               = setRTC

	// clientClock is the clock a new worker and the plugin's list of learned
	// servers start with.
	clientClock clock.Clock = clock.RealClock{}
)

// ntpConfig holds the parsed NTP configuration.
type ntpConfig struct {
	Enabled         bool
	Servers         []string
	ServerSources   map[string]network.SourceAddress
	ServerInstances map[string]string
	ServerErrs      map[string]error
	ServerNames     map[string]string
	IntervalSec     int // sync interval in seconds (default 3600)
	MaxStepSec      int // max accepted clock step in seconds; 0 means unlimited
	SlewThresholdMs int // max offset in ms for slew (Adjtimex); 0 = always step
}

func normalizeNetworkInstance(raw string) string {
	if raw == "" {
		return ni.DefaultName
	}
	return raw
}

func (c ntpConfig) serverInstance(addr string) string {
	return normalizeNetworkInstance(c.ServerInstances[addr])
}

// firstSourceErr returns the first configured server source-address error, if
// any, in sorted server order.
func firstSourceErr(cfg ntpConfig) error {
	if len(cfg.ServerErrs) == 0 {
		return nil
	}
	for _, addr := range cfg.Servers {
		if err, ok := cfg.ServerErrs[addr]; ok && err != nil {
			return err
		}
	}
	return nil
}

// parseNTPServerSource parses and validates rawSrc for server entry name and
// target address addr.
func parseNTPServerSource(name, addr, rawSrc string) (network.SourceAddress, error) {
	cliPath := "environment ntp server " + name
	if rawSrc == "" {
		return network.SourceAddress{}, opererr.New(
			cliPath+": source-address is not set",
			"Ze opens this connection, so the configuration states the address it sends from",
			"set "+cliPath+" source-address auto",
		)
	}
	src, err := network.ParseSourceAddress(rawSrc)
	if err != nil {
		if errors.Is(err, network.ErrUnspecifiedSource) {
			return network.SourceAddress{}, opererr.New(
				cliPath+": source-address "+rawSrc+" is not an address Ze can send from",
				"it means any address, and the word for that is auto",
				"set "+cliPath+" source-address auto, or give an address of this router",
			)
		}
		return network.SourceAddress{}, opererr.New(
			cliPath+": source-address "+rawSrc+" is not a valid source address",
			err.Error(),
			"set "+cliPath+" source-address auto, or give an address of this router",
		)
	}
	if src.IsListener() {
		return network.SourceAddress{}, opererr.New(
			cliPath+": source-address listener is not supported on NTP",
			"NTP binds no listener of its own to reuse as an outbound source address",
			"set "+cliPath+" source-address auto, or give an address of this router",
		)
	}
	if err := network.CheckSourceFamily(src, addr); err != nil {
		return network.SourceAddress{}, opererr.New(
			cliPath+": "+err.Error(),
			"source-address and target must use the same IP address family",
			"set "+cliPath+" source-address auto, or give an address of the same family as "+addr,
		)
	}
	return src, nil
}

// defaultConfig returns an ntpConfig with sensible defaults.
func defaultConfig() ntpConfig {
	return ntpConfig{
		Enabled:         false,
		IntervalSec:     3600,
		MaxStepSec:      3600,
		SlewThresholdMs: 128,
	}
}

// ntpWarningRun tracks a run of consecutive failures for one persistent NTP
// warning so the worker warns once per run, retries refused raises via
// issuequeue.RunRaises, and clears on recovery. Owned by syncWorker.doSync.
type ntpWarningRun struct {
	failures uint64
	raises   *issuequeue.RunRaises
}

// syncWorker is the long-lived NTP sync goroutine.
type syncWorker struct {
	cfg         ntpConfig
	stop        chan struct{}
	stopOnce    sync.Once // requestStop closes stop once
	done        chan struct{}
	workerCtx   context.Context
	workerStop  context.CancelFunc
	ready       <-chan struct{} // closed on SDK OnStarted; nil in direct unit tests
	state       stateClient     // daemon state RPC client (*sdk.Plugin); nil in unit tests without state
	lookup      nameLookup      // Ze's own DNS client; nil in unit tests, which name servers no query reaches
	routed      routeCheck      // hasRoute; a test that sets lookup sets it too
	links       func() (map[string]int, error)
	issues      *issuequeue.Queue // report-bus queue over *sdk.Plugin; nil in unit tests without publisher
	eventBus    ze.EventBus       // for emitting clock-synced event
	synced      atomic.Bool       // true after first successful NTP sync
	clock       clock.Clock       // every timer and time read of the worker; a test replaces it before start
	source      string            // the server a published "synced" rests on; empty while not synced
	session     *clientSession    // what outlives this worker; the plugin replaces it before start
	list        []string          // the servers the last round read; never edited
	leases      uint64            // the number of new leases the last round read
	poll        pollSchedule
	peers       map[string]*serverState
	rtcWarn     ntpWarningRun
	persistWarn ntpWarningRun

	vrfWake   chan struct{}
	vrfTellMu sync.Mutex
	vrfMu     sync.Mutex
	vrf       map[string]*vrfFollowEntry
}

// lastErrorUnsynchronized is the last-error of a server whose reply carries
// the leap indicator alarm: the server has no time to give, so the operator
// fixes the server's own time source or names another server.
const lastErrorUnsynchronized = "server is not synchronized (leap indicator alarm): it has no time source of its own, so its time is not used; fix the time source on that server, or add another server under environment ntp server"

// serverUnsynchronized reports a reply from a server that is not synchronized
// itself. beevik/ntp Response.Validate tests stratum 0 before the leap
// indicator and answers "kiss of death received" for such a reply, which
// sends the operator after a refusal that never happened. A stratum 0 reply
// that carries a printable kiss code is a real kiss-o'-death packet, and
// acceptReply (reply.go) keeps naming it.
//
// RFC 5905 Section 7.3: "3     | unknown (clock unsynchronized)".
// RFC 5905 Section 7.3: "For packet stratum 0 (unspecified or invalid), this
// is a four-character ASCII [RFC1345] string, called the "kiss code",".
func serverUnsynchronized(resp *ntp.Response) bool {
	if resp.Leap != ntp.LeapNotInSync {
		return false
	}
	if resp.Stratum != 0 {
		return true
	}
	return resp.KissCode == ""
}

func newSyncWorker(cfg ntpConfig, eb ze.EventBus) *syncWorker {
	workerCtx, workerStop := context.WithCancel(context.Background())
	return &syncWorker{
		cfg:        cfg,
		stop:       make(chan struct{}),
		done:       make(chan struct{}),
		workerCtx:  workerCtx,
		workerStop: workerStop,
		eventBus:   eb,
		clock:      clientClock,
		session:    newClientSession(),
		poll:       newPollSchedule(time.Duration(cfg.IntervalSec) * time.Second),
		peers:      make(map[string]*serverState),
		vrfWake:    make(chan struct{}, 1),
	}
}

// start begins the NTP sync loop in a background goroutine.
func (w *syncWorker) start() {
	go w.run()
}

// requestStop signals the worker to stop and does not wait for it. The worker
// ends within one in-flight query (at most 8 seconds, query.go) or one state call
// (stateCallTimeout), whichever it is in. It is safe to call more than once; the
// caller MUST call stopAndWait afterwards to join the worker.
func (w *syncWorker) requestStop() {
	w.stopOnce.Do(func() {
		if w.workerStop != nil {
			w.workerStop()
		}
		close(w.stop)
	})
}

// stopAndWait signals the worker to stop and waits for completion. It MAY
// follow requestStop: the signal is sent once.
func (w *syncWorker) stopAndWait() {
	w.requestStop()
	<-w.done
}

func (w *syncWorker) run() {
	defer close(w.done)
	logger := loggerPtr.Load()
	// Clear standing RTC/persistence warnings before closing w.done so
	// stopAndWait() returns only after clears are queued (before issues.Stop()
	// drains them), preventing stale warnings on disable or worker reload.
	defer func() {
		w.clearRTCFailure(logger)
		w.clearPersistFailure(logger)
	}()

	// Publish initial "enabled but not synced" state.
	w.publishState(false, "", 0, 0)

	// SDK state RPCs MUST begin no earlier than OnStarted (Stage 5 complete).
	// Waiting here keeps Stage-2 configure fast and prevents state-get RPCs
	// from racing the startup handshake.
	if w.ready != nil {
		select {
		case <-w.ready:
		case <-w.stop:
			return
		}
	}

	if w.session.takeRestore() {
		w.restoreSavedTime(logger)
	}

	stopFollow := w.startVRFFollower(logger)
	defer stopFollow()

	// An earlier worker can have asked a server a moment ago.
	w.session.pace.spaceNextRound()
	w.poll.settled = w.session.synchronized.Load()

	// One loop for the whole life of the worker: doSync tells w.poll how the
	// round went, and waitForRound waits what w.poll and the pace say.
	for !w.isStopped() {
		w.doSync(logger)
		if !w.waitForRound() {
			return
		}
	}
}

// restoreSavedTime gives a router without a hardware clock a rough time before
// its first synchronization. The saved time is in the daemon's managed store
// (persist.go).
//
// It moves the clock only forward: Ze saves only a time that came from a server,
// or from an earlier save, carried forward (clientSession.trustedNow, which says
// how far off that can be). Time has passed since the save, so a clock that is
// later is taken as the better one. The caller asks for it only at the first start
// of the process (clientSession.takeRestore). At a reload the clock has kept
// running, and an operator can have corrected it by hand since the save.
func (w *syncWorker) restoreSavedTime(logger *slog.Logger) {
	saved, err := loadTime(context.Background(), w.state)
	if errors.Is(err, errNoSavedTime) {
		logger.Debug("ntp: no saved time to restore", "err", err)
		return
	}
	if err != nil {
		w.reportUnreadableTime(logger, err)
		return
	}
	now := w.clock.Now()
	// Ze trusts the saved time whether or not the clock needs it, so a stop can save
	// it again, carried forward. That time is too early after a suspend, and by as
	// long as the machine was off. Otherwise it is off by at most the last slew and
	// the drift of the local clock.
	w.session.trust(saved, now)
	if !saved.After(now) {
		logger.Info("ntp: the clock is not behind the saved time and is left alone", "saved", saved, "clock", now)
		return
	}
	if err := setClockFn(saved); err != nil {
		logger.Warn("ntp: restore clock failed", "err", err)
		return
	}
	logger.Info("ntp: clock restored from saved time", "time", saved)
}

// reportUnreadableTime tells the operator that a time was saved and could not be
// read. The next synchronization writes a new one.
func (w *syncWorker) reportUnreadableTime(logger *slog.Logger, cause error) {
	const problem = "NTP could not read the saved time, so the clock was not restored; a router without a hardware clock keeps a wrong time until its first synchronization"
	failed := func(err error) {
		logger.Warn("NTP could not deliver the saved-time report to the daemon; check daemon health",
			"code", codeDoctorNTPTimePersistFailed, "error", err, "fix", fixShowDoctor)
	}
	queued := w.issues.RaiseError(codeDoctorNTPTimePersistFailed, subjectLastTime,
		report.FitMessage(problem+". Cause: "+cause.Error()), fixShowDoctor, failed)
	logger.Warn(problem,
		"code", codeDoctorNTPTimePersistFailed, "error", cause, "fix", fixShowDoctor, issuequeue.Outcome(queued))
}

// readServers returns the servers Ze asks now, and the number of new leases DHCP
// announced. The configured servers come first in priority: with one of them, the
// servers DHCP named are not asked. The caller MUST NOT edit the slice.
func (w *syncWorker) readServers() ([]string, uint64) {
	learned, leases := w.session.learned.snapshot()
	if len(w.cfg.Servers) > 0 {
		return w.cfg.Servers, leases
	}
	return learned, leases
}

// roundOwed reports whether the news calls for a round before the
// schedule does. It compares with what the last round read, so a signal for
// something that round has seen already owes nothing.
//
// A new lease, or other DNS servers for the router, owes one only until a server has
// corrected the clock. The uplink has just come up, and a server that was silent or
// did not resolve a moment ago can answer now.
func (w *syncWorker) roundOwed() bool {
	servers, leases := w.readServers()
	if !slices.Equal(servers, w.list) {
		return true
	}
	return leases != w.leases && !w.session.synchronized.Load()
}

// waitForRound waits until the next round is due, or until DHCP changes the
// servers Ze asks. New servers are asked at once, and they get a burst of their
// own if they do not reply. A server Ze has just asked waits for pollIntervalMin
// even then. It returns false when the worker must stop.
//
// The wait is the one of the schedule, or longer when every server must be left
// alone for longer.
func (w *syncWorker) waitForRound() bool {
	wait := max(w.poll.wait, w.session.pace.untilDue(w.list, w.clock.Now()))
	timer := w.clock.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case <-timer.C():
			return true
		case <-w.session.learned.news:
			if !w.roundOwed() {
				continue
			}
			w.poll.restart()
			w.session.pace.spaceNextRound()
			return true
		case <-w.vrfWake:
			w.poll.restart()
			return true
		case <-w.stop:
			return false
		}
	}
}

// doSync queries the NTP servers that may be asked now, updates per-server
// state, selects the best of the servers that answered in this round, and
// adjusts the clock. It reports the outcome to w.poll, which decides the wait
// before the next round. Returns true if the clock was adjusted.
func (w *syncWorker) doSync(logger *slog.Logger) bool {
	servers, leases := w.readServers()
	w.list, w.leases = servers, leases
	w.dropDepartedPeers(servers)
	w.session.pace.forget(servers, w.clock.Now())
	if len(servers) == 0 {
		w.poll.noServer()
		w.publishState(false, "", 0, 0)
		logger.Warn("ntp: no servers configured")
		return false
	}

	// Jitter of 0 to 250 ms, so that routers started together do not query one
	// server at the same instant. This is Ze's own choice: no RFC 5905 section
	// asks for it, and only the example code of its Appendix A randomizes a poll.
	jitter := time.Duration(rand.IntN(250)) * time.Millisecond //nolint:gosec // jitter, not security
	if !w.sleepOrStop(jitter) {
		return false
	}

	// Query the servers and update per-server state. Check the stop channel
	// before each server so a reload or shutdown that lands mid-sync waits out
	// at most one in-flight query (query.go bounds it), not
	// len(servers) x that. The query has no context/cancel, so stop-checks
	// between the serial per-server queries are the bound (see startup-resilience
	// spec, FIX 1). Returning false here is the normal "did not sync" signal,
	// and the worker loop then sees the stop.
	now := w.clock.Now()
	inBurst := w.poll.inBurst()
	pace := w.session.pace
	asked, silent := false, false
	answered := make([]serverState, 0, len(servers))
	for _, addr := range servers {
		if w.isStopped() {
			return false
		}
		ps := w.getOrCreatePeer(addr)
		// A burst is for a server that does not reply. One that asked Ze to slow
		// down, or that has no time of its own, must not get a query every two
		// seconds because another server is silent, so doSync skips it there.
		if inBurst && ps.refused {
			continue
		}
		// RFC 5905 Section 7.4: a server that said RATE is left alone for its own
		// interval (pace.go). A worker that replaced another one has not seen the
		// RATE itself, so the state it shows says why the server is not asked.
		if !pace.due(addr, w.clock.Now()) {
			if pace.isSlowed(addr) {
				ps.refused = true
				ps.LastError = ntp.ErrKissOfDeath.Error()
			}
			continue
		}
		if srcErr, hasErr := w.cfg.ServerErrs[addr]; hasErr && srcErr != nil {
			ps.LastError = srcErr.Error()
			ps.Reach = reachShift(ps.Reach, false)
			name := w.cfg.ServerNames[addr]
			if name == "" {
				name = addr
			}
			logger.Warn("ntp: server source-address is not usable; skipping server",
				"server", name, "address", addr, "err", srcErr,
				"code", codeDoctorServiceNotStarted, "fix", "set environment ntp server "+name+" source-address auto")
			continue
		}
		asked = true
		// A name that does not resolve sent nothing to the server, so the pace of
		// that server does not change.
		target, err := w.addressOf(addr)
		if err != nil {
			silent = true
			ps.Reach = reachShift(ps.Reach, false)
			ps.LastError = err.Error()
			logger.Warn("ntp: server name lookup failed", "server", addr, "err", err,
				"code", codeNTPServerUnreachable, "fix", fixShowSystemNTP)
			continue
		}
		// A stop that arrived during the lookup must not wait for a reply as well.
		if w.isStopped() {
			return false
		}
		ps.LastQuery = now
		sent := w.clock.Now()

		var resp *ntp.Response
		inst := w.cfg.serverInstance(addr)
		if network.NormalizeDevice(inst) != "" {
			src, ok := w.cfg.ServerSources[addr]
			if !ok {
				src = network.SourceAddressAuto()
			}
			queryCtx := w.vrfQueryContext(inst)
			resp, err = ntpQueryFromInDeviceFn(queryCtx, target, src, inst)
		} else if src, ok := w.cfg.ServerSources[addr]; ok && src.IsAddr() {
			resp, err = ntpQueryFromFn(target, src)
		} else {
			resp, err = ntpQueryFn(target)
		}
		replied := w.clock.Now() // or the moment Ze stopped waiting
		if err == nil && !isRateKiss(resp) && steppedBetween(sent, replied) {
			err = errClockSteppedInQuery
		}
		if err != nil {
			pace.unanswered(addr, replied)
			if !ps.refused {
				silent = true
			}
			ps.Reach = reachShift(ps.Reach, false)
			ps.LastError = err.Error()
			logger.Warn("ntp: query failed", "server", addr, "err", err)
			continue
		}

		// RFC 5905 Sections 7.3 and 7.4: the leap indicator and the kiss code
		// are judged before the time in the reply is read.
		if err := acceptReply(resp); err != nil {
			if isRateKiss(resp) {
				pace.rateExceeded(addr, replied, w.poll.wait)
			} else {
				pace.unanswered(addr, replied)
			}
			ps.refused = true
			ps.Reach = reachShift(ps.Reach, false)
			ps.LastError = err.Error()
			logger.Warn("ntp: response validation failed", "server", addr, "err", err)
			continue
		}

		pace.answered(addr, replied, w.poll.interval)
		ps.refused = false
		ps.Reach = reachShift(ps.Reach, true)
		ps.Offset = resp.ClockOffset
		ps.reading = replied
		ps.RTT = resp.RTT
		ps.Stratum = resp.Stratum
		ps.RootDelay = resp.RootDelay
		ps.RootDispersion = resp.RootDispersion
		ps.LastSuccess = now
		ps.LastError = ""
		answered = append(answered, *ps)
	}

	// A stop that arrived during the last query ends the round here. Setting the
	// clock would also save the time, which can take another stateCallTimeout, and
	// the reload that waits for this worker has no room for both (ApplyBudget in
	// runNTPPlugin).
	if w.isStopped() {
		return false
	}

	// Each offset is right for the clock as it was when that reply arrived, and
	// the queries that followed can have taken seconds. When somebody stepped the
	// clock in between, the old offset would move it to a wrong time. So all the
	// offsets are brought to one reading before Ze compares them, and before it
	// decides between a slew, a step and a refusal.
	reading := w.clock.Now()
	for i := range answered {
		ps := w.peers[answered[i].Address] // the status shows this offset too
		ps.readAt(reading)
		answered[i] = *ps
	}

	// Select among the servers that answered in this round, and no other. A
	// sample kept from an earlier round was measured before the clock was
	// adjusted, so applying it again moves a correct clock to a wrong time:
	// a server that stopped answering after a +500 s step would step the clock
	// by another +500 s in each round until its reach register emptied. With no
	// usable answer the clock is left alone.
	best := selectBestServer(answered)
	if best == nil {
		w.publishUnanswered()
		if !asked {
			// It is too soon to ask any of them: waitForRound waits until it is not.
			logger.Debug("ntp: every server was asked a moment ago or asked for fewer queries")
			return false
		}
		if silent {
			w.poll.silent()
		} else {
			w.poll.refused()
		}
		logger.Warn("ntp: no reachable servers")
		return false
	}

	// Until the clock is corrected below, this round is one that did not help.
	w.poll.refused()
	action := decideClockAction(best.Offset, w.cfg.SlewThresholdMs, w.cfg.MaxStepSec)
	if action == actionReject {
		logger.Warn("ntp: offset exceeds max-step",
			"server", best.Address, "offset", best.Offset, "max-step", w.cfg.MaxStepSec)
		w.publishState(false, best.Address, 0, best.Stratum)
		return false
	}

	clockTime := reading.Add(best.Offset)
	if action == actionSlew {
		if err := slewClockFn(best.Offset); err != nil {
			logger.Warn("ntp: slew failed, falling back to step", "server", best.Address, "err", err)
			if err := setClockFn(clockTime); err != nil {
				logger.Warn("ntp: set clock failed", "server", best.Address, "err", err)
				w.publishState(false, best.Address, 0, best.Stratum)
				return false
			}
			logger.Info("ntp: clock stepped (slew fallback)", "server", best.Address, "offset", best.Offset)
		} else {
			logger.Info("ntp: clock slewed", "server", best.Address, "offset", best.Offset)
		}
	} else {
		if err := setClockFn(clockTime); err != nil {
			logger.Warn("ntp: set clock failed", "server", best.Address, "err", err)
			w.publishState(false, best.Address, 0, best.Stratum)
			return false
		}
		logger.Info("ntp: clock stepped", "server", best.Address, "offset", best.Offset)
	}

	w.poll.synced()
	w.session.synchronized.Store(true)
	w.session.trust(clockTime, reading)
	w.publishState(true, best.Address, best.Offset, best.Stratum)

	// Emit clock-synced event once after first successful NTP sync.
	if w.synced.CompareAndSwap(false, true) && w.eventBus != nil {
		if _, err := w.eventBus.Emit(ntpevents.Namespace, ntpevents.EventClockSynced, ""); err != nil {
			msg := report.FitMessage("NTP synchronized the system clock, but could not emit the clock-synced event on the event bus; downstream plugins waiting for initial clock synchronization may not learn that the clock is ready. Cause: " + err.Error())
			failed := func(rErr error) {
				logger.Warn("NTP could not deliver the clock-synced emit failure report to the daemon; check daemon health",
					"code", codeDoctorNTPClockSyncedEmitFailed, "error", rErr, "fix", fixShowDoctor)
			}
			qErr := w.issues.RaiseError(codeDoctorNTPClockSyncedEmitFailed, subjectClockSynced, msg, fixShowDoctor, failed)
			logger.Warn("NTP synchronized the system clock, but could not emit the clock-synced event; downstream plugins waiting for clock readiness may not be notified",
				"code", codeDoctorNTPClockSyncedEmitFailed, "error", err, "fix", fixShowDoctor, issuequeue.Outcome(qErr))
		}
	}

	// Write RTC if available.
	if err := setRTCFn(clockTime); err != nil {
		if !isUnsupportedRTCError(err) {
			w.observeRTCFailure(logger, err)
		}
	} else {
		w.clearRTCFailure(logger)
	}

	// Persist time to the daemon's managed store via the SDK state RPC.
	if err := saveTime(context.Background(), w.state, clockTime); err != nil {
		w.observePersistFailure(logger, err)
	} else {
		w.clearPersistFailure(logger)
	}

	return true
}

// isUnsupportedRTCError reports whether err came from the non-Linux setRTC stub
// in clock_other.go, which is an expected platform absence rather than a device
// write failure.
func isUnsupportedRTCError(err error) bool {
	return strings.HasPrefix(err.Error(), "ntp: rtc not supported on ")
}

func (w *syncWorker) raiseRetryWindow() time.Duration {
	return max(time.Duration(w.cfg.IntervalSec)*time.Second, minRaiseRetryWindow)
}

func (w *syncWorker) observeRTCFailure(logger *slog.Logger, cause error) {
	now := w.clock.Now()
	w.rtcWarn.failures++
	msg := report.FitMessage("NTP synchronized the system clock, but writing the synced time to /dev/rtc0 failed; hardware clock drift will persist across reboots until the RTC device is writable. Cause: " + cause.Error())
	if w.rtcWarn.failures == 1 {
		w.rtcWarn.raises = &issuequeue.RunRaises{}
		qErr := w.raiseRTCWarning(logger, w.rtcWarn.raises, now, msg)
		logger.Warn("NTP could not update the hardware RTC; hardware clock drift will persist across reboots until /dev/rtc0 is writable",
			"code", codeDoctorNTPRTCWriteFailed, "error", cause, "fix", fixShowDoctor, issuequeue.Outcome(qErr))
		return
	}
	if !w.rtcWarn.raises.RetryDue(now, w.raiseRetryWindow()) {
		return
	}
	if qErr := w.raiseRTCWarning(logger, w.rtcWarn.raises, now, msg); qErr != nil {
		logger.Warn("NTP could not re-queue the RTC write warning for the daemon; check daemon health",
			"code", codeDoctorNTPRTCWriteFailed, "fix", fixShowDoctor, issuequeue.Outcome(qErr))
	}
}

func (w *syncWorker) raiseRTCWarning(logger *slog.Logger, raises *issuequeue.RunRaises, now time.Time, message string) error {
	refused := raises.Offer(now)
	failed := func(rErr error) {
		refused(rErr)
		logger.Warn("NTP could not deliver the RTC write warning to the daemon; check daemon health",
			"code", codeDoctorNTPRTCWriteFailed, "error", rErr, "fix", fixShowDoctor)
	}
	qErr := w.issues.RaiseWarning(codeDoctorNTPRTCWriteFailed, subjectRTCDevice, message, fixShowDoctor, failed)
	if qErr != nil {
		refused(qErr)
	}
	return qErr
}

func (w *syncWorker) clearRTCFailure(logger *slog.Logger) {
	if w.rtcWarn.failures == 0 {
		return
	}
	w.rtcWarn.failures = 0
	w.rtcWarn.raises = nil
	failed := func(rErr error) {
		logger.Warn("NTP could not clear the RTC write warning on the daemon; check daemon health",
			"code", codeDoctorNTPRTCWriteFailed, "error", rErr, "fix", fixShowDoctor)
	}
	if cErr := w.issues.ClearWarning(codeDoctorNTPRTCWriteFailed, subjectRTCDevice, failed); cErr != nil {
		logger.Warn("NTP could not queue the RTC write warning clear; stale warning may persist",
			"code", codeDoctorNTPRTCWriteFailed, "fix", fixShowDoctor, issuequeue.Outcome(cErr))
	}
}

func (w *syncWorker) observePersistFailure(logger *slog.Logger, cause error) {
	now := w.clock.Now()
	w.persistWarn.failures++
	msg := report.FitMessage("NTP synchronized the system clock, but writing the last-known timestamp to the daemon state store failed; devices without a battery-backed RTC will boot with a stale timestamp. Cause: " + cause.Error())
	if w.persistWarn.failures == 1 {
		w.persistWarn.raises = &issuequeue.RunRaises{}
		qErr := w.raisePersistWarning(logger, w.persistWarn.raises, now, msg)
		logger.Warn("NTP could not persist the last-known clock time; devices without a battery-backed RTC will boot with a stale timestamp",
			"code", codeDoctorNTPTimePersistFailed, "error", cause, "fix", fixShowDoctor, issuequeue.Outcome(qErr))
		return
	}
	if !w.persistWarn.raises.RetryDue(now, w.raiseRetryWindow()) {
		return
	}
	if qErr := w.raisePersistWarning(logger, w.persistWarn.raises, now, msg); qErr != nil {
		logger.Warn("NTP could not re-queue the time-persistence warning for the daemon; check daemon health",
			"code", codeDoctorNTPTimePersistFailed, "fix", fixShowDoctor, issuequeue.Outcome(qErr))
	}
}

func (w *syncWorker) raisePersistWarning(logger *slog.Logger, raises *issuequeue.RunRaises, now time.Time, message string) error {
	refused := raises.Offer(now)
	failed := func(rErr error) {
		refused(rErr)
		logger.Warn("NTP could not deliver the time-persistence warning to the daemon; check daemon health",
			"code", codeDoctorNTPTimePersistFailed, "error", rErr, "fix", fixShowDoctor)
	}
	qErr := w.issues.RaiseWarning(codeDoctorNTPTimePersistFailed, subjectLastTime, message, fixShowDoctor, failed)
	if qErr != nil {
		refused(qErr)
	}
	return qErr
}

func (w *syncWorker) clearPersistFailure(logger *slog.Logger) {
	if w.persistWarn.failures == 0 {
		return
	}
	w.persistWarn.failures = 0
	w.persistWarn.raises = nil
	failed := func(rErr error) {
		logger.Warn("NTP could not clear the time-persistence warning on the daemon; check daemon health",
			"code", codeDoctorNTPTimePersistFailed, "error", rErr, "fix", fixShowDoctor)
	}
	if cErr := w.issues.ClearWarning(codeDoctorNTPTimePersistFailed, subjectLastTime, failed); cErr != nil {
		logger.Warn("NTP could not queue the time-persistence warning clear; stale warning may persist",
			"code", codeDoctorNTPTimePersistFailed, "fix", fixShowDoctor, issuequeue.Outcome(cErr))
	}
}

// getOrCreatePeer returns the serverState for addr, creating it if needed.
func (w *syncWorker) getOrCreatePeer(addr string) *serverState {
	if ps, ok := w.peers[addr]; ok {
		return ps
	}
	ps := &serverState{Address: addr}
	w.peers[addr] = ps
	return ps
}

// dropDepartedPeers forgets the sample and the status of every server that
// servers does not name, so the status shows only the servers Ze asks. Only the
// pace of such a server is kept, for as long as it must be left alone.
func (w *syncWorker) dropDepartedPeers(servers []string) {
	for addr := range w.peers {
		if !slices.Contains(servers, addr) {
			delete(w.peers, addr)
		}
	}
}

// peerSlice returns a snapshot of all peer states as a slice.
func (w *syncWorker) peerSlice() []serverState {
	out := make([]serverState, 0, len(w.peers))
	for _, ps := range w.peers {
		out = append(out, *ps)
	}
	return out
}

// publishState records the result of a round for the show handlers: synced when
// the round corrected the clock from source.
func (w *syncWorker) publishState(synced bool, source string, offset time.Duration, stratum uint8) {
	w.source = ""
	if synced {
		w.source = source
		w.session.lastSync = w.clock.Now()
	}
	w.storeSnapshot(synced, source, offset, stratum)
}

// publishUnanswered records a round in which no server gave a usable reply. One
// lost packet does not make the clock wrong, and neither does a server Ze did not
// ask, so the status stays synchronized while the server the clock was set from
// is still reachable. A burst of silent rounds empties its register.
//
// RFC 5905 Section 9.2: "If the register contains any nonzero bits, the server
// is considered reachable; otherwise, it is unreachable."
//
// A server that replied and gave no usable time is not silent, so the status
// does not rest on it.
func (w *syncWorker) publishUnanswered() {
	ps, ok := w.peers[w.source]
	if !ok {
		w.publishState(false, "", 0, 0)
		return
	}
	if ps.refused {
		w.publishState(false, "", 0, 0)
		return
	}
	if ps.Reach == 0 {
		w.publishState(false, "", 0, 0)
		return
	}
	w.storeSnapshot(true, ps.Address, ps.Offset, ps.Stratum)
}

// storeSnapshot stores a syncState snapshot for the show handlers.
func (w *syncWorker) storeSnapshot(synced bool, source string, offset time.Duration, stratum uint8) {
	st := &syncState{
		Enabled:      w.cfg.Enabled,
		Synced:       synced,
		Source:       source,
		Offset:       offset,
		Stratum:      stratum,
		PollInterval: w.cfg.IntervalSec,
		Servers:      w.peerSlice(),
	}
	// The last synchronization stays visible when a later round fails, so the
	// operator sees how long the clock has run on its own.
	st.LastSync = w.session.lastSync
	storeState(st)
}

func clockOffsetAllowed(offset, maxStep time.Duration) bool {
	if maxStep <= 0 {
		return true
	}
	if offset < 0 {
		offset = -offset
	}
	return offset <= maxStep
}

// clockAction represents the clock adjustment decision.
type clockAction int

const (
	actionReject clockAction = iota
	actionSlew
	actionStep
)

// decideClockAction returns the appropriate action for the given offset.
func decideClockAction(offset time.Duration, slewThresholdMs, maxStepSec int) clockAction {
	absOff := offset
	if absOff < 0 {
		absOff = -absOff
	}
	maxStep := time.Duration(maxStepSec) * time.Second
	if maxStep > 0 && absOff > maxStep {
		return actionReject
	}
	if slewThresholdMs > 0 && absOff <= time.Duration(slewThresholdMs)*time.Millisecond {
		return actionSlew
	}
	return actionStep
}

// isStopped checks whether the stop channel has been closed.
// Non-blocking check used in loop conditions, not a silent ignore.
func (w *syncWorker) isStopped() bool {
	select {
	case <-w.stop:
		return true
	default: // non-blocking check, not a silent ignore
		return false
	}
}

func (w *syncWorker) sleepOrStop(d time.Duration) bool {
	timer := w.clock.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C():
		return true
	case <-w.stop:
		return false
	}
}

// parseNTPConfig extracts NTP configuration from the environment config section.
func parseNTPConfig(data string) (ntpConfig, error) {
	cfg := defaultConfig()

	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return cfg, fmt.Errorf("ntp config: unmarshal: %w", err)
	}

	envMap, ok := root["environment"].(map[string]any)
	if !ok {
		return cfg, nil
	}
	ntpMap, ok := envMap["ntp"].(map[string]any)
	// refuse-by-default: guards runNTPPlugin -- a configuration with no ntp block is a disabled client
	if !ok {
		return cfg, nil
	}

	if v, ok := ntpMap[fieldEnabled].(string); ok {
		cfg.Enabled = v == "true"
	}
	if v, ok := ntpMap["interval"].(string); ok {
		var sec int
		if _, err := fmt.Sscanf(v, "%d", &sec); err == nil && sec >= 60 && sec <= 86400 {
			cfg.IntervalSec = sec
		}
	}
	if v, ok := ntpMap["max-step"].(string); ok {
		var sec int
		if _, err := fmt.Sscanf(v, "%d", &sec); err != nil {
			return cfg, fmt.Errorf("ntp config: max-step: %w", err)
		}
		if sec < 0 || sec > 86400 {
			return cfg, fmt.Errorf("ntp config: max-step %d out of range 0..86400", sec)
		}
		cfg.MaxStepSec = sec
	}
	if v, ok := ntpMap["slew-threshold"].(string); ok {
		ms, err := strconv.Atoi(v)
		if err != nil {
			return cfg, fmt.Errorf("ntp config: slew-threshold: %w", err)
		}
		if ms < 0 {
			return cfg, fmt.Errorf("ntp config: slew-threshold %d out of range 0..%d", ms, slewThresholdMsMax)
		}
		if ms > slewThresholdMsMax {
			return cfg, fmt.Errorf("ntp config: slew-threshold %d out of range 0..%d", ms, slewThresholdMsMax)
		}
		cfg.SlewThresholdMs = ms
	}

	if serverMap, ok := ntpMap["server"].(map[string]any); ok {
		cfg.ServerSources = make(map[string]network.SourceAddress, len(serverMap))
		cfg.ServerInstances = make(map[string]string, len(serverMap))
		cfg.ServerErrs = make(map[string]error)
		cfg.ServerNames = make(map[string]string, len(serverMap))
		for _, name := range slices.Sorted(maps.Keys(serverMap)) {
			sm, _ := serverMap[name].(map[string]any)
			if sm == nil {
				continue
			}
			addr, ok := sm["address"].(string)
			if !ok {
				continue
			}
			if addr == "" {
				continue
			}
			if err := validateServerAddress(addr); err != nil {
				return cfg, fmt.Errorf("ntp config: server %q: %w", name, err)
			}
			rawNI, _ := sm["network-instance"].(string)
			inst := normalizeNetworkInstance(rawNI)
			rawSrc, _ := sm["source-address"].(string)
			src, srcErr := parseNTPServerSource(name, addr, rawSrc)
			// Two entries can name one address. Keep a usable source when present,
			// and keep unusable entries in Servers so DHCP-offered servers stay held off (AC-24).
			if slices.Contains(cfg.Servers, addr) {
				if _, hasValid := cfg.ServerSources[addr]; !hasValid && srcErr == nil {
					cfg.ServerSources[addr] = src
					cfg.ServerInstances[addr] = inst
					delete(cfg.ServerErrs, addr)
					cfg.ServerNames[addr] = name
				}
				continue
			}
			cfg.Servers = append(cfg.Servers, addr)
			cfg.ServerNames[addr] = name
			cfg.ServerInstances[addr] = inst
			if srcErr != nil {
				cfg.ServerErrs[addr] = srcErr
			} else {
				cfg.ServerSources[addr] = src
			}
		}
	}

	return cfg, nil
}

// validateServerAddress rejects obviously invalid server addresses.
// Accepts hostnames and IPs; rejects empty, overly long, and control chars.
const maxServerAddrLen = 253 // max DNS hostname length

func validateServerAddress(addr string) error {
	if addr == "" {
		return errEmptyServerAddress
	}
	if len(addr) > maxServerAddrLen {
		return fmt.Errorf("server address too long (%d > %d)", len(addr), maxServerAddrLen)
	}
	for _, c := range addr {
		if c < 0x20 || c == 0x7f {
			return errServerAddressContainsControlCharacter
		}
	}
	return nil
}
