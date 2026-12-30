// Design: docs/architecture/ospf/ospfv3-3-ipv6-transport.md -- panic containment in the receive tasks
// Related: backend_linux.go -- linuxInterface.readLoop, the socket reader task
// Related: transport.go -- Transport.rxLoop and receiveEnded, the per-interface fan-in task

package transport

import (
	"sync"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
)

// interfaceRestart is what brings an interface back after a contained panic in
// its receive path, in the words the guard's log line gives the operator.
const interfaceRestart = "the interface leaves OSPFv3, its neighbors go Down, and the transport reopens it at the next interface rescan or link-up event"

// receivePanicTasks is the OSPFv3 transport's panic boundary: one
// taskguard.Guard and the two tasks of an interface's receive path. A contained
// panic is logged, counted in ze_task_panics_total{component="ospfv3",task} and
// crash-recorded by the guard.
type receivePanicTasks struct {
	guard *taskguard.Guard
	// read is the backend's socket reader of one interface
	// (linuxInterface.readLoop): returning closes the interface's receive
	// channel, which rxLoop turns into a link-down (receiveEnded).
	read taskguard.Task
	// fanIn is Transport.rxLoop of one interface, which filters, counts and
	// hands each packet to the engine: its panic takes the interface down
	// (receiveEnded).
	fanIn taskguard.Task
}

// receivePanics answers the transport's panic boundary, built on first use,
// when the first interface opens. It is one per process.
var receivePanics = sync.OnceValue(newReceivePanicTasks)

// newReceivePanicTasks builds the interfaces' panic boundary over the
// transport's logger. The guard logs through slogutil.Follow(logger) and never
// through the logger installed when it was built: each slogutil.Logger("ospf")
// call registers a fresh level for the subsystem, and the OSPF plugin's
// ConfigureEngineLogger hook installs a new logger with SetLogger each time the
// engine starts the plugin in one process, so a guard holding an earlier
// start's logger sat on a level `request log level ospf <level>` never
// reached. The Follow logger reads the logger installed last.
func newReceivePanicTasks() *receivePanicTasks {
	guard := taskguard.New("ospfv3", slogutil.Follow(logger))
	return &receivePanicTasks{
		guard: guard,
		read:  guard.Task("interface-read", interfaceRestart),
		fanIn: guard.Task("interface-fan-in", interfaceRestart),
	}
}

// receiveEnded takes st's interface down when its receive path ended while the
// interface was still open: the socket reader returned (a contained panic, or a
// socket error) or rxLoop itself panicked. Without it the interface would stay
// open with nobody reading its socket, and its neighbors would expire one by one
// with no cause in the log. A closed st.stop is HandleLinkDown's own, normal
// end, and leaves nothing to do. The interface's existing link-down path tears
// its neighbors down (RFC 2328 Section 9.3 InterfaceDown, which RFC 5340
// Section 4.2 keeps for OSPFv3) and the periodic rescan reopens it.
func (t *Transport) receiveEnded(st *ifaceState) {
	select {
	case <-st.stop:
		return
	default:
	}
	t.mu.Lock()
	active := t.interfaces[st.name] == st
	t.mu.Unlock()
	if !active {
		return
	}
	logger().Warn("ospfv3/transport: the interface stopped receiving, so it leaves OSPFv3 until the next rescan reopens it; the cause is logged above",
		"interface", st.name, "rescan-interval", rescanInterval)
	if err := t.linkDown(st.name, st); err != nil {
		logger().Warn("ospfv3/transport: close interface whose receive path ended", "interface", st.name, "err", err)
	}
}

// describe names the interface whose receive path a contained panic ended.
func (st *ifaceState) describe() taskguard.Context {
	return taskguard.Context{Unit: "interface " + st.name}
}
