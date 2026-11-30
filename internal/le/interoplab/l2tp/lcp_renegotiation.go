// Design: docs/labs/l2tp-interop.md -- LCP renegotiation of an established session against pppd.
// Related: avprelay/pppinject.go -- the one LCP Configure-Request the relay injects.
// Related: ppp_ipcp_reopen.go -- the Ze address reinstall poll this reuses.
// Related: ncp_lifetime.go -- the relay capture reader and same-link check this reuses.
// Peer source: https://github.com/ppp-project/ppp/blob/v2.5.5/pppd/fsm.c
// fsm_rconfreq (Opened: down, a fresh Configure-Request, Req-Sent) and
// fsm_rconfack (an Identifier other than reqid is tossed); pppd/auth.c
// upper_layers_down, link_established and network_phase; pppd/chap.c
// chap_lowerdown, chap_lowerup, chap_auth_with_peer and chap_respond.
package l2tp

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	// lcpRenegotiateMarker is the relay marker for the one injected LCP
	// Configure-Request (avprelay/pppinject.go, renegotiateMarker).
	lcpRenegotiateMarker = "/run/lcp-renegotiate"

	// lcpRenegotiateIdentifier is the injected request's Identifier
	// (avprelay/pppinject.go, renegotiateIdentifier).
	lcpRenegotiateIdentifier = 0x62

	// PPP protocol numbers of the two authentication protocols (RFC 1334
	// Section 2.2, RFC 1994 Section 3).
	protocolPAP  = 0xc023
	protocolCHAP = 0xc223

	// lcpOptionAuthenticationProtocol is the LCP Configuration Option Type
	// 3 (RFC 1661 Section 6.2), and chapAlgorithmMD5 the CHAP Algorithm
	// octet that follows 0xc223 in it (RFC 1994 Section 3).
	lcpOptionAuthenticationProtocol = 3
	chapAlgorithmMD5                = 5

	// codeConfigureReject is the last of the three answers to a
	// Configure-Request (RFC 1661 Section 5.4).
	codeConfigureReject = 4

	// CHAP Codes (RFC 1994 Section 4).
	codeCHAPChallenge = 1
	codeCHAPResponse  = 2
	codeCHAPSuccess   = 3

	// radiusAccessRequest and radiusAccountingRequest are the packet names
	// the RADIUS peer logs (radiusmock/main.go, describe).
	radiusAccessRequest     = "Access-Request"
	radiusAccountingRequest = "Accounting-Request"
	radiusLinePrefix        = "RADIUS-RX "
	radiusUserName          = "User-Name"
	radiusSessionID         = "Acct-Session-Id"
	radiusStatusType        = "Acct-Status-Type"
	radiusTerminateCause    = "Acct-Terminate-Cause"

	// renegotiationWait bounds each wait for the renegotiated session's next
	// state; the waits poll that state and never sleep for it.
	renegotiationWait = 30 * time.Second
)

// renegotiationCase is what one of the two renegotiation scenarios expects.
// A session under periodic re-authentication keeps its Authentication-Protocol
// in Ze's renegotiated Configure-Request, so its renegotiated link runs one
// more CHAP round and the RADIUS peer sees one more Access-Request (AC-25);
// any other established session runs none (AC-17).
type renegotiationCase struct {
	name   string
	reauth bool
}

// accessRequests is how many Access-Requests the RADIUS peer must have seen
// for the one session by the time it ends.
func (c renegotiationCase) accessRequests() int {
	if c.reauth {
		return 2
	}
	return 1
}

// checkLCPRenegotiation drives l2tp-renegotiation-xl2tpd: reauth-interval 0.
func checkLCPRenegotiation(ctx context.Context, lab labOperations, timeout time.Duration) error {
	return runLCPRenegotiation(ctx, lab, timeout, renegotiationCase{name: scenarioLCPRenegotiation})
}

// checkLCPRenegotiationReauth drives l2tp-renegotiation-reauth-xl2tpd, whose
// ze.conf sets reauth-interval 86400 on CHAP-MD5: no periodic round falls
// inside the run, so the one extra Access-Request is the renegotiation's.
func checkLCPRenegotiationReauth(ctx context.Context, lab labOperations, timeout time.Duration) error {
	return runLCPRenegotiation(ctx, lab, timeout, renegotiationCase{name: scenarioLCPRenegotiationReauth, reauth: true})
}

