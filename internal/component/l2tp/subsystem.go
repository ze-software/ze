// Design: docs/research/l2tpv2-ze-integration.md -- subsystem lifecycle
// Detail: config.go -- ExtractParameters / Parameters struct consumed by NewSubsystem
// Related: register.go -- blank import wiring for schema/ package
// Related: listener.go -- UDP transport owned by the subsystem
// Related: reactor.go -- dispatch goroutine owned by the subsystem

package l2tp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/callsink"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/ze"
)

var errL2tpSubsystemAlreadyStarted = errors.New("l2tp: subsystem already started")

// Compile-time interface check: Subsystem must satisfy ze.Subsystem.
var _ ze.Subsystem = (*Subsystem)(nil)

// SubsystemName is the canonical identifier for the L2TP subsystem.
const SubsystemName = "l2tp"

// probeKernelModulesFn is the kernel module probe invoked at Start().
// Production uses probeKernelModules (Linux modprobe; no-op on other OS).
// Tests override this via export_test.go to run without root privileges.
var probeKernelModulesFn = probeKernelModules

// newSubsystemKernelWorkerFn constructs the per-listener kernel worker.
// Production uses newSubsystemKernelWorker (Linux genl; returns nil on other OS).
// Indirected as a var so a test can assert WHETHER construction was attempted,
// which is the only host-independent way to pin the
// ze.l2tp.disable-kernel-dataplane knob: the real constructor legitimately
// returns nil on non-Linux and on a genl resolve failure, so a nil result proves
// nothing on its own.
var newSubsystemKernelWorkerFn = newSubsystemKernelWorker

// errKernelDataPlaneDisabled is the data-plane state the
// ze.l2tp.disable-kernel-dataplane knob leaves.
var errKernelDataPlaneDisabled = errors.New("disabled by ze.l2tp.disable-kernel-dataplane")

// Subsystem is the ze.Subsystem implementation for L2TPv2.
//
// Phase 3 scope: UDP listener + reactor skeleton are wired. Tunnel state
// machines, timer goroutine, and full FSM transitions land in later
// phases. Start with Parameters whose Enabled=false is a no-op.
//
// Caller MUST call Stop when done if Start returned nil.
type Subsystem struct {
	params Parameters
	logger *slog.Logger

	mu        sync.Mutex
	started   bool
	startGen  uint64
	listeners []*UDPListener
	reactors  []*l2tpReactor
	// Old generations remain owning roots until every original physical
	// cleanup receipt is confirmed. Start refuses replacement while pending.
	retiredReactors []*l2tpReactor
	timers          []*tunnelTimer
	kernelWorkers   []*kernelWorker
	// dataPlaneFault is why a listener runs with no kernel worker, unset when
	// every listener has one. Written in Start, cleared with kernelWorkers,
	// read by kernelDataPlane for the l2tp health row. Atomic rather than
	// under mu so the health check never waits on a Stop draining sessions.
	dataPlaneFault atomic.Pointer[error]
	pppDrivers     []*ppp.Driver
	// This independent OS owner MUST outlive every kernel PPP session and
	// stats poller. It never aliases the configured active interface owner.
	kernelBackend     iface.Backend
	openKernelBackend func(string) (iface.Backend, error)
	drainDones        []<-chan struct{} // auth + pool drain goroutine completion
	// routeSubscriber owns the L2TP route and replay subscriptions.
	routeSubscriber *SubscriberRouteSubscription
	// observer tracks per-session events and per-login CQM samples.
	// Created at Start when CQMEnabled; nil otherwise.
	observer *Observer
	// statsPoller periodically reads pppN interface counters for Prometheus.
	// Created at Start when the metrics registry already exists, or started
	// asynchronously through registry.InjectPluginMetrics when the registry
	// arrives later; nil until then.
	statsPoller *l2tpStatsPoller
	// lateMetrics is the pending InjectPluginMetrics handle for the active
	// start generation when Start saw no metrics registry yet. Detached on
	// Stop/unwind and cleared once the callback runs.
	lateMetrics *lateMetricsHandle
	// subBridge translates L2TP session events into subscriber namespace
	// events and maintains the subscriber registry.
	subBridge *subscriberBridge
}

