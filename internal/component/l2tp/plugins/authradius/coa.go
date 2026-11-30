// Design: docs/research/l2tpv2-ze-integration.md -- CoA/DM listener
// RFC: rfc/short/rfc5176.md -- Section 2.3 Request Authenticator, Section 3.4 Message-Authenticator, Section 3.5 Error-Cause
// Related: register.go -- plugin lifecycle starts/stops the listener
// Related: config.go -- CoAPort configuration

package l2tpauthradius

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/component/traffic"
	coreCos "github.com/ze-software/ze/internal/core/cos"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/ze"
)

// coaListener handles RADIUS CoA-Request and Disconnect-Request packets
// per RFC 5176. It validates the authenticator using the RADIUS shared
// secret, identifies the matching L2TP session, and either emits a
// rate-change event (CoA) or tears down the session (DM).
type coaListener struct {
	conn     *net.UDPConn
	cfg      coaListenerConfig
	done     chan struct{}
	replayMu sync.Mutex
	replay   map[coaReplayKey]coaReplayEntry
}

// coaListenerConfig is what an operator's configuration decides about the
// listener. It is passed as one value so each call site names what it sets.
type coaListenerConfig struct {
	Port           int
	Secrets        map[string][]byte // source IP -> shared secret
	DefaultSecret  []byte
	Bus            ze.EventBus
	Dispatch       coaCommandDispatch
	AllowedSources []net.IP

	// CoARequireMessageAuthenticator is the `coa-require-message-authenticator` leaf
	// (yang/ze-l2tp-auth-radius-conf.yang). False is the RFC 5176 Section 3.4
	// behavior: the attribute is optional and its absence is not a reason to
	// discard.
	CoARequireMessageAuthenticator bool
}

// coaReplayKey is what makes two requests copies of one: RFC 5176 Section
// 2.3's source IP address, source UDP port and Identifier. The Request
// Authenticator is not in the key but in the entry (coaReplayEntry), so a new
// request on a cached triple replaces the entry rather than sitting beside it.
type coaReplayKey struct {
	source     netip.AddrPort
	identifier uint8
}

// coaReplayEntry is the response a request earned, with the Request
// Authenticator of that request. A lookup whose Authenticator differs is a
// miss: RFC 5176 Section 2.3 has a retransmission keep its Authenticator, so a
// different one is a new request. The Code needs no field of its own, because
// the Request Authenticator hashes it (RFC 2866 Section 3).
type coaReplayEntry struct {
	seen          time.Time
	authenticator [radius.AuthenticatorLen]byte
	response      []byte
}

const coaReplayWindow = 5 * time.Minute

func newCoAListener(cfg coaListenerConfig) (*coaListener, error) {
	var bAddr textbuf.Buffer
	addr, err := net.ResolveUDPAddr("udp4", bAddr.Reset().Byte(':').Int(int64(cfg.Port)).String())
	if err != nil {
		return nil, fmt.Errorf("coa: resolve: %w", err)
	}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		return nil, fmt.Errorf("coa: listen: %w", err)
	}
	cl := &coaListener{
		conn:   conn,
		cfg:    cfg,
		done:   make(chan struct{}),
		replay: make(map[coaReplayKey]coaReplayEntry),
	}
	go cl.serve()
	return cl, nil
}

func (cl *coaListener) Close() error {
	err := cl.conn.Close()
	<-cl.done
	return err
}

// serve is the listener's one reader: one goroutine for the listener's
// lifetime, started by newCoAListener and ended by Close, which closes the
// socket and waits for done. The serving is the request task (serveRequests),
// entered again after a contained panic, so a Ze defect met in one request
// answers that request and never stops the listener.
func (cl *coaListener) serve() {
	defer close(cl.done)
	buf := make([]byte, radius.MaxPacketLen)
	for cl.serveRequests(buf) {
		// The pass ended on a contained panic; the next one reads on.
	}
}

// serveRequests is the request task: it answers requests until the socket
// closes, answering false, or until a panic ends the pass, answering true. A
// request that passed every authentication check is then answered with a NAK
// carrying Error-Cause 506 (Resources Unavailable), which the replay cache
// keeps, so a retransmission gets the same NAK. One that had not passed them
// cannot be answered under its sender's secret and is dropped, as a packet that
// fails those checks is. The replay cache's mutex is held only under defer, so
// the unwind leaves it free.
func (cl *coaListener) serveRequests(buf []byte) (again bool) {
	var from *net.UDPAddr       // the sender of the request being served
	var admitted *radius.Packet // that request, once authenticated
	describe := func() taskguard.Context {
		if admitted == nil {
			return taskguard.Context{Unit: "request from " + from.String()}
		}
		return taskguard.Context{Unit: "request from " + from.String(), MessageType: coaCodeName(admitted.Code)}
	}
	defer coaRequestTask.Contain(describe, func(*taskguard.Panic) {
		again = true
		if admitted == nil {
			return
		}
		// RFC 5176 Section 3.5: "\"Resources Unavailable\" is a fatal error sent
		// when a CoA or Disconnect-Request could not be honored due to lack of
		// available NAS resources (memory, non-volatile storage, etc.)."
		cl.sendResponse(from, admitted, nakCode(admitted.Code), radius.ErrorCauseResourcesUnavailable)
	})

	for {
		n, source, err := cl.conn.ReadFromUDP(buf)
		if err != nil {
			return false
		}
		from, admitted = source, nil
		admitted = cl.admitRequest(buf[:n], from)
		if admitted != nil {
			cl.answerRequest(admitted, from)
		}
	}
}

