// Design: docs/features/interfaces.md -- a DHCP interface without an address is a fault
// Related: dhcp_address_fault_linux.go -- the watch these tests drive

//go:build linux

package ifacedhcp

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv6"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/health"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// noAddressFaults is the active faults of client, as the operator lists them.
func noAddressFaults(client *DHCPClient) []report.Issue {
	var found []report.Issue
	warnings := report.Warnings()
	for i := range warnings {
		issue := &warnings[i]
		if issue.Code == codeDoctorIfaceDHCPNoAddress && strings.HasPrefix(issue.Subject, client.ifaceName+" unit ") {
			found = append(found, *issue)
		}
	}
	return found
}

// requireNoAddressFault asserts that one fault is active and that its message holds each of want.
func requireNoAddressFault(t *testing.T, client *DHCPClient, want ...string) {
	t.Helper()
	faults := noAddressFaults(client)
	if len(faults) != 1 {
		t.Fatalf("%d faults, want 1: %+v", len(faults), faults)
	}
	for _, text := range want {
		if !strings.Contains(faults[0].Message, text) {
			t.Errorf("message %q does not say %q", faults[0].Message, text)
		}
	}
	if faults[0].Fix == "" {
		t.Error("the fault names no command")
	}
}

func requireNoFault(t *testing.T, client *DHCPClient, when string) {
	t.Helper()
	if faults := noAddressFaults(client); len(faults) != 0 {
		t.Fatalf("%s: unexpected fault %+v", when, faults)
	}
}

// heldMetric is the line of ze_iface_dhcp_address_held for client as Prometheus
// scrapes it, or empty when there is none.
func heldMetric(t *testing.T, reg *metrics.PrometheusRegistry, client *DHCPClient) string {
	t.Helper()
	rec := httptest.NewRecorder()
	reg.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
	for line := range strings.Lines(rec.Body.String()) {
		if strings.HasPrefix(line, "ze_iface_dhcp_address_held{") && strings.Contains(line, `interface="`+client.ifaceName+`"`) {
			return strings.TrimSpace(line)
		}
	}
	return ""
}

// bindHeldMetric binds the gauge to a registry of this test alone.
func bindHeldMetric(t *testing.T) *metrics.PrometheusRegistry {
	t.Helper()
	reg := metrics.NewPrometheusRegistry()
	addressGauge.bind(reg)
	t.Cleanup(func() {
		addressGauge.mu.Lock()
		addressGauge.vec = nil
		addressGauge.mu.Unlock()
	})
	return reg
}

// VALIDATES: an interface that gets no address raises one fault after the first
// minute and not before, the metric is 0 meanwhile, and both end when a server answers.
// PREVENTS: a router with no address that no monitoring sees, and an alarm at each start.
func TestDHCPNoAddressIsAFaultAfterAMinute(t *testing.T) {
	r := newV4Rig(t)
	var answer atomic.Bool
	ack := testAck(t, loopServerA, v4LeaseInfinite, nil)
	r.exch.acquireAnswer = func(int) v4Reply {
		if answer.Load() {
			return ackReply(ack)
		}
		return v4Reply{outcome: v4OutcomeNoAnswer}
	}
	r.startWorker()
	r.runUntil(seconds(50))
	requireNoFault(t, r.client, "after 50 s")

	// The registry is bound after the client started, as at a start of Ze.
	reg := bindHeldMetric(t)
	r.runUntil(seconds(75))
	requireNoAddressFault(t, r.client, "got no IPv4 address by DHCP", "no DHCP server gives it one", "2026-10-18T00:00:00Z")
	if got := heldMetric(t, reg, r.client); !strings.HasSuffix(got, " 0") {
		t.Errorf("metric %q, want 0", got)
	}
	r.runUntil(seconds(300))
	requireNoAddressFault(t, r.client)

	answer.Store(true)
	r.runUntil(seconds(400))
	requireNoFault(t, r.client, "with an address")
	if got := heldMetric(t, reg, r.client); !strings.HasSuffix(got, " 1") {
		t.Errorf("metric %q, want 1", got)
	}
	r.stop()
	if got := heldMetric(t, reg, r.client); got != "" {
		t.Errorf("metric %q after the client stopped, want none", got)
	}
}