// runLCPRenegotiation first proves a real pppd session authenticated over
// RADIUS, opened IPCP and carries traffic. The relay then injects one LCP
// Configure-Request on the live session and forwards every frame. Ze, in
// Opened, renegotiates LCP; its Configure-Request makes pppd renegotiate too
// (fsm_rconfreq, case OPENED), which takes pppd's IPCP and CHAP down
// (upper_layers_down) and, once LCP reopens, authenticates only when Ze's
// request named an Authentication-Protocol (link_established, network_phase).
// The wire capture, Ze's PPP interface and the RADIUS peer's log are the
// oracle; the session's end, by the operator's clear, is what makes the
// RADIUS counts final.
func runLCPRenegotiation(ctx context.Context, lab labOperations, timeout time.Duration, c renegotiationCase) error {
	fail := func(assertion int, cause error) error {
		return fmt.Errorf("scenario %s assertion %d: %w", c.name, assertion, cause)
	}

	// Assertion 1. The session authenticated over RADIUS, IPCP is Opened,
	// traffic crosses it, and accounting started.
	if err := waitPeerLog(ctx, lab, peerZe, logSessionIPLine, 60*time.Second); err != nil {
		return fail(1, err)
	}
	zeLink, lacLink, err := sessionLinks(ctx, lab)
	if err != nil {
		return fail(1, err)
	}
	if err := pingThroughSession(ctx, lab); err != nil {
		return fail(1, err)
	}
	access, err := waitRadiusLine(ctx, lab, radiusAccessRequest, "", timeout)
	if err != nil {
		return fail(1, err)
	}
	user, err := radiusField(access, radiusUserName)
	if err != nil {
		return fail(1, err)
	}
	start, err := waitRadiusLine(ctx, lab, radiusAccountingRequest, "Acct-Status-Type=Start", timeout)
	if err != nil {
		return fail(1, err)
	}
	sessionID, err := radiusField(start, radiusSessionID)
	if err != nil {
		return fail(1, err)
	}

	// Assertion 2. After the one injected Configure-Request, IPCP opens again
	// on both ends: each side's IPCP Configure-Ack follows the injection.
	if _, err := lab.Exec(ctx, peerAVPRelay, []string{commandTouch, lcpRenegotiateMarker}, nil); err != nil {
		return fail(2, err)
	}
	// This echo request is the LAC datagram the relay injects behind.
	if err := lab.ExecDetached(ctx, peerLAC, []string{commandPing, "-c", "1", "-W", "1", localPPPAddress}, nil); err != nil {
		return fail(2, err)
	}
	if err := waitCapture(ctx, lab, "an IPCP Configure-Ack from each side after the injected LCP Configure-Request",
		renegotiationWait, ipcpReopenedAfterRenegotiation); err != nil {
		return fail(2, err)
	}
	_, frames, err := readSessionCapture(ctx, lab)
	if err != nil {
		return fail(2, err)
	}
	if err := lcpRenegotiated(frames); err != nil {
		return fail(2, err)
	}

	// Assertion 3. Ze's renegotiated Configure-Request names an
	// Authentication-Protocol only under periodic re-authentication, and the
	// renegotiated link authenticates exactly then.
	if err := renegotiatedAuthentication(frames, c.reauth); err != nil {
		return fail(3, err)
	}

	// Assertion 4. Ze holds the address pair it held before, on the same
	// PPP interfaces, and traffic crosses the session again.
	if err := waitIPv4Reinstalled(ctx, lab, zeLink); err != nil {
		return fail(4, err)
	}
	if err := requireSameLinks(ctx, lab, zeLink, lacLink); err != nil {
		return fail(4, err)
	}
	if err := pingThroughSession(ctx, lab); err != nil {
		return fail(4, err)
	}

	// Assertion 5. The operator's clear ends the session. Its Admin Reset
	// Accounting-Stop is the last record the session's accounting sends, so
	// once it is logged every record the renegotiation could have caused is
	// logged before it.
	if err := clearSessions(ctx, lab); err != nil {
		return fail(5, err)
	}
	lines, err := waitAdminResetStop(ctx, lab, timeout)
	if err != nil {
		return fail(5, err)
	}
	if err := renegotiationAccounting(lines, user, sessionID, c.accessRequests()); err != nil {
		return fail(5, err)
	}
	return nil
}

