// Design: docs/research/l2tpv2-ze-integration.md -- PPP transport-agnostic boundary

package ppp

import (
	"net"
	"net/netip"
	"reflect"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/subscriberid"
)

// pppLog is the one logger of this package. It is lazy so that it takes the
// level the config file sets. It is built once because each call of
// slogutil.Logger resets the level of the subsystem.
var pppLog = slogutil.LazyLogger("ppp")

// StartSession is the payload sent on Driver.SessionsIn to launch a PPP
// session. It is the ownership boundary between L2TP or PPPoE and PPP.
//
// Channel delivery transfers the session handle to the PPP driver. It releases
// that handle on refusal, stopped-queue drain, or session teardown. The streams
// are borrowed from the same owner. Producers MUST stop before the driver.
type StartSession struct {
	// LCP is an immutable snapshot. The transport MUST construct it with
	// NewLCPConfig; the driver MUST reject an invalid snapshot before I/O.
	LCP LCPConfig
	// Transport labels are retained for wire diagnostics, never identity.
	TunnelID  uint16
	SessionID uint16
	// SubscriberID is the transport's immutable, nonempty canonical identity.
	// The transport MUST compute it once and use the same value in Attempt and
	// its retained admission. PPP MUST preserve it without parsing.
	SubscriberID string
	// L2TPBirth is the original L2TP admission's immutable logical identity.
	// L2TP MUST carry it with SubscriberID; PPP MUST preserve both. PPPoE
	// leaves this optional transport-specific value zero.
	L2TPBirth subscriberid.L2TPBirth `json:",omitzero"`
	// Attempt is minted once before queueing and retained by that transport
	// admission. It MUST bind SubscriberID and Dataplane. A rejected transfer
	// carries this exact binding; a successful admission mints a SessionControl.
	Attempt SessionAttempt

	// Frames lends control delivery; Dataplane owns every borrowed stream.
	// Both MUST refer to the same created session and MUST be non-nil.
	Frames    FrameChannel
	Dataplane SessionHandle

	// HandedFrames carries the frames that reached the transport instead of
	// Frames. The transport MAY hand it frames before and after it sends this
	// StartSession. Nil means the transport never receives one.
	HandedFrames *FrameQueue `json:"-"`

	// LNSMode indicates whether ze acts as the LNS (true) or LAC
	// (false) for this session. Affects which side initiates LCP and
	// which authenticator role is used.
	LNSMode bool

	// PPPoE applies RFC 2516's transport-specific LCP option restrictions.
	PPPoE bool

	// MaxMRU is the largest MRU ze will accept from the peer in LCP
	// Configure-Request. Peer requests above this are NAKd with
	// MaxMRU as the suggested value. Zero means use the package
	// default (1500).
	MaxMRU uint16

	// Echo configuration. EchoInterval <= 0 uses the default (10s).
	// EchoFailures is the consecutive no-reply count that triggers
	// session teardown.
	EchoInterval time.Duration
	EchoFailures uint8

	// AuthTimeout bounds how long the per-session goroutine waits
	// for Driver.AuthResponse after emitting EventAuthRequest. Zero
	// means use the package default (30s). On timeout the session
	// emits EventAuthFailure{Reason: "timeout"} + EventSessionDown.
	AuthTimeout time.Duration

	// AuthMethod selects the PPP Authentication Protocol that ze
	// advertises in its LCP CONFREQ and that runAuthPhase dispatches
	// to after LCP-Opened. Zero (AuthMethodNone) omits the Auth-
	// Protocol option and runs the no-wire-auth phase (existing
	// handler still fires one EventAuthRequest for accounting).
	//
	// Proxy LCP may override this choice only when RenegotiateProxyLCP is
	// false, its actual method is in AuthFallbackOrder and its Last-Sent MRU
	// meets MaxMRU; otherwise Ze negotiates LCP itself.
	AuthMethod AuthMethod

	// AuthRequired closes LCP before Opened if the peer refuses every
	// permitted method or rejects the Auth-Protocol option. False explicitly
	// permits the no-wire-auth path.
	AuthRequired bool

	// AuthFallbackOrder is the immutable, explicit set of permitted methods.
	// The caller MUST resolve transport defaults before enqueueing and MUST
	// NOT mutate this slice afterwards. Empty means no permitted fallback,
	// never a package-wide default. Configured CHAP is offered first; remaining
	// untried CHAP methods follow written order, and PAP is offered last.
	// A valid Configure-Reject removes Auth-Protocol for this negotiation,
	// irrespective of unused methods in this list (RFC 1661 Section 5.4).
	AuthFallbackOrder []AuthMethod

	// ReauthInterval enables periodic re-authentication after the
	// initial auth succeeds (RFC 1994 Section 2.3: CHAP "MAY be used
	// to re-authenticate at any time during the connection"; spec AC-14).
	// Zero disables re-auth. Only honored for CHAP-MD5 and MS-CHAPv2;
	// PAP re-auth is peer-initiated per RFC 1334 and is not in scope.
	// On tick, ze sends a fresh Challenge with a new Identifier and
	// runs the exchange inline in the session main loop. A Failure
	// decision from the auth handler tears the session down.
	ReauthInterval time.Duration

	// DisableIPCP suppresses the IPv4 NCP. Inverted sense so the
	// zero value enables IPCP, matching the spec default
	// "enable-ipcp=true". When both DisableIPCP and DisableIPv6CP are
	// true the session emits a warning log and reaches EventSessionUp
	// immediately after auth with no IP configured.
	DisableIPCP bool

	// DisableIPv6CP suppresses the IPv6 NCP (RFC 5072 Interface-
	// Identifier negotiation). Zero value enables it.
	DisableIPv6CP bool

	// PrefixDelegation binds this session's DHCPv6-PD server to the IPv6
	// prefix pool. The zero value delegates nothing: every Solicit is
	// answered NoPrefixAvail.
	PrefixDelegation PrefixDelegation `json:"-"`

	// IPTimeout bounds how long the per-session goroutine waits for
	// Driver.IPResponse after emitting EventIPRequest. Zero means use
	// the package default (30s). On timeout the session emits
	// EventSessionDown and an LCP Terminate-Request.
	// A claimed initial L2TP accounting assignment uses this same duration
	// from before publication to bound its local approval and transport ACK.
	IPTimeout time.Duration

	// Proxy LCP bytes from L2TP ICCN AVPs (RFC 2661 Section 4.4.5).
	// When all three are present and RenegotiateProxyLCP is false, the LCP
	// FSM short-circuits to the Opened state with the proxied options.
	// Empty slices mean no proxy data; LCP runs the full negotiation.
	ProxyLCPInitialRecv []byte // AVP 26: Initial-Received-LCP-CONFREQ
	ProxyLCPLastSent    []byte // AVP 27: Last-Sent-LCP-CONFREQ
	ProxyLCPLastRecv    []byte // AVP 28: Last-Received-LCP-CONFREQ

	// RenegotiateProxyLCP is the LNS policy `l2tp proxy-lcp renegotiate`:
	// the session ignores the three proxy LCP slices and negotiates LCP
	// itself from the synthetic Open, with its own Magic-Number, MRU and
	// Auth-Protocol. False is `proxy-lcp accept`, the default, which uses
	// valid proxy LCP. The slices stay set either way so the outcome
	// (EventLCPUp.ProxyLCP) can tell a renegotiated session from one that
	// received no proxy LCP.
	RenegotiateProxyLCP bool

	// CaptureProxyLCP asks the session to record its LCP exchange and hand
	// it out on EventAuthRequest.ProxyLCP, for a LAC that may relay the
	// subscriber by realm (RFC 2661 Section 4.4.5). False everywhere else.
	CaptureProxyLCP bool

	// PeerAddr is informational, used for log fields. Not used for
	// any I/O decision (the chan fd already routes to the peer).
	PeerAddr netip.AddrPort

	// PPPoE-specific fields for RADIUS attribute passthrough.
	// Set by the PPPoE access concentrator; left empty for L2TP sessions.
	AccessInterface string           // Access interface name (e.g. "eth0")
	SubscriberMAC   net.HardwareAddr // Subscriber CPE MAC address
	ServiceName     string           // PPPoE Service-Name from PADR
	VendorTags      []byte           // Raw vendor-specific tags from PADI/PADR (TR-101 etc.)
}

