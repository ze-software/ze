// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- on-host nftables drop responder

package local

import (
	"log/slog"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/ddosevent"
)

// tableName carries the "ze_" ownership prefix the firewall backend uses to
// recognize ze-managed kernel tables (mirrors copp's "ze_copp" and the firewall
// engine's tableNamePrefix). Without it the kernel table is named "ddos-local":
// the backend's reconcile never sees it as ze-owned, so a cleared mitigation
// leaves the drop rule behind (removeMitigation withdraws the table, but
// the backend's shouldDeleteTable only sweeps ze_* names). It doubles as the
// registry owner key, which is internal so the rename is inert there.
const tableName = "ze_ddos-local"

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

type responder struct {
	mu  sync.Mutex
	cfg *Config
	bus eventBus
	// active, target and hook are the drop the kernel confirmed last, guarded by mu.
	// setStatus writes them once this responder is live, and publishes them. There
	// are two exceptions. dropWasLost (drop.go) clears active when the kernel lost
	// the rule. adoptMitigation seeds them here, with installedAt and the clock
	// beside them, from the responder a config apply replaces, before this one is
	// published.
	//
	// hook is the netfilter hook the live rule sits on, and it is read once the
	// rule exists: replaceResponder (register.go) needs it to tell a FORWARD drop,
	// which `forward-mitigation false` says to stop, from an INPUT drop, which
	// that leaf says nothing about.
	active bool
	target ddosevent.VectorTuple
	hook   firewall.ChainHook
	// retired says this responder is out of service: a config apply replaced it,
	// or the engine that owns it is stopping. Guarded by mu, and applyMitigation
	// refuses to install once it is set.
	//
	// It exists because an event dispatched BEFORE the unsubscribe still reaches
	// this responder AFTER it. The plugin server snapshots the handler list under
	// a read lock and invokes outside it, and its own contract says so: "register
	// and unregister take effect on the NEXT dispatch, not the current one"
	// ((*engineEventSubscribers).dispatch,
	// internal/component/plugin/server/engine_event.go). So a handler blocked on
	// mu across a config apply runs when the apply releases it, on a responder
	// nothing can reach any more. The two REMOVAL paths are already closed by
	// !owns(); the INSTALL is not, and a rule installed here has no owner, no cap
	// worker and no show handler left to reach it, which blackholes the victim
	// for the life of the daemon.
	retired bool
	// installedAt is when the wanted drop rule went in, or was sent when the kernel did
	// not confirm it, and now is the clock that stamped it. enforceMaxDuration compares
	// the two against cfg.MaxMitigationDuration. Zero means that the kernel cannot hold
	// the wanted rule, or that none is wanted, so no cap counts (capReached). startClock
	// (drop.go) writes it once, so a refresh cannot restart the cap. now is a field so a
	// test can move time without sleeping; newResponder MUST set it, and does,
	// so clock() never has to answer for a nil. adoptMitigation is the second
	// writer of now, and it copies prev.now, which newResponder set on prev: the
	// invariant survives the copy because every responder in the chain came from
	// that constructor.
	installedAt time.Time
	now         func() time.Time
	// waiting is the change the kernel has not confirmed, with the drop it is about
	// and the instant the worker tries it again. failure is why the last change did
	// not reach the kernel, since failedAt, or nil. Guarded by mu, written in drop.go
	// and cleared by setStatus.
	waiting    waitingChange
	waitTarget ddosevent.VectorTuple
	waitHook   firewall.ChainHook
	retryAt    time.Time
	failure    error
	failedAt   time.Time
	// fallback says that a refused change goes back to target and hook. It differs
	// from active twice: a drop whose removal waits can be in the kernel and is not
	// wanted, and one the kernel lost is not active and still wanted. Guarded by mu.
	fallback bool
	// held says that the kernel can hold a rule of this plugin: a change with a rule was
	// applied, or got no clear answer, and no removal was confirmed since. Guarded by mu.
	held bool
	// heldBy is the backend that was loaded when the kernel confirmed the drop last, or
	// nil. It knows the table, and another one may not (withdrawDrop). Guarded by mu.
	heldBy firewall.Backend
	// published mirrors the mitigation state for readers that must not wait on mu.
	// mu is held across the whole firewall reconcile so concurrent mitigations
	// stay ordered, and that reconcile is a netlink round trip: a reader taking
	// mu waited it out. show ddos local is such a reader (show.go
	// handleShowDdosLocal -> status()), so a wedged kernel took the management
	// plane down with it. Written under mu by setStatus, read lock-free by
	// status(). Design: plan/spec-fixit-firewall-concurrency-deadlock.md D-3.
	published atomic.Pointer[mitigationStatus]
}

