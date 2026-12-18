// Design: docs/architecture/l2tp/subscriber-session-model.md -- a refused framed-route profile is reported from the session's end
// Related: subsystem.go -- onSessionDown, which reports the refusal
// Related: ../route_source.go -- ReportFramedRouteRefusal

package pppoe

import (
	"net"
	"net/netip"
	"testing"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/core/report"
)

// framedRouteLimitIssues returns the retained framed-route-limit errors of one
// PPPoE subscriber. Each test uses an access index of its own, so no other
// test's event can match.
func framedRouteLimitIssues(subscriberID string) []report.Issue {
	var found []report.Issue
	retained := report.Errors(0)
	for i := range retained {
		if retained[i].Code != "doctor-pppoe-framed-route-limit" {
			continue
		}
		if retained[i].Subject == subscriberID {
			found = append(found, retained[i])
		}
	}
	return found
}

// VALIDATES: a PPPoE subscriber whose RADIUS profile holds more framed routes
// than one session installs raises doctor-pppoe-framed-route-limit once, with
// its access index, session and count, before its session-down is published.
// PREVENTS: PPP refusing the profile before any assignment, so that the route
// observer never sees it and the documented code is never raised.
// Method: a real PPP Driver runs LCP, PAP and both NCPs with 65 routes staged
// the way the RADIUS provider stages them. Its own terminal Down goes to the
// subsystem. Red when onSessionDown drops the count.
func TestFramedRouteRefusalReportedForPPPoE(t *testing.T) {
	const ifIndex = 6501
	const sid = uint16(165)
	bus := newRecordBus()
	sub := newTestSubsystem(t, bus, ifIndex)
	server := sub.servers[ifIndex]
	server.sendFrameFn = func([]byte) {}
	id := pppoeSessionID(ifIndex, sid)
	mac := net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x65}
	if err := server.sessions.Add(&Session{SID: sid, MAC: mac, IfName: "eth0", Opened: fixtureOpened(t, "ppp-overflow")}); err != nil {
		t.Fatalf("seed session table: %v", err)
	}
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove(id) })
	owner := fixtureCurrentStart(t, server, server.sessions.Lookup(sid), &fixtureCurrentStartConfig{method: ppp.AuthMethodPAP, dual: true})

	request := owner.request(t, "overflow")
	routes := make([]l2tpevents.FramedRoute, 0, l2tpevents.FramedRoutesMax+1)
	for index := range l2tpevents.FramedRoutesMax + 1 {
		prefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 51, 100, byte(index)}), 32)
		routes = append(routes, l2tpevents.FramedRoute{Prefix: prefix, Gateway: netip.IPv4Unspecified()})
	}
	if err := request.StageFramedRoutes(routes); err != nil {
		t.Fatal(err)
	}
	if err := owner.driver.AuthResponse(request, true, "fixture accepted", nil); err != nil {
		t.Fatal(err)
	}
	owner.read(t, ppp.ProtoPAP, ppp.PAPAuthenticateAck)
	peer := netip.MustParseAddr("192.0.2.65")
	answerFramedRouteAddresses(t, owner.driver, peer)
	configure := owner.read(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
	owner.send(t, ppp.ProtoIPCP, ppp.LCPConfigureAck, configure.Identifier, configure.Data)
	address := peer.As4()
	owner.send(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest, 0x31, append([]byte{ppp.IPCPOptIPAddress, 6}, address[:]...))

	down, ok := owner.next(t).(ppp.EventSessionDown)
	if !ok {
		t.Fatal("an over-limit profile must end the session with no assignment")
	}
	if down.FramedRoutesRefused != l2tpevents.FramedRoutesMax+1 {
		t.Fatalf("session-down refused count = %d, want %d", down.FramedRoutesRefused, l2tpevents.FramedRoutesMax+1)
	}
	var publications, reportedAtDown int
	subevents.SessionDown.Subscribe(bus, func(*subevents.SessionDownPayload) {
		publications++
		reportedAtDown = len(framedRouteLimitIssues(id))
	})
	sub.handlePPPEvent(down)

	if publications != 1 {
		t.Fatalf("subscriber session-downs = %d, want 1", publications)
	}
	if reportedAtDown != 1 {
		t.Errorf("refusals a reader of session-down finds = %d, want 1", reportedAtDown)
	}
	issues := framedRouteLimitIssues(id)
	if len(issues) != 1 {
		t.Fatalf("framed-route-limit errors = %+v, want exactly one", issues)
	}
	if issues[0].Source != SubsystemName {
		t.Errorf("error source = %q, want %q", issues[0].Source, SubsystemName)
	}
	if issues[0].Fix != "ze show pppoe session" {
		t.Errorf("error fix = %q, want the PPPoE session command", issues[0].Fix)
	}
	for key, want := range map[string]any{
		"access-ifindex": ifIndex, "session-id": sid, "framed-routes-at-least": l2tpevents.FramedRoutesMax + 1,
	} {
		if got := issues[0].Detail[key]; got != want {
			t.Errorf("error detail %s = %v (%T), want %v (%T)", key, got, got, want, want)
		}
	}
}

// answerFramedRouteAddresses accepts the address request of each NCP, which
// the Driver sends before it reads the peer's first NCP frame.
func answerFramedRouteAddresses(t *testing.T, driver *ppp.Driver, peer netip.Addr) {
	t.Helper()
	for range 2 {
		select {
		case event := <-driver.IPEventsOut():
			request, ok := event.(ppp.EventIPRequest)
			if !ok {
				t.Fatalf("IP provider event = %T, want a request", event)
			}
			answer := ppp.IPResponseArgs{Accept: true, Family: request.Family}
			if request.Family == ppp.AddressFamilyIPv4 {
				answer.Local = netip.MustParseAddr("192.0.2.1")
				answer.Peer = peer
			}
			if err := driver.IPResponse(request, answer); err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the Driver asked for no address")
		}
	}
}
