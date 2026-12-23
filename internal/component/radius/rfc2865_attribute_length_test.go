// Design: docs/architecture/aaa-tacacs.md -- an answer with an attribute of a wrong length rejects the login
// Related: attribute_length.go -- attributeLengths, InvalidAttributeLength
// Related: rfc2865_empty_attribute_test.go -- challengedLogin, and the empty Filter-Id, State and short Vendor-Specific cases
// Related: rfc2869_unoffered_service_attributes_test.go -- declaredAttrConstants

package radius

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/report"
)

// requireLengthReported checks the one warning and the one event of alice's
// refused login: both say what is wrong and what to change.
func requireLengthReported(t *testing.T, capture *radiusLogCapture, problem, fix string) {
	t.Helper()
	warns := capture.warns()
	require.Len(t, warns, 1)
	assert.Contains(t, warns[0].Message, problem)
	code, _ := radiusRecordAttr(&warns[0], "code")
	assert.Equal(t, doctorCodeAdminAttributeInvalid, code)
	said, _ := radiusRecordAttr(&warns[0], "fix")
	assert.Equal(t, fix, said)
	events := report.Errors(0)
	require.Len(t, events, 1)
	assert.Equal(t, doctorCodeAdminAttributeInvalid, events[0].Code)
	assert.Equal(t, "alice", events[0].Subject)
	assert.Contains(t, events[0].Message, problem)
	assert.Equal(t, fix, events[0].Fix)
}

const (
	emptyEAPMessageProblem = "the RADIUS server sent EAP-Message (RFC 3579 Section 3.1) with no value, and its RFC gives it at least 1 octet"
	emptyEAPMessageFix     = "on the RADIUS server, give EAP-Message (RFC 3579 Section 3.1) a value, or remove it from the user's reply"
	shortTimeoutProblem    = "the RADIUS server sent Session-Timeout (RFC 2865 Section 5.27) with a value of 3 octets, and its RFC gives it 4"
	shortTimeoutFix        = "on the RADIUS server, define Session-Timeout (RFC 2865 Section 5.27) as a four-octet attribute, or remove it from the user's reply"
)

// VALIDATES: an Access-Accept that carries an attribute an operator login does
// not use, with a length its RFC does not allow, rejects the login for each
// auth-method. The one warning and the one event name the attribute and the fix.
// With a valid length the login is accepted with its profile.
// PREVENTS: an operator let in by an answer RFC 2865 makes an Access-Reject, and
// an event that says Ze followed the packet code of an answer it refused.
//
// RFC requirement: RFC2865-5-6 positive -- an operator's login by PAP, CHAP,
// EAP-MD5 or EAP-MSCHAPv2 whose Access-Accept carries an EAP-Message with no
// value, or a Session-Timeout of 3 octets, is rejected (attribute_length.go
// InvalidAttributeLength).
// RFC requirement: RFC2865-5-6 negative -- the same Access-Accept with an
// EAP-Message of 4 octets, or a Session-Timeout of 4 octets, is accepted with its
// profile (attribute_length.go InvalidAttributeLength).
func TestAttributeOfAWrongLengthRejectsTheLogin(t *testing.T) {
	secret := []byte("testing123")
	for _, method := range []AuthMethod{AuthMethodPAP, AuthMethodCHAP, AuthMethodEAPMD5, AuthMethodEAPMSCHAPv2} {
		for _, tc := range []struct {
			name    string
			attr    Attr
			problem string // empty when the login is accepted
			fix     string
		}{
			{"empty EAP-Message", Attr{Type: AttrEAPMessage}, emptyEAPMessageProblem, emptyEAPMessageFix},
			{"EAP-Message of 4 octets", Attr{Type: AttrEAPMessage, Value: []byte{3, 0, 0, 4}}, "", ""},
			{"Session-Timeout of 3 octets", Attr{Type: AttrSessionTimeout, Value: []byte{0, 14, 16}}, shortTimeoutProblem, shortTimeoutFix},
			{"Session-Timeout of 4 octets", Attr{Type: AttrSessionTimeout, Value: []byte{0, 0, 14, 16}}, "", ""},
		} {
			t.Run(method.String()+" "+tc.name, func(t *testing.T) {
				report.ResetForTest()
				t.Cleanup(report.ResetForTest)
				srv := newReplyServer(t, secret, CodeAccessAccept, []Attr{{Type: AttrFilterID, Value: []byte("netops")}, tc.attr})
				t.Cleanup(srv.close)
				capture := &radiusLogCapture{}
				a := testAuthenticator(t, srv.addr, secret, ExtractedConfig{ProfileAttr: AttrFilterID, AuthMethod: method})
				a.logger = slog.New(capture)
				res, err := a.Authenticate(aaa.AuthRequest{Username: "alice", Password: "pw"})
				if tc.problem == "" {
					require.NoError(t, err)
					assert.True(t, res.Authenticated)
					assert.Equal(t, []string{"netops"}, res.Profiles)
					return
				}
				require.ErrorIs(t, err, aaa.ErrAuthRejected)
				assert.False(t, res.Authenticated)
				assert.Empty(t, res.Profiles)
				requireLengthReported(t, capture, tc.problem, tc.fix)
			})
		}
	}
}