// admitRequest runs the checks that authenticate a request, and answers the
// decoded request when every one passed, or nil when the packet was discarded.
func (cl *coaListener) admitRequest(data []byte, from *net.UDPAddr) *radius.Packet {
	if len(data) < radius.MinPacketLen {
		return nil
	}

	// RFC 5176 Section 2.3: "The Dynamic Authorization Server MUST use the source
	// IP address of the RADIUS UDP packet to decide which shared secret to use,
	// so that requests can be proxied." Ze narrows that to the configured Dynamic
	// Authorization Clients: a source with no secret has no way to authenticate.
	if !cl.isAllowedSource(from.IP) {
		logger().Debug("coa: source not in allowed list, discarding", "from", from)
		return nil
	}

	// RFC 5176 Section 2.3: "The Request Authenticator is calculated the same way
	// as for an Accounting-Request, specified in [RFC2866]." Verify it before any
	// attribute is read.
	secret := cl.secretForSource(from.IP)
	if !radius.VerifyCoARequestAuth(data, secret) {
		logger().Debug("coa: invalid authenticator, discarding", "from", from)
		return nil
	}

	pkt, err := radius.Decode(data)
	if err != nil {
		logger().Warn("coa: decode failed", "from", from, "error", err)
		return nil
	}
	if pkt.Code != radius.CodeCoARequest && pkt.Code != radius.CodeDisconnectRequest {
		logger().Warn("coa: unexpected code", "code", pkt.Code, "from", from)
		return nil
	}
	// RFC 5176 Section 3.4: "The Message-Authenticator Attribute MAY be used to
	// authenticate and integrity-protect CoA-Request, CoA-ACK, CoA-NAK,
	// Disconnect-Request, Disconnect-ACK, and Disconnect-NAK packets in order to
	// prevent spoofing." A MAY, so a request that carries none is answered, and
	// only the `coa-require-message-authenticator` leaf makes its absence a discard.
	hasMessageAuthenticator := pkt.FindAttr(radius.AttrMessageAuthenticator) != nil
	if !hasMessageAuthenticator && cl.cfg.CoARequireMessageAuthenticator {
		logger().Debug("coa: missing message-authenticator, discarding", "from", from)
		return nil
	}

	// RFC 5176 Section 3.4: "A Dynamic Authorization Server receiving a
	// CoA-Request or Disconnect-Request with a Message-Authenticator Attribute
	// present MUST calculate the correct value of the Message-Authenticator and
	// silently discard the packet if it does not match the value sent."
	// VerifyCoAMessageAuthenticator answers false for an ABSENT attribute, which
	// is right for a guard and wrong for this question, so presence is read here
	// rather than inferred from the verdict.
	if hasMessageAuthenticator && !radius.VerifyCoAMessageAuthenticator(data, secret) {
		logger().Debug("coa: invalid message-authenticator, discarding", "from", from)
		return nil
	}
	return pkt
}

// answerRequest answers an authenticated request: a replayed copy with its
// cached response, a refused one with a NAK, an accepted one with the change
// and its ACK.
func (cl *coaListener) answerRequest(pkt *radius.Packet, from *net.UDPAddr) {

	// RFC 5176 Section 2.3: "A Dynamic Authorization Server implementing this
	// specification MUST be capable of detecting a duplicate request if it has
	// the same source IP address, source UDP port, and Identifier within a short
	// span of time." A duplicate is answered with the response the first copy
	// earned, so a retransmission never applies a change twice. The check sits
	// after both authenticator checks, so an unauthenticated packet never
	// touches the cache.
	if cached := cl.cachedReplay(from.AddrPort(), pkt); cached != nil {
		cl.sendRawResponse(from, cached)
		return
	}

	switch eventTimestampState(pkt, time.Now()) {
	case eventTimestampStale:
		// RFC 5176 Section 6.3: "If the Event-Timestamp Attribute is not current,
		// then the packet MUST be silently discarded." A NAK here would answer a
		// replayed packet and tell its sender that the secret is right.
		logger().Debug("coa: event-timestamp outside the replay window, discarding", "from", from)
		return
	case eventTimestampAbsent:
		// RFC 5176 Section 6.3: "Implementations SHOULD be configurable to discard
		// CoA-Request or Disconnect-Request packets not containing an
		// Event-Timestamp Attribute." Without it there is no replay protection, so
		// the request is refused rather than honored.
		cl.sendResponse(from, pkt, nakCode(pkt.Code), radius.ErrorCauseInvalidRequest)
		return
	case eventTimestampCurrent:
	default:
		panic("BUG: unknown CoA timestamp classification")
	}

	// RFC 5176 Section 3.2: "A NAS MUST respond to a CoA-Request including a
	// Service-Type Attribute with value \"Authorize Only\" with a CoA-NAK; a
	// CoA-ACK MUST NOT be sent. If the NAS does not support a Service-Type value
	// of \"Authorize Only\", then it MUST respond with a CoA-NAK; an Error-Cause
	// Attribute with a value of 405 (Unsupported Service) SHOULD be included."
	// This NAS supports no Service-Type value in a CoA-Request, so the
	// unsupported branch takes every one of them.
	if pkt.Code == radius.CodeCoARequest && pkt.FindAttr(radius.AttrServiceType) != nil {
		logger().Debug("coa: service-type is not supported in a CoA-Request", "from", from)
		cl.sendResponse(from, pkt, radius.CodeCoANAK, radius.ErrorCauseUnsupportedService)
		return
	}

	// RFC 5176 Section 2.3: "In CoA-Request and Disconnect-Request packets, all
	// attributes MUST be treated as mandatory," and a NAS "MUST respond to a
	// CoA-Request containing one or more unsupported attributes or Attribute
	// values with a CoA-NAK". Section 3 adds that "A Disconnect-Request MUST
	// contain only NAS and session identification attributes."
	if attrType, found := unsupportedAttr(pkt); found {
		logger().Debug("coa: unsupported attribute", "attribute", attrType, "from", from)
		cl.sendResponse(from, pkt, nakCode(pkt.Code), radius.ErrorCauseUnsupportedAttribute)
		return
	}
	if attrType, found := unsupportedAttrValue(pkt); found {
		logger().Debug("coa: unsupported attribute value", "attribute", attrType, "from", from)
		cl.sendResponse(from, pkt, nakCode(pkt.Code), radius.ErrorCauseInvalidAttributeValue)
		return
	}

	switch pkt.Code {
	case radius.CodeCoARequest:
		cl.handleCoA(pkt, from)
	case radius.CodeDisconnectRequest:
		cl.handleDisconnect(pkt, from)
	}
}

