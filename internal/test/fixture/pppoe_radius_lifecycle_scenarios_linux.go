//go:build linux

// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- PPPoE accounting, CoA and Disconnect-Request
// Related: pppoe_radius_lifecycle_linux.go -- the session, RADIUS server and record checks these scenarios drive
// Related: register_pppoe_radius_lifecycle_linux.go -- registers each scenario under its fixture name

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// pppoeLifecycleEchoRound is how many Echo-Replies each traffic round
	// waits for, so every counter a record carries is well above zero.
	pppoeLifecycleEchoRound = 10

	// pppoeAcctStartBudget bounds the wait for the Accounting-Start once IPCP
	// opened: ze sends it at the first IP assignment.
	pppoeAcctStartBudget = 20 * time.Second

	// pppoeAcctInterimBudget bounds the wait for the first Interim-Update. The
	// acct-interval leaf is 60 seconds, the lowest its YANG range allows.
	pppoeAcctInterimBudget = 100 * time.Second

	// pppoeAcctStopBudget bounds the wait for the Accounting-Stop once the
	// driver started the session's end.
	pppoeAcctStopBudget = 20 * time.Second

	// Acct-Terminate-Cause values (RFC 2866 Section 5.10).
	pppoeCauseUserRequest uint32 = 1
	pppoeCauseAdminReset  uint32 = 6

	// RFC 5176 Section 3 codes.
	pppoeCodeDisconnectRequest = 40
	pppoeCodeDisconnectACK     = 41
	pppoeCodeCoARequest        = 43
	pppoeCodeCoAACK            = 44
	pppoeCodeCoANAK            = 45

	// pppoeErrorResourcesUnavailable is Error-Cause 506 (RFC 5176 Section
	// 3.5), the answer to a change the NAS could not carry out.
	pppoeErrorResourcesUnavailable uint32 = 506
)

// The rates of the CoA scenario, in bits per second. The Access-Accept's
// Filter-Id installs the first pair, the accepted CoA-Request the second.
// pppoeCoAUnappliable asks for a download rate the kernel TBF cannot hold:
// its byte rate is above the 32-bit one-second queue limit, so the shaper's
// apply fails after the request was read as valid.
const (
	pppoeAcceptFilterID   = "rate:20mbit/5mbit"
	pppoeAcceptDownload   = 20_000_000
	pppoeAcceptUpload     = 5_000_000
	pppoeCoAFilterID      = "rate:40mbit/10mbit"
	pppoeCoADownload      = 40_000_000
	pppoeCoAUpload        = 10_000_000
	pppoeCoAUnappliable   = "rate:40gbit/10mbit"
	pppoeShaperRateBudget = 15 * time.Second
)

// pppoeAccountingLifecycle asks: does one real PPPoE session produce one
// accounting session, Start, Interim-Update and Stop under one Acct-Session-Id,
// each carrying the Access-Accept's Class octets unmodified, the Interim and
// the Stop carrying counters bounded by the subscriber's own traffic, and the
// Stop of a PADT-ended session carrying User Request?
func pppoeAccountingLifecycle(ctx context.Context, plugin *sdk.Plugin, session *pppoeLifecycleSession, _ pppoeRadiusArgs) error {
	starts, err := session.waitAccounting(ctx, pppoeAcctStart, 1, pppoeAcctStartBudget, "Accounting-Start")
	if err != nil {
		return err
	}
	start := starts[0]
	acctSessionID := start.text(pppoeRadiusAcctSessionID)
	if acctSessionID == "" {
		return fmt.Errorf("the Accounting-Start carries no Acct-Session-Id: %s", start)
	}
	if err := checkPPPoEClasses(start, "Accounting-Start"); err != nil {
		return err
	}
	if err := checkPPPoENoCounters(start, "Accounting-Start"); err != nil {
		return err
	}
	if err := session.exchangeEcho(ctx, pppoeLifecycleEchoRound); err != nil {
		return err
	}
	interims, err := session.waitAccounting(ctx, pppoeAcctInterim, 1, pppoeAcctInterimBudget, "Interim-Update")
	if err != nil {
		return err
	}
	interim := interims[0]
	if err := checkPPPoERecordOf(interim, "Interim-Update", acctSessionID); err != nil {
		return err
	}
	if err := checkPPPoECounters(interim, "Interim-Update", session.echo); err != nil {
		return err
	}
	if err := session.exchangeEcho(ctx, pppoeLifecycleEchoRound); err != nil {
		return err
	}
	if err := session.sendPADT(); err != nil {
		return fmt.Errorf("send PADT: %w", err)
	}
	stops, err := session.waitAccounting(ctx, pppoeAcctStop, 1, pppoeAcctStopBudget, "Accounting-Stop")
	if err != nil {
		return err
	}
	stop := stops[0]
	if err := checkPPPoEStop(stop, acctSessionID, pppoeCauseUserRequest, "User Request"); err != nil {
		return err
	}
	if err := checkPPPoECounters(stop, "Accounting-Stop", session.echo); err != nil {
		return err
	}
	if err := checkPPPoEStopGrew(interim, stop); err != nil {
		return err
	}
	for _, record := range session.radius.accounting(pppoeAcctInterim) {
		if err := checkPPPoERecordOf(record, "Interim-Update", acctSessionID); err != nil {
			return err
		}
	}
	if err := checkPPPoEOneAccountingSession(session.radius); err != nil {
		return err
	}
	if err := redistPPPoEWaitSessions(ctx, plugin); err != nil {
		return fmt.Errorf("after the PADT: %w", err)
	}
	_, err = fmt.Fprintln(os.Stderr, "OK: the PPPoE session's one Accounting-Start, its Interim-Update and its Accounting-Stop carried the Access-Accept's Class octets and counters bounded by the subscriber's own traffic")
	return err
}

