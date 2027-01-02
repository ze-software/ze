// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- NAT interface events, pending finding, and 30-second retry
// Related: backend_linux.go -- reconcileWithOps updates NAT state and notifies on success
// Related: register_doctor_codes.go -- doctor-firewall-vpp-nat-pending and doctor-firewall-vpp-nat-reapply

//go:build linux

package firewallvpp

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	// reportSourceFirewall matches internal/component/firewall so report-bus
	// warnings appear under the firewall subsystem in ze doctor and ze show warnings.
	reportSourceFirewall = "firewall"

	// natRetryInterval is the wait before a failed NAT reapply triggered by an
	// interface event tries again (Rule 1a, matching FlowSpec's 30s retry).
	natRetryInterval = 30 * time.Second

	// natReapplyFallbackFix is used when a failed NAT reapply error carries no
	// operator fix of its own. It never names a plugin restart.
	natReapplyFallbackFix = "correct what the answer names, then commit"
)

// natReapplyKind distinguishes why an interface event triggered a NAT reapply.
type natReapplyKind uint8

const (
	natReapplyUnspecified natReapplyKind = iota
	natReapplyOutside
	natReapplyStaleRecord
)

// natReapplyRequest is one coalesced reapply trigger queued for the worker.
type natReapplyRequest struct {
	kind      natReapplyKind
	ifaceName string
}

// ifaceEventNamePayload decodes the interface name from EventCreated and EventUp.
type ifaceEventNamePayload struct {
	Name string `json:"name"`
}

// natTimer abstracts time.Timer so unit tests can drive the 30-second retry
// clock deterministically without real sleeps.
type natTimer interface {
	C() <-chan time.Time
	Stop() bool
}

type realNATTimer struct {
	timer *time.Timer
}

func (t realNATTimer) C() <-chan time.Time { return t.timer.C }
func (t realNATTimer) Stop() bool          { return t.timer.Stop() }

func newRealNATTimer(d time.Duration) natTimer {
	return realNATTimer{timer: time.NewTimer(d)}
}

// natEventFollower subscribes to interface/created and interface/up on the
// EventBus and runs one long-lived worker goroutine that triggers a firewall
// reapply when the outside NAT interface appears/comes up or when another
// interface appears while a stale outside record waits (AC-17, AC-24, AC-25,
// AC-26). Events that arrive while a reapply runs coalesce into one pending
// trigger, and a failed reapply retries every 30 seconds until an apply
// succeeds or Stop is called.
//
// Lifecycle: followNATInterfaceEvents or newNATEventFollower starts the worker;
// the owner MUST call Stop on teardown (and MAY call Wait when holding no lock
// that reapply takes). Safe for concurrent use.
type natEventFollower struct {
	lookup        func() (outsides []string, hasStale bool)
	configured    func(device string) string // nil answers the device itself
	reapply       func(firewall.ReapplyCause) error
	retryInterval time.Duration
	newTimer      func(time.Duration) natTimer

	pendingMu  sync.Mutex
	pending    natReapplyRequest
	hasPending bool

	wake       chan struct{}
	applied    chan struct{}
	appliedGen atomic.Uint64

	stop chan struct{}
	done chan struct{}
	once sync.Once
	drop func()
}

// followNATInterfaceEvents attaches a natEventFollower to the process EventBus
// when one is present, and returns nil when no EventBus exists (as in bare
// unit tests).
func followNATInterfaceEvents(lookup func() (outsides []string, hasStale bool), configured func(device string) string) *natEventFollower {
	bus := registry.GetEventBus()
	if bus == nil {
		return nil
	}
	return newNATEventFollower(
		bus,
		lookup,
		func(cause firewall.ReapplyCause) error {
			return firewall.ReapplyBackendWithCause(backendName, cause)
		},
		natRetryInterval,
		newRealNATTimer,
		configured,
	)
}

