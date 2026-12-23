// Design: docs/architecture/aaa-tacacs.md -- an answer with an empty attribute rejects the login
// Related: empty_attribute.go -- refusesAttributeLength
// Related: rfc2865_authenticator_test.go -- newReplyServer, which writes an attribute with no value

package radius

import (
	"bytes"
	"log/slog"
	"net"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/eap"
	"github.com/ze-software/ze/internal/core/report"
)

// requireEmptyAttributeReported checks the one warning and the one event of
// alice's refused login. Both name the attribute and the change to make.
func requireEmptyAttributeReported(t *testing.T, capture *radiusLogCapture, attribute string) {
	t.Helper()
	warns := capture.warns()
	require.Len(t, warns, 1)
	assert.Contains(t, warns[0].Message, attribute+" with no value")
	code, _ := radiusRecordAttr(&warns[0], "code")
	assert.Equal(t, doctorCodeAdminAttributeInvalid, code)
	assert.Contains(t, diagnostic.EventCodes(), code, "no check declares the code")
	fix, _ := radiusRecordAttr(&warns[0], "fix")
	assert.Contains(t, fix, "on the RADIUS server, give "+attribute)

	events := report.Errors(0)
	require.Len(t, events, 1)
	assert.Equal(t, doctorCodeAdminAttributeInvalid, events[0].Code)
	assert.Equal(t, "alice", events[0].Subject)
	assert.Contains(t, events[0].Message, attribute)
	assert.Equal(t, fix, events[0].Fix)
}

// VALIDATES: an Access-Accept with an empty Filter-Id rejects the login for each
// auth-method, beside a valid Filter-Id and with a default profile. The warning
// and the event name the attribute and the fix. One octet is a value.
// PREVENTS: a login that gets the default profile, or part of its profiles,
// because the empty value was skipped in silence.
func TestEmptyFilterIDRejectsTheLogin(t *testing.T) {
	secret := []byte("testing123")
	filterID := func(values ...string) []Attr {
		attrs := make([]Attr, 0, len(values))
		for _, value := range values {
			attrs = append(attrs, Attr{Type: AttrFilterID, Value: []byte(value)})
		}
		return attrs
	}
	for _, method := range []AuthMethod{AuthMethodPAP, AuthMethodCHAP, AuthMethodEAPMD5, AuthMethodEAPMSCHAPv2} {
		for _, tc := range []struct {
			name     string
			reply    []Attr
			defaults []string
			profiles []string // nil when the login is rejected
		}{
			{"empty before a valid one", filterID("", "netops"), nil, nil},
			{"empty after a valid one", filterID("netops", ""), nil, nil},
			{"empty with a default profile", filterID(""), []string{"read-only"}, nil},
			{"one octet", filterID("x"), nil, []string{"x"}},
		} {
			t.Run(method.String()+" "+tc.name, func(t *testing.T) {
				report.ResetForTest()
				t.Cleanup(report.ResetForTest)
				srv := newReplyServer(t, secret, CodeAccessAccept, tc.reply)
				t.Cleanup(srv.close)
				capture := &radiusLogCapture{}
				a := testAuthenticator(t, srv.addr, secret, ExtractedConfig{
					ProfileAttr: AttrFilterID, DefaultProfiles: tc.defaults, AuthMethod: method,
				})
				a.logger = slog.New(capture)

				res, err := a.Authenticate(aaa.AuthRequest{Username: "alice", Password: "pw"})
				if tc.profiles != nil {
					require.NoError(t, err)
					assert.Equal(t, tc.profiles, res.Profiles)
					assert.Empty(t, capture.warns())
					return
				}
				require.ErrorIs(t, err, aaa.ErrAuthRejected)
				assert.False(t, res.Authenticated)
				assert.Empty(t, res.Profiles)
				requireEmptyAttributeReported(t, capture, "Filter-Id (RFC 2865 Section 5.11)")
			})
		}
	}
}

// challengedLogin runs an EAP-MD5 login against a server that answers each
// request with a good EAP challenge and a State of the given value,
// and then extra. It returns
// whether a request carried that State back, and the error of the login.
func challengedLogin(t *testing.T, state []byte, capture *radiusLogCapture, extra ...Attr) (bool, error) {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	secret := []byte("testing123")
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	challenge := (&eap.Packet{
		Code: eap.CodeRequest, Identifier: 1, Type: eap.TypeMD5Challenge,
		TypeData: append([]byte{16}, make([]byte, 16)...),
	}).Encode()
	var returned atomic.Bool
	srv := &mockRADIUSServer{conn: conn, addr: conn.LocalAddr().String(), done: make(chan struct{})}
	srv.handler = func(req []byte) []byte {
		if request, err := Decode(req); err == nil {
			if got := request.FindAttr(AttrState); got != nil && bytes.Equal(got, state) {
				returned.Store(true)
			}
		}
		return buildReplyResponse(CodeAccessChallenge, req, secret, append([]Attr{
			{Type: AttrEAPMessage, Value: challenge}, {Type: AttrState, Value: state},
		}, extra...))
	}
	go srv.serve()
	t.Cleanup(srv.close)
	a := eapAuthenticator(t, srv.addr, secret, AuthMethodEAPMD5)
	a.logger = slog.New(capture)
	res, err := a.Authenticate(aaa.AuthRequest{Username: "alice", Password: "pw"})
	assert.False(t, res.Authenticated)
	return returned.Load(), err
}

