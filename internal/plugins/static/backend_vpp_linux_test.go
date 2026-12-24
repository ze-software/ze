// VALIDATES: parent static plugin's VPP backend selection and the
// staticRoute -> static/vpp Route translation (action mapping, address
// next-hops -> paths, weight cap, interface-only next-hop rejection), plus the
// end-to-end apply through a fake GoVPP channel.
// PREVENTS: static routes silently going to the wrong data plane, or being
// mistranslated (wrong action/table/paths) when programmed into VPP.

//go:build linux && ze_vpp

package static

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"syscall"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	staticvpp "github.com/ze-software/ze/internal/plugins/static/vpp"
)

// fakeChannel is a minimal api.Channel capturing the last request.
type fakeChannel struct {
	lastRequest api.Message
	closed      bool
}

var _ api.Channel = (*fakeChannel)(nil)

type fakeRequestCtx struct{ ch *fakeChannel }

func (r *fakeRequestCtx) ReceiveReply(msg api.Message) error {
	if reply, ok := msg.(*ip.IPRouteAddDelReply); ok {
		reply.Retval = 0
	}
	return nil
}

func (c *fakeChannel) SendRequest(msg api.Message) api.RequestCtx {
	c.lastRequest = msg
	return &fakeRequestCtx{ch: c}
}
func (c *fakeChannel) SendMultiRequest(api.Message) api.MultiRequestCtx { return nil }
func (c *fakeChannel) SubscribeNotification(chan api.Message, api.Message) (api.SubscriptionCtx, error) {
	return nil, nil //nolint:nilnil // test stub, never called
}
func (c *fakeChannel) SetReplyTimeout(time.Duration)          {}
func (c *fakeChannel) CheckCompatiblity(...api.Message) error { return nil }
func (c *fakeChannel) Close()                                 { c.closed = true }

func TestNewStaticBackendNoVPPUsesKernel(t *testing.T) {
	// With data plane "kernel", the backend must be the kernel backend and
	// never the VPP backend.
	b, err := newStaticBackendForDataPlane(dataPlaneKernel)
	if err != nil {
		t.Fatalf("newStaticBackendForDataPlane(kernel): %v", err)
	}
	t.Cleanup(func() { _ = b.close() })
	if _, isVPP := b.(*vppStaticBackend); isVPP {
		t.Fatal("selected VPP backend for kernel data plane")
	}
}

func TestToVPPRouteForwardPaths(t *testing.T) {
	r := staticRoute{
		Prefix: netip.MustParsePrefix("10.0.0.0/24"),
		Table:  5,
		Metric: 100,
		Action: actionForward,
		NextHops: []nextHop{
			{Address: netip.MustParseAddr("192.168.1.1"), Weight: 1},
			{Address: netip.MustParseAddr("192.168.1.2"), Weight: 300}, // caps to 255
		},
	}
	out, err := toVPPRoute(r)
	if err != nil {
		t.Fatalf("toVPPRoute: %v", err)
	}
	if len(out.Paths) != 2 {
		t.Fatalf("Paths: got %d, want 2", len(out.Paths))
	}
	if out.Paths[1].Weight != 255 {
		t.Errorf("weight cap: got %d, want 255", out.Paths[1].Weight)
	}
	if out.Metric != 100 {
		t.Errorf("Metric: got %d, want 100", out.Metric)
	}
}

func TestToVPPRouteActionMapping(t *testing.T) {
	for _, tc := range []struct {
		in   actionType
		want staticvpp.ActionType
	}{
		{actionForward, staticvpp.ActionForward},
		{actionBlackhole, staticvpp.ActionBlackhole},
		{actionReject, staticvpp.ActionReject},
	} {
		out, err := toVPPRoute(staticRoute{Prefix: netip.MustParsePrefix("10.0.0.0/24"), Action: tc.in})
		if err != nil {
			t.Fatalf("action %v: %v", tc.in, err)
		}
		if out.Action != tc.want {
			t.Errorf("action %v mapped to %d, want %d", tc.in, out.Action, tc.want)
		}
	}
}

