// Related: handler.go -- rejectMessage, extractMSCHAPError

package l2tpauthradius

import (
	"bytes"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/radius"
)

// VALIDATES: an Access-Reject of an MS-CHAPv2 login is answered with the
// server's MS-CHAP-Error code, challenge and text, in the complete field set
// with no retry offered, and without one with the plain text the auth drain
// formats. Every other method keeps the plain text.
// PREVENTS: a subscriber who cannot tell an expired password from a wrong one,
// a peer told to retry on a link Ze closes, and MS-CHAPv2 fields shown to a PAP
// subscriber.
func TestRejectMessageCarriesTheServerError(t *testing.T) {
	var (
		challenge = bytes.Repeat([]byte{0xAB}, 16)
		ours      = strings.Repeat("AB", 16)
		theirs    = strings.Repeat("0f", 16)
	)
	chapError := func(text string) radius.Attr {
		return buildVSAAttr(t, radius.VendorMicrosoft, radius.MSCHAPError, append([]byte{7}, text...))
	}
	reply := radius.Attr{Type: radius.AttrReplyMessage, Value: radius.AttrString("ask the help desk")}

	for _, tc := range []struct {
		name   string
		method ppp.AuthMethod
		attrs  []radius.Attr
		want   string
	}{
		{"every field", ppp.AuthMethodMSCHAPv2,
			[]radius.Attr{reply, chapError("E=648 R=1 C=" + theirs + " V=3 M=Password expired")},
			"E=648 R=0 C=" + theirs + " V=3 M=Password expired"},
		{"no challenge", ppp.AuthMethodMSCHAPv2,
			[]radius.Attr{chapError("E=647 R=0 V=3 M=Disabled")},
			"E=647 R=0 C=" + ours + " V=3 M=Disabled"},
		{"no text", ppp.AuthMethodMSCHAPv2,
			[]radius.Attr{reply, chapError("E=691 R=1")},
			"E=691 R=0 C=" + ours + " V=3 M=ask the help desk"},
		{"packed after another", ppp.AuthMethodMSCHAPv2,
			[]radius.Attr{packedVSAttr(buildVSAAttr(t, radius.VendorMicrosoft, 10, []byte("\x07EXAMPLE")), chapError("E=649 R=0 M=No dial-in"))},
			"E=649 R=0 C=" + ours + " V=3 M=No dial-in"},
		{"unreadable error", ppp.AuthMethodMSCHAPv2, []radius.Attr{reply, chapError("denied")}, "ask the help desk"},
		{"ident alone", ppp.AuthMethodMSCHAPv2, []radius.Attr{chapError("")}, "RADIUS rejected"},
		{"no error", ppp.AuthMethodMSCHAPv2, nil, "RADIUS rejected"},
		{"pap", ppp.AuthMethodPAP, []radius.Attr{reply, chapError("E=648 R=1 M=Password expired")}, "ask the help desk"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := rejectMessage(&radius.Packet{Code: radius.CodeAccessReject, Attrs: tc.attrs},
				ppp.EventAuthRequest{Method: tc.method, Challenge: challenge})
			if got != tc.want {
				t.Fatalf("message %q, want %q", got, tc.want)
			}
		})
	}
}

// VALIDATES: the server's MS-CHAP-Error reaches the PPP session's answer.
// PREVENTS: rejectMessage being right and unused by the login path.
func TestMSCHAPv2RejectAnswersWithTheServerError(t *testing.T) {
	a, resp, cleanup := setupAuthWithAttrs(t, []byte("secret"), radius.CodeAccessReject, []radius.Attr{
		buildVSAAttr(t, radius.VendorMicrosoft, radius.MSCHAPError, []byte("\x07E=648 R=1 V=3 M=Password expired")),
	})
	defer cleanup()
	a.handle(ppp.EventAuthRequest{
		SubscriberID: subscriber.SessionID(subscriber.AccessL2TP, uint64(1), 73), TunnelID: 1, SessionID: 73,
		Method: ppp.AuthMethodMSCHAPv2, Username: "alice", Identifier: 7,
		Challenge: bytes.Repeat([]byte{0xAB}, 16), Response: bytes.Repeat([]byte{0xCD}, 40),
	}, resp.respond)
	call := resp.waitOne(t)
	if call.accept {
		t.Fatal("an Access-Reject was accepted")
	}
	if want := "E=648 R=0 C=" + strings.Repeat("AB", 16) + " V=3 M=Password expired"; call.message != want {
		t.Fatalf("message %q, want %q", call.message, want)
	}
}
