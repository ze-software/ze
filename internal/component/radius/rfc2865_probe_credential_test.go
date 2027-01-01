// Design: docs/architecture/aaa-tacacs.md -- RADIUS servers that do not answer
// Related: silent_server.go -- checkServer, the check of a server that is down
// Related: doctor.go -- radiusAdminReachable, the probe of ze doctor
// Related: server_down_test.go -- the client on a fake clock, and the rest of the server state
// Related: doctor_test.go -- the rest of the doctor check
// RFC: standards/rfc/short/rfc2865.md -- Access-Request contents (Section 4.1)
//
// This package sends two Access-Requests that no login asked for. RFC 2865 Section 4.1
// holds for them as for a login: "An Access-Request MUST contain either a
// User-Password or a CHAP-Password or a State."

package radius

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/config"
)

// VALIDATES: the check asks a server that is down as the user no operator has,
// with a new password each time, and an Access-Accept and an Access-Reject alike
// return it to its place: it is first again, and the next login reaches it.
// PREVENTS: a server that stays out of use after it is back, a rejection read as
// an outage, and a password an observer could learn.
//
// RFC requirement: RFC2865-4.1-3 positive -- each Access-Request that checks a
// server that is down (Client.checkServer) carries a User-Password attribute of
// at least 16 octets, and two checks of one server carry different passwords.
// No other credential is looked for.
func TestServerCheckReturnsServerToUse(t *testing.T) {
	for _, code := range []uint8{CodeAccessAccept, CodeAccessReject} {
		p := newDownPair(t)
		_, err := loginWith(t, p.client, aaa.UpServers)
		require.NoError(t, err)
		require.True(t, p.clock.AwaitTimers(1, downTestWait), "the first check failed and the next one waits")
		require.Equal(t, []string{p.second.addr}, addressesOf(t, p.client, aaa.UpServers))

		p.firstAnswers <- code
		p.clock.Add(aaa.ServerCheckInterval)
		require.Eventually(t, func() bool {
			return len(addressesOf(t, p.client, aaa.UpServers)) == 2
		}, downTestWait, time.Millisecond)

		requests := p.first.received()
		require.Len(t, requests, 3, "the login and two checks")
		var passwords []string
		for _, request := range requests[1:] {
			check, err := Decode(request)
			require.NoError(t, err)
			assert.Equal(t, uint8(CodeAccessRequest), check.Code)
			assert.Equal(t, aaa.ServerCheckUser, string(check.FindAttr(AttrUserName)))
			assert.Equal(t, "ze-test", string(check.FindAttr(AttrNASIdentifier)))
			passwords = append(passwords, passwordStart(t, check))
		}
		assert.NotEqual(t, passwords[0], passwords[1])

		assert.Equal(t, []string{p.first.addr, p.second.addr}, addressesOf(t, p.client, aaa.UpServers))
		server, err := loginWith(t, p.client, aaa.UpServers)
		require.NoError(t, err)
		assert.Equal(t, p.first.addr, server)
		assert.Len(t, logins(p.first), 2)
		assert.Len(t, p.second.received(), 1, "only the login during the outage reached the second server")
	}
}

// passwordStart reveals the first 16 octets of a request's User-Password. RFC
// 2865 Section 5.2 hides them by XOR with a block that depends on the secret and
// the Request Authenticator, and hiding 16 zero octets gives that block.
func passwordStart(t *testing.T, request *Packet) string {
	t.Helper()
	hidden := request.FindAttr(AttrUserPassword)
	block, err := EncodeUserPassword(make([]byte, AuthenticatorLen), downTestSecret, request.Authenticator)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(hidden), AuthenticatorLen)
	require.GreaterOrEqual(t, len(block), AuthenticatorLen)
	start := make([]byte, AuthenticatorLen)
	for i := range start {
		start[i] = hidden[i] ^ block[i]
	}
	return string(start)
}

// TestRadiusAdminDoctorProbeStaysPap drives the real probe, not the seam, so it
// reads what radiusAdminReachable actually sends and what it makes of the
// answer.
//
// VALIDATES: AC-7 -- with `auth-method chap` configured, the doctor probe still
// carries the fixed PAP credential, and a server that answers Access-Reject
// still reads as reachable. The probe tests reachability and the shared secret,
// which a rejection answers as well as an acceptance does.
// PREVENTS: the probe following the configured method onto a CHAP-only path, so
// a server that stores hashes would read as unreachable and raise
// doctor-radius-admin-unreachable on a working deployment. And a probe that
// took the verdict for the answer, which would raise the same false warning
// against any server that rejects the fixed ze-doctor credential -- that is
// every correctly configured server.
//
// RFC requirement: RFC2865-4.1-3 positive -- the Access-Request that the doctor
// probe of an admin server sends (radiusAdminReachable) carries a User-Password
// attribute that hides the password ze-doctor, and no CHAP-Password, when
// auth-method is chap.
func TestRadiusAdminDoctorProbeStaysPap(t *testing.T) {
	key := []byte("testing123")

	chapConfig := func(t *testing.T, addr string) ExtractedConfig {
		t.Helper()
		host, port, err := net.SplitHostPort(addr)
		require.NoError(t, err)
		inner := config.NewTree()
		entry := config.NewTree()
		entry.Set("key", string(key))
		entry.Set("port", port)
		entry.Set("source-address", "auto")
		inner.AddListEntry("server", host, entry)
		inner.Set("auth-method", "chap")
		cfg, err := ExtractConfig(radiusTree(inner))
		require.NoError(t, err)
		require.Equal(t, AuthMethodCHAP, cfg.AuthMethod)
		return cfg
	}

	// A server that rejects the probe is still reachable: the verdict is not the
	// answer the check reads.
	rejecting := newReplyServer(t, key, CodeAccessReject, nil)
	defer rejecting.close()
	cfg := chapConfig(t, rejecting.addr)
	assert.NoError(t, radiusAdminReachable(cfg.Servers[0], 2*time.Second),
		"a server that answers verifiably is reachable, whatever verdict it returns")

	// The probe's own attributes: PAP, and the fixed ze-doctor credential.
	capturing := newRequestCaptureServer(t, key, nil)
	defer capturing.close()
	cfg = chapConfig(t, capturing.addr)
	assert.NoError(t, radiusAdminReachable(cfg.Servers[0], 2*time.Second))

	req := capturing.captured(t)
	assert.Equal(t, uint8(CodeAccessRequest), req.Code)
	assert.Equal(t, []byte("ze-doctor"), req.FindAttr(AttrUserName))
	assert.NotNil(t, req.FindAttr(AttrUserPassword), "the probe stays PAP")
	// An empty password is hidden in 16 octets too, so the value is revealed.
	assert.Equal(t, "ze-doctor", revealPassword(req.FindAttr(AttrUserPassword), key, req.Authenticator))
	assert.Nil(t, req.FindAttr(AttrCHAPPassword))
	assert.Nil(t, req.FindAttr(AttrCHAPChallenge))
}
