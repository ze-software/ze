// Design: docs/architecture/doctor-and-health-checks.md -- recent events: a login refused for PPP encryption
// Related: encryption_policy.go -- refuseForEncryption, reportEncryptionRefusal

package l2tpauthradius

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// encryptionPolicyAttr builds one MS-MPPE-Encryption-Policy attribute.
func encryptionPolicyAttr(t *testing.T, policy ...byte) radius.Attr {
	t.Helper()
	return buildVSAAttr(t, radius.VendorMicrosoft, radius.MSMPPEEncryptionPolicy, policy)
}

// vendorOctets builds one Vendor-Specific attribute from raw octets, so its
// sub-attributes can be malformed.
func vendorOctets(octets ...byte) radius.Attr {
	return radius.Attr{Type: radius.AttrVendorSpecific, Value: octets}
}

// VALIDATES: only a policy that requires encryption, a policy that Ze cannot
// read, or a Microsoft attribute that Ze cannot decode and that can hold one,
// refuses the login, wherever the packet holds it.
// PREVENTS: a profile that requires encryption served in clear text, and every
// login refused because a server sends Encryption-Allowed by default or because
// the attribute of another vendor is malformed.
func TestEncryptionPolicyDecidesTheLogin(t *testing.T) {
	allowed := encryptionPolicyAttr(t, 0, 0, 0, 1)
	required := encryptionPolicyAttr(t, 0, 0, 0, 2)
	// Vendor-Length 6 with two octets of the Policy field present.
	truncated := vendorOctets(0, 0, 1, 55, 7, 6, 0, 0)
	// A length octet of 0 in front of a policy that requires encryption.
	malformedFirst := vendorOctets(0, 0, 1, 55, 10, 0, 7, 6, 0, 0, 0, 2)
	for _, tc := range []struct {
		name  string
		attrs []radius.Attr
		want  encryptionRefusal
	}{
		{"no policy", nil, encryptionRefusal{}},
		{"allowed", []radius.Attr{allowed}, encryptionRefusal{}},
		{"required", []radius.Attr{required}, encryptionRequired},
		{"required after allowed", []radius.Attr{allowed, required}, encryptionRequired},
		{"required packed after allowed", []radius.Attr{packedVSAttr(allowed, required)}, encryptionRequired},
		{"three octets", []radius.Attr{encryptionPolicyAttr(t, 0, 0, 2)}, encryptionPolicyLength},
		{"no octets", []radius.Attr{encryptionPolicyAttr(t)}, encryptionPolicyLength},
		{"type 7 of another vendor", []radius.Attr{buildVSAAttr(t, radius.VendorCisco, radius.MSMPPEEncryptionPolicy, []byte{0, 0, 0, 2})}, encryptionRefusal{}},
		{"truncated", []radius.Attr{truncated}, microsoftAttributeUnreadable},
		{"required behind a malformed sub-attribute", []radius.Attr{malformedFirst}, microsoftAttributeUnreadable},
		{"Microsoft attribute with no sub-attribute", []radius.Attr{vendorOctets(0, 0, 1, 55)}, microsoftAttributeUnreadable},
		{"malformed attribute of another vendor", []radius.Attr{vendorOctets(0, 0, 0, 9, 7, 6, 0, 0)}, encryptionRefusal{}},
		{"required after a malformed attribute of another vendor", []radius.Attr{vendorOctets(0, 0, 0, 9, 7, 6, 0, 0), required}, encryptionRequired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, refused := refuseForEncryption(&radius.Packet{Attrs: tc.attrs})
			if got != tc.want {
				t.Fatalf("refusal %+v, want %+v", got, tc.want)
			}
			if refused != (tc.want != encryptionRefusal{}) {
				t.Fatalf("refused = %t with the refusal %+v", refused, got)
			}
		})
	}
}

