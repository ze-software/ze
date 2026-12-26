// Design: docs/architecture/aaa-tacacs.md -- the second look at the instance form of a command
// Related: full_line.go -- tacacsAuthorizer.DeniesFullLine

package tacacs

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// VALIDATES: spec-vrf-4a AC-13 and D-4: a TACACS+ server is asked once for a line
// of the instance form, about the bare command. The local profile mapped to the
// login then refuses the one instance it denies, though the server permitted the
// command, and an allow entry for an instance does not undo a refusal of the server.
// PREVENTS: a server policy written for `show testinstance` that the instance form
// gets around, a second request for each command, and a local entry for one
// instance that nothing reads after a server permitted the command.
//
// MUTATION: answer false from tacacsAuthorizer.DeniesFullLine (red runs), rename it
// (blue is refused), or judge `tokens` in place of `bare` in Dispatcher.isAuthorized
// (the server gets the full line).
func TestTacacsJudgesTheBareCommandOfAnInstanceLine(t *testing.T) {
	const (
		bare    = "show testinstance"
		red     = "show network instance red testinstance"
		blue    = "show network instance blue testinstance"
		profile = "instance-profile"
	)
	t.Cleanup(command.ReplaceNetworkInstancesForTest(func() []command.NetworkInstance {
		return []command.NetworkInstance{{Name: "blue", TableID: 1002}, {Name: "red", TableID: 1001}}
	}))
	t.Cleanup(command.EmptyInstanceCommandsForTest())
	command.RegisterInstanceCommand(bare)
	d := plugindispatch.NewDispatcher()
	require.NoError(t, d.RegisterWithOptions(bare, func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
	}, "the test command", plugindispatch.RegisterOptions{ReadOnly: true}))

	store := authz.NewStore()
	store.AddProfile(authz.Profile{Name: profile, Run: authz.Section{Default: authz.Deny, Entries: []authz.Entry{
		{Number: 10, Action: authz.Deny, Match: "show network instance red"},
		{Number: 20, Action: authz.Allow, Match: "show network instance blue"},
	}}})

	key := []byte("secret")
	for name, tc := range map[string]struct {
		line    string
		status  uint8
		allowed bool
	}{
		"bare permitted":                {bare, AuthorStatusPassAdd, true},
		"red permitted, denied locally": {red, AuthorStatusPassAdd, false},
		"blue permitted":                {blue, AuthorStatusPassAdd, true},
		"blue refused, allowed locally": {blue, AuthorStatusFail, false},
	} {
		t.Run(name, func(t *testing.T) {
			// The test server serves one connection, so a second request for the
			// line would fail, and the strict fallback would deny it.
			asked := make(chan []string, 2)
			srv := newTestServer(t, key, func(hdr PacketHeader, body []byte) []byte {
				args, err := decodeAuthorRequestArgs(body)
				assert.NoError(t, err)
				asked <- args
				return authorReply(tc.status)(hdr, body)
			})
			t.Cleanup(srv.close)
			client := NewTacacsClient(TacacsClientConfig{
				Servers: []TacacsServer{{Address: srv.addr(), Key: key, SourceAddress: "auto"}},
				Timeout: 2 * time.Second,
			})
			t.Cleanup(client.Close)
			session := aaa.AuthorizerForResult(
				newTacacsAuthorizerWithFallback(client, authz.StoreAuthorizer{Store: store}, nil, true),
				aaa.AuthResult{Authenticated: true, Source: backendName, Profiles: []string{profile}})

			_, err := d.Dispatch(&plugindispatch.CommandContext{
				Username: "noc", RemoteAddr: "198.51.100.10:22", Authorizer: session,
			}, tc.line)
			if tc.allowed {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, plugindispatch.ErrUnauthorized)
			}
			require.Len(t, asked, 1, "the server is asked once")
			assert.Equal(t, []string{"service=shell", "cmd=show", "cmd-arg=testinstance"}, <-asked)
		})
	}
}
