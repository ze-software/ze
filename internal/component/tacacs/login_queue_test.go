// Design: docs/guide/authentication.md -- TACACS+ logins
// Related: client.go -- authenticateWith, which bounds the logins that wait

package tacacs

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// VALIDATES: a login waits while loginsAtOnce others run, and an authorization does
// not wait for it.
// PREVENTS: a crowd of logins standing before the command authorization of an
// operator who is in.
func TestACrowdOfLoginsDoesNotHoldAnAuthorization(t *testing.T) {
	client := NewTacacsClient(TacacsClientConfig{
		Servers: []TacacsServer{{Address: refusingAddress(t), Key: []byte("key"), SourceAddress: "auto"}},
		Timeout: 200 * time.Millisecond,
	})
	t.Cleanup(client.Close)
	for range loginsAtOnce {
		client.loggingIn <- struct{}{}
	}
	login := make(chan error, 1)
	go func() { //nolint:goroutine // ends with the test
		_, err := client.Authenticate("user", "password", "ssh", "192.0.2.1")
		login <- err
	}()
	_, err := client.SendAuthorization(&AuthorRequest{User: "user"})
	require.Error(t, err, "no server answers")
	select {
	case err := <-login:
		t.Errorf("a login ran past the bound: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	for range loginsAtOnce {
		<-client.loggingIn
	}
	require.Error(t, <-login)
	require.Empty(t, client.loggingIn, "the login kept its place")
}
