// Design: docs/architecture/bfd.md -- a loop follows the VRF device of its instance
// Related: bfd.go -- runtimeState, whose loops this file opens again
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

// reopenRetryMax is the longest time between two tries to open a loop again.
const reopenRetryMax = vrffollow.FollowRetryMax

// instanceLoopCode is the doctor code of a loop of a named network instance that
// is not on the VRF device of that instance.
const instanceLoopCode = "doctor-bfd-instance-loop"

// errNoInstanceDevice says that a loop could not be opened because the VRF device
// of its network instance does not exist.
var errNoInstanceDevice = errors.New("the VRF device of the network instance does not exist")

// daemonBus answers the event bus of the daemon, nil in a process of its own.
func daemonBus() ze.EventBus {
	if stored := eventBus.Load(); stored != nil {
		return *stored
	}
	return nil
}

// udpLoop is runtimeState.newLoop on a running router: a loop over the UDP
// sockets of key, not started. The transports raise through the report queue of r.
func (r *runtimeState) udpLoop(key loopKey, device string, bindV6 bool) *engine.Loop {
	tr := newTransport(key.mode, key.vrf, device, bindV6)
	var echoTr transport.Transport
	if key.mode == api.SingleHop {
		echoTr = newEchoTransport(key.vrf, device)
	}
	for _, opened := range []transport.Transport{tr, echoTr} {
		if reporting, ok := opened.(reportingTransport); ok {
			reporting.SetIssueReporter(r.issues)
		}
	}
	return engine.NewLoopWithEcho(tr, echoTr, clock.RealClock{})
}

// instanceIndex answers the index of the VRF device a loop of key is about to
// be bound to. It is 0 for the default instance, which has no such device, and
// for a device that does not exist, which the bind then refuses.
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

// awaitInstanceDevice keeps the pinned session of key, whose VRF device does not
// exist, for the follower. The first look that finds the device opens it
// (openOnDevice). The caller MUST hold runtimeStateGuard.
func (r *runtimeState) awaitInstanceDevice(key api.Key, request pinnedRequest, cause error) {
	r.pinnedRequests[key] = request
	raiseErr := r.raiseWaitingInstance(loopKey{vrf: key.VRF, mode: key.Mode}, cause)
	logger().Warn("bfd session waits for the VRF device of its network instance",
		"code", instanceLoopCode, "peer", key.Peer.String(), "mode", key.Mode.String(), keyNetworkInstance, key.VRF,
		"err", cause,
		"effect", "this BFD session is down until the device exists",
		"fix", instanceFix, issuequeue.Outcome(raiseErr))
}

// noteLostDevice warns when the VRF device of key went away before a pinned session of key
// could be opened on it. That session now waits for a device, as one that never had it does
// (awaitInstanceDevice). A look that finds the warning raised says nothing. The caller MUST
// hold runtimeStateGuard.
func (r *runtimeState) noteLostDevice(key loopKey) {
	if r.waitingInstances[key] {
		return
	}
	if !r.hasClosedSession(key) {
		return
	}
	raiseErr := r.raiseWaitingInstance(key, errNoInstanceDevice)
	logger().Warn("bfd sessions wait for the VRF device of their network instance, which went away before they were open",
		"code", instanceLoopCode, "mode", key.mode.String(), keyNetworkInstance, key.vrf,
		"effect", "the BFD sessions of this instance are down until the device exists",
		"fix", instanceFix, issuequeue.Outcome(raiseErr))
}

// followInstances registers each loop of instanceLoopKeys with the follower, and
// withdraws every other one. It does nothing before startReopener, which calls it.
// The caller MUST hold runtimeStateGuard.
func (r *runtimeState) followInstances() {
	if r.follower == nil {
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
		r.followed[key] = r.follower.Register(key.vrf, func(index int) error {
			runtimeStateGuard.Lock()
			defer runtimeStateGuard.Unlock()
			return r.openOnDevice(key, index)
		})
	}
}

// openOnDevice opens the loop of key again, with the pinned sessions it carried,
// when its sockets are not on the VRF device with index. An index of 0 says that
// the device does not exist. After an error the follower tries again.
//
// The sessions keep the requests they were opened with. The members join the
// new device after it exists, so a request made canonical at this moment could
// get another interface and local address, and with them another key.
//
// Stopping a loop closes the subscriptions of its protocol clients too. No
// client names a VRF today: BGP, OSPF and static routes all ask in the default
// instance, whose loops are never touched here. A client that does so later
// has to treat a closed subscription as they do, and ask for its session again.
//
// The caller MUST hold runtimeStateGuard.
func (r *runtimeState) openOnDevice(key loopKey, index int) error {
	if index == 0 {
		// The look that finds the device again opens the loop.
		r.noteLostDevice(key)
		return nil
	}
	if _, open := r.loops[key]; open {
		if r.loopIndexes[key] == index {
			return nil
		}
	}
	err := r.reopenLoop(key)
	r.settleWaitingInstances()
	r.followInstances()
	return err
}

