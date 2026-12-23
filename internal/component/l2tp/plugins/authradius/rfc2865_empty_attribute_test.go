// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- an attribute of a wrong length refuses the login
// Related: attribute_length.go -- refuseForAttributeLength
// Related: rfc2865_attribute_length_test.go -- the attributes of a fixed length

package l2tpauthradius

import (
	"encoding/binary"
	"log/slog"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// serveRawAccept answers every Access-Request on conn with a signed
// Access-Accept that carries a Framed-Pool and then the attribute number with
// value. Packet.EncodeTo omits an attribute with no value, so the last one is
// written here. It returns when conn is closed.
func serveRawAccept(conn *net.UDPConn, key []byte, number uint8, value []byte) {
	request := make([]byte, radius.MaxPacketLen)
	for {
		n, from, err := conn.ReadFromUDP(request)
		if err != nil {
			return
		}
		if n < radius.MinPacketLen {
			continue
		}
		buf := make([]byte, radius.MaxPacketLen)
		length, err := (&radius.Packet{
			Code: radius.CodeAccessAccept, Identifier: request[1],
			Attrs: []radius.Attr{{Type: radius.AttrFramedPool, Value: radius.AttrString("accept")}},
		}).EncodeTo(buf, 0)
		if err != nil {
			return
		}
		answer := buf[:length:length]
		answer = append(answer, number, uint8(2+len(value)))
		answer = append(answer, value...)
		binary.BigEndian.PutUint16(answer[2:4], uint16(len(answer)))
		var requestAuth [radius.AuthenticatorLen]byte
		copy(requestAuth[:], request[4:])
		answer = signAccessAnswer(answer, requestAuth, key)
		auth := radius.ResponseAuthenticator(radius.CodeAccessAccept, request[1], uint16(len(answer)), requestAuth, answer[radius.HeaderLen:], key)
		copy(answer[4:], auth[:])
		if _, err := conn.WriteToUDP(answer, from); err != nil {
			return
		}
	}
}

// loginAnsweredRaw runs an original PAP login of a live session against
// serveRawAccept. It answers the verdict and the profile the session then has.
func loginAnsweredRaw(t *testing.T, number uint8, value []byte) (authCall, *l2tp.AuthMetadata) {
	t.Helper()
	key := []byte("secret")
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	go func() {
		defer close(served)
		serveRawAccept(conn, key, number, value)
	}()
	t.Cleanup(func() {
		_ = conn.Close()
		<-served
	})
	address := conn.LocalAddr().String()
	client, err := radius.NewClient(radius.ClientConfig{
		Servers: []radius.Server{{Address: address, SharedKey: key}}, Timeout: 5 * time.Second, Retries: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	a, resp := newRADIUSAuth(), newFakeResponder()
	a.swapClient(client, "test-nas", address, nil, "")
	id := subscriber.SessionID(subscriber.AccessPPPoE, 7, 1)
	t.Cleanup(func() { l2tp.ClearSessionMetadata(id) })
	if result := a.handle(newLiveLogin(t, id).request, resp.respond); !result.Handled {
		t.Fatalf("the login was answered without the server: %+v", result)
	}
	return resp.waitOne(t), l2tp.LoadSessionMetadata(id)
}

// VALIDATES: an attribute Ze reads whose RFC gives it one octet of value or more
// refuses the login when it has none. The warning names the attribute, the fault
// and the change to make, and no profile is stored. With one octet the login is
// accepted with its profile.
// PREVENTS: a subscriber served without the filter, pool, route or accounting
// Class of its profile, because an empty attribute was dropped in silence.
func TestEmptyAttributeRefusesTheLogin(t *testing.T) {
	for _, tc := range []struct {
		name   string
		number uint8
	}{
		{"Filter-Id (RFC 2865 Section 5.11)", radius.AttrFilterID},
		{"Framed-Route (RFC 2865 Section 5.22)", radius.AttrFramedRoute},
		{"Class (RFC 2865 Section 5.25)", radius.AttrClass},
		{"Framed-Pool (RFC 2869 Section 5.18)", radius.AttrFramedPool},
		{"Framed-IPv6-Route (RFC 3162 Section 2.5)", radius.AttrFramedIPv6Route},
	} {
		t.Run(tc.name+" empty", func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			logs := captureLogs(t, slog.LevelWarn)
			call, stored := loginAnsweredRaw(t, tc.number, nil)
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
			for _, want := range []string{tc.name + " with no value", "on the RADIUS server, give " + tc.name, "alice"} {
				if !strings.Contains(logs.String(), want) {
					t.Errorf("the log does not say %q: %s", want, logs.String())
				}
			}
		})
		t.Run(tc.name+" one octet", func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			call, stored := loginAnsweredRaw(t, tc.number, []byte("x"))
			if !call.accept {
				t.Fatalf("the login was refused: %q", call.message)
			}
			if stored == nil {
				t.Fatal("the login stored no profile")
			}
		})
	}
}

// VALIDATES: a Vendor-Specific attribute too short to hold a vendor number and
// one octet refuses the login, whoever the vendor is, and names the length and
// the change to make. No profile is stored. With one octet after the vendor
// number the login is accepted.
// PREVENTS: a login accepted with an attribute whose length is invalid because no
// sub-attribute could be read out of it.
func TestShortVendorSpecificRefusesTheLogin(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value []byte
		said  string
	}{
		{"empty", nil, "with a value of 0 octets"},
		{"3 octets", []byte{0, 0, 0}, "with a value of 3 octets"},
		{"4 octets, a vendor number alone", []byte{0, 0, 0, 9}, "with a value of 4 octets"},
	} {
		// RFC requirement: RFC2865-5-6 positive -- an Access-Accept with a Vendor-Specific attribute of 0, 3 or 4 octets of value, where Section 5.26 gives at least 5, is treated as an Access-Reject: the PAP login is refused and no profile is stored (attribute_length.go refuseForAttributeLength).
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			logs := captureLogs(t, slog.LevelWarn)
			call, stored := loginAnsweredRaw(t, radius.AttrVendorSpecific, tc.value)
			if call.accept {
				t.Fatal("the login was accepted")
			}
			if call.message != attributeLengthReply {
				t.Errorf("the subscriber was told %q, want %q", call.message, attributeLengthReply)
			}
			if stored != nil {
				t.Errorf("a refused login stored %+v", stored)
			}
			for _, want := range []string{codeDoctorRADIUSAttributeInvalid, tc.said, "on the RADIUS server, give Vendor-Specific", "alice"} {
				if !strings.Contains(logs.String(), want) {
					t.Errorf("the log does not say %q: %s", want, logs.String())
				}
			}
		})
	}
	// RFC requirement: RFC2865-5-6 negative -- the same Access-Accept with 5 octets of Vendor-Specific value is not refused: the PAP login is accepted and a profile is stored (attribute_length.go refuseForAttributeLength).
	t.Run("5 octets", func(t *testing.T) {
		call, stored := loginAnsweredRaw(t, radius.AttrVendorSpecific, []byte{0, 0, 0, 9, 1})
		if !call.accept {
			t.Fatalf("the login was refused: %q", call.message)
		}
		if stored == nil {
			t.Fatal("the login stored no profile")
		}
	})
}