// TestToVPPRouteInterfaceNexthopRejectedNoBackend: with no iface backend loaded
// (the default unit-test state), an interface-only next-hop cannot resolve to a
// VPP sw_if_index, so toVPPRoute must reject it rather than emit an index-0
// path. The positive resolve case is covered in backend_vpp_iface_linux_test.go.
func TestToVPPRouteInterfaceNexthopRejectedNoBackend(t *testing.T) {
	if iface.ActiveBackendName() != "" {
		_ = iface.CloseBackend() // ensure the no-backend precondition
	}
	r := staticRoute{
		Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
		Action:   actionForward,
		NextHops: []nextHop{{Interface: "eth0"}},
	}
	if _, err := toVPPRoute(r); err == nil {
		t.Fatal("interface-only next-hop must be rejected when no vpp iface backend is loaded")
	}
}

// TestToVPPRouteRefusesActionLocal checks that actionLocal returns an explicit
// operational error on VPP rather than panicking or silently dropping the route.
// VALIDATES: AC-6 defense-in-depth in toVPPRoute.
// PREVENTS: a panic or silent misprogramming if actionLocal reaches the VPP
// translator.
func TestToVPPRouteRefusesActionLocal(t *testing.T) {
	_, err := toVPPRoute(staticRoute{
		Prefix:         netip.MustParsePrefix("0.0.0.0/0"),
		Table:          100,
		Action:         actionLocal,
		LocalInterface: "lo",
	})
	if err == nil {
		t.Fatal("toVPPRoute accepted actionLocal, want explicit refusal error")
	}
	if !strings.Contains(err.Error(), "static local routes are not supported on backend vpp; use backend kernel") {
		t.Errorf("error = %q, want explicit VPP refusal message", err.Error())
	}
}

// TestToVPPRouteUnknownActionRejected checks that parser-impossible actions are
// internal bugs, not operational route failures.
func TestToVPPRouteUnknownActionRejected(t *testing.T) {
	defer func() {
		if got := recover(); got != "BUG: static: invalid route action" {
			t.Fatalf("panic = %v, want invalid route action BUG", got)
		}
	}()
	_, _ = toVPPRoute(staticRoute{Prefix: netip.MustParsePrefix("10.0.0.0/24"), Action: actionType(99)})
}

func TestVPPStaticBackendApplyAndRemove(t *testing.T) {
	ch := &fakeChannel{}
	b := &vppStaticBackend{ch: ch}

	err := b.applyRoute(staticRoute{
		Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
		Table:    7,
		Action:   actionForward,
		NextHops: []nextHop{{Address: netip.MustParseAddr("192.168.1.1"), Weight: 1}},
	})
	if err != nil {
		t.Fatalf("applyRoute: %v", err)
	}
	req, ok := ch.lastRequest.(*ip.IPRouteAddDel)
	if !ok {
		t.Fatalf("lastRequest type: got %T", ch.lastRequest)
	}
	if !req.IsAdd {
		t.Error("apply: IsAdd false")
	}
	if req.Route.TableID != 7 {
		t.Errorf("apply table id: got %d, want 7 (from route.Table)", req.Route.TableID)
	}

	if err := b.removeRoute(staticRoute{Prefix: netip.MustParsePrefix("10.0.0.0/24"), Table: 7}); err != nil {
		t.Fatalf("removeRoute: %v", err)
	}
	del, ok := ch.lastRequest.(*ip.IPRouteAddDel)
	if !ok {
		t.Fatalf("lastRequest type after remove: got %T", ch.lastRequest)
	}
	if del.IsAdd {
		t.Error("remove: IsAdd true, want false")
	}
}