// kernelDataPlane answers why sessions are not programmed into the kernel, or
// nil when every listener has a kernel worker. Safe for concurrent use.
func (s *Subsystem) kernelDataPlane() error {
	if fault := s.dataPlaneFault.Load(); fault != nil {
		return *fault
	}
	return nil
}

// recordDataPlaneFault keeps the first reason a listener came up with no
// kernel worker.
func (s *Subsystem) recordDataPlaneFault(fault error) {
	s.dataPlaneFault.CompareAndSwap(nil, &fault)
}

// NewSubsystem constructs an L2TP subsystem from parsed Parameters. The returned
// value is inert until Start is called. Caller MUST pass nonnil Parameters;
// the constructor copies the configuration snapshot before returning.
func NewSubsystem(p *Parameters) *Subsystem {
	return &Subsystem{
		params:            *p,
		logger:            slogutil.Logger(SubsystemName),
		openKernelBackend: iface.OpenBackend,
	}
}

// Name implements ze.Subsystem.
func (s *Subsystem) Name() string { return SubsystemName }

// cqmEchoInterval returns the PPP echo interval override for CQM sampling.
// Returns 0 (no override) when CQM is disabled.
func (s *Subsystem) cqmEchoInterval() time.Duration {
	if !s.params.CQMEnabled {
		return 0
	}
	d := 1 * time.Second
	if raw := env.Get("ze.l2tp.cqm.echo-interval"); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
			d = parsed
		} else {
			s.logger.Warn("l2tp: invalid ze.l2tp.cqm.echo-interval; falling back to 1s",
				"value", raw)
		}
	}
	return d
}

// tunnelDefaults is the per-tunnel configuration every reactor starts with,
// built from the parsed Parameters. HostName is left empty: the reactor
// applies the "ze" default until a YANG leaf for the operator's hostname
// exists.
func (s *Subsystem) tunnelDefaults() TunnelDefaults {
	return TunnelDefaults{
		FramingCapabilities: 0x00000003, // sync + async per RFC 2661 S4.4.3
		BearerCapabilities:  0,
		RecvWindow:          16,
		// RFC 2661 Section 5.8
		MaxRetransmit: int(s.params.MaxRetransmit),
		SharedSecret:  s.params.SharedSecret,
	}
}

