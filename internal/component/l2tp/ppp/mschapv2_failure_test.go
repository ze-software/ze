// Related: mschapv2_failure.go -- ParseMSCHAPv2Failure, MSCHAPv2Failure.Message, AuthReplyMessage

package ppp

import (
	"bytes"
	"strings"
	"testing"
)

// VALIDATES: an MS-CHAPv2 refusal leaves with every field the peer parses,
// whatever the handler wrote, and formatting it twice changes nothing.
// PREVENTS: a Failure in plain text, which the peer cannot parse; a C= field
// that is missing or is not 32 digits; and a retry offered on a closing link.
func TestAuthReplyMessageFormatsAnMSCHAPv2Refusal(t *testing.T) {
	var (
		challenge = bytes.Repeat([]byte{0xAB}, mschapv2ChallengeValueLen)
		ours      = strings.Repeat("AB", mschapv2ChallengeValueLen)
		theirs    = strings.Repeat("0f", mschapv2ChallengeValueLen)
		plain     = func(text string) string { return "E=691 R=0 C=" + ours + " V=3 M=" + text }
	)
	request := EventAuthRequest{Method: AuthMethodMSCHAPv2, Challenge: challenge}
	for _, tc := range []struct{ name, message, want string }{
		{"display text", "RADIUS unreachable", plain("RADIUS unreachable")},
		{"no text", "", plain("")},
		{"complete", "E=648 R=0 C=" + theirs + " V=3 M=expired", "E=648 R=0 C=" + theirs + " V=3 M=expired"},
		{"retry and version", "E=691 R=1 C=" + theirs + " V=2 M=again", "E=691 R=0 C=" + theirs + " V=3 M=again"},
		{"code alone", "E=647", "E=647 R=0 C=" + ours + " V=3 M="},
		{"short challenge", "E=691 R=0 C=0f0f V=3 M=x", plain("x")},
		{"challenge not hexadecimal", "E=691 R=0 C=" + strings.Repeat("zz", 16) + " V=3 M=x", plain("x")},
		{"field names in the text", "E=649 R=0 M=see C=1 M=2", "E=649 R=0 C=" + ours + " V=3 M=see C=1 M=2"},
		{"code not a number", "E=denied M=x", plain("E=denied M=x")},
		{"code empty", "E= M=x", plain("E= M=x")},
		{"code over ten digits", "E=12345678901 M=x", plain("E=12345678901 M=x")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := AuthReplyMessage(request, false, tc.message)
			if got != tc.want {
				t.Fatalf("message %q, want %q", got, tc.want)
			}
			if again := AuthReplyMessage(request, false, got); again != got {
				t.Fatalf("formatted twice it became %q, want %q", again, got)
			}
		})
	}
}

// VALIDATES: an accept, and a refusal of any other method, keep their text.
// PREVENTS: MS-CHAPv2 fields in a PAP or CHAP reply, or in a Success message.
func TestAuthReplyMessageLeavesEveryOtherDecisionAlone(t *testing.T) {
	const text = "welcome"
	accepted := EventAuthRequest{Method: AuthMethodMSCHAPv2, Challenge: make([]byte, mschapv2ChallengeValueLen)}
	if got := AuthReplyMessage(accepted, true, text); got != text {
		t.Errorf("an accept became %q", got)
	}
	for _, method := range []AuthMethod{AuthMethodNone, AuthMethodPAP, AuthMethodCHAPMD5} {
		if got := AuthReplyMessage(EventAuthRequest{Method: method}, false, text); got != text {
			t.Errorf("%s: a refusal became %q", method, got)
		}
	}
}

// FuzzParseMSCHAPv2Failure feeds arbitrary server text into the parser.
//
// VALIDATES: whatever a server sends, the message Ze writes opens with a decimal
// code, offers no retry, and holds a C= field of exactly 32 hexadecimal digits.
// PREVENTS: server text that reaches a structured field of the Failure packet.
func FuzzParseMSCHAPv2Failure(f *testing.F) {
	f.Add("E=691 R=1 C=0F0F0F0F0F0F0F0F0F0F0F0F0F0F0F0F V=3 M=Access denied")
	f.Add("E=648 R=0")
	f.Add("E= C= M=")
	f.Add("denied")
	request := EventAuthRequest{Method: AuthMethodMSCHAPv2, Challenge: make([]byte, mschapv2ChallengeValueLen)}
	f.Fuzz(func(t *testing.T, message string) {
		got := AuthReplyMessage(request, false, message)
		fields, _, found := strings.Cut(got, " M=")
		if !found {
			t.Fatalf("%q has no M= field", got)
		}
		parts := strings.Split(fields, " ")
		if len(parts) != 4 {
			t.Fatalf("%q has %d fields before M=, want 4", got, len(parts))
		}
		code, isCode := strings.CutPrefix(parts[0], "E=")
		if !isCode {
			t.Fatalf("%q does not open with E=", got)
		}
		if len(code) < 1 || len(code) > mschapv2ErrorCodeMaxDigits {
			t.Fatalf("%q has an error code of %d octets, want 1 to %d", got, len(code), mschapv2ErrorCodeMaxDigits)
		}
		if strings.Trim(code, "0123456789") != "" {
			t.Fatalf("%q has an error code that is not decimal", got)
		}
		if parts[1] != "R=0" || parts[3] != "V=3" {
			t.Fatalf("%q does not state Ze's own R= and V=", got)
		}
		if value := strings.TrimPrefix(parts[2], "C="); !isMSCHAPv2ChallengeHex(value) {
			t.Fatalf("%q has no usable C= field", got)
		}
	})
}
