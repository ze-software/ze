// Design: docs/features/interfaces.md -- DHCPv4 client lifecycle
// Related: dhcp_v4_loop_linux_test.go -- the lease loop tests this rig drives

//go:build linux

package ifacedhcp

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"

	"github.com/ze-software/ze/internal/component/iface"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/test/sim"
)

// loopBackendName is the test-only iface backend the loop rig loads.
const loopBackendName = "dhcp-v4-loop-test"

// loopKernelDevice is the kernel device every rig's logical name resolves to:
// it differs from the logical name, as on an os-name or mac/match entry.
const loopKernelDevice = "eth7"

var (
	loopServerA = net.IP{192, 0, 2, 1}
	loopServerB = net.IP{192, 0, 2, 2}
	loopLeased  = net.IP{192, 0, 2, 50}
	loopRouter1 = net.IP{192, 0, 2, 254}
	loopRouter2 = net.IP{192, 0, 2, 253}
)

// loopBackend is an iface.Backend recording the address and route effects the
// worker asks for. The embedded Backend is nil: a method the worker should not
// reach panics.
type loopBackend struct {
	iface.Backend
	mu      sync.Mutex
	logical string
	now     func() time.Duration // the rig's fake-clock offset
	ops     []loopOp
	// routeFailures fails that many AddRoute calls before one succeeds.
	routeFailures  int
	replaceErr     error
	removeAddrErr  error
	removeRouteErr error
	// addrsAt answers the device's addresses at a fake-clock offset; nil
	// reports every installed address as DAD-complete.
	addrsAt func(at time.Duration) []iface.AddrInfo
	// stateAt answers the device's operational state at a fake-clock offset;
	// nil reports the device up, as a device a lease is held on is.
	stateAt func(at time.Duration) string
	// readErr fails every GetInterface, as a backend whose address dump cannot
	// answer; GetLink, which reads no address, still answers.
	readErr error
	// addressesUnread answers GetInterface without reading the addresses, as
	// the VPP backend does (InterfaceInfo.AddressesRead false).
	addressesUnread bool
	// dadUnreported answers the addresses without their DAD outcome, as the
	// VPP backend does (InterfaceInfo.DADReported false): every address
	// carries neither Tentative nor DADFailed.
	dadUnreported bool
	// installed is the addresses ReplaceAddressWithLifetime put on the device
	// and RemoveAddress has not taken off.
	installed []string
	// links holds the kernel devices other than the rig's own that GetLink
	// answers, keyed by kernel name; nil answers none.
	links map[string]iface.InterfaceInfo
}

// loopOp is one backend effect and the fake-clock instant it happened at.
type loopOp struct {
	at time.Duration
	op string
}

var (
	loopBackendCurrent atomic.Pointer[loopBackend]
	loopBackendOnce    sync.Once
	loopBackendErr     error
	loopNameSeq        atomic.Int32
)

func (b *loopBackend) Close() error { return nil }

// LinuxControlDevice implements iface.LinuxControlBackend so
// iface.ResolveLinuxControl resolves loopBackend interfaces to loopKernelDevice
// instead of failing closed on a non-"kernel" backend name.
func (b *loopBackend) LinuxControlDevice(index int) (iface.LinuxControlDevice, error) {
	if index <= 0 {
		return iface.LinuxControlDevice{}, fmt.Errorf("loop backend: invalid interface index %d", index)
	}
	return iface.LinuxControlDevice{Name: loopKernelDevice, Index: index}, nil
}

func (b *loopBackend) GetInterface(name string) (*iface.InterfaceInfo, error) {
	if name != b.logical {
		return nil, fmt.Errorf("loop backend: no interface %q", name)
	}
	b.mu.Lock()
	addrsAt := b.addrsAt
	stateAt := b.stateAt
	readErr := b.readErr
	unread := b.addressesUnread
	dadUnreported := b.dadUnreported
	b.mu.Unlock()
	if readErr != nil {
		return nil, readErr
	}
	info := &iface.InterfaceInfo{Name: name, OsName: loopKernelDevice, Index: 7, State: iface.LinkStateUp}
	if unread {
		return info, nil
	}
	info.AddressesRead = true
	info.DADReported = !dadUnreported
	if stateAt != nil {
		info.State = stateAt(b.now())
	}
	if addrsAt != nil {
		info.Addresses = addrsAt(b.now())
		return info, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, cidr := range b.installed {
		p := netip.MustParsePrefix(cidr)
		info.Addresses = append(info.Addresses, iface.AddrInfo{Address: p.Addr().String(), PrefixLength: p.Bits(), Family: "ipv6"})
	}
	return info, nil
}

// GetLink answers the device's link facts with the addresses unread, as
// Backend.GetLink specifies. readErr models a failed address dump, so it does
// not fail the link read.
func (b *loopBackend) GetLink(name string) (*iface.InterfaceInfo, error) {
	if name != b.logical {
		return b.otherLink(name)
	}
	b.mu.Lock()
	stateAt := b.stateAt
	b.mu.Unlock()
	info := &iface.InterfaceInfo{Name: name, OsName: loopKernelDevice, Index: 7, State: iface.LinkStateUp}
	if stateAt != nil {
		info.State = stateAt(b.now())
	}
	return info, nil
}

// otherLink answers a kernel device other than the rig's own from links, and
// refuses a name links does not hold.
func (b *loopBackend) otherLink(name string) (*iface.InterfaceInfo, error) {
	b.mu.Lock()
	info, ok := b.links[name]
	b.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("loop backend: no interface %q", name)
	}
	return &info, nil
}