// mitigationStatus is one immutable snapshot of the responder's mitigation
// state. Never mutated after Store; a new value is published on every change.
type mitigationStatus struct {
	active     bool
	target     ddosevent.VectorTuple
	waiting    waitingChange
	waitTarget ddosevent.VectorTuple
	failure    error
	failedAt   time.Time
}

type eventBus interface {
	Emit(namespace, eventType string, payload any) (int, error)
	Subscribe(namespace, eventType string, handler func(payload any)) (unsubscribe func())
}

var registerTables = firewall.RegisterTables

func newResponder(cfg *Config, bus eventBus) *responder {
	r := &responder{cfg: cfg, bus: bus, now: time.Now}
	// Publish the idle snapshot before the responder is reachable, so status()
	// never has to interpret a nil pointer as "no mitigation".
	r.published.Store(&mitigationStatus{})
	return r
}

// setStatus records the mitigation state and republishes the lock-free snapshot
// status() reads. Caller holds r.mu.
//
// It also starts the clock of the max-mitigation-duration cap, unless that runs
// (startClock, drop.go), and ends it with the mitigation. applyMitigation re-installs
// in place on every AttackCharacterized while the rule is already live, so a clock
// written on each install would restart the cap on every characterization and
// an attack that re-characterizes inside its own cap would never expire.
//
// hook travels with target because the two describe one rule: the caller that
// clears a mitigation passes r.hook back, so the pair keeps naming the rule that
// was last installed.
func (r *responder) setStatus(active bool, target ddosevent.VectorTuple, hook firewall.ChainHook) {
	if active {
		r.startClock()
	} else {
		r.installedAt = time.Time{}
	}
	r.active = active
	r.held = active
	r.fallback = active
	r.target = target
	r.hook = hook
	r.waiting = waitingNone
	r.failure = nil
	r.publish()
}

// publish stores the snapshot that status and snapshot read. Caller holds r.mu.
func (r *responder) publish() {
	r.published.Store(&mitigationStatus{
		active: r.active, target: r.target,
		waiting: r.waiting, waitTarget: r.waitTarget,
		failure: r.failure, failedAt: r.failedAt,
	})
}

// adoptMitigation carries a live drop rule from the responder a config apply
// replaces into the one that replaces it, and leaves prev claiming nothing.
//
// Without the carry a config apply orphans the rule. The firewall registry is
// keyed by table name rather than by responder, so the kernel keeps the drop
// while the fresh responder believes there is none, and both removal paths
// return on !owns(): enforceMaxDuration and onCleared alike.
//
// One rule then has one owner at every instant, and that holds in BOTH
// directions only because replaceResponder retires prev in the same critical
// section: this function stops prev REMOVING the rule, and prev.retired stops it
// INSTALLING another one. Without the second half, a handler already in flight
// when the apply started could re-install after the handover, on a responder
// nothing can reach (the retired field, above).
//
// The cap clock comes across unchanged, and so does the time source that stamped
// it: an instant is only meaningful against the clock that produced it, and the
// rule is the same rule, so its age is the same age. Resetting it would let a box
// under attack renew its own cap on every unrelated commit. The new cfg governs
// from here, so a reload that shortens max-mitigation-duration applies the
// shorter cap to the rule already installed.
//
// Caller MUST call this before the new responder is published, on a responder
// that has installed nothing of its own, and MUST hold prev.mu from before this
// call until after the publish. The cap worker reads activeResponder, so a tick
// that loaded the old pointer before the swap runs on prev after it, and an
// AttackCleared dispatched before unsubscribe does the same; the lock holds both
// off until prev has stopped owning the rule, after which both find !owns() and
// return. replaceResponder (register.go) is the one caller. prev MAY be nil and
// MAY be idle, which are the first configure and the common case; a nil prev
// needs no lock.
func (r *responder) adoptMitigation(prev *responder) {
	if prev == nil {
		return
	}
	if !prev.owns() {
		return
	}

	r.mu.Lock()
	// Written here rather than through setStatus: setStatus stamps installedAt
	// with the current clock on the transition into a live rule, which is right
	// for an install this responder performs and wrong for one it inherits.
	//
	// A change that waits comes along, a removal included: prev's worker calls end
	// with the hand-over, so nothing else would try it again.
	r.active = prev.active
	r.fallback = prev.fallback
	r.held, r.heldBy = prev.held, prev.heldBy
	r.target = prev.target
	r.hook = prev.hook
	r.installedAt = prev.installedAt
	r.now = prev.now
	r.waiting, r.waitTarget, r.waitHook = prev.waiting, prev.waitTarget, prev.waitHook
	r.retryAt = prev.retryAt
	r.failure, r.failedAt = prev.failure, prev.failedAt
	r.publish()
	r.mu.Unlock()

	// Ownership has moved, so prev stops claiming the rule. Both of its removal
	// paths return on !owns, which is what keeps a late tick or a late clear
	// from taking out of the kernel a rule r has just published as live.
	prev.setStatus(false, prev.target, prev.hook)
}

