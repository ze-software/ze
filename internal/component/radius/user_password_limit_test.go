// Design: docs/guide/radius.md -- RADIUS admin login
// RFC: standards/rfc/short/rfc2865.md -- User-Password (Section 5.2)
// Related: authenticator.go -- AuthenticateWith refuses a password over MaxUserPasswordLen
// Related: attr.go -- EncodeUserPassword

package radius

import (
	"bytes"
	"crypto/md5" //nolint:gosec // RFC 2865 Section 5.2 hides User-Password with MD5
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
)

// typedPassword is a password of length octets in which each block differs, so
// a cut or a repeated block is seen.
func typedPassword(length int) string {
	var text strings.Builder
	for i := range length {
		text.WriteByte(byte('!' + i%90))
	}
	return text.String()
}

// revealPassword reverses the hiding of a User-Password, the way a server does.
//
// RFC 2865 Section 5.2: b(1) = MD5(S + RA), and b(i) = MD5(S + c(i-1)).
func revealPassword(hidden, secret []byte, authenticator [AuthenticatorLen]byte) string {
	previous := authenticator[:]
	plain := make([]byte, 0, len(hidden))
	for start := 0; start+AuthenticatorLen <= len(hidden); start += AuthenticatorLen {
		block := hidden[start : start+AuthenticatorLen]
		key := md5.Sum(append(bytes.Clone(secret), previous...)) //nolint:gosec // RFC 2865 Section 5.2
		for i := range block {
			plain = append(plain, block[i]^key[i])
		}
		previous = block
	}
	return string(bytes.TrimRight(plain, "\x00"))
}

// passwordLimitLogin logs in once through one server that accepts every login.
// It answers the server, its client, the log and the login error. The server
// answers at once, so the client waits downTestWait: a busy machine then cannot
// turn an answer into a timeout, and the longer limit costs no time.
func passwordLimitLogin(t *testing.T, method AuthMethod, password string) (*scriptedServer, *Client, string, error) {
	t.Helper()
	server := newScriptedServer(t, loginsOnly)
	client, err := NewClient(ClientConfig{
		Servers: []Server{{Address: server.addr, SharedKey: downTestSecret}}, Timeout: downTestWait, Retries: 1,
		Purpose: aaa.PurposeLogin, NASIdentifier: "ze-test",
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	var logs bytes.Buffer
	a := newRadiusAuthenticator(client, ExtractedConfig{AuthMethod: method, DefaultProfiles: []string{"admin"}},
		"ze-test", slog.New(slog.NewTextHandler(&logs, nil)))
	_, err = a.Authenticate(aaa.AuthRequest{Username: "alice", Password: password})
	return server, client, logs.String(), err
}

// VALIDATES: a PAP password of 129 octets is rejected with no request sent, no
// server marked down and no line that blames a server.
// PREVENTS: the server judging the first 128 octets, which the user did not
// type as a password, and the password in the log.
func TestPAPPasswordOverTheLimitIsRejectedUnsent(t *testing.T) {
	password := typedPassword(MaxUserPasswordLen + 1)
	server, client, logs, err := passwordLimitLogin(t, AuthMethodPAP, password)
	require.ErrorIs(t, err, aaa.ErrAuthRejected)
	assert.Empty(t, logins(server), "a request was sent for a password no request can carry")
	assert.Equal(t, []string{server.addr}, addressesOf(t, client, aaa.UpServers), "the server was marked down")
	assert.Contains(t, logs, "RADIUS admin auth rejected")
	assert.Contains(t, logs, "alice")
	assert.NotContains(t, logs, "no usable answer")
	assert.NotContains(t, logs, password[:16])
}

// VALIDATES: a password of exactly 128 octets reaches the server unchanged.
// PREVENTS: a limit that is one octet, or one block, too short.
func TestPAPPasswordAtTheLimitReachesTheServer(t *testing.T) {
	password := typedPassword(MaxUserPasswordLen)
	server, _, _, err := passwordLimitLogin(t, AuthMethodPAP, password)
	require.NoError(t, err)
	sent := logins(server)
	require.Len(t, sent, 1)
	request, err := Decode(sent[0])
	require.NoError(t, err)
	assert.Equal(t, password, revealPassword(request.FindAttr(AttrUserPassword), downTestSecret, request.Authenticator))
}

// VALIDATES: CHAP sends a login whose password is longer than 128 octets.
// PREVENTS: the User-Password limit refusing a method that sends a digest.
func TestCHAPHasNoPasswordLimit(t *testing.T) {
	server, _, _, err := passwordLimitLogin(t, AuthMethodCHAP, typedPassword(MaxUserPasswordLen+1))
	require.NoError(t, err)
	assert.Len(t, logins(server), 1)
}

// acceptingBackend accepts every login and counts them.
type acceptingBackend struct{ asked int }

func (b *acceptingBackend) Authenticate(aaa.AuthRequest) (aaa.AuthResult, error) {
	b.asked++
	return aaa.AuthResult{Authenticated: true, Source: "second"}, nil
}

// VALIDATES: the chain stops at the refusal of an over-long PAP password.
// The login has a default profile, so an Access-Accept would log the user in and
// only the limit can refuse it.
// PREVENTS: a long password being a way around RADIUS to the next login method.
func TestPAPPasswordOverTheLimitStopsTheChain(t *testing.T) {
	server := newScriptedServer(t, loginsOnly)
	client, _ := downTestClient(t, 1, server.addr)
	next := &acceptingBackend{}
	chain := &aaa.ChainAuthenticator{Backends: []aaa.Authenticator{
		newRadiusAuthenticator(client, ExtractedConfig{AuthMethod: AuthMethodPAP, DefaultProfiles: []string{"admin"}}, "ze-test", slog.New(slog.DiscardHandler)),
		next,
	}}
	_, err := chain.Authenticate(aaa.AuthRequest{Username: "alice", Password: typedPassword(MaxUserPasswordLen + 1)})
	require.ErrorIs(t, err, aaa.ErrAuthRejected)
	assert.Zero(t, next.asked, "the next login method was asked")
	assert.Empty(t, logins(server), "a request was sent for a password no request can carry")
}

// VALIDATES: a request that holds a password no User-Password can carry ends at
// once with that cause. No server gets it, and none is marked down.
// PREVENTS: the same request failing at every server in turn, and an error that
// says no server gave a usable answer when none was asked.
func TestOverLongPasswordIsOfferedToNoServer(t *testing.T) {
	first, second := newScriptedServer(t, loginsOnly), newScriptedServer(t, loginsOnly)
	client, _ := downTestClient(t, 1, first.addr, second.addr)
	_, err := client.SendToServers(t.Context(), &Packet{
		Code: CodeAccessRequest,
		Attrs: []Attr{
			{Type: AttrUserName, Value: AttrString("alice")},
			{Type: AttrUserPassword, Value: []byte(typedPassword(MaxUserPasswordLen + 1))},
		},
	})
	require.ErrorIs(t, err, ErrUserPasswordTooLong)
	// The encoder alone meets every other assertion here. This is the only one
	// that fails when askChosen goes on to the next server after this error.
	assert.NotContains(t, err.Error(), "usable answer")
	assert.Empty(t, logins(first))
	assert.Empty(t, logins(second))
	assert.Equal(t, []string{first.addr, second.addr}, addressesOf(t, client, aaa.UpServers))
}
