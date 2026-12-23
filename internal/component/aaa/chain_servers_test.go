// Design: docs/architecture/aaa-tacacs.md -- what a login does while servers are down
// Related: types.go -- ChainAuthenticator.Authenticate
// Related: server_choice.go -- ServerAuthenticator, UserListAuthenticator

package aaa

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeServers is a backend with servers. onlyUp answers a request that may ask
// only the servers that are up, and all answers one that may ask every server.
type fakeServers struct {
	onlyUp, all func() (AuthResult, error)
	choices     []ServerChoice
}

func (f *fakeServers) Authenticate(request AuthRequest) (AuthResult, error) {
	return f.AuthenticateWith(request, AnyServer)
}

func (f *fakeServers) AuthenticateWith(_ AuthRequest, choice ServerChoice) (AuthResult, error) {
	// A choice of the chain also points at what the two rounds share, which no
	// test here compares.
	f.choices = append(f.choices, ServerChoice{upOnly: choice.upOnly})
	if choice.upOnly {
		return f.onlyUp()
	}
	return f.all()
}

// fakeUserList is a local backend that says whether it holds users.
type fakeUserList struct {
	fakeBackend
	users bool
}

func (f *fakeUserList) HasUsers() bool { return f.users }

func answer(result AuthResult, err error) func() (AuthResult, error) {
	return func() (AuthResult, error) { return result, err }
}

func allDown() (AuthResult, error) {
	return AuthResult{}, fmt.Errorf("remote: %w", ErrServerDown)
}

var errSilent = errors.New("no server answered")

// VALIDATES: with every server down, the local user list decides and the
// servers are not asked again, for a grant and for a refusal alike.
// PREVENTS: a login that waits for servers Ze knows are down.
func TestChainUsesLocalUsersWhileServersAreDown(t *testing.T) {
	for _, granted := range []bool{true, false} {
		remote := &fakeServers{onlyUp: allDown, all: answer(AuthResult{}, errSilent)}
		local := &fakeUserList{users: true}
		local.result = AuthResult{Authenticated: granted, Source: SourceLocal}
		if !granted {
			local.err = ErrAuthRejected
		}
		chain := &ChainAuthenticator{Backends: []Authenticator{remote, local}}
		result, err := chain.Authenticate(AuthRequest{Username: "user", Password: "pass"})
		assert.Equal(t, granted, err == nil)
		assert.Equal(t, granted, result.Authenticated)
		assert.Equal(t, []ServerChoice{UpServers}, remote.choices)
	}
}

// VALIDATES: with every server down and no local user, the servers are asked
// after all, and their verdict is the login's.
// PREVENTS: an empty user list that refuses a login no server judged, which
// locks everybody out until a check brings a server back.
func TestChainAsksDownServersWithoutLocalUsers(t *testing.T) {
	remote := &fakeServers{onlyUp: allDown, all: answer(AuthResult{Authenticated: true, Source: "remote"}, nil)}
	local := &fakeUserList{err: ErrAuthRejected, result: AuthResult{Source: SourceLocal}}
	chain := &ChainAuthenticator{Backends: []Authenticator{remote, local}}
	result, err := chain.Authenticate(AuthRequest{Username: "user", Password: "pass"})
	require.NoError(t, err)
	assert.Equal(t, "remote", result.Source)
	assert.Equal(t, []ServerChoice{UpServers, AnyServer}, remote.choices)

	remote.all = answer(AuthResult{Source: "remote"}, ErrAuthRejected)
	result, err = chain.Authenticate(AuthRequest{Username: "user", Password: "pass"})
	require.ErrorIs(t, err, ErrAuthRejected)
	assert.Equal(t, "remote", result.Source)

	// Nobody answers: the empty list's refusal stands, as it does with no
	// server marked down.
	remote.all = answer(AuthResult{}, errSilent)
	result, err = chain.Authenticate(AuthRequest{Username: "user", Password: "pass"})
	require.ErrorIs(t, err, ErrAuthRejected)
	assert.Equal(t, SourceLocal, result.Source)
}

// VALIDATES: with no local backend, a backend that left a server out is asked
// again for all of its servers, and one that left none out is not.
// PREVENTS: a pair of remote backends that refuses every login during an outage.
func TestChainAsksOnlyBackendsThatSkipped(t *testing.T) {
	failed := &fakeServers{onlyUp: answer(AuthResult{}, errSilent), all: answer(AuthResult{}, errSilent)}
	skipped := &fakeServers{onlyUp: allDown, all: answer(AuthResult{Authenticated: true, Source: "skipped"}, nil)}
	chain := &ChainAuthenticator{Backends: []Authenticator{failed, skipped}}
	result, err := chain.Authenticate(AuthRequest{Username: "user", Password: "pass"})
	require.NoError(t, err)
	assert.Equal(t, "skipped", result.Source)
	assert.Equal(t, []ServerChoice{UpServers}, failed.choices)
}

// VALIDATES: a rejection from a server that is up ends the login before the
// local user list is asked.
// PREVENTS: a local account that overrules a server that said no.
func TestChainServerRejectionStillEndsLogin(t *testing.T) {
	remote := &fakeServers{onlyUp: answer(AuthResult{Source: "remote"}, ErrAuthRejected)}
	local := &fakeUserList{users: true, result: AuthResult{Authenticated: true, Source: SourceLocal}}
	chain := &ChainAuthenticator{Backends: []Authenticator{remote, local}}
	result, err := chain.Authenticate(AuthRequest{Username: "user", Password: "pass"})
	require.ErrorIs(t, err, ErrAuthRejected)
	assert.Equal(t, "remote", result.Source)
	assert.False(t, local.called)
}