// Start implements ze.Subsystem. It is a no-op when Enabled=false or when
// no listener addresses are configured. Phase 3 logs the intent; phase 2
// of the tunnel work wires the actual UDP listener.
//
// MUST be called before Stop/Reload.
func (s *Subsystem) Start(ctx context.Context, bus ze.EventBus, _ ze.ConfigProvider) error {
	s.mu.Lock()
	var observerStartErr error
	var lateHandle *lateMetricsHandle
	defer func() {
		s.mu.Unlock()
		if observerStartErr != nil {
			reportObserverStartFailure(s.logger, observerStartErr)
		}
		if lateHandle != nil {
			registerLateL2TPMetrics(lateHandle)
		}
	}()

	if s.started {
		return errL2tpSubsystemAlreadyStarted
	}
	if err := s.cleanupRetiredReactorsLocked(ctx); err != nil {
		return err
	}

	if !s.params.Enabled {
		s.logger.Info("L2TP subsystem disabled in config, skipping start")
		s.started = true
		return nil
	}
	mru := s.params.MRU
	if mru == 0 {
		mru = DefaultMRU
	}
	// RFC 791 Section 3.2 and RFC 5072 Section 2: validate protocol floors before startup.
	if err := validateMRUNCP(mru, s.params.EnableIPv6CP); err != nil {
		return err
	}
	if len(s.params.ListenAddrs) == 0 {
		s.logger.Warn("L2TP subsystem enabled but no listener configured, skipping start")
		s.started = true
		return nil
	}

	generation, err := l2tpevents.NewObservationGeneration()
	if err != nil {
		observerStartErr = opererr.Wrap(err, "L2TP could not start",
			"A distinct session observation scope could not be allocated", privilege.RestartRemedy())
		return observerStartErr
	}
	metricsRegistry := registry.GetMetricsRegistry()
	metricBinding := bindL2TPMetrics(metricsRegistry)

	if s.params.ReauthInterval > 0 {
		s.logger.Info("l2tp: periodic PPP re-auth enabled", "interval", s.params.ReauthInterval)
	}

	registerL2TPSources()
	// Subscribe before any listener or PPP worker can publish an assignment.
	// The route reader remains active until both transport and bridge drain.
	if bus != nil {
		s.routeSubscriber = StartSubscriberRouteObserver(s.logger, bus, subscriber.AccessL2TP, l2tpevents.ProtocolID, l2tpevents.RouteChange)
		s.subBridge = newSubscriberBridge(subscriber.DefaultRegistry, bus, s.logger)
	}

	// spec-l2tp-9: create the CQM observer when enabled.
	if s.params.CQMEnabled {
		bucketCount := max(s.params.SampleRetentionSeconds/100, 1)
		maxSess := int(s.params.MaxSessions)
		if maxSess == 0 {
			maxSess = 1000
		}
		observer, observerErr := newObserver(observerConfig{
			Generation:    generation,
			Metrics:       metricBinding,
			MaxSessions:   maxSess,
			EventRingSize: s.params.EventRingSizePerSession,
			MaxLogins:     s.params.MaxLogins,
			BucketCount:   bucketCount,
			EchoInterval:  s.cqmEchoInterval(),
		})
		if observerErr != nil {
			observerStartErr = observerErr
			s.unwindLocked()
			return observerErr
		}
		s.observer = observer
		s.wireObserverSubscriptions(bus)
		s.logger.Info("l2tp: CQM observer started",
			"max-logins", s.params.MaxLogins,
			"event-ring-size", s.params.EventRingSizePerSession,
			"bucket-count", bucketCount)
	}

	// Phase 5: probe kernel modules before binding listeners.
	// AC-1/AC-2: on Linux, modprobe l2tp_ppp or pppol2tp must succeed.
	// On non-Linux, probeKernelModules() is a no-op (returns nil).
	// RFC 2661 Section 24.23: fail startup if module probe fails.
	//
	// spec-l2tp-7 Phase 8: ze.l2tp.skip-kernel-probe bypasses the probe
	// so `.ci` tests that only exercise the CLI surface (no data plane)
	// can boot ze without CAP_NET_ADMIN.
	if env.GetBool("ze.l2tp.skip-kernel-probe", false) {
		s.logger.Warn("l2tp: skipping kernel module probe (ze.l2tp.skip-kernel-probe=true)")
	} else if err := probeKernelModulesFn(); err != nil {
		s.unwindLocked()
		return fmt.Errorf("l2tp: %w", err)
	}

	// Read once, outside the per-listener loop below: the value cannot change
	// mid-Start, and re-reading it per listener would let a concurrent Setenv in
	// a test produce a subsystem whose listeners disagree about whether the data
	// plane exists.
	disableDataplane := env.GetBool("ze.l2tp.disable-kernel-dataplane", false)

	// Bind every configured listen endpoint and launch a reactor + timer
	// + kernel worker for each. On any bind failure, unwind the partial
	// state so a retry is safe.
	for index, addr := range s.params.ListenAddrs {
		ln := newUDPListener(addr, s.logger)
		if err := ln.Start(ctx); err != nil {
			s.unwindLocked()
			return fmt.Errorf("l2tp: bind %s: %w", addr, err)
		}
		reactor := newL2TPReactor(ln, s.logger, reactorParams{
			LCP:              s.params.LCP,
			ServerName:       listenName(&s.params, index),
			ConfiguredListen: addr,
			MaxTunnels:       s.params.MaxTunnels,
			MaxSessions:      s.params.MaxSessions,
			AuthMethod:       s.params.AuthMethod,
			MRU:              s.params.MRU,
			AuthAllow:        s.params.AuthAllow,
			AuthRequired:     !s.params.AllowNoAuth,
			ProxyLCP:         s.params.ProxyLCP,
			AuthTimeout:      s.params.AuthTimeout,
			ReauthInterval:   s.params.ReauthInterval,
			Generation:       generation,
			HelloInterval:    s.params.HelloInterval,
			HelloRetries:     s.params.HelloRetries,
			EnableIPCP:       s.params.EnableIPCP,
			EnableIPv6CP:     s.params.EnableIPv6CP,
			NCPTimeout:       s.params.NCPTimeout,
			CQMEchoInterval:  s.cqmEchoInterval(),
			Defaults:         s.tunnelDefaults(),
		})
		reactor.observer = s.observer
		// spec-l2tp-8a: install EventBus so reactor can emit
		// (l2tp, session-down) for pool release.
		reactor.SetEventBus(bus)

		// Phase 5: wire the kernel worker BEFORE starting the reactor so
		// SetKernelWorker's writes happen-before the reactor goroutine
		// first reads kernelErrCh. Worker may be nil on non-Linux or when
		// genl resolve fails -- the reactor handles that gracefully.
		//
		// errCh and successCh each have a single sender (the worker) and a
		// single reader (the reactor's run loop). They are never closed: GC
		// reclaims them when both goroutines exit during Stop. Closing
		// would race with the worker's report selects.
		errCh := make(chan kernelSetupFailed, 16)
		successCh := make(chan kernelSetupSucceeded, 16)
		// ze.l2tp.disable-kernel-dataplane leaves the worker nil, which the
		// reactor already treats as "no kernel setup to do" -- the same state it
		// is in on non-Linux (kernel_other.go newSubsystemKernelWorker returns
		// nil). Sessions still establish on the control plane, so the CLI surface
		// (show / teardown) is exercisable without CAP_NET_ADMIN.
		//
		// DISTINCT from ze.l2tp.skip-kernel-probe, which bypasses only the
		// modprobe above and leaves the data plane fully wired. That distinction
		// is load-bearing, not tidiness: test/l2tp/session-stopccn-cascade.ci
		// sets skip-kernel-probe AND needs the data plane (it carries
		// option=needs-linux:caps=net-admin and documents the reason inline), so
		// widening that knob to cover this would break it with a symptom -- no
		// session -- a long way from the cause.
		var worker *kernelWorker
		if disableDataplane {
			s.logger.Warn("l2tp: kernel data plane disabled (ze.l2tp.disable-kernel-dataplane=true); sessions will not be programmed into the kernel")
			s.recordDataPlaneFault(errKernelDataPlaneDisabled)
		} else {
			var workerErr error
			worker, workerErr = newSubsystemKernelWorkerFn(errCh, successCh, s.logger, s.prepareKernelWorkerBackend)
			if workerErr != nil {
				if _, isPreparation := errors.AsType[*kernelBackendPreparationFailure](workerErr); isPreparation {
					closeErr := ln.Stop()
					s.unwindLocked()
					return errors.Join(workerErr, closeErr)
				}
				s.logger.Warn("l2tp: kernel data plane unavailable; sessions will not be programmed into the kernel",
					"listen", addr.String(), "error", workerErr.Error())
				s.recordDataPlaneFault(fmt.Errorf("listener %s: %w", addr, workerErr))
			}
		}
		reactor.setKernelWorker(worker, errCh, successCh)

		// Native worker construction already captures the independent OS
		// backend before publication. The shared call also preserves the
		// lifecycle seam for inert test workers; it never switches a global
		// backend. Unit-specific capability is checked per local admission,
		// so a transport-only LAC bridge needs no unused UnitCreator.
		var pppDriver *ppp.Driver
		if worker != nil {
			if err := s.prepareKernelBackend(); err != nil {
				closeErr := ln.Stop()
				s.unwindLocked()
				return errors.Join(err, closeErr)
			}
			reactor.kernelBackend = s.kernelBackend
			pppDriver = ppp.NewProductionDriver(s.logger.With("component", "ppp"))
			reactor.setPPPDriver(pppDriver)
		}

		// Start ordering: PPP driver before the kernel worker so any
		// success event the worker emits has a consumer ready, and both
		// before the reactor so its select arms have live channels.
		if pppDriver != nil {
			if err := pppDriver.Start(); err != nil {
				startErr := fmt.Errorf("l2tp: start PPP driver for %s: %w", addr, err)
				if stopErr := ln.Stop(); stopErr != nil {
					startErr = errors.Join(startErr, fmt.Errorf("l2tp: close listener %s: %w", addr, stopErr))
				}
				s.unwindLocked()
				return startErr
			}
			// spec-l2tp-8a: spawn auth and pool drain goroutines
			// after pppDriver.Start() so the channels are live.
			// Driver.Stop() closes the channels, causing the drains
			// to exit; we wait for them in unwindLocked/Stop.
			// Warn on what is registered NOW, but hand the drains the getters:
			// a plugin that configures after this point still takes the slot,
			// and the drains resolve per request so it is actually consulted.
			if GetAuthHandler() == nil {
				s.logger.Warn("l2tp: no auth handler registered yet; a session arriving before one registers is refused")
			}
			if GetPoolHandler() == nil {
				s.logger.Error("l2tp: no pool handler registered yet; an IP request arriving before one registers is rejected")
			}
			s.drainDones = append(s.drainDones,
				startAuthDrain(s.logger, pppDriver, GetAuthHandler, bus),
				startPoolDrain(s.logger, pppDriver, GetPoolHandler, bus),
			)
		}
		if worker != nil {
			worker.Start()
		}

		if err := reactor.Start(); err != nil {
			if worker != nil {
				worker.Stop()
			}
			if pppDriver != nil {
				pppDriver.Stop()
			}
			reactorErr := fmt.Errorf("l2tp: start reactor for %s: %w", addr, err)
			if stopErr := ln.Stop(); stopErr != nil {
				reactorErr = errors.Join(reactorErr, fmt.Errorf("l2tp: close listener %s: %w", addr, stopErr))
			}
			s.unwindLocked()
			return reactorErr
		}
		timer := newTunnelTimer(reactor.tickCh, reactor.updateCh)
		if err := timer.Start(); err != nil {
			reactor.Stop()
			if worker != nil {
				worker.Stop()
			}
			if pppDriver != nil {
				pppDriver.Stop()
			}
			timerErr := fmt.Errorf("l2tp: start timer for %s: %w", addr, err)
			if stopErr := ln.Stop(); stopErr != nil {
				timerErr = errors.Join(timerErr, fmt.Errorf("l2tp: close listener %s: %w", addr, stopErr))
			}
			s.unwindLocked()
			return timerErr
		}
		s.listeners = append(s.listeners, ln)
		s.reactors = append(s.reactors, reactor)
		s.timers = append(s.timers, timer)
		s.kernelWorkers = append(s.kernelWorkers, worker)
		s.pppDrivers = append(s.pppDrivers, pppDriver)
		s.logger.Info("L2TP listener bound", "address", ln.Addr().String())
	}
	// spec-l2tp-10: bind Prometheus metrics and start the stats poller when the
	// registry already exists; otherwise defer binding through
	// registry.InjectPluginMetrics after releasing s.mu so an L2TP-only daemon
	// without BGP still publishes ze_l2tp_* gauges and CQM series once
	// standalone telemetry creates the registry.
	s.startGen++
	if metricsRegistry != nil {
		subscriber.BindMetrics(metricsRegistry)
		s.startStatsPollerLocked()
	} else {
		lateHandle = &lateMetricsHandle{sub: s, gen: s.startGen}
		s.lateMetrics = lateHandle
	}

	s.started = true
	// Publish the Service so CLI handlers (internal/component/l2tp/cmd/)
	// can reach the subsystem without importing it directly. Cleared in
	// Stop below so late callers observe nil rather than racing teardown.
	PublishService(s)
	// RADIUS accounting reads an L2TP session's counters through this
	// source; Stop unregisters it with the Service publication.
	subscriber.RegisterCounterSource(subscriber.AccessL2TP, s.captureCounters)
	// Register the PPPoE->L2TP relay sink (AC-3). The pppoe server consults
	// it at PADS completion; Relay returns false for services with no relay
	// binding, so registering unconditionally is safe and reload-ready.
	callsink.Register(&relaySink{s: s})
	return nil
}