// TestVPPStaticNextHopAddressSendsNoInterface proves a static route via a
// next-hop address reaches VPP with sw_if_index ~0, so VPP resolves the next
// hop. VPP reads sw_if_index 0 as local0: fib_path_create tests
// `~0 != rpath->frp_sw_if_index` and makes such a path an attached next hop on
// local0, which forwards nothing.
//
// VALIDATES: the zero-value-as-valid-answer 2026-11-11 row: the path toVPPRoute
// builds for an address next hop carries staticvpp.NoInterface, and the
// IPRouteAddDel sent carries ^uint32(0) in every path.
// METHOD: applyRoute through the fake GoVPP channel, IPv4 and IPv6 next hops.
func TestVPPStaticNextHopAddressSendsNoInterface(t *testing.T) {
	for _, tc := range []struct{ prefix, nextHop string }{
		{"10.0.0.0/24", "192.168.1.1"},
		{"2001:db8:1::/48", "2001:db8::1"},
	} {
		ch := &fakeChannel{}
		b := &vppStaticBackend{ch: ch}
		err := b.applyRoute(staticRoute{
			Prefix:   netip.MustParsePrefix(tc.prefix),
			Action:   actionForward,
			NextHops: []nextHop{{Address: netip.MustParseAddr(tc.nextHop), Weight: 1}},
		})
		if err != nil {
			t.Fatalf("%s: applyRoute: %v", tc.prefix, err)
		}
		req, ok := ch.lastRequest.(*ip.IPRouteAddDel)
		if !ok {
			t.Fatalf("%s: lastRequest type: got %T", tc.prefix, ch.lastRequest)
		}
		if len(req.Route.Paths) != 1 {
			t.Fatalf("%s: paths = %d, want 1", tc.prefix, len(req.Route.Paths))
		}
		if got := req.Route.Paths[0].SwIfIndex; got != ^uint32(0) {
			t.Errorf("%s via %s: sw_if_index = %d, want ~0 (%d): 0 is local0", tc.prefix, tc.nextHop, got, ^uint32(0))
		}
	}
}

func TestVPPStaticBackendCloseClosesChannel(t *testing.T) {
	ch := &fakeChannel{}
	b := &vppStaticBackend{ch: ch}
	if err := b.close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if !ch.closed {
		t.Error("channel not closed")
	}
}

// scriptedChannel answers each route request with what outcome returns for its
// prefix: a Retval, or an error of ReceiveReply.
type scriptedChannel struct {
	fakeChannel
	outcome func(prefix string) (retval int32, err error)
	sent    []string
}

type scriptedRequestCtx struct {
	ch     *scriptedChannel
	prefix string
}

func (r *scriptedRequestCtx) ReceiveReply(msg api.Message) error {
	retval, err := r.ch.outcome(r.prefix)
	if err != nil {
		return err
	}
	if reply, ok := msg.(*ip.IPRouteAddDelReply); ok {
		reply.Retval = retval
	}
	return nil
}

func (c *scriptedChannel) SendRequest(msg api.Message) api.RequestCtx {
	prefix := ""
	if req, ok := msg.(*ip.IPRouteAddDel); ok {
		prefix = req.Route.Prefix.String()
	}
	c.sent = append(c.sent, prefix)
	return &scriptedRequestCtx{ch: c, prefix: prefix}
}

