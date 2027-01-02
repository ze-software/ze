// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- the firewall after a VPP restart, PPPoE wake, and 30-second retry
// Related: backend_linux.go -- newBackend and Close own the follower
// Related: link_hold_linux.go -- OnLinkHoldApplyOutcome drives the 30-second retry state
// Related: nat_events_linux.go -- natTimer abstraction shared for deterministic retry tests

//go:build linux

package firewallvpp

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/component/vpp/incarnation"
	"github.com/ze-software/ze/pkg/ze"
)

// backendName is the name register.go gives this backend.
const backendName = "vpp"

// reapplyRetryInterval is the wait before an unanswered firewall pass or link
// raise tries again while non-open-commit VPP links wait (Rule 1a, matching
// FlowSpec's 30-second retry).
const reapplyRetryInterval = 30 * time.Second

// noConnection is the connection generation while VPP is not connected. The connector
// counts up before it publishes a connection, so no connection has it.
const noConnection uint64 = 0

// codeProcessUnidentified is the diagnostic code the VPP interface backend
// (internal/plugins/iface/vpp/register_doctor_codes.go) registers and raises
// for the same fact.
const codeProcessUnidentified = "doctor-vpp-process-unidentified"

var activeFirewallVPP atomic.Pointer[backend]

func checkFirewallVPPRecovery(_ context.Context) (bool, string) {
	b := activeFirewallVPP.Load()
	if b == nil {
		return false, ""
	}
	if !b.hasUnansweredApply() {
		return false, ""
	}
	return true, "firewall apply unanswered"
}

func (b *backend) setUnansweredApply(pending bool) {
	if b == nil {
		return
	}
	b.unansweredApply.Store(pending)
}

func (b *backend) hasUnansweredApply() bool {
	if b == nil {
		return false
	}
	return b.unansweredApply.Load()
}

// forgetRestartedProcess drops what the backend knew about the rate limits when
// source is connected to another VPP process than the one it programmed: that
// process numbers policers and classify tables from the start again. A
// connection that broke and came back to the same process keeps it all. Called
// with b.mu held.
//
// When the process cannot be identified the limits are forgotten too. The apply
// goes on, because it then asks VPP which limits it holds.
func (b *backend) forgetRestartedProcess(source incarnation.Source) {
	if b.process.Same(source) {
		return
	}
	b.limits = nil
	b.setOrphanNATMappings(nil)
	if err := b.process.Record(source); err != nil {
		logger().Warn("firewall-vpp: the VPP process cannot be identified, so the next apply rebuilds every rate limit",
			"code", codeProcessUnidentified, "err", err, "fix", "ze show doctor")
	}
}

// restoredFollower runs one long-lived worker goroutine that reapplies the VPP
// firewall when:
//  1. the interface component signals that dataplane interfaces are restored
//     (iface.FollowDataplaneRestored),
//  2. LinkHold signals that a non-commit link such as a PPPoE subscriber
//     session began waiting (coalesced so concurrent sessions share one apply),
//  3. a 30-second retry timer fires after any pass or link raise ended with no
//     answer while non-open-commit links wait and VPP stays connected.
//
// It also remembers for which connection the interfaces were restored (settled), so that
// nobody takes an interface that is about to be made again for one that is gone.
//
// Lifecycle: followRestoredInterfaces or newRestoredFollower starts the worker;
// the owner MUST call Stop on teardown (and MAY call Wait when holding no lock
// that reapply takes). Safe for concurrent use.
type restoredFollower struct {
	hold          *vppcomp.LinkHold
	isConnected   func() bool
	reapply       func() error
	retryInterval time.Duration
	newTimer      func(time.Duration) natTimer
	generation    func() uint64 // The connection to VPP now, and noConnection without one.

	restoredFor atomic.Uint64 // The connection whose restored interfaces got the firewall.

	wake     chan struct{}
	holdWake <-chan struct{}

	outcomeMu   sync.Mutex
	wantRetry   bool
	outcomeSeq  uint64
	outcomeWake chan struct{}

	restoredSub *iface.RestoreFollower
	unsubWake   func()

	stop chan struct{}
	done chan struct{}
	once sync.Once
}

// followRestoredInterfaces starts a restoredFollower attached to the process
// EventBus and hold, returning nil when no EventBus exists (as in bare unit
// tests).
func followRestoredInterfaces(hold *vppcomp.LinkHold, isConnected func() bool, generation func() uint64) *restoredFollower {
	bus := registry.GetEventBus()
	if bus == nil {
		return nil
	}
	return newRestoredFollower(
		bus,
		hold,
		isConnected,
		func() error {
			return firewall.ReapplyBackend(backendName)
		},
		reapplyRetryInterval,
		newRealNATTimer,
		generation,
	)
}

