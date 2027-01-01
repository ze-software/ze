// VPP FIB apply: the install/withdraw/replace pipeline driven through scripted
// fakes (a mock api.Channel for the GoVPP backend, and the in-package mock
// backends) -- covering single-path, ECMP/rich, MPLS-labeled and SRv6 routes,
// the installed-route bookkeeping, flush-on-shutdown, and the route-count
// metrics that installs/updates/removals maintain. No real VPP daemon is used.
package fibvpp

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/fib"
	"go.fd.io/govpp/binapi/fib_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/mpls"
	"go.fd.io/govpp/core"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/privilege"
)

// --- shared fakes and helpers ---

// testChannel is a mock api.Channel that captures the last SendRequest message
// and returns a configurable reply via ReceiveReply.
type testChannel struct {
	mu          sync.Mutex
	lastRequest api.Message
	requests    []api.Message // every request, in order
	retval      int32         // reply retval for IPRouteAddDelV2Reply and the MPLS replies
	sendErr     error         // error returned by ReceiveReply
	closed      bool
	mplsDump    []mpls.MplsRoute // what an MplsRouteDump answers (mplsstale_test.go)
	// ipTables and ipDump are what an IPTableDump and an IPRouteV2Dump answer
	// (routesource_test.go): ipDump holds every route of every source, and a
	// dump lists only those of the table and source it names, as VPP's
	// fib_table_walk_w_src does. ipDumpErr fails the route dump alone.
	ipTables  []ip.IPTable
	ipDump    []ip.IPRouteV2
	ipDumpErr error
	// bestSource names the source VPP answers a dump of the prefix with, when
	// another one is ahead of the source the dump asks for.
	bestSource map[netip.Prefix]uint8
	// fibSources is what a FibSourceDump answers; fibSourceAddID the id a
	// FibSourceAdd is given.
	fibSources     []fib.FibSource
	fibSourceAddID uint8
	// delRetval is the retval of an IPRouteAddDelV2 delete of a prefix in it,
	// so one leftover can be refused while the others are removed.
	delRetval map[netip.Prefix]int32
	// silent holds the prefixes whose IPRouteAddDelV2 gets no answer, as GoVPP
	// reports it once the reply timeout passed.
	silent map[netip.Prefix]bool
	// routeLookups answers IPRouteLookupV2 by next-hop address when non-nil.
	routeLookups map[netip.Addr]ip.IPRouteLookupV2Reply
}

// stillConnected is the connection state of a VPP that never goes away.
func stillConnected() bool { return false }

// openBoundWriter is the writer the plugin opens on ch, with `fib vpp table-id`
// 0 and no durable store. lost says whether its connection is gone.
func openBoundWriter(t *testing.T, ch *testChannel, lost func() bool) *fibVPP {
	t.Helper()
	ch.fibSourceAddID = testRouteSourceID
	f, err := openFibVPPWriterOn(newWriterChannel(ch, lost), 0, nil, nil)
	require.NoError(t, err)
	return f
}

// testRouteSourceID is the FIB source id testRouteSource binds, distinct
// from FIB_SOURCE_API and from 0 (which VPP reads as FIB_SOURCE_API).
const testRouteSourceID = 42

// testRouteSource is fib-vpp's FIB source bound to ch, as openRouteSource
// would return it for a VPP that already holds the source, and the one of the API
// clients behind it.
func testRouteSource(ch *testChannel) *routeSource {
	return &routeSource{ch: ch, id: testRouteSourceID, priority: fibSourcePriority,
		priorities: map[uint8]uint8{fibSourceAPI: 0x80, testRouteSourceID: fibSourcePriority}}
}

var _ api.Channel = (*testChannel)(nil)

type testRequestCtx struct {
	ch  *testChannel
	req api.Message
}

// ReceiveReply answers as GoVPP does: it decodes the reply, and returns a retval
// other than zero as an api.VPPApiError too (core.Channel processReply).
func (r *testRequestCtx) ReceiveReply(msg api.Message) error {
	if r.ch.sendErr != nil {
		return r.ch.sendErr
	}
	retval := r.ch.retval
	switch reply := msg.(type) {
	case *ip.IPRouteAddDelV2Reply:
		if req, ok := r.req.(*ip.IPRouteAddDelV2); ok {
			if prefix, err := fromVPPPrefix(req.Route.Prefix); err == nil {
				if r.ch.silent[prefix] {
					return core.ErrReplyTimeout
				}
				if refusal, refused := r.ch.delRetval[prefix]; refused && !req.IsAdd {
					retval = refusal
				}
			}
		}
		reply.Retval = retval
	case *ip.IPRouteLookupV2Reply:
		if req, ok := r.req.(*ip.IPRouteLookupV2); ok && r.ch.routeLookups != nil {
			if prefix, err := fromVPPPrefix(req.Prefix); err == nil {
				if configured, found := r.ch.routeLookups[prefix.Addr()]; found {
					*reply = configured
					return api.RetvalToVPPApiError(reply.Retval)
				}
			}
		}
		reply.Retval = retval
	case *fib.FibSourceAddReply:
		reply.Retval = retval
		reply.ID = r.ch.fibSourceAddID
	case *mpls.MplsRouteAddDelReply:
		reply.Retval = retval
	case *mpls.MplsTableAddDelReply:
		reply.Retval = retval
	case *mpls.SwInterfaceSetMplsEnableReply:
		reply.Retval = retval
	}
	return api.RetvalToVPPApiError(retval)
}

func (c *testChannel) SendRequest(msg api.Message) api.RequestCtx {
	c.mu.Lock()
	c.lastRequest = msg
	c.requests = append(c.requests, msg)
	c.mu.Unlock()
	return &testRequestCtx{ch: c, req: msg}
}

func (c *testChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	c.mu.Lock()
	c.requests = append(c.requests, msg)
	c.mu.Unlock()
	switch msg.(type) {
	case *ip.IPTableDump, *ip.IPRouteV2Dump, *fib.FibSourceDump:
		return &testIPDumpCtx{ch: c, msg: msg}
	}
	return &testMPLSDumpCtx{ch: c, msg: msg}
}
func (c *testChannel) SubscribeNotification(chan api.Message, api.Message) (api.SubscriptionCtx, error) {
	return nil, nil //nolint:nilnil // test stub, never called
}
func (c *testChannel) SetReplyTimeout(time.Duration)          {}
func (c *testChannel) CheckCompatiblity(...api.Message) error { return nil }
func (c *testChannel) Close() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
}

func (c *testChannel) snapshotRequests() []api.Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]api.Message(nil), c.requests...)
}

// testGauge records Set calls for assertions.
type testGauge struct {
	mu  sync.Mutex
	val float64
}

func (g *testGauge) Set(v float64) { g.mu.Lock(); g.val = v; g.mu.Unlock() }
func (g *testGauge) Inc()          { g.mu.Lock(); g.val++; g.mu.Unlock() }
func (g *testGauge) Dec()          { g.mu.Lock(); g.val--; g.mu.Unlock() }
func (g *testGauge) Add(v float64) { g.mu.Lock(); g.val += v; g.mu.Unlock() }
func (g *testGauge) get() float64  { g.mu.Lock(); defer g.mu.Unlock(); return g.val }

// testCounter records Inc/Add calls for assertions.
type testCounter struct {
	mu  sync.Mutex
	val float64
}

func (c *testCounter) Inc()          { c.mu.Lock(); c.val++; c.mu.Unlock() }
func (c *testCounter) Add(v float64) { c.mu.Lock(); c.val += v; c.mu.Unlock() }
func (c *testCounter) get() float64  { c.mu.Lock(); defer c.mu.Unlock(); return c.val }

// fibTestRegistry returns collectable metrics for fibvpp test assertions.
type fibTestRegistry struct {
	gauges   map[string]*testGauge
	counters map[string]*testCounter
}

func newFibTestRegistry() *fibTestRegistry {
	return &fibTestRegistry{
		gauges:   make(map[string]*testGauge),
		counters: make(map[string]*testCounter),
	}
}

func (r *fibTestRegistry) Counter(name, _ string) metrics.Counter {
	c := &testCounter{}
	r.counters[name] = c
	return c
}

func (r *fibTestRegistry) Gauge(name, _ string) metrics.Gauge {
	g := &testGauge{}
	r.gauges[name] = g
	return g
}

func (r *fibTestRegistry) CounterVec(name, _ string, _ []string) metrics.CounterVec { return nil }
func (r *fibTestRegistry) GaugeVec(name, _ string, _ []string) metrics.GaugeVec     { return nil }
func (r *fibTestRegistry) Histogram(_, _ string, _ []float64) metrics.Histogram     { return nil }
func (r *fibTestRegistry) HistogramVec(_, _ string, _ []float64, _ []string) metrics.HistogramVec {
	return nil
}

