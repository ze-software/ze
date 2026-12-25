package ipc

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/report"
)

// TestTokenSaysWhichCopyConnects gives the plugin role a copy in the default
// network instance and one in the instance red, and connects with their tokens.
// Every connection claims the same name, because the auth message holds no
// instance.
//
// VALIDATES: AC-12. The token says which copy connects: the token of red opens
// the place of red, and when that copy is there a second connection with it is
// closed and takes no other place. A token of no copy, and the hub secret, are
// refused. A key whose instance nobody stated gets no token and no place.
// PREVENTS: a process of one instance that takes the place of the copy in
// another one.
// MUTATION: in TokenForPlugin, replace key by the key of the same name in the
// default instance: the two tokens are equal.
// MUTATION: in handleConn, take the waiter under that key: the place of red
// stays empty and its Wait ends with the deadline.
func TestTokenSaysWhichCopyConnects(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	const name = "role"
	const hubSecret = "hub-secret-of-at-least-32-characters"
	const strangeToken = "a-token-that-ze-gave-to-no-copy-of-role"
	serverTLS, clientTLS := selfSignedTLSConfig(t)
	acceptor := NewPluginAcceptor(startTestListener(t, serverTLS), hubSecret, nil)
	acceptor.Start()
	t.Cleanup(acceptor.Stop)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// connect authenticates with token and answers the connection and the answer
	// of the hub.
	connect := func(token string) (net.Conn, string) {
		t.Helper()
		conn, err := (&tls.Dialer{Config: clientTLS}).DialContext(ctx, "tcp", acceptor.Addr().String())
		require.NoError(t, err)
		t.Cleanup(func() { conn.Close() }) //nolint:errcheck // test cleanup
		require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))
		require.NoError(t, SendAuth(ctx, conn, token, name))
		answer, err := ReadLineRaw(conn, MaxAuthFrameSize)
		require.NoError(t, err, "the hub did not answer the auth request")
		return conn, string(answer)
	}
	// requireClosed reads the end of the connection. A connection that a waiter
	// holds stays open, and the read then ends with a timeout.
	requireClosed := func(conn net.Conn, why string) {
		t.Helper()
		_, err := conn.Read(make([]byte, 1))
		require.ErrorIs(t, err, io.EOF, why)
	}

	defaultCopy, redCopy := keytest.Default(name), keytest.Named("red", name)
	defaultToken, err := acceptor.TokenForPlugin(defaultCopy)
	require.NoError(t, err)
	redToken, err := acceptor.TokenForPlugin(redCopy)
	require.NoError(t, err)
	require.NotEqual(t, defaultToken, redToken, "two copies of one plugin have one token")

	defaultPlace := acceptor.ExpectPlugin(defaultCopy)
	redPlace := acceptor.ExpectPlugin(redCopy)

	red, answer := connect(redToken)
	require.Contains(t, answer, "ok")
	redAtHub, err := redPlace.Wait(ctx)
	require.NoError(t, err, "the token of red did not open the place of red")
	t.Cleanup(func() { redAtHub.Close() }) //nolint:errcheck // test cleanup

	again, _ := connect(redToken)
	requireClosed(again, "a second connection with the token of red was held")
	require.Empty(t, defaultPlace.ch, "the token of red opened the place of the default copy")

	_, err = redAtHub.Write([]byte("x"))
	require.NoError(t, err)
	carried := make([]byte, 1)
	_, err = io.ReadFull(red, carried)
	require.NoError(t, err, "the second connection ended the first one")
	require.Equal(t, "x", string(carried))

	for what, token := range map[string]string{"a token of no copy": strangeToken, "the hub secret": hubSecret} {
		refused, refusedAnswer := connect(token)
		assert.Contains(t, refusedAnswer, "auth failed", what)
		requireClosed(refused, what)

		_, judged := acceptor.connectingCopy(name, token)
		refusal, ok := errors.AsType[*AuthRefusal](judged)
		require.True(t, ok, "%s: %v is not an AuthRefusal", what, judged)
		assert.Equal(t, AuthRefusedToken, refusal.Cause, what)
	}

	defaultClient, answer := connect(defaultToken)
	require.Contains(t, answer, "ok")
	defaultAtHub, err := defaultPlace.Wait(ctx)
	require.NoError(t, err, "the token of the default copy did not open its place")
	t.Cleanup(func() { defaultAtHub.Close() }) //nolint:errcheck // test cleanup
	require.Equal(t, defaultClient.LocalAddr().String(), defaultAtHub.RemoteAddr().String())

	// A refusal is reported after the connection closes, so the handlers end
	// before the reports are read, and before the next test starts.
	require.Eventually(t, func() bool { return len(acceptor.sem) == 0 }, 5*time.Second, time.Millisecond)
	issues := report.Errors(0)
	require.NotEmpty(t, issues, "no refusal was reported")
	for _, issue := range issues {
		assert.Equal(t, name, issue.Subject)
		for _, secret := range []string{strangeToken, hubSecret, defaultToken, redToken} {
			assert.NotContains(t, issue.Message, secret, "a report holds a secret")
		}
	}

	var noKey instancekey.Key
	noToken, err := acceptor.TokenForPlugin(noKey)
	require.ErrorIs(t, err, instancekey.ErrUnstated)
	require.Empty(t, noToken)
	noPlace := acceptor.ExpectPlugin(noKey)
	_, stored := acceptor.pending.Load(noKey)
	require.False(t, stored, "a key with no instance has a place")
	_, err = noPlace.Wait(ctx)
	require.ErrorIs(t, err, instancekey.ErrUnstated)
}
