//go:build linux

// Design: docs/architecture/provisioning/dhcp-server.md -- Functional tests: the probe and its WAN lease
// Related: dhcp_server_dns_replay_hold_linux.go -- dhcpServerDNSReplayHold, the scenario that closes and opens this gate

package fixture

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The gate gives the window the DHCP server's replay hold exists for a fixed
// length. Nothing else does: the server binds its listener when it is
// configured (Stage 2) and sends its snapshot-request once started, and the
// engine answers that request within milliseconds, so without the gate
// whether a DHCPDISCOVER lands between the two is a race, and a break that
// removes the hold could pass.
//
// It works through the engine's event delivery, with no product hook. The
// engine queues a fixed number of deliveries per plugin process, and an
// emitter whose subscriber's queue is full blocks in process.Process.Deliver
// until that queue drains. An emitted event reaches every subscribed plugin
// process before the engine's own handlers run (Server.deliverEvent defers
// dispatchEngineEvent), and the registry answers a snapshot-request from such
// a handler (Resolvers.PublishOn). So the fixture receives the snapshot and
// the snapshot-request, holds its event handler on one delivery, and emits
// snapshot-requests until its queue is full, because each answer is a
// snapshot delivered to it. The DHCP server's own snapshot-request then
// blocks in its delivery to the fixture, before the registry sees it, and no
// snapshot reaches the server until the gate opens while its listener
// answers.
//
// The fixture MUST declare both messages at Stage 1 (replayHoldReceives). The
// engine delivers an event one plugin emits only to the endpoints whose
// registration receives it (filterReceiversByCompiledSender), and a
// `request subscribe` cannot widen that. Without the declaration the server's
// request passes the fixture by, the registry answers it, and the order of a
// Go map (SubscriptionManager.getMatching) decides whether that answer reaches
// the server first or blocks on the fixture first.
//
// A second fixture plugin that stalls its startup cannot do this. A reload
// starts only the plugins a config root selects (selectAutoLoad), never a new
// `plugin external` block, and an internal plugin's engine calls take its
// DirectBridge once its Stage 5 is answered (wireBridgeDispatch), so they wait
// for no other plugin's startup.
const (
	// replayHoldGateHeld is how long the gate stays closed once the server's
	// listener is bound: a hundred DHCPDISCOVERs at replayHoldInterval, and
	// well under dnssource.ReplayWaitMax, past which the fixed server answers
	// from its empty list.
	replayHoldGateHeld = 500 * time.Millisecond
	// replayHoldGateBudget bounds the whole stall, from the delivery the
	// handler holds to the gate opening. The engine waits 5 s for a delivery
	// answer (process.defaultDeliveryTimeout) and then moves on to the queued
	// ones, which would open the gate in silence, so the scenario fails first.
	replayHoldGateBudget = 4 * time.Second
	// replayHoldGateQueue is the engine's delivery queue depth for the
	// fixture: delivery-queue-max on its endpoint in
	// test/pppoe/dhcp-server-dns-replay-hold.ci.
	replayHoldGateQueue = 64
	// replayHoldGatePoll is the cadence of the listener check.
	replayHoldGatePoll = 2 * time.Millisecond
	// replayHoldServerPort is the DHCP server's UDP port (RFC 2131 Section 4.1).
	replayHoldServerPort = 67
)

// replayHoldReceives answers the Stage 1 declaration the gate works through.
func replayHoldReceives() []sdk.MessageReceiveDecl {
	return []sdk.MessageReceiveDecl{
		{Message: dnssource.Namespace + ":" + dnssource.SnapshotEventType},
		{Message: dnssource.Namespace + ":" + dnssource.SnapshotRequestEventType},
	}
}

// replayHoldSpan is what the gate's watcher measured: when the server's
// listener was first seen bound and when the gate opened.
type replayHoldSpan struct {
	boundAt  time.Time
	openedAt time.Time
	err      error
}