func makeBatch(changes ...incomingChange) *incomingBatch {
	return &incomingBatch{
		Family:  family.IPv4Unicast,
		Changes: changes,
	}
}

type mockSRv6Backend struct {
	steers    []srv6SteerOp
	delSteers []netip.Prefix
	err       error
}

type srv6SteerOp struct {
	prefix  netip.Prefix
	sid     netip.Addr
	tableID uint32
}

func (m *mockSRv6Backend) addSRv6Steer(prefix netip.Prefix, sid netip.Addr, tableID uint32) error {
	if m.err != nil {
		return m.err
	}
	m.steers = append(m.steers, srv6SteerOp{prefix, sid, tableID})
	return nil
}

func (m *mockSRv6Backend) delSRv6Steer(prefix netip.Prefix, _ uint32) error {
	if m.err != nil {
		return m.err
	}
	m.delSteers = append(m.delSteers, prefix)
	return nil
}

// parseBatch is a test helper that builds a typed (system-rib, best-change)
// batch from a JSON literal. The bus delivers typed batches at runtime; tests
// keep using JSON literals for readability.
func parseBatch(t *testing.T, payload string) *incomingBatch {
	t.Helper()
	var b incomingBatch
	if err := json.Unmarshal([]byte(payload), &b); err != nil {
		t.Fatalf("parseBatch: %v\npayload: %s", err, payload)
	}
	return &b
}

// newFibVPPWithMPLS creates a fibVPP with both IP and MPLS backends for testing.
func newFibVPPWithMPLS(ip vppBackend, mpls mplsBackend) *fibVPP {
	f := newFibVPP(ip)
	f.mplsBackend = mpls
	return f
}

// --- govppBackend via mock channel tests ---

func TestBackendAddRoute(t *testing.T) {
	// VALIDATES: AC-1 -- addRoute sends ip_route_add_del_v2 with IsAdd=true
	ch := &testChannel{}
	b := newGovppBackend(ch, 0, testRouteSource(ch))

	err := b.addRoute(netip.MustParsePrefix("10.0.0.0/24"), netip.MustParseAddr("192.168.1.1"))
	if err != nil {
		t.Fatalf("addRoute: %v", err)
	}

	req, ok := ch.lastRequest.(*ip.IPRouteAddDelV2)
	if !ok {
		t.Fatalf("lastRequest type: got %T, want *ip.IPRouteAddDelV2", ch.lastRequest)
	}
	if !req.IsAdd {
		t.Error("IsAdd: got false, want true")
	}
	if req.Route.NPaths != 1 {
		t.Errorf("NPaths: got %d, want 1", req.Route.NPaths)
	}
	if len(req.Route.Paths) != 1 {
		t.Fatalf("Paths len: got %d, want 1", len(req.Route.Paths))
	}
}

func TestBackendDelRoute(t *testing.T) {
	// VALIDATES: AC-2 -- delRoute sends ip_route_add_del_v2 with IsAdd=false, no paths
	ch := &testChannel{}
	b := newGovppBackend(ch, 0, testRouteSource(ch))

	err := b.delRoute(netip.MustParsePrefix("10.0.0.0/24"))
	if err != nil {
		t.Fatalf("delRoute: %v", err)
	}

	req, ok := ch.lastRequest.(*ip.IPRouteAddDelV2)
	if !ok {
		t.Fatalf("lastRequest type: got %T", ch.lastRequest)
	}
	if req.IsAdd {
		t.Error("IsAdd: got true, want false")
	}
	if req.Route.NPaths != 0 {
		t.Errorf("NPaths: got %d, want 0 for delete", req.Route.NPaths)
	}
	if req.Route.Paths != nil {
		t.Errorf("Paths: got %v, want nil for delete", req.Route.Paths)
	}
}

func TestBackendReplaceRoute(t *testing.T) {
	// VALIDATES: AC-3 -- replaceRoute sends IsAdd=true (VPP overwrites)
	ch := &testChannel{}
	b := newGovppBackend(ch, 0, testRouteSource(ch))

	err := b.replaceRoute(netip.MustParsePrefix("10.0.0.0/24"), netip.MustParseAddr("10.10.10.1"))
	if err != nil {
		t.Fatalf("replaceRoute: %v", err)
	}

	req, ok := ch.lastRequest.(*ip.IPRouteAddDelV2)
	if !ok {
		t.Fatalf("lastRequest type: got %T", ch.lastRequest)
	}
	if !req.IsAdd {
		t.Error("replace should use IsAdd=true")
	}
}

func TestBackendVRFTableID(t *testing.T) {
	// VALIDATES: AC-9 -- table-id propagated to VPP request
	ch := &testChannel{}
	b := newGovppBackend(ch, 42, testRouteSource(ch))

	err := b.addRoute(netip.MustParsePrefix("10.0.0.0/24"), netip.MustParseAddr("1.1.1.1"))
	if err != nil {
		t.Fatalf("addRoute: %v", err)
	}

	req, ok := ch.lastRequest.(*ip.IPRouteAddDelV2)
	if !ok {
		t.Fatalf("lastRequest type: got %T", ch.lastRequest)
	}
	if req.Route.TableID != 42 {
		t.Errorf("TableID: got %d, want 42", req.Route.TableID)
	}
}

func TestBackendRetvalError(t *testing.T) {
	// VALIDATES: VPP retval != 0 produces error
	ch := &testChannel{retval: -1}
	b := newGovppBackend(ch, 0, testRouteSource(ch))

	err := b.addRoute(netip.MustParsePrefix("10.0.0.0/24"), netip.MustParseAddr("1.1.1.1"))
	if err == nil {
		t.Fatal("expected error for retval=-1")
	}
}

func TestBackendSendError(t *testing.T) {
	// VALIDATES: GoVPP send error propagated
	ch := &testChannel{sendErr: fmt.Errorf("connection lost")}
	b := newGovppBackend(ch, 0, testRouteSource(ch))

	err := b.addRoute(netip.MustParsePrefix("10.0.0.0/24"), netip.MustParseAddr("1.1.1.1"))
	if err == nil {
		t.Fatal("expected error for send failure")
	}
}

func TestBackendClose(t *testing.T) {
	// VALIDATES: AC-10 -- close releases channel
	ch := &testChannel{}
	b := newGovppBackend(ch, 0, testRouteSource(ch))

	err := b.close()
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if !ch.closed {
		t.Error("channel not closed")
	}
}

func TestBackendIPv4PrefixConversion(t *testing.T) {
	// VALIDATES: AC-7 -- IPv4 prefix in ip_route_add_del_v2 has correct AF and length
	ch := &testChannel{}
	b := newGovppBackend(ch, 0, testRouteSource(ch))

	_ = b.addRoute(netip.MustParsePrefix("172.16.0.0/12"), netip.MustParseAddr("10.0.0.1"))

	req, ok := ch.lastRequest.(*ip.IPRouteAddDelV2)
	if !ok {
		t.Fatalf("lastRequest type: got %T", ch.lastRequest)
	}
	if req.Route.Prefix.Address.Af != ip_types.ADDRESS_IP4 {
		t.Errorf("Prefix AF: got %d, want ADDRESS_IP4", req.Route.Prefix.Address.Af)
	}
	if req.Route.Prefix.Len != 12 {
		t.Errorf("Prefix Len: got %d, want 12", req.Route.Prefix.Len)
	}
}

func TestBackendIPv6PrefixConversion(t *testing.T) {
	// VALIDATES: AC-8 -- IPv6 prefix in ip_route_add_del_v2 has correct AF and length
	ch := &testChannel{}
	b := newGovppBackend(ch, 0, testRouteSource(ch))

	_ = b.addRoute(netip.MustParsePrefix("2001:db8::/32"), netip.MustParseAddr("fe80::1"))

	req, ok := ch.lastRequest.(*ip.IPRouteAddDelV2)
	if !ok {
		t.Fatalf("lastRequest type: got %T", ch.lastRequest)
	}
	if req.Route.Prefix.Address.Af != ip_types.ADDRESS_IP6 {
		t.Errorf("Prefix AF: got %d, want ADDRESS_IP6", req.Route.Prefix.Address.Af)
	}
	if req.Route.Prefix.Len != 32 {
		t.Errorf("Prefix Len: got %d, want 32", req.Route.Prefix.Len)
	}
	if req.Route.Paths[0].Proto != fib_types.FIB_API_PATH_NH_PROTO_IP6 {
		t.Errorf("Path Proto: got %d, want FIB_API_PATH_NH_PROTO_IP6", req.Route.Paths[0].Proto)
	}
}

// --- processEvent pipeline tests ---