// coaSupportedAttrs are the attribute types this NAS accepts in a CoA-Request:
// the three session identification attributes this NAS evaluates, the
// transport attributes its Section 3.6 table allows in every packet, and the two
// authorization-change attributes this NAS implements (Filter-Id and
// Vendor-Specific, which carry the rate and the CoS profile).
var coaSupportedAttrs = map[uint8]bool{
	radius.AttrUserName:             true,
	radius.AttrNASPort:              true,
	radius.AttrServiceType:          true,
	radius.AttrFilterID:             true,
	radius.AttrState:                true,
	radius.AttrVendorSpecific:       true,
	radius.AttrProxyState:           true,
	radius.AttrAcctSessionID:        true,
	radius.AttrEventTimestamp:       true,
	radius.AttrMessageAuthenticator: true,
}

// disconnectSupportedAttrs are the attribute types this NAS accepts in a
// Disconnect-Request. RFC 5176 Section 3: "A Disconnect-Request MUST contain
// only NAS and session identification attributes." The rest of this set is what
// the Section 3.6 Disconnect table allows in a Request: Reply-Message, Class,
// Acct-Terminate-Cause, Proxy-State, Event-Timestamp and Message-Authenticator.
// Service-Type and State are 0 in that table, so neither is here.
//
// EAP-Message is in that table and is NOT here. This subscriber NAS offers its
// PPP peers no EAP service (only the admin login runs EAP, in the radius
// package), and RFC 2865 Section 1.1 says "A NAS that does not implement a
// given service MUST NOT implement the RADIUS attributes for that service".
// Section 2.3 gives the answer for an attribute the NAS does not support: a
// Disconnect-NAK with Error-Cause 401.
//
// Vendor-Specific is in that table and is NOT here either. This NAS reads no
// vendor attribute in a Disconnect-Request, and Section 2.3 makes every
// attribute mandatory, so one it would ignore is refused with a 401.
var disconnectSupportedAttrs = map[uint8]bool{
	radius.AttrUserName:             true,
	radius.AttrNASPort:              true,
	radius.AttrReplyMessage:         true,
	radius.AttrClass:                true,
	radius.AttrProxyState:           true,
	radius.AttrAcctSessionID:        true,
	radius.AttrAcctTerminateCause:   true,
	radius.AttrEventTimestamp:       true,
	radius.AttrMessageAuthenticator: true,
}

// unsupportedAttr answers the first attribute type the request carries that this
// NAS does not support, and whether it found one. The caller answers a NAK,
// because RFC 5176 Section 2.3 makes every attribute of a CoA-Request or
// Disconnect-Request mandatory: an attribute silently ignored is an
// authorization change the client believes it made.
func unsupportedAttr(pkt *radius.Packet) (uint8, bool) {
	supported := coaSupportedAttrs
	if pkt.Code == radius.CodeDisconnectRequest {
		supported = disconnectSupportedAttrs
	}
	for i := range pkt.Attrs {
		if !supported[pkt.Attrs[i].Type] {
			return pkt.Attrs[i].Type, true
		}
	}
	return 0, false
}

// fixedLengthAttrs are the supported attributes whose value has one length:
// the four-octet integer and time values of RFC 2865 Section 5, RFC 2866
// Section 5.10 and RFC 2869 Section 5.3.
var fixedLengthAttrs = map[uint8]int{
	radius.AttrNASPort:            4,
	radius.AttrServiceType:        4,
	radius.AttrAcctTerminateCause: 4,
	radius.AttrEventTimestamp:     4,
}

// unsupportedAttrValue answers the first supported attribute whose value this
// NAS cannot read, and whether it found one: a fixed-length value of another
// length. The caller answers a NAK carrying Error-Cause 407.
//
// RFC 5176 Section 2.3: "A NAS MUST respond to a Disconnect-Request containing
// one or more unsupported attributes or Attribute values with a Disconnect-NAK;
// an Error-Cause Attribute with value 401 (Unsupported Attribute) or 407
// (Invalid Attribute Value) MAY be included." A NAS-Port of two octets would
// otherwise stop narrowing the session match and be ignored.
func unsupportedAttrValue(pkt *radius.Packet) (uint8, bool) {
	for i := range pkt.Attrs {
		want, fixed := fixedLengthAttrs[pkt.Attrs[i].Type]
		if !fixed {
			continue
		}
		if len(pkt.Attrs[i].Value) != want {
			return pkt.Attrs[i].Type, true
		}
	}
	return 0, false
}

// secretForSource returns the shared secret for the given source IP.
// Falls back to the default secret if no per-source secret is configured.
func (cl *coaListener) secretForSource(ip net.IP) []byte {
	if s, ok := cl.cfg.Secrets[ip.String()]; ok {
		return s
	}
	return cl.cfg.DefaultSecret
}

// isAllowedSource answers whether a packet's source is a configured Dynamic
// Authorization Client.
//
// RFC 5176 Section 6.1: "A Dynamic Authorization Server MUST silently discard
// Disconnect-Request or CoA-Request packets from untrusted sources."
//
// An EMPTY list answers no, and that is the whole of this function's care. The
// list is `serverIPs(cfg.Servers)` and the listener starts only when
// `len(cfg.Servers) > 0` (registerCallbacks, register.go), so empty never means
// "the operator configured nothing". It means every configured server is a
// hostname and none of them resolved: `resolveCoAHost` logs the failure and
// returns nil. Reading that empty list as "allow everyone" turned a DNS outage
// into an open CoA port, where `secretForSource` then hands `DefaultSecret` to
// any source that asks. A zero value that reads as a valid answer is the defect
// class in plan/journal/zero-value-as-valid-answer.md, and a guard whose empty
// input means yes is the one ai/rules/evidence.md names.
func (cl *coaListener) isAllowedSource(ip net.IP) bool {
	for _, allowed := range cl.cfg.AllowedSources {
		if allowed.Equal(ip) {
			return true
		}
	}
	return false
}