// injectedRenegotiation answers the index of the relay's one injected LCP
// Configure-Request in frames, or -1 when the capture holds none.
func injectedRenegotiation(frames []pppFrame) int {
	for index, frame := range frames {
		if frame.direction != relayInjected {
			continue
		}
		if frame.protocol != protocolLCP {
			continue
		}
		if len(frame.packet) < 2 {
			continue
		}
		if frame.packet[0] != codeConfigureRequest {
			continue
		}
		if frame.packet[1] == lcpRenegotiateIdentifier {
			return index
		}
	}
	return -1
}

// ipcpReopenedAfterRenegotiation answers nil once the frames hold, after the
// injected LCP Configure-Request, an IPCP Configure-Ack from each side: Ze
// acknowledging pppd's request and pppd acknowledging Ze's, which opens IPCP
// on both ends (RFC 1661 Section 4.1). The startup negotiation's Acks come
// before the injection and are not counted.
func ipcpReopenedAfterRenegotiation(frames []pppFrame) error {
	injected := injectedRenegotiation(frames)
	if injected < 0 {
		return errors.New("the relay injected no LCP Configure-Request")
	}
	zeAcked, lacAcked := false, false
	for _, frame := range frames[injected+1:] {
		if frame.protocol != protocolIPCP {
			continue
		}
		if len(frame.packet) == 0 {
			continue
		}
		if frame.packet[0] != codeConfigureAck {
			continue
		}
		switch frame.direction {
		case relayFromZe:
			zeAcked = true
		case relayFromLAC:
			lacAcked = true
		}
	}
	if !zeAcked {
		return errors.New("ze sent no IPCP Configure-Ack after the injected LCP Configure-Request: IPCP did not reopen")
	}
	if !lacAcked {
		return errors.New("pppd sent no IPCP Configure-Ack after the injected LCP Configure-Request: IPCP did not reopen")
	}
	return nil
}

// lcpRenegotiated requires the relay's one injection to be the empty LCP
// Configure-Request, Ze to answer it (RFC 1661 Section 4.1, Opened RCR: tld,
// scr, then sca or scn) and to send its own Configure-Request, and LCP to
// reopen on both ends after it: pppd acknowledging Ze's request, and Ze
// acknowledging pppd's own new request, whose Identifier is not the injected
// one. A later LCP Terminate-Request from either side ends the session
// rather than renegotiating it, and is refused.
func lcpRenegotiated(frames []pppFrame) error {
	injected := 0
	for _, frame := range frames {
		if frame.direction != relayInjected {
			continue
		}
		injected++
		if frame.protocol != protocolLCP {
			return errors.New("the relay injected a frame that is not LCP")
		}
		if !bytes.Equal(frame.packet, []byte{codeConfigureRequest, lcpRenegotiateIdentifier, 0, 4}) {
			return errors.New("the relay's injected frame is not the empty LCP Configure-Request: " + hex.EncodeToString(frame.packet))
		}
	}
	if injected != 1 {
		return errors.New("the relay injected " + strconv.Itoa(injected) + " frames, not one LCP Configure-Request")
	}
	answered, requested, zeAcked, lacAcked := false, false, false, false
	for _, frame := range frames[injectedRenegotiation(frames)+1:] {
		if frame.protocol != protocolLCP {
			continue
		}
		if len(frame.packet) < 2 {
			continue
		}
		code, identifier := frame.packet[0], frame.packet[1]
		if code == codeTerminateRequest {
			return errors.New(frame.direction + " sent an LCP Terminate-Request after the injected Configure-Request")
		}
		if frame.direction == relayFromLAC {
			if code == codeConfigureAck {
				lacAcked = true
			}
			continue
		}
		if frame.direction != relayFromZe {
			continue
		}
		if code == codeConfigureRequest {
			requested = true
			continue
		}
		// Codes 2 to 4 are Configure-Ack, Configure-Nak and
		// Configure-Reject (RFC 1661 Section 5), the three answers to a
		// Configure-Request.
		if code < codeConfigureAck {
			continue
		}
		if code > codeConfigureReject {
			continue
		}
		if identifier == lcpRenegotiateIdentifier {
			answered = true
			continue
		}
		if code == codeConfigureAck {
			zeAcked = true
		}
	}
	if !answered {
		return errors.New("ze sent no Configure-Ack, Nak or Reject for the injected LCP Configure-Request")
	}
	if !requested {
		return errors.New("ze sent no LCP Configure-Request after the injected one: it did not renegotiate")
	}
	if !lacAcked {
		return errors.New("pppd sent no LCP Configure-Ack after the injection: LCP did not reopen on ze's side")
	}
	if !zeAcked {
		return errors.New("ze acknowledged no pppd LCP Configure-Request after the injection: LCP did not reopen on pppd's side")
	}
	return nil
}

