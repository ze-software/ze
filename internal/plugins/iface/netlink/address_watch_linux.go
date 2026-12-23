// Design: docs/features/interfaces.md -- Bus Topics: the address table watch BGP runs with or without an interface block
// Overview: ifacenetlink.go -- package hub
// Related: register_address_watch_linux.go -- installs watchKernelAddresses as the network address watcher
// Related: instance_use_linux.go -- whether this router has a network instance
// RFC: standards/rfc/short/rfc2545.md

//go:build linux

package ifacenetlink

import (
	"context"
	"fmt"
	"sync"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/vrfnet"
)

// addressWatchQueueDepth is the depth of the channel each netlink subscription
// delivers updates on. The watch only leaves a signal for each one, so
// it drains the queue as fast as updates arrive; the kernel side is bounded by
// monitorReceiveBufferBytes, and an overflow there ends the subscription,
// which the consumer answers by watching again and reading the table whole.
const addressWatchQueueDepth = 64

// watchKernelAddresses is the network.AddressWatcher this package registers.
// It opens netlink subscriptions of its own to RTM_NEWADDR and RTM_DELADDR
// for both families, independent of the interface monitor and of which
// interface backend is active: the monitor runs only when an interface block
// configures a backend, while BGP needs address changes in every config (RFC
// 2545 Section 3's connected subnets, and a listener for an address added
// after start). The kernel table is what network.InterfacePrefixes reads
// whichever backend programs the interfaces, so the watch follows the kernel
// rather than a backend.
//
// Each update signals, flag changes included: an IPv6 address that leaves
// duplicate address detection is reported again with its tentative flag
// clear, so a consumer that could not bind it while tentative binds it then.
//
// On a router with a network instance, a link message signals when the link has another
// master, or became or stopped being the device of an instance: that moves its addresses in or out of the
// default instance, the kernel sends no address message for it, and the prefixes the
// consumer reads leave out the members of an instance.
//
// Each watch is one long-lived goroutine (addressWatch.run) reading both
// subscription channels; it ends with ctx or when a subscription fails, and
// closes the returned channel last.
func watchKernelAddresses(ctx context.Context) (<-chan struct{}, error) {
	w := newAddressWatch()
	if err := netlink.AddrSubscribeWithOptions(w.updates, w.stop, netlink.AddrSubscribeOptions{
		ReceiveBufferSize: monitorReceiveBufferBytes,
		ErrorCallback:     w.recordFailure,
	}); err != nil {
		close(w.stop)
		return nil, fmt.Errorf("subscribe to kernel address changes: %w", err)
	}
	links := make(chan netlink.LinkUpdate, addressWatchQueueDepth)
	if err := netlink.LinkSubscribeWithOptions(links, w.stop, netlink.LinkSubscribeOptions{
		ReceiveBufferSize: monitorReceiveBufferBytes,
		ErrorCallback:     w.recordFailure,
	}); err != nil {
		w.release()
		return nil, fmt.Errorf("subscribe to kernel link changes: %w", err)
	}
	w.links = links
	w.lookForInstances()
	go w.run(ctx)
	return w.changes, nil
}

// addressWatch is one running watchKernelAddresses. run is its only goroutine.
type addressWatch struct {
	updates chan netlink.AddrUpdate
	// links is nil until the link subscription is open.
	links chan netlink.LinkUpdate
	// places is what each link message last said, by link index. run owns it, and
	// a deleted link leaves it.
	places map[int]linkPlace
	// use says whether this router has a network instance.
	use instanceUse
	// unlisted is set when lookForInstances could not look: this watch then signals on
	// link messages as if there were an instance.
	unlisted bool
	// stop ends both netlink subscriptions; closing it closes their sockets, after
	// which each subscription closes its channel.
	stop    chan struct{}
	changes chan struct{}

	failureMu sync.Mutex
	failure   error
}

// linkPlace is what decides the network instance a link is in: its master, and the
// route table of the instance it is itself the device of, 0 for none.
type linkPlace struct {
	master int
	table  uint32
}