// replayHoldGate holds the DHCP server's snapshot-request unanswered. Create
// it with newReplayHoldGate before the lease comes up, close it with
// closeAfterLease before the reload, start its watcher with watchListener once
// the reload is signaled, and call finish once, which opens it and waits for
// the watcher. onEvent runs on the SDK's delivery goroutine, and open is safe
// for concurrent use and idempotent; the other methods are for the scenario's
// goroutine.
type replayHoldGate struct {
	leased     chan struct{}
	leasedOnce sync.Once

	armed    atomic.Bool // set by closeAfterLease: the next delivery is held
	held     chan struct{}
	heldOnce sync.Once
	heldAt   time.Time // written inside heldOnce, before held closes

	opened   chan struct{}
	openOnce sync.Once
	openedAt time.Time // written inside openOnce, before opened closes

	watcherDone    chan struct{}
	watcherStarted bool
	span           replayHoldSpan // written by watch before watcherDone closes
}

// newReplayHoldGate answers an open gate that follows p's event deliveries. It
// MUST be called before the lease comes up, or the snapshot closeAfterLease
// waits for is missed.
func newReplayHoldGate(p *sdk.Plugin) *replayHoldGate {
	g := &replayHoldGate{
		leased:      make(chan struct{}),
		held:        make(chan struct{}),
		opened:      make(chan struct{}),
		watcherDone: make(chan struct{}),
	}
	p.OnEvent(g.onEvent)
	return g
}

// onEvent is the fixture's event handler. Until the gate is armed it only
// watches for the lease's snapshot. The SDK answers a delivery batch only once
// the handler returns, so holding the first delivery after that keeps every
// later one in the engine's queue for this process.
func (g *replayHoldGate) onEvent(event string) error {
	if !g.armed.Load() {
		if replayHoldNamesLease(event) {
			g.leasedOnce.Do(func() { close(g.leased) })
		}
		return nil
	}
	g.heldOnce.Do(func() {
		g.heldAt = time.Now()
		close(g.held)
	})
	<-g.opened
	return nil
}

// replayHoldNamesLease reports whether event is a system-dns snapshot that
// holds the lease's server. A snapshot-request carries no snapshot, so it
// answers false.
func replayHoldNamesLease(event string) bool {
	var snapshot dnssource.Snapshot
	if json.Unmarshal([]byte(event), &snapshot) != nil {
		return false
	}
	for i := range snapshot.Records {
		if slices.Contains(snapshot.Records[i].Addresses, leaseDNSServer) {
			return true
		}
	}
	return false
}

// closeAfterLease closes the gate and returns once the fixture's delivery
// queue is full, which it knows by count. The registry publishes a snapshot
// when the lease comes up and no other change follows it, so once that one
// arrived every delivery to the fixture is the answer to a request of its own.
// The engine answers an emit after it queued the events the emit led to: the
// first request's snapshot is the one the handler holds, and each of the next
// replayHoldGateQueue answers is one more in a queue nothing drains. No DHCP
// listener may be bound yet, or the window the gate measures would not be the
// reload's. After an error the caller MUST still call open.
func (g *replayHoldGate) closeAfterLease(ctx context.Context, p *sdk.Plugin) error {
	select {
	case <-g.leased:
	case <-ctx.Done():
		return fmt.Errorf("no system-dns snapshot naming the lease's server %s reached the fixture: %w", leaseDNSServer, ctx.Err())
	}
	bound, err := udp4PortBound(replayHoldServerPort)
	if err != nil {
		return err
	}
	if bound {
		return errors.New("BUG: dhcp-server-dns-replay-hold: a UDP socket is bound to port 67 before the reload adds the DHCP server")
	}

	fillCtx, cancel := context.WithTimeout(ctx, replayHoldGateBudget)
	defer cancel()
	g.armed.Store(true)
	if err := replayHoldRequestSnapshot(fillCtx, p); err != nil {
		return err
	}
	select {
	case <-g.held:
	case <-fillCtx.Done():
		return fmt.Errorf("the snapshot the fixture requested never reached its event handler: %w", fillCtx.Err())
	}
	for queued := range replayHoldGateQueue {
		if err := replayHoldRequestSnapshot(fillCtx, p); err != nil {
			return fmt.Errorf("with %d of %d deliveries queued: %w", queued, replayHoldGateQueue, err)
		}
	}
	return nil
}