// VALIDATES: an Access-Challenge of an EAP login that carries an attribute of a
// wrong length rejects the login, and Ze does not answer the challenge. With a
// valid length Ze answers it.
// PREVENTS: a login that goes to the next method, because an EAP-Message with no
// value also makes the EAP packet unreadable.
//
// RFC requirement: RFC2865-5-6 positive -- an EAP-MD5 login whose
// Access-Challenge carries an EAP-Message with no value, or a Session-Timeout of
// 3 octets, is rejected and the challenge is not answered (attribute_length.go
// InvalidAttributeLength).
// RFC requirement: RFC2865-5-6 negative -- the same Access-Challenge with a
// Session-Timeout of 4 octets is answered with its State (attribute_length.go
// InvalidAttributeLength).
func TestChallengeWithAnAttributeOfAWrongLengthRejectsTheLogin(t *testing.T) {
	for _, tc := range []struct {
		name    string
		attr    Attr
		problem string // empty when the challenge is answered
		fix     string
	}{
		{"empty EAP-Message", Attr{Type: AttrEAPMessage}, emptyEAPMessageProblem, emptyEAPMessageFix},
		{"Session-Timeout of 3 octets", Attr{Type: AttrSessionTimeout, Value: []byte{0, 14, 16}}, shortTimeoutProblem, shortTimeoutFix},
		{"Session-Timeout of 4 octets", Attr{Type: AttrSessionTimeout, Value: []byte{0, 0, 14, 16}}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			capture := &radiusLogCapture{}
			returned, err := challengedLogin(t, []byte("x"), capture, tc.attr)
			if tc.problem == "" {
				require.Error(t, err, "the server never decides")
				require.NotErrorIs(t, err, aaa.ErrAuthRejected)
				assert.True(t, returned, "the challenge was not answered")
				return
			}
			require.ErrorIs(t, err, aaa.ErrAuthRejected)
			assert.False(t, returned, "Ze answered a challenge it must treat as a rejection")
			requireLengthReported(t, capture, tc.problem, tc.fix)
		})
	}
}

// VALIDATES: every attribute type dict.go declares has a row in attributeLengths,
// and there is no other row. Chargeable-User-Identity alone states no length.
// PREVENTS: a type added to dict.go whose length no login judges.
func TestEveryAttributeTypeHasALength(t *testing.T) {
	declared := declaredAttrConstants(t)
	for name, number := range declared {
		length, listed := attributeLengths[uint8(number)]
		if !assert.True(t, listed, "%s has no row in attributeLengths; add its length from its RFC section", name) {
			continue
		}
		assert.Contains(t, length.Name, "(RFC ", "%s cites no RFC", name)
		assert.Equal(t, name == "AttrChargeableUserID", length.unknown, "%s states no length", name)
	}
	assert.Len(t, attributeLengths, len(declared), "a row has no type in dict.go")
}

// VALIDATES: each attribute type is judged by the Length its RFC prints, at both
// ends of the range. The numbers here are the RFC's own, which count the type
// octet and the length octet.
// PREVENTS: a valid attribute refused, or an invalid one accepted, by a row that
// is wrong.
func TestAttributeLengthsAreThoseOfTheRFCs(t *testing.T) {
	const longest = 255 // what the one-octet Length field can say
	lengths := map[int][2]int{
		AttrUserPassword: {18, 130}, AttrCHAPPassword: {19, 19},
		AttrVendorSpecific: {7, longest}, AttrCHAPChallenge: {7, longest},
		AttrMessageAuthenticator: {18, 18}, AttrNASIPv6Address: {18, 18},
		AttrFramedInterfaceID: {10, 10}, AttrFramedIPv6Prefix: {4, 20},
	}
	for _, number := range []int{
		AttrNASIPAddress, AttrNASPort, AttrServiceType, AttrFramedProtocol, AttrFramedIPAddress,
		AttrFramedIPNetmask, AttrFramedMTU, AttrSessionTimeout, AttrIdleTimeout, AttrNASPortType,
		AttrAcctStatusType, AttrAcctDelayTime, AttrAcctInputOctets, AttrAcctOutputOctets,
		AttrAcctSessionTime, AttrAcctInputPackets, AttrAcctOutputPackets, AttrAcctTerminateCause,
		AttrAcctInputGigawords, AttrAcctOutputGigawords, AttrEventTimestamp, AttrAcctInterimInterval,
		AttrErrorCause,
	} {
		lengths[number] = [2]int{6, 6}
	}
	for _, number := range []int{
		AttrUserName, AttrFilterID, AttrReplyMessage, AttrFramedRoute, AttrState, AttrClass,
		AttrCalledStationID, AttrCallingStationID, AttrNASIdentifier, AttrProxyState,
		AttrAcctSessionID, AttrAcctMultiSessionID, AttrNASPortID, AttrFramedPool, AttrEAPMessage,
		AttrFramedIPv6Route,
	} {
		lengths[number] = [2]int{3, longest}
	}
	for name, number := range declaredAttrConstants(t) {
		if number == AttrChargeableUserID {
			continue // TestAttributeOfAnUnknownLengthIsNotJudged
		}
		length, listed := lengths[number]
		if !assert.True(t, listed, "%s has no Length here", name) {
			continue
		}
		for octets := 2; octets <= longest; octets++ {
			answer := &Packet{Code: CodeAccessAccept, Attrs: []Attr{{Type: uint8(number), Value: make([]byte, octets-2)}}}
			_, _, invalid := answer.InvalidAttributeLength()
			want := octets < length[0] || octets > length[1]
			assert.Equal(t, want, invalid, "%s of Length %d", name, octets)
		}
	}
}