// newNATEventFollower creates and starts a natEventFollower with explicit
// dependencies for production and deterministic unit testing.
// configured answers the name that the configuration gives an outside interface, for the
// findings that an operator reads; nil answers the name of the event.
// bus, lookup, and reapply MUST NOT be nil. The caller MUST call Stop when done.
func newNATEventFollower(
	bus ze.EventBus,
	lookup func() (outsides []string, hasStale bool),
	reapply func(firewall.ReapplyCause) error,
	retryInterval time.Duration,
	newTimer func(time.Duration) natTimer,
	configured func(device string) string,
) *natEventFollower {
	if newTimer == nil {
		newTimer = newRealNATTimer
	}
	if retryInterval <= 0 {
		retryInterval = natRetryInterval
	}
	f := &natEventFollower{
		lookup:        lookup,
		configured:    configured,
		reapply:       reapply,
		retryInterval: retryInterval,
		newTimer:      newTimer,
		wake:          make(chan struct{}, 1),
		applied:       make(chan struct{}, 1),
		stop:          make(chan struct{}),
		done:          make(chan struct{}),
	}
	unsubCreated := bus.Subscribe(ifaceevents.Namespace, ifaceevents.EventCreated, events.AsString(f.onEvent))
	unsubUp := bus.Subscribe(ifaceevents.Namespace, ifaceevents.EventUp, events.AsString(f.onEvent))
	unsubAddrAdded := bus.Subscribe(ifaceevents.Namespace, ifaceevents.EventAddrAdded, events.AsString(f.onEvent))
	unsubAddrRemoved := bus.Subscribe(ifaceevents.Namespace, ifaceevents.EventAddrRemoved, events.AsString(f.onEvent))
	f.drop = func() {
		unsubCreated()
		unsubUp()
		unsubAddrAdded()
		unsubAddrRemoved()
	}
	go f.run()
	return f
}

// Stop unsubscribes from interface events and ends the worker and any pending
// retry timer. It does not wait for a reapply in progress, so an owner may
// call it under a lock that reapply also takes. Idempotent.
func (f *natEventFollower) Stop() {
	if f == nil {
		return
	}
	f.once.Do(func() {
		if f.drop != nil {
			f.drop()
		}
		close(f.stop)
	})
}

// Wait blocks until the worker goroutine has exited. The caller MUST have
// called Stop and MUST NOT hold a lock that reapply takes.
func (f *natEventFollower) Wait() {
	if f == nil {
		return
	}
	<-f.done
}

// notifyApplied records that a firewall apply succeeded (whether from a commit,
// a VPP restart, or a NAT reapply) so any armed 30-second retry timer stops.
func (f *natEventFollower) notifyApplied() {
	if f == nil {
		return
	}
	f.appliedGen.Add(1)
	nonBlockingSignal(f.applied)
}

func (f *natEventFollower) onEvent(data string) {
	var payload ifaceEventNamePayload
	if err := json.Unmarshal([]byte(data), &payload); err != nil {
		return
	}
	if payload.Name == "" {
		return
	}
	req, needed := f.classify(payload.Name)
	if !needed {
		return
	}
	f.pendingMu.Lock()
	if !f.hasPending || req.kind == natReapplyOutside || f.pending.kind != natReapplyOutside {
		f.pending = req
		f.hasPending = true
	}
	f.pendingMu.Unlock()
	nonBlockingSignal(f.wake)
}

func (f *natEventFollower) classify(ifaceName string) (natReapplyRequest, bool) {
	outsides, hasStale := f.lookup()
	if slices.Contains(outsides, ifaceName) {
		return natReapplyRequest{kind: natReapplyOutside, ifaceName: ifaceName}, true
	}
	if hasStale {
		return natReapplyRequest{kind: natReapplyStaleRecord, ifaceName: ifaceName}, true
	}
	return natReapplyRequest{}, false
}

func (f *natEventFollower) takePending() (natReapplyRequest, bool) {
	f.pendingMu.Lock()
	defer f.pendingMu.Unlock()
	if !f.hasPending {
		return natReapplyRequest{}, false
	}
	req := f.pending
	f.pending = natReapplyRequest{}
	f.hasPending = false
	return req, true
}