// VALIDATES: AC-2, AC-5 and AC-10 for static. When VPP leaves the second of
// three named-table routes unanswered, applyRoutes returns nil, the first route
// and the main-table route stay programmed, the second and the third are
// skipped with a reason that says VPP did not answer, the counter moves by one
// and doctor-static-vpp-timeout is raised. The next apply sends only the two
// skipped routes on the same channel and clears the skips and the warning.
// PREVENTS: a silent VPP that fails the section, that looks like a refusal, or
// that leaves its warning active after it recovered.
func TestStaticReportsWedgedDataplaneAndKeepsIsolation(t *testing.T) {
	const good, wedged, waiting = "10.0.0.0/24", "10.0.1.0/24", "10.0.2.0/24"
	timeouts := countTimeouts(t)
	silent := true
	ch := &scriptedChannel{outcome: func(prefix string) (int32, error) {
		if silent && prefix == wedged {
			return 0, core.ErrReplyTimeout
		}
		return 0, nil
	}}
	rm := newRouteManager(&vppStaticBackend{ch: ch})
	loc := locrib.NewRIB()
	rm.setLocRIB(loc, nil)
	reports := newReportRig(t, rm)
	main := fwd("10.20.0.0/24", "192.0.2.2")
	routes := []staticRoute{lnsRoute(good), lnsRoute(wedged), lnsRoute(waiting), main}

	if err := rm.applyRoutes(routes); err != nil {
		t.Fatalf("applyRoutes = %v, want nil", err)
	}
	if len(ch.sent) != 2 {
		t.Fatalf("VPP received %v, want only %s and %s", ch.sent, good, wedged)
	}
	if rm.routes[routeKey{table: isolationTable, prefix: netip.MustParsePrefix(good)}] == nil {
		t.Errorf("%s is not programmed any more", good)
	}
	if _, ok := loc.Best(familyOf(main.Prefix), main.Prefix); !ok {
		t.Error("the main-table route is not in the Loc-RIB")
	}
	reasons := skippedReasons(rm)
	if len(reasons) != 2 {
		t.Fatalf("skipped = %v, want %s and %s", reasons, wedged, waiting)
	}
	if !strings.HasPrefix(reasons[wedged], errBackendReplyTimeout.Error()) {
		t.Errorf("skip reason of %s = %q", wedged, reasons[wedged])
	}
	if reasons[waiting] != errBackendNotAsked.Error() {
		t.Errorf("skip reason of %s = %q", waiting, reasons[waiting])
	}
	if timeouts.count != 1 {
		t.Errorf("timeout counter = %v, want 1", timeouts.count)
	}
	if _, active := reports.timeoutWarning(); !active {
		t.Errorf("no active warning %s", doctorCodeVPPTimeout)
	}

	silent = false
	ch.sent = nil
	if err := rm.applyRoutes(routes); err != nil {
		t.Fatalf("applyRoutes with a healthy VPP: %v", err)
	}
	if len(ch.sent) != 2 {
		t.Errorf("the healthy apply sent %v, want only %s and %s", ch.sent, wedged, waiting)
	}
	if left := skippedReasons(rm); len(left) != 0 {
		t.Errorf("still skipped: %v", left)
	}
	if _, active := reports.timeoutWarning(); active {
		t.Error("the warning is still active after VPP took every route")
	}
}

