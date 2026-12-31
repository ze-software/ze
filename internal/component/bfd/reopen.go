// Design: docs/architecture/bfd.md -- a loop follows the device its sockets are bound to
// Related: bfd.go -- runtimeState, whose loops get their sockets here
// Related: register.go -- eventBus, the bus the follower listens on
// Related: problems.go -- the reports that go with the Warn lines

package bfd

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/engine"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	ifcomp "github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/pkg/ze"
)

// reopenRetryMax is the longest time between two tries to open the sockets of a loop.
const reopenRetryMax = vrffollow.FollowRetryMax

// instanceLoopCode is the doctor code of a loop that is not on its device: the VRF device
// of a named network instance, or the interface that a loop of the default one is bound to.
const instanceLoopCode = "doctor-bfd-instance-loop"

// errNoLoopDevice says that a loop has no socket because its device does not exist.
var errNoLoopDevice = errors.New("the device that the BFD sockets are bound to does not exist")

// daemonBus answers the event bus of the daemon, nil in a process of its own.
func daemonBus() ze.EventBus {
	if stored := eventBus.Load(); stored != nil {
		return *stored
	}
	return nil
}

// udpSockets is runtimeState.newSockets on a running router: the UDP sockets of key,
// not started. The transports raise through the report queue of r.
func (r *runtimeState) udpSockets(key loopKey, device string, bindV6 bool) (control, echo transport.Transport) {
	control = newTransport(key.mode, key.vrf, device, bindV6)
	if key.mode == api.SingleHop {
		echo = newEchoTransport(key.vrf, device)
	}
	for _, opened := range []transport.Transport{control, echo} {
		if reporting, ok := opened.(reportingTransport); ok {
			reporting.SetIssueReporter(r.issues)
		}
	}
	return control, echo
}

// bindsV6 reports whether a loop has an IPv6 socket too.
func (r *runtimeState) bindsV6() bool { return r.cfg != nil && r.cfg.bindV6 }

// openSockets opens the sockets of key on device for loop, which MUST have none. After an
// error the loop has none.
func (r *runtimeState) openSockets(loop *engine.Loop, key loopKey, device string) error {
	control, echo := r.newSockets(key, device, r.bindsV6())
	return loop.OpenSockets(control, echo)
}

// closeSockets closes the sockets of loop, which runs key. A socket that does not close is
// raised and logged: the loop does not use it any more. The caller MUST hold
// runtimeStateGuard.
func (r *runtimeState) closeSockets(loop *engine.Loop, key loopKey) {
	if err := loop.CloseSockets(); err != nil {
		r.reportUnclosed(key, err)
	}
}

// reportUnclosed raises and logs that a socket of key on its old device did not close.
func (r *runtimeState) reportUnclosed(key loopKey, cause error) {
	device := r.deviceName(key)
	raiseErr := r.raiseLoopEvent(instanceLoopCode, loopSubject(key),
		"BFD could not close its sockets on the old "+device+", so one can stay open: "+cause.Error(),
		showBFDCommand)
	logger().Warn("bfd could not close the sockets of a network instance on their old device",
		"code", instanceLoopCode, keyNetworkInstance, key.vrf, "mode", key.mode.String(), "device", device, "err", cause,
		"fix", showBFDCommand, issuequeue.Outcome(raiseErr))
}

// deviceName names the device of key, a loop of boundLoopKeys, to an operator.
func (r *runtimeState) deviceName(key loopKey) string {
	if key.vrf == api.DefaultVRF {
		return "interface " + r.loopDevices[key]
	}
	return "VRF device " + r.loopDevices[key]
}

// deviceIndex answers the index of the device a loop is about to be bound to. It is 0
// for an empty name, which binds the loop to no device, and for a device that does not
// exist.
func (r *runtimeState) deviceIndex(device string) (int, error) {
	if device == "" {
		return 0, nil
	}
	indexes, err := r.linkIndexes()
	if err != nil {
		return 0, err
	}
	return indexes[device], nil
}

// followDevices registers the device of each loop of boundLoopKeys with the follower, and
// withdraws every other one. It does nothing before startReopener, which calls it.
// The caller MUST hold runtimeStateGuard.
func (r *runtimeState) followDevices() {
	follower := r.follower.Load()
	if follower == nil {
		return
	}
	keys := r.boundLoopKeys()
	for key, withdraw := range r.followed {
		if !slices.Contains(keys, key) {
			withdraw()
			delete(r.followed, key)
		}
	}
	for _, key := range keys {
		if _, follows := r.followed[key]; follows {
			continue
		}
		device := r.loopDevices[key]
		withdrawFollower := follower.Register(device, func(index int) error {
			runtimeStateGuard.Lock()
			defer runtimeStateGuard.Unlock()
			return r.openOnDevice(key, index)
		})
		if r.subscribeLink == nil {
			r.followed[key] = withdrawFollower
			continue
		}
		linkCh, cancelSub := r.subscribeLink(device)
		var wg sync.WaitGroup
		wg.Go(func() {
			for ev := range linkCh {
				switch ev.Kind {
				case ifcomp.LinkAppeared, ifcomp.LinkUp:
					r.askLook()
				case ifcomp.LinkDown:
					// Link-down arrives via EventBus or next LinkUp/vpp/reconnected; no poll needed here.
				}
			}
		})
		r.followed[key] = func() {
			withdrawFollower()
			cancelSub()
			wg.Wait()
		}
	}
}

