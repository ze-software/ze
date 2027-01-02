// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- VPP VRRP state changes
// Related: driver.go -- starts the worker, and stops it with its connection

package vrrpvpp

import (
	"sync"

	vrrpbinapi "go.fd.io/govpp/binapi/vrrp"
)

// eventWorker owns one long-lived goroutine draining a VPP VrrpVrEvent stream.
// Callers MUST call stopAndWait to close the stream and join the goroutine.
// Safe for concurrent use.
type eventWorker struct {
	stream eventStream
	stop   chan struct{}
	done   chan struct{}
	once   sync.Once
}

func startEventWorker(stream eventStream, onEvent func(*vrrpbinapi.VrrpVrEvent)) *eventWorker {
	w := &eventWorker{
		stream: stream,
		stop:   make(chan struct{}),
		done:   make(chan struct{}),
	}
	go w.run(onEvent)
	return w
}

func (w *eventWorker) run(onEvent func(*vrrpbinapi.VrrpVrEvent)) {
	defer close(w.done)
	events := w.stream.Events()
	for {
		select {
		case <-w.stop:
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			if ev != nil {
				onEvent(ev)
			}
		}
	}
}

func (w *eventWorker) stopAndWait() {
	w.once.Do(func() {
		close(w.stop)
		w.stream.Close()
	})
	<-w.done
}