func TestProcessEventAdd(t *testing.T) {
	// VALIDATES: AC-1 -- add action programs VPP FIB route
	// PREVENTS: route not installed on add event
	mock := &mockBackend{}
	f := newFibVPP(mock)

	f.processEvent(parseBatch(t, `{"family":"ipv4/unicast","changes":[{"action":"add","prefix":"10.0.0.0/24","next-hop":"192.168.1.1","protocol":"bgp","table-id":254}]}`))

	if len(mock.adds) != 1 {
		t.Fatalf("expected 1 add, got %d", len(mock.adds))
	}
	if mock.adds[0].prefix != netip.MustParsePrefix("10.0.0.0/24") {
		t.Errorf("wrong prefix: %v", mock.adds[0].prefix)
	}
	if mock.adds[0].nextHop != netip.MustParseAddr("192.168.1.1") {
		t.Errorf("wrong next-hop: %v", mock.adds[0].nextHop)
	}
	if f.installed[srv6RouteKey{prefix: netip.MustParsePrefix("10.0.0.0/24")}].nextHop != "192.168.1.1" {
		t.Errorf("installed map not updated")
	}
}

func TestProcessEventDel(t *testing.T) {
	// VALIDATES: AC-2 -- withdraw action removes VPP FIB route
	// PREVENTS: route lingering after withdraw
	mock := &mockBackend{}
	f := newFibVPP(mock)
	f.installed[srv6RouteKey{prefix: netip.MustParsePrefix("10.0.0.0/24")}] = installedRoute{nextHop: "192.168.1.1"}

	f.processEvent(parseBatch(t, `{"family":"ipv4/unicast","changes":[{"action":"withdraw","prefix":"10.0.0.0/24","protocol":"bgp","table-id":254}]}`))

	if len(mock.dels) != 1 {
		t.Fatalf("expected 1 del, got %d", len(mock.dels))
	}
	if mock.dels[0] != netip.MustParsePrefix("10.0.0.0/24") {
		t.Errorf("wrong prefix: %v", mock.dels[0])
	}
	if _, ok := f.installed[srv6RouteKey{prefix: netip.MustParsePrefix("10.0.0.0/24")}]; ok {
		t.Error("installed map should not contain deleted prefix")
	}
}

func TestProcessEventReplace(t *testing.T) {
	// VALIDATES: AC-3 -- update action replaces VPP FIB route
	// PREVENTS: stale next-hop after update
	mock := &mockBackend{}
	f := newFibVPP(mock)
	f.installed[srv6RouteKey{prefix: netip.MustParsePrefix("10.0.0.0/24")}] = installedRoute{nextHop: "192.168.1.1"}

	f.processEvent(parseBatch(t, `{"family":"ipv4/unicast","changes":[{"action":"update","prefix":"10.0.0.0/24","next-hop":"192.168.2.2","protocol":"bgp","table-id":254}]}`))

	if len(mock.replaces) != 1 {
		t.Fatalf("expected 1 replace, got %d", len(mock.replaces))
	}
	if mock.replaces[0].nextHop != netip.MustParseAddr("192.168.2.2") {
		t.Errorf("wrong next-hop: %v", mock.replaces[0].nextHop)
	}
	if f.installed[srv6RouteKey{prefix: netip.MustParsePrefix("10.0.0.0/24")}].nextHop != "192.168.2.2" {
		t.Errorf("installed map not updated to new next-hop")
	}
}

func TestProcessEventBatch(t *testing.T) {
	// VALIDATES: AC-4 -- multiple changes in one event processed
	// PREVENTS: only first change processed
	mock := &mockBackend{}
	f := newFibVPP(mock)

	f.processEvent(parseBatch(t, `{"family":"ipv4/unicast","changes":[
		{"action":"add","prefix":"10.0.0.0/24","next-hop":"1.1.1.1","protocol":"bgp","table-id":254},
		{"action":"add","prefix":"10.0.1.0/24","next-hop":"2.2.2.2","protocol":"bgp","table-id":254},
		{"action":"add","prefix":"10.0.2.0/24","next-hop":"3.3.3.3","protocol":"bgp","table-id":254}
	]}`))

	if len(mock.adds) != 3 {
		t.Fatalf("expected 3 adds, got %d", len(mock.adds))
	}
	if len(f.installed) != 3 {
		t.Errorf("expected 3 installed, got %d", len(f.installed))
	}
}

func TestProcessEventReplay(t *testing.T) {
	// VALIDATES: AC-5 -- replay flag processes all routes as adds
	// PREVENTS: replay routes treated differently
	mock := &mockBackend{}
	f := newFibVPP(mock)

	f.processEvent(parseBatch(t, `{"family":"ipv4/unicast","replay":true,"changes":[
		{"action":"add","prefix":"10.0.0.0/24","next-hop":"1.1.1.1","protocol":"bgp","table-id":254},
		{"action":"add","prefix":"10.0.1.0/24","next-hop":"2.2.2.2","protocol":"bgp","table-id":254}
	]}`))

	if len(mock.adds) != 2 {
		t.Fatalf("expected 2 adds on replay, got %d", len(mock.adds))
	}
}

func TestProcessEventIPv6(t *testing.T) {
	// VALIDATES: AC-8 -- IPv6 prefix programmed correctly
	// PREVENTS: IPv6 addresses mishandled
	mock := &mockBackend{}
	f := newFibVPP(mock)

	f.processEvent(parseBatch(t, `{"family":"ipv6/unicast","changes":[{"action":"add","prefix":"2001:db8::/32","next-hop":"fe80::1","protocol":"bgp","table-id":254}]}`))

	if len(mock.adds) != 1 {
		t.Fatalf("expected 1 add, got %d", len(mock.adds))
	}
	if mock.adds[0].prefix != netip.MustParsePrefix("2001:db8::/32") {
		t.Errorf("wrong IPv6 prefix: %v", mock.adds[0].prefix)
	}
	if mock.adds[0].nextHop != netip.MustParseAddr("fe80::1") {
		t.Errorf("wrong IPv6 next-hop: %v", mock.adds[0].nextHop)
	}
}

func TestInstalledMapTracking(t *testing.T) {
	// VALIDATES: installed map correctly tracks state
	// PREVENTS: stale entries, missing entries
	mock := &mockBackend{}
	f := newFibVPP(mock)

	// Add two routes.
	f.processEvent(parseBatch(t, `{"family":"ipv4/unicast","changes":[
		{"action":"add","prefix":"10.0.0.0/24","next-hop":"1.1.1.1","protocol":"bgp","table-id":254},
		{"action":"add","prefix":"10.0.1.0/24","next-hop":"2.2.2.2","protocol":"bgp","table-id":254}
	]}`))
	if len(f.installed) != 2 {
		t.Fatalf("expected 2 installed, got %d", len(f.installed))
	}

	// Withdraw one.
	f.processEvent(parseBatch(t, `{"family":"ipv4/unicast","changes":[{"action":"withdraw","prefix":"10.0.0.0/24","protocol":"bgp","table-id":254}]}`))
	if len(f.installed) != 1 {
		t.Fatalf("expected 1 installed after withdraw, got %d", len(f.installed))
	}
	if _, ok := f.installed[srv6RouteKey{prefix: netip.MustParsePrefix("10.0.1.0/24")}]; !ok {
		t.Error("remaining route should still be installed")
	}
}

func TestProcessEventNilBatch(t *testing.T) {
	// VALIDATES: nil batch handled gracefully
	// PREVENTS: panic on nil payload (no-op contract for typed delivery)
	mock := &mockBackend{}
	f := newFibVPP(mock)

	f.processEvent(nil)

	if len(mock.adds) != 0 {
		t.Error("should not process anything from nil batch")
	}
}

func TestProcessEventBackendError(t *testing.T) {
	// VALIDATES: backend errors logged, processing continues
	// PREVENTS: one failed route blocking the rest
	mock := &mockBackend{err: fmt.Errorf("vpp api error")}
	f := newFibVPP(mock)

	f.processEvent(parseBatch(t, `{"family":"ipv4/unicast","changes":[
		{"action":"add","prefix":"10.0.0.0/24","next-hop":"1.1.1.1","protocol":"bgp","table-id":254},
		{"action":"add","prefix":"10.0.1.0/24","next-hop":"2.2.2.2","protocol":"bgp","table-id":254}
	]}`))

	// Both adds attempted despite errors.
	if len(mock.adds) != 0 {
		t.Error("mock with error should not record adds")
	}
	// Installed map should not contain failed routes.
	if len(f.installed) != 0 {
		t.Error("installed map should be empty when backend fails")
	}
}

func TestFlushRoutes(t *testing.T) {
	// VALIDATES: AC-10 -- clean shutdown flushes routes
	// PREVENTS: stale routes in VPP after plugin stop
	mock := &mockBackend{}
	f := newFibVPP(mock)

	// Add routes.
	f.processEvent(parseBatch(t, `{"family":"ipv4/unicast","changes":[
		{"action":"add","prefix":"10.0.0.0/24","next-hop":"1.1.1.1","protocol":"bgp","table-id":254},
		{"action":"add","prefix":"10.0.1.0/24","next-hop":"2.2.2.2","protocol":"bgp","table-id":254}
	]}`))

	f.flushRoutes()

	if len(mock.dels) != 2 {
		t.Errorf("expected 2 deletes on flush, got %d", len(mock.dels))
	}
	if len(f.installed) != 0 {
		t.Error("installed map should be empty after flush")
	}
}