// withdrawReason is the whole log line a config-driven withdrawal writes. It is
// a constant rather than a phrase assembled at the call site, so each outcome
// has one stable string an operator can grep back to the commit that caused it
// (ai/rules/cli.md).
type withdrawReason string

const (
	withdrawSectionRemoved  withdrawReason = "ddos-local: the ddos local section was removed, removing the drop rule"
	withdrawNotEnforcing    withdrawReason = "ddos-local: response-level left enforce, removing the drop rule"
	withdrawForwardDisabled withdrawReason = "ddos-local: forward-mitigation was disabled, removing the drop rule"
	withdrawEngineStopped   withdrawReason = "ddos-local: the plugin is stopping, removing the drop rule"
)

// withdrawMitigation removes the drop rule this responder installed because the
// operator's new config says the box must stop dropping. A no-op when no rule is
// installed. Caller holds r.mu, as applyMitigation and removeMitigation do.
//
// It is the removal path for a config apply and for the engine's own stop,
// beside enforceMaxDuration for the cap and onCleared for the attack ending. Its
// two callers are in register.go: replaceResponder, on the OUTGOING responder
// because the incoming one has installed nothing, and stopResponder on the
// engine's exit path.
func (r *responder) withdrawMitigation(reason withdrawReason) {
	if !r.owns() {
		return
	}
	target, _ := r.drop()
	logger().Info(string(reason), "target", target.DstPrefix)
	r.removeMitigation()
}

// stopForwardDrop takes a FORWARD drop out of the kernel, because the new config turned
// forward-mitigation off. An INPUT drop that waits is still wanted, and the FORWARD drop
// before it can be the one in the kernel. Trying the INPUT drop now ends that one: it
// takes its place, and a refusal removes the drop before it (dropWasRefused, drop.go).
// Caller holds r.mu.
func (r *responder) stopForwardDrop() {
	target, wanted := r.drop()
	if wanted == firewall.HookForward {
		r.withdrawMitigation(withdrawForwardDisabled)
		return
	}
	if r.waiting != waitingInstall {
		return
	}
	if r.active && r.hook == firewall.HookForward {
		r.installDrop(target, wanted, "forward-mitigation disabled")
	}
}

// retire takes this responder out of service, so it can neither install a rule
// nor claim one, whatever reaches it afterwards. Caller holds r.mu.
//
// It is called once for each responder, at the moment the plugin stops being
// able to reach it: from replaceResponder for a responder a config apply
// replaces, and from stopResponder for the one the engine holds when it stops
// (both register.go). Ordering against a handler already in flight is settled by
// mu either way. A handler that wins the lock installs a rule this call then
// removes; a handler that loses it finds retired and installs nothing.
func (r *responder) retire() {
	r.retired = true
}

// onDetected installs the fast coarse drop for the victim (all traffic to the
// attacked destination). The box keeps observing the attack (packets are dropped
// on ingress), so onCharacterized can narrow the rule in place while still
// protecting.
func (r *responder) onDetected(e *ddosevent.AttackDetected) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.applyMitigation(e.Target, e.Family, e.Direction, e.SuppressMitigation, "detected")
}

// onCharacterized narrows the installed rule in place to the discriminating
// vector (proto / ports / TCP flags). It also installs from scratch when the
// coarse AttackDetected carried no valid prefix but characterization derived one
// from flow data -- so mitigation still engages.
func (r *responder) onCharacterized(e *ddosevent.AttackCharacterized) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Confidence gate (default 0 = disabled): suppress mitigation for a
	// low-confidence characterization so a borderline spike does not install a drop.
	// Only the characterized path is gated; the coarse onDetected carries no
	// confidence.
	if e.Confidence < r.cfg.ConfidenceMin {
		logger().Info("ddos-local: confidence below minimum, not mitigating",
			"target", e.Target.DstPrefix, "confidence", e.Confidence, "minimum", r.cfg.ConfidenceMin)
		return
	}
	r.applyMitigation(e.Target, e.Family, e.Direction, e.SuppressMitigation, "characterized")
}

