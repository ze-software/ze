// Design: docs/research/l2tpv2-ze-integration.md -- MS-CHAPv2 Failure message fields
// RFC: standards/rfc/short/rfc2759.md -- Failure Packet (Section 6)
// Related: mschapv2.go -- runMSCHAPv2AuthPhase writes the message on the wire
// Related: auth_events.go -- EventAuthRequest names the method and the challenge

package ppp

import (
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// mschapv2ErrorCodeMaxDigits is the width of the E= field. RFC 2759 Section 6:
// "The "eeeeeeeeee" is the ASCII representation of a decimal error code (need
// not be 10 digits)".
const mschapv2ErrorCodeMaxDigits = 10

// MSCHAPv2Failure is what an MS-CHAPv2 Failure message tells the peer. The
// remaining fields of the message are Ze's own (Message).
type MSCHAPv2Failure struct {
	// Code is the E= error code, such as 691 (ERROR_AUTHENTICATION_FAILURE).
	Code uint64
	// Text is the M= human-readable text. It can be empty.
	Text string
	// challenge is the C= field as read: 32 hexadecimal digits, or empty when
	// the message carried none a peer could use.
	challenge string
}

// ParseMSCHAPv2Failure reads a message in the RFC 2759 Section 6 form:
//
//	"E=eeeeeeeeee R=r C=cccccccccccccccccccccccccccccccc V=vvvvvvvvvv M=<msg>"
//
// It answers false for text that does not open with an E= field of one to ten
// decimal digits: that text is display text. Every other field is optional
// here, because Message writes the ones that are missing. A C= value that is
// not 32 hexadecimal digits is dropped for the same reason. R= and V= are not
// kept: Message states what Ze supports, whatever the author of the message
// supports.
func ParseMSCHAPv2Failure(message string) (MSCHAPv2Failure, bool) {
	fields, text, _ := strings.Cut(message, " M=")
	digits, rest, _ := strings.Cut(fields, " ")
	digits, found := strings.CutPrefix(digits, "E=")
	if !found {
		return MSCHAPv2Failure{}, false
	}
	if len(digits) > mschapv2ErrorCodeMaxDigits {
		return MSCHAPv2Failure{}, false
	}
	code, err := strconv.ParseUint(digits, 10, 64)
	if err != nil {
		return MSCHAPv2Failure{}, false
	}
	failure := MSCHAPv2Failure{Code: code, Text: text}
	for field := range strings.FieldsSeq(rest) {
		if value, ok := strings.CutPrefix(field, "C="); ok && isMSCHAPv2ChallengeHex(value) {
			failure.challenge = value
		}
	}
	return failure, true
}

// isMSCHAPv2ChallengeHex reports whether value is a whole C= field.
//
// RFC 2759 Section 6: "This field MUST be exactly 32 octets long and MUST be
// present."
func isMSCHAPv2ChallengeHex(value string) bool {
	if len(value) != 2*mschapv2ChallengeValueLen {
		return false
	}
	_, err := hex.DecodeString(value)
	// refuse-by-default: guards ParseMSCHAPv2Failure -- false says the text is no challenge, and the caller then sends one of its own.
	return err == nil
}

// Message formats the failure as the Message field of an MS-CHAPv2 Failure.
// challenge is the Authenticator Challenge the exchange sent, which fills C=
// when the parsed message had no usable one. The caller MUST pass the 16 octets
// of EventAuthRequest.Challenge; any other length panics with "BUG:".
//
// RFC 2759 Section 6: "There is, however, formatted text stored in the
// Message field which, contrary to the standard CHAP rules, does affect the
// operation of the protocol."
//
//	"E=eeeeeeeeee R=r C=cccccccccccccccccccccccccccccccc V=vvvvvvvvvv M=<msg>"
//
// R is always 0: Ze offers no retry, because the refusal closes the link (RFC
// 1661 Section 3.5). A server that sends R=1 would otherwise make the peer
// answer on a link that is gone. RFC 2759 Section 6: "This field MUST be
// exactly 32 octets long and MUST be present."; Ze writes C= in the upper case
// hexadecimal Section 5 uses. RFC 2759 Section 6: "For MS-CHAP-V2, this value
// SHOULD always be 3.", which is V=.
func (f MSCHAPv2Failure) Message(challenge []byte) string {
	if len(challenge) != mschapv2ChallengeValueLen {
		panic("BUG: MSCHAPv2Failure.Message: challenge is not the 16-octet Authenticator Challenge")
	}
	field := f.challenge
	if field == "" {
		field = strings.ToUpper(hex.EncodeToString(challenge))
	}
	var tb textbuf.Buffer
	tb.Str("E=").Uint(f.Code).Str(" R=0 C=").Str(field)
	tb.Str(" V=").Int(mschapv2PasswordChangeVersion).Str(" M=").Str(f.Text)
	return tb.String()
}

// AuthReplyMessage answers the message Driver.AuthResponse carries for one
// authentication decision. The transports' auth drains pass every handler's
// decision through it, so a handler can refuse a login in plain text whatever
// the method is.
//
// Only an MS-CHAPv2 refusal changes: RFC 2759 Section 6 gives its message a
// form the peer parses (MSCHAPv2Failure.Message). A message already in that form
// keeps its error code, challenge and text. Any other text becomes the M= of a
// 691 ERROR_AUTHENTICATION_FAILURE over the challenge this exchange sent.
func AuthReplyMessage(request EventAuthRequest, accept bool, message string) string {
	if accept {
		return message
	}
	if request.Method != AuthMethodMSCHAPv2 {
		return message
	}
	if failure, ok := ParseMSCHAPv2Failure(message); ok {
		return failure.Message(request.Challenge)
	}
	return mschapv2RefusalMessage(request.Challenge, message)
}
