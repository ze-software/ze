// Design: docs/architecture/anomaly/anomaly-2-shape.md -- shadow-first autonomous responder
// Related: rules.go -- settle, which changes the rules and records what the kernel answered
//
// Implements the pinned Responder State Machine: one mutex over {armed map,
// armedCount, killed, timers}; per-entity firewall rules re-registered as a whole
// owner set on every change; timed auto-revert independent of events; blast-radius
// cap, kill-switch, and allowlist. The firewall install/withdraw is mockable and
// the clock is injectable for deterministic tests.

package shape

import (
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/anomalyevent"
)

const owner = "anomaly-shape"

var loggerPtr atomic.Pointer[slog.Logger]

func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

func logger() *slog.Logger {
	if l := loggerPtr.Load(); l != nil {
		return l
	}
	return slog.Default()
}

// registerTables / applyAll are indirected through package vars so tests can mock
// the firewall backend (mirrors ddos/local).
var registerTables = firewall.RegisterTables
var applyAll = firewall.ApplyAll

// stopper is the injectable-timer contract; *time.Timer satisfies it.
type stopper interface{ Stop() bool }

// armedRecord is one source whose rule is in the kernel, or can be. rule is what the
// kernel said last. leaving says that the rule is not wanted any more, and the record
// stays until the kernel confirms the removal. reverted says that the auto-revert or a
// clear asked for that removal, so ze_anomaly_shape_reverted_total counts it then. seen
// is the time of the last signal about its incident.
type armedRecord struct {
	gen      int
	timer    stopper
	rule     ruleState
	leaving  bool
	reverted bool
	seen     time.Time
}

type responder struct {
	mu         sync.Mutex
	cfg        *Config
	armed      map[netip.Prefix]*armedRecord
	armedCount int
	killed     bool
	retired    bool
	gen        int // responder-level monotonic timer generation (globally unique)
	afterFunc  func(time.Duration, func()) stopper
	now        func() time.Time // The clock of seen and failedAt. newResponder sets it.
	m          *shapeMetrics
	// retry fires retryInterval after a change that is not settled or was refused, and
	// retryGen is its generation. Nil and 0 while there is neither. failure is why the
	// last change did not reach the kernel, since failedAt, or nil, and refused holds the
	// sources whose rule the firewall refused, the next one to try first. Guarded by mu,
	// written in rules.go.
	retry    stopper
	retryGen int
	failure  error
	failedAt time.Time
	refused  []refusedSource
	// published mirrors the armed set and the kill-switch for readers that must
	// not wait on mu. mu is held across settle (rules.go), and that reconciles
	// the kernel: a reader taking mu waited out a netlink round trip. show
	// anomaly-shape is such a reader (show.go handleShowAnomalyShape ->
	// statusSnapshot()). Written under mu by publishStatus, read lock-free by
	// statusSnapshot. Design: plan/spec-fixit-firewall-concurrency-deadlock.md D-4.
	published atomic.Pointer[shapeStatus]
}

func newResponder(cfg *Config) *responder {
	r := &responder{
		cfg:       cfg,
		armed:     make(map[netip.Prefix]*armedRecord),
		afterFunc: func(d time.Duration, f func()) stopper { return time.AfterFunc(d, f) },
		now:       time.Now,
		m:         loadMetrics(),
	}
	// Publish the idle snapshot before the responder is reachable, so
	// statusSnapshot never has to interpret a nil pointer.
	r.publishStatus()
	return r
}

func (r *responder) ttl() time.Duration {
	return time.Duration(r.cfg.AutoRevertTTL) * time.Second
}

// actsOn reports whether an incident's entity is one this responder may install a
// rule for. Only a SENDER qualifies: every term this package builds matches a SOURCE
// address (match.go buildSourceTerm), so acting on a destination incident would
// throttle the victim of the traffic, and a port incident carries no address at all.
//
// The test is FOR the source kind, never against the others, so a kind added to the
// contract later is refused here rather than silently acted on.
func actsOn(kind anomalyevent.EntityKind) bool {
	return kind == anomalyevent.EntityKindSource
}

