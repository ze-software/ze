//go:build linux

// Design: docs/architecture/l2tp/bng-5-pppoe.md -- operator PPPoE session teardown
// Related: pppoe_radius_lifecycle_scenarios_linux.go -- shared PADT and Accounting-Stop helpers
// Related: register_pppoe_radius_lifecycle_linux.go -- registers pppoe/clear-session

package fixture

import (
	"context"
	"fmt"
	"os"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// pppoeClearSession asks: does `clear pppoe session id <sid>` end a live
// PPPoE session through the PADT teardown path, remove it from `show pppoe
// session`, and close RADIUS accounting with an Accounting-Stop carrying Admin
// Reset?
func pppoeClearSession(ctx context.Context, plugin *sdk.Plugin, session *pppoeLifecycleSession, _ pppoeRadiusArgs) error {
	acctSessionID, err := pppoeStartedAcctSessionID(ctx, session)
	if err != nil {
		return err
	}
	session.ending = true
	var clearOut struct {
		Action    string `json:"action"`
		SessionID int    `json:"session-id"`
		Interface string `json:"interface"`
		Status    string `json:"status"`
		Cause     uint32 `json:"cause"`
		Reason    string `json:"reason"`
	}
	var cmdBuf textbuf.Buffer
	cmd := cmdBuf.Str("clear pppoe session id ").Uint(uint64(session.peer.sid)).
		Str(" interface veth-bng cause ").Uint(uint64(pppoeCauseAdminReset)).
		Str(" reason operator-clear").String()
	status, err := Dispatch(ctx, plugin, cmd, &clearOut)
	if err != nil {
		return fmt.Errorf("dispatch %q: %w", cmd, err)
	}
	if status != statusDone {
		return fmt.Errorf("clear command %q returned status %s", cmd, status)
	}
	if clearOut.Action != "pppoe-session-teardown" {
		return fmt.Errorf("unexpected clear action %q for session %d: %+v", clearOut.Action, session.peer.sid, clearOut)
	}
	if clearOut.Status != directionSent {
		return fmt.Errorf("unexpected clear status %q for session %d: %+v", clearOut.Status, session.peer.sid, clearOut)
	}
	if clearOut.SessionID != int(session.peer.sid) {
		return fmt.Errorf("clear response named session-id %d, want %d", clearOut.SessionID, session.peer.sid)
	}
	if clearOut.Cause != pppoeCauseAdminReset {
		return fmt.Errorf("clear response named cause %d, want %d", clearOut.Cause, pppoeCauseAdminReset)
	}
	if err := session.waitPADT(ctx, pppoeAcctStopBudget); err != nil {
		return err
	}
	stops, err := session.waitAccounting(ctx, pppoeAcctStop, pppoeAcctStopBudget, "Accounting-Stop")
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
		return fmt.Errorf("after clear pppoe session: %w", err)
	}
	_, err = fmt.Fprintln(os.Stderr, "OK: clear pppoe session id ended the live PPPoE session with a PADT, cleared show pppoe session, and closed accounting with Admin Reset")
	return err
}