// VALIDATES: a lease that runs out is a fault at once, and stopping the client, as
// when DHCP is removed from the interface, withdraws it.
// PREVENTS: a lost address that only an information line in the log tells of.
func TestDHCPLostAddressIsAFaultAtOnce(t *testing.T) {
	r := newV4Rig(t)
	r.exch.acquireAnswer = firstAckThenFail(testAck(t, loopServerA, 100*time.Second, nil))
	r.startWorker()
	r.runUntil(seconds(99))
	requireNoFault(t, r.client, "while the lease runs")
	r.runUntil(seconds(101))
	requireNoAddressFault(t, r.client, "lost its IPv4 address from DHCP")
	r.runUntil(seconds(200))
	if got := r.logs.countWith("lost its IPv4 address", "code", codeDoctorIfaceDHCPNoAddress); got != 1 {
		t.Errorf("the loss gave %d warnings in the log, want one", got)
	}
	r.stop()
	requireNoFault(t, r.client, "after the client stopped")
}

// VALIDATES: the fault of an interface whose link is down names the link and the
// cable, and names the server once the link is up.
// PREVENTS: an operator who looks for a fault of the DHCP server behind a pulled cable.
func TestDHCPFaultNamesTheLinkThatIsDown(t *testing.T) {
	r := newV4Rig(t)
	r.backend.stateAt = func(at time.Duration) string {
		if at < seconds(200) {
			return iface.LinkStateDown
		}
		return iface.LinkStateUp
	}
	r.startWorker()
	r.runUntil(seconds(100))
	requireNoAddressFault(t, r.client, "its link is down", "cable")
	r.runUntil(seconds(250))
	requireNoAddressFault(t, r.client, "no DHCP server gives it one")
}

// VALIDATES: a renewal that gives an interface another IPv6 address raises no
// fault, although the old address goes first.
// PREVENTS: an alarm each time a provider renumbers.
func TestDHCPv6RenumberingIsNoFault(t *testing.T) {
	r := newV6Rig(t, dHCPConfig{})
	next := &dhcpv6.OptIAAddress{IPv6Addr: net.ParseIP("2001:db8::51"), PreferredLifetime: 20 * time.Second, ValidLifetime: 30 * time.Second}
	r.srv.serve = func(req *dhcpv6.Message) []*dhcpv6.Message {
		if req.MessageType == dhcpv6.MessageTypeSolicit {
			return []*dhcpv6.Message{testV6Answer(req, dhcpv6.MessageTypeReply, v6ServerA, lease10x16x30()...)}
		}
		return []*dhcpv6.Message{testV6Answer(req, dhcpv6.MessageTypeReply, v6ServerA,
			testIANA(10*time.Second, 16*time.Second, testIAAddr(0, 0), next))}
	}
	r.startWorker()
	r.runUntil(seconds(25))
	if got := r.countOps("remove-addr " + loopKernelDevice + " " + v6TestCIDR); got != 1 {
		t.Fatalf("the old address was removed %d times, want 1: the test did not renumber", got)
	}
	requireNoFault(t, r.client, "after the renumbering")
	if got := r.logs.countWith("lost its IPv6 address", "code", codeDoctorIfaceDHCPNoAddress); got != 0 {
		t.Errorf("the renumbering logged %d faults", got)
	}
}