// VALIDATES: an Access-Challenge whose State has no value rejects an EAP login,
// and one octet of State is a value that goes back to the server.
// PREVENTS: a conversation that goes on without the State the server sent, and
// then ends as an unreachable server, so the login goes to the next method.
func TestEmptyStateRejectsTheEAPLogin(t *testing.T) {
	capture := &radiusLogCapture{}
	_, err := challengedLogin(t, nil, capture)
	require.ErrorIs(t, err, aaa.ErrAuthRejected)
	requireEmptyAttributeReported(t, capture, "State (RFC 2865 Section 5.24)")
	assert.Equal(t, "on the RADIUS server, give State (RFC 2865 Section 5.24) a value, or send the Access-Challenge without it",
		report.Errors(0)[0].Fix)

	returned, err := challengedLogin(t, []byte("x"), &radiusLogCapture{})
	require.Error(t, err, "the server never decides")
	assert.NotErrorIs(t, err, aaa.ErrAuthRejected)
	assert.True(t, returned, "a State of one octet did not go back to the server")
}

// requireShortVendorReported checks the one warning and the one event of alice's
// refused login: both give the length and the change to make.
func requireShortVendorReported(t *testing.T, capture *radiusLogCapture, said string) {
	t.Helper()
	warns := capture.warns()
	require.Len(t, warns, 1)
	assert.Contains(t, warns[0].Message, "Vendor-Specific (RFC 2865 Section 5.26) "+said)
	fix, _ := radiusRecordAttr(&warns[0], "fix")
	assert.Equal(t, "on the RADIUS server, give Vendor-Specific (RFC 2865 Section 5.26) a vendor number and at least 1 octet after it, or remove it from the user's reply", fix)
	events := report.Errors(0)
	require.Len(t, events, 1)
	assert.Equal(t, doctorCodeAdminAttributeInvalid, events[0].Code)
	assert.Equal(t, "alice", events[0].Subject)
	assert.Equal(t, fix, events[0].Fix)
}

// VALIDATES: a Vendor-Specific attribute of fewer than five octets of value
// rejects an operator's login, in an Access-Accept for each auth-method and in
// the Access-Challenge of an EAP login. With five octets it changes nothing.
// PREVENTS: an operator let in by an answer RFC 2865 makes an Access-Reject.
func TestShortVendorSpecificRejectsTheLogin(t *testing.T) {
	secret := []byte("testing123")
	vendor := func(value ...byte) Attr { return Attr{Type: AttrVendorSpecific, Value: value} }
	for _, method := range []AuthMethod{AuthMethodPAP, AuthMethodCHAP, AuthMethodEAPMD5, AuthMethodEAPMSCHAPv2} {
		for _, tc := range []struct {
			name string
			attr Attr
			said string // empty when the login is accepted
		}{
			{"3 octets", vendor(0, 0, 0), "with a value of 3 octets"},
			{"4 octets", vendor(0, 0, 0, 9), "with a value of 4 octets"},
			{"5 octets", vendor(0, 0, 0, 9, 1), ""},
		} {
			// RFC requirement: RFC2865-5-6 positive -- an operator's login by PAP, CHAP, EAP-MD5 or EAP-MSCHAPv2 whose Access-Accept carries a Vendor-Specific attribute of 3 or 4 octets of value, where Section 5.26 gives at least 5, is rejected (empty_attribute.go refusesAttributeLength).
			// RFC requirement: RFC2865-5-6 negative -- the same Access-Accept with 5 octets of Vendor-Specific value is accepted with its profile (empty_attribute.go refusesAttributeLength).
			t.Run(method.String()+" "+tc.name, func(t *testing.T) {
				report.ResetForTest()
				t.Cleanup(report.ResetForTest)
				srv := newReplyServer(t, secret, CodeAccessAccept, []Attr{{Type: AttrFilterID, Value: []byte("netops")}, tc.attr})
				t.Cleanup(srv.close)
				capture := &radiusLogCapture{}
				a := testAuthenticator(t, srv.addr, secret, ExtractedConfig{ProfileAttr: AttrFilterID, AuthMethod: method})
				a.logger = slog.New(capture)
				res, err := a.Authenticate(aaa.AuthRequest{Username: "alice", Password: "pw"})
				if tc.said == "" {
					require.NoError(t, err)
					assert.Equal(t, []string{"netops"}, res.Profiles)
					return
				}
				require.ErrorIs(t, err, aaa.ErrAuthRejected)
				assert.False(t, res.Authenticated)
				requireShortVendorReported(t, capture, tc.said)
			})
		}
	}
	t.Run("challenge", func(t *testing.T) {
		capture := &radiusLogCapture{}
		returned, err := challengedLogin(t, []byte("x"), capture, vendor(0, 0, 0, 9))
		require.ErrorIs(t, err, aaa.ErrAuthRejected)
		assert.False(t, returned, "Ze answered a challenge it must treat as a rejection")
		requireShortVendorReported(t, capture, "with a value of 4 octets")
	})
}