// renegotiatedAuthentication requires Ze's first LCP Configure-Request after
// the injection to name CHAP with MD5 exactly when reauth holds, and the
// renegotiated link to authenticate exactly then.
//
// Without reauth, no PAP or CHAP packet may cross the session after the
// injection: pppd authenticates itself only when Ze's request named an
// Authentication-Protocol, and goes straight to the network phase otherwise
// (link_established, network_phase).
//
// With reauth, Ze sends a fresh CHAP Challenge, pppd answers it (chap_lowerup
// and chap_auth_with_peer arm the client again, chap_respond answers), and Ze
// reports Success; Ze sends no IPCP packet until that Success (RFC 1661
// Section 3.5). RFC 1994 Section 4.1: "The Identifier field MUST be changed
// each time a Challenge is sent." The Value is compared too, because a
// Challenge Value is never reused.
func renegotiatedAuthentication(frames []pppFrame, reauth bool) error {
	injected := injectedRenegotiation(frames)
	if injected < 0 {
		return errors.New("the relay injected no LCP Configure-Request")
	}
	after := frames[injected+1:]
	request := -1
	for index, frame := range after {
		if frame.direction != relayFromZe {
			continue
		}
		if frame.protocol != protocolLCP {
			continue
		}
		if len(frame.packet) == 0 {
			continue
		}
		if frame.packet[0] == codeConfigureRequest {
			request = index
			break
		}
	}
	if request < 0 {
		return errors.New("ze sent no LCP Configure-Request after the injected one")
	}
	authProtocol, named, err := lcpAuthenticationProtocol(after[request].packet)
	if err != nil {
		return err
	}
	if !reauth {
		if named {
			return errors.New("ze's renegotiated LCP Configure-Request names Authentication-Protocol " +
				hex.EncodeToString(authProtocol) + ", but the session is not under periodic re-authentication")
		}
		for _, frame := range after {
			if frame.protocol == protocolPAP {
				return errors.New(frame.direction + " sent a PAP packet on the renegotiated link")
			}
			if frame.protocol == protocolCHAP {
				return errors.New(frame.direction + " sent a CHAP packet on the renegotiated link")
			}
		}
		return nil
	}
	if !named {
		return errors.New("ze's renegotiated LCP Configure-Request names no Authentication-Protocol under periodic re-authentication")
	}
	if !bytes.Equal(authProtocol, []byte{0xc2, 0x23, chapAlgorithmMD5}) {
		return errors.New("ze's renegotiated Authentication-Protocol is " + hex.EncodeToString(authProtocol) + ", not CHAP with MD5")
	}
	return renegotiatedCHAPRound(frames, injected)
}

// renegotiatedCHAPRound requires, after the injection, Ze's CHAP Challenge,
// pppd's Response and Ze's Success in that order, no Ze IPCP packet before the
// Success, and a Challenge whose Identifier and Value differ from the last
// Challenge Ze sent before the injection.
func renegotiatedCHAPRound(frames []pppFrame, injected int) error {
	var before []byte
	for _, frame := range frames[:injected] {
		if chapCode(frame, relayFromZe) == codeCHAPChallenge {
			before = frame.packet
		}
	}
	if before == nil {
		return errors.New("ze sent no CHAP Challenge before the injection: the session did not authenticate with CHAP")
	}
	var challenge []byte
	responded := false
	for _, frame := range frames[injected+1:] {
		if frame.direction == relayFromZe {
			if frame.protocol == protocolIPCP {
				return errors.New("ze sent an IPCP packet before the renegotiated CHAP round succeeded")
			}
		}
		switch {
		case challenge == nil:
			if chapCode(frame, relayFromZe) == codeCHAPChallenge {
				challenge = frame.packet
			}
		case !responded:
			if chapCode(frame, relayFromLAC) == codeCHAPResponse {
				responded = true
			}
		default:
			if chapCode(frame, relayFromZe) == codeCHAPSuccess {
				return freshChallenge(before, challenge)
			}
		}
	}
	if challenge == nil {
		return errors.New("ze sent no CHAP Challenge on the renegotiated link")
	}
	if !responded {
		return errors.New("pppd sent no CHAP Response to the renegotiated Challenge")
	}
	return errors.New("ze sent no CHAP Success for the renegotiated round")
}