// pppoeCoARateChange asks: does a CoA-Request naming a live PPPoE session by
// the Acct-Session-Id of its Accounting-Start change the rate installed on the
// session's PPP interface and answer CoA-ACK, and does a CoA-Request the
// dataplane cannot apply answer CoA-NAK 506 and leave the installed rate as it
// was?
func pppoeCoARateChange(ctx context.Context, plugin *sdk.Plugin, session *pppoeLifecycleSession, args pppoeRadiusArgs) error {
	acctSessionID, err := pppoeStartedAcctSessionID(ctx, session)
	if err != nil {
		return err
	}
	if err := session.waitShaperRate(ctx, plugin, pppoeAcceptDownload, pppoeAcceptUpload, "the Access-Accept's Filter-Id"); err != nil {
		return err
	}
	request := pppoeDynamicRequest(pppoeCodeCoARequest, 1, acctSessionID, tunnelRadiusAttr(pppoeRadiusFilterID, []byte(pppoeCoAFilterID)), args.secret)
	if err := pppoeExpectAnswer(ctx, args, request, pppoeCodeCoAACK, "CoA-ACK", 0); err != nil {
		return fmt.Errorf("CoA-Request %q: %w", pppoeCoAFilterID, err)
	}
	if err := session.waitShaperRate(ctx, plugin, pppoeCoADownload, pppoeCoAUpload, "the acknowledged CoA-Request"); err != nil {
		return err
	}
	request = pppoeDynamicRequest(pppoeCodeCoARequest, 2, acctSessionID, tunnelRadiusAttr(pppoeRadiusFilterID, []byte(pppoeCoAUnappliable)), args.secret)
	if err := pppoeExpectAnswer(ctx, args, request, pppoeCodeCoANAK, "CoA-NAK", pppoeErrorResourcesUnavailable); err != nil {
		return fmt.Errorf("CoA-Request %q: %w", pppoeCoAUnappliable, err)
	}
	if err := session.checkShaperRate(ctx, plugin, pppoeCoADownload, pppoeCoAUpload); err != nil {
		return fmt.Errorf("after the refused CoA-Request %q: %w", pppoeCoAUnappliable, err)
	}
	_, err = fmt.Fprintln(os.Stderr, "OK: a CoA-Request naming the PPPoE session's Acct-Session-Id changed its installed rate, and an unappliable one drew CoA-NAK 506 and left that rate in place")
	return err
}

