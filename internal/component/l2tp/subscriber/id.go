// Design: docs/architecture/l2tp/subscriber-session-model.md -- canonical subscriber identity
// Related: session.go -- subscriber snapshot and access namespace

package subscriber

import (
	"errors"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/subscriberid"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// SessionID names a subscriber within its access namespace. Transports MUST
// supply their full identifier before any narrowing to the PPP driver's key.
// The result is opaque to PPP and is the same key used by Session.ID.
func SessionID(access AccessType, transportID uint64, sessionID uint16) string {
	var buf textbuf.Buffer
	return buf.Str(string(access)).Byte('-').Uint(transportID).Byte('-').Uint16(sessionID).String()
}

// ParseID admits a canonical subscriber ID that arrived across a process
// boundary, and answers the access type it names. It admits only the IDs the
// transports issue: an L2TP ID is the text of the session's packed Birth
// (subscriberid.ParseL2TPBirth), and a PPPoE ID is exactly what SessionID
// builds from the access ifindex and the PPPoE session ID. Every other
// spelling is refused, the numeric "l2tp-<tunnel>-<session>" form included:
// no transport issues it, so it could only name a session by reusable labels.
// Callers that hold an ID a transport issued in this process MUST NOT re-parse it.
func ParseID(id string) (AccessType, error) {
	if strings.HasPrefix(id, string(AccessL2TP)+"-") {
		if _, err := subscriberid.ParseL2TPBirth(id); err != nil {
			return "", err
		}
		return AccessL2TP, nil
	}
	if strings.HasPrefix(id, string(AccessPPPoE)+"-") {
		if err := parsePPPoEID(id); err != nil {
			return "", err
		}
		return AccessPPPoE, nil
	}
	return "", errors.New("subscriber: ID names no access type Ze issues")
}

// parsePPPoEID admits id only when SessionID rebuilds it octet for octet from
// the two numbers it carries, so a leading zero, a sign or an overflow is refused.
func parsePPPoEID(id string) error {
	numbers := id[len(AccessPPPoE)+1:]
	ifindexText, sessionText, found := strings.Cut(numbers, "-")
	if !found {
		return errors.New("subscriber: PPPoE ID lacks its session ID")
	}
	ifindex, err := strconv.ParseUint(ifindexText, 10, 64)
	if err != nil {
		return errors.New("subscriber: PPPoE ID access ifindex is not a decimal number")
	}
	sessionID, err := strconv.ParseUint(sessionText, 10, 16)
	if err != nil {
		return errors.New("subscriber: PPPoE ID session ID is not a 16-bit decimal number")
	}
	if SessionID(AccessPPPoE, ifindex, uint16(sessionID)) != id {
		return errors.New("subscriber: PPPoE ID is not in canonical form")
	}
	return nil
}