// replayHoldRequestSnapshot emits one snapshot-request, whose answer the
// registry queues for the fixture before the engine answers the emit.
func replayHoldRequestSnapshot(ctx context.Context, p *sdk.Plugin) error {
	if _, err := p.EmitEvent(ctx, dnssource.Namespace, dnssource.SnapshotRequestEventType, "", "", ""); err != nil {
		return fmt.Errorf("emit %s %s: %w", dnssource.Namespace, dnssource.SnapshotRequestEventType, err)
	}
	return nil
}

// watchListener starts the gate's watcher. It MUST be called once, after
// closeAfterLease closed the gate and the reload is signaled.
func (g *replayHoldGate) watchListener(ctx context.Context) {
	g.watcherStarted = true
	go g.watch(ctx)
}

// watch is the gate's one watcher worker. It opens the gate
// replayHoldGateHeld after the DHCP server's listener is first seen bound, or
// with an error once the stall budget would not leave that long, records the
// span and closes watcherDone.
func (g *replayHoldGate) watch(ctx context.Context) {
	defer close(g.watcherDone)
	defer g.open()

	bindBy := g.heldAt.Add(replayHoldGateBudget - replayHoldGateHeld)
	ticker := time.NewTicker(replayHoldGatePoll)
	defer ticker.Stop()

	for g.span.boundAt.IsZero() {
		select {
		case <-ctx.Done():
			g.span.err = ctx.Err()
			return
		case <-g.opened:
			g.span.err = errors.New("the gate opened before its watcher saw the DHCP server's listener bound")
			return
		case now := <-ticker.C:
			if now.After(bindBy) {
				g.span.err = errors.New("the DHCP server's listener was not bound on port 67 within " +
					(replayHoldGateBudget - replayHoldGateHeld).String() +
					" of the gate closing, so the gate would outlast the engine's delivery timeout")
				return
			}
			bound, err := udp4PortBound(replayHoldServerPort)
			if err != nil {
				g.span.err = err
				return
			}
			if bound {
				g.span.boundAt = now
			}
		}
	}

	timer := time.NewTimer(replayHoldGateHeld)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		g.span.err = ctx.Err()
	case <-g.opened:
		g.span.err = errors.New("the gate opened before it held the DHCP server's request for " + replayHoldGateHeld.String())
	}
}

// open releases the handler, and with it the deliveries the engine queued.
// Safe for concurrent use; only the first call records openedAt.
func (g *replayHoldGate) open() {
	g.openOnce.Do(func() {
		g.openedAt = time.Now()
		close(g.opened)
	})
}

// finish opens the gate and waits for its watcher. It MUST be called once,
// after closeAfterLease closed the gate, and answers the watcher's span with
// its error. The span's openedAt is set whatever the error is.
func (g *replayHoldGate) finish() (replayHoldSpan, error) {
	g.open()
	if g.watcherStarted {
		<-g.watcherDone
	}
	span := g.span
	span.openedAt = g.openedAt
	return span, span.err
}

// udp4PortBound reports whether an IPv4 UDP socket in this network namespace
// is bound to port, from /proc/net/udp, whose second field on each socket's
// line is the local address as hex address:port.
func udp4PortBound(port uint16) (bool, error) {
	f, err := os.Open("/proc/net/udp")
	if err != nil {
		return false, err
	}
	defer f.Close() //nolint:errcheck // read-only; a close error changes no answer

	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return false, fmt.Errorf("/proc/net/udp: %w", err)
		}
		return false, errors.New("/proc/net/udp has no header line")
	}
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			return false, errors.New("/proc/net/udp: a socket line with no local address: " + sc.Text())
		}
		_, portHex, found := strings.Cut(fields[1], ":")
		if !found {
			return false, errors.New("/proc/net/udp: a local address with no port: " + fields[1])
		}
		local, err := strconv.ParseUint(portHex, 16, 16)
		if err != nil {
			return false, fmt.Errorf("/proc/net/udp: local port %q: %w", portHex, err)
		}
		if local == uint64(port) {
			return true, nil
		}
	}
	return false, sc.Err()
}