// newAddressWatch builds one watch, before its subscriptions.
func newAddressWatch() *addressWatch {
	return &addressWatch{
		updates: make(chan netlink.AddrUpdate, addressWatchQueueDepth),
		places:  make(map[int]linkPlace),
		use:     processInstanceUse(),
		stop:    make(chan struct{}),
		changes: make(chan struct{}, 1),
	}
}

// recordFailure keeps the last error the subscription reported, so the line
// that says the watch ended names why. The subscription calls it from its own
// goroutine.
func (w *addressWatch) recordFailure(err error) {
	w.failureMu.Lock()
	w.failure = err
	w.failureMu.Unlock()
}

// run reads the subscriptions until ctx ends or one of them fails. It releases
// both before it closes changes, so a caller that sees changes closed knows no
// goroutine of this watch runs.
func (w *addressWatch) run(ctx context.Context) {
	defer close(w.changes)
	defer w.release()
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-w.updates:
			if !ok {
				w.reportEnded()
				return
			}
			w.signal()
		case update, ok := <-w.links:
			if !ok {
				w.reportEnded()
				return
			}
			if w.moved(update) {
				w.signal()
			}
		}
	}
}

// reportEnded says that a subscription closed while the watch should still run.
func (w *addressWatch) reportEnded() {
	w.failureMu.Lock()
	failure := w.failure
	w.failureMu.Unlock()
	logger().Warn("kernel address table watch ended: the netlink subscription closed",
		"error", failure,
		"effect", "the consumer starts a new watch and reads the address table again",
		"fix", "none if the watch starts again; if this repeats, raise net.core.rmem_max for an ENOBUFS error, and look for kernel messages with: dmesg | grep -i netlink",
		"code", codeDoctorIfaceNetlinkRead)
	raiseNetlinkRead(readSubjectAddressTable, "The watch of the kernel address table ended, and its reader starts a new one", failure)
}

// lookForInstances finds an instance that was there before this watch, which an earlier
// run of Ze can have made. It MUST run after the link subscription is open and before run
// starts, so that no VRF device comes between the listing and the messages.
func (w *addressWatch) lookForInstances() {
	if w.use.inUse() {
		return
	}
	inside, err := vrfnet.InstanceLinks()
	if err != nil {
		w.unlisted = true
		logger().Warn("kernel address table watch: could not look for network instances", "error", err,
			"effect", "each interface that appears or changes its master makes the consumer read the address table again",
			"fix", "none: no change is missed", "code", codeDoctorIfaceNetlinkRead)
		raiseNetlinkRead(readSubjectLinksAtStart, "The watch of the kernel address table could not look for network instances, so it reads the table again more often", err)
		return
	}
	if len(inside) > 0 {
		w.use.mark()
	}
}

// moved records what a link message says and reports whether the link can have
// changed its instance, which no link can on a router that has none. The first message
// of a link counts as a change: what the link was before the watch started is not known,
// and one more read of the table costs less than a missed one. The addresses of a
// deleted link signal themselves.
func (w *addressWatch) moved(update netlink.LinkUpdate) bool {
	attrs := update.Attrs()
	if update.Header.Type == unix.RTM_DELLINK {
		delete(w.places, attrs.Index)
		return false
	}
	table, _ := w.use.tableOf(update.Link)
	place := linkPlace{master: attrs.MasterIndex, table: table}
	previous, seen := w.places[attrs.Index]
	w.places[attrs.Index] = place
	unchanged := seen && place == previous
	if unchanged {
		return false
	}
	return w.unlisted || w.use.inUse()
}

// release closes the subscriptions and drains each until it closes its channel,
// so its reader never blocks on a send nobody receives.
func (w *addressWatch) release() {
	close(w.stop)
	for range w.updates {
		// Nobody reads this watch any more.
	}
	if w.links == nil {
		return
	}
	for range w.links {
		// Nobody reads this watch any more.
	}
}

// signal leaves ONE pending signal and never blocks: the consumer re-reads the
// whole table, so a second change while one is pending is already covered.
func (w *addressWatch) signal() {
	select {
	case w.changes <- struct{}{}:
	default:
	}
}