// run is the single long-lived worker goroutine. It runs until f.stop is closed.
func (f *natEventFollower) run() {
	defer close(f.done)

	var (
		retryTimer natTimer
		retryCh    <-chan time.Time
		retryReq   natReapplyRequest
		retryGen   uint64
		hasRetry   bool
	)
	stopRetry := func() {
		if retryTimer != nil {
			retryTimer.Stop()
			retryTimer = nil
		}
		retryCh = nil
		hasRetry = false
	}
	defer stopRetry()

	for {
		select {
		case <-f.stop:
			return
		case <-f.applied:
			if hasRetry && f.appliedGen.Load() == retryGen {
				continue
			}
			stopRetry()
		case <-f.wake:
			if f.isStopped() {
				return
			}
			req, ok := f.takePending()
			if !ok {
				continue
			}
			resolved, needed := f.classify(req.ifaceName)
			if !needed {
				continue
			}
			stopRetry()
			if gen, shouldRetry := f.attemptReapply(resolved); shouldRetry {
				retryReq = resolved
				retryGen = gen
				hasRetry = true
				retryTimer = f.newTimer(f.retryInterval)
				retryCh = retryTimer.C()
			}
		case <-retryCh:
			retryTimer = nil
			retryCh = nil
			if f.isStopped() {
				return
			}
			if !hasRetry {
				continue
			}
			if f.appliedGen.Load() != retryGen {
				hasRetry = false
				continue
			}
			resolved, needed := f.classify(retryReq.ifaceName)
			if !needed {
				hasRetry = false
				continue
			}
			if gen, shouldRetry := f.attemptReapply(resolved); shouldRetry {
				retryReq = resolved
				retryGen = gen
				retryTimer = f.newTimer(f.retryInterval)
				retryCh = retryTimer.C()
			} else {
				hasRetry = false
			}
		}
	}
}

func (f *natEventFollower) isStopped() bool {
	select {
	case <-f.stop:
		return true
	default:
		return false
	}
}

// attemptReapply runs one reapply attempt and returns (appliedGen, true) when
// a 30-second retry should be armed.
func (f *natEventFollower) attemptReapply(req natReapplyRequest) (uint64, bool) {
	genBefore := f.appliedGen.Load()
	named := req
	if f.configured != nil {
		named.ifaceName = f.configured(req.ifaceName)
	}
	err := f.reapply(named.cause())
	if err == nil {
		return 0, false
	}
	if f.appliedGen.Load() != genBefore {
		return 0, false
	}
	if f.isStopped() {
		return 0, false
	}
	return genBefore, true
}

func nonBlockingSignal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (r natReapplyRequest) cause() firewall.ReapplyCause {
	return firewall.ReapplyCause{
		ReportFailure: func(err error) firewall.ReapplyFinding {
			msg := natReapplyMessage(r.kind, r.ifaceName, err)
			fix := natReapplyFix(err)
			logger().Error(msg, "interface", r.ifaceName, "error", err,
				"code", codeDoctorFirewallVPPNATReapply, "fix", fix)
			report.RaiseWarningFix(reportSourceFirewall, codeDoctorFirewallVPPNATReapply,
				r.ifaceName, report.FitMessage(msg), fix)
			return firewall.ReapplyFinding{
				Source:  reportSourceFirewall,
				Code:    codeDoctorFirewallVPPNATReapply,
				Subject: r.ifaceName,
			}
		},
	}
}

func natReapplyMessage(kind natReapplyKind, ifaceName string, err error) string {
	var tb textbuf.Buffer
	switch kind {
	case natReapplyOutside:
		return tb.Str("NAT reapply after interface ").Str(ifaceName).
			Str(" appeared failed, so traffic leaving by ").Str(ifaceName).
			Str(" is not translated; Ze tries again every 30 seconds: ").Err(err).String()
	case natReapplyStaleRecord:
		return tb.Str("NAT reapply after interface ").Str(ifaceName).
			Str(" appeared failed, so the NAT pool can hold an address of ").Str(ifaceName).
			Str("; Ze tries again every 30 seconds: ").Err(err).String()
	case natReapplyUnspecified:
		panic("BUG: firewallvpp: natReapplyMessage called with unspecified reapply kind")
	default:
		panic("BUG: firewallvpp: natReapplyMessage called with unknown reapply kind")
	}
}