// pppoeCoADisconnect asks: does a Disconnect-Request naming a live PPPoE
// session by the Acct-Session-Id of its Accounting-Start end the session with
// a PADT, answer Disconnect-ACK, and close its accounting with a Stop carrying
// Admin Reset?
func pppoeCoADisconnect(ctx context.Context, plugin *sdk.Plugin, session *pppoeLifecycleSession, args pppoeRadiusArgs) error {
	acctSessionID, err := pppoeStartedAcctSessionID(ctx, session)
	if err != nil {
		return err
	}
	session.ending = true
	request := pppoeDynamicRequest(pppoeCodeDisconnectRequest, 1, acctSessionID, nil, args.secret)
	if err := pppoeExpectAnswer(ctx, args, request, pppoeCodeDisconnectACK, "Disconnect-ACK", 0); err != nil {
		return fmt.Errorf("Disconnect-Request: %w", err)
	}
	if err := session.waitPADT(ctx, pppoeAcctStopBudget); err != nil {
		return err
	}
	stops, err := session.waitAccounting(ctx, pppoeAcctStop, 1, pppoeAcctStopBudget, "Accounting-Stop")
	if err != nil {
		return err
	}
	if err := checkPPPoEStop(stops[0], acctSessionID, pppoeCauseAdminReset, "Admin Reset"); err != nil {
		return err
	}
	if err := checkPPPoEOneAccountingSession(session.radius); err != nil {
		return err
	}
	if err := redistPPPoEWaitSessions(ctx, plugin); err != nil {
		return fmt.Errorf("after the Disconnect-ACK: %w", err)
	}
	_, err = fmt.Fprintln(os.Stderr, "OK: a Disconnect-Request naming the PPPoE session's Acct-Session-Id ended it with a PADT, a Disconnect-ACK and an Accounting-Stop carrying Admin Reset")
	return err
}

// pppoeStartedAcctSessionID waits for the session's Accounting-Start and
// answers its Acct-Session-Id, the identity RFC 5176 Section 3 lets a Dynamic
// Authorization Client name the session by.
func pppoeStartedAcctSessionID(ctx context.Context, session *pppoeLifecycleSession) (string, error) {
	starts, err := session.waitAccounting(ctx, pppoeAcctStart, 1, pppoeAcctStartBudget, "Accounting-Start")
	if err != nil {
		return "", err
	}
	acctSessionID := starts[0].text(pppoeRadiusAcctSessionID)
	if acctSessionID == "" {
		return "", fmt.Errorf("the Accounting-Start carries no Acct-Session-Id: %s", starts[0])
	}
	return acctSessionID, nil
}

// checkPPPoERecordOf fails unless record belongs to the accounting session
// acctSessionID and carries the Access-Accept's Class attributes.
func checkPPPoERecordOf(record pppoeRadiusRecord, name, acctSessionID string) error {
	if got := record.text(pppoeRadiusAcctSessionID); got != acctSessionID {
		return fmt.Errorf("the %s carries Acct-Session-Id %q, want the Accounting-Start's %q", name, got, acctSessionID)
	}
	return checkPPPoEClasses(record, name)
}

// checkPPPoEStop fails unless stop closes acctSessionID with cause.
func checkPPPoEStop(stop pppoeRadiusRecord, acctSessionID string, cause uint32, causeName string) error {
	if err := checkPPPoERecordOf(stop, "Accounting-Stop", acctSessionID); err != nil {
		return err
	}
	got, ok := stop.number(pppoeRadiusAcctTerminateCause)
	if !ok {
		return fmt.Errorf("the Accounting-Stop carries no Acct-Terminate-Cause: %s", stop)
	}
	if got != cause {
		return fmt.Errorf("the Accounting-Stop carries Acct-Terminate-Cause %d, want %d (%s): %s", got, cause, causeName, stop)
	}
	return nil
}

// checkPPPoEStopGrew fails unless the Stop counts more packets each way than
// the Interim-Update: the second Echo round crossed the link between them,
// and RFC 2869 Section 2.1 makes an interim record cumulative.
func checkPPPoEStopGrew(interim, stop pppoeRadiusRecord) error {
	for _, kind := range [...]byte{pppoeRadiusAcctInputPackets, pppoeRadiusAcctOutputPackets} {
		before, _ := interim.number(kind)
		after, _ := stop.number(kind)
		if after <= before {
			return fmt.Errorf("the Accounting-Stop counts %d packets in attribute %d, no more than the Interim-Update's %d although a second Echo round crossed the link", after, kind, before)
		}
	}
	return nil
}

// checkPPPoEOneAccountingSession fails unless the server holds exactly one
// Accounting-Start and one Accounting-Stop.
func checkPPPoEOneAccountingSession(radius *pppoeRadiusServer) error {
	starts, stops := len(radius.accounting(pppoeAcctStart)), len(radius.accounting(pppoeAcctStop))
	if starts != 1 {
		return fmt.Errorf("one PPPoE session produced %d Accounting-Start(s), want 1 (%s)", starts, radius.summary())
	}
	if stops != 1 {
		return fmt.Errorf("one PPPoE session produced %d Accounting-Stop(s), want 1 (%s)", stops, radius.summary())
	}
	return nil
}

