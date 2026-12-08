// Design: docs/architecture/testing/interop.md -- bgp-as-migration-local-as checks ze's WARN for a refused OPEN.
// Related: check_engine.go -- opZeOpenRefusedWarn runs requireZeWarnsOpenRefused.
// Related: checkers.go -- the bgp-as-migration-local-as operation that asks for it.
// Related: ../../../component/bgp/reactor/session_handlers.go -- logNotificationReceived, the line's producer.
package bgp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// badPeerASRefusalCodes is the code and subcode of the NOTIFICATION FRR sends
// to refuse ze's first OPEN in bgp-as-migration-local-as, as
// Session.logNotificationReceived writes them: the NOTIFICATION code under
// notify-code, then the line's doctor code under code
// (codeDoctorBGPNotificationReceived), then the subcode. RFC 4271 Section 6.2
// names it OPEN Message Error (2) / Bad Peer AS (2), and FRR 10.7.1
// bgp_open_receive (bgpd/bgp_packet.c) sends it when the OPEN's My Autonomous
// System differs from the neighbor's remote-as: frr.conf expects 65002, and
// ze's first OPEN under `migration 65002` carries its global AS 65001.
const badPeerASRefusalCodes = `notify-code="OPEN Message Error" notify-code-number=2 code=doctor-bgp-notification-received subcode="Bad Peer AS" subcode-number=2`

// openRefusedWarnTimeout bounds the wait for the WARN line when the operation
// names no timeout of its own.
const openRefusedWarnTimeout = 60 * time.Second

// openRefusedWarnLine reports whether line is the WARN Session.logNotificationReceived
// writes for a NOTIFICATION that refused ze's OPEN: the peer attribute peerAttr
// ("peer=<address> "), the FSM state OPENSENT or OPENCONFIRM (ze sent its OPEN
// and the session never reached Established), and codes, the exact code and
// subcode attributes the refusal carries (badPeerASRefusalCodes). A line naming
// any other state is a NOTIFICATION on a session that came up, which does not
// prove an operator sees why an OPEN was refused.
func openRefusedWarnLine(line, peerAttr, codes string) bool {
	if !strings.Contains(line, `level=WARN msg="notification received"`) {
		return false
	}
	if !strings.Contains(line, peerAttr) {
		return false
	}
	if !strings.Contains(line, codes) {
		return false
	}
	return strings.Contains(line, " state=OPENSENT ") || strings.Contains(line, " state=OPENCONFIRM ")
}

// requireZeWarnsOpenRefused requires ze's log to carry the one WARN line a
// received NOTIFICATION leaves (Session.logNotificationReceived): the refusal
// codes names from peerAddress, received in OpenSent or OpenConfirm, with code
// and subcode numbers, at ze's default log level. Before that line existed the
// refusal reached only `show bgp peer` and the counters, so an operator reading
// the log saw a session that never came up and nothing saying why.
//
// The log line is the proof, not `show bgp peer`'s last-notification: that
// record keeps only the latest NOTIFICATION (Peer.recordNotification), so any
// NOTIFICATION exchanged after the refusal, on the way to the migrated
// session, replaces it, and nothing guarantees a poll lands between the two.
// The WARN line stays in the log whatever follows it.
func requireZeWarnsOpenRefused(ctx context.Context, lab interoplab.CheckerLab, peerAddress, codes string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = openRefusedWarnTimeout
	}
	var text textbuf.Buffer
	peerAttr := text.Str("peer=").Str(peerAddress).Str(" ").String()
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    2 * time.Second,
		Description: "ze's WARN line for the NOTIFICATION refusing its OPEN",
	}, func(probeCtx context.Context) (string, error) {
		result, logErr := lab.Logs(probeCtx, "ze", 400)
		if logErr != nil {
			return "", logErr
		}
		if !result.Available {
			return "", errors.New("ze's container log is unavailable")
		}
		return result.Text, nil
	}, func(output string) bool {
		for line := range strings.SplitSeq(output, "\n") {
			if openRefusedWarnLine(line, peerAttr, codes) {
				return true
			}
		}
		return false
	})
	if err != nil {
		return fmt.Errorf("ze's log carries no WARN `notification received` line for peer %s "+
			"naming state OPENSENT or OPENCONFIRM and %s: %w", peerAddress, codes, err)
	}
	return nil
}