// VALIDATES: an IPv6 address that runs out is a fault although the server still
// leases a prefix, and a server that only ever leased a prefix raises none.
// PREVENTS: a delegated prefix that hides the loss of the address of the router itself.
func TestDHCPv6PrefixDoesNotHideALostAddress(t *testing.T) {
	prefixOnly := func(req *dhcpv6.Message) []*dhcpv6.Message {
		return []*dhcpv6.Message{testV6Answer(req, dhcpv6.MessageTypeReply, v6ServerA,
			testIAPD(10*time.Second, 16*time.Second, 20*time.Second, 30*time.Second))}
	}
	t.Run("address lost", func(t *testing.T) {
		r := newV6Rig(t, dHCPConfig{PDRequested: true})
		r.srv.serve = func(req *dhcpv6.Message) []*dhcpv6.Message {
			if req.MessageType != dhcpv6.MessageTypeSolicit {
				return prefixOnly(req)
			}
			return []*dhcpv6.Message{testV6Answer(req, dhcpv6.MessageTypeReply, v6ServerA,
				testIANA(10*time.Second, 16*time.Second, testIAAddr(20*time.Second, 30*time.Second)),
				testIAPD(10*time.Second, 16*time.Second, 20*time.Second, 30*time.Second))}
		}
		r.startWorker()
		r.runUntil(seconds(29))
		requireNoFault(t, r.client, "while the address runs")
		r.runUntil(seconds(45))
		requireNoAddressFault(t, r.client, "lost its IPv6 address from DHCP")
	})
	t.Run("prefix alone", func(t *testing.T) {
		reg := bindHeldMetric(t)
		r := newV6Rig(t, dHCPConfig{PDRequested: true})
		r.srv.serve = prefixOnly
		r.startWorker()
		r.runUntil(seconds(200))
		requireNoFault(t, r.client, "with a prefix")
		if got := heldMetric(t, reg, r.client); !strings.HasSuffix(got, " 1") {
			t.Errorf("metric %q, want 1", got)
		}
	})
}

// VALIDATES: a server that stays silent is a fault for IPv6 too, where one exchange
// goes on without an end.
func TestDHCPv6NoAnswerIsAFault(t *testing.T) {
	r := newV6Rig(t, dHCPConfig{})
	r.startWorker()
	r.runUntil(seconds(40))
	requireNoFault(t, r.client, "after 40 s")
	r.runUntil(seconds(150))
	requireNoAddressFault(t, r.client, "got no IPv6 address by DHCP")
}

// VALIDATES: a client whose DHCPv6 cannot run at all keeps its fault.
// PREVENTS: an interface that will never get an address and reports nothing.
func TestDHCPv6ClientThatGaveUpIsAFault(t *testing.T) {
	r := newV6Rig(t, dHCPConfig{DUID: "not-a-duid"})
	r.startWorker()
	select {
	case <-r.client.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the worker did not give up")
	}
	requireNoAddressFault(t, r.client, "its DHCP client stopped")
}

// VALIDATES: a server that takes the address back is a fault at once.
func TestDHCPAddressTakenBackIsAFault(t *testing.T) {
	r := newV4Rig(t)
	r.exch.acquireAnswer = firstAckThenFail(testAck(t, loopServerA, 120*time.Second, nil))
	r.exch.extendAnswer = func(int, v4Attempt) v4Reply { return nakReply(testNak(t, loopServerA, "moved")) }
	r.startWorker()
	r.runUntil(seconds(61))
	requireNoAddressFault(t, r.client, "lost its IPv4 address from DHCP")
}