// PrefixDelegation is a session's binding to the IPv6 prefix pool. PPP is a
// leaf and imports no pool, so the transport fills it from the pool's
// registration, bound to the session's SubscriberID. The DHCPv6 worker calls
// Allocate on a Solicit and Release on a DHCPv6 Release that names the lease,
// or at IPv6 service stop when none came first. Both MUST be safe for
// concurrent use: sessions run on their own goroutines.
type PrefixDelegation struct {
	// Allocate returns the subscriber's delegated prefix, or false when the
	// pool has none to give. Nil means no pool is configured.
	Allocate func() (netip.Prefix, bool)
	// Release returns the delegated prefix to its pool. Nil releases
	// nothing; the pool then reclaims the prefix at session-down.
	Release func(netip.Prefix)
}

// closeFiles releases a refused or canceled ownership transfer. The factory
// already transferred the handle even when the driver refuses its payload.
func (s *StartSession) closeFiles() {
	if sessionResourceMissing(s.Dataplane) {
		return
	}
	if err := s.Dataplane.Close(); err != nil {
		ReportCleanupFailure(s.Dataplane.Identity(), CleanupSession, err)
		failure := opererr.Wrap(err, "PPP resources for a refused session could not be released",
			"Removal remains unconfirmed; inspect the recorded owner error and repair it before retrying service", CleanupFailureFix)
		pppLog().Warn(failure.Problem(), "error", err,
			"tunnel-id", s.TunnelID, "session-id", s.SessionID,
			"why", failure.Why(), "code", CodeDoctorPPPCleanup, "fix", failure.Fix())
	}
	s.Dataplane = nil
	s.Frames = nil
}

// sessionResourceMissing checks raw session transfers before calling an
// interface supplied by a factory. A typed nil owns no releasable resource.
// It runs only at admission and release, never on the packet path.
func sessionResourceMissing(resource any) bool {
	if resource == nil {
		return true
	}
	value := reflect.ValueOf(resource)
	// Only the nil-capable kinds support IsNil.
	//exhaustive:ignore
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}