// natReapplyFix extracts the operator fix carried by err when one fits the
// report bus, and otherwise falls back to natReapplyFallbackFix. It unwraps
// past sdk.ErrRunningConfigLost so a failed undo never surfaces a daemon or
// plugin restart paragraph in doctor-firewall-vpp-nat-reapply (AC-26).
func natReapplyFix(err error) string {
	opErr, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		return natReapplyFallbackFix
	}
	if errors.Is(err, sdk.ErrRunningConfigLost) {
		if inner, hasInner := errors.AsType[*opererr.Error](opErr.Unwrap()); hasInner {
			if fix := fitReapplyFix(inner.Fix()); fix != "" {
				return fix
			}
		}
		return natReapplyFallbackFix
	}
	if fix := fitReapplyFix(opErr.Fix()); fix != "" {
		return fix
	}
	return natReapplyFallbackFix
}

func fitReapplyFix(raw string) string {
	fix := strings.TrimSpace(raw)
	if fix == "" {
		return ""
	}
	if strings.Contains(fix, "\n") {
		return ""
	}
	if len(fix) > report.FixMax {
		return ""
	}
	return fix
}

// natEventState returns the current outside interfaces, under their configured names and
// under those of VPP, and the stale record flag for natEventFollower. Safe for concurrent use.
func (b *backend) natEventState() (outsides []string, hasStale bool) {
	b.natStateMu.Lock()
	defer b.natStateMu.Unlock()
	outsides = slices.Clone(b.outsideIfaceNames)
	for device := range b.outsideDevices {
		outsides = append(outsides, device)
	}
	return outsides, b.hasStaleInterfaceRecord
}

// setOutsideDevices records what VPP calls each outside interface of plan.
func (b *backend) setOutsideDevices(plan natPlan) {
	devices := make(map[string]string, len(plan.Instances))
	for i := range plan.Instances {
		instance := &plan.Instances[i]
		if instance.OutsideDevice == "" {
			continue
		}
		if instance.OutsideDevice != instance.OutsideInterface {
			devices[instance.OutsideDevice] = instance.OutsideInterface
		}
	}
	b.natStateMu.Lock()
	b.outsideDevices = devices
	b.natStateMu.Unlock()
}

// configuredOutside answers the configured name of an outside interface that VPP calls device,
// and device itself for every other interface. Safe for concurrent use.
func (b *backend) configuredOutside(device string) string {
	b.natStateMu.Lock()
	defer b.natStateMu.Unlock()
	if name, ok := b.outsideDevices[device]; ok {
		return name
	}
	return device
}

// setNATState updates the backend's NAT interface-event state and synchronizes
// the doctor-firewall-vpp-nat-pending report-bus findings.
func (b *backend) setNATState(outsides, pending []string, hasStale bool) {
	b.natStateMu.Lock()
	prevPending := slices.Clone(b.pendingOutsideIfaces)
	b.outsideIfaceNames = slices.Clone(outsides)
	b.pendingOutsideIfaces = slices.Clone(pending)
	b.hasStaleInterfaceRecord = hasStale
	b.natStateMu.Unlock()

	for _, prev := range prevPending {
		if !slices.Contains(pending, prev) {
			report.ClearWarning(reportSourceFirewall, codeDoctorFirewallVPPNATPending, prev)
		}
	}
	for _, p := range pending {
		var msg, fix textbuf.Buffer
		msg.Str("VPP NAT outside interface ").Str(p).
			Str(" does not exist in VPP yet, so NAT is inactive until it appears")
		fix.Str("create interface ").Str(p).
			Str(" or change output-interface in the NAT term, then commit")
		msgText := msg.String()
		fixText := fix.String()
		if !slices.Contains(prevPending, p) {
			logger().Warn(msgText, "interface", p,
				"code", codeDoctorFirewallVPPNATPending, "fix", fixText)
		}
		report.RaiseWarningFix(reportSourceFirewall, codeDoctorFirewallVPPNATPending,
			p, report.FitMessage(msgText), fixText)
	}
}

// clearPendingNATFinding removes all active doctor-firewall-vpp-nat-pending
// findings owned by this backend on teardown.
func (b *backend) clearPendingNATFinding() {
	b.natStateMu.Lock()
	prevPending := slices.Clone(b.pendingOutsideIfaces)
	b.pendingOutsideIfaces = nil
	b.natStateMu.Unlock()
	for _, prev := range prevPending {
		report.ClearWarning(reportSourceFirewall, codeDoctorFirewallVPPNATPending, prev)
	}
}
