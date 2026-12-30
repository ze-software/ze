# L2TP and RADIUS Prometheus metrics

Session metrics for L2TP and server metrics for RADIUS. A 30-second poller reads
the kernel counters and adds them up over all sessions.

<!-- source: internal/component/l2tp/metrics.go -- bindL2TPMetrics, registerLateL2TPMetrics, l2tpStatsPoller, addCounterDelta -->
<!-- source: internal/component/l2tp/subsystem.go -- Subsystem.Start, Subsystem.onLateMetricsRegistry, Subsystem.startStatsPollerLocked -->
<!-- source: internal/component/l2tp/observer_metrics.go -- observeCQMBucket, addBucketState -->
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

**The echo quality metrics add up all logins.** They follow the same rule as the
session metrics. When the observer finishes a 100-second bucket, it adds one
observation to each of two histograms: the average round-trip time, when the
bucket has an answered echo, and the loss ratio, when the loss is known. A gauge
of the loss had a meaning for one login only. The bounds of the loss histogram
are 0, 0.01, 0.05, 0.1, 0.25, 0.5 and 1, and a loss equal to a bound counts under
it, so `le="0"` holds the buckets that lost no echo. `show l2tp echo` and
`show l2tp health` answer for one login.
<!-- source: internal/component/l2tp/metrics.go -- bindL2TPMetrics, echoLossBuckets -->
<!-- source: internal/component/l2tp/observer_metrics.go -- observeCQMBucket -->
<!-- test: internal/component/l2tp/metrics_quality_test.go TestQualityMetricsNameNoLoginAndStayBounded, TestLossHistogramSeparatesCleanFromBad -->

Expected and received echo counts retain their complete 64-bit values through
the loss calculation. A short positive sampling interval does not narrow the
expected count before computing the ratio. The histogram expects the echoes of
the whole bucket. `show l2tp echo` and `show l2tp health` use the same computation
over the echoes due so far ([l2tp-9-observer.md](l2tp-9-observer.md)).

**Time with no session is not loss.** Only an answered echo finishes a bucket, so
the first answer of a login that was away finishes all the buckets of its absence,
up to one more than the ring holds. The loss of a bucket with no answer is known
only when the session that sends echoes now was up before the bucket ended.
Without this rule, a subscriber who switches the router off for a night would add
hundreds of observations of a dead line. The other side of the rule: a silent
bucket whose session ended before the login came back is not counted either.
<!-- source: internal/component/l2tp/observer_loss.go -- echoesDueAtClose -->
<!-- test: internal/component/l2tp/metrics_quality_test.go TestLossHistogramLeavesOutTheTimeWithoutASession -->

**The state gauge counts logins by their last finished bucket.**
`ze_l2tp_bucket_state` has one series for each of the three states, from the
moment the metrics are bound. A login that finished no bucket is not counted, and
one that went away keeps its last state until it is evicted or the observer stops.
<!-- source: internal/component/l2tp/observer_metrics.go -- addBucketState -->
<!-- source: internal/component/l2tp/observer.go -- maybeCloseBucket, evictLRU, Stop -->
<!-- test: internal/component/l2tp/metrics_quality_test.go TestBucketStateCountsTrackedLogins -->

**An observer publishes only into the registry it was bound to.** When the
metrics registry already exists at `Start`, startup binds metrics before
constructing the observer and starts the stats poller immediately. When the
registry is created after `Start` (for example on an L2TP-only daemon without
BGP), `Subsystem.Start` defers binding through `registry.InjectPluginMetrics`
(after releasing `Subsystem.mu` so synchronous callbacks cannot deadlock). When
the registry arrives, `onLateMetricsRegistry` binds `ze_l2tp_*` and subscriber
metrics, attaches the binding to the live observer without replacing an existing
one, counts the logins that already finished a bucket, and starts the stats
poller; `Stop` and `unwindLocked` detach the pending handle so a stopped
subsystem never starts a late poller.

Two observers can share a registry while an old one waits for its last session.
Each adds to the state gauge and takes away only what it added, so the old one
does not change what the new one counted. The gauge is never set to a value.
<!-- source: internal/component/l2tp/observer.go -- attachMetrics -->
<!-- test: internal/component/l2tp/observer_metric_custody_test.go TestObserverMetricsStayWithOriginalPhysicalBinding, TestObserverMetricEvictionReleasesOnlyItsOwnInterest -->
<!-- test: internal/component/l2tp/metrics_quality_test.go TestBucketStateCountsLoginsOfALateRegistry -->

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
loss ratio, then a gauge, was registered and never written. Zero is a plausible value for a
healthy link, so nothing looked wrong.

**A metric with a label needs the label threaded to every call site.** The
RADIUS metrics were first called with an empty server label. The server address
has to reach each call site.
