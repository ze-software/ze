// Design: docs/architecture/gtsm.md -- which reactor publishes the GTSM kernel state
// Overview: gtsm.go -- the publications this file opens to one reactor at a time

package reactor

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// gtsmPublisher is the reactor that started last and has not closed its
// publications. The kernel state belongs to the process, so one reactor at a time
// publishes it. A restart of the plugin starts the next engine even when the
// earlier one is slow to stop (ProcessManager.respawn), and the earlier one then
// still has its withdrawal to come.
var gtsmPublisher atomic.Pointer[Reactor]

// KeepGTSMFromKernel makes the reactor publish no GTSM route or rule. The owner of
// a reactor with a simulated network MUST call it before the start: the peers of a
// simulation are not peers of the host, and a first publication also removes the
// GTSM state of a Ze that runs on the same machine. It lasts for the life of the
// reactor. Safe for concurrent use.
func (r *Reactor) KeepGTSMFromKernel() {
	r.gtsmPublishMu.Lock()
	defer r.gtsmPublishMu.Unlock()
	r.gtsmOffKernel = true
}

// keepsGTSMFromKernel reports what KeepGTSMFromKernel set. The caller MUST NOT
// hold gtsmPublishMu.
func (r *Reactor) keepsGTSMFromKernel() bool {
	r.gtsmPublishMu.Lock()
	defer r.gtsmPublishMu.Unlock()
	return r.gtsmOffKernel
}

// publishesGTSMLocked reports whether this reactor publishes now.
//
// Nothing is published once the daemon began to stop. The firewall plugin removes
// its tables in that stop, and a later publication would load the firewall backend
// again and leave ze_gtsm in the kernel. A publication that began before the stop
// can still end after that removal. The caller MUST hold gtsmPublishMu.
func (r *Reactor) publishesGTSMLocked() bool {
	if r.gtsmOffKernel {
		return false
	}
	if r.gtsmWithdrawn {
		return false
	}
	return !registry.DaemonStopping()
}

// takeOverGTSMPublications makes r the publisher and closes the publications of
// the reactor before it. A publication or a withdrawal that the earlier one has
// begun ends first, so the state r publishes next stands. The caller MUST NOT
// hold a gtsmPublishMu, its own included: two reactors that each held theirs
// would wait for each other.
//
// That wait has no time limit. A publication needs the mu of its reactor and the
// answer of the kernel, so an earlier engine that is stuck in one of them holds
// the start of r. It is on purpose: a start that went on would let the older set
// reach the kernel after the newer one.
func (r *Reactor) takeOverGTSMPublications() {
	previous := gtsmPublisher.Swap(r)
	if previous != nil && previous != r {
		previous.CloseGTSMPublications()
	}
}

// CloseGTSMPublications ends the publications of this run and leaves the kernel
// as it is: a goroutine that outlived the stop publishes nothing after it, and
// WithdrawGTSMKernelState withdraws nothing. The owner of the reactor calls it
// after Wait when the daemon stops, and a reactor that starts calls it on the one
// it replaces. The next start opens them again. Safe for concurrent use.
func (r *Reactor) CloseGTSMPublications() {
	r.gtsmPublishMu.Lock()
	defer r.gtsmPublishMu.Unlock()
	r.closeGTSMLocked()
}

// closeGTSMLocked closes the publications, and lets go of the reactor so a
// stopped one is not kept in memory. The caller MUST hold gtsmPublishMu.
func (r *Reactor) closeGTSMLocked() {
	r.gtsmWithdrawn = true
	gtsmPublisher.CompareAndSwap(r, nil)
}

// isRunning reports whether the reactor runs. The caller MUST NOT hold r.mu.
func (r *Reactor) isRunning() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.running
}