// chapCode answers frame's CHAP Code when it is a CHAP packet from direction,
// and 0, which is no CHAP Code (RFC 1994 Section 4), otherwise.
func chapCode(frame pppFrame, direction string) byte {
	if frame.direction != direction {
		return 0
	}
	if frame.protocol != protocolCHAP {
		return 0
	}
	if len(frame.packet) == 0 {
		return 0
	}
	return frame.packet[0]
}

// freshChallenge refuses a renegotiated Challenge that repeats the previous
// one's Identifier or Value.
//
// RFC 1994 Section 4.1 Challenge: Code (1), Identifier (1), Length (2),
// Value-Size (1), Value (Value-Size octets), Name.
func freshChallenge(before, after []byte) error {
	previous, err := chapChallengeValue(before)
	if err != nil {
		return err
	}
	current, err := chapChallengeValue(after)
	if err != nil {
		return err
	}
	if before[1] == after[1] {
		return errors.New("ze's renegotiated CHAP Challenge reuses Identifier " + strconv.Itoa(int(after[1])))
	}
	if bytes.Equal(previous, current) {
		return errors.New("ze's renegotiated CHAP Challenge reuses the previous Challenge Value")
	}
	return nil
}

// chapChallengeValue answers the Value of a CHAP Challenge packet, refusing
// one whose Length or Value-Size runs past the packet.
func chapChallengeValue(packet []byte) ([]byte, error) {
	if len(packet) < 5 {
		return nil, errors.New("short CHAP Challenge")
	}
	length := int(binary.BigEndian.Uint16(packet[2:4]))
	if length > len(packet) {
		return nil, errors.New("truncated CHAP Challenge")
	}
	size := int(packet[4])
	if 5+size > length {
		return nil, errors.New("CHAP Challenge Value-Size runs past its Length")
	}
	return packet[5 : 5+size], nil
}

// lcpAuthenticationProtocol answers the data of the Authentication-Protocol
// option of an LCP Configure-Request, and whether it carries one. It walks
// the options within the packet's Length and refuses an option whose Length
// is below 2 or runs past the packet.
//
// RFC 1661 Section 6: Type (1), Length (2 and up, counting Type and Length),
// Data. Section 6.2: Type 3, Data the 2-octet Protocol and its Data.
func lcpAuthenticationProtocol(packet []byte) ([]byte, bool, error) {
	if len(packet) < 4 {
		return nil, false, errors.New("short LCP Configure-Request")
	}
	length := int(binary.BigEndian.Uint16(packet[2:4]))
	if length < 4 {
		return nil, false, errors.New("LCP Configure-Request Length below 4")
	}
	if length > len(packet) {
		return nil, false, errors.New("truncated LCP Configure-Request")
	}
	options := packet[4:length]
	for len(options) > 0 {
		if len(options) < 2 {
			return nil, false, errors.New("LCP option header cut short")
		}
		size := int(options[1])
		if size < 2 {
			return nil, false, errors.New("LCP option Length below 2")
		}
		if size > len(options) {
			return nil, false, errors.New("LCP option runs past its Configure-Request")
		}
		if options[0] == lcpOptionAuthenticationProtocol {
			return options[2:size], true, nil
		}
		options = options[size:]
	}
	return nil, false, nil
}

// waitAdminResetStop waits until the RADIUS peer has logged the
// Accounting-Stop the operator's clear sends, whose Acct-Terminate-Cause is
// Admin Reset (RFC 2866 Section 5.10), and answers every RADIUS line logged
// by then.
func waitAdminResetStop(ctx context.Context, lab labOperations, timeout time.Duration) ([]string, error) {
	log, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: timeout, Interval: time.Second, Description: "the Admin Reset Accounting-Stop at the RADIUS peer",
	}, func(probeCtx context.Context) (radiusLog, error) {
		result, err := lab.Logs(probeCtx, peerRadius, pppCaptureLines)
		if err != nil {
			return radiusLog{}, err
		}
		if !result.Available {
			return radiusLog{}, errors.New("RADIUS logs unavailable")
		}
		return readRadiusLog(result.Text)
	}, func(log radiusLog) bool { return log.adminReset })
	return log.lines, err
}

