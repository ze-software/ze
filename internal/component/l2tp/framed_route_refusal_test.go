// Design: docs/guide/l2tp.md -- the framed-route limit an operator reads about
// Related: route_source.go -- ReportFramedRouteRefusal
// Related: teardown.go -- notifySessionDowns, which reports the refusal

package l2tp

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/core/report"
)

// framedRouteLimitIssues returns the retained framed-route-limit errors of one
// subscriber. A fresh Birth names the subscriber, so no other test's event can
// match.
func framedRouteLimitIssues(subscriberID string) []report.Issue {
	var found []report.Issue
	retained := report.Errors(0)
	for i := range retained {
		if retained[i].Code != codeL2TPFramedRouteLimit {
			continue
		}
		if retained[i].Subject == subscriberID {
			found = append(found, retained[i])
		}
	}
	return found
}

// VALIDATES: an L2TP subscriber whose RADIUS profile holds more framed routes
// than one session installs raises doctor-l2tp-framed-route-limit once, with
// its Birth, tunnel, session and count, before its session-down is published.
// PREVENTS: PPP refusing the profile before any assignment, so that the route
// observer never sees it and the documented code is never raised.
// Method: a real PPP Driver runs LCP, PAP and IPCP with 65 routes staged the
// way the RADIUS provider stages them. Its own terminal Down goes to the
// reactor. Red when notifySessionDowns or handlePPPEvent drops the count.
func TestFramedRouteRefusalReportedForL2TP(t *testing.T) {
	bus := newTestBus()
	reactor, _ := newReactorForTicketPaths(t, bus)
	wire := newCurrentCoreAdmission(t, reactor, &currentCoreAdmissionConfig{
		ids: currentCoreSessionIDs{tunnelID: orderTestTID, sessionID: orderTestSID},
	})
	request := wire.authRequest(t, "overflow")
	routes := routeOverflowFrames(l2tpevents.FramedRoutesMax + 1)
	for index := range routes {
		routes[index].Gateway = netip.IPv4Unspecified()
	}
	require.NoError(t, request.StageFramedRoutes(routes))
	wire.acceptAuth(t, request)
	peer := netip.MustParseAddr("192.0.2.65")
	require.NoError(t, wire.driver.IPResponse(wire.poolRequest(t), ppp.IPResponseArgs{
		Accept: true, Family: ppp.AddressFamilyIPv4, Local: netip.MustParseAddr("192.0.2.1"), Peer: peer,
	}))
	configure := wire.read(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
	address := peer.As4()
	wire.write(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest, 0x62, append([]byte{ppp.IPCPOptIPAddress, 6}, address[:]...))
	wire.read(t, ppp.ProtoIPCP, ppp.LCPConfigureAck)
	wire.write(t, ppp.ProtoIPCP, ppp.LCPConfigureAck, configure.Identifier, configure.Data)

	down, ok := wire.event(t).(ppp.EventSessionDown)
	require.True(t, ok, "an over-limit profile must end the session with no assignment")
	require.Equal(t, l2tpevents.FramedRoutesMax+1, down.FramedRoutesRefused)
	require.Empty(t, framedRouteLimitIssues(down.SubscriberID), "PPP itself reports nothing")

	var publications, reportedAtDown int
	l2tpevents.SessionDown.Subscribe(bus, func(event *l2tpevents.SessionDownPayload) {
		publications++
		reportedAtDown = len(framedRouteLimitIssues(event.SubscriberID))
	})
	reactor.handlePPPEvent(down)

	require.Equal(t, 1, publications, "the refused subscriber must be torn down once")
	require.Equal(t, 1, reportedAtDown, "a reader of session-down must find the refusal")
	issues := framedRouteLimitIssues(down.SubscriberID)
	require.Len(t, issues, 1, "one refusal is one error event")
	require.Equal(t, SubsystemName, issues[0].Source)
	require.Equal(t, framedRouteLimitFix, issues[0].Fix)
	require.Equal(t, orderTestTID, issues[0].Detail[reportFieldTunnelID])
	require.Equal(t, orderTestSID, issues[0].Detail[reportFieldSessionID])
	require.Equal(t, l2tpevents.FramedRoutesMax+1, issues[0].Detail["framed-routes-at-least"])
}

// VALIDATES: a session that ends for any other reason raises no
// framed-route-limit error. Method: the same reactor receives the genuine Down
// of a subscriber that hung up after session-up.
func TestFramedRouteRefusalNotReportedForOtherEnd(t *testing.T) {
	reactor, _ := newReactorForTicketPaths(t, newTestBus())
	wire := newCurrentCoreWire(t, reactor, &currentCoreSessionIDs{tunnelID: orderTestTID, sessionID: orderTestSID})
	down := wire.peerDown(t)
	require.Zero(t, down.FramedRoutesRefused)
	reactor.handlePPPEvent(down)
	require.Empty(t, framedRouteLimitIssues(down.SubscriberID))
}
