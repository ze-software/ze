// Design: docs/architecture/plugin/rib-storage-design.md -- received UPDATE publication frontier
// Design: docs/architecture/behavior/peer-lifecycle.md -- terminal received observer ordering
// Related: peer_run.go -- one publication lifetime per delivery worker
// Related: reactor_notify.go -- acceptance precedes reactor-native forwarding
package reactor

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
)

var errReceivePublicationStopped = routeSourceEnded("received UPDATE delivery stopped before publication")
var errReceivePublicationFailed = errors.New("received UPDATE delivery failed before publication")

// receivePublication is a scalar frontier, not a message queue or route store.
// One peer's read loop accepts UPDATEs in order; its delivery worker completes
// that same FIFO after publishing each batch into the plugin queues. Message IDs
// are monotonic. A nil done channel denotes the synchronous receive fallback.
// The immutable worker lifetime prevents a replacement from satisfying its
// predecessor's unfinished publication receipt.
type receivePublication struct {
	// admission is taken for each accepted UPDATE, where nothing contends for
	// it, and for the whole of a receiveHold, which stops the read loop at the
	// next UPDATE.
	admission sync.Mutex
	accepted  atomic.Uint64
	completed atomic.Uint64
	failed    atomic.Bool
	done      <-chan struct{}
	waiting   atomic.Bool
	mu        sync.Mutex
	changed   chan struct{}
}

// receivePublicationCut captures the accepted UPDATE frontier for cold recovery
// or a terminal received observer event. Cold recovery captures it after the
// destination writer sequence. Waiting on it never holds writeMu or any source
// dispatch lock.
type receivePublicationCut struct {
	publication *receivePublication
	messageID   uint64
}

// acceptedReceive MUST precede the fast forward and delivery enqueue. Production
// installs the worker's frontier before Session.Run; the CAS initializes only a
// peer using synchronous delivery, once rather than once per UPDATE. It blocks
// while a receiveHold stands, so the caller MUST hold no reactor, peer or session
// lock.
func (p *Peer) acceptedReceive(messageID uint64) *receivePublication {
	publication := p.receiveFrontier()
	publication.admission.Lock()
	publication.accepted.Store(messageID)
	publication.admission.Unlock()
	return publication
}

func (p *Peer) receiveFrontier() *receivePublication {
	publication := p.receivePublication.Load()
	if publication != nil {
		return publication
	}
	publication = new(receivePublication)
	if p.receivePublication.CompareAndSwap(nil, publication) {
		return publication
	}
	return p.receivePublication.Load()
}

// receiveHold keeps a source from accepting its next received UPDATE. While it
// stands every accepted UPDATE is published, so publishedReceive is exact, and a
// process told that number and fed before the release misses nothing in between.
//
// The hold stands while a plugin acknowledges an event. It therefore stops the
// read loop and never the delivery worker: that plugin, or a recovery round it
// waits for, can wait for this source's receive cut, and such a wait ends only
// because nothing accepted is left to publish.
type receiveHold struct{ publication *receivePublication }

// holdReceive returns once the source accepts nothing and everything it had
// accepted is published. The caller MUST release the hold, and MUST hold no
// reactor, peer or session lock: the delivery worker takes the first two.
//
// When the session ends meanwhile, the last UPDATEs may stay unpublished. The
// hold is returned all the same: the down follows, and the next session has a
// frontier of its own.
func (p *Peer) holdReceive() *receiveHold {
	publication := p.receiveFrontier()
	publication.admission.Lock()
	cut := receivePublicationCut{publication: publication, messageID: publication.accepted.Load()}
	if publication.completed.Load() < cut.messageID {
		if cut.wait(p.ctx) != nil {
			peerLogger().Debug("session ended before its accepted UPDATEs were published", "peer", p.addrString)
		}
	}
	return &receiveHold{publication: publication}
}

// release lets the source accept UPDATEs again. A nil or released hold has
// nothing to release. NOT safe for concurrent use.
func (hold *receiveHold) release() {
	if hold == nil {
		return
	}
	if hold.publication == nil {
		return
	}
	hold.publication.admission.Unlock()
	hold.publication = nil
}