// radiusLog is the RADIUS peer's request lines in log order, and whether one
// of them is an Accounting-Stop with Acct-Terminate-Cause Admin Reset.
type radiusLog struct {
	lines      []string
	adminReset bool
}

// readRadiusLog keeps the RADIUS peer's request lines and refuses an
// Accounting-Stop that carries no Acct-Terminate-Cause, which RFC 2866
// Section 5.10 requires of every Stop, rather than read it as another cause.
func readRadiusLog(text string) (radiusLog, error) {
	log := radiusLog{lines: radiusRecords(text)}
	for _, line := range log.lines {
		status, accounting, err := accountingStatus(line)
		if err != nil {
			return log, err
		}
		if !accounting {
			continue
		}
		if status != acctStatusStop {
			continue
		}
		cause, err := radiusField(line, radiusTerminateCause)
		if err != nil {
			return log, err
		}
		if cause == terminateCauseAdminReset {
			log.adminReset = true
		}
	}
	return log, nil
}

// radiusRecords answers the RADIUS peer's request lines in log order.
func radiusRecords(text string) []string {
	lines := make([]string, 0, 8)
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, radiusLinePrefix) {
			lines = append(lines, line)
		}
	}
	return lines
}

// accountingStatus answers the Acct-Status-Type of an Accounting-Request
// line, and accounting false for any other request. An Accounting-Request
// with no Acct-Status-Type is refused, because RFC 2866 Section 5.1 requires
// one in every Accounting-Request.
func accountingStatus(line string) (string, bool, error) {
	var tb textbuf.Buffer
	if !strings.HasPrefix(line, tb.Str(radiusLinePrefix).Str(radiusAccountingRequest).Byte(' ').String()) {
		return "", false, nil
	}
	status, err := radiusField(line, radiusStatusType)
	if err != nil {
		return "", true, err
	}
	return status, true, nil
}

// renegotiationAccounting requires the RADIUS peer to have seen, for the one
// session, exactly accessRequests Access-Requests, each for user, one
// Accounting-Start and one Accounting-Stop, and the Stop to carry the Start's
// Acct-Session-Id. A renegotiation that ended the network lifetime would have
// sent a Stop and a second Start; one that re-ran authentication outside
// periodic re-authentication, a second Access-Request.
func renegotiationAccounting(lines []string, user, sessionID string, accessRequests int) error {
	var tb textbuf.Buffer
	accessPrefix := tb.Str(radiusLinePrefix).Str(radiusAccessRequest).Byte(' ').String()
	access, starts, stops := 0, 0, 0
	for _, line := range lines {
		if strings.HasPrefix(line, accessPrefix) {
			access++
			name, err := radiusField(line, radiusUserName)
			if err != nil {
				return err
			}
			if name != user {
				return errors.New("an Access-Request names User-Name " + name + ", not " + user)
			}
			continue
		}
		status, accounting, err := accountingStatus(line)
		if err != nil {
			return err
		}
		if !accounting {
			continue
		}
		if status == "Start" {
			starts++
			continue
		}
		if status != acctStatusStop {
			continue
		}
		stops++
		stopID, err := radiusField(line, radiusSessionID)
		if err != nil {
			return err
		}
		if stopID != sessionID {
			return errors.New("the Accounting-Stop carries Acct-Session-Id " + stopID + ", not the Start's " + sessionID)
		}
	}
	if access != accessRequests {
		return errors.New("the RADIUS peer saw " + strconv.Itoa(access) + " Access-Requests, want " + strconv.Itoa(accessRequests))
	}
	if starts != 1 {
		return errors.New("the RADIUS peer saw " + strconv.Itoa(starts) + " Accounting-Starts, want 1")
	}
	if stops != 1 {
		return errors.New("the RADIUS peer saw " + strconv.Itoa(stops) + " Accounting-Stops, want 1")
	}
	return nil
}