func (b *loopBackend) record(op string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ops = append(b.ops, loopOp{at: b.now(), op: op})
}

func (b *loopBackend) ReplaceAddressWithLifetime(dev, cidr string, valid, preferred int) error {
	b.mu.Lock()
	err := b.replaceErr
	b.mu.Unlock()
	if err != nil {
		return err
	}
	b.record(fmt.Sprintf("replace %s %s %d %d", dev, cidr, valid, preferred))
	b.mu.Lock()
	if !slices.Contains(b.installed, cidr) {
		b.installed = append(b.installed, cidr)
	}
	b.mu.Unlock()
	return nil
}

func (b *loopBackend) RemoveAddress(dev, cidr string) error {
	b.record("remove-addr " + dev + " " + cidr)
	b.mu.Lock()
	err := b.removeAddrErr
	if err == nil {
		b.installed = slices.DeleteFunc(b.installed, func(c string) bool { return c == cidr })
	}
	b.mu.Unlock()
	return err
}

func (b *loopBackend) AddRoute(dev, dest, gw string, _ int, _ rtproto.Proto) error {
	b.mu.Lock()
	fail := b.routeFailures > 0
	if fail {
		b.routeFailures--
	}
	b.mu.Unlock()
	if fail {
		b.record("add-route-failed " + dev + " " + dest + " " + gw)
		return fmt.Errorf("loop backend: route via %s refused", gw)
	}
	b.record("add-route " + dev + " " + dest + " " + gw)
	return nil
}

func (b *loopBackend) RemoveRoute(dev, dest, gw string, _ int, _ rtproto.Proto) error {
	b.record("remove-route " + dev + " " + dest + " " + gw)
	b.mu.Lock()
	err := b.removeRouteErr
	b.mu.Unlock()
	return err
}

// exchangeCall is one call the worker made on the exchanger.
type exchangeCall struct {
	at      time.Duration // fake-clock offset from the rig start
	acquire bool
	device  string
	attempt v4Attempt
}

// scriptedExchanger answers each call from the test's script functions.
// acquireAnswer and extendAnswer get the 0-based index of the call of their
// kind. An unset function answers a failed exchange.
type scriptedExchanger struct {
	rig           *v4Rig
	mu            sync.Mutex
	calls         []exchangeCall
	acquires      int
	extends       int
	acquireAnswer func(n int) v4Reply
	extendAnswer  func(n int, attempt v4Attempt) v4Reply
	// acquireDelay advances the clock between the REQUEST send and the ACK.
	acquireDelay time.Duration
}

func (x *scriptedExchanger) acquire(_ context.Context, device string, _ []dhcpv4.Modifier) v4Reply {
	sent := x.rig.clk.Now()
	x.mu.Lock()
	x.calls = append(x.calls, exchangeCall{at: x.rig.offset(sent), acquire: true, device: device})
	n := x.acquires
	x.acquires++
	answer := x.acquireAnswer
	x.mu.Unlock()
	if answer == nil {
		return v4Reply{outcome: v4OutcomeFailed, sent: sent, err: fmt.Errorf("script: no acquire answer")}
	}
	reply := answer(n)
	reply.sent = sent
	if x.acquireDelay > 0 {
		x.rig.clk.Add(x.acquireDelay)
	}
	return reply
}

func (x *scriptedExchanger) extend(_ context.Context, attempt v4Attempt) v4Reply {
	sent := x.rig.clk.Now()
	x.mu.Lock()
	x.calls = append(x.calls, exchangeCall{at: x.rig.offset(sent), device: attempt.device, attempt: attempt})
	n := x.extends
	x.extends++
	answer := x.extendAnswer
	x.mu.Unlock()
	if answer == nil {
		return v4Reply{outcome: v4OutcomeNoAnswer, sent: sent}
	}
	reply := answer(n, attempt)
	reply.sent = sent
	return reply
}