func TestShowInstalled(t *testing.T) {
	// VALIDATES: show command returns JSON
	// PREVENTS: empty or malformed show output
	mock := &mockBackend{}
	f := newFibVPP(mock)

	f.processEvent(parseBatch(t, `{"family":"ipv4/unicast","changes":[{"action":"add","prefix":"10.0.0.0/24","next-hop":"1.1.1.1","protocol":"bgp","table-id":254}]}`))

	out := f.showInstalled()
	if out == "[]" || out == "" {
		t.Errorf("expected non-empty show output, got %q", out)
	}
}

// VALIDATES: AC-5 -- ECMP with multiple paths uses rich route.
func TestVPPMultiPath(t *testing.T) {
	mock := &mockBackend{}
	f := newFibVPP(mock)

	batch := &incomingBatch{
		Family: family.IPv4Unicast,
		Changes: []incomingChange{
			{
				Action:   routeaction.Add,
				Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
				NextHop:  netip.MustParseAddr("192.168.1.1"),
				Protocol: "bgp",
				TableID:  testMainTable,
				ECMPPaths: []sysribevents.ECMPPath{
					{NextHop: netip.MustParseAddr("192.168.1.2"), Weight: 1},
					{NextHop: netip.MustParseAddr("192.168.1.3"), Weight: 1},
				},
			},
		},
	}
	f.processEvent(batch)

	if len(mock.richAdds) != 1 {
		t.Fatalf("expected 1 rich add, got %d", len(mock.richAdds))
	}
	op := mock.richAdds[0]
	if len(op.ecmpPaths) != 2 {
		t.Errorf("expected 2 ECMP paths, got %d", len(op.ecmpPaths))
	}
	if op.prefix != netip.MustParsePrefix("10.0.0.0/24") {
		t.Errorf("wrong prefix: %v", op.prefix)
	}
	if op.nextHop != netip.MustParseAddr("192.168.1.1") {
		t.Errorf("wrong primary next-hop: %v", op.nextHop)
	}
}

// VALIDATES: AC-9 -- TableID passed through to rich route.
func TestVPPTable(t *testing.T) {
	mock := &mockBackend{}
	f := newFibVPP(mock)

	batch := &incomingBatch{
		Family: family.IPv4Unicast,
		Changes: []incomingChange{
			{
				Action:   routeaction.Add,
				Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
				NextHop:  netip.MustParseAddr("192.168.1.1"),
				Protocol: "bgp",
				TableID:  1001,
				ECMPPaths: []sysribevents.ECMPPath{
					{NextHop: netip.MustParseAddr("192.168.1.2"), Weight: 1},
				},
			},
		},
	}
	f.processEvent(batch)

	if len(mock.richAdds) != 1 {
		t.Fatalf("expected 1 rich add, got %d", len(mock.richAdds))
	}
	if mock.richAdds[0].tableID != 1001 {
		t.Errorf("tableID = %d, want 1001", mock.richAdds[0].tableID)
	}
}

// VALIDATES: AC-6/7 -- RouteType blackhole/unreachable/prohibit uses rich route with correct type.
func TestVPPRouteType(t *testing.T) {
	tests := []struct {
		name      string
		routeType sysribevents.RouteType
	}{
		{"blackhole", sysribevents.RouteTypeBlackhole},
		{"unreachable", sysribevents.RouteTypeUnreachable},
		{"prohibit", sysribevents.RouteTypeProhibit},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := &mockBackend{}
			f := newFibVPP(mock)

			batch := &incomingBatch{
				Family: family.IPv4Unicast,
				Changes: []incomingChange{
					{
						Action:    routeaction.Add,
						Prefix:    netip.MustParsePrefix("10.0.0.0/24"),
						Protocol:  "bgp",
						RouteType: tt.routeType,
						TableID:   testMainTable,
					},
				},
			}
			f.processEvent(batch)

			if len(mock.richAdds) != 1 {
				t.Fatalf("expected 1 rich add, got %d", len(mock.richAdds))
			}
			if mock.richAdds[0].routeType != tt.routeType {
				t.Errorf("routeType = %d, want %d", mock.richAdds[0].routeType, tt.routeType)
			}
		})
	}
}

// VALIDATES: AC-8 -- Metric propagated to rich route.
func TestVPPMetric(t *testing.T) {
	mock := &mockBackend{}
	f := newFibVPP(mock)

	batch := &incomingBatch{
		Family: family.IPv4Unicast,
		Changes: []incomingChange{
			{
				Action:   routeaction.Add,
				Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
				NextHop:  netip.MustParseAddr("192.168.1.1"),
				Protocol: "bgp",
				Metric:   100,
				TableID:  testMainTable,
			},
		},
	}
	f.processEvent(batch)

	if len(mock.richAdds) != 1 {
		t.Fatalf("expected 1 rich add, got %d", len(mock.richAdds))
	}
	if mock.richAdds[0].metric != 100 {
		t.Errorf("metric = %d, want 100", mock.richAdds[0].metric)
	}
}

// VALIDATES: AC-9 -- TableID on single-path route uses rich route.
func TestVPPTableSinglePath(t *testing.T) {
	mock := &mockBackend{}
	f := newFibVPP(mock)

	batch := &incomingBatch{
		Family: family.IPv4Unicast,
		Changes: []incomingChange{
			{
				Action:   routeaction.Add,
				Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
				NextHop:  netip.MustParseAddr("192.168.1.1"),
				Protocol: "bgp",
				TableID:  1001,
			},
		},
	}
	f.processEvent(batch)

	if len(mock.richAdds) != 1 {
		t.Fatalf("expected 1 rich add, got %d", len(mock.richAdds))
	}
	if mock.richAdds[0].tableID != 1001 {
		t.Errorf("tableID = %d, want 1001", mock.richAdds[0].tableID)
	}
	if len(mock.adds) != 0 {
		t.Error("single-path with tableID should not use legacy addRoute")
	}
}

// VALIDATES: AC-9 -- TableID on withdraw uses rich delete.
func TestVPPTableDelete(t *testing.T) {
	mock := &mockBackend{}
	f := newFibVPP(mock)
	f.installed[srv6RouteKey{prefix: netip.MustParsePrefix("10.0.0.0/24"), table: 1001}] = installedRoute{nextHop: "192.168.1.1"}

	batch := &incomingBatch{
		Family: family.IPv4Unicast,
		Changes: []incomingChange{
			{
				Action:   routeaction.Withdraw,
				Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
				Protocol: "bgp",
				TableID:  1001,
			},
		},
	}
	f.processEvent(batch)

	if len(mock.richDels) != 1 {
		t.Fatalf("expected 1 rich del, got %d", len(mock.richDels))
	}
	if mock.richDels[0].tableID != 1001 {
		t.Errorf("tableID = %d, want 1001", mock.richDels[0].tableID)
	}
	if len(mock.dels) != 0 {
		t.Error("withdraw with tableID should not use legacy delRoute")
	}
}

// VALIDATES: AC-6 -- RouteType update uses rich replace.
func TestVPPRouteTypeUpdate(t *testing.T) {
	mock := &mockBackend{}
	f := newFibVPP(mock)
	f.installed[srv6RouteKey{prefix: netip.MustParsePrefix("10.0.0.0/24")}] = installedRoute{nextHop: "192.168.1.1"}

	batch := &incomingBatch{
		Family: family.IPv4Unicast,
		Changes: []incomingChange{
			{
				Action:    routeaction.Update,
				Prefix:    netip.MustParsePrefix("10.0.0.0/24"),
				Protocol:  "bgp",
				RouteType: sysribevents.RouteTypeBlackhole,
				TableID:   testMainTable,
			},
		},
	}
	f.processEvent(batch)

	if len(mock.richReplaces) != 1 {
		t.Fatalf("expected 1 rich replace, got %d", len(mock.richReplaces))
	}
	if mock.richReplaces[0].routeType != sysribevents.RouteTypeBlackhole {
		t.Errorf("routeType = %d, want blackhole(%d)", mock.richReplaces[0].routeType, sysribevents.RouteTypeBlackhole)
	}
}

// VALIDATES: plain single-path route still uses addRoute.
func TestVPPSinglePathLegacy(t *testing.T) {
	mock := &mockBackend{}
	f := newFibVPP(mock)

	batch := &incomingBatch{
		Family: family.IPv4Unicast,
		Changes: []incomingChange{
			{
				Action:   routeaction.Add,
				Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
				NextHop:  netip.MustParseAddr("192.168.1.1"),
				Protocol: "bgp",
				TableID:  testMainTable,
			},
		},
	}
	f.processEvent(batch)

	if len(mock.adds) != 1 {
		t.Fatalf("expected 1 add, got %d", len(mock.adds))
	}
	if len(mock.richAdds) != 0 {
		t.Error("single-path route should not use rich route")
	}
}

