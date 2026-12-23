// Design: docs/architecture/bfd.md -- a loop follows the VRF device of its instance
// Related: bfd.go -- runtimeState, whose loops this file opens again
// Related: register.go -- eventBus, the bus the worker listens on
// Related: problems.go -- the reports that go with the Warn lines

package bfd

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/engine"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/pkg/ze"
)

// The wait before the next try after a loop could not be opened again. It
// doubles from the first to the second.
const (
	reopenRetryMin = time.Second
	reopenRetryMax = time.Minute
)

// instanceLoopCode is the doctor code of a loop of a named network instance that
// is not on the VRF device of that instance, or cannot follow it.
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

// hostLinkIndexes is runtimeState.linkIndexes on a running router.
func hostLinkIndexes() (map[string]int, error) {
	links, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("read the interfaces of this host: %w", err)
	}
	indexes := make(map[string]int, len(links))
	for i := range links {
		indexes[links[i].Name] = links[i].Index
	}
	return indexes, nil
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
// exist, for the worker. The "created" event of the device starts the look that
// opens it. The caller MUST hold runtimeStateGuard.
func (r *runtimeState) awaitInstanceDevice(key api.Key, request pinnedRequest, cause error) {
	r.pinnedRequests[key] = request
	raiseErr := r.raiseWaitingInstance(loopKey{vrf: key.VRF, mode: key.Mode}, cause)
	logger().Warn("bfd session waits for the VRF device of its network instance",
		"code", instanceLoopCode, "peer", key.Peer.String(), "mode", key.Mode.String(), "vrf", key.VRF,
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
		"code", instanceLoopCode, "mode", key.mode.String(), "vrf", key.vrf,
		"effect", "the BFD sessions of this instance are down until the device exists",
		"fix", instanceFix, issuequeue.Outcome(raiseErr))
}

// warnUnfollowed says once that no worker follows the VRF device of the loop of
// key. The caller MUST hold runtimeStateGuard.
func (r *runtimeState) warnUnfollowed(key loopKey) {
	if r.followsDevices {
		return
	}
	if key.vrf == api.DefaultVRF {
		return
	}
	r.unfollowedOnce.Do(func() {
		raiseErr := r.raiseInstanceEvent(instanceLoopCode, instanceSubject(key),
			"BFD runs in a process of its own and cannot follow the VRF device of a network instance: "+
				"restart ze after a change of the instance, or its BFD sessions stay down", restartFix)
		logger().Warn("bfd runs in a process of its own and cannot follow the VRF device of a network instance",
			"code", instanceLoopCode, "vrf", key.vrf, "mode", key.mode.String(),
			"effect", "when ze makes that device again, the BFD sessions of the instance stay down until ze restarts",
			"fix", restartFix, issuequeue.Outcome(raiseErr))
	})
}

// reopenInstanceLoops opens again each loop of a named network instance whose
// VRF device is not the one its sockets are bound to, with the pinned sessions
// it carried. After an error the caller has to try again.
//
// Linux binds a socket to the index of a device. A device that is deleted and
// made again keeps its name and has a new index, so the old socket receives
// nothing and sends nothing until it is opened again.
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
func (r *runtimeState) reopenInstanceLoops() error {
	keys := r.instanceLoopKeys()
	if len(keys) == 0 {
		return nil
	}
	indexes, err := r.linkIndexes()
	if err != nil {
		return err
	}
	var errs []error
	for _, key := range keys {
		index, present := indexes[key.vrf]
		if !present {
			// The event of the device that comes back starts the next look.
			r.noteLostDevice(key)
			continue
		}
		if _, open := r.loops[key]; open && r.loopIndexes[key] == index {
			continue
		}
		errs = append(errs, r.reopenLoop(key))
	}
	r.settleWaitingInstances()
	return errors.Join(errs...)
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
				"code", instanceLoopCode, "vrf", key.vrf, "mode", key.mode.String(), "err", err,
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
			errs = append(errs, fmt.Errorf("%s session %s in vrf %s: %w", key.mode, session.Peer, key.vrf, err))
		}
	}
	if len(errs) > 0 {
		// Index 0 matches no device, so the next look opens the loop again.
		r.loopIndexes[key] = 0
		return errors.Join(errs...)
	}
	logger().Info("bfd loop opened again on the new VRF device of its network instance",
		"vrf", key.vrf, "mode", key.mode.String(), "sessions", len(sessions))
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

// createdLinkType reads the kind of link an interface "created" event is about.
func createdLinkType(payload string) (string, error) {
	var link struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal([]byte(payload), &link); err != nil {
		return "", fmt.Errorf("read the created event of an interface: %w", err)
	}
	return link.Type, nil
}

// onCreatedLink answers a handler of the interface "created" event that calls
// signal when the link is a VRF device.
func (r *runtimeState) onCreatedLink(signal func()) func(payload string) {
	return func(payload string) {
		linkType, err := createdLinkType(payload)
		if err != nil {
			// The look compares indexes, so one too many changes nothing.
			raiseErr := r.raiseUnreadCreatedEvent(err)
			logger().Warn("bfd compares every VRF device, because it cannot tell which link was made",
				"code", diagnostic.CodeDoctorInternalDefect, "err", err, "fix", "ze show errors",
				issuequeue.Outcome(raiseErr))
			signal()
			return
		}
		if linkType == vrfLinkType {
			signal()
		}
	}
}

// startReopener starts the worker that opens a loop again when the VRF device
// of its instance comes back. The answer ends the worker and waits for it. The
// caller MUST call it once, without runtimeStateGuard held. A process with no
// event bus has no worker.
func (r *runtimeState) startReopener(bus ze.EventBus, clk clock.Clock) (stop func()) {
	if bus == nil {
		return func() {}
	}
	// One slot is enough: a wake that waits is for a look that has not started,
	// and that look sees every device made before it.
	wake := make(chan struct{}, 1)
	signal := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	unsubscribe := bus.Subscribe(ifaceevents.Namespace, ifaceevents.EventCreated, events.AsString(r.onCreatedLink(signal)))
	// A device made again before the subscription sent its event to nobody.
	signal()

	done := make(chan struct{})
	var worker sync.WaitGroup
	worker.Go(func() { r.reopenOn(wake, done, clk) })
	return func() {
		unsubscribe()
		close(done)
		worker.Wait()
	}
}

// reopenOn is the reopen worker. It ends when done closes.
func (r *runtimeState) reopenOn(wake, done <-chan struct{}, clk clock.Clock) {
	delay := reopenRetryMin
	var retry <-chan time.Time
	for {
		select {
		case <-done:
			return
		case <-wake:
			delay = reopenRetryMin
		case <-retry:
		}
		runtimeStateGuard.Lock()
		err := r.reopenInstanceLoops()
		if err != nil {
			r.reportFailedLook(err, clk.Now())
		} else {
			r.clearFailedLook()
		}
		runtimeStateGuard.Unlock()
		retry = nil
		if err != nil {
			retry = clk.After(delay)
			delay = min(2*delay, reopenRetryMax)
		}
	}
}
