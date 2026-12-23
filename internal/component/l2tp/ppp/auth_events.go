// Design: docs/research/l2tpv2-ze-integration.md -- PPP auth-phase event boundary
// Related: events.go -- lifecycle events sealed sum (EventsOut())
// Related: manager.go -- Driver owns AuthEventsOut() and AuthResponse()
// Related: request.go -- per-wait response capability

package ppp

import (
	"fmt"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
)

// AuthMethod identifies the PPP authentication protocol negotiated for
// a session. The zero value (AuthMethodNone) means LCP advertised no
// Auth-Protocol option; the session is accepted without wire-level auth
// packets, though the auth event still fires so an external handler can
// log or deny.
//
// Phase 6a used the string "none"; 6b replaces string method names
// with this enum so the switch in the auth codec dispatch is
// compile-time exhaustive.
type AuthMethod uint8

const (
	AuthMethodNone AuthMethod = iota
	AuthMethodPAP
	AuthMethodCHAPMD5
	AuthMethodMSCHAPv2
)

// String returns the human-readable method name for logs. Panics on an
// unregistered value rather than returning "unknown" -- every AuthMethod
// const MUST appear in this switch; drift is a programmer error.
func (m AuthMethod) String() string {
	// enumeration: gated by TestAuthMethodVocabularyMatchesModel
	switch m {
	case AuthMethodNone:
		return "none"
	case AuthMethodPAP:
		return "pap"
	case AuthMethodCHAPMD5:
		return "chap-md5"
	case AuthMethodMSCHAPv2:
		return "ms-chap-v2"
	}
	panic("BUG: unknown AuthMethod")
}

// ParseAuthMethod maps the config spelling of a PPP authentication protocol
// to its AuthMethod. The spellings are the ones the YANG enumerations use, and
// they are String()'s output, so config, logs and events all name a method the
// same way.
//
// Both PPP transports read it: the L2TP LNS (`l2tp auth-method`) and the PPPoE
// access concentrator (`pppoe auth-method`). It lives here because the type
// does, and because pppoe MUST NOT import the l2tp package (doc.go).
func ParseAuthMethod(v string) (AuthMethod, error) {
	for _, method := range authMethods {
		if method.String() == v {
			return method, nil
		}
	}
	return AuthMethodNone, fmt.Errorf("unsupported method %q", v)
}

// authMethods is every method the type carries. String above spells each one,
// so this list holds no second copy of the vocabulary and a method added to the
// const block without a String arm panics on its first render rather than
// parsing into silence (ai/rules/principles.md).
var authMethods = [...]AuthMethod{
	AuthMethodNone,
	AuthMethodPAP,
	AuthMethodCHAPMD5,
	AuthMethodMSCHAPv2,
}

// AuthEvent is the sealed sum emitted on Driver.AuthEventsOut(). The
// consumer (l2tp-auth plugin in production, a test responder in unit
// tests) reads EventAuthRequest, validates credentials out-of-band,
// and calls Driver.AuthResponse to unblock the session goroutine.
//
// EventAuthSuccess and EventAuthFailure are emitted AFTER the session
// consumes the response -- they report the outcome to the consumer
// for logging / metrics, not to drive further behavior.
//
// Separated from Event (lifecycle) so L2TP's reactor is not forced to
// pattern-match auth types it has no use for. See also the
// exhaustiveness pin near the bottom of this file.
type AuthEvent interface {
	isAuthEvent()
}

// EventAuthRequest is the request to validate peer credentials. The
// consumer MUST pass this exact request to Driver.AuthResponse(request, ...)
// within the configured auth-timeout (future phases) or the session
// times out.
//
// Challenge and Response are opaque bytes. For CHAP-MD5, Challenge is
// the 16-byte value ze sent and Response is the 16-byte MD5 digest the
// peer returned. For MS-CHAPv2, Challenge is the 16-byte Authenticator
// Challenge ze sent and Response is Peer-Challenge (16) ||
// NT-Response (24) = 40 bytes: Reserved and Flags are validated as
// zero at parse time and not exposed (the RFC 2759 Section 5 hash
// recipes do not take them). PAP leaves Challenge empty and places
// the cleartext password in Response. Phase 1 of 6b emits only
// AuthMethodNone with all opaque fields empty; later phases populate
// them as wire codecs land.
type EventAuthRequest struct {
	// SubscriberID is the opaque identity supplied by StartSession.
	SubscriberID string
	Control      SessionControl
	pending      *authRequest
	TunnelID     uint16
	SessionID    uint16
	Method       AuthMethod
	Identifier   uint8
	Username     string
	Challenge    []byte
	Response     []byte
	PeerName     string
	// ProxyLCP is the LCP exchange of a session started with
	// StartSession.CaptureProxyLCP (a PPPoE AC that has realm relay
	// bindings), nil otherwise. A realm relay sends it to the LNS.
	ProxyLCP *ProxyLCPCapture
}

func (EventAuthRequest) isAuthEvent() {}

// eventAuthSuccess is emitted after the per-session goroutine consumes
// an accept response. Informational -- the session transitions to
// EventSessionUp on Event (lifecycle) channel immediately after.
type eventAuthSuccess struct {
	Control   SessionControl
	TunnelID  uint16
	SessionID uint16
}

func (eventAuthSuccess) isAuthEvent() {}

// eventAuthFailure is emitted after the per-session goroutine consumes
// a reject response or an auth-timeout fires. Reason is human-readable
// for logs; consumers MUST NOT parse it for control flow.
type eventAuthFailure struct {
	Control   SessionControl
	TunnelID  uint16
	SessionID uint16
	Reason    string
}

func (eventAuthFailure) isAuthEvent() {}

// authResponseMsg carries the consumer's decision from
// Driver.AuthResponse into the exact request's answer channel.
// AuthResponseBlob is the opaque Authenticator-Response payload for
// MS-CHAPv2 Success; empty for PAP / CHAP-MD5 / AuthMethodNone.
type authResponseMsg struct {
	accept           bool
	message          string
	authResponseBlob []byte
	framedRoutes     []l2tpevents.FramedRoute
	// framedMTU is the staged Framed-MTU of an accepted original round,
	// from 68 to 65535, or zero (EventAuthRequest.StageFramedMTU).
	framedMTU uint16
	// terminate asks the session to close the link with an LCP
	// Terminate-Request after a reject (Driver.RefuseAuth).
	terminate bool
	// displayText marks message as human-readable text Ze wrote itself
	// (Driver.RefuseAuth), not a handler's reply. An MS-CHAPv2 reject wraps
	// such text in the RFC 2759 Section 6 field set. A handler's message has
	// that form already when Driver.AuthResponse receives it, because the
	// transport's auth drain passed it through AuthReplyMessage.
	displayText bool
}

// Compile-time exhaustiveness pin. Bumping the array length without
// updating every consumer's switch produces a build failure in the
// consumer, not here: the array type enforces that each concrete
// AuthEvent appears at least once in this file.
var _ = [3]AuthEvent{
	EventAuthRequest{},
	eventAuthSuccess{},
	eventAuthFailure{},
}