// VALIDATES: an address that a server leased and the system refused is a fault at
// once, says so, and ends with the install that succeeds.
// PREVENTS: an interface without an address that waits for its next renewal in silence.
func TestDHCPAddressThatCannotBeInstalledIsAFault(t *testing.T) {
	refuse := func(b *loopBackend, err error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.replaceErr = err
	}
	t.Run("IPv4", func(t *testing.T) {
		r := newV4Rig(t)
		refuse(r.backend, errors.New("refused by the test"))
		ack := testAck(t, loopServerA, v4LeaseInfinite, nil)
		r.exch.acquireAnswer = func(int) v4Reply { return ackReply(ack) }
		r.startWorker()
		r.runUntil(seconds(5))
		requireNoAddressFault(t, r.client, "could not put it on the interface")
		refuse(r.backend, nil)
		r.runUntil(seconds(60))
		requireNoFault(t, r.client, "once installed")
	})
	t.Run("IPv6 beside a prefix", func(t *testing.T) {
		r := newV6Rig(t, dHCPConfig{PDRequested: true})
		reg := bindHeldMetric(t)
		refuse(r.backend, errors.New("refused by the test"))
		r.srv.serve = func(req *dhcpv6.Message) []*dhcpv6.Message {
			return []*dhcpv6.Message{testV6Answer(req, dhcpv6.MessageTypeReply, v6ServerA,
				testIANA(10*time.Second, 16*time.Second, testIAAddr(20*time.Second, 30*time.Second)),
				testIAPD(10*time.Second, 16*time.Second, 20*time.Second, 30*time.Second))}
		}
		r.startWorker()
		r.runUntil(seconds(5))
		requireNoAddressFault(t, r.client, "could not put it on the interface")
		if got := heldMetric(t, reg, r.client); !strings.HasSuffix(got, " 0") {
			t.Errorf("metric %q, want 0", got)
		}
		refuse(r.backend, nil)
		r.runUntil(seconds(12))
		requireNoFault(t, r.client, "after the renewal installed it")
	})
}

// VALIDATES: a worker that panics while it holds an address leaves a fault, because
// nothing renews the lease any more.
// PREVENTS: a metric that says 1 for an address that runs out.
func TestDHCPWorkerThatPanicsIsAFault(t *testing.T) {
	r := newV4Rig(t)
	r.exch.acquireAnswer = firstAckThenFail(testAck(t, loopServerA, 120*time.Second, nil))
	r.exch.extendAnswer = func(int, v4Attempt) v4Reply { panic("test: renewal") }
	r.startWorker()
	r.runUntil(seconds(59))
	requireNoFault(t, r.client, "while the worker runs")
	r.runUntil(seconds(61))
	select {
	case <-r.client.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the worker did not end")
	}
	requireNoAddressFault(t, r.client, "its DHCP client stopped")
}

// VALIDATES: the health report is degraded while an interface has no address.
func TestDHCPFaultDegradesHealth(t *testing.T) {
	r := newV4Rig(t)
	r.startWorker()
	r.runUntil(seconds(120))
	requireNoAddressFault(t, r.client)
	for _, component := range health.Check().Components {
		if component.Name == "dhcp-client" {
			if component.Status != health.StatusDegraded {
				t.Errorf("dhcp-client is %v, want degraded", component.Status)
			}
			return
		}
	}
	t.Error("the health report has no dhcp-client")
}

// ListInterfaces answers the interface check of the health report, which asks the
// loaded backend for every interface.
func (b *loopBackend) ListInterfaces() ([]iface.InterfaceInfo, error) { return nil, nil }

// VALIDATES: the fault gives the reason of the device that the interface stands for,
// which a hardware selector can bind to another name.
// PREVENTS: a DHCP server that is blamed for a port that is turned off, a cable that is
// out, or a PPPoE session that is down.
func TestDHCPFaultReason(t *testing.T) {
	const kernel = "zefault0"
	for _, tc := range []struct {
		name   string
		device iface.InterfaceInfo
		err    error
		pppoe  bool
		want   string
	}{
		{name: "no answer", device: iface.InterfaceInfo{AddressesRead: true, State: iface.LinkStateUp, AdminState: iface.AdminStateUp}, want: "no DHCP server gives it one"},
		{name: "no link", device: iface.InterfaceInfo{AddressesRead: true, State: iface.LinkStateDown, AdminState: iface.AdminStateUp}, want: "its link is down"},
		{name: "turned off", device: iface.InterfaceInfo{AddressesRead: true, State: iface.LinkStateDown, AdminState: iface.AdminStateDown}, want: "the interface is turned off"},
		{name: "no card", err: iface.ErrInterfaceNotFound, want: "its network card is not there"},
		{name: "no PPPoE session", err: iface.ErrInterfaceNotFound, pppoe: true, want: "its PPPoE session is down"},
		{name: "unreadable", err: errors.New("netlink refused"), want: "the interface cannot be read: "},
		{name: "a backend that reads no addresses", err: iface.ErrAddressesNotReported, want: "no DHCP server gives it one"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newV4Rig(t)
			if tc.pppoe {
				r.client.config.DUIDDevice = "wan0"
			}
			if tc.err != nil {
				r.backend.readErr = tc.err
			} else {
				// Only the resolver leads from the logical name to this device.
				tc.device.Name, tc.device.OsName, tc.device.Index = kernel, kernel, 9
				r.backend.links = map[string]iface.InterfaceInfo{kernel: tc.device}
				t.Cleanup(iface.SetResolverMappingForConsumerTest(map[string]string{r.client.ifaceName: kernel}))
			}
			if got := r.client.faultReason(&familyState{}); !strings.Contains(got, tc.want) {
				t.Errorf("reason %q, want %q", got, tc.want)
			}
		})
	}
}

