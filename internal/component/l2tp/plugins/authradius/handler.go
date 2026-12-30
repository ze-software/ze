// Design: docs/research/l2tpv2-ze-integration.md -- RADIUS auth handler
// RFC: standards/rfc/short/rfc2865.md -- Access-Request attributes
// RFC: standards/rfc/short/rfc2869.md -- NAS-Port-Id (Section 5.17)
// Related: l2tpauthradius.go -- atomic logger, Name constant
// Related: nasportid.go -- NAS-Port-Id template resolution
// Related: attribute_length.go -- refuseForAttributeLength, which refuses an Access-Accept

package l2tpauthradius

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/report"
	coreshaper "github.com/ze-software/ze/internal/core/shaper"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// mschap2SuccessRefusal is what the subscriber is told when the
	// Access-Accept gives Ze no Authenticator Response to send. The log line
	// names the check that failed.
	mschap2SuccessRefusal = "no usable MS-CHAP2-Success in Access-Accept"
	// longPasswordRefusal is what the subscriber is told when the password is
	// longer than radius.MaxUserPasswordLen.
	longPasswordRefusal = "password is longer than the 128 octets RADIUS can carry"
	// mschap2SuccessFix is what changes on the RADIUS server for every problem
	// mschap2SuccessProblem names.
	mschap2SuccessFix = "on the RADIUS server, enable MS-CHAPv2 (RFC 2759) for the subscriber, so its Access-Accept answers this login with an MS-CHAP2-Success"
	// serviceTypeFix and framedProtocolFix are what changes for an Access-Accept
	// that authorizes a service Ze does not offer.
	serviceTypeFix    = "on the RADIUS server, set Service-Type to Framed-User (2) in the subscriber's profile, or remove it"
	framedProtocolFix = "on the RADIUS server, set Framed-Protocol to PPP (1) in the subscriber's profile, or remove it"
	// serverStateFix lists each RADIUS server with its state and the cause.
	serverStateFix = "ze show aaa servers"
	// noClientFix reports what the configured servers lack.
	noClientFix = "ze doctor"
	// internalDefectFix opens the report of a defect in Ze.
	internalDefectFix = "ze show errors"
	// unexpectedAnswerFix is what changes for an answer that decides nothing.
	unexpectedAnswerFix = "on the RADIUS server, use a login method for the subscriber that ends in one Access-Accept or Access-Reject, with no challenge"
)

// radiusAuth holds the RADIUS client and implements the auth handler.
type radiusAuth struct {
	mu              sync.RWMutex
	acct            *radiusAcct
	client          *radius.Client
	nasID           string
	serverAddr      string
	sourceAddress   net.IP
	nasPortIDFormat string
	exclusions      attributeExclusions
}

// attributePolicy is what the operator configured about the attribute list of
// one Access-Request: the template that ADDS NAS-Port-Id, and the exclusions
// that REMOVE attributes. The two travel together because one request answers
// to both, and a function that took them apart would need a parameter for each.
type attributePolicy struct {
	nasPortIDFormat string
	exclusions      attributeExclusions
}

func newRADIUSAuth() *radiusAuth {
	return &radiusAuth{}
}

func newRADIUSAuthWithAcct(acct *radiusAcct) *radiusAuth {
	return &radiusAuth{acct: acct}
}

func (a *radiusAuth) accountingOwner() *radiusAcct {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.acct
}

func (a *radiusAuth) reserveAccounting(req ppp.EventAuthRequest) (acctAdmission, error) {
	acct := a.accountingOwner()
	if acct == nil {
		return acctAdmission{}, nil
	}
	return acct.reserveAdmission(req)
}

func (a *radiusAuth) handleReservationErrorSync(req ppp.EventAuthRequest, err error) l2tp.AuthResult {
	if errors.Is(err, errAccountingCapacityExhausted) {
		logger().Warn("l2tp-auth-radius: accounting capacity exhausted; rejecting login before accept",
			"code", codeRADIUSAccountingCapacity, "fix", accountingCapacityFix,
			"tunnel", req.TunnelID, "session", req.SessionID, "username", req.Username)
		raiseLoginRefusal(req, codeRADIUSAccountingCapacity, "RADIUS accounting capacity is exhausted", accountingCapacityFix)
		return l2tp.AuthResult{Accept: false, Message: accountingCapacityRefusal}
	}
	if ppp.LoginEnded(err) {
		logger().Info("l2tp-auth-radius: login ended before accounting admission reservation",
			"tunnel", req.TunnelID, "session", req.SessionID, "username", req.Username, "error", err)
		return l2tp.AuthResult{Accept: false, Message: "login ended"}
	}
	if errors.Is(err, errAccountingStopped) {
		logger().Info("l2tp-auth-radius: accounting retired during admission reservation",
			"tunnel", req.TunnelID, "session", req.SessionID, "username", req.Username, "error", err)
		return l2tp.AuthResult{Accept: false, Message: "accounting unavailable"}
	}
	logger().Warn("l2tp-auth-radius: accounting admission reservation failed; rejecting",
		"code", report.CodeInternalDefect, "fix", internalDefectFix,
		"tunnel", req.TunnelID, "session", req.SessionID, "username", req.Username, "error", err)
	raiseLoginRefusal(req, report.CodeInternalDefect, "RADIUS accounting could not reserve subscriber admission", internalDefectFix)
	return l2tp.AuthResult{Accept: false, Message: "internal error"}
}