func (cl *coaListener) handleCoA(pkt *radius.Packet, from *net.UDPAddr) {
	change, cause := readCoAChange(pkt)
	if cause != 0 {
		logger().Debug("coa: authorization change refused", "error-cause", cause, "from", from)
		cl.sendResponse(from, pkt, radius.CodeCoANAK, cause)
		return
	}

	// Try subscriber registry first (works for both PPPoE and L2TP).
	if subSess, ok := cl.findSubscriberSession(pkt); ok {
		if subSess.AccessType == subscriber.AccessL2TP {
			original, err := captureCoASession(l2tp.SessionSnapshot{
				Birth: subSess.L2TPBirth, LocalSID: subSess.SessionID, TunnelLocalTID: subSess.TunnelID,
			})
			if err != nil {
				cl.sendResponse(from, pkt, radius.CodeCoANAK, radius.ErrorCauseSessionNotFound)
				return
			}
			snapshot, err := original.Snapshot()
			if err != nil {
				cl.sendResponse(from, pkt, radius.CodeCoANAK, radius.ErrorCauseSessionNotFound)
				return
			}
			if snapshot.SubscriberID != subSess.ID {
				cl.sendResponse(from, pkt, radius.CodeCoANAK, radius.ErrorCauseSessionNotFound)
				return
			}
			subSess.PppInterface = snapshot.PppInterface
		}
		cl.applySubscriberCoA(pkt, from, &subSess, &change)
		return
	}

	// The L2TP walk answers a CoA-Request the registry lookup cannot: one
	// naming its session by User-Name or NAS-Port with no Acct-Session-Id. An
	// L2TP CoA-Request naming its issued id took the registry route above,
	// where applySubscriberCoA refuses a CoS profile for an entry with no
	// access interface, as the guard below does.
	matched, found := cl.oneSession(pkt, from, radius.CodeCoANAK)
	if !found {
		return
	}

	original, err := captureCoASession(matched)
	if err != nil {
		cl.sendResponse(from, pkt, radius.CodeCoANAK, radius.ErrorCauseSessionNotFound)
		return
	}
	sess, err := original.Snapshot()
	if err != nil {
		cl.sendResponse(from, pkt, radius.CodeCoANAK, radius.ErrorCauseSessionNotFound)
		return
	}
	sid := sess.LocalSID

	// RFC 5176 Section 2.3: "If one or more authorization changes specified in a
	// CoA-Request cannot be carried out, the NAS MUST send a CoA-NAK." The event
	// bus is the only route from here to the shaper, so its absence is a NAS-side
	// failure. It is answered before the first event leaves, so no partial change
	// sits behind a NAK.
	if cl.cfg.Bus == nil {
		logger().Warn("coa: no event bus, the authorization change cannot be carried out", "from", from)
		cl.sendResponse(from, pkt, radius.CodeCoANAK, radius.ErrorCauseResourcesUnavailable)
		return
	}

	// A CoS profile is applied to an access interface, which an L2TP-only session
	// does not carry. RFC 5176 Section 2.3 owes a CoA-NAK here, not an ACK
	// reporting a change this NAS did not make.
	if change.cosProfile != "" {
		logger().Warn("coa: CoS change asked for an L2TP-only session with no access interface",
			"session", sid, "profile", change.cosProfile)
		cl.sendResponse(from, pkt, radius.CodeCoANAK, radius.ErrorCauseResourcesUnavailable)
		return
	}

	// RFC 5176 Section 2.3: the ACK follows confirmed backend application.
	if err := cl.confirmCoA(&subscriber.Session{
		ID: sess.SubscriberID, L2TPBirth: sess.Birth, AccessType: subscriber.AccessL2TP,
		TunnelID: sess.TunnelLocalTID, SessionID: sid, PppInterface: sess.PppInterface,
	}, &change, from.IP.String()); err != nil {
		logger().Warn("Subscriber authorization failed; inspect shaping and repair the backend before retrying the request",
			"code", codeDoctorRADIUSCoAApply, "error", err, "from", from, "fix", coaHealthFix)
		cl.sendResponse(from, pkt, radius.CodeCoANAK, radius.ErrorCauseResourcesUnavailable)
		return
	}
	if _, emitErr := subevents.SessionRateChange.Emit(cl.cfg.Bus, &subevents.SessionRateChangePayload{
		SessionID:    sess.SubscriberID,
		DownloadRate: change.download,
		UploadRate:   change.upload,
	}); emitErr != nil {
		logger().Warn("coa: emit rate-change failed", "error", emitErr)
	}

	cl.sendResponse(from, pkt, radius.CodeCoAACK, 0)
	logger().Info("coa: accepted CoA",
		"session", sid, "download-bps", change.download, "upload-bps", change.upload, "from", from)
}

