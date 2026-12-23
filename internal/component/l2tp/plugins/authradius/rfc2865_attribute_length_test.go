// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- an attribute of a wrong length refuses the login
// Related: attribute_length.go -- refuseForAttributeLength

package l2tpauthradius

import (
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// loginAnsweredWith runs an original PAP login of a live session whose server
// answers an Access-Accept with attrs and a Framed-Pool. It answers the verdict
// and the profile the session then has.
func loginAnsweredWith(t *testing.T, attrs ...radius.Attr) (authCall, *l2tp.AuthMetadata) {
	t.Helper()
	pool := radius.Attr{Type: radius.AttrFramedPool, Value: radius.AttrString("accept")}
	a, resp, cleanup := setupAuthWithAttrs(t, []byte("secret"), radius.CodeAccessAccept, append([]radius.Attr{pool}, attrs...))
	defer cleanup()
	id := subscriber.SessionID(subscriber.AccessPPPoE, 7, 1)
	t.Cleanup(func() { l2tp.ClearSessionMetadata(id) })
	if result := a.handle(newLiveLogin(t, id).request, resp.respond); !result.Handled {
		t.Fatalf("the login was answered without the server: %+v", result)
	}
	return resp.waitOne(t), l2tp.LoadSessionMetadata(id)
}

// VALIDATES: each fixed-length attribute Ze reads from an Access-Accept refuses
// the login with one octet less and with one octet more. The warning names the
// attribute, the length it had and the change to make, and no profile is stored.
// With its own length the login is accepted with its profile.
// PREVENTS: a session with no time limit, or with another address than the
// server assigned, because its attribute was dropped in silence.
func TestAttributeOfAWrongLengthRefusesTheLogin(t *testing.T) {
	standard := func(number uint8) func(*testing.T, []byte) radius.Attr {
		return func(_ *testing.T, value []byte) radius.Attr { return radius.Attr{Type: number, Value: value} }
	}
	microsoft := func(number uint8) func(*testing.T, []byte) radius.Attr {
		return func(t *testing.T, value []byte) radius.Attr {
			t.Helper()
			return buildVSAAttr(t, radius.VendorMicrosoft, number, value)
		}
	}
	for _, tc := range []struct {
		name  string
		build func(*testing.T, []byte) radius.Attr
		value []byte
	}{
		{"Service-Type", standard(radius.AttrServiceType), []byte{0, 0, 0, 2}},
		{"Framed-Protocol", standard(radius.AttrFramedProtocol), []byte{0, 0, 0, 1}},
		{"Framed-IP-Address", standard(radius.AttrFramedIPAddress), []byte{198, 51, 100, 7}},
		{"Framed-IP-Netmask", standard(radius.AttrFramedIPNetmask), []byte{255, 255, 255, 255}},
		{"Framed-MTU", standard(radius.AttrFramedMTU), []byte{0, 0, 5, 120}},
		{"Session-Timeout", standard(radius.AttrSessionTimeout), []byte{0, 0, 14, 16}},
		{"Idle-Timeout", standard(radius.AttrIdleTimeout), []byte{0, 0, 2, 88}},
		{"Acct-Interim-Interval", standard(radius.AttrAcctInterimInterval), []byte{0, 0, 2, 88}},
		{"MS-Primary-DNS-Server", microsoft(radius.MSPrimaryDNSServer), []byte{198, 51, 100, 53}},
		{"MS-Secondary-DNS-Server", microsoft(radius.MSSecondaryDNSServer), []byte{198, 51, 100, 54}},
	} {
		for _, length := range []struct {
			name  string
			value []byte
			said  string
		}{
			{"3 octets", tc.value[:3], "with a value of 3 octets"},
			{"5 octets", append(slices.Clone(tc.value), 0), "with a value of 5 octets"},
		} {
			// RFC requirement: RFC2865-5-6 positive -- an Access-Accept in which one of ten attributes, each four octets long by its RFC, has a value of 3 or of 5 octets is treated as an Access-Reject: the PAP login is refused and no profile is stored (attribute_length.go refuseForAttributeLength).
			t.Run(tc.name+" "+length.name, func(t *testing.T) {
				report.ResetForTest()
				t.Cleanup(report.ResetForTest)
				logs := captureLogs(t, slog.LevelWarn)
				call, stored := loginAnsweredWith(t, tc.build(t, length.value))
				if call.accept {
					t.Fatal("the login was accepted")
				}
				if call.message != attributeLengthReply {
					t.Errorf("the subscriber was told %q, want %q", call.message, attributeLengthReply)
				}
				if stored != nil {
					t.Errorf("a refused login stored %+v", stored)
				}
				entries := report.Errors(0)
				if len(entries) != 1 {
					t.Fatalf("one refusal raised %d events, want one: %+v", len(entries), entries)
				}
				if entries[0].Code != codeDoctorRADIUSAttributeInvalid {
					t.Errorf("the event code is %q, want %q", entries[0].Code, codeDoctorRADIUSAttributeInvalid)
				}
				if !slices.Contains(diagnostic.EventCodes(), entries[0].Code) {
					t.Errorf("the code is not declared to recent-events: %s", entries[0].Code)
				}
				for _, want := range []string{codeDoctorRADIUSAttributeInvalid, tc.name + " (RFC", length.said, "on the RADIUS server, define " + tc.name, "alice"} {
					if !strings.Contains(logs.String(), want) {
						t.Errorf("the log does not say %q: %s", want, logs.String())
					}
				}
			})
		}
		// RFC requirement: RFC2865-5-6 negative -- the same Access-Accept with that attribute at 4 octets is not refused: the PAP login is accepted and a profile is stored (attribute_length.go refuseForAttributeLength).
		t.Run(tc.name+" 4 octets", func(t *testing.T) {
			call, stored := loginAnsweredWith(t, tc.build(t, tc.value))
			if !call.accept {
				t.Fatalf("the login was refused: %q", call.message)
			}
			if stored == nil {
				t.Fatal("the login stored no profile")
			}
		})
	}
}

// VALIDATES: a second instance of an attribute refuses the login too when only
// its length is wrong.
// PREVENTS: a check that reads the first instance alone, as FindAttr does.
func TestSecondAttributeOfAWrongLengthRefusesTheLogin(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	call, stored := loginAnsweredWith(t,
		radius.Attr{Type: radius.AttrSessionTimeout, Value: []byte{0, 0, 14, 16}},
		radius.Attr{Type: radius.AttrSessionTimeout, Value: []byte{0, 14, 16}},
	)
	if call.accept {
		t.Error("the login was accepted")
	}
	if stored != nil {
		t.Errorf("a refused login stored %+v", stored)
	}
}

// VALIDATES: a Framed-IPv6-Prefix, which Ze does not read, refuses the login when
// its length is one RFC 3162 Section 2.3 does not allow. The warning names the
// attribute, the length it had and the change to make, and no profile is stored.
// With a valid length the login is accepted with its profile.
// PREVENTS: a login accepted with an attribute of an invalid length because Ze has
// no use for the attribute.
//
// RFC requirement: RFC2865-5-6 positive -- an Access-Accept with a
// Framed-IPv6-Prefix of 1 or of 19 octets of value is treated as an Access-Reject:
// the PAP login is refused and no profile is stored (attribute_length.go
// refuseForAttributeLength).
// RFC requirement: RFC2865-5-6 negative -- the same Access-Accept with a
// Framed-IPv6-Prefix of 2 or of 18 octets is not refused: the PAP login is accepted
// and a profile is stored (attribute_length.go refuseForAttributeLength).
func TestFramedIPv6PrefixOfAWrongLengthRefusesTheLogin(t *testing.T) {
	prefix := []byte{0, 128, 0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1}
	for _, tc := range []struct {
		name  string
		value []byte
		said  string // empty when the login is accepted
	}{
		{"1 octet", []byte{0}, "with a value of 1 octets, and its RFC gives it 2 to 18"},
		{"2 octets", []byte{0, 0}, ""},
		{"18 octets", prefix, ""},
		{"19 octets", append(slices.Clone(prefix), 0), "with a value of 19 octets, and its RFC gives it 2 to 18"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			logs := captureLogs(t, slog.LevelWarn)
			call, stored := loginAnsweredWith(t, radius.Attr{Type: radius.AttrFramedIPv6Prefix, Value: tc.value})
			if tc.said == "" {
				if !call.accept {
					t.Fatalf("the login was refused: %q", call.message)
				}
				if stored == nil {
					t.Error("the login stored no profile")
				}
				return
			}
			if call.accept {
				t.Fatal("the login was accepted")
			}
			if call.message != attributeLengthReply {
				t.Errorf("the subscriber was told %q, want %q", call.message, attributeLengthReply)
			}
			if stored != nil {
				t.Errorf("a refused login stored %+v", stored)
			}
			entries := report.Errors(0)
			if len(entries) != 1 {
				t.Fatalf("one refusal raised %d events, want one: %+v", len(entries), entries)
			}
			if entries[0].Code != codeDoctorRADIUSAttributeInvalid {
				t.Errorf("the event code is %q, want %q", entries[0].Code, codeDoctorRADIUSAttributeInvalid)
			}
			for _, want := range []string{
				codeDoctorRADIUSAttributeInvalid, "Framed-IPv6-Prefix (RFC 3162 Section 2.3) " + tc.said, "alice",
				"on the RADIUS server, give Framed-IPv6-Prefix (RFC 3162 Section 2.3) a value of 2 to 18 octets, or remove it from the subscriber's profile",
			} {
				if !strings.Contains(logs.String(), want) {
					t.Errorf("the log does not say %q: %s", want, logs.String())
				}
			}
		})
	}
}

// VALIDATES: an attribute whose type Ze does not know never refuses a login,
// whatever its length, and neither does the number of a Microsoft attribute under
// another vendor.
// PREVENTS: a refusal over an attribute RFC 2865 Section 5 lets Ze ignore.
func TestUnreadAttributeOfAWrongLengthIsAccepted(t *testing.T) {
	const portLimit = 62 // RFC 2865 Section 5.42, four octets
	for name, attr := range map[string]radius.Attr{
		"Port-Limit":     {Type: portLimit, Value: []byte{0, 0, 1}},
		"another vendor": buildVSAAttr(t, radius.VendorCisco, radius.MSPrimaryDNSServer, []byte{198, 51, 100}),
	} {
		t.Run(name, func(t *testing.T) {
			call, stored := loginAnsweredWith(t, attr)
			if !call.accept {
				t.Fatalf("the login was refused: %q", call.message)
			}
			if stored == nil {
				t.Error("the login stored no profile")
			}
		})
	}
}