// askLook asks the follower for a look. A loop calls it when its last session is removed
// (engine.Loop.SetWhenEmpty), and that look ends the loop (openOnDevice). It takes no lock and
// never waits. Before startReopener there is no follower, and its first look does the same.
func (r *runtimeState) askLook() {
	if follower := r.follower.Load(); follower != nil {
		follower.Look()
	}
}

// openOnDevice puts the sockets of the loop of key on its device, which has index now, when
// they are not there already. An index of 0 says that the device does not exist: the sockets
// are closed, and the look that finds the device opens new ones. After an error the loop has
// no socket, and the follower tries again. The Control and the Echo socket change together.
//
// A loop of a named network instance with no session left is stopped. A loop of the default
// instance stays, with the device it has, until BFD stops.
//
// The loop and its sessions stay the same, so each client, of the config or of a protocol,
// keeps its handle and its subscription. The peer sees the discriminator it knows, and the
// next sequence number of an authenticated session follows the last one.
//
// The caller MUST hold runtimeStateGuard.
func (r *runtimeState) openOnDevice(key loopKey, index int) error {
	loop, runs := r.loops[key]
	// refuse-by-default: guards followDevices -- a look that had started can call once more after the loop ended
	if !runs {
		return nil
	}
	defer r.settleWaitingLoops()
	if key.vrf != api.DefaultVRF {
		if !loop.HasSessions() {
			r.dropInstanceLoop(loop, key)
			return nil
		}
	}
	if at, opened := r.loopIndexes[key]; opened && at == index {
		return nil
	}

	r.closeSockets(loop, key)
	if index == 0 {
		r.loopIndexes[key] = 0
		return nil
	}
	// With no entry, the next look opens the sockets again.
	delete(r.loopIndexes, key)
	if err := r.openSockets(loop, key, r.loopDevices[key]); err != nil {
		return fmt.Errorf("bfd: open the %s sockets of network instance %s on %s: %w", key.mode, key.vrf, r.deviceName(key), err)
	}
	r.loopIndexes[key] = index
	logger().Info("bfd sockets opened on their device",
		keyNetworkInstance, key.vrf, "mode", key.mode.String(), "device", r.loopDevices[key], "index", index)
	return nil
}

// dropInstanceLoop stops loop, which runs key in a named instance and has no session, and
// forgets it. The caller MUST hold runtimeStateGuard: no client can ask for a session of
// it meanwhile.
func (r *runtimeState) dropInstanceLoop(loop *engine.Loop, key loopKey) {
	r.stopAndForgetLoop(loop, key, "bfd loop ended with its last session")
}

// retireInstanceLoop stops loop ahead of Zone 2 VRF teardown and withdraws its
// vrffollow registration. The caller MUST hold runtimeStateGuard.
func (r *runtimeState) retireInstanceLoop(loop *engine.Loop, key loopKey) {
	r.stopAndForgetLoop(loop, key, "bfd loop retired before network-instance teardown")
}

func (r *runtimeState) stopAndForgetLoop(loop *engine.Loop, key loopKey, reason string) {
	if err := loop.Stop(); err != nil {
		r.reportUnclosed(key, err)
	}
	delete(r.loops, key)
	delete(r.loopDevices, key)
	delete(r.loopIndexes, key)
	r.followDevices()
	logger().Info(reason, keyNetworkInstance, key.vrf, "mode", key.mode.String())
}

// boundLoopKeys answers, in a fixed order, the loops whose sockets are bound to a device:
// each loop of a named network instance, and the single-hop loop of the default one when
// it was made for sessions that all name one interface (resolveLoopDevices).
func (r *runtimeState) boundLoopKeys() []loopKey {
	var keys []loopKey
	for key := range r.loops {
		if r.loopDevices[key] != "" {
			keys = append(keys, key)
		}
	}
	slices.SortFunc(keys, func(a, b loopKey) int {
		return cmp.Or(cmp.Compare(a.vrf, b.vrf), cmp.Compare(a.mode, b.mode))
	})
	return keys
}

// unreadLinkEvent logs and raises that the payload of an interface event could not be read.
func (r *runtimeState) unreadLinkEvent(cause error) {
	raiseErr := r.raiseUnreadLinkEvent(cause)
	logger().Warn("bfd compares the device of every loop, because it cannot tell which link changed",
		"code", diagnostic.CodeDoctorInternalDefect, "err", cause, "fix", showErrorsCommand,
		issuequeue.Outcome(raiseErr))
}

// startReopener starts the follower that closes the sockets of a loop when the device they are
// bound to is deleted, and opens new ones when the device is back. With no event bus, which
// is so in a process of its own, the follower looks on clk alone. The answer ends the follower
// and waits for it. The caller MUST call it once, without runtimeStateGuard held.
func (r *runtimeState) startReopener(bus ze.EventBus, clk clock.Clock) (stop func()) {
	follower := vrffollow.NewFollower(vrffollow.FollowerInputs{
		Bus:    bus,
		Clock:  clk,
		Links:  r.linkIndexes,
		Looked: func(err error) { r.reportLook(err, clk.Now()) },
		Unread: r.unreadLinkEvent,
	})
	runtimeStateGuard.Lock()
	r.follower.Store(follower)
	r.followDevices()
	runtimeStateGuard.Unlock()
	return follower.Start()
}

// reportLook reports the outcome of one look of the follower.
func (r *runtimeState) reportLook(err error, now time.Time) {
	runtimeStateGuard.Lock()
	defer runtimeStateGuard.Unlock()
	if err == nil {
		r.clearFailedLook()
		return
	}
	// The last client of a bound loop can release its session after the look failed.
	if !r.hasBoundClient() {
		r.clearFailedLook()
		return
	}
	r.reportFailedLook(err, now)
}