func (x *scriptedExchanger) snapshot() []exchangeCall {
	x.mu.Lock()
	defer x.mu.Unlock()
	return append([]exchangeCall(nil), x.calls...)
}

// logCapture records every log record the worker emits.
type logCapture struct {
	mu      sync.Mutex
	records []capturedLog
}

// capturedLog is the part of a record the tests judge.
type capturedLog struct {
	level slog.Level
	msg   string
	attrs map[string]string // each attribute's value, as slog.Value.String renders it
}

func (h *logCapture) Enabled(context.Context, slog.Level) bool { return true }

func (h *logCapture) Handle(_ context.Context, r slog.Record) error { //nolint:gocritic // slog.Handler fixes the value parameter
	h.mu.Lock()
	defer h.mu.Unlock()
	attrs := make(map[string]string, r.NumAttrs())
	r.Attrs(func(a slog.Attr) bool {
		attrs[a.Key] = a.Value.String()
		return true
	})
	h.records = append(h.records, capturedLog{level: r.Level, msg: r.Message, attrs: attrs})
	return nil
}

func (h *logCapture) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *logCapture) WithGroup(string) slog.Handler      { return h }

// count is the number of records at level whose message contains text.
func (h *logCapture) count(level slog.Level, text string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, r := range h.records {
		if r.level == level && strings.Contains(r.msg, text) {
			n++
		}
	}
	return n
}

// countWith is the number of WARN records whose message contains text and
// whose attribute key renders as value.
func (h *logCapture) countWith(text, key, value string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, r := range h.records {
		if r.level == slog.LevelWarn && strings.Contains(r.msg, text) && r.attrs[key] == value {
			n++
		}
	}
	return n
}

// v4Rig runs one DHCPClient's v4 worker against the loop backend, a scripted
// exchanger and a fake clock. Tests using it MUST NOT run in parallel: the
// iface backend is process-global.
type v4Rig struct {
	t       *testing.T
	clk     *sim.FakeClock
	start   time.Time
	backend *loopBackend
	exch    *scriptedExchanger
	bus     *recordingBus
	logs    *logCapture
	client  *DHCPClient
	stopped bool
}

func newV4Rig(t *testing.T) *v4Rig {
	t.Helper()
	loopBackendOnce.Do(func() {
		loopBackendErr = iface.RegisterBackend(loopBackendName, func() (iface.Backend, error) {
			return loopBackendCurrent.Load(), nil
		})
	})
	if loopBackendErr != nil {
		t.Fatalf("register loop backend: %v", loopBackendErr)
	}

	// A fresh logical name per rig: the resolver caches bindings by name.
	logical := fmt.Sprintf("uplink%d", loopNameSeq.Add(1))
	backend := &loopBackend{logical: logical}
	loopBackendCurrent.Store(backend)
	if err := iface.LoadBackend(loopBackendName); err != nil {
		t.Fatalf("load loop backend: %v", err)
	}
	t.Cleanup(func() { _ = iface.CloseBackend() })

	logs := &logCapture{}
	prev := loggerPtr.Load()
	loggerPtr.Store(slog.New(logs))
	t.Cleanup(func() { loggerPtr.Store(prev) })

	start := time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(start)
	bus := &recordingBus{}
	client, err := newDHCPClient(logical, "0", bus, true, false, dHCPConfig{}, clk)
	if err != nil {
		t.Fatalf("newDHCPClient: %v", err)
	}
	r := &v4Rig{t: t, clk: clk, start: start, backend: backend, bus: bus, logs: logs, client: client}
	r.exch = &scriptedExchanger{rig: r}
	backend.now = func() time.Duration { return r.offset(clk.Now()) }
	client.v4Exchange = r.exch
	t.Cleanup(r.stop)
	return r
}

func (r *v4Rig) offset(at time.Time) time.Duration { return at.Sub(r.start) }

// startWorker starts the client.
func (r *v4Rig) startWorker() {
	r.t.Helper()
	if err := r.client.Start(); err != nil {
		r.t.Fatalf("Start: %v", err)
	}
}

// runUntil steps the fake clock from one armed deadline to the next, each
// time the worker has parked, until the next deadline lies beyond horizon or
// the worker parks with no deadline at all (an infinite lease).
func (r *v4Rig) runUntil(horizon time.Duration) {
	r.t.Helper()
	// The bound: a lease loop that arms a deadline but never advances it
	// would otherwise step forever.
	for range 10000 {
		if !r.clk.AwaitTimers(1, 2*time.Second) {
			return
		}
		next, ok := r.clk.NextTimer()
		if !ok || r.offset(next) > horizon {
			return
		}
		r.clk.Set(next)
	}
	r.t.Fatal("runUntil: the worker kept arming deadlines without reaching the horizon")
}

