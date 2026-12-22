// Design: docs/architecture/fib/README.md -- FIB P4 plugin
// Detail: backend.go -- P4 backend interface and noop implementation
// Detail: doctor_refused.go -- reports the routes the switch has no place for
//
// fib-p4 subscribes to (sysrib, best-change) on the EventBus and programs
// a P4 switch via gRPC/P4Runtime. Cross-OS plugin (generic Go, no
// build tags). The backend interface abstracts P4Runtime so the
// plugin logic is testable without gRPC dependencies.
package fibp4

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/ze"
)

// loggerPtr is the package-level logger, disabled by default.
var loggerPtr atomic.Pointer[slog.Logger]

func init() {
	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)
}

func logger() *slog.Logger { return loggerPtr.Load() }

func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

// eventBusPtr stores the EventBus instance.
var eventBusPtr atomic.Pointer[ze.EventBus]

func setEventBus(eb ze.EventBus) {
	if eb != nil {
		eventBusPtr.Store(&eb)
	}
}

func getEventBus() ze.EventBus {
	p := eventBusPtr.Load()
	if p == nil {
		return nil
	}
	return *p
}

// p4Backend abstracts P4 switch programming via P4Runtime gRPC.
type p4Backend interface {
	// addRoute installs a forwarding entry in the P4 switch.
	addRoute(prefix, nextHop string) error
	// delRoute removes a forwarding entry from the P4 switch.
	delRoute(prefix string) error
	// replaceRoute atomically replaces a forwarding entry.
	replaceRoute(prefix, nextHop string) error
	// close releases the gRPC connection.
	close() error
}

// incomingBatch aliases the (system-rib, best-change) payload type.
type incomingBatch = sysribevents.BestChangeBatch

// incomingChange aliases a single entry in an incoming batch.
type incomingChange = sysribevents.BestChangeEntry

// fibP4 manages P4 switch route programming. The switch has one forwarding
// table, which holds the main route table, so a prefix alone names a route.
type fibP4 struct {
	installed map[string]string // prefix -> next-hop
	// refused holds each announced route processEvent refused for its table, for
	// the fib-p4-refused-routes doctor check (doctor_refused.go).
	refused refusedRoutes
	backend p4Backend
	mu      sync.RWMutex
	stopped bool
}

func newFIBP4(backend p4Backend) *fibP4 {
	return &fibP4{
		installed: make(map[string]string),
		refused:   make(refusedRoutes),
		backend:   backend,
	}
}

// inMainTable reports whether a change is for the main route table, the only
// one the P4 switch has a place for. A change that names no table is for it.
func inMainTable(table uint32) bool {
	return table == 0 || table == networkinstance.DefaultTableID
}

// processEvent handles a single (system-rib, best-change) payload received
// via the typed BestChange handle. A route of a network instance is refused:
// programmed by its prefix alone, it would replace the main table's route.
func (f *fibP4) processEvent(batch *incomingBatch) {
	if batch == nil {
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopped {
		return
	}

	for i := range batch.Changes {
		c := &batch.Changes[i]
		if !c.Prefix.IsValid() {
			logger().Warn("fib-p4: skipping change with empty prefix")
			continue
		}
		if !inMainTable(c.TableID) {
			f.refused.note(c)
			logger().Error("fib-p4: route refused: the P4 switch has one forwarding table and it holds "+
				"the main table; use fib kernel or fib vpp for the routes of a network instance",
				"prefix", c.Prefix, "table", c.TableID, "code", codeRouteRefused)
			continue
		}
		switch c.Action.Verb() {
		case routeaction.VerbInstall:
			if err := f.backend.addRoute(c.Prefix.String(), c.NextHop.String()); err != nil {
				logger().Error("fib-p4: add route failed", "prefix", c.Prefix, "error", err)
				continue
			}
			f.installed[c.Prefix.String()] = c.NextHop.String()
		case routeaction.VerbReplace:
			if err := f.backend.replaceRoute(c.Prefix.String(), c.NextHop.String()); err != nil {
				logger().Error("fib-p4: replace route failed", "prefix", c.Prefix, "error", err)
				continue
			}
			f.installed[c.Prefix.String()] = c.NextHop.String()
		case routeaction.VerbRemove:
			if err := f.backend.delRoute(c.Prefix.String()); err != nil {
				logger().Error("fib-p4: del route failed", "prefix", c.Prefix, "error", err)
				continue
			}
			delete(f.installed, c.Prefix.String())
		case routeaction.VerbSkip:
			logger().Warn("fib-p4: skipping change with unspecified action", "prefix", c.Prefix)
		default:
			panic("BUG: invalid normalized route verb")
		}
	}
}

// flushRoutes removes all installed entries from the P4 switch.
func (f *fibP4) flushRoutes() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.flushRoutesLocked()
}

// stop marks the FIB stopped under f.mu so a racing EventBus best-change
// callback cannot install routes after shutdown, and optionally flushes
// installed routes under the same lock acquisition.
func (f *fibP4) stop(flush bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = true
	if flush {
		f.flushRoutesLocked()
	}
}

func (f *fibP4) flushRoutesLocked() {
	for prefix := range f.installed {
		if err := f.backend.delRoute(prefix); err != nil {
			logger().Warn("fib-p4: flush del failed", "prefix", prefix, "error", err)
		}
	}
	f.installed = make(map[string]string)
}

// showInstalled returns the currently installed routes as JSON.
func (f *fibP4) showInstalled() any {
	f.mu.RLock()
	defer f.mu.RUnlock()

	type entry struct {
		Prefix  string `json:"prefix"`
		NextHop string `json:"next-hop"`
	}

	entries := make([]entry, 0, len(f.installed))
	for prefix, nextHop := range f.installed {
		entries = append(entries, entry{Prefix: prefix, NextHop: nextHop})
	}

	return entries
}

// run subscribes to (sysrib, best-change) on the EventBus and blocks until
// ctx is canceled.
func (f *fibP4) run(ctx context.Context, flushOnStop bool) {
	eb := getEventBus()
	if eb == nil {
		logger().Warn("fib-p4: no event bus configured")
		return
	}

	unsub := sysribevents.BestChange.Subscribe(eb, f.processEvent)

	// Request full-table replay from sysrib. Broadcast hop: the token addresses
	// every consumer.
	if _, err := sysribevents.ReplayRequest.Emit(eb, &replay.Request{ReplayID: replay.Broadcast}); err != nil {
		logger().Warn("fib-p4: replay-request emit failed", "error", err)
	}

	logger().Info("fib-p4: running")
	<-ctx.Done()

	unsub()
	f.stop(flushOnStop)
	logger().Info("fib-p4: stopped")
}
