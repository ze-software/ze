# L2TP and RADIUS Prometheus metrics

Session metrics for L2TP and server metrics for RADIUS. A 30-second poller reads
the kernel counters and adds them up over all sessions.

<!-- source: internal/component/l2tp/metrics.go -- bindL2TPMetrics, registerLateL2TPMetrics, l2tpStatsPoller, addCounterDelta -->
<!-- source: internal/component/l2tp/subsystem.go -- Subsystem.Start, Subsystem.onLateMetricsRegistry, Subsystem.startStatsPollerLocked -->
<!-- source: internal/component/l2tp/observer_metrics.go -- retainCQMSeries, observeCQMBucket -->
<!-- source: internal/component/l2tp/plugins/authradius/metrics.go -- RADIUS server metrics -->

## Decisions

**Names follow the `ze_<component>_*` convention.** The metric families are
`ze_l2tp_*` and `ze_radius_*`. The legacy `nas_*` naming was dropped.

**A session metric names no session and no subscriber.** The byte and packet
counters are totals over all sessions, and `ze_l2tp_session_state` counts the
sessions in each of the six FSM states. A router carries thousands of sessions,
so a label for the session, its interface, its login or its address would give
the scraper a set of series for each one, and would tell everyone who may scrape
who is connected. `show l2tp session` answers for one session, to an operator
who logged in.
<!-- test: internal/component/l2tp/metrics_sessions_test.go TestSessionMetricsNameNoCustomerAndStayBounded -->

**A total keeps the traffic of a session that ended.** The poller remembers the
last reading of each interface, adds what it gained, and forgets the interface
when its session is gone. A new session on the same interface name counts from
its first byte. What a session carried between the last poll and its end is not
counted.
<!-- test: internal/component/l2tp/metrics_sessions_test.go TestSessionTrafficAddsUpAcrossSessions -->

**The bucket observation feeds the histogram.** When the observer finalizes a
100-second bucket with echoes, its average round-trip time is one histogram
observation. The loss ratio and bucket state gauges are updated from that
finalized bucket. The key remains the username.

Expected and received echo counts retain their complete 64-bit values through
the loss calculation. A short positive sampling interval does not narrow the
expected count before computing the ratio. The gauge expects the echoes of the
whole bucket. `show l2tp echo` and `show l2tp health` use the same computation
over the echoes due so far ([l2tp-9-observer.md](l2tp-9-observer.md)).

**Quality series belong to their original physical registration.** When the
metrics registry already exists at `Start`, startup binds metrics before
constructing the observer and starts the stats poller immediately. When the
registry is created after `Start` (for example on an L2TP-only daemon without
BGP), `Subsystem.Start` defers binding through `registry.InjectPluginMetrics`
(after releasing `Subsystem.mu` so synchronous callbacks cannot deadlock). When
the registry arrives, `onLateMetricsRegistry` binds `ze_l2tp_*` and subscriber
metrics, attaches the binding to the live observer (retaining series leases for
any already-tracked logins without replacing an existing binding), and starts
the stats poller; `Stop` and `unwindLocked` detach the pending handle so a
stopped subsystem never starts a late poller. Each bounded login slot retains
the three original vectors before publishing measured values. A failed or
partial retention releases only its new interests and preserves useful old
history. Eviction and final Stop release those exact leases; the last holder
removes the original series. An older observer cannot delete a current holder's
series or redirect measurements into a replacement registry. Retention alone
publishes no sample.

<!-- source: internal/component/l2tp/observer_metrics.go -- cqmSeriesLease, retainCQMSeries, observeCQMBucket -->
<!-- source: internal/component/l2tp/observer.go -- attachMetrics, touchLogin, evictLRU, Stop -->

<!-- source: internal/component/l2tp/cqm.go -- CQMBucket, BucketInterval -->

**Polling reads a snapshot, it does not follow lifecycle events.** The reactor
snapshot plus the interface statistics call decouples collection from session
events, so there is no race to reason about.

## Traps this code exists to avoid

**Interface counters can decrease.** The poller compares unsigned readings.
When a reading is lower than its predecessor, it adds the current reading as
a new baseline instead of producing an unsigned underflow.

<!-- source: internal/component/l2tp/metrics.go -- addCounterDelta -->

**A registered metric that nothing sets reads as zero, not as absent.** The echo
loss ratio was registered and never written. Zero is a plausible value for a
healthy link, so nothing looked wrong.

**A metric with a label needs the label threaded to every call site.** The
RADIUS metrics were first called with an empty server label. The server address
has to reach each call site.