func (a *radiusAuth) handleReservationErrorAsync(req ppp.EventAuthRequest, respond l2tp.AuthRespondFunc, err error) {
	if errors.Is(err, errAccountingCapacityExhausted) {
		logger().Warn("l2tp-auth-radius: accounting capacity exhausted; rejecting login before accept",
			"code", codeRADIUSAccountingCapacity, "fix", accountingCapacityFix,
			"tunnel", req.TunnelID, "session", req.SessionID, "username", req.Username)
		raiseLoginRefusal(req, codeRADIUSAccountingCapacity, "RADIUS accounting capacity is exhausted", accountingCapacityFix)
		answerRefusal(req, respond, accountingCapacityRefusal)
		return
	}
	if ppp.LoginEnded(err) {
		logger().Info("l2tp-auth-radius: Access-Accept arrived after its login ended; reservation discarded",
			"tunnel", req.TunnelID, "session", req.SessionID, "username", req.Username, "error", err)
		return
	}
	if errors.Is(err, errAccountingStopped) {
		logger().Info("l2tp-auth-radius: accounting retired before Access-Accept could reserve admission",
			"tunnel", req.TunnelID, "session", req.SessionID, "username", req.Username, "error", err)
		answerRefusal(req, respond, "accounting unavailable")
		return
	}
	logger().Warn("l2tp-auth-radius: accounting admission reservation failed; rejecting",
		"code", report.CodeInternalDefect, "fix", internalDefectFix,
		"tunnel", req.TunnelID, "session", req.SessionID, "username", req.Username, "error", err)
	raiseLoginRefusal(req, report.CodeInternalDefect, "RADIUS accounting could not reserve subscriber admission", internalDefectFix)
	answerRefusal(req, respond, "internal error")
}

// swapClient replaces the client and returns the old one (caller closes it).
// The NAS-Port-Id format travels with the client so one reload applies both at
// once: a request can never pick up the new client with the old format.
func (a *radiusAuth) swapClient(c *radius.Client, nasID, serverAddr string, sourceAddr net.IP, nasPortIDFormat string) *radius.Client {
	a.mu.Lock()
	defer a.mu.Unlock()
	old := a.client
	a.client = c
	a.nasID = nasID
	a.serverAddr = serverAddr
	a.sourceAddress = sourceAddr
	a.nasPortIDFormat = nasPortIDFormat
	return old
}

// setExclusions installs the attributes this deployment holds back. It is
// separate from swapClient because the two answer different questions: which
// server a request goes to, and which attributes the request carries. A reload
// applies to every request built after it.
func (a *radiusAuth) setExclusions(exclusions attributeExclusions) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.exclusions = exclusions
}

// handle is the AuthHandler registered with the l2tp package.
// It spawns a goroutine per request for async RADIUS I/O, returning
// Handled=true so the drain goroutine skips its own AuthResponse call.
func (a *radiusAuth) handle(req ppp.EventAuthRequest, respond l2tp.AuthRespondFunc) l2tp.AuthResult {
	if err := subscriber.RequireID(logger(), req.SubscriberID); err != nil {
		return l2tp.AuthResult{Accept: false, Message: err.Error()}
	}

	a.mu.RLock()
	client := a.client
	nasID := a.nasID
	sAddr := a.serverAddr
	srcAddr := a.sourceAddress
	policy := attributePolicy{nasPortIDFormat: a.nasPortIDFormat, exclusions: a.exclusions}
	a.mu.RUnlock()

	// RFC 2865 Section 4.1: "An Access-Request MUST contain either a
	// User-Password or a CHAP-Password or a State." A session the operator
	// configured for no authentication carries none of the three, so there is
	// no conformant Access-Request for this handler to send and no server
	// answer to wait for. The operator already decided the question the
	// Access-Request would have asked.
	//
	// Admitting it HERE is what lets a RADIUS server be configured for
	// accounting alone. activateRadiusConfig (register.go) registers RADIUS at
	// AuthPriorityRemote for every RADIUS deployment, accounting-only included,
	// so a refusal here refuses every session on a wholesale LNS that bills and
	// never authenticates. The guard below still holds for every method that
	// does carry a credential: buildAccessRequestAttrs refuses to build a
	// request without one.
	if req.Method == ppp.AuthMethodNone {
		if _, err := a.reserveAccounting(req); err != nil {
			return a.handleReservationErrorSync(req, err)
		}
		return l2tp.AuthResult{Accept: true, Message: "no-auth accepted (RADIUS carries no credential for it)"}
	}

	if client == nil {
		logger().Warn("l2tp-auth-radius: no RADIUS client configured; rejecting",
			"code", codeDoctorRADIUSUnreachable, "fix", noClientFix,
			"tunnel", req.TunnelID, "session", req.SessionID)
		return l2tp.AuthResult{Accept: false, Message: "no RADIUS client"}
	}

	// RFC 2865 Section 5.2: "The String field is between 16 and 128 octets long, inclusive."
	//
	// No Access-Request can carry a longer password, so no server is asked and
	// none is marked down. CHAP-MD5 and MS-CHAPv2 send a digest, which has no
	// such limit.
	if req.Method == ppp.AuthMethodPAP {
		if len(req.Response) > radius.MaxUserPasswordLen {
			logRejected(req, longPasswordRefusal)
			return l2tp.AuthResult{Accept: false, Message: longPasswordRefusal}
		}
	}

	incAuthSent(sAddr, sAddr)
	go a.doRADIUS(req, client, nasID, srcAddr, policy, respond)
	return l2tp.AuthResult{Handled: true}
}