// onDetected is step 1 of the state machine.
func (r *responder) onDetected(e *anomalyevent.AnomalyDetected) {
	if !actsOn(e.EntityKind) {
		logger().Info("anomaly-shape: report-only incident, no action",
			"kind", e.EntityKind.String(), "entity", e.Entity, "port", e.Port)
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.retired {
		return
	}

	entity := e.Entity
	if r.killed || r.cfg.Mode == ModeShadow {
		logger().Info("anomaly-shape: shadow, would act on source", "entity", entity, fieldAction, r.cfg.Action)
		return
	}
	if allowlisted(entity, r.cfg.Allowlist) {
		logger().Info("anomaly-shape: source allowlisted, skipping", "entity", entity)
		return
	}
	rec, known := r.armed[entity]
	if known && !rec.leaving {
		rec.seen = r.now()
		r.rearm(entity, rec) // refresh the TTL; no reinstall, no count change
		return
	}
	if known {
		// Its removal is still owed, and the kernel can have done it already.
		rec.leaving = false
		rec.rule = ruleUnconfirmed
	} else {
		// Every record counts, because the kernel can hold the rule of each one.
		if len(r.armed) >= r.cfg.BlastRadiusCap {
			if r.m != nil {
				r.m.armRefused.Inc()
			}
			logger().Warn("anomaly-shape: blast-radius cap reached, refusing to arm", "entity", entity, "cap", r.cfg.BlastRadiusCap)
			return
		}
		rec = &armedRecord{}
	}
	rec.seen = r.now()
	r.forgetRefused(entity) // This attempt takes the place of the retry that waits.
	r.arm(entity, rec)
}

// arm publishes the rule of one source beside those that stay, and starts its TTL. It
// reports whether the kernel holds the rule. When the firewall refused it, rec has left
// the armed map, or is leaving, and the source is under refused. Caller holds mu.
func (r *responder) arm(entity netip.Prefix, rec *armedRecord) bool {
	r.armed[entity] = rec
	r.settle(rec)
	if rec.leaving {
		return false // The log line of settle says so.
	}
	r.rearm(entity, rec)
	return rec.rule == ruleHeld
}

// onOngoing extends the auto-revert deadline for a still-anomalous armed entity. A
// non-source incident is ignored: the same prefix can be an anomalous sender AND an
// anomalous receiver, so extending on the receiver's update would keep the sender's
// rule alive on evidence about somebody else.
func (r *responder) onOngoing(e *anomalyevent.AnomalyOngoing) {
	if !actsOn(e.EntityKind) {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.retired {
		return
	}
	if rec, ok := r.armed[e.Entity]; ok && !rec.leaving {
		rec.seen = r.now()
		r.rearm(e.Entity, rec)
	}
	for i := range r.refused {
		if r.refused[i].entity == e.Entity {
			r.refused[i].seen = r.now()
		}
	}
}

// onCleared withdraws an armed entity's rule early (before its TTL). A non-source
// incident is ignored for the same reason onOngoing ignores one, and the cost here is
// higher: clearing a DESTINATION incident on an armed sender's prefix would withdraw
// a live rule while the sender is still anomalous.
func (r *responder) onCleared(e *anomalyevent.AnomalyCleared) {
	if !actsOn(e.EntityKind) {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.retired {
		return
	}
	if r.forgetRefused(e.Entity) {
		r.refusedChanged() // The incident is over, so its refused rule is no finding any more.
	}
	if rec, ok := r.armed[e.Entity]; ok && !rec.leaving {
		r.withdraw(rec)
	}
}

// rearm bumps the generation and (re)starts the auto-revert timer. Caller holds mu.
func (r *responder) rearm(entity netip.Prefix, rec *armedRecord) {
	if rec.timer != nil {
		rec.timer.Stop()
	}
	// A responder-level monotonic generation makes every timer's id globally
	// unique, so a stale timer never collides with a re-armed record (whose
	// per-record counter would otherwise restart) or with a later extend.
	r.gen++
	rec.gen = r.gen
	gen := r.gen
	rec.timer = r.afterFunc(r.ttl(), func() { r.autoRevertFire(entity, gen) })
}

// autoRevertFire withdraws the entity when its TTL elapses, REGARDLESS of any
// Cleared event. The generation guard makes a superseded timer (a re-arm, clear,
// kill-switch, or Stop happened) a no-op.
func (r *responder) autoRevertFire(entity netip.Prefix, gen int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.retired {
		return
	}
	rec, ok := r.armed[entity]
	if !ok || rec.gen != gen {
		return // stale timer
	}
	if rec.leaving {
		return // Something else withdrew the rule while this timer waited for mu.
	}
	r.withdraw(rec)
}

// withdraw removes one entity's rule. The auto-revert (autoRevertFire) and the early
// clear (onCleared) use it, and the reverted counter counts those two; withdrawAll
// (kill-switch / Stop) does not go through here. Caller holds mu.
func (r *responder) withdraw(rec *armedRecord) {
	r.leave(rec)
	rec.reverted = true
	r.settle(nil)
}

// killSwitch forces the responder to shadow, and reverts every armed rule. A rule the
// kernel does not confirm removed stays in the armed map, and the retry removes it.
func (r *responder) killSwitch() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.killed = true
	r.withdrawAll()
	if r.m != nil {
		r.m.killswitch.Inc()
	}
	if len(r.armed) > 0 {
		logger().Warn("anomaly-shape: kill-switch engaged, forced to shadow, and source rules can still be in the kernel",
			"rules", len(r.armed), "code", codeDoctorAnomalyShapeRulesNotApplied)
		return
	}
	logger().Warn("anomaly-shape: kill-switch engaged, all actions reverted, forced to shadow")
}

// Stop withdraws all owner tables at plugin shutdown / reconfigure and marks
// this responder retired under mu so a racing EventBus callback cannot clobber
// the shared "anomaly-shape" firewall table after a successor takes ownership.
// It still retries a removal the kernel did not confirm, so the caller MUST call
// release before a successor takes ownership, and when the plugin ends. Caller must
// not hold mu.
func (r *responder) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.retired {
		return
	}
	r.retired = true
	r.withdrawAll()
}

// withdrawAll withdraws every rule, and the tables themselves when there is none, and
// gives up the refused sources. When each rule already waits for a retry of its removal,
// it tries nothing now: that would wait out one more deadline for the same answer.
// Caller holds mu.
func (r *responder) withdrawAll() {
	r.refused = nil
	due := len(r.armed) == 0
	for _, rec := range r.armed {
		if !rec.leaving {
			r.leave(rec)
			due = true
		}
	}
	if due {
		r.settle(nil)
		return
	}
	r.gauge()
}

// gauge republishes the status snapshot and publishes the armed count to the metric.
// Caller holds mu. Both readers want the same fact, and every path that changes the
// armed set calls this, so keeping them together is what makes a missed republish
// impossible.
func (r *responder) gauge() {
	r.publishStatus()
	if r.m != nil {
		r.m.armed.Set(float64(r.armedCount))
	}
}

// publishStatus republishes the lock-free snapshot statusSnapshot reads, and counts
// the armed sources. Caller holds mu.
func (r *responder) publishStatus() {
	s := &shapeStatus{
		Mode: r.cfg.Mode, Killed: r.killed, Retired: r.retired, Action: r.cfg.Action,
		ArmedList: []string{}, Unconfirmed: []string{}, Withdrawing: []string{},
		Failure: r.failure, FailedAt: r.failedAt,
	}
	for entity, rec := range r.armed {
		if rec.rule == ruleHeld {
			s.ArmedList = append(s.ArmedList, entity.String())
		}
		if rec.leaving {
			s.Withdrawing = append(s.Withdrawing, entity.String())
		} else if rec.rule != ruleHeld {
			s.Unconfirmed = append(s.Unconfirmed, entity.String())
		}
	}
	slices.Sort(s.ArmedList)
	slices.Sort(s.Unconfirmed)
	slices.Sort(s.Withdrawing)
	s.Refused = r.refusedNames()
	r.armedCount = len(s.ArmedList)
	r.published.Store(s)
}

// shapeStatus is one immutable snapshot of the responder's mode, kill-switch and
// armed set. Never mutated after Store; publishStatus builds a new value on every
// change. ArmedList makes that a two-sided property, unlike the pointer-only
// snapshots of ddos/local and ddos/flowspec: the slice header is copied by value
// but the backing array is not, so statusSnapshot hands out a copy of the list
// rather than let a reader reach it.
//
// ArmedList is the sources whose rule the kernel confirmed last. Unconfirmed is those
// whose rule it did not confirm, and Withdrawing those whose removal it did not
// confirm. A source in Withdrawing is in ArmedList too when its rule was confirmed.
type shapeStatus struct {
	Mode        string
	Killed      bool
	Retired     bool
	Action      string
	ArmedList   []string
	Unconfirmed []string
	Withdrawing []string
	Refused     []string // The sources whose rule the firewall refused. Ze tries them again.
	Failure     error
	FailedAt    time.Time
}

// statusSnapshot returns the published view for the show handler. It takes NO
// lock on purpose -- mu is held across the firewall reconcile, so reading
// through it would make show anomaly-shape wait out a netlink round trip.
//
// The returned view owns its lists: returning *s alone would share the
// backing array with the published snapshot and with every other concurrent
// reader, so one reader sorting or truncating in place would rewrite what all of
// them report. The copy is one allocation on a management-plane read.
func (r *responder) statusSnapshot() shapeStatus {
	if s := r.published.Load(); s != nil {
		out := *s
		out.ArmedList = slices.Clone(s.ArmedList)
		out.Unconfirmed = slices.Clone(s.Unconfirmed)
		out.Withdrawing = slices.Clone(s.Withdrawing)
		out.Refused = slices.Clone(s.Refused)
		return out
	}
	// Unreachable: newResponder publishes the idle snapshot before the responder
	// is shared. An empty view claims no armed source, which is the fail-closed
	// reading for a responder that has installed nothing.
	return shapeStatus{ArmedList: []string{}, Unconfirmed: []string{}, Withdrawing: []string{}, Refused: []string{}}
}