// VALIDATES: a renewal that cannot refresh the lifetime of an address raises no fault
// while the address is still on the interface, and one once the kernel took it off.
// PREVENTS: an alarm that says an address is lost which the interface still has, and
// a server that goes on renewing an address which the interface lost.
func TestDHCPv6RefreshThatFailsIsNoFault(t *testing.T) {
	r := newV6Rig(t, dHCPConfig{})
	r.srv.serve = leaseServer(lease10x16x30, true, true)
	r.backend.addrsAt = func(at time.Duration) []iface.AddrInfo {
		if at >= seconds(30) { // the lifetime of the one install that succeeded
			return nil
		}
		return []iface.AddrInfo{{Address: v6TestAddr.String(), PrefixLength: 128, Family: "ipv6"}}
	}
	r.startWorker()
	r.runUntil(seconds(5))
	r.backend.mu.Lock()
	r.backend.replaceErr = errors.New("refused by the test")
	r.backend.mu.Unlock()
	r.runUntil(seconds(25))
	requireNoFault(t, r.client, "while the address is there")
	r.runUntil(seconds(45))
	requireNoAddressFault(t, r.client, "lost its IPv6 address", "could not put it on the interface")
}

// VALIDATES: the clients share one logger, and a change of the log level at runtime
// reaches it.
// PREVENTS: a second client whose logger takes the level, so the change does nothing.
func TestDHCPLoggerFollowsTheLevel(t *testing.T) {
	prev := loggerPtr.Load()
	t.Cleanup(func() { loggerPtr.Store(prev) })
	loggerPtr.Store(discardLogger)
	startLogger()
	first := loggerPtr.Load()
	startLogger()
	if first == discardLogger || loggerPtr.Load() != first {
		t.Fatal("the clients do not share one logger")
	}
	for _, level := range []string{"error", "debug"} {
		if err := slogutil.SetLevel("iface.dhcp", level); err != nil {
			t.Fatal(err)
		}
		if got, want := first.Enabled(t.Context(), slog.LevelDebug), level == "debug"; got != want {
			t.Errorf("at level %s debug lines are written: %v, want %v", level, got, want)
		}
	}
}

// VALIDATES: an address that the system refused first and took after the link came back
// is announced with the lease time of the server, and the fault ends.
// PREVENTS: a consumer that counts the time since the lease twice.
func TestDHCPv6AddressInstalledAfterALinkChange(t *testing.T) {
	r := newV6Rig(t, dHCPConfig{})
	r.backend.replaceErr = errors.New("refused by the test")
	r.srv.serve = leaseServer(lease10x16x30, false, false)
	r.startWorker()
	r.runUntil(seconds(5))
	requireNoAddressFault(t, r.client, "could not put it on the interface")
	r.clk.Set(r.start.Add(seconds(8)))
	r.backend.mu.Lock()
	r.backend.replaceErr = nil
	r.backend.mu.Unlock()
	r.move()
	r.runUntil(seconds(9))
	requireNoFault(t, r.client, "after the link came back")
	held := r.client.held.all()
	if len(held) != 1 || held[0].LeaseTime != 30 {
		t.Errorf("announced %+v, want one lease of 30 s", held)
	}
}