// instanceLoopKeys answers, in a fixed order, the loops of the named network
// instances: those that are open, and those a pinned session still needs.
func (r *runtimeState) instanceLoopKeys() []loopKey {
	var keys []loopKey
	for key := range r.loops {
		keys = append(keys, key)
	}
	for key := range r.pinnedRequests {
		keys = append(keys, loopKey{vrf: key.VRF, mode: key.Mode})
	}
	keys = slices.DeleteFunc(keys, func(key loopKey) bool { return key.vrf == api.DefaultVRF })
	slices.SortFunc(keys, func(a, b loopKey) int {
		return cmp.Or(cmp.Compare(a.vrf, b.vrf), cmp.Compare(a.mode, b.mode))
	})
	return slices.Compact(keys)
}

// reopenLoop stops the loop of key and opens it again for the pinned sessions
// that need it. With none it only stops: an instance that left the config
// leaves such a loop behind. The caller MUST hold runtimeStateGuard.
func (r *runtimeState) reopenLoop(key loopKey) error {
	if loop, open := r.loops[key]; open {
		if err := loop.Stop(); err != nil {
			raiseErr := r.raiseInstanceEvent(instanceLoopCode, instanceSubject(key),
				"BFD could not close the sockets on the old VRF device of a network instance, so one can stay open: "+err.Error(),
				showBFDCommand)
			logger().Warn("bfd could not close the sockets on the old VRF device of a network instance",
				"code", instanceLoopCode, keyNetworkInstance, key.vrf, "mode", key.mode.String(), "err", err,
				"fix", showBFDCommand, issuequeue.Outcome(raiseErr))
		}
		delete(r.loops, key)
		delete(r.loopDevices, key)
		delete(r.loopIndexes, key)
	}
	var sessions []api.Key
	for session := range r.pinnedRequests {
		if (loopKey{vrf: session.VRF, mode: session.Mode}) == key {
			delete(r.pinned, session)
			sessions = append(sessions, session)
		}
	}
	if len(sessions) == 0 {
		return nil
	}
	// A fixed order gives one failure one text, by which reportFailedLook knows it again.
	slices.SortFunc(sessions, func(a, b api.Key) int {
		return cmp.Or(a.Peer.Compare(b.Peer), a.Local.Compare(b.Local), cmp.Compare(a.Interface, b.Interface))
	})

	loop, err := r.loopFor(key, key.vrf)
	if err != nil {
		return err
	}
	var errs []error
	for _, session := range sessions {
		if err := r.restorePinned(loop, session); err != nil {
			errs = append(errs, fmt.Errorf("%s session %s in network instance %s: %w", key.mode, session.Peer, key.vrf, err))
		}
	}
	if len(errs) > 0 {
		// Index 0 matches no device, so the next look opens the loop again.
		r.loopIndexes[key] = 0
		return errors.Join(errs...)
	}
	logger().Info("bfd loop opened again on the new VRF device of its network instance",
		keyNetworkInstance, key.vrf, "mode", key.mode.String(), "sessions", len(sessions))
	return nil
}

// restorePinned opens the pinned session of key on loop as it was before.
func (r *runtimeState) restorePinned(loop *engine.Loop, key api.Key) error {
	stored := r.pinnedRequests[key]
	handle, err := loop.EnsureSession(stored.req)
	if err != nil {
		return err
	}
	r.pinned[key] = handle
	if stored.shutdown {
		return handle.Shutdown()
	}
	return nil
}

// unreadCreatedEvent logs and raises that the payload of an interface "created"
// event could not be read.
func (r *runtimeState) unreadCreatedEvent(cause error) {
	raiseErr := r.raiseUnreadCreatedEvent(cause)
	logger().Warn("bfd compares every VRF device, because it cannot tell which link was made",
		"code", diagnostic.CodeDoctorInternalDefect, "err", cause, "fix", "ze show errors",
		issuequeue.Outcome(raiseErr))
}

// startReopener starts the follower that opens a loop again when the VRF device
// of its instance comes back. With no event bus, which is so in a process of its
// own, the follower looks on clk alone. The answer ends the follower and waits for
// it. The caller MUST call it once, without runtimeStateGuard held.
func (r *runtimeState) startReopener(bus ze.EventBus, clk clock.Clock) (stop func()) {
	follower := vrffollow.NewFollower(vrffollow.FollowerInputs{
		Bus:    bus,
		Clock:  clk,
		Links:  r.linkIndexes,
		Looked: func(err error) { r.reportLook(err, clk.Now()) },
		Unread: r.unreadCreatedEvent,
	})
	runtimeStateGuard.Lock()
	r.follower = follower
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
	// A commit can remove the last loop of a named instance after the look failed.
	if len(r.instanceLoopKeys()) == 0 {
		r.clearFailedLook()
		return
	}
	r.reportFailedLook(err, now)
}