// applySubscriberCoA carries out a CoA-Request against a subscriber-registry
// session.
//
// RFC 5176 Section 2.3: "State changes resulting from a CoA-Request MUST be
// atomic: if the CoA-Request is successful for all matching sessions, the NAS
// MUST send a CoA-ACK in reply, and all requested authorization changes MUST be
// made. If the CoA-Request is unsuccessful for any matching sessions, the NAS
// MUST send a CoA-NAK in reply, and the requested authorization changes MUST
// NOT be made for any of the matching sessions." The subscriber registry answers
// with one session, so "all matching sessions" is that session.
//
// Every owner prepares before either applies. A failed apply restores each
// prepared owner's last confirmed state; an ACK follows all successful owner
// results. The subscriber events below then notify observers of either
// transport and carry no apply authority.
func (cl *coaListener) applySubscriberCoA(pkt *radius.Packet, from *net.UDPAddr, sub *subscriber.Session, change *coaChange) {
	if cl.cfg.Bus == nil {
		logger().Warn("coa: no event bus, the authorization change cannot be carried out", "from", from)
		cl.sendResponse(from, pkt, radius.CodeCoANAK, radius.ErrorCauseResourcesUnavailable)
		return
	}
	// A CoS profile is applied to an access interface. A session with none
	// cannot take the CoS part, so the whole request is refused before the rate
	// part is made.
	if change.cosProfile != "" && sub.AccessInterface == "" {
		logger().Warn("coa: CoS change asked for a subscriber session with no access interface",
			"subscriber", sub.ID, "profile", change.cosProfile)
		cl.sendResponse(from, pkt, radius.CodeCoANAK, radius.ErrorCauseResourcesUnavailable)
		return
	}
	// RFC 5176 Section 2.3.
	if err := cl.confirmCoA(sub, change, from.IP.String()); err != nil {
		logger().Warn("Subscriber authorization failed; inspect shaping and repair the backend before retrying the request",
			"code", codeDoctorRADIUSCoAApply, "error", err, "from", from, "fix", coaHealthFix)
		cl.sendResponse(from, pkt, radius.CodeCoANAK, radius.ErrorCauseResourcesUnavailable)
		return
	}
	if change.hasRate {
		if _, err := subevents.SessionRateChange.Emit(cl.cfg.Bus, &subevents.SessionRateChangePayload{
			SessionID:    sub.ID,
			DownloadRate: change.download,
			UploadRate:   change.upload,
		}); err != nil {
			logger().Warn("coa: emit subscriber rate-change failed", "error", err)
		}
	}
	if change.cosProfile != "" {
		if _, err := subevents.SessionCoSChange.Emit(cl.cfg.Bus, &subevents.SessionCoSChangePayload{
			SessionID:       sub.ID,
			AccessInterface: sub.AccessInterface,
			ProfileName:     change.cosProfile,
		}); err != nil {
			logger().Warn("coa: emit cos-change failed", "error", err)
		}
	}
	cl.sendResponse(from, pkt, radius.CodeCoAACK, 0)
	logger().Info("coa: accepted CoA",
		"subscriber", sub.ID, "download-bps", change.download, "upload-bps", change.upload,
		"cos-profile", change.cosProfile, "from", from)
}

func (cl *coaListener) handleDisconnect(pkt *radius.Packet, from *net.UDPAddr) {
	// Try subscriber registry first for PPPoE sessions.
	if subSess, ok := cl.findSubscriberSession(pkt); ok && subSess.AccessType == subscriber.AccessPPPoE {
		// PPPoE disconnect: look up the PPPoE subsystem and tear down.
		// The PPP driver's StopSession triggers EventSessionDown which
		// cleans up the subscriber registry via the event consumer.
		// The session was located and this NAS cannot remove it, which is RFC 5176
		// Section 3.5's 504 (Session Context Not Removable), not 503.
		logger().Info("coa: disconnect-request for PPPoE session not yet wired to PPPoE teardown",
			"subscriber", subSess.ID, "from", from)
		cl.sendResponse(from, pkt, radius.CodeDisconnectNAK, radius.ErrorCauseSessionNotRemovable)
		return
	}

	matched, found := cl.oneSession(pkt, from, radius.CodeDisconnectNAK)
	if !found {
		return
	}

	// The session was located, and the L2TP service that would remove it stopped
	// in between. RFC 5176 Section 3.5: "\"Session Context Not Removable\" is a
	// fatal error sent in response to a Disconnect-Request if the NAS was able to
	// locate the session context, but could not remove it for some reason." 503
	// (Session Context Not Found) is for a context that "does not exist on the
	// NAS", which is not what the NAS saw.
	original, err := captureCoASession(matched)
	if err != nil {
		cl.sendResponse(from, pkt, radius.CodeDisconnectNAK, radius.ErrorCauseSessionNotRemovable)
		return
	}
	sid := matched.LocalSID

	// RFC 5176 Section 2.3: "a NAS MUST send a Disconnect-NAK in reply if any of
	// the matching sessions cannot be successfully terminated."
	// RFC 5176 Section 3.5: "\"Session Context Not Removable\" is a fatal error
	// sent in response to a Disconnect-Request if the NAS was able to locate the
	// session context, but could not remove it for some reason. It MUST NOT be
	// sent within a CoA-ACK, CoA-NAK, or Disconnect-ACK, only within a
	// Disconnect-NAK." The session was found, so 503 would misreport it.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := original.Teardown(ctx, l2tpevents.TerminateCauseAdminReset, "RADIUS Disconnect-Request"); err != nil {
		logger().Warn("coa: teardown failed", "session", sid, "error", err)
		cl.sendResponse(from, pkt, radius.CodeDisconnectNAK, radius.ErrorCauseSessionNotRemovable)
		return
	}

	cl.sendResponse(from, pkt, radius.CodeDisconnectACK, 0)
	logger().Info("coa: disconnected session", "session", sid, "from", from)
}

// findSubscriberSession narrows an exact accounting-id registry hit with every
// supported session selector, for PPPoE and L2TP alike.
// RFC 5176 Section 3: "The combination of NAS and session identification
// attributes included in a CoA-Request or Disconnect-Request packet MUST match
// at least one session in order for a Request to be successful; otherwise a
// Disconnect-NAK or CoA-NAK MUST be sent."
func (cl *coaListener) findSubscriberSession(pkt *radius.Packet) (subscriber.Session, bool) {
	acctSessID := pkt.FindAttr(radius.AttrAcctSessionID)
	if acctSessID == nil {
		return subscriber.Session{}, false
	}
	svc := subscriber.LookupService()
	if svc == nil {
		return subscriber.Session{}, false
	}
	session, found := svc.Registry.LookupByAcctSessionID(string(acctSessID))
	if !found {
		return subscriber.Session{}, false
	}
	_, nasPort := session.PPPKey()
	if !sessionSelectorsMatch(pkt, session.Username, uint32(nasPort), func(value []byte) bool {
		return string(value) == session.AcctSessionID
	}) {
		return subscriber.Session{}, false
	}
	return session, true
}