// startStatsPollerLocked creates and starts the periodic pppN stats poller
// when reactors are running and no poller is active yet. Caller MUST hold s.mu.
func (s *Subsystem) startStatsPollerLocked() {
	if s.statsPoller != nil {
		return
	}
	if len(s.reactors) == 0 {
		return
	}
	pollInterval := parsePollInterval()
	poller := newL2TPStatsPoller(s.reactors, pollInterval)
	if s.kernelBackend != nil {
		poller.readStats = s.kernelBackend.GetStats
	}
	poller.start()
	s.statsPoller = poller
	s.logger.Info("l2tp: metrics bound and stats poller started",
		"poll-interval", pollInterval)
}

// onLateMetricsRegistry binds L2TP metrics, attaches them to any live CQM
// observer, and starts the stats poller when the metrics registry arrives
// after Start. Safe for concurrent use; a no-op if the subsystem has already
// stopped or moved to a later start generation.
func (s *Subsystem) onLateMetricsRegistry(gen uint64, reg metrics.Registry) {
	if reg == nil {
		return
	}
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return
	}
	if s.startGen != gen {
		s.mu.Unlock()
		return
	}
	s.lateMetrics = nil
	binding := bindL2TPMetrics(reg)
	subscriber.BindMetrics(reg)
	var refusals []observerMetricRefusal
	if s.observer != nil {
		refusals = s.observer.attachMetrics(binding)
	}
	s.startStatsPollerLocked()
	s.mu.Unlock()

	for _, refusal := range refusals {
		reportObserverMetricRefusal(refusal.birth, refusal.login, refusal.cause)
	}
}

