// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- the RADIUS
// session a subscriber's Access-Accept opens: one Access-Request, one
// Accounting-Start, one Acct-Session-Id and one Session-Timeout deadline.
// Detail: docs/functional-tests.md -- "Renegotiating LCP on a live L2TP
// session", what this peer does and what each mode asserts.
// Related: register_l2tp_renegotiation.go -- registers both peers and their RADIUS mock.
// Related: tunnel_fixture_l2tp_ppp.go -- tunnelAccountingPeer, the LAC half
// both peers drive, and its renegotiateLCP primitive.
// Related: tunnel_fixture_l2tp_radius.go -- tunnelRadiusAccounting, the mock
// whose radius-rx.log these peers count.

package fixture

import (
	"context"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// renegotiationAuth is what a renegotiation peer expects of the
// Authentication phase on the renegotiated link.
type renegotiationAuth uint8

const (
	renegotiationAuthUnspecified renegotiationAuth = iota
	// renegotiationAuthNone is a session under no periodic re-authentication:
	// ze's renegotiated Configure-Request names no Authentication-Protocol,
	// no CHAP Challenge follows and RADIUS sees no second Access-Request
	// (spec-lifecycle-invariants AC-17, choice 1 (A)).
	renegotiationAuthNone
	// renegotiationAuthCHAP is a CHAP-MD5 session under `authentication
	// reauth-interval`: ze's renegotiated Configure-Request names CHAP, one
	// Challenge follows and RADIUS sees one more Access-Request for the same
	// User-Name (spec-lifecycle-invariants AC-25).
	renegotiationAuthCHAP
)

// renegotiationDelay is how long a peer keeps the session up between its
// Accounting-Start and its renegotiation. A Session-Timeout that restarts at
// the renegotiation then ends the session at least this much later than one
// counted from the first activation, far past renegotiationEndSlack, so the
// two cannot be mistaken for each other; an Acct-Session-Time that restarts
// there reads at least this much short.
const renegotiationDelay = 8 * time.Second

// renegotiationSettle is how long a peer keeps answering after IPCP reopened
// before it counts the RADIUS records: a second Access-Request or
// Accounting-Start that the renegotiation caused reaches the mock within it,
// since ze sends the Start as soon as the assignment is published.
const renegotiationSettle = 3 * time.Second

// renegotiationEndSlack bounds how far past the Session-Timeout deadline ze's
// Accounting-Stop may reach the mock: ze's one-second timer resolution, its
// teardown and the record's round trip to a local server.
const renegotiationEndSlack = 4 * time.Second

// renegotiationBudget bounds the LCP renegotiation and the IPCP reopen that
// follows it, CHAP and its RADIUS round trip included.
const renegotiationBudget = 20 * time.Second

// tunnelL2TPRenegotiationPreservesSession renegotiates LCP on an established
// CHAP session under no periodic re-authentication and asserts that the
// subscriber session above PPP survives it (spec-lifecycle-invariants AC-6,
// AC-7, AC-8, AC-17 and AC-19).
//
// Arguments: <l2tp-port> [<session-timeout-seconds>]. The second is the
// Session-Timeout the RADIUS mock's Access-Accept carries, which this peer
// cannot read: with it the session must end with Session-Timeout at that
// deadline counted from the Accounting-Start; without it the peer goes silent
// and the session ends with Lost Carrier.
func tunnelL2TPRenegotiationPreservesSession(ctx context.Context, args []string) error {
	return tunnelL2TPRenegotiation(ctx, args, renegotiationAuthNone)
}

// tunnelL2TPRenegotiationReauth renegotiates LCP on an established CHAP
// session under `authentication reauth-interval` and asserts one periodic
// re-authentication round on the renegotiated link with the accounting
// session kept (spec-lifecycle-invariants AC-25). Its arguments are those of
// tunnelL2TPRenegotiationPreservesSession.
func tunnelL2TPRenegotiationReauth(ctx context.Context, args []string) error {
	return tunnelL2TPRenegotiation(ctx, args, renegotiationAuthCHAP)
}

// renegotiationStart is what the first activation left on the RADIUS wire:
// the Access-Request's User-Name, the Accounting-Start's Acct-Session-Id, and
// the instant this peer saw the Start.
type renegotiationStart struct {
	userName      string
	acctSessionID string
	seenAt        time.Time
}

// renegotiationCounts is what radius-rx.log holds at one instant: the User-Name
// of each Access-Request in arrival order, and the Accounting-Starts and
// Accounting-Stops the mock decoded.
type renegotiationCounts struct {
	accessUserNames []string
	starts          int
	stops           int
}

func tunnelL2TPRenegotiation(ctx context.Context, args []string, auth renegotiationAuth) error {
	port, err := tunnelArgPort(args, 0)
	if err != nil {
		return err
	}
	timeout, timeoutGiven, err := renegotiationSessionTimeout(args)
	if err != nil {
		return err
	}
	peer, err := tunnelL2TPOpenProxySession(ctx, port, 1500, 1500)
	if err != nil {
		return err
	}
	defer peer.conn.Close() //nolint:errcheck // fixture teardown

	if err := peer.negotiateIPCP(ctx); err != nil {
		return err
	}
	start, err := peer.awaitRenegotiationStart(ctx)
	if err != nil {
		return err
	}
	if err := peer.serveFor(ctx, renegotiationDelay); err != nil {
		return err
	}
	held := append(net.IP(nil), peer.negotiatedAddr...)
	challenges := peer.chapChallenges
	if err := peer.renegotiateLCP(ctx, renegotiationBudget); err != nil {
		return err
	}
	if err := peer.serveFor(ctx, renegotiationSettle); err != nil {
		return err
	}
	if err := peer.checkRenegotiation(auth, start, held, peer.chapChallenges-challenges); err != nil {
		return err
	}
	if timeoutGiven {
		return peer.checkSessionTimeoutEnd(ctx, auth, start, timeout)
	}
	return peer.checkLostCarrierEnd(ctx, auth, start)
}

// renegotiationSessionTimeout reads the optional second argument. The bool
// says whether it was given; a given value of zero is refused, because the
// mock refuses it too and a zero deadline asserts nothing.
func renegotiationSessionTimeout(args []string) (time.Duration, bool, error) {
	if len(args) < 2 {
		return 0, false, nil
	}
	seconds, err := strconv.ParseUint(args[1], 10, 32)
	if err != nil {
		return 0, false, errors.New("session-timeout seconds " + strconv.Quote(args[1]) + " is not an unsigned integer")
	}
	if seconds == 0 {
		return 0, false, errors.New("session-timeout seconds is 0: omit the argument for a session without Session-Timeout")
	}
	return time.Duration(seconds) * time.Second, true, nil
}

// awaitRenegotiationStart waits for the first activation's Access-Request and
// Accounting-Start and reads what the renegotiation must keep from them.
func (peer *tunnelAccountingPeer) awaitRenegotiationStart(ctx context.Context) (renegotiationStart, error) {
	access, err := peer.waitRadius(ctx, "Access-Request", 30*time.Second, renegotiationAccessRequest)
	if err != nil {
		return renegotiationStart{}, err
	}
	userName, found := tunnelRadiusValue(access, "User-Name")
	if !found {
		return renegotiationStart{}, errors.New("Access-Request carried no User-Name: " + access)
	}
	accounting, err := peer.waitRadius(ctx, "Accounting-Start", 30*time.Second, renegotiationAccounting("Start"))
	if err != nil {
		return renegotiationStart{}, err
	}
	seenAt := time.Now()
	acctSessionID, found := tunnelRadiusValue(accounting, "Acct-Session-Id")
	if !found {
		return renegotiationStart{}, errors.New("Accounting-Start carried no Acct-Session-Id: " + accounting)
	}
	var tb textbuf.Buffer
	_ = tb.Str("OK: first activation: Access-Request for ").Str(userName).Str(", Accounting-Start with Acct-Session-Id ").
		Str(acctSessionID).Byte('\n').StdOut() //nolint:errcheck // progress line; the assertions are the returned errors
	return renegotiationStart{userName: userName, acctSessionID: acctSessionID, seenAt: seenAt}, nil
}

// readRenegotiationCounts reads radius-rx.log once. A log it cannot read is
// an error, never zero records: zero is the answer one of the assertions
// wants.
func readRenegotiationCounts() (renegotiationCounts, error) {
	contents, err := os.ReadFile(tunnelRadiusRXLog)
	if err != nil {
		return renegotiationCounts{}, errors.New("read " + tunnelRadiusRXLog + ": " + err.Error())
	}
	isStart, isStop := renegotiationAccounting("Start"), renegotiationAccounting("Stop")
	var counts renegotiationCounts
	for line := range strings.SplitSeq(string(contents), "\n") {
		if renegotiationAccessRequest(line) {
			// An Access-Request with no User-Name keeps an empty entry, which
			// renegotiationAccessCount reports as a different user.
			userName, _ := tunnelRadiusValue(line, "User-Name")
			counts.accessUserNames = append(counts.accessUserNames, userName)
			continue
		}
		if isStart(line) {
			counts.starts++
			continue
		}
		if isStop(line) {
			counts.stops++
		}
	}
	return counts, nil
}

func renegotiationAccessRequest(line string) bool {
	return strings.HasPrefix(line, "RADIUS-RX Access-Request ")
}

// renegotiationAccounting matches the Accounting-Request lines whose
// Acct-Status-Type is status exactly.
func renegotiationAccounting(status string) func(string) bool {
	return func(line string) bool {
		if !strings.HasPrefix(line, "RADIUS-RX Accounting-Request ") {
			return false
		}
		reported, found := tunnelRadiusValue(line, "Acct-Status-Type")
		if !found {
			return false
		}
		return reported == status
	}
}

// renegotiationFailure builds one failure line from text and counts in turn:
// each count is written after the text before it.
func renegotiationFailure(parts ...any) error {
	var tb textbuf.Buffer
	for _, part := range parts {
		switch value := part.(type) {
		case string:
			tb.Str(value)
		case int:
			tb.Int(int64(value))
		case uint64:
			tb.Uint(value)
		default:
			panic("BUG: renegotiationFailure takes string, int and uint64 parts")
		}
	}
	return errors.New(tb.String())
}

// checkRenegotiation asserts what the renegotiation left on the wire, after
// renegotiationSettle. It prints every observation first and then returns
// every violated expectation joined, so one failing run shows the whole
// defect: against a ze that tears the network phase down on renegotiation it
// names the Authentication-Protocol in ze's request, the second
// Access-Request, the second Accounting-Start and the Stop between them.
func (peer *tunnelAccountingPeer) checkRenegotiation(auth renegotiationAuth, start renegotiationStart, held net.IP, challenges int) error {
	counts, err := readRenegotiationCounts()
	if err != nil {
		return err
	}
	var observed textbuf.Buffer
	observed.Str("OBSERVED: across the renegotiation ze's LCP Configure-Request named ")
	if peer.zeLCPAuthOption == nil {
		observed.Str("no Authentication-Protocol")
	} else {
		observed.Str("Authentication-Protocol ").Str(renegotiationAuthProtocol(peer.zeLCPAuthOption))
	}
	observed.Str(", this peer answered ").Int(int64(challenges)).Str(" CHAP Challenge(s), IPCP reopened on ").
		Str(peer.negotiatedAddr.String()).Str(", and the RADIUS server holds ").Int(int64(len(counts.accessUserNames))).
		Str(" Access-Request(s), ").Int(int64(counts.starts)).Str(" Accounting-Start(s) and ").
		Int(int64(counts.stops)).Str(" Accounting-Stop(s)\n")
	_ = observed.StdOut() //nolint:errcheck // progress line; the assertions are the returned errors

	var failures []error
	switch auth {
	case renegotiationAuthNone:
		if peer.zeLCPAuthOption != nil {
			failures = append(failures, renegotiationFailure("ze's renegotiated LCP Configure-Request names Authentication-Protocol ",
				renegotiationAuthProtocol(peer.zeLCPAuthOption), " on a session under no periodic re-authentication"))
		}
		if challenges != 0 {
			failures = append(failures, renegotiationFailure("ze sent ", challenges, " CHAP Challenge(s) on the renegotiated link, want none"))
		}
		failures = append(failures, renegotiationAccessCount(counts, start, 1)...)
	case renegotiationAuthCHAP:
		if !renegotiationNamesCHAP(peer.zeLCPAuthOption) {
			failures = append(failures, errors.New("ze's renegotiated LCP Configure-Request does not name CHAP-MD5 on a session under periodic re-authentication"))
		}
		if challenges != 1 {
			failures = append(failures, renegotiationFailure("ze sent ", challenges, " CHAP Challenge(s) on the renegotiated link, want 1"))
		}
		failures = append(failures, renegotiationAccessCount(counts, start, 2)...)
	case renegotiationAuthUnspecified:
		return errors.New("BUG: renegotiation peer started with no authentication expectation")
	}
	if counts.starts != 1 {
		failures = append(failures, renegotiationFailure("the RADIUS server holds ", counts.starts,
			" Accounting-Start(s), want 1: the renegotiation started a second accounting session"))
	}
	if counts.stops != 0 {
		failures = append(failures, renegotiationFailure("the RADIUS server holds ", counts.stops,
			" Accounting-Stop(s) while the session is up: the renegotiation ended the accounting session"))
	}
	if !peer.negotiatedAddr.Equal(held) {
		failures = append(failures, errors.New("IPCP reopened on "+peer.negotiatedAddr.String()+", not on the held address "+held.String()))
	}
	return errors.Join(failures...)
}

// renegotiationAccessCount asserts the number of Access-Requests and that
// every one is for the User-Name the session was admitted under.
func renegotiationAccessCount(counts renegotiationCounts, start renegotiationStart, want int) []error {
	var failures []error
	if len(counts.accessUserNames) != want {
		failures = append(failures, renegotiationFailure("the RADIUS server holds ", len(counts.accessUserNames),
			" Access-Request(s), want ", want))
	}
	for index, userName := range counts.accessUserNames {
		if userName != start.userName {
			failures = append(failures, renegotiationFailure("Access-Request ", index+1, " is for User-Name ",
				strconv.Quote(userName), ", not the admitted ", strconv.Quote(start.userName)))
		}
	}
	return failures
}

// renegotiationNamesCHAP answers whether an Authentication-Protocol option's
// Data names CHAP (0xc223) with Algorithm 5, which RFC 1994 Section 4.1 makes
// MD5.
func renegotiationNamesCHAP(option []byte) bool {
	if len(option) != 3 {
		return false
	}
	return option[0] == 0xc2 && option[1] == 0x23 && option[2] == 0x05
}

// renegotiationAuthProtocol names an Authentication-Protocol option's Data in
// hex, Protocol first, for the observation and failure lines.
func renegotiationAuthProtocol(option []byte) string {
	const digits = "0123456789abcdef"
	var tb textbuf.Buffer
	tb.Str("0x")
	for _, octet := range option {
		tb.Byte(digits[octet>>4]).Byte(digits[octet&0x0f])
	}
	return tb.String()
}

// checkSessionTimeoutEnd keeps the session up until ze ends it and asserts
// that ze ended it with Session-Timeout at the deadline counted from the first
// activation, under the Acct-Session-Id of the first Accounting-Start.
//
// RFC 2865 Section 5.27 names no start point for Session-Timeout; Ze counts it
// from the session's first activation (spec-lifecycle-invariants AC-8), so a
// renegotiation must not move the deadline.
func (peer *tunnelAccountingPeer) checkSessionTimeoutEnd(ctx context.Context, auth renegotiationAuth, start renegotiationStart, timeout time.Duration) error {
	peer.lcpTerminateAwaited = true
	peer.cdnAwaited = true
	deadline := start.seenAt.Add(timeout + renegotiationEndSlack)
	stop, err := peer.waitRadius(ctx, "Accounting-Stop at the Session-Timeout deadline", time.Until(deadline), renegotiationAccounting("Stop"))
	if err != nil {
		return err
	}
	elapsed := time.Since(start.seenAt)
	if elapsed < timeout-time.Second {
		return errors.New("the Accounting-Stop arrived " + elapsed.Truncate(time.Millisecond).String() +
			" after the Accounting-Start, before the Session-Timeout of " + timeout.String())
	}
	if err := checkRenegotiationStop(stop, start, tunnelTerminateCauseSessionTimeout); err != nil {
		return err
	}
	seconds, err := renegotiationSessionTime(stop)
	if err != nil {
		return err
	}
	if seconds+1 < uint64(timeout/time.Second) {
		return renegotiationFailure("the Accounting-Stop reports Acct-Session-Time ", seconds,
			", short of the Session-Timeout "+timeout.String()+" the session was served for")
	}
	var tb textbuf.Buffer
	_ = tb.Str("OK: ze ended the session with Session-Timeout ").Str(elapsed.Truncate(time.Second).String()).
		Str(" after the first Accounting-Start, Acct-Session-Time ").Uint(seconds).Byte('\n').StdOut() //nolint:errcheck // progress line; the assertions are the returned errors
	return checkRenegotiationTotals(auth, start)
}

// tunnelTerminateCauseSessionTimeout is RFC 2866 Section 5.10 value 5,
// "Session Timeout", the cause ze reports when RADIUS Session-Timeout ends a
// session.
const tunnelTerminateCauseSessionTimeout = "5"

// checkLostCarrierEnd goes silent, as a subscriber whose link died does, and
// asserts that the Stop of the one accounting session counts its service from
// the first activation.
//
// RFC 2866 Section 5.7: Acct-Session-Time "indicates how many seconds the user
// has received service for". The user's service did not stop across the
// renegotiation (spec-lifecycle-invariants AC-7), so a clock restarted there
// reads at least renegotiationDelay short.
func (peer *tunnelAccountingPeer) checkLostCarrierEnd(ctx context.Context, auth renegotiationAuth, start renegotiationStart) error {
	peer.silent = true
	_ = (&textbuf.Buffer{}).Str("OK: peer stopped answering LCP echo probes\n").StdOut() //nolint:errcheck // progress line; the assertions are the returned errors
	stop, err := peer.waitRadius(ctx, "Accounting-Stop", 60*time.Second, renegotiationAccounting("Stop"))
	if err != nil {
		return err
	}
	served := uint64(time.Since(start.seenAt) / time.Second)
	if err := checkRenegotiationStop(stop, start, tunnelTerminateCauseLostCarrier); err != nil {
		return err
	}
	seconds, err := renegotiationSessionTime(stop)
	if err != nil {
		return err
	}
	if seconds+2 < served {
		return renegotiationFailure("the Accounting-Stop reports Acct-Session-Time ", seconds, " though the session was up ",
			served, "s since its first Accounting-Start: the clock restarted at the renegotiation")
	}
	var tb textbuf.Buffer
	_ = tb.Str("OK: Accounting-Stop reports Acct-Session-Time ").Uint(seconds).Str(" for ").Uint(served).
		Str("s of service since the first Accounting-Start\n").StdOut() //nolint:errcheck // progress line; the assertions are the returned errors
	return checkRenegotiationTotals(auth, start)
}

// checkRenegotiationStop asserts the Stop's cause and that it closes the
// accounting session the first Accounting-Start opened.
func checkRenegotiationStop(stop string, start renegotiationStart, cause string) error {
	acctSessionID, found := tunnelRadiusValue(stop, "Acct-Session-Id")
	if !found {
		return errors.New("Accounting-Stop carried no Acct-Session-Id: " + stop)
	}
	if acctSessionID != start.acctSessionID {
		return errors.New("Accounting-Stop closes Acct-Session-Id " + acctSessionID + ", not " + start.acctSessionID + " of the first Accounting-Start")
	}
	reported, found := tunnelRadiusValue(stop, "Acct-Terminate-Cause")
	if !found {
		return errors.New("Accounting-Stop carried no Acct-Terminate-Cause: " + stop)
	}
	if reported != cause {
		return errors.New("Accounting-Stop reports Acct-Terminate-Cause " + reported + ", not " + cause)
	}
	var tb textbuf.Buffer
	_ = tb.Str("OK: Accounting-Stop closes Acct-Session-Id ").Str(acctSessionID).Str(" with Acct-Terminate-Cause ").
		Str(reported).Byte('\n').StdOut() //nolint:errcheck // progress line; the assertions are the returned errors
	return nil
}

func renegotiationSessionTime(stop string) (uint64, error) {
	value, found := tunnelRadiusValue(stop, "Acct-Session-Time")
	if !found {
		return 0, errors.New("Accounting-Stop carried no Acct-Session-Time: " + stop)
	}
	seconds, err := strconv.ParseUint(value, 10, 32)
	if err != nil {
		return 0, errors.New("Accounting-Stop Acct-Session-Time " + strconv.Quote(value) + " is not an unsigned integer")
	}
	return seconds, nil
}

// checkRenegotiationTotals reads the log once more after the Stop, when every
// record of the session has arrived, and asserts the session's whole life
// held one accounting session and the Access-Requests its mode allows.
func checkRenegotiationTotals(auth renegotiationAuth, start renegotiationStart) error {
	counts, err := readRenegotiationCounts()
	if err != nil {
		return err
	}
	want := 1
	if auth == renegotiationAuthCHAP {
		want = 2
	}
	failures := renegotiationAccessCount(counts, start, want)
	if counts.starts != 1 {
		failures = append(failures, renegotiationFailure("the session's life holds ", counts.starts, " Accounting-Start(s), want 1"))
	}
	if counts.stops != 1 {
		failures = append(failures, renegotiationFailure("the session's life holds ", counts.stops, " Accounting-Stop(s), want 1"))
	}
	if err := errors.Join(failures...); err != nil {
		return err
	}
	var tb textbuf.Buffer
	_ = tb.Str("OK: the session's life holds ").Int(int64(want)).Str(" Access-Request(s), one Accounting-Start and one Accounting-Stop\n").StdOut() //nolint:errcheck // progress line; the assertions are the returned errors
	return nil
}
