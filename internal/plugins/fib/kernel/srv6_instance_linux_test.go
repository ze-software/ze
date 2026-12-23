//go:build linux

// Design: docs/architecture/fib/fib-depth-4-srv6.md -- an SRv6 route in the table of a network instance
// Related: srv6_instance_linux.go -- buildInstallRoute, srv6PatchState
// Related: srv6_instance.go -- the warning

package fibkernel

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
)

const srv6InstanceTestTable = 1001

// srv6InstanceTestHandle counts the writes, and holds no route to delete.
type srv6InstanceTestHandle struct{ fakeSEG6NetlinkHandle }

func (*srv6InstanceTestHandle) RouteDel(*netlink.Route) error { return unix.ESRCH }

func srv6InstanceWarning() (report.Issue, bool) {
	warnings := report.Warnings()
	for i := range warnings {
		w := &warnings[i]
		if w.Source == reportSourceFIB && w.Code == codeDoctorSRv6InstanceRoute {
			return *w, true
		}
	}
	return report.Issue{}, false
}

// VALIDATES: spec-vrf-3-linux-instances AC-23 -- a route with an SRv6 SID in the table
// of an instance goes to the kernel only when the kernel answers that it carries patch
// 0014. Any other answer refuses the add, the replace and the replay, with an operator
// error, and raises doctor-srv6-instance-route until the route is withdrawn. A route
// with a SID in the main table, and one without a SID in the table of an instance, are
// installed and the kernel is not asked.
// Method: a handle that counts writes, and a probe that gives each answer.
// PREVENTS: a route the kernel accepts and then forwards into the wrong table, an
// answer of "unknown" taken for a yes, and a probe of a second for each route.
func TestSRv6RouteInInstanceNeedsPatch(t *testing.T) {
	prefix := netip.MustParsePrefix("10.4.0.0/16")
	nextHop := netip.MustParseAddr("198.51.100.1")
	sid := netip.MustParseAddr("2001:db8:1::2")
	inInstance := RichRoute{Prefix: prefix, NextHop: nextHop, SRv6SID: sid, TableID: srv6InstanceTestTable}

	newBackend := func(answer kernelcap.Result) (*netlinkBackend, *srv6InstanceTestHandle, *int) {
		fake, asked := &srv6InstanceTestHandle{}, 0
		backend := &netlinkBackend{handle: fake}
		backend.srv6Patch.probe = func() kernelcap.Result { asked++; return answer }
		return backend, fake, &asked
	}

	t.Run("present", func(t *testing.T) {
		backend, fake, _ := newBackend(kernelcap.Result{State: kernelcap.StatePresent})
		if err := backend.addRichRoute(inInstance); err != nil {
			t.Fatalf("addRichRoute: %v", err)
		}
		if fake.addCalls != 1 {
			t.Errorf("RouteAdd calls = %d, want 1", fake.addCalls)
		}
	})

	reason := errors.New("the probe says why")
	for _, answer := range []kernelcap.Result{
		{State: kernelcap.StateAbsent, Reason: reason},
		{State: kernelcap.StateUnknown, Reason: reason},
		{State: kernelcap.StateDenied, Reason: reason},
		{},
	} {
		t.Run(answer.State.String(), func(t *testing.T) {
			backend, fake, asked := newBackend(answer)
			_, replayErr := backend.reassertRichRoute(inInstance)
			for op, err := range map[string]error{
				"add":     backend.addRichRoute(inInstance),
				"replace": backend.replaceRichRoute(inInstance),
				"replay":  replayErr,
			} {
				if !errors.Is(err, errSRv6InstanceRoute) {
					t.Fatalf("%s: error = %v, want the refusal", op, err)
				}
				if answer.Reason != nil && !errors.Is(err, reason) {
					t.Errorf("%s: %v does not keep the reason of the probe", op, err)
				}
				operator, ok := errors.AsType[*opererr.Error](err)
				if !ok {
					t.Fatalf("%s: %T is not an operator error", op, err)
				}
				if operator.Fix() != "ze doctor" {
					t.Errorf("%s: fix = %q", op, operator.Fix())
				}
				for _, part := range []string{prefix.String(), "table 1001", "0014-seg6-forward-ttl", answer.State.String()} {
					if !strings.Contains(err.Error(), part) {
						t.Errorf("%s: %q does not say %q", op, err, part)
					}
				}
			}
			if fake.addCalls+fake.replaceCalls != 0 {
				t.Errorf("the kernel got %d adds and %d replaces of a refused route", fake.addCalls, fake.replaceCalls)
			}
			if *asked != 1 {
				t.Errorf("the kernel was asked %d times for three routes, want 1", *asked)
			}
		})
	}

	t.Run("other routes are not asked about", func(t *testing.T) {
		backend, fake, asked := newBackend(kernelcap.Result{State: kernelcap.StateAbsent, Reason: reason})
		inMain, plain := inInstance, inInstance
		inMain.TableID = mainTableID
		plain.SRv6SID = netip.Addr{}
		for _, route := range []RichRoute{inMain, plain} {
			if err := backend.addRichRoute(route); err != nil {
				t.Fatalf("table %d, SID %v: %v", route.TableID, route.SRv6SID, err)
			}
		}
		if fake.addCalls != 2 {
			t.Errorf("RouteAdd calls = %d, want 2", fake.addCalls)
		}
		if *asked != 0 {
			t.Errorf("the kernel was asked %d times, want 0", *asked)
		}
	})

	t.Run("the warning follows the route", func(t *testing.T) {
		report.ResetForTest()
		defer report.ResetForTest()
		backend, _, _ := newBackend(kernelcap.Result{State: kernelcap.StateAbsent, Reason: reason})
		f := newFIBKernel(backend)
		change := incomingChange{Action: routeaction.Add, TableID: srv6InstanceTestTable, Prefix: prefix, NextHop: nextHop, SRv6SID: sid}
		f.processEvent(makeSysribPayload([]incomingChange{change}))
		w, raised := srv6InstanceWarning()
		if !raised {
			t.Fatalf("no %s warning in %+v", codeDoctorSRv6InstanceRoute, report.Warnings())
		}
		if got := w.Detail[keySRv6InstanceRoutes]; got != 1 {
			t.Errorf("the warning counts %v routes, want 1", got)
		}
		if !strings.Contains(w.Message, prefix.String()) {
			t.Errorf("the warning %q does not name %s", w.Message, prefix)
		}

		change.Action = routeaction.Withdraw
		f.processEvent(makeSysribPayload([]incomingChange{change}))
		if w, raised := srv6InstanceWarning(); raised {
			t.Errorf("the warning stays after the withdrawal: %+v", w)
		}
	})
}