// VALIDATES: AC-9 for static. A non-zero Retval, an API error and an absent VPP
// match neither timeout error, count nothing and raise no timeout warning, and
// after a refusal static still sends the next route. A missing answer matches
// both errors, on the add and on the removal.
// PREVENTS: an operator told that VPP is silent when it refused the route, and
// one refusal stopping the rest of the routes.
func TestRejectionIsNotAWedgedDataplane(t *testing.T) {
	route, next := lnsRoute("10.0.0.0/24"), lnsRoute("10.0.1.0/24")
	for name, outcome := range map[string]func(string) (int32, error){
		"non-zero retval": func(string) (int32, error) { return -2, nil },
		"api error":       func(string) (int32, error) { return 0, api.RetvalToVPPApiError(-2) },
	} {
		t.Run(name, func(t *testing.T) {
			timeouts := countTimeouts(t)
			ch := &scriptedChannel{outcome: outcome}
			backend := &vppStaticBackend{ch: ch}
			assertNoTimeout(t, backend.applyRoute(route))
			assertNoTimeout(t, backend.removeRoute(route))

			ch.sent = nil
			rm := newRouteManager(backend)
			reports := newReportRig(t, rm)
			if err := rm.applyRoutes([]staticRoute{route, next}); err != nil {
				t.Fatalf("applyRoutes = %v, want nil", err)
			}
			if len(ch.sent) != 2 {
				t.Errorf("VPP received %v, want both routes", ch.sent)
			}
			if got := len(rm.skippedRoutes()); got != 2 {
				t.Errorf("%d routes are skipped, want 2", got)
			}
			if timeouts.count != 0 {
				t.Errorf("timeout counter = %v, want 0", timeouts.count)
			}
			if got := reports.reports(); got != 0 {
				t.Errorf("%d reports reached the daemon, want 0", got)
			}
		})
	}

	t.Run("absent VPP", func(t *testing.T) {
		previous := vppChannelOpener
		t.Cleanup(func() { vppChannelOpener = previous })
		vppChannelOpener = func() (api.Channel, error) { return nil, errNoActiveVPPConnector }
		_, err := newVPPStaticBackend()
		assertNoTimeout(t, err)
	})

	for name, cause := range map[string]error{
		"GoVPP is not connected": fmt.Errorf("unable to process request: %w", core.ErrNotConnected),
		"the socket is closed":   net.ErrClosed,
		"the write fails":        &net.OpError{Op: "write", Net: "unix", Err: syscall.EPIPE},
	} {
		t.Run(name, func(t *testing.T) {
			backend := &vppStaticBackend{ch: &scriptedChannel{
				outcome: func(string) (int32, error) { return 0, cause },
			}}
			for _, err := range []error{backend.applyRoute(route), backend.removeRoute(route)} {
				assertNoTimeout(t, err)
				if !errors.Is(err, errBackendLost) {
					t.Errorf("%v does not match errBackendLost", err)
				}
			}
		})
	}

	t.Run("missing answer", func(t *testing.T) {
		backend := &vppStaticBackend{ch: &scriptedChannel{
			outcome: func(string) (int32, error) { return 0, core.ErrReplyTimeout },
		}}
		for _, err := range []error{backend.applyRoute(route), backend.removeRoute(route)} {
			if !errors.Is(err, errBackendReplyTimeout) {
				t.Errorf("%v does not match errBackendReplyTimeout", err)
			}
			if !errors.Is(err, core.ErrReplyTimeout) {
				t.Errorf("%v does not match core.ErrReplyTimeout", err)
			}
		}
	})
}

func assertNoTimeout(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("no error, want a refusal")
	}
	if errors.Is(err, errBackendReplyTimeout) {
		t.Errorf("%v matches errBackendReplyTimeout", err)
	}
	if errors.Is(err, core.ErrReplyTimeout) {
		t.Errorf("%v matches core.ErrReplyTimeout", err)
	}
}

// VALIDATES: AC-12 for static. The time static asks a commit for follows
// ze.vpp.reply-timeout: 12 seconds at the default limit and 62 at the highest
// one, each more than the limit.
// PREVENTS: an operator who raises the limit, and whose commits are then undone
// at a deadline that did not move with it.
func TestStaticApplyBudgetFollowsReplyLimit(t *testing.T) {
	for set, want := range map[string]int{"": 12, "60s": 62} {
		t.Run(set, func(t *testing.T) {
			t.Setenv("ze.vpp.reply-timeout", set)
			env.ResetCache()
			t.Cleanup(env.ResetCache)

			got := applyBudgetSeconds()
			if got != want {
				t.Errorf("apply budget = %d seconds, want %d", got, want)
			}
			if limit := vppcomp.ReplyTimeout(); time.Duration(got)*time.Second <= limit {
				t.Errorf("apply budget = %d seconds, want more than the reply timeout %v", got, limit)
			}
		})
	}
}

// VALIDATES: static asks a commit for more time than one VPP answer can take.
// PREVENTS: a commit undone at its deadline because VPP was silent, although
// static skips the routes and succeeds.
func TestStaticApplyBudgetCoversOneMissingAnswer(t *testing.T) {
	if budget := time.Duration(applyBudgetSeconds()) * time.Second; budget <= vppcomp.ReplyTimeout() {
		t.Errorf("apply budget = %v, want more than the reply timeout %v", budget, vppcomp.ReplyTimeout())
	}
}