// stopKernelWorkersLocked releases every kernel worker's resources and reaps its
// goroutine. Caller MUST hold s.mu.
//
// This MUST run before pppDriver.Stop, and that is a correctness requirement,
// not a preference. A PPP session's frame reader sits in a BLOCKING read(2) on
// its /dev/ppp channel descriptor (ppp.NewFDFile keeps the fd out of the Go
// poller on purpose -- frame_linux.go), and pppSession.run waits for that reader
// before returning, which Driver.Stop in turn waits for. Closing the channel
// descriptor does NOT end that read: on Linux close(2) drops one reference to an
// open file description that the blocked read still holds, so ppp_read is never
// woken and no error is delivered. The old comment here ("blocking reads return
// EBADF, per-session goroutines exit") described a shutdown that cannot happen.
//
// What DOES wake the reader is closing the PPPoX socket, which the kernel worker
// owns: pppol2tp_release -> ppp_unregister_channel marks the channel dead and
// wakes every waiter, so the read returns and the session goroutine unwinds.
// That is exactly how a RUNTIME session teardown already works -- the reactor
// never calls Driver.StopSession for L2TP, it enqueues a kernelTeardownEvent and
// the worker's teardownSessionFDsLocked closes the PPPoX socket. Shutdown had
// the two halves inverted, so Driver.Stop waited for a reader that only the
// still-pending kernel teardown could release.
//
// Observed 2026-07-28 on a Linux host with CAP_NET_ADMIN and l2tp_netlink
// loaded: after one session reached the kernel data plane, `ze` logged "L2TP
// subsystem stopping" and never exited (one thread parked in ppp_read, every
// other thread in futex_wait), so test/plugin/show-l2tp-{sessions,history,
// session-detail}.ci timed out instead of asserting.
//
// signalStop comes first for all workers so an in-flight setupSession is broken
// out of its successCh/errCh send select BEFORE teardownAll acquires w.mu;
// otherwise a blocked report holds w.mu and teardownAll deadlocks.
func (s *Subsystem) stopKernelWorkersLocked() {
	for _, kw := range s.kernelWorkers {
		if kw != nil {
			kw.signalStop()
		}
	}
	for _, kw := range s.kernelWorkers {
		if kw != nil {
			kw.teardownAll()
			kw.Stop()
		}
	}
}