// sessionSelectorsMatch checks each supplied implemented selector, including
// repeated attributes. Both callers match an Acct-Session-Id against the one
// issued id the registry entry holds (findSubscriberSession directly,
// findSessions through issuedIDMatches) without duplicating this guard.
// RFC 5176 Section 3: "The combination of NAS and session identification
// attributes included in a CoA-Request or Disconnect-Request packet MUST match
// at least one session in order for a Request to be successful; otherwise a
// Disconnect-NAK or CoA-NAK MUST be sent."
func sessionSelectorsMatch(pkt *radius.Packet, username string, nasPort uint32, matchesAccount func([]byte) bool) bool {
	// The attribute count is bounded by the admitted RADIUS packet length.
	for i := range pkt.Attrs {
		attr := &pkt.Attrs[i]
		// Admission has already refused every unsupported identification type.
		switch attr.Type {
		case radius.AttrAcctSessionID:
			if !matchesAccount(attr.Value) {
				return false
			}
		case radius.AttrUserName:
			if string(attr.Value) != username {
				return false
			}
		case radius.AttrNASPort:
			if len(attr.Value) != 4 {
				return false
			}
			if binary.BigEndian.Uint32(attr.Value) != nasPort {
				return false
			}
		}
	}
	return true
}

// oneSession answers the single session the request identifies, having already
// sent the NAK when it identifies none or more than one.
//
// RFC 5176 Section 3: "If all NAS identification attributes match, and more than
// one session matches all of the session identification attributes, then a
// CoA-Request or Disconnect-Request MUST apply to all matching sessions."
// Section 2.3 gives the other branch, which is the one this NAS takes: "A NAS
// that does not support dynamic authorization changes applying to multiple
// sessions MUST send a CoA-NAK or Disconnect-NAK in reply; an Error-Cause
// Attribute with value 508 (Multiple Session Selection Unsupported) SHOULD be
// included.".
func (cl *coaListener) oneSession(pkt *radius.Packet, from *net.UDPAddr, nak uint8) (l2tp.SessionSnapshot, bool) {
	sessions := cl.findSessions(pkt)
	if len(sessions) == 0 {
		cl.sendResponse(from, pkt, nak, radius.ErrorCauseSessionNotFound)
		return l2tp.SessionSnapshot{}, false
	}
	if len(sessions) > 1 {
		logger().Info("coa: identification attributes match more than one session",
			"sessions", len(sessions), "from", from)
		cl.sendResponse(from, pkt, nak, radius.ErrorCauseMultiSessionUnsupported)
		return l2tp.SessionSnapshot{}, false
	}
	return sessions[0], true
}

// findSessions answers every L2TP session the request's identification
// attributes match.
//
// RFC 5176 Section 3: "The combination of NAS and session identification
// attributes included in a CoA-Request or Disconnect-Request packet MUST match
// at least one session in order for a Request to be successful; otherwise a
// Disconnect-NAK or CoA-NAK MUST be sent." It is a combination, so each
// attribute the listener evaluates narrows the set rather than opening a second
// route to a session: Acct-Session-Id, User-Name and NAS-Port must all agree
// with the session when the request carries them. A request carrying none of the
// three identifies nothing and matches nothing.
//
// The walk answers what the registry lookup (findSubscriberSession) does not: a
// request carrying no Acct-Session-Id (User-Name or NAS-Port alone), every
// L2TP Disconnect-Request (handleDisconnect takes the registry hit for PPPoE
// only), and, through oneSession, the 508 answer for several matches. It reads
// the issued id from the same registry entry, never from a second record of
// it, so it selects no session a registry lookup would not: the accountant
// writes an Acct-Session-Id as "tunnelID-sessionID-bootTag-counter" (acct.go
// genSessionID) and records it on the entry whose ID is the session's
// subscriber ID, the snapshot row's SubscriberID, and the request's complete
// value must equal it. A row whose entry holds no id (accounting not started
// or retired) matches no Acct-Session-Id, and none is reconstructed from the
// numeric tuple.
func (cl *coaListener) findSessions(pkt *radius.Packet) []l2tp.SessionSnapshot {
	svc := l2tp.LookupService()
	if svc == nil {
		return nil
	}
	acctSessID := pkt.FindAttr(radius.AttrAcctSessionID)
	userName := pkt.FindAttr(radius.AttrUserName)
	nasPortAttr := pkt.FindAttr(radius.AttrNASPort)
	if acctSessID == nil && userName == nil && len(nasPortAttr) != 4 {
		return nil
	}
	registry := subscriber.LookupService()
	snap := svc.Snapshot()
	// The walk is the one the operator's clear by user name or address uses.
	return l2tp.MatchSessions(&snap, func(sess *l2tp.SessionSnapshot) bool {
		// RFC 5176 Section 3: the walk obeys the same full selector guard.
		return sessionSelectorsMatch(pkt, sess.Username, uint32(sess.LocalSID), func(value []byte) bool {
			return issuedIDMatches(registry, sess.SubscriberID, value)
		})
	})
}

// issuedIDMatches reports whether value is the complete Acct-Session-Id the
// registry entry of subscriberID holds. An absent entry, or one holding no
// id, matches nothing.
// RFC 5176 Section 3: "The combination of NAS and session identification
// attributes included in a CoA-Request or Disconnect-Request packet MUST match
// at least one session in order for a Request to be successful; otherwise a
// Disconnect-NAK or CoA-NAK MUST be sent."
func issuedIDMatches(registry *subscriber.Service, subscriberID string, value []byte) bool {
	if registry == nil {
		return false
	}
	entry, found := registry.Registry.Get(subscriberID)
	if !found {
		return false
	}
	if entry.AcctSessionID == "" {
		return false
	}
	return string(value) == entry.AcctSessionID
}