// applyMitigation (re)installs the nftables drop for target. Caller holds r.mu. Used
// by both the coarse (onDetected) and narrowed (onCharacterized) paths so the
// table is re-registered identically; the only difference is how surgical the
// term is.
func (r *responder) applyMitigation(target ddosevent.VectorTuple, family ddosevent.AttackFamily, direction ddosevent.Direction, suppressMitigation bool, phase string) {
	// A retired responder installs nothing. It reads its OWN cfg, which is the
	// config the operator has just replaced, so the checks below would answer for
	// a commit that no longer applies -- and the rule they installed would have no
	// owner, no cap worker and no show handler left to reach it. Logged rather
	// than silent, because a mitigation that does not happen is what an operator
	// comes looking for (the retired field, above).
	if r.retired {
		logger().Info("ddos-local: this responder was retired by a config apply or a plugin stop, not mitigating",
			"target", target.DstPrefix, "phase", phase)
		return
	}

	if r.cfg.ResponseLevel != responseEnforce {
		logger().Info("ddos-local: alert mode, would mitigate",
			"target", target.DstPrefix, "family", family, "phase", phase)
		return
	}

	if suppressMitigation {
		// The detector's traffic policy exempts this attack from the mitigation ACTION
		// (record-only). If the fast path already installed a drop, withdraw it -- the
		// characterized decision is authoritative.
		if r.owns() {
			r.removeMitigation()
		}
		if r.owns() {
			return // The kernel did not confirm the removal, and its line says so.
		}
		logger().Info("ddos-local: policy exempts mitigation, not blocking",
			"target", target.DstPrefix, "phase", phase)
		return
	}

	hook, ok := r.hookForDirection(direction)
	if !ok {
		// Remote (transit) victim with forward-mitigation disabled: an on-host INPUT drop
		// cannot touch forwarded traffic, so leave this to the flowspec upstream announce.
		logger().Info("ddos-local: remote victim, forward-mitigation disabled, deferring to flowspec",
			"target", target.DstPrefix, "phase", phase)
		return
	}

	// Fail closed on an unresolved victim. Two things are derived from the victim
	// prefix and both degrade silently without it: familyFromPrefix GUESSES ip6 for
	// the zero prefix (netip.Addr{}.Is4() is false), and buildDropTerm emits NO
	// match at all for a zero VectorTuple. Together they render an unconditional
	// `counter drop` on a base hook in a guessed address family -- a blackhole for
	// every packet that hook sees, not a mitigation. An attack whose victim never
	// resolved must therefore install NOTHING and say so, leaving any drop a prior
	// phase already installed untouched. See ai/rules/evidence.md.
	if !target.DstPrefix.IsValid() {
		logger().Error("ddos-local: victim prefix unresolved, refusing to install a drop (an unscoped rule would blackhole the hook)",
			"phase", phase, "direction", direction, "hook", hookChainName(hook), "family", family)
		return
	}

	r.installDrop(target, hook, phase)
}

// MitigationTable returns the nftables table that drops the target vector's traffic
// at hook: table ze_ddos-local, in the ip or ip6 family of the victim prefix, holding
// one accept-policy base chain at priority -200 with the vector's drop term
// (buildDropTerm). It is the table applyMitigation installs, and its only builder.
//
// It is exported so a test outside this package can judge the table this plugin
// installs without a copy of its shape: the IKE ESP form fast path's analyzer test
// (internal/component/ike/dataplane, espform_firewall_stock_linux_test.go) lowers it
// through the kernel firewall backend and reads it back from the kernel.
//
// Caller MUST pass a target with a valid DstPrefix: familyFromPrefix answers ip6 for
// the zero prefix, and buildDropTerm emits no match for a zero vector.
func MitigationTable(target ddosevent.VectorTuple, hook firewall.ChainHook) firewall.Table {
	return firewall.Table{
		Name:   tableName,
		Family: familyFromPrefix(target.DstPrefix),
		Chains: []firewall.Chain{{
			Name:     hookChainName(hook),
			IsBase:   true,
			Type:     firewall.ChainFilter,
			Hook:     hook,
			Priority: -200,
			Policy:   firewall.PolicyAccept,
			Terms:    []firewall.Term{buildDropTerm("ddos-drop", target)},
		}},
	}
}