// unwindLocked stops any partially-started reactors and listeners. Must be
// called with s.mu held. Errors are joined so the caller can surface them
// all without suppressing any.
//
// Order matters. Stop timers and reactors BEFORE anything else so no new
// ppp.StartSession writes land on pppDriver.SessionsIn() mid-teardown. Then the
// kernel workers, then the PPP drivers (see stopKernelWorkersLocked for why that
// pair is in that order). The listener is closed last because the kernel data
// plane (programmed via the worker's socketFD) holds a kernel-side reference
// until tunnel delete completes.
func (s *Subsystem) unwindLocked() {
	if s.observer != nil {
		s.observer.RetainKnownSessions()
	}
	var errs []error
	// Timers first: they send on reactor channels, so stop them before
	// the reactors close those channels.
	for _, t := range s.timers {
		t.Stop()
	}
	// Reactors next: after this returns, no new packets are dispatched,
	// no new kernelSetupEvents are enqueued, and no new ppp.StartSession
	// writes land on pppDriver.SessionsIn().
	for _, r := range s.reactors {
		r.Stop()
		r.retireSessions()
	}
	// Kernel workers BEFORE the PPP drivers: see stopKernelWorkersLocked.
	s.stopKernelWorkersLocked()
	// PPP drivers: close every active session's chan fd and wait for the
	// per-session goroutines. Driver.Stop closes AuthEventsOut/IPEventsOut,
	// causing drain goroutines to exit.
	for _, d := range s.pppDrivers {
		if d != nil {
			d.Stop()
		}
	}
	// Wait for drain goroutines to finish after channels are closed.
	for _, done := range s.drainDones {
		<-done
	}
	s.drainDones = nil
	// Listeners last: kernel tunnel/session delete commands carry a
	// reference to the UDP socket; close after the worker drains.
	for _, l := range s.listeners {
		if err := l.Stop(); err != nil {
			errs = append(errs, err)
		}
	}
	if s.lateMetrics != nil {
		s.lateMetrics.detach()
		s.lateMetrics = nil
	}
	if s.statsPoller != nil {
		s.statsPoller.stop()
		s.statsPoller = nil
	}
	s.stopSubscriberNotices()
	s.retainStoppedReactorsLocked()
	s.retireObserverLocked()
	if len(s.retiredReactors) == 0 {
		if err := s.closeKernelBackend(); err != nil {
			errs = append(errs, err)
		}
	} else {
		errs = append(errs, ErrSessionCleanupPending)
	}
	s.pppDrivers = nil
	s.kernelWorkers = nil
	s.dataPlaneFault.Store(nil)
	s.timers = nil
	s.reactors = nil
	s.listeners = nil
	if len(errs) > 0 {
		s.logger.Warn("L2TP partial-start unwind encountered errors", "error", errors.Join(errs...).Error())
	}
}