// captureCoASession binds the matched original before any authorization or
// teardown operation. An absent Birth cannot become an unguarded SID lookup.
func captureCoASession(matched l2tp.SessionSnapshot) (l2tp.CapturedSession, error) {
	return l2tp.CaptureMatchedSession(l2tp.LookupService(), &matched)
}

// coaChange is the authorization change a CoA-Request asks for. hasRate and a
// non-empty cosProfile each say that part was asked for; a zero rate is never
// read as "no rate".
type coaChange struct {
	hasRate    bool
	download   uint64
	upload     uint64
	cosProfile string
}

// readCoAChange reads every authorization attribute of a CoA-Request and answers
// the change it asks for, or the Error-Cause for the first value this NAS cannot
// carry out, with nothing applied.
//
// RFC 5176 Section 2.3: "In CoA-Request and Disconnect-Request packets, all
// attributes MUST be treated as mandatory," and "A NAS MUST respond to a
// CoA-Request containing one or more unsupported attributes or Attribute values
// with a CoA-NAK; an Error-Cause Attribute with value 401 (Unsupported
// Attribute) or 407 (Invalid Attribute Value) MAY be included." Every Filter-Id
// and every Vendor-Specific is read, so a value the NAS cannot apply is refused
// even when a supported one rides beside it. A second rate or a second CoS
// profile is refused too: the NAS applies one of each, so the other would be
// ignored.
//
// A request that asks for no change at all is answered 401: it carries no
// authorization attribute this NAS implements.
func readCoAChange(pkt *radius.Packet) (coaChange, uint32) {
	var change coaChange
	for i := range pkt.Attrs {
		var cause uint32
		switch pkt.Attrs[i].Type {
		case radius.AttrFilterID:
			cause = change.addFilterID(string(pkt.Attrs[i].Value))
		case radius.AttrVendorSpecific:
			cause = change.addVendorSpecific(pkt.Attrs[i].Value)
		}
		if cause != 0 {
			return coaChange{}, cause
		}
	}
	if !change.hasRate && change.cosProfile == "" {
		return coaChange{}, radius.ErrorCauseUnsupportedAttribute
	}
	return change, 0
}

// addFilterID adds one Filter-Id to the change, answering 407 for a value that
// is neither a rate nor a CoS profile, or that repeats a part already set.
//
// The rate is read through traffic.ParseFilterIDRate, which is the same function
// the shaper uses at Access-Accept, so a value the NAS accepts at login is a
// value it accepts in a CoA (plan/journal/helper-bypassed-by-an-open-coded-copy.md).
// Both rates are kept because both are enforced: the shaper installs a qdisc for
// the download direction and an ingress policer for the upload one.
func (c *coaChange) addFilterID(value string) uint32 {
	if down, up, ok := traffic.ParseFilterIDRate(value); ok {
		return c.setRate(down, up)
	}
	if name, ok := coreCos.ParseFilterID(value); ok {
		return c.setCoSProfile(name)
	}
	return radius.ErrorCauseInvalidAttributeValue
}

// addVendorSpecific adds one Vendor-Specific attribute to the change: a MikroTik
// Rate-Limit, or a vendor CoS profile attribute matchVendorCoS reads. Any other
// vendor or vendor type is a value this NAS does not support, answered 407.
func (c *coaChange) addVendorSpecific(raw []byte) uint32 {
	vendorID, vendorType, value, err := radius.DecodeVSA(raw)
	if err != nil {
		return radius.ErrorCauseInvalidAttributeValue
	}
	if len(value) == 0 {
		return radius.ErrorCauseInvalidAttributeValue
	}
	if vendorID == radius.VendorMikrotik && vendorType == radius.MikrotikRateLimit {
		down, up := parseMikrotikRate(value)
		return c.setRate(down, up)
	}
	if name := matchVendorCoS(vendorID, vendorType, value); name != "" {
		return c.setCoSProfile(name)
	}
	return radius.ErrorCauseInvalidAttributeValue
}

// setRate records the requested rate. A zero download rate is not a rate the
// shaper can install, and a second rate would be ignored, so both answer 407.
func (c *coaChange) setRate(download, upload uint64) uint32 {
	if download == 0 {
		return radius.ErrorCauseInvalidAttributeValue
	}
	if download%8 != 0 {
		return radius.ErrorCauseInvalidAttributeValue
	}
	if upload%8 != 0 {
		return radius.ErrorCauseInvalidAttributeValue
	}
	if c.hasRate {
		return radius.ErrorCauseInvalidAttributeValue
	}
	c.hasRate, c.download, c.upload = true, download, upload
	return 0
}

// setCoSProfile records the requested CoS profile; a second one answers 407.
func (c *coaChange) setCoSProfile(name string) uint32 {
	if c.cosProfile != "" {
		return radius.ErrorCauseInvalidAttributeValue
	}
	c.cosProfile = name
	return 0
}