// newRestoredFollower creates and starts a restoredFollower with explicit
// dependencies for production and deterministic unit testing. reapply MUST NOT
// be nil. bus, hold and generation MAY be nil in focused tests. The caller MUST
// call Stop when done.
func newRestoredFollower(
	bus ze.EventBus,
	hold *vppcomp.LinkHold,
	isConnected func() bool,
	reapply func() error,
	retryInterval time.Duration,
	newTimer func(time.Duration) natTimer,
	generation func() uint64,
) *restoredFollower {
	if newTimer == nil {
		newTimer = newRealNATTimer
	}
	if retryInterval <= 0 {
		retryInterval = reapplyRetryInterval
	}
	if generation == nil {
		generation = func() uint64 { return noConnection }
	}
	f := &restoredFollower{
		hold:          hold,
		isConnected:   isConnected,
		reapply:       reapply,
		retryInterval: retryInterval,
		newTimer:      newTimer,
		generation:    generation,
		wake:          make(chan struct{}, 1),
		outcomeWake:   make(chan struct{}, 1),
		stop:          make(chan struct{}),
		done:          make(chan struct{}),
	}
	// A backend that loads while VPP is connected hears of no restore for this
	// connection: the interfaces were made before it.
	f.restoredFor.Store(generation())
	if hold != nil {
		f.holdWake, f.unsubWake = hold.SubscribeWake()
	}
	if bus != nil {
		f.restoredSub = iface.FollowDataplaneRestored(bus, func() {
			nonBlockingSignal(f.wake)
		})
	}
	go f.run()
	return f
}

// Stop unsubscribes from restored and LinkHold wake signals and ends the worker
// and any active retry timer. It does not wait for a reapply in progress, so
// an owner may call it under a lock that reapply also takes. Idempotent.
func (f *restoredFollower) Stop() {
	if f == nil {
		return
	}
	f.once.Do(func() {
		if f.restoredSub != nil {
			f.restoredSub.Stop()
		}
		if f.unsubWake != nil {
			f.unsubWake()
		}
		close(f.stop)
	})
}

// Wait blocks until the worker goroutine (and its restored relay, if any) has
// exited. The caller MUST have called Stop and MUST NOT hold a lock that
// reapply takes.
func (f *restoredFollower) Wait() {
	if f == nil {
		return
	}
	<-f.done
	if f.restoredSub != nil {
		f.restoredSub.Wait()
	}
}

// notifyOutcome records whether the just-finished pass should arm a 30-second
// retry (true) or stop any armed retry (false). Safe to call from inside
// reconcileMu or from inside f.reapply itself without blocking.
func (f *restoredFollower) notifyOutcome(shouldRetry bool) {
	if f == nil {
		return
	}
	f.outcomeMu.Lock()
	f.wantRetry = shouldRetry
	f.outcomeSeq++
	f.outcomeMu.Unlock()
	nonBlockingSignal(f.outcomeWake)
}

func (f *restoredFollower) isStopped() bool {
	select {
	case <-f.stop:
		return true
	default:
		return false
	}
}

// settled reports whether VPP is connected and the firewall was applied after the interfaces
// of this connection were restored. The apply can have failed: the interfaces are there then.
func (f *restoredFollower) settled() bool {
	now := f.generation()
	if now == noConnection {
		return false
	}
	return now == f.restoredFor.Load()
}

func (f *restoredFollower) hasWaitingLinks() bool {
	if f.hold == nil {
		return false
	}
	return f.hold.HasWaitingLinks(true)
}

func (f *restoredFollower) canRetry() bool {
	if !f.hasWaitingLinks() {
		return false
	}
	if f.isConnected == nil {
		return false
	}
	return f.isConnected()
}

func (f *restoredFollower) runReapply() {
	if err := f.reapply(); err != nil {
		// applyPass logged and raised any finding with its fix.
		return
	}
	logger().Debug("firewall-vpp: firewall applied again after a VPP reconnect, adoption, or link-hold wake")
}

// run is the single long-lived worker goroutine. It runs until f.stop is closed.
func (f *restoredFollower) run() {
	defer close(f.done)

	var (
		armedSeq   uint64
		retryTimer natTimer
		retryCh    <-chan time.Time
	)
	stopRetry := func() {
		if retryTimer != nil {
			retryTimer.Stop()
			retryTimer = nil
		}
		retryCh = nil
	}
	defer stopRetry()

	syncRetryTimer := func() {
		f.outcomeMu.Lock()
		want := f.wantRetry
		seq := f.outcomeSeq
		f.outcomeMu.Unlock()
		if seq == armedSeq {
			return
		}
		armedSeq = seq
		stopRetry()
		if !want {
			return
		}
		if f.isStopped() {
			return
		}
		if !f.canRetry() {
			return
		}
		retryTimer = f.newTimer(f.retryInterval)
		retryCh = retryTimer.C()
	}

	for {
		select {
		case <-f.stop:
			return
		case <-f.outcomeWake:
			syncRetryTimer()
		case <-f.wake:
			if f.isStopped() {
				return
			}
			stopRetry()
			// Read before the apply: a connection that comes during it has a restore of
			// its own.
			restoredFor := f.generation()
			f.runReapply()
			f.restoredFor.Store(restoredFor)
			syncRetryTimer()
		case <-f.holdWake:
			if f.isStopped() {
				return
			}
			if !f.canRetry() {
				continue
			}
			stopRetry()
			f.runReapply()
			syncRetryTimer()
		case <-retryCh:
			retryTimer = nil
			retryCh = nil
			if f.isStopped() {
				return
			}
			f.outcomeMu.Lock()
			want := f.wantRetry
			seq := f.outcomeSeq
			f.outcomeMu.Unlock()
			if seq != armedSeq {
				syncRetryTimer()
				continue
			}
			if !want {
				continue
			}
			if !f.canRetry() {
				continue
			}
			f.runReapply()
			syncRetryTimer()
		}
	}
}