// VALIDATES: an attribute type Ze does not know is never invalid, and neither is
// Chargeable-User-Identity, whose RFC text Ze does not hold.
// PREVENTS: a login refused over a length nobody read in an RFC.
func TestAttributeOfAnUnknownLengthIsNotJudged(t *testing.T) {
	const portLimit = 62 // RFC 2865 Section 5.42; dict.go does not declare it
	for _, number := range []uint8{portLimit, AttrChargeableUserID} {
		for _, octets := range []int{0, 1, 3, 253} {
			answer := &Packet{Code: CodeAccessAccept, Attrs: []Attr{{Type: number, Value: make([]byte, octets)}}}
			_, _, invalid := answer.InvalidAttributeLength()
			assert.False(t, invalid, "type %d of %d octets", number, octets)
		}
	}
}

// VALIDATES: the attribute reported is the first one of a wrong length in the
// packet, a later instance of a type included.
// PREVENTS: a check that reads the first instance alone, as FindAttr does.
func TestFirstAttributeOfAWrongLengthIsReported(t *testing.T) {
	answer := &Packet{Code: CodeAccessAccept, Attrs: []Attr{
		{Type: AttrSessionTimeout, Value: []byte{0, 0, 14, 16}},
		{Type: AttrFilterID, Value: []byte("netops")},
		{Type: AttrSessionTimeout, Value: []byte{0, 14, 16}},
		{Type: AttrIdleTimeout, Value: []byte{0}},
	}}
	attr, length, invalid := answer.InvalidAttributeLength()
	require.True(t, invalid)
	assert.Equal(t, uint8(AttrSessionTimeout), attr.Type)
	assert.Equal(t, []byte{0, 14, 16}, attr.Value)
	assert.Equal(t, shortTimeoutProblem, length.Problem(len(attr.Value)))
}

// VALIDATES: the problem gives the length the attribute had and what its RFC
// gives, and the fix gives a change that ends the fault, for each kind of length.
// PREVENTS: an operator told to define an attribute with another wrong length.
func TestLengthWordingForEachKindOfLength(t *testing.T) {
	const sent, onServer = "the RADIUS server sent ", "on the RADIUS server, "
	for _, tc := range []struct {
		number  uint8
		octets  int
		problem string
		fix     string
	}{
		{
			AttrClass, 0,
			sent + "Class (RFC 2865 Section 5.25) with no value, and its RFC gives it at least 1 octet",
			onServer + "give Class (RFC 2865 Section 5.25) a value, or drop it",
		},
		{
			AttrIdleTimeout, 0,
			sent + "Idle-Timeout (RFC 2865 Section 5.28) with a value of 0 octets, and its RFC gives it 4",
			onServer + "define Idle-Timeout (RFC 2865 Section 5.28) as a four-octet attribute, or drop it",
		},
		{
			AttrFramedInterfaceID, 4,
			sent + "Framed-Interface-Id (RFC 3162 Section 2.2) with a value of 4 octets, and its RFC gives it 8",
			onServer + "give Framed-Interface-Id (RFC 3162 Section 2.2) a value of 8 octets, or drop it",
		},
		{
			AttrFramedIPv6Prefix, 19,
			sent + "Framed-IPv6-Prefix (RFC 3162 Section 2.3) with a value of 19 octets, and its RFC gives it 2 to 18",
			onServer + "give Framed-IPv6-Prefix (RFC 3162 Section 2.3) a value of 2 to 18 octets, or drop it",
		},
		{
			AttrCHAPChallenge, 4,
			sent + "CHAP-Challenge (RFC 2865 Section 5.40) with a value of 4 octets, and its RFC gives it at least 5",
			onServer + "give CHAP-Challenge (RFC 2865 Section 5.40) a value of at least 5 octets, or drop it",
		},
		{
			AttrVendorSpecific, 0,
			sent + "Vendor-Specific (RFC 2865 Section 5.26) with a value of 0 octets, and its RFC gives it at least 5",
			onServer + "give Vendor-Specific (RFC 2865 Section 5.26) a vendor number and at least 1 octet after it, or drop it",
		},
	} {
		length := attributeLengths[tc.number]
		assert.Equal(t, tc.problem, length.Problem(tc.octets))
		assert.Equal(t, tc.fix, length.Fix("drop it"))
	}
}