// stop stops the client; safe to call twice.
func (r *v4Rig) stop() {
	if r.stopped {
		return
	}
	r.stopped = true
	r.client.Stop()
}

// ops is the backend effects so far, as strings.
func (r *v4Rig) ops() []string {
	r.backend.mu.Lock()
	defer r.backend.mu.Unlock()
	out := make([]string, 0, len(r.backend.ops))
	for _, o := range r.backend.ops {
		out = append(out, o.op)
	}
	return out
}

// opTimes is the offsets of the backend effects starting with prefix.
func (r *v4Rig) opTimes(prefix string) []time.Duration {
	r.backend.mu.Lock()
	defer r.backend.mu.Unlock()
	var out []time.Duration
	for _, o := range r.backend.ops {
		if strings.HasPrefix(o.op, prefix+" ") {
			out = append(out, o.at)
		}
	}
	return out
}

// countOps counts backend effects starting with prefix.
func (r *v4Rig) countOps(prefix string) int {
	n := 0
	for _, op := range r.ops() {
		if strings.HasPrefix(op, prefix) {
			n++
		}
	}
	return n
}

// events is the published event types, in order.
func (r *v4Rig) events() []string {
	r.bus.mu.Lock()
	defer r.bus.mu.Unlock()
	out := make([]string, 0, len(r.bus.events))
	for _, ev := range r.bus.events {
		out = append(out, ev.eventType)
	}
	return out
}

func (r *v4Rig) countEvents(eventType string) int {
	n := 0
	for _, ev := range r.events() {
		if ev == eventType {
			n++
		}
	}
	return n
}

// extendTimes is the offsets of the extend calls, split by delivery.
func (r *v4Rig) extendTimes(delivery v4Delivery) []time.Duration {
	var out []time.Duration
	for _, c := range r.exch.snapshot() {
		if !c.acquire && c.attempt.delivery == delivery {
			out = append(out, c.at)
		}
	}
	return out
}

// acquireTimes is the offsets of the acquire calls.
func (r *v4Rig) acquireTimes() []time.Duration {
	var out []time.Duration
	for _, c := range r.exch.snapshot() {
		if c.acquire {
			out = append(out, c.at)
		}
	}
	return out
}

// testAck builds a DHCPACK for loopLeased from server. lease 0 leaves option
// 51 out; router nil leaves option 3 out.
func testAck(t *testing.T, server net.IP, lease time.Duration, router net.IP, mods ...dhcpv4.Modifier) *dhcpv4.DHCPv4 {
	t.Helper()
	all := []dhcpv4.Modifier{
		dhcpv4.WithMessageType(dhcpv4.MessageTypeAck),
		dhcpv4.WithYourIP(loopLeased),
		dhcpv4.WithOption(dhcpv4.OptServerIdentifier(server)),
		dhcpv4.WithOption(dhcpv4.OptSubnetMask(net.CIDRMask(24, 32))),
	}
	if lease > 0 {
		all = append(all, dhcpv4.WithOption(dhcpv4.OptIPAddressLeaseTime(lease)))
	}
	if router != nil {
		all = append(all, dhcpv4.WithOption(dhcpv4.OptRouter(router)))
	}
	ack, err := dhcpv4.New(append(all, mods...)...)
	if err != nil {
		t.Fatalf("build ack: %v", err)
	}
	return ack
}

// testNak builds a DHCPNAK from server carrying message (option 56).
func testNak(t *testing.T, server net.IP, message string) *dhcpv4.DHCPv4 {
	t.Helper()
	nak, err := dhcpv4.New(
		dhcpv4.WithMessageType(dhcpv4.MessageTypeNak),
		dhcpv4.WithOption(dhcpv4.OptServerIdentifier(server)),
		dhcpv4.WithOption(dhcpv4.OptMessage(message)),
	)
	if err != nil {
		t.Fatalf("build nak: %v", err)
	}
	return nak
}

func ackReply(msg *dhcpv4.DHCPv4) v4Reply { return v4Reply{outcome: v4OutcomeAck, msg: msg} }
func nakReply(msg *dhcpv4.DHCPv4) v4Reply { return v4Reply{outcome: v4OutcomeNak, msg: msg} }

// seconds converts a float number of seconds, the unit the ACs are written in.
func seconds(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

// Event type shorthands.
var (
	evAcquired = ifaceevents.EventDHCPAcquired
	evRenewed  = ifaceevents.EventDHCPRenewed
	evExpired  = ifaceevents.EventDHCPExpired
)