// --- SRv6 steering tests ---

func TestSRv6SteerAdd(t *testing.T) {
	mock := &mockSRv6Backend{}
	f := newFibVPP(&mockBackend{})
	f.srv6Backend = mock

	sid := netip.MustParseAddr("2001:db8::1")
	prefix := netip.MustParsePrefix("10.0.0.0/24")

	f.processEvent(&sysribevents.BestChangeBatch{
		Changes: []sysribevents.BestChangeEntry{{
			Action:  routeaction.Add,
			Prefix:  prefix,
			NextHop: netip.MustParseAddr("192.0.2.1"),
			SRv6SID: sid,
			TableID: testMainTable,
		}},
	})

	if len(mock.steers) != 1 {
		t.Fatalf("expected 1 steer, got %d", len(mock.steers))
	}
	if mock.steers[0].sid != sid {
		t.Errorf("sid = %v, want %v", mock.steers[0].sid, sid)
	}
	if mock.steers[0].prefix != prefix {
		t.Errorf("prefix = %v, want %v", mock.steers[0].prefix, prefix)
	}
	if !f.srv6Installed[srv6RouteKey{prefix: prefix}] {
		t.Error("prefix not tracked in srv6Installed")
	}
}

func TestSRv6SteerWithdraw(t *testing.T) {
	mock := &mockSRv6Backend{}
	f := newFibVPP(&mockBackend{})
	f.srv6Backend = mock

	prefix := netip.MustParsePrefix("10.0.0.0/24")
	f.srv6Installed[srv6RouteKey{prefix: prefix}] = true

	f.processEvent(&sysribevents.BestChangeBatch{
		Changes: []sysribevents.BestChangeEntry{{
			Action:  routeaction.Withdraw,
			Prefix:  prefix,
			TableID: testMainTable,
		}},
	})

	if len(mock.delSteers) != 1 {
		t.Fatalf("expected 1 del, got %d", len(mock.delSteers))
	}
	if mock.delSteers[0] != prefix {
		t.Errorf("del prefix = %v, want %v", mock.delSteers[0], prefix)
	}
	if f.srv6Installed[srv6RouteKey{prefix: prefix}] {
		t.Error("prefix still tracked after withdraw")
	}
}

func TestSRv6ZeroSIDSkipped(t *testing.T) {
	mock := &mockSRv6Backend{}
	backend := &mockBackend{}
	f := newFibVPP(backend)
	f.srv6Backend = mock

	prefix := netip.MustParsePrefix("10.0.0.0/24")
	nh := netip.MustParseAddr("192.0.2.1")

	f.processEvent(&sysribevents.BestChangeBatch{
		Changes: []sysribevents.BestChangeEntry{{
			Action:  routeaction.Add,
			Prefix:  prefix,
			NextHop: nh,
			TableID: testMainTable,
		}},
	})

	if len(mock.steers) != 0 {
		t.Error("zero SID should not trigger SRv6 steer")
	}
	if len(backend.adds) != 1 {
		t.Error("expected plain route add")
	}
}

// --- MPLS apply tests ---

func TestMPLSPush(t *testing.T) {
	mb := &mockMPLSBackend{}
	pfx := netip.MustParsePrefix("10.0.0.0/24")
	nh := netip.MustParseAddr("192.168.1.1")

	err := mb.addMPLSRoute(mplsPush{prefix: pfx, nextHop: nh, labels: []uint32{100}})
	require.NoError(t, err)
	require.Len(t, mb.pushes, 1)
	assert.Equal(t, pfx, mb.pushes[0].prefix)
	assert.Equal(t, nh, mb.pushes[0].nextHop)
	assert.Equal(t, []uint32{100}, mb.pushes[0].labels)
}

// labelRouteRequests returns the MplsRouteAddDel requests ch recorded.
func labelRouteRequests(t *testing.T, ch *testChannel) []*mpls.MplsRouteAddDel {
	t.Helper()
	var out []*mpls.MplsRouteAddDel
	for _, m := range ch.requests {
		if req, ok := m.(*mpls.MplsRouteAddDel); ok {
			out = append(out, req)
		}
	}
	return out
}

// VALIDATES: a swap reaches VPP as one route per S-bit value in table 0, each
// imposing the out-label toward the next hop. Method: the GoVPP backend over the
// recording fake channel.
func TestMPLSSwap(t *testing.T) {
	ch := &testChannel{}
	b := newGovppMPLSBackend(ch, 5, testRouteSource(ch))
	nh := netip.MustParseAddr("192.168.1.1")

	err := b.addLabelRoutes(labelRoute{inLabel: 100, outLabels: []uint32{200}, nextHop: nh})
	require.NoError(t, err)
	reqs := labelRouteRequests(t, ch)
	require.Len(t, reqs, 2)
	assert.Equal(t, uint32(100), reqs[0].MrRoute.MrLabel)
	assert.Equal(t, uint32(200), reqs[0].MrRoute.MrPaths[0].LabelStack[0].Label)
	assert.Equal(t, uint32(mplsTableZero), reqs[0].MrRoute.MrTableID)
	assert.Equal(t, uint8(1), reqs[0].MrRoute.MrEos)
	assert.Equal(t, uint8(0), reqs[1].MrRoute.MrEos)
	// Both stack positions forward toward the entry's next hop, as an IPv4 next
	// hop (labelPath, nextHopAddress in mpls.go).
	for i := range reqs {
		require.NotEmpty(t, reqs[i].MrRoute.MrPaths, "request %d", i)
		path := reqs[i].MrRoute.MrPaths[0]
		assert.Equal(t, ip_types.IP4Address(nh.As4()), path.Nh.Address.GetIP4(), "request %d next hop", i)
		assert.Equal(t, fib_types.FIB_API_PATH_NH_PROTO_IP4, path.Proto, "request %d next-hop protocol", i)
	}
}

// VALIDATES: a penultimate-hop pop imposes the single label Implicit NULL, which
// VPP reads as a pop. Method: as TestMPLSSwap.
func TestMPLSPop(t *testing.T) {
	ch := &testChannel{}
	b := newGovppMPLSBackend(ch, 0, testRouteSource(ch))
	nh := netip.MustParseAddr("192.168.1.1")

	err := b.addLabelRoutes(labelRoute{inLabel: 100, nextHop: nh})
	require.NoError(t, err)
	reqs := labelRouteRequests(t, ch)
	require.Len(t, reqs, 2)
	assert.Equal(t, uint8(1), reqs[0].MrRoute.MrPaths[0].NLabels)
	assert.Equal(t, uint32(implicitNullLabel), reqs[0].MrRoute.MrPaths[0].LabelStack[0].Label)
}

// VALIDATES: a labeled push is removed through the mock, and a label entry is
// removed from VPP at both stack positions. Method: the mock, then the GoVPP
// backend over the recording fake channel.
func TestMPLSDelete(t *testing.T) {
	mb := &mockMPLSBackend{}
	pfx := netip.MustParsePrefix("10.0.0.0/24")

	err := mb.delMPLSRoute(pfx, 0)
	require.NoError(t, err)
	require.Len(t, mb.delPushes, 1)
	assert.Equal(t, pfx, mb.delPushes[0])

	ch := &testChannel{}
	err = newGovppMPLSBackend(ch, 0, testRouteSource(ch)).delLabelRoutes(100)
	require.NoError(t, err)
	reqs := labelRouteRequests(t, ch)
	require.Len(t, reqs, 2)
	assert.Equal(t, uint32(100), reqs[0].MrRoute.MrLabel)
	assert.False(t, reqs[0].MrIsAdd)
	assert.False(t, reqs[1].MrIsAdd)
}

// VALIDATES: MPLS table 0, which VPP needs before it enables MPLS input on an
// interface or accepts a label route, is created with MplsTableAddDel. Interface
// enable itself moved to the iface VPP backend (internal/plugins/iface/vpp).
// Method: the GoVPP backend over the recording fake channel.
func TestMPLSCreateTableZero(t *testing.T) {
	ch := &testChannel{}

	err := newGovppMPLSBackend(ch, 7, testRouteSource(ch)).createMPLSTable()
	require.NoError(t, err)
	require.Len(t, ch.requests, 1)
	req, ok := ch.requests[0].(*mpls.MplsTableAddDel)
	require.True(t, ok)
	assert.True(t, req.MtIsAdd)
	assert.Equal(t, uint32(0), req.MtTable.MtTableID)

	ch.retval = -6
	err = newGovppMPLSBackend(ch, 7, testRouteSource(ch)).createMPLSTable()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "retval=-6")
}