// VALIDATES: an Access-Accept that requires encryption refuses the login,
// stores no session profile, logs the doctor code with the server-side fix,
// and raises one event under the subscriber.
// PREVENTS: the login accepted without encryption, and a key of the
// Access-Accept copied to the log or the event.
func TestAcceptRequiringEncryptionIsRefusedWithItsReason(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	var logs bytes.Buffer
	previous := logger()
	loggerPtr.Store(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { loggerPtr.Store(previous) })

	const sendKey = "SEND-KEY-MATERIAL"
	const msMPPESendKey = 16
	a, resp, cleanup := setupAuthWithAttrs(t, []byte("secret"), radius.CodeAccessAccept, []radius.Attr{
		{Type: radius.AttrFramedPool, Value: radius.AttrString("pool1")},
		packedVSAttr(
			buildVSAAttr(t, radius.VendorMicrosoft, msMPPESendKey, []byte(sendKey)),
			encryptionPolicyAttr(t, 0, 0, 0, 2)),
	})
	defer cleanup()
	id := subscriber.SessionID(subscriber.AccessL2TP, uint64(1), 71)
	t.Cleanup(func() { l2tp.ClearSessionMetadata(id) })

	result := a.handle(ppp.EventAuthRequest{
		SubscriberID: id, TunnelID: 1, SessionID: 71,
		Method: ppp.AuthMethodPAP, Username: "alice", Response: []byte("pap-password"),
	}, resp.respond)
	if !result.Handled {
		t.Fatalf("the login was answered without the server: %+v", result)
	}
	call := resp.waitOne(t)
	if call.accept {
		t.Fatal("a profile that requires encryption was accepted without it")
	}
	if call.message != encryptionRequired.reply {
		t.Errorf("the subscriber was told %q, want %q", call.message, encryptionRequired.reply)
	}
	if meta := l2tp.LoadSessionMetadata(id); meta != nil {
		t.Errorf("a refused login stored the profile %+v", meta)
	}

	var warning map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &warning); err != nil {
		t.Fatalf("decode the one warning line: %v\n%s", err, logs.Bytes())
	}
	if warning["code"] != codeDoctorRADIUSEncryptionRequired {
		t.Errorf("the warning carries code %v, want %s", warning["code"], codeDoctorRADIUSEncryptionRequired)
	}
	if warning["subscriber"] != "alice" || warning["fix"] != encryptionRequired.fix {
		t.Errorf("the warning lost its subscriber or its fix: %v", warning)
	}
	entries := report.Errors(0)
	if len(entries) != 1 {
		t.Fatalf("one refusal retained %d events, want one: %+v", len(entries), entries)
	}
	entry := entries[0]
	if entry.Source != Name || entry.Code != codeDoctorRADIUSEncryptionRequired || entry.Subject != "alice" {
		t.Errorf("the event lost its source, code or subscriber: %+v", entry)
	}
	if entry.Fix != encryptionRequired.fix {
		t.Errorf("the event fix is %q, want %q", entry.Fix, encryptionRequired.fix)
	}
	diagnostic.RegisterBuiltinCodes()
	if diagnostic.Lookup(entry.Code) == nil || !slices.Contains(diagnostic.EventCodes(), entry.Code) {
		t.Errorf("the code is not described and declared to recent-events: %s", entry.Code)
	}
	for _, secret := range []string{sendKey, "pap-password"} {
		if strings.Contains(logs.String(), secret) || strings.Contains(entry.Message, secret) {
			t.Errorf("%q reached the log or the event", secret)
		}
	}
}

// VALIDATES: Encryption-Allowed leaves the login accepted.
// PREVENTS: the refusal reaching every subscriber of a server that sends 1.
func TestAcceptAllowingEncryptionIsAccepted(t *testing.T) {
	a, resp, cleanup := setupAuthWithAttrs(t, []byte("secret"), radius.CodeAccessAccept,
		[]radius.Attr{encryptionPolicyAttr(t, 0, 0, 0, 1)})
	defer cleanup()
	a.handle(ppp.EventAuthRequest{
		SubscriberID: subscriber.SessionID(subscriber.AccessL2TP, uint64(1), 72), TunnelID: 1, SessionID: 72,
		Method: ppp.AuthMethodPAP, Username: "alice", Response: []byte("pap-password"),
	}, resp.respond)
	if call := resp.waitOne(t); !call.accept {
		t.Fatalf("Encryption-Allowed was refused: %q", call.message)
	}
}

// VALIDATES: the refusal reaches a CHAP-MD5 and an MS-CHAPv2 login, for a
// policy that requires encryption and for a Microsoft attribute Ze cannot
// decode, and each reason has its own subscriber text and its own fix.
// PREVENTS: a refusal that only PAP logins meet, and an operator told to remove
// a policy when the fault is a malformed attribute.
func TestEncryptionRefusalReachesTheChallengeMethods(t *testing.T) {
	const ident = 7
	// Without the refusal, this attribute lets the MS-CHAPv2 login be accepted.
	success := buildVSAAttr(t, radius.VendorMicrosoft, radius.MSCHAP2Success,
		mschap2SuccessAttr(ident, "0123456789ABCDEF0123456789ABCDEF01234567"))
	for _, method := range []struct {
		name     string
		method   ppp.AuthMethod
		response []byte
	}{
		{"chap-md5", ppp.AuthMethodCHAPMD5, make([]byte, 16)},
		{"mschapv2", ppp.AuthMethodMSCHAPv2, make([]byte, 40)},
	} {
		for _, reason := range []struct {
			name string
			attr radius.Attr
			want encryptionRefusal
		}{
			{"required", encryptionPolicyAttr(t, 0, 0, 0, 2), encryptionRequired},
			{"undecodable", vendorOctets(0, 0, 1, 55, 7, 6, 0, 0), microsoftAttributeUnreadable},
		} {
			t.Run(method.name+" "+reason.name, func(t *testing.T) {
				report.ResetForTest()
				t.Cleanup(report.ResetForTest)
				a, resp, cleanup := setupAuthWithAttrs(t, []byte("secret"), radius.CodeAccessAccept,
					[]radius.Attr{success, reason.attr})
				defer cleanup()
				a.handle(ppp.EventAuthRequest{
					SubscriberID: subscriber.SessionID(subscriber.AccessL2TP, uint64(1), 73), TunnelID: 1, SessionID: 73,
					Method: method.method, Identifier: ident, Username: "alice",
					Challenge: make([]byte, 16), Response: method.response,
				}, resp.respond)
				call := resp.waitOne(t)
				if call.accept {
					t.Fatal("the login was accepted")
				}
				if call.message != reason.want.reply {
					t.Errorf("the subscriber was told %q, want %q", call.message, reason.want.reply)
				}
				entries := report.Errors(0)
				if len(entries) != 1 {
					t.Fatalf("one refusal retained %d events, want one: %+v", len(entries), entries)
				}
				if entries[0].Fix != reason.want.fix {
					t.Errorf("the event fix is %q, want %q", entries[0].Fix, reason.want.fix)
				}
			})
		}
	}
}
