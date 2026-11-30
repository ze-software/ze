// Design: docs/architecture/l2tp/subscriber-session-model.md -- subscriber event namespace

package events

import (
	"net/netip"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/core/events"
)

const Namespace = "subscriber"

const (
	SessionUpEvent         = "session-up"
	SessionDownEvent       = "session-down"
	SessionIPAssignedEvent = "session-ip-assigned"
	SessionIPReleasedEvent = "session-ip-released"
	SessionRateChangeEvent = "session-rate-change"
	SessionCoSChangeEvent  = "session-cos-change"
	SessionAuthResultEvent = "session-auth-result"
)

type SessionUpPayload struct {
	Session subscriber.Session
}

// SessionDownPayload reports the end of a subscriber session on either
// transport. Cause is why the session ended, as an RFC 2866 Section 5.10 value,
// which RADIUS accounting reports as Acct-Terminate-Cause on the Stop:
// TerminateCauseUnspecified means no teardown site named one, and the Stop then
// reports NAS Error. Reason is the human-readable log text only; no consumer
// derives a cause from it.
type SessionDownPayload struct {
	Session         subscriber.Session
	Reason          string
	Cause           l2tpevents.TerminateCause  `json:"cause,omitzero"`
	NetworkLifetime l2tpevents.NetworkLifetime `json:"network-lifetime,omitzero"`
}

type SessionIPAssignedPayload struct {
	Session subscriber.Session
	// Address is the address assigned by this notice. An IPv6CP interface ID
	// can update Session without assigning a routable host address here: a
	// notice with no Address is the IPv6 family's install, and the route
	// observer announces the IPv6 framed routes on it.
	Address         netip.Addr                 `json:"address,omitzero"`
	FramedRoutes    []l2tpevents.FramedRoute   `json:"framed-routes,omitempty"`
	NetworkLifetime l2tpevents.NetworkLifetime `json:"network-lifetime,omitzero"`
	// BaselineCounters is the reading PPP took of the session's unit before it
	// published this network's first assignment. RADIUS accounting measures
	// every record of the network from it; an absent or unavailable sample
	// makes every record omit its counters, never report them from zero.
	BaselineCounters l2tpevents.TrafficSample `json:"baseline-counters,omitzero"`
	// CallingStationID is what RADIUS accounting reports as Calling-Station-Id
	// (RFC 2865 Section 5.31): the L2TP Calling Number AVP of an L2TP session,
	// the subscriber MAC address of a PPPoE session Ze terminates. Empty when
	// the producer has none, and then no attribute is sent (RFC 2866 Section 5
	// forbids text of length zero).
	CallingStationID string `json:"calling-station-id,omitempty"`
}

// SessionIPReleasedPayload reports that one family's NCP left Opened while the
// session stays up. Session is the registry entry with that family's fields
// already cleared (IPv4: the address and DNS; IPv6: the interface identifier).
// The route observer removes only that family's routes for NetworkLifetime;
// the next SessionIPAssigned of the family reinstalls them.
type SessionIPReleasedPayload struct {
	Session         subscriber.Session
	Family          l2tpevents.AddressFamily   `json:"family"`
	NetworkLifetime l2tpevents.NetworkLifetime `json:"network-lifetime,omitzero"`
}

// ClearReleasedFamily removes from sess the fields one family's NCP
// negotiated, so a registry entry holds only the families that are open.
// IPv4 clears the address and both DNS servers, which IPCP negotiates with
// it (RFC 1877); IPv6 clears the interface identifier. Both transports call
// it before they publish SessionIPReleased.
func ClearReleasedFamily(sess *subscriber.Session, family l2tpevents.AddressFamily) {
	switch family {
	case l2tpevents.AddressFamilyIPv4:
		sess.IPv4Addr = netip.Addr{}
		sess.DNSPrimary = netip.Addr{}
		sess.DNSSecondary = netip.Addr{}
	case l2tpevents.AddressFamilyIPv6:
		sess.IPv6InterfaceID = [8]byte{}
	case l2tpevents.AddressFamilyUnspecified:
		// No producer emits it; there is no family to clear.
	}
}

type SessionRateChangePayload struct {
	SessionID    string
	DownloadRate uint64
	UploadRate   uint64
}

// SessionCoSChangePayload names the CoS profile a CoA-Request assigned to one
// subscriber session, on either transport. SessionID is the canonical
// subscriber ID, the key the CoS owner records the session under; it is the
// one name both transports always carry, because the owner holds no record of
// a session whose Access-Accept carried no CoS profile. AccessInterface is the
// access interface the profile is applied to, which the owner compares with
// the interface it recorded. It carries no L2TP birth and no numeric labels:
// the CoA listener publishes it for both transports.
type SessionCoSChangePayload struct {
	SessionID       string
	AccessInterface string
	ProfileName     string
}

type SessionAuthResultPayload struct {
	SessionID  string
	AccessType subscriber.AccessType
	Username   string
	Accept     bool
	Reason     string
}

var SessionUp = events.Register[*SessionUpPayload](Namespace, SessionUpEvent)
var SessionDown = events.Register[*SessionDownPayload](Namespace, SessionDownEvent)
var SessionIPAssigned = events.Register[*SessionIPAssignedPayload](Namespace, SessionIPAssignedEvent)
var SessionIPReleased = events.Register[*SessionIPReleasedPayload](Namespace, SessionIPReleasedEvent)
var SessionRateChange = events.Register[*SessionRateChangePayload](Namespace, SessionRateChangeEvent)
var SessionCoSChange = events.Register[*SessionCoSChangePayload](Namespace, SessionCoSChangeEvent)
var SessionAuthResult = events.Register[*SessionAuthResultPayload](Namespace, SessionAuthResultEvent)