func TestProcessEventWithLabels(t *testing.T) {
	ipBackend := &mockBackend{}
	mplsBack := &mockMPLSBackend{}
	f := newFibVPPWithMPLS(ipBackend, mplsBack)

	batch := &incomingBatch{
		Changes: []incomingChange{
			{
				Action:  routeaction.Add,
				Prefix:  netip.MustParsePrefix("10.0.0.0/24"),
				NextHop: netip.MustParseAddr("192.168.1.1"),
				Labels:  []uint32{100},
				TableID: testMainTable,
			},
		},
	}
	f.processEvent(batch)

	assert.Len(t, ipBackend.adds, 0, "labeled route should not go to IP backend")
	require.Len(t, mplsBack.pushes, 1, "labeled route should go to MPLS backend")
	assert.Equal(t, []uint32{100}, mplsBack.pushes[0].labels)
}

func TestProcessEventWithoutLabels(t *testing.T) {
	ipBackend := &mockBackend{}
	mplsBack := &mockMPLSBackend{}
	f := newFibVPPWithMPLS(ipBackend, mplsBack)

	batch := &incomingBatch{
		Changes: []incomingChange{
			{
				Action:  routeaction.Add,
				Prefix:  netip.MustParsePrefix("10.0.0.0/24"),
				NextHop: netip.MustParseAddr("192.168.1.1"),
				TableID: testMainTable,
			},
		},
	}
	f.processEvent(batch)

	require.Len(t, ipBackend.adds, 1, "unlabeled route should go to IP backend")
	assert.Len(t, mplsBack.pushes, 0, "unlabeled route should not go to MPLS backend")
}

func TestProcessEventWithdrawLabeled(t *testing.T) {
	ipBackend := &mockBackend{}
	mplsBack := &mockMPLSBackend{}
	f := newFibVPPWithMPLS(ipBackend, mplsBack)

	pfx := netip.MustParsePrefix("10.0.0.0/24")
	nh := netip.MustParseAddr("192.168.1.1")

	f.processEvent(&incomingBatch{
		Changes: []incomingChange{
			{TableID: testMainTable, Action: routeaction.Add, Prefix: pfx, NextHop: nh, Labels: []uint32{100}},
		},
	})
	require.Len(t, mplsBack.pushes, 1)

	f.processEvent(&incomingBatch{
		Changes: []incomingChange{
			{TableID: testMainTable, Action: routeaction.Withdraw, Prefix: pfx},
		},
	})
	require.Len(t, mplsBack.delPushes, 1)
	assert.Equal(t, pfx, mplsBack.delPushes[0])
}

// --- metrics ---

// VALIDATES: AC-9 — ze_fibvpp_routes_installed gauge present.
// VALIDATES: AC-10 — ze_fibvpp_route_installs_total counter present.
// PREVENTS: fibvpp metrics not tracking route changes.
func TestFibRouteCount(t *testing.T) {
	reg := newFibTestRegistry()
	SetMetricsRegistry(reg)
	defer fibVPPMetricsPtr.Store(nil)

	fib := newFibVPP(&mockBackend{})

	// Add two routes.
	fib.processEvent(makeBatch(
		incomingChange{TableID: testMainTable, Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1")},
		incomingChange{TableID: testMainTable, Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.1.0/24"), NextHop: netip.MustParseAddr("192.168.1.1")},
	))

	installed := reg.gauges["ze_fibvpp_routes_installed"]
	if installed == nil {
		t.Fatal("ze_fibvpp_routes_installed not registered")
	}
	if got := installed.get(); got != 2 {
		t.Errorf("routes_installed after 2 adds: got %v, want 2", got)
	}

	installs := reg.counters["ze_fibvpp_route_installs_total"]
	if installs == nil {
		t.Fatal("ze_fibvpp_route_installs_total not registered")
	}
	if got := installs.get(); got != 2 {
		t.Errorf("route_installs_total after 2 adds: got %v, want 2", got)
	}

	// Update one route.
	fib.processEvent(makeBatch(
		incomingChange{TableID: testMainTable, Action: routeaction.Update, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.2")},
	))

	updates := reg.counters["ze_fibvpp_route_updates_total"]
	if updates == nil {
		t.Fatal("ze_fibvpp_route_updates_total not registered")
	}
	if got := updates.get(); got != 1 {
		t.Errorf("route_updates_total after update: got %v, want 1", got)
	}
	// Installed count unchanged after update.
	if got := installed.get(); got != 2 {
		t.Errorf("routes_installed after update: got %v, want 2", got)
	}

	// Withdraw one route.
	fib.processEvent(makeBatch(
		incomingChange{TableID: testMainTable, Action: routeaction.Withdraw, Prefix: netip.MustParsePrefix("10.0.1.0/24")},
	))

	removals := reg.counters["ze_fibvpp_route_removals_total"]
	if removals == nil {
		t.Fatal("ze_fibvpp_route_removals_total not registered")
	}
	if got := removals.get(); got != 1 {
		t.Errorf("route_removals_total after withdraw: got %v, want 1", got)
	}
	if got := installed.get(); got != 1 {
		t.Errorf("routes_installed after withdraw: got %v, want 1", got)
	}

	// Flush all.
	fib.flushRoutes()
	if got := installed.get(); got != 0 {
		t.Errorf("routes_installed after flush: got %v, want 0", got)
	}
}

// --- routes VPP refused or did not answer for ---

// mainRoute is a change of the main table for prefix, toward 192.0.2.1.
func mainRoute(action routeaction.Action, prefix string) incomingChange {
	return incomingChange{TableID: testMainTable, Action: action,
		Prefix: netip.MustParsePrefix(prefix), NextHop: netip.MustParseAddr("192.0.2.1")}
}

// failedRows is the JSON of each row of `show fib vpp`, by prefix.
func failedRows(t *testing.T, f *fibVPP) map[string]string {
	t.Helper()
	data, err := json.Marshal(f.showInstalled())
	require.NoError(t, err)
	var rows []json.RawMessage
	require.NoError(t, json.Unmarshal(data, &rows))
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		var named showRow
		require.NoError(t, json.Unmarshal(row, &named))
		out[named.Prefix] = string(row)
	}
	require.Len(t, out, len(rows), "one row for each route")
	return out
}

// TestFibReportsWedgedDataplane leaves one route of a batch unanswered, then
// lets a later change of that route succeed.
//
// VALIDATES: AC-1, AC-2, AC-4, AC-10 -- the call returns, the timeout is counted
// once, `show fib vpp` and the doctor check name the route, the healthy route
// beside it keeps its row, and a later success on the same writer clears both.
// PREVENTS: a route VPP never confirmed being absent from every report.
func TestFibReportsWedgedDataplane(t *testing.T) {
	const wedged, healthy = "10.1.0.0/24", "10.2.0.0/24"
	for _, recovery := range []routeaction.Action{routeaction.Add, routeaction.Update, routeaction.Withdraw} {
		t.Run(recovery.String(), func(t *testing.T) {
			reg := newFibTestRegistry()
			SetMetricsRegistry(reg)
			defer fibVPPMetricsPtr.Store(nil)
			timeouts := reg.counters["ze_fibvpp_reply_timeouts_total"]
			require.NotNil(t, timeouts)

			ch := &testChannel{}
			f := openBoundWriter(t, ch, stillConnected)
			ch.silent = map[netip.Prefix]bool{netip.MustParsePrefix(wedged): true}
			f.processEvent(makeBatch(mainRoute(routeaction.Add, wedged), mainRoute(routeaction.Add, healthy)))

			assert.InDelta(t, 1, timeouts.get(), 0, "one request went unanswered")
			rows := failedRows(t, f)
			assert.JSONEq(t, `{"prefix":"10.1.0.0/24","next-hop":"192.0.2.1","table-id":0,"skipped":true,`+
				`"skip-reason":"VPP did not answer, so Ze does not know if VPP has this route"}`, rows[wedged])
			assert.JSONEq(t, `{"prefix":"10.2.0.0/24","next-hop":"192.0.2.1","table-id":0}`, rows[healthy])

			findings, err := answerDoctorCheck(routeFailuresCheckName, f, nil)
			require.NoError(t, err)
			require.Len(t, findings, 1)
			assert.Equal(t, codeRouteFailed, findings[0].Code)
			assert.Equal(t, string(diagnostic.SeverityError), findings[0].Severity)
			assert.Equal(t, privilege.RestartRemedy(), findings[0].Fix)
			assert.True(t, strings.HasPrefix(findings[0].Message, "fib-vpp: route 10.1.0.0/24 in IP table 0 failed. VPP did not answer, so Ze does not "+
				"know if VPP has this route (failing for "))
			assert.True(t, strings.HasSuffix(findings[0].Message, ")"))

			ch.silent = nil
			f.processEvent(makeBatch(mainRoute(recovery, wedged)))
			assert.NotContains(t, failedRows(t, f)[wedged], "skip")
			findings, err = answerDoctorCheck(routeFailuresCheckName, f, nil)
			require.NoError(t, err)
			assert.Empty(t, findings, "a later success clears the finding")
			assert.InDelta(t, 1, timeouts.get(), 0, "an answered request is not counted")
		})
	}
}

// TestRejectionIsNotAWedgedDataplane has VPP refuse a route, and the removal of
// one it holds.
//
// VALIDATES: AC-9 -- a refusal is recorded as a refusal, does not match the
// reply timeout and is not counted as one. The refused withdrawal of a route VPP
// holds stays reported, and one of a route VPP never held does not.
func TestRejectionIsNotAWedgedDataplane(t *testing.T) {
	const refused, held = "10.1.0.0/24", "10.2.0.0/24"
	reg := newFibTestRegistry()
	SetMetricsRegistry(reg)
	defer fibVPPMetricsPtr.Store(nil)

	ch := &testChannel{}
	f := openBoundWriter(t, ch, stillConnected)
	f.processEvent(makeBatch(mainRoute(routeaction.Add, held)))
	ch.retval = -6
	f.processEvent(makeBatch(mainRoute(routeaction.Add, refused)))

	failure := f.routeFailures[srv6RouteKey{prefix: netip.MustParsePrefix(refused)}]
	require.Error(t, failure.err)
	require.NotErrorIs(t, failure.err, core.ErrReplyTimeout)
	require.NotErrorIs(t, failure.err, errVPPMutationUncertain)
	assert.Equal(t, failureRefused, failure.reason)
	assert.Contains(t, failedRows(t, f)[refused], `"skip-reason":"VPP refused the route: ip_route_add_del_v2 retval=-6`)

	f.processEvent(makeBatch(mainRoute(routeaction.Withdraw, refused), mainRoute(routeaction.Withdraw, held)))
	rows := failedRows(t, f)
	assert.NotContains(t, rows, refused, "VPP never held the route")
	assert.Contains(t, rows[held], `"skip-reason":"VPP refused to remove the route: `)
	findings := routeFailureDoctorFindings(f)
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "the withdrawal of route 10.2.0.0/24 in IP table 0 failed")
	assert.Contains(t, findings[0].Message, "VPP can still forward the prefix through it")

	assert.InDelta(t, 0, reg.counters["ze_fibvpp_reply_timeouts_total"].get(), 0, "a refusal is an answer")
}

// TestFibStopsBatchWhenConnectionIsGone leaves every request unanswered, with
// the connection up and with it gone after the first request.
//
// VALIDATES: AC-14 -- a batch over a gone connection ends after the request in
// flight and records each route it leaves; over a connection that is up it asks
// for every one.
// PREVENTS: a full table waiting the reply timeout once for each route while the
// lifecycle lock is held.
func TestFibStopsBatchWhenConnectionIsGone(t *testing.T) {
	prefixes := []string{"10.1.0.0/24", "10.2.0.0/24", "10.3.0.0/24"}
	swap := func(label uint32) mplsfib.Entry {
		return mplsfib.Entry{Action: mplsfib.ActionAdd, Op: mplsfib.OpSwap, InLabel: label,
			OutLabels: []uint32{200}, NextHop: netip.MustParseAddr("192.0.2.1"), Source: 1}
	}
	for _, tc := range []struct {
		name string
		// run sends the batch and checks that three routes are recorded.
		run func(t *testing.T, f *fibVPP)
		up  int // the requests sent while the connection is up
	}{
		{"route batch", func(t *testing.T, f *fibVPP) {
			f.processEvent(makeBatch(mainRoute(routeaction.Add, prefixes[0]), mainRoute(routeaction.Add, prefixes[1]),
				mainRoute(routeaction.Add, prefixes[2])))
			require.Len(t, f.routeFailures, 3)
			for key, failure := range f.routeFailures {
				assert.Equal(t, failureUnanswered, failure.reason, "%s", key.prefix)
			}
		}, 3},
		{"stale-route sweep", func(t *testing.T, f *fibVPP) {
			f.sweepStaleRoutes()
			keys, _, _ := f.routes.staleFailures()
			assert.Len(t, keys, 3)
		}, 3},
		{"stale-label sweep", func(t *testing.T, f *fibVPP) {
			f.labelStale = []labelPosition{{inLabel: 100, eos: 1}, {inLabel: 100}, {inLabel: 101, eos: 1}}
			f.sweepStaleLabels()
			assert.Len(t, f.staleLabelFailuresLocked(), 3)
		}, 3},
		{"label batch", func(t *testing.T, f *fibVPP) {
			f.labelTableReady = true
			var acknowledged error
			f.handleMPLSEntry(&mplsfib.EntryBatch{Entries: []mplsfib.Entry{swap(100), swap(101), swap(102)},
				Acknowledge: func(err error) { acknowledged = err }})
			require.ErrorIs(t, acknowledged, core.ErrReplyTimeout, "the producer learns that the batch failed")
			assert.Empty(t, f.labelOwners)
		}, 3},
		{"label source removal", func(t *testing.T, f *fibVPP) {
			f.labelOwners = map[uint32]uint16{100: 1, 101: 1, 102: 1}
			require.ErrorIs(t, f.delLabelSourceLocked(1), core.ErrReplyTimeout)
			assert.Len(t, f.labelOwners, 3, "a label that was not removed keeps its owner")
		}, 6}, // two stack positions for each label
	} {
		for _, gone := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, gone=%t", tc.name, gone), func(t *testing.T) {
				ch := &testChannel{ipTables: bothFamilies()}
				for _, prefix := range prefixes {
					ch.ipDump = append(ch.ipDump, vppRoute(0, prefix, testRouteSourceID))
				}
				opened := 0 // requests sent before the batch, zero while the writer opens
				f := openBoundWriter(t, ch, func() bool { return gone && opened > 0 && len(ch.requests) > opened })
				opened = len(ch.requests)
				ch.sendErr = core.ErrReplyTimeout

				tc.run(t, f)
				want := tc.up
				if gone {
					want = 1 // the request in flight when the connection went
				}
				assert.Len(t, ch.requests, opened+want)
			})
		}
	}
}

