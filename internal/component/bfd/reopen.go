// Design: docs/architecture/bfd.md -- a loop follows the VRF device of its instance
// Related: bfd.go -- runtimeState, whose loops get their sockets here
// Related: register.go -- eventBus, the bus the follower listens on
// Related: problems.go -- the reports that go with the Warn lines

package bfd

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/engine"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/pkg/ze"
)

// reopenRetryMax is the longest time between two tries to open the sockets of a loop.
const reopenRetryMax = vrffollow.FollowRetryMax

// instanceLoopCode is the doctor code of a loop of a named network instance that
// is not on the VRF device of that instance.
const instanceLoopCode = "doctor-bfd-instance-loop"

// errNoInstanceDevice says that a loop has no socket because the VRF device of its
// network instance does not exist.
var errNoInstanceDevice = errors.New("the VRF device of the network instance does not exist")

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

// reportUnclosed raises and logs that a socket of key on its old VRF device did not close.
func (r *runtimeState) reportUnclosed(key loopKey, cause error) {
	raiseErr := r.raiseInstanceEvent(instanceLoopCode, instanceSubject(key),
		"BFD could not close the sockets on the old VRF device of a network instance, so one can stay open: "+cause.Error(),
		showBFDCommand)
	logger().Warn("bfd could not close the sockets on the old VRF device of a network instance",
		"code", instanceLoopCode, keyNetworkInstance, key.vrf, "mode", key.mode.String(), "err", cause,
		"fix", showBFDCommand, issuequeue.Outcome(raiseErr))
}

// instanceIndex answers the index of the VRF device a loop of key is about to
// be bound to. It is 0 for the default instance, which has no such device, and
// for a device that does not exist.
func (r *runtimeState) instanceIndex(key loopKey) (int, error) {
	if key.vrf == api.DefaultVRF {
		return 0, nil
	}
	indexes, err := r.linkIndexes()
	if err != nil {
		return 0, err
	}
	return indexes[key.vrf], nil
}

// followInstances registers each loop of instanceLoopKeys with the follower, and
// withdraws every other one. It does nothing before startReopener, which calls it.
// The caller MUST hold runtimeStateGuard.
func (r *runtimeState) followInstances() {
	follower := r.follower.Load()
	if follower == nil {
		return
	}
	keys := r.instanceLoopKeys()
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
		r.followed[key] = follower.Register(key.vrf, func(index int) error {
			runtimeStateGuard.Lock()
			defer runtimeStateGuard.Unlock()
			return r.openOnDevice(key, index)
		})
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

// openOnDevice puts the sockets of the loop of key on the VRF device with index, when they
// are not there already. An index of 0 says that the device does not exist: the sockets are
// closed, and the look that finds the device opens new ones. After an error the loop has no
// socket, and the follower tries again. A loop with no session left is stopped.
//
// The loop and its sessions stay the same, so each client, of the config or of a protocol,
// keeps its handle and its subscription. The peer sees the discriminator it knows, and the
// next sequence number of an authenticated session follows the last one.
//
// The caller MUST hold runtimeStateGuard.
func (r *runtimeState) openOnDevice(key loopKey, index int) error {
	loop, runs := r.loops[key]
	// refuse-by-default: guards followInstances -- a look that had started can call once more after the loop ended
	if !runs {
		return nil
	}
	defer r.settleWaitingInstances()
	if !loop.HasSessions() {
		r.dropInstanceLoop(loop, key)
		return nil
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
	if err := r.openSockets(loop, key, key.vrf); err != nil {
		return fmt.Errorf("bfd: open the %s sockets of network instance %s: %w", key.mode, key.vrf, err)
	}
	r.loopIndexes[key] = index
	logger().Info("bfd sockets opened on the VRF device of their network instance",
		keyNetworkInstance, key.vrf, "mode", key.mode.String(), "index", index)
	return nil
}

// dropInstanceLoop stops loop, which runs key and has no session, and forgets it. The caller
// MUST hold runtimeStateGuard: no client can ask for a session of it meanwhile.
func (r *runtimeState) dropInstanceLoop(loop *engine.Loop, key loopKey) {
	if err := loop.Stop(); err != nil {
		r.reportUnclosed(key, err)
	}
	delete(r.loops, key)
	delete(r.loopDevices, key)
	delete(r.loopIndexes, key)
	r.followInstances()
	logger().Info("bfd loop ended with its last session", keyNetworkInstance, key.vrf, "mode", key.mode.String())
}

// instanceLoopKeys answers, in a fixed order, the loops of the named network instances.
func (r *runtimeState) instanceLoopKeys() []loopKey {
	var keys []loopKey
	for key := range r.loops {
		if key.vrf != api.DefaultVRF {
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
	logger().Warn("bfd compares every VRF device, because it cannot tell which link changed",
		"code", diagnostic.CodeDoctorInternalDefect, "err", cause, "fix", showErrorsCommand,
		issuequeue.Outcome(raiseErr))
}

// startReopener starts the follower that closes the sockets of a loop when the VRF device of
// its instance is deleted, and opens new ones when the device is back. With no event bus, which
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
	r.followInstances()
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
	// The last client of a named instance can release its session after the look failed.
	if !r.hasInstanceClient() {
		r.clearFailedLook()
		return
	}
	r.reportFailedLook(err, now)
}
