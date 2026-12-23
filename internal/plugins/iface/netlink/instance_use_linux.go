// Design: docs/features/interfaces.md -- Bus Topics: the address events of the network instances
// Related: monitor_instance_linux.go -- the address monitor, a reader of this
// Related: address_watch_linux.go -- the address watch, a reader of this
// Related: ../../../core/vrfnet/inuse.go -- the fact of the process

//go:build linux

package ifacenetlink

import (
	"sync"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/vrfnet"
)

// instanceUse reads and sets whether this router has a named network instance. Outside
// tests it is the fact of the process (processInstanceUse). A test has one of its own, so
// that it can start with no instance whatever ran before it.
type instanceUse struct {
	inUse func() bool
	mark  func()
	// watch says that the caller sees every link from now on (vrfnet.Watching).
	watch func() (withdraw func())
}

func processInstanceUse() instanceUse {
	return instanceUse{inUse: vrfnet.InUse, mark: vrfnet.MarkInUse, watch: vrfnet.Watching}
}

// tableOf is vrfnet.InstanceTable, and records that the router has an instance when link
// is the device of one.
func (u instanceUse) tableOf(link netlink.Link) (uint32, bool) {
	table, isInstance := vrfnet.InstanceTable(link)
	if isInstance {
		u.mark()
	}
	return table, isInstance
}

// linkWatch is what one monitor told the process: that it watches the links, until it can
// have missed a message. Both methods are safe for concurrent use, because the netlink
// subscription reports an error from its own goroutine.
type linkWatch struct {
	mu       sync.Mutex
	lost     bool
	withdraw func()
}

// begin says that the monitor watches. It says nothing after lose.
func (w *linkWatch) begin(watch func() (withdraw func())) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.lost {
		return
	}
	if w.withdraw != nil {
		return
	}
	w.withdraw = watch()
}

// lose takes that back for good. A message that was lost can be the one of an instance.
func (w *linkWatch) lose() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lost = true
	if w.withdraw != nil {
		w.withdraw()
		w.withdraw = nil
	}
}