// fakeEpoch is a VPP connector whose connection the test names.
type fakeEpoch struct {
	generation uint64
	err        error
}

func (e *fakeEpoch) ConnectionGeneration() (uint64, error) { return e.generation, e.err }

// TestConnectionLostSince follows one connection through a loss and a new
// connection.
//
// VALIDATES: AC-14 -- the connection of a writer is gone while there is none,
// and stays gone once VPP has reconnected.
func TestConnectionLostSince(t *testing.T) {
	connector := &fakeEpoch{generation: 4}
	lost := connectionLostSince(connector, 4)
	assert.False(t, lost(), "the connection is the one the writer opened on")
	connector.err = core.ErrNotConnected
	assert.True(t, lost())
	connector.generation, connector.err = 6, nil
	assert.True(t, lost(), "another connection is not the writer's")
}

// warnLogBuffer captures formatted WARN log output safely across goroutines.
type warnLogBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (w *warnLogBuffer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *warnLogBuffer) warnings() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Count(w.buf.String(), codePathMTUUnenforced)
}

// TestFibVPPBestChangePathMTUWarnsOnce proves AC-1: a successful best-change
// install or replace carrying PathMTU > 0 warns once per writer (shared with
// handleMPLSEntry) and surfaces one doctor-fib-vpp-mpls-path-mtu warning, while
// discards, removals, failed installs, and PathMTU == 0 raise no warning.
//
// VALIDATES: AC-1 -- BestChangeEntry.PathMTU on RSVP-TE ingress LSPs warns once
// per writer under doctor-fib-vpp-mpls-path-mtu, shared with (mpls-fib, entry),
// and discard routes clear PathMTU in vppChangeOf.
// PREVENTS: RSVP-TE ingress PathMTU being silently dropped on VPP with no log
// or doctor finding, or discard/failed/withdraw entries raising false warnings.
func TestFibVPPBestChangePathMTUWarnsOnce(t *testing.T) {
	prevLog := loggerPtr.Load()
	handler := &warnLogBuffer{}
	setFibVPPLogger(slog.New(slog.NewTextHandler(handler, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { loggerPtr.Store(prevLog) })

	ipBack := &mockBackend{}
	mplsBack := &mockMPLSBackend{}
	f := newFibVPPWithMPLS(ipBack, mplsBack)
	f.labelTableReady = true

	// First labeled ingress LSP carrying PathMTU=1400 installs and warns once.
	f.processEvent(makeBatch(
		incomingChange{
			Action:  routeaction.Add,
			TableID: testMainTable,
			Prefix:  netip.MustParsePrefix("10.30.1.0/24"),
			NextHop: netip.MustParseAddr("192.0.2.1"),
			Labels:  []uint32{200},
			PathMTU: 1400,
		},
		// Second ingress LSP with PathMTU=1300 installs without warning again.
		incomingChange{
			Action:  routeaction.Add,
			TableID: testMainTable,
			Prefix:  netip.MustParsePrefix("10.30.2.0/24"),
			NextHop: netip.MustParseAddr("192.0.2.1"),
			Labels:  []uint32{201},
			PathMTU: 1300,
		},
	))
	require.Len(t, mplsBack.pushes, 2)
	assert.Equal(t, []uint32{200}, mplsBack.pushes[0].labels)
	assert.Equal(t, 1, handler.warnings(), "best-change PathMTU must warn once per writer")

	// Sharing pathMTUWarned with (mpls-fib, entry) emits no second warning.
	var ackErr error
	f.handleMPLSEntry(&mplsfib.EntryBatch{
		Entries: []mplsfib.Entry{{
			Action:    mplsfib.ActionAdd,
			Op:        mplsfib.OpSwap,
			InLabel:   18000,
			OutLabels: []uint32{19000},
			NextHop:   netip.MustParseAddr("192.0.2.1"),
			PathMTU:   1350,
			Source:    1,
		}},
		Acknowledge: func(err error) { ackErr = err },
	})
	require.NoError(t, ackErr)
	assert.Equal(t, 1, handler.warnings(), "shared pathMTUWarned must suppress duplicate warning from mpls-fib")

	findings := f.labelDoctorFindings()
	require.Len(t, findings, 1)
	assert.Equal(t, codePathMTUUnenforced, findings[0].Code)
	assert.Equal(t, string(diagnostic.SeverityWarning), findings[0].Severity)
	assert.Equal(t, pathMTUFix, findings[0].Fix)
	assert.Contains(t, findings[0].Message, "labeled ingress routes")

	// Fresh writer: failed installs, removals, discards, and PathMTU==0 never warn.
	t.Run("no warning on failed install, remove, discard, or zero PathMTU", func(t *testing.T) {
		failIP := &mockBackend{err: fmt.Errorf("vpp refused")}
		failMPLS := &mockMPLSBackend{err: fmt.Errorf("vpp refused")}
		wFail := newFibVPPWithMPLS(failIP, failMPLS)
		wFail.processEvent(makeBatch(
			incomingChange{
				Action:  routeaction.Add,
				TableID: testMainTable,
				Prefix:  netip.MustParsePrefix("10.31.1.0/24"),
				NextHop: netip.MustParseAddr("192.0.2.1"),
				Labels:  []uint32{200},
				PathMTU: 1400,
			},
			incomingChange{
				Action:  routeaction.Update,
				TableID: testMainTable,
				Prefix:  netip.MustParsePrefix("10.31.2.0/24"),
				NextHop: netip.MustParseAddr("192.0.2.1"),
				PathMTU: 1400,
			},
		))
		assert.False(t, wFail.pathMTUWarned)
		assert.Empty(t, wFail.labelDoctorFindings())

		cleanIP := &mockBackend{}
		cleanMPLS := &mockMPLSBackend{}
		wClean := newFibVPPWithMPLS(cleanIP, cleanMPLS)
		wClean.processEvent(makeBatch(
			// Discard route carrying Labels and PathMTU clears both in vppChangeOf.
			incomingChange{
				Action:    routeaction.Add,
				TableID:   testMainTable,
				Prefix:    netip.MustParsePrefix("10.32.1.0/24"),
				RouteType: sysribevents.RouteTypeBlackhole,
				Labels:    []uint32{200},
				PathMTU:   1200,
			},
			// Ordinary route with PathMTU == 0.
			incomingChange{
				Action:  routeaction.Add,
				TableID: testMainTable,
				Prefix:  netip.MustParsePrefix("10.32.2.0/24"),
				NextHop: netip.MustParseAddr("192.0.2.1"),
				PathMTU: 0,
			},
			// Withdrawal carrying PathMTU > 0.
			incomingChange{
				Action:  routeaction.Withdraw,
				TableID: testMainTable,
				Prefix:  netip.MustParsePrefix("10.32.2.0/24"),
				PathMTU: 1400,
			},
		))
		assert.Empty(t, cleanMPLS.pushes, "discard route must not install MPLS push")
		assert.Len(t, cleanIP.richAdds, 1, "discard route installs via rich IP path")
		assert.False(t, wClean.pathMTUWarned)
		assert.Empty(t, wClean.labelDoctorFindings())
	})
}

// TestFibVPPKeepsSelectedRouteUnderLabelSources proves AC-2 at the fib-vpp unit
// boundary: a BGP labeled-unicast route installed via (system-rib, best-change)
// remains intact when table-0 OpPush is refused on (mpls-fib, entry) and when
// valid transit label entries run, while an eligible labeled route update
// through (system-rib, best-change) still applies cleanly.
//
// VALIDATES: AC-2 -- BGP-LU route in VPP is never clobbered by table-0 OpPush
// or transit label entries, while sysrib best-change updates apply normally.
// PREVENTS: a label source bypassing sysrib arbitration and overwriting a
// winning BGP-LU route in VPP.
func TestFibVPPKeepsSelectedRouteUnderLabelSources(t *testing.T) {
	ipBack := &mockBackend{}
	mplsBack := &mockMPLSBackend{}
	f := newFibVPPWithMPLS(ipBack, mplsBack)
	f.labelTableReady = true

	bgpPrefix := netip.MustParsePrefix("10.30.0.0/24")
	staticPrefix := netip.MustParsePrefix("10.31.0.0/24")
	nh := netip.MustParseAddr("10.0.0.1")

	// Install winning BGP-LU route (label 100) and plain static route.
	f.processEvent(makeBatch(
		incomingChange{
			Action:   routeaction.Add,
			TableID:  testMainTable,
			Prefix:   bgpPrefix,
			NextHop:  nh,
			Labels:   []uint32{100},
			Protocol: "bgp",
		},
		incomingChange{
			Action:   routeaction.Add,
			TableID:  testMainTable,
			Prefix:   staticPrefix,
			NextHop:  nh,
			Protocol: "static",
		},
	))
	require.Len(t, mplsBack.pushes, 1)
	assert.Equal(t, bgpPrefix, mplsBack.pushes[0].prefix)
	assert.Equal(t, []uint32{100}, mplsBack.pushes[0].labels)
	require.Len(t, ipBack.adds, 1)
	assert.Equal(t, staticPrefix, ipBack.adds[0].prefix)

	// Table-0 OpPush on (mpls-fib, entry) is refused for both prefixes without
	// touching either backend.
	for _, tc := range []struct {
		prefix netip.Prefix
		label  uint32
	}{
		{bgpPrefix, 200},
		{staticPrefix, 201},
	} {
		var ackErr error
		f.handleMPLSEntry(&mplsfib.EntryBatch{
			Entries: []mplsfib.Entry{{
				Action:    mplsfib.ActionAdd,
				Op:        mplsfib.OpPush,
				FEC:       tc.prefix,
				OutLabels: []uint32{tc.label},
				NextHop:   nh,
				Source:    1,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.Error(t, ackErr)
		assert.Contains(t, ackErr.Error(), "sysrib")
	}
	assert.Len(t, mplsBack.pushes, 1, "refused table-0 push must not alter VPP pushes")
	assert.Empty(t, mplsBack.delPushes)
	assert.Len(t, ipBack.adds, 1)

	// Transit swap from a label source succeeds without touching IP pushes.
	var swapErr error
	f.handleMPLSEntry(&mplsfib.EntryBatch{
		Entries: []mplsfib.Entry{{
			Action:    mplsfib.ActionAdd,
			Op:        mplsfib.OpSwap,
			InLabel:   500,
			OutLabels: []uint32{600},
			NextHop:   nh,
			Source:    1,
		}},
		Acknowledge: func(err error) { swapErr = err },
	})
	require.NoError(t, swapErr)
	require.Len(t, mplsBack.labelAdds, 1)

	// Eligible static route decorated by sysrib with LDP label 201 updates
	// cleanly while BGP-LU 10.30.0.0/24 stays untouched at label 100.
	f.processEvent(makeBatch(incomingChange{
		Action:   routeaction.Update,
		TableID:  testMainTable,
		Prefix:   staticPrefix,
		NextHop:  nh,
		Labels:   []uint32{201},
		Protocol: "static",
	}))
	require.Len(t, mplsBack.pushes, 2)
	assert.Equal(t, staticPrefix, mplsBack.pushes[1].prefix)
	assert.Equal(t, []uint32{201}, mplsBack.pushes[1].labels)
	assert.True(t, f.mplsInstalled[srv6RouteKey{prefix: bgpPrefix}])
	assert.True(t, f.mplsInstalled[srv6RouteKey{prefix: staticPrefix}])
	assert.NotContains(t, f.installed, srv6RouteKey{prefix: staticPrefix})
}