// pppoeExpectAnswer sends request to ze's coa-port and fails unless the
// verified answer is code, and, when cause is not zero, carries that
// Error-Cause.
func pppoeExpectAnswer(ctx context.Context, args pppoeRadiusArgs, request []byte, code byte, name string, cause uint32) error {
	got, attributes, err := tunnelRadiusDynamicExchange(ctx, args.coaPort, request, args.secret)
	if err != nil {
		return err
	}
	gotCause, hasCause := tunnelRadiusFirstUint32(attributes, pppoeRadiusErrorCause)
	if got != code {
		if hasCause {
			return fmt.Errorf("ze answered code %d with Error-Cause %d, want %s (%d)", got, gotCause, name, code)
		}
		return fmt.Errorf("ze answered code %d, want %s (%d)", got, name, code)
	}
	if cause == 0 {
		return nil
	}
	if !hasCause {
		return fmt.Errorf("ze's %s carries no Error-Cause, want %d", name, cause)
	}
	if gotCause != cause {
		return fmt.Errorf("ze's %s carries Error-Cause %d, want %d", name, gotCause, cause)
	}
	return nil
}

// waitShaperRate waits until the session's PPP interface carries the rates
// source installed, by checkShaperRate.
func (session *pppoeLifecycleSession) waitShaperRate(ctx context.Context, plugin *sdk.Plugin, download, upload uint64, source string) error {
	if err := session.serveUntil(ctx, pppoeShaperRateBudget, func() error {
		return session.checkShaperRate(ctx, plugin, download, upload)
	}); err != nil {
		return fmt.Errorf("the rate %d/%d bit/s from %s never reached PPPoE session %d: %w", download, upload, source, session.peer.sid, err)
	}
	return nil
}

// checkShaperRate fails unless `show l2tp shaper` lists the session's PPP
// interface with download and upload, and the kernel holds that download rate
// in the interface's root TBF.
func (session *pppoeLifecycleSession) checkShaperRate(ctx context.Context, plugin *sdk.Plugin, download, upload uint64) error {
	var rows []struct {
		Interface string `json:"interface"`
		Download  uint64 `json:"download-rate-bps"`
		Upload    uint64 `json:"upload-rate-bps"`
	}
	status, err := Dispatch(ctx, plugin, "show l2tp shaper", &rows)
	if err != nil {
		return err
	}
	if status != statusDone {
		return fmt.Errorf("show l2tp shaper returned %s", status)
	}
	found := false
	for _, row := range rows {
		if row.Interface != session.pppInterface {
			continue
		}
		found = true
		if row.Download != download {
			return fmt.Errorf("show l2tp shaper lists %s at download %d bit/s, want %d", row.Interface, row.Download, download)
		}
		if row.Upload != upload {
			return fmt.Errorf("show l2tp shaper lists %s at upload %d bit/s, want %d", row.Interface, row.Upload, upload)
		}
	}
	if !found {
		return fmt.Errorf("show l2tp shaper does not list %s among %d session(s)", session.pppInterface, len(rows))
	}
	installed, err := pppoeLifecycleTBFRate(session.pppInterface)
	if err != nil {
		return err
	}
	if installed != download {
		return fmt.Errorf("the kernel TBF on %s holds %d bit/s, want %d", session.pppInterface, installed, download)
	}
	return nil
}

// waitPADT answers ze's LCP until ze's PADT for the session arrives on the
// discovery socket (RFC 2516 Section 5.5).
func (session *pppoeLifecycleSession) waitPADT(ctx context.Context, budget time.Duration) error {
	deadline := time.Now().Add(budget)
	for time.Now().Before(deadline) {
		_, code, sid, _, err := session.discovery.read()
		if err != nil {
			if !errors.Is(err, unix.EAGAIN) {
				return fmt.Errorf("read the discovery socket: %w", err)
			}
		} else if code == 0xa7 && sid == session.peer.sid {
			return nil
		}
		if err := session.step(ctx); err != nil {
			return err
		}
	}
	return fmt.Errorf("ze sent no PADT for PPPoE session %d within %s (LCP terminated: %t; %s)", session.peer.sid, budget, session.terminated, session.radius.summary())
}