// Stop implements ze.Subsystem. Idempotent. Reactors are stopped first so
// no more dispatch occurs, then listeners are closed to free the UDP
// sockets.
func (s *Subsystem) Stop(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.started {
		return s.cleanupRetiredReactorsLocked(ctx)
	}
	// Clear the Service publication BEFORE shutting down the reactors so
	// concurrent CLI handlers observe nil instead of calling into a
	// half-stopped subsystem. LookupService returns nil thereafter.
	PublishService(nil)
	subscriber.UnregisterCounterSource(subscriber.AccessL2TP)
	// Clear the relay sink so a stopped subsystem stops accepting PPPoE
	// relay hand-offs (pppoe then terminates locally).
	callsink.Unregister()
	s.logger.Info("L2TP subsystem stopping")
	if s.observer != nil {
		s.observer.RetainKnownSessions()
	}

	var errs []error
	// Same order as unwindLocked. Reactors stop before the kernel workers and
	// the PPP drivers so no new kernelSetupEvents / ppp.StartSession
	// dispatches land after teardownAll, satisfying AC-14: every kernel
	// resource is torn down before Stop() returns.
	for _, t := range s.timers {
		t.Stop()
	}
	for _, r := range s.reactors {
		r.Stop()
		r.retireSessions()
	}
	// Kernel workers BEFORE the PPP drivers: see stopKernelWorkersLocked.
	s.stopKernelWorkersLocked()
	for _, d := range s.pppDrivers {
		if d != nil {
			d.Stop()
		}
	}
	for _, done := range s.drainDones {
		<-done
	}
	s.drainDones = nil
	for _, l := range s.listeners {
		if err := l.Stop(); err != nil {
			errs = append(errs, err)
		}
	}
	if s.lateMetrics != nil {
		s.lateMetrics.detach()
		s.lateMetrics = nil
	}
	if s.statsPoller != nil {
		s.statsPoller.stop()
		s.statsPoller = nil
	}
	s.stopSubscriberNotices()
	s.retainStoppedReactorsLocked()
	s.retireObserverLocked()
	if len(s.retiredReactors) == 0 {
		if err := s.closeKernelBackend(); err != nil {
			errs = append(errs, err)
		}
	} else {
		errs = append(errs, ErrSessionCleanupPending)
	}
	s.pppDrivers = nil
	s.kernelWorkers = nil
	s.dataPlaneFault.Store(nil)
	s.timers = nil
	s.reactors = nil
	s.listeners = nil
	s.started = false
	return errors.Join(errs...)
}

// Reload is implemented in subsystem_reload.go.