func (cl *coaListener) sendResponse(to *net.UDPAddr, req *radius.Packet, code uint8, errorCause uint32) {
	resp := &radius.Packet{
		Code:       code,
		Identifier: req.Identifier,
	}
	if errorCause != 0 {
		var buf [4]byte
		binary.BigEndian.PutUint32(buf[:], errorCause)
		resp.Attrs = append(resp.Attrs, radius.Attr{Type: radius.AttrErrorCause, Value: buf[:]})
	}

	// RFC 5176 Section 3.1: "If there are any Proxy-State attributes in a
	// Disconnect-Request or CoA-Request received from the Dynamic Authorization
	// Client, the Dynamic Authorization Server MUST include those Proxy-State
	// attributes in its response to the Dynamic Authorization Client," and the NAS
	// "MUST treat any Proxy-State attributes already in the packet as opaque
	// data".
	//
	// RFC 5176 Section 3.3: the State Attribute "MUST be sent unmodified from the
	// NAS to the Dynamic Authorization Client in a subsequent ACK or NAK packet",
	// and "the Dynamic Authorization Server MUST NOT interpret the Attribute
	// locally".
	//
	// Both are copied value for value and in the order they arrived; neither is
	// read.
	for i := range req.Attrs {
		if req.Attrs[i].Type == radius.AttrProxyState || req.Attrs[i].Type == radius.AttrState {
			resp.Attrs = append(resp.Attrs, req.Attrs[i])
		}
	}

	wireBuf := radius.Bufs.Get()
	defer radius.Bufs.Put(wireBuf)

	n, err := resp.EncodeTo(wireBuf, 0)
	if err != nil {
		logger().Warn("coa: encode response failed", "error", err)
		return
	}

	// RFC 5176 Section 2.3: the Response Authenticator "contains a one-way MD5
	// hash calculated over a stream of octets consisting of the Code,
	// Identifier, Length, the Request Authenticator field from the packet being
	// replied to, and the response attributes if any, followed by the shared
	// secret".
	respAuth := radius.ResponseAuthenticator(code, req.Identifier,
		binary.BigEndian.Uint16(wireBuf[2:4]),
		req.Authenticator, wireBuf[radius.HeaderLen:n], cl.secretForSource(to.IP))
	copy(wireBuf[4:4+radius.AuthenticatorLen], respAuth[:])

	wire := make([]byte, n)
	copy(wire, wireBuf[:n])
	if _, err := cl.conn.WriteToUDP(wire, to); err != nil {
		logger().Warn("coa: send response failed", "error", err)
		return
	}
	cl.rememberReplay(to.AddrPort(), req, wire)
}

func (cl *coaListener) sendRawResponse(to *net.UDPAddr, wire []byte) {
	if _, err := cl.conn.WriteToUDP(wire, to); err != nil {
		logger().Warn("coa: send cached response failed", "error", err)
	}
}

// eventTimestampKind reports what the request's Event-Timestamp Attribute says
// about its age. Zero is not a valid state, so a caller that forgets a branch
// does not read a stale packet as a current one.
type eventTimestampKind uint8

const (
	eventTimestampAbsent eventTimestampKind = iota + 1
	eventTimestampStale
	eventTimestampCurrent
)

// eventTimestampState grades the request's Event-Timestamp Attribute.
//
// RFC 5176 Section 6.3: "When the Event-Timestamp Attribute is present, both the
// Dynamic Authorization Server and the Dynamic Authorization Client MUST check
// that the Event-Timestamp Attribute is current within an acceptable time
// window." The window is coaReplayWindow, because Section 6.3 also says "The
// time window used for duplicate detection MUST be the same as the window used
// to detect a stale Event-Timestamp Attribute.".
func eventTimestampState(pkt *radius.Packet, now time.Time) eventTimestampKind {
	attr := pkt.FindAttr(radius.AttrEventTimestamp)
	if len(attr) != 4 {
		return eventTimestampAbsent
	}
	ts := time.Unix(int64(binary.BigEndian.Uint32(attr)), 0)
	if ts.Before(now.Add(-coaReplayWindow)) || ts.After(now.Add(coaReplayWindow)) {
		return eventTimestampStale
	}
	return eventTimestampCurrent
}

func nakCode(code uint8) uint8 {
	if code == radius.CodeDisconnectRequest {
		return radius.CodeDisconnectNAK
	}
	return radius.CodeCoANAK
}

// cachedReplay answers a copy of the response a duplicate of pkt earned, or
// nil when pkt is not a duplicate (RFC 5176 Section 2.3). Safe for concurrent
// use.
func (cl *coaListener) cachedReplay(source netip.AddrPort, pkt *radius.Packet) []byte {
	key := replayKey(source, pkt)
	now := time.Now()
	cl.replayMu.Lock()
	defer cl.replayMu.Unlock()
	cl.pruneReplayLocked(now)
	entry, ok := cl.replay[key]
	if !ok {
		return nil
	}
	// RFC 5176 Section 2.3: "If any attributes have changed, a new
	// Authenticator and Identifier MUST be used." A request on a cached triple
	// with another Authenticator is therefore new, and is processed; its
	// response replaces this entry in rememberReplay.
	if entry.authenticator != pkt.Authenticator {
		return nil
	}
	resp := make([]byte, len(entry.response))
	copy(resp, entry.response)
	return resp
}

// rememberReplay stores the response pkt earned, replacing any entry on the
// same triple (RFC 5176 Section 2.3). Only sendResponse calls it, so a request
// that earns no response leaves the entry it found. Safe for concurrent use.
func (cl *coaListener) rememberReplay(source netip.AddrPort, pkt *radius.Packet, response []byte) {
	key := replayKey(source, pkt)
	now := time.Now()
	resp := make([]byte, len(response))
	copy(resp, response)
	cl.replayMu.Lock()
	defer cl.replayMu.Unlock()
	cl.pruneReplayLocked(now)
	cl.replay[key] = coaReplayEntry{seen: now, authenticator: pkt.Authenticator, response: resp}
}

func (cl *coaListener) pruneReplayLocked(now time.Time) {
	for key, entry := range cl.replay {
		if now.Sub(entry.seen) > coaReplayWindow {
			delete(cl.replay, key)
		}
	}
}

// replayKey answers the duplicate key of a request from source.
//
// RFC 5176 Section 2.3: "A Dynamic Authorization Server implementing this
// specification MUST be capable of detecting a duplicate request if it has the
// same source IP address, source UDP port, and Identifier within a short span
// of time." The address is unmapped, so an IPv4 client read through a
// dual-stack socket keys the same as through an IPv4 one.
func replayKey(source netip.AddrPort, pkt *radius.Packet) coaReplayKey {
	return coaReplayKey{
		source:     netip.AddrPortFrom(source.Addr().Unmap(), source.Port()),
		identifier: pkt.Identifier,
	}
}