// hookForDirection maps the victim's direction to the netfilter hook that can actually
// drop its traffic: INPUT for a local (box-owned) victim, FORWARD for a remote/transit
// victim -- the latter only when forward-mitigation is enabled. An empty/unknown
// direction is treated as local (INPUT), harmless if the guess is wrong.
func (r *responder) hookForDirection(direction ddosevent.Direction) (firewall.ChainHook, bool) {
	if direction == ddosevent.DirectionRemote {
		if !r.cfg.ForwardMitigation {
			return 0, false
		}
		return firewall.HookForward, true
	}
	return firewall.HookInput, true
}

func hookChainName(hook firewall.ChainHook) string {
	if hook == firewall.HookForward {
		return "forward"
	}
	return "ingress"
}

func (r *responder) onCleared(_ *ddosevent.AttackCleared) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.owns() {
		return
	}
	r.removeMitigation()
}

// clock reads the responder's time source. newResponder is the only constructor
// and always sets it, so there is no nil to guard: a branch for one would make a
// zero-value responder look serviceable when it is not.
func (r *responder) clock() time.Time {
	return r.now()
}

// enforceMaxDuration removes a drop rule that has outlived
// max-mitigation-duration. Before that, it tries a change again that the kernel did
// not confirm, once it is due (retryWaiting, drop.go).
//
// removeMitigation has two other callers and neither is a timer: the suppress
// branch of applyMitigation, and onCleared. So without this an attack that
// never clears, or a detector that stops before it emits the clear, leaves an
// nftables drop installed for the life of the daemon, while the operator has
// set a cap that says it will not be.
//
// It is a wall-clock cap on purpose. The one case the cap exists for is the
// attack whose clear never arrives, so it cannot be counted in events the
// detector may stop sending.
//
// Called by the plugin's one worker (register.go startMaxDurationWorker).
func (r *responder) enforceMaxDuration() {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.owns() {
		return
	}
	if !r.capReached() {
		r.retryWaiting()
		return
	}
	target, _ := r.drop()
	logger().Info("ddos-local: max-mitigation-duration reached, removing the drop rule",
		"target", target.DstPrefix, "seconds", r.cfg.MaxMitigationDuration)
	r.removeMitigation()
}

// capReached reports whether a drop that is still wanted has outlived
// max-mitigation-duration. The clock does not run for a rule that the firewall refused,
// which has no age, nor for one whose removal waits, which is not wanted. retryWaiting
// paces both. Caller holds r.mu.
func (r *responder) capReached() bool {
	if r.installedAt.IsZero() {
		return false
	}
	// Zero means no cap, as the leaf's description states and as the flowspec
	// twin implements. It is a guard, checked explicitly rather than falling out
	// of the arithmetic: a zero read as a deadline expires every rule on the
	// first tick and leaves the box unprotected under a flood.
	if r.cfg.MaxMitigationDuration <= 0 {
		return false
	}
	limit := time.Duration(r.cfg.MaxMitigationDuration) * time.Second
	return r.clock().Sub(r.installedAt) >= limit
}

// status returns the published snapshot for the show handler: whether an on-host
// drop is currently installed and, if so, the target vector it covers. It takes
// NO lock on purpose -- r.mu is held across the firewall reconcile, so reading
// through it would make show ddos local wait out a netlink round trip.
func (r *responder) status() (active bool, target ddosevent.VectorTuple) {
	s := r.published.Load()
	if s == nil {
		// Unreachable: newResponder publishes the idle snapshot before the
		// responder is shared. Answering "no mitigation" for an unpublished
		// responder is the fail-closed reading -- it never claims a drop that
		// the kernel does not hold.
		return false, ddosevent.VectorTuple{}
	}
	return s.active, s.target
}

// snapshot returns the published state for the show handler and the doctor check. It
// takes no lock, for the reason status gives, and the value MUST NOT be changed.
func (r *responder) snapshot() *mitigationStatus {
	return r.published.Load()
}

// familyFromPrefix maps the victim prefix to the nft table's address family.
//
// Caller MUST pass a valid prefix: the zero netip.Prefix answers Is4() false and
// would be reported as ip6, silently placing an IPv4 mitigation in an IPv6 table.
// applyMitigation's unresolved-victim guard is what makes that unreachable.
func familyFromPrefix(p netip.Prefix) firewall.TableFamily {
	if p.Addr().Is4() {
		return firewall.FamilyIP
	}
	return firewall.FamilyIP6
}