// doRADIUS asks the RADIUS servers about one subscriber login and answers it
// through respond. It runs on its own goroutine for that login, so its panic
// boundary is the login request task: a Ze defect met here rejects this login
// as an internal error, and the guard counts and crash-records it.
func (a *radiusAuth) doRADIUS(req ppp.EventAuthRequest, client *radius.Client, nasID string, sourceAddr net.IP, policy attributePolicy, respond l2tp.AuthRespondFunc) {
	describe := func() taskguard.Context { return sessionUnit(req.TunnelID, req.SessionID) }
	defer authRequestTask.Contain(describe, func(*taskguard.Panic) {
		answerRefusal(req, respond, "internal error")
	})

	auth, err := radius.RandomAuthenticator()
	if err != nil {
		logger().Error("l2tp-auth-radius: random authenticator failed",
			"code", report.CodeInternalDefect, "fix", internalDefectFix, "error", err)
		raiseLoginRefusal(req, report.CodeInternalDefect, "Ze could not draw a random Request Authenticator", internalDefectFix)
		answerRefusal(req, respond, "internal error")
		return
	}

	attrs, ok := buildAccessRequestAttrs(req, nasID, sourceAddr, policy)
	if !ok {
		// RFC 2865 Section 4.1: "An Access-Request MUST contain either a
		// User-Password or a CHAP-Password or a State." The request holds no
		// credential this LNS can carry, so there is no conformant Access-Request
		// to send and no server to ask. Deny the session. PPP checks the length of
		// each response before it asks, so only a defect in Ze reaches this.
		logger().Warn("l2tp-auth-radius: no credential attribute for this method; rejecting",
			"code", report.CodeInternalDefect, "fix", internalDefectFix,
			"tunnel", req.TunnelID, "session", req.SessionID, "method", req.Method)
		raiseLoginRefusal(req, report.CodeInternalDefect, "PPP passed a login with no credential that RADIUS can carry", internalDefectFix)
		answerRefusal(req, respond, "no usable credential")
		return
	}

	pkt := &radius.Packet{
		Code:          radius.CodeAccessRequest,
		Authenticator: auth,
		Attrs:         attrs,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	resp, err := client.SendToServers(ctx, pkt)

	a.mu.RLock()
	srvAddr := a.serverAddr
	a.mu.RUnlock()

	// handle refuses such a password before it starts a request. A caller that
	// did not would reach this: no server was asked, so none failed.
	if errors.Is(err, radius.ErrUserPasswordTooLong) {
		logRejected(req, longPasswordRefusal)
		answerRefusal(req, respond, longPasswordRefusal)
		return
	}
	if err != nil {
		setRadiusUp(srvAddr, srvAddr, false)
		// The server monitor raises the state of each server, so one more report
		// for each login would add nothing.
		logger().Warn("l2tp-auth-radius: RADIUS request failed",
			"code", codeDoctorRADIUSUnreachable, "fix", serverStateFix,
			"tunnel", req.TunnelID, "session", req.SessionID, "error", err)
		answerRefusal(req, respond, "RADIUS unreachable")
		return
	}
	setRadiusUp(srvAddr, srvAddr, true)

	switch resp.Code {
	case radius.CodeAccessAccept:
		// RFC 2865 Section 5: "If an Attribute is received in an Access-Accept,
		// Access-Reject or Access-Challenge packet with an invalid length, the
		// packet MUST either be treated as an Access-Reject or else silently
		// discarded."
		if refusal, refused := refuseForAttributeLength(resp); refused {
			reportAttributeRefusal(req, refusal.problem, refusal.fix)
			answerRefusal(req, respond, attributeLengthReply)
			return
		}

		// RFC 2865 Section 5.6: "A NAS is not required to implement all of these
		// service types, and MUST treat unknown or unsupported Service-Types as
		// though an Access-Reject had been received instead."
		// RFC 2865 Section 1.1: "A NAS MUST treat a RADIUS access-accept
		// authorizing an unavailable service as an access-reject instead."
		//
		// The LNS provides framed PPP access and asks for Framed-User, so an
		// Accept naming any other service authorizes something this NAS cannot
		// bring up. Denying is what the RFC requires, and it also stops a session
		// coming up under an authorization ze cannot honor.
		if !radius.AcceptedServiceType(resp, radius.ServiceTypeFramed) {
			logger().Warn("l2tp-auth-radius: Access-Accept names an unsupported Service-Type; rejecting",
				"code", codeDoctorRADIUSAttributeInvalid, "fix", serviceTypeFix,
				"tunnel", req.TunnelID, "session", req.SessionID, "username", req.Username)
			raiseLoginRefusal(req, codeDoctorRADIUSAttributeInvalid, "the Access-Accept names an unsupported Service-Type", serviceTypeFix)
			answerRefusal(req, respond, "unsupported Service-Type")
			return
		}
		// RFC 2865 Section 1.1: "A NAS MUST treat a RADIUS access-accept
		// authorizing an unavailable service as an access-reject instead."
		//
		// L2TP carries PPP frames only, so an Accept for Framed-User over SLIP,
		// ARAP or any other framing authorizes a service this LNS cannot offer.
		if !radius.AcceptedFramedProtocol(resp, radius.FramedProtocolPPP) {
			logger().Warn("l2tp-auth-radius: Access-Accept names an unsupported Framed-Protocol; rejecting",
				"code", codeDoctorRADIUSAttributeInvalid, "fix", framedProtocolFix,
				"tunnel", req.TunnelID, "session", req.SessionID, "username", req.Username)
			raiseLoginRefusal(req, codeDoctorRADIUSAttributeInvalid, "the Access-Accept names an unsupported Framed-Protocol", framedProtocolFix)
			answerRefusal(req, respond, "unsupported Framed-Protocol")
			return
		}

		// RFC 2865 Section 1.1: "A NAS MUST treat a RADIUS access-accept
		// authorizing an unavailable service as an access-reject instead."
		//
		// Ze does not encrypt PPP, so an Accept whose policy requires encryption
		// (RFC 2548 Section 2.4.4) authorizes a session Ze cannot offer. Serving it
		// would carry in clear text what the operator said must be encrypted.
		if refusal, refused := refuseForEncryption(resp); refused {
			reportEncryptionRefusal(req, refusal)
			answerRefusal(req, respond, refusal.reply)
			return
		}

		// RFC 2865: extract subscriber profile attributes from Access-Accept.
		meta := extractAuthMetadata(resp, req.Username)
		if meta != nil && meta.RateRefusal != "" {
			reportAttributeRefusal(req, meta.RateRefusal, attributeRemoval)
			answerRefusal(req, respond, meta.RateRefusal)
			return
		}
		if meta != nil && meta.ShaperPolicy != "" {
			if _, ok := coreshaper.Lookup(meta.ShaperPolicy); !ok {
				problem := "Access-Accept references unknown shaper policy " + meta.ShaperPolicy
				reportAttributeRefusal(req, problem, "set policy shaper "+meta.ShaperPolicy+" download-rate <rate>")
				answerRefusal(req, respond, problem)
				return
			}
		}
		var authBlob []byte
		if req.Method == ppp.AuthMethodMSCHAPv2 {
			// RFC 2548 Section 2.3.3.
			authBlob = extractMSCHAP2Success(resp, req.Identifier)
			if authBlob == nil {
				logger().Warn("l2tp-auth-radius: Access-Accept has no usable MS-CHAP2-Success; rejecting",
					"code", codeDoctorRADIUSAttributeInvalid, "fix", mschap2SuccessFix,
					"tunnel", req.TunnelID, "session", req.SessionID, "username", req.Username,
					"problem", mschap2SuccessProblem(resp, req.Identifier))
				answerRefusal(req, respond, mschap2SuccessRefusal)
				return
			}
		}
		// Reserve accounting capacity and claim the original admission binding
		// BEFORE storing subscriber metadata or answering Accept.
		admission, reserveErr := a.reserveAccounting(req)
		if reserveErr != nil {
			a.handleReservationErrorAsync(req, respond, reserveErr)
			return
		}
		accepted := false
		defer func() {
			if !accepted {
				admission.cancel()
			}
		}()
		// Every check that refuses the login comes first, so a refused login
		// stores no profile and logs none as stored.
		if meta != nil {
			// The session can end while the server decides. Its teardown clears the
			// profile once, and a later PPPoE session can hold the same ID, so a
			// profile stored after that would go to another subscriber.
			// refuse-by-default: guards EventAuthRequest -- the subscriber left while the server decided, which is no fault, so the line is Info and the late response is discarded.
			if err := req.StoreProfile(func() { l2tp.StoreSessionMetadata(req.SubscriberID, meta) }); err != nil {
				logger().Info("l2tp-auth-radius: Access-Accept arrived after its login ended; profile discarded",
					"tunnel", req.TunnelID, "session", req.SessionID, "username", req.Username, "error", err)
				return
			}
			logger().Info("l2tp-auth-radius: stored session metadata",
				"tunnel", req.TunnelID, "session", req.SessionID,
				"framed-ip", meta.FramedIP, "framed-pool", meta.FramedPool, "framed-mtu", meta.FramedMTU)
		}
		if meta != nil && len(meta.FramedRoutes) != 0 {
			// refuse-by-default: guards EventAuthRequest -- the original auth wait retired or already has a decision, so staging framed routes is a no-op and the late response is discarded.
			if err := req.StageFramedRoutes(meta.FramedRoutes); err != nil {
				logger().Debug("l2tp-auth-radius: original framed-route profile was not staged", "error", err)
				return
			}
		}
		// RFC 2865 Section 5.12: the session lowers its interface MTU to it.
		if meta != nil && meta.FramedMTU != 0 {
			if stageFramedMTU(req, meta.FramedMTU) != nil {
				return
			}
		}
		logger().Info("l2tp-auth-radius: accepted",
			"tunnel", req.TunnelID, "session", req.SessionID, "username", req.Username)
		if respErr := respond(true, "", authBlob); respErr != nil {
			l2tp.LogUndeliveredAnswer(logger(), req, respErr)
			return
		}
		accepted = true

	case radius.CodeAccessReject:
		msg := rejectMessage(resp, req)
		logRejected(req, msg)
		answerRefusal(req, respond, msg)

	default:
		logger().Warn("l2tp-auth-radius: the RADIUS server answered with neither Access-Accept nor Access-Reject; rejecting",
			"code", codeDoctorRADIUSUnexpectedAnswer, "tunnel", req.TunnelID, "session", req.SessionID,
			"username", req.Username, "packet-code", resp.Code, "fix", unexpectedAnswerFix)
		raiseLoginRefusal(req, codeDoctorRADIUSUnexpectedAnswer, "the RADIUS server answered with neither Access-Accept nor Access-Reject", unexpectedAnswerFix)
		answerRefusal(req, respond, "unexpected RADIUS response")
	}
}

// answerRefusal answers a login with a refusal, and logs why when PPP does not
// take it.
func answerRefusal(req ppp.EventAuthRequest, respond l2tp.AuthRespondFunc, message string) {
	if err := respond(false, message, nil); err != nil {
		l2tp.LogUndeliveredAnswer(logger(), req, err)
	}
}

// raiseLoginRefusal raises the refusal of a login on the report bus under the
// subscriber, at most once per framedRouteEventWindow: a refused subscriber
// dials again at once. problem and fix MUST hold no octet of the server's
// answer. The caller writes the log line. Safe for concurrent use.
func raiseLoginRefusal(req ppp.EventAuthRequest, code, problem, fix string) {
	subject := req.Username
	if subject == "" {
		subject = framedRouteNoUserName
	}
	report.RaiseErrorFixOnce(Name, code, subject,
		report.FitMessage("login refused: "+problem), fix, framedRouteEventWindow)
}

// logRejected logs a login the subscriber can correct, such as a wrong password.
func logRejected(req ppp.EventAuthRequest, reason string) {
	logger().Info("l2tp-auth-radius: rejected",
		"tunnel", req.TunnelID, "session", req.SessionID, "username", req.Username, "reason", reason)
}

// reportAttributeRefusal logs the refusal of a login over the length of an
// attribute and raises it on the report bus. problem and fix MUST hold no octet
// of the server's answer. Safe for concurrent use.
func reportAttributeRefusal(req ppp.EventAuthRequest, problem, fix string) {
	logger().Warn("l2tp-auth-radius: login refused: "+problem,
		"code", codeDoctorRADIUSAttributeInvalid,
		"tunnel", req.TunnelID, "session", req.SessionID,
		"subscriber", req.Username, "fix", fix)
	raiseLoginRefusal(req, codeDoctorRADIUSAttributeInvalid, problem, fix)
}

// stageFramedMTU stages a resolved RADIUS Framed-MTU on req. Expired or
// already-decided waits are logged at Debug only; any other staging failure
// warns with ppp.CodeDoctorRADIUSFramedMTU and raises on the daemon-local
// report bus (valid because authradius runs in internal mode only).
func stageFramedMTU(req ppp.EventAuthRequest, mtu uint16) error {
	err := req.StageFramedMTU(mtu)
	if err == nil {
		return nil
	}
	if errors.Is(err, ppp.ErrRequestExpired) {
		// refuse-by-default: guards EventAuthRequest -- the original auth wait retired, so staging Framed-MTU is a no-op and the late response is discarded.
		logger().Debug("l2tp-auth-radius: original Framed-MTU was not staged", "error", err)
		return err
	}
	if errors.Is(err, ppp.ErrAuthResponsePending) {
		// refuse-by-default: guards EventAuthRequest -- the original auth wait already has a decision, so staging Framed-MTU is a no-op and the late response is discarded.
		logger().Debug("l2tp-auth-radius: original Framed-MTU was not staged", "error", err)
		return err
	}
	var problem textbuf.Buffer
	problem.Str("Framed-MTU ").Uint(uint64(mtu)).Str(" could not be staged on the PPP session: ").Str(err.Error())
	text := problem.String()
	logger().Warn("l2tp-auth-radius: "+text+"; the session will not apply the RADIUS Framed-MTU. Correct the subscriber's RADIUS profile",
		"code", ppp.CodeDoctorRADIUSFramedMTU,
		"tunnel", req.TunnelID, "session", req.SessionID,
		"subscriber", req.Username, "framed-mtu", mtu,
		"fix", framedMTUFix, "error", err)
	subject := req.Username
	if subject == "" {
		subject = framedRouteNoUserName
	}
	report.RaiseErrorFixOnce(Name, ppp.CodeDoctorRADIUSFramedMTU, subject,
		report.FitMessage(text), framedMTUFix, framedRouteEventWindow)
	return err
}

// buildAccessRequestAttrs is the full attribute list of one Access-Request:
// the RFC 2865 set every request carries, plus the operator's NAS-Port-Id, less
// whatever the operator held back.
//
// The parts are built separately because they answer to different sources.
// buildAuthAttrs carries what the RFC and the credential method require, and
// the policy carries what the operator configured. An empty policy adds nothing
// and removes nothing, so an unconfigured deployment sends exactly the
// attributes it sent before this feature existed.
func buildAccessRequestAttrs(req ppp.EventAuthRequest, nasID string, sourceAddr net.IP, policy attributePolicy) ([]radius.Attr, bool) {
	attrs, ok := buildAuthAttrs(req, nasID, sourceAddr)
	if !ok {
		return nil, false
	}

	// RFC 2869 Section 5.17: NAS-Port-Id names the access port in text, for a
	// NAS that cannot conveniently number its ports. An LNS port is the tunnel
	// and session pair, so the operator's template composes it.
	if attr, ok := nasPortIDAttr(policy.nasPortIDFormat, nasPortIDFacts{
		nasID:     nasID,
		tunnelID:  req.TunnelID,
		sessionID: req.SessionID,
	}); ok {
		attrs = append(attrs, attr)
	}

	// The exclusions are applied HERE, to the finished list, and never as a
	// condition on one of the appends above. RFC 2865 Section 4.1: "It MUST
	// contain either a NAS-IP-Address attribute or a NAS-Identifier attribute
	// (or both)", and "An Access-Request MUST contain either a User-Password or
	// a CHAP-Password or a State". The schema names neither the NAS identity nor a
	// credential attribute, so what survives is still a conformant
	// Access-Request. NAS-Port-Id is the one attribute an operator can remove
	// from this list, and the same section makes User-Name a SHOULD.
	return policy.exclusions.filter(attrs, packetAccessRequest), true
}

// buildAuthAttrs builds the RFC 2865 attribute set for one Access-Request, and
// reports false when the peer's credential cannot produce one of the three
// credential attributes RFC 2865 Section 4.1 admits. A false result means no
// Access-Request is sent at all.
//
// RFC 2865 Section 5.2: User-Password stored as cleartext here;
// the client XOR-encodes it per-server in Exchange().
func buildAuthAttrs(req ppp.EventAuthRequest, nasID string, sourceAddr net.IP) ([]radius.Attr, bool) {
	attrs := []radius.Attr{
		{Type: radius.AttrServiceType, Value: radius.AttrUint32(radius.ServiceTypeFramed)},
		{Type: radius.AttrFramedProtocol, Value: radius.AttrUint32(radius.FramedProtocolPPP)},
		{Type: radius.AttrNASPortType, Value: radius.AttrUint32(radius.NASPortTypeVirtual)},
		{Type: radius.AttrNASPort, Value: radius.AttrUint32(uint32(req.SessionID))},
	}

	// RFC 2865 Section 5: "Text of length zero (0) MUST NOT be sent; omit the
	// entire attribute instead." A PAP peer may send Peer-ID-Length 0 and a
	// CHAP peer an empty Name, so User-Name is text whose length the peer picks.
	attrs = radius.AppendTextAttr(attrs, radius.AttrUserName, req.Username)

	// RFC 2865 Section 4.1: "Either NAS-IP-Address or NAS-Identifier MUST be
	// present in an Access-Request."
	attrs = appendNASIdentity(attrs, nasID, sourceAddr)

	// RFC 2865 Section 4.1: "An Access-Request MUST contain either a
	// User-Password or a CHAP-Password or a State." Ze holds no State for a
	// subscriber, so each method below either produces one of the other two or
	// reports that no Access-Request can be built.
	switch req.Method {
	case ppp.AuthMethodPAP:
		attrs = append(attrs, radius.Attr{Type: radius.AttrUserPassword, Value: req.Response})

	case ppp.AuthMethodCHAPMD5:
		attrs = append(attrs,
			radius.Attr{
				Type:  radius.AttrCHAPPassword,
				Value: radius.EncodeCHAPPassword(req.Identifier, req.Response),
			},
			radius.Attr{
				Type:  radius.AttrCHAPChallenge,
				Value: req.Challenge,
			},
		)

	case ppp.AuthMethodMSCHAPv2:
		// The MS-CHAPv2 response carries the credential in a vendor-specific
		// attribute, which stands in for CHAP-Password. A response shorter than
		// the 16-octet peer challenge plus the 24-octet NT response yields
		// neither, and so yields no credential at all.
		if len(req.Response) < 40 {
			return nil, false
		}
		vsaResp, err := radius.EncodeMSCHAP2Response(req.Identifier, req.Response[:16], req.Response[16:40])
		if err != nil {
			return nil, false
		}
		vsaChal, err := radius.EncodeMSCHAPChallenge(req.Challenge)
		if err != nil {
			return nil, false
		}
		attrs = append(attrs,
			radius.Attr{Type: radius.AttrVendorSpecific, Value: vsaResp},
			radius.Attr{Type: radius.AttrVendorSpecific, Value: vsaChal},
		)

	case ppp.AuthMethodNone:
		// The peer authenticated with nothing, so there is no credential to put
		// in an Access-Request and no request to send.
		return nil, false
	default:
		panic("BUG: unknown PPP authentication request method")
	}

	return attrs, true
}

// extractMSCHAP2Success returns the raw Authenticator Response of the first
// MS-CHAP2-Success in resp that answers the MS-CHAPv2 Response numbered
// identifier, and nil when no attribute does. One whose Ident names another
// exchange is skipped: its authenticator string was computed over another
// Response, so the peer would refuse it.
//
// RFC 2548 Section 2.3.3: "Identical to the PPP MS-CHAP v2 Identifier."
func extractMSCHAP2Success(resp *radius.Packet, identifier uint8) []byte {
	for vsa, err := range resp.VSAs() {
		if err != nil {
			continue
		}
		if vsa.VendorID != radius.VendorMicrosoft {
			continue
		}
		if vsa.VendorType != radius.MSCHAP2Success {
			continue
		}
		if len(vsa.Value) == 0 {
			continue
		}
		if vsa.Value[0] != identifier {
			continue
		}
		return decodeMSCHAP2Success(vsa.Value)
	}
	return nil
}

// mschap2SuccessProblem says which check left extractMSCHAP2Success without an
// Authenticator Response. The answer names a cause to correct on the RADIUS
// server and holds no octet of the attribute.
func mschap2SuccessProblem(resp *radius.Packet, identifier uint8) string {
	problem := "the Access-Accept carries no MS-CHAP2-Success"
	for vsa, err := range resp.VSAs() {
		if err != nil {
			continue
		}
		if vsa.VendorID != radius.VendorMicrosoft {
			continue
		}
		if vsa.VendorType != radius.MSCHAP2Success {
			continue
		}
		if len(vsa.Value) == 0 {
			problem = "MS-CHAP2-Success has no Ident octet"
			continue
		}
		// RFC 2548 Section 2.3.3: "Identical to the PPP MS-CHAP v2 Identifier."
		if vsa.Value[0] != identifier {
			problem = "the Ident of MS-CHAP2-Success names another MS-CHAPv2 exchange"
			continue
		}
		if len(vsa.Value) != mschap2SuccessLen {
			return "MS-CHAP2-Success is not 43 octets (Ident and a 42-octet authenticator string)"
		}
		return "the authenticator string of MS-CHAP2-Success is not S= and 40 hexadecimal digits"
	}
	return problem
}

// rejectMessage answers the text an Access-Reject refuses the subscriber with.
//
// For MS-CHAPv2 it is the RFC 2759 Section 6 message, built from the server's
// MS-CHAP-Error when the reject carries a readable one: the server's error code,
// challenge and text, with Ze's own R= and V= (ppp.MSCHAPv2Failure.Message). A
// server error with no M= text takes the plain text below, and so does a reject
// with no readable MS-CHAP-Error, which the auth drain then formats
// (ppp.AuthReplyMessage). For every other method it is the plain text:
// Reply-Message, or Ze's own words when the server sent none.
func rejectMessage(resp *radius.Packet, req ppp.EventAuthRequest) string {
	text := "RADIUS rejected"
	if reply := resp.FindAttr(radius.AttrReplyMessage); reply != nil {
		text = string(reply)
	}
	if req.Method != ppp.AuthMethodMSCHAPv2 {
		return text
	}
	failure, ok := extractMSCHAPError(resp)
	if !ok {
		return text
	}
	if failure.Text == "" {
		failure.Text = text
	}
	// RFC 2759 Section 6.
	return failure.Message(req.Challenge)
}

// extractMSCHAPError reads the first readable MS-CHAP-Error of an
// Access-Reject. Its value is an Ident octet and a String.
//
// RFC 2548 Section 2.1.5: "This field contains specially formatted ASCII text,
// which is interpreted by the authenticating peer."
//
// The Ident octet is not compared: the String authorizes nothing, and Ze writes
// its own Identifier on the Failure packet.
func extractMSCHAPError(resp *radius.Packet) (ppp.MSCHAPv2Failure, bool) {
	for vsa, err := range resp.VSAs() {
		if err != nil {
			continue
		}
		if vsa.VendorID != radius.VendorMicrosoft {
			continue
		}
		if vsa.VendorType != radius.MSCHAPError {
			continue
		}
		if len(vsa.Value) < 2 {
			continue
		}
		if failure, ok := ppp.ParseMSCHAPv2Failure(string(vsa.Value[1:])); ok {
			return failure, true
		}
	}
	return ppp.MSCHAPv2Failure{}, false
}

// mschapv2AuthenticatorResponseLen is the raw Authenticator Response the PPP
// authenticator declares it needs. runMSCHAPv2AuthPhase
// (internal/component/l2tp/ppp/mschapv2.go) fails the session on any other
// length and hex-encodes these octets itself into the Success packet.
const mschapv2AuthenticatorResponseLen = 20

// mschap2SuccessLen is the length of a well-formed MS-CHAP2-Success value: the
// Ident octet, "S=" and two hexadecimal digits for each octet.
const mschap2SuccessLen = 1 + 2 + 2*mschapv2AuthenticatorResponseLen

// mschap2SuccessPrefix opens the authenticator string RFC 2548 carries.
var mschap2SuccessPrefix = []byte("S=")

// decodeMSCHAP2Success turns one MS-CHAP2-Success attribute value into the raw
// Authenticator Response its consumer requires, and returns nil for a value
// this format does not describe.
//
// RFC 2548 Section 2.3.3 gives the attribute value two fields: an "Ident"
// octet "Identical to the PPP MS-CHAP v2 Identifier", then "String: The
// 42-octet authenticator string". RFC 2759 Section 5 says of that string: "The
// <auth_string> quantity is a 20 octet number encoded in ASCII as 40
// hexadecimal digits."
//
// So the attribute carries 43 octets where the consumer requires 20, and
// handing it over verbatim failed the consumer's length guard on every
// RADIUS-backed MS-CHAPv2 session. The Ident octet is dropped and the hex is
// decoded here, in the one function that knows the attribute's format.
//
// A value that does not match the format is refused rather than passed on
// half-read. The caller then rejects the session, which is the honest answer:
// a Success packet built from octets ze could not read carries an S= field the
// peer verifies and discards (RFC 2759 Section 5: "If the authenticator
// response is either missing or incorrect, the peer MUST" terminate).
func decodeMSCHAP2Success(data []byte) []byte {
	// The Ident octet is not part of the authenticator string, and
	// extractMSCHAP2Success has compared it.
	if len(data) < 1 {
		return nil
	}
	authString := data[1:]
	if !bytes.HasPrefix(authString, mschap2SuccessPrefix) {
		return nil
	}
	digits := authString[len(mschap2SuccessPrefix):]
	// RFC 2548 Section 2.3.3: "The 42-octet authenticator string (see above)."
	// Text after the 40 digits is not part of that string, so it is refused.
	if len(digits) != 2*mschapv2AuthenticatorResponseLen {
		return nil
	}
	raw := make([]byte, mschapv2AuthenticatorResponseLen)
	// refuse-by-default: guards doRADIUS -- returning nil on invalid hex causes the caller to reject the session per RFC 2759 Section 5.
	if _, err := hex.Decode(raw, digits); err != nil {
		return nil
	}
	return raw
}