func (p *Peer) receiveCut() receivePublicationCut {
	publication := p.receivePublication.Load()
	if publication == nil {
		return receivePublicationCut{}
	}
	return receivePublicationCut{publication: publication, messageID: publication.accepted.Load()}
}

// publishedReceive returns the last received UPDATE the peer's delivery worker
// has handed to the plugin queues on the current session, and zero before the
// first one. An accepted UPDATE can still follow unless a receiveHold stands.
func (p *Peer) publishedReceive() uint64 {
	publication := p.receivePublication.Load()
	if publication == nil {
		return 0
	}
	return publication.completed.Load()
}

// receiveCutState is what became of a source since a cold recovery captured
// its cut. A session that ended is excluded from the key. A live session that
// accepted more UPDATEs since the cut is still current: each of those UPDATEs
// reaches the destination's writer on the forward rail, so one about a key the
// round decides is either a mover the admission sees or a write that follows
// it. Treating that traffic as a fence would postpone a replacement for as long
// as the survivor stays busy (AC-15 of spec-bgp-rs-replacement-on-withdrawal).
type receiveCutState uint8

const (
	receiveCutUnspecified receiveCutState = iota
	// receiveCutCurrent: the same live publication, whatever it accepted
	// since the cut.
	receiveCutCurrent
	// receiveCutEnded: the publication was replaced (the session ended or
	// restarted) or failed, so its received routes are no candidates.
	receiveCutEnded
)

// state reports what became of the source's publication since the cut. Safe
// for concurrent use: it reads atomics only.
func (cut receivePublicationCut) state(peer *Peer) receiveCutState {
	publication := peer.receivePublication.Load()
	if publication != cut.publication {
		return receiveCutEnded
	}
	if publication == nil {
		return receiveCutCurrent
	}
	if publication.failed.Load() {
		return receiveCutEnded
	}
	return receiveCutCurrent
}

// complete follows successful publication, not plugin application. A recovery
// caller must still drain the selecting process's applied-event barrier before lookup.
func (publication *receivePublication) complete(messageID uint64) {
	publication.completed.Store(messageID)
	publication.wake()
}

// fail is sticky for this worker lifetime: a later successful batch cannot hide
// an earlier batch that never reached the plugin queues. It reports whether
// this call was the first failure, so the delivery worker tears the session
// down once.
func (publication *receivePublication) fail() bool {
	first := !publication.failed.Swap(true)
	publication.wake()
	return first
}

// wake allocates nothing. With no waiter, completion is two atomic stores
// or loads, and the delivery worker acquires no mutex.
func (publication *receivePublication) wake() {
	if !publication.waiting.Load() {
		return
	}
	publication.mu.Lock()
	if publication.changed != nil {
		close(publication.changed)
		publication.changed = nil
	}
	publication.waiting.Store(false)
	publication.mu.Unlock()
}

// wait broadcasts completion to every waiter, rather than consuming one shared
// notification. Channels are allocated only by a caller that must block;
// cancellation leaves at most one reusable channel until the next completion.
func (cut receivePublicationCut) wait(ctx context.Context) error {
	publication := cut.publication
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if publication == nil {
			return nil
		}
		if publication.failed.Load() {
			return errReceivePublicationFailed
		}
		if publication.completed.Load() >= cut.messageID {
			return nil
		}
		publication.mu.Lock()
		if publication.changed == nil {
			publication.changed = make(chan struct{})
		}
		publication.waiting.Store(true)
		changed := publication.changed
		publication.mu.Unlock()
		// Completion may have raced the first check before waiter registration.
		// Recheck after publishing the waiter, so no completion wake is lost.
		if publication.failed.Load() || publication.completed.Load() >= cut.messageID {
			continue
		}
		select {
		case <-changed:
		case <-publication.done:
			if publication.failed.Load() {
				return errReceivePublicationFailed
			}
			if publication.completed.Load() < cut.messageID {
				return errReceivePublicationStopped
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
