// Design: docs/architecture/api/architecture.md -- a caller nobody authenticated may run nothing
// Related: types.go -- UnauthenticatedCaller and refuseEveryCommand under test
// Related: session.go -- APIEngine.OpenSession under test

package api

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/audit"
)

// VALIDATES: the identity of a request with no authenticated caller names
// nobody, is read-only, and carries an authorizer that refuses reads and writes.
// PREVENTS: a route registered without its login gate serving a request under
// an identity with no authorizer, which the dispatcher reads as "use the
// daemon's own policy" and an unconfigured policy allows.
//
// MUTATION: return true from refuseEveryCommand.Authorize, or drop ReadOnly or
// Authorizer from the identity UnauthenticatedCaller answers.
func TestUnauthenticatedCallerMayRunNothing(t *testing.T) {
	caller := UnauthenticatedCaller("192.0.2.1:4000", audit.REST)

	assert.Empty(t, caller.Username, "nobody logged in, so the identity must name nobody")
	assert.Equal(t, "192.0.2.1:4000", caller.RemoteAddr)
	assert.Equal(t, audit.REST, caller.Surface)
	assert.True(t, caller.ReadOnly)
	require.NotNil(t, caller.Authorizer)
	assert.False(t, caller.Authorizer.Authorize(caller.Username, caller.RemoteAddr, CommandShowConfigRunning, true), "read")
	assert.False(t, caller.Authorizer.Authorize(caller.Username, caller.RemoteAddr, "daemon reload", false), "write")
}

// VALIDATES: OpenSession refuses a caller marked read-only, whatever the
// command, before the opener runs.
// PREVENTS: a caller limited to reads opening an interactive session, whose
// input the engine cannot judge as read or write.
//
// Method: the auth checker allows everything, so the read-only mark is the only
// reason to refuse. The last call is the control: the same request from a
// caller without the mark reaches the opener, whose own error comes back.
//
// MUTATION: remove the caller.ReadOnly check from APIEngine.OpenSession.
func TestOpenSessionRefusesReadOnlyCaller(t *testing.T) {
	errReachedOpener := errors.New("the opener ran")
	var opened []string
	engine := NewAPIEngine(fakeExecutor(), fakeCommands(), allowAllAuth(), nil)
	engine.SetSessionOpener(func(_ context.Context, _ CallerIdentity, commandLine string, _ *SessionTerminal, _ SessionOutputFunc) (SessionHandle, error) {
		opened = append(opened, commandLine)
		return nil, errReachedOpener
	})

	for _, line := range []string{"daemon reload", "bgp summary"} {
		handle, err := engine.OpenSession(t.Context(), CallerIdentity{Username: "reader", ReadOnly: true}, SessionOpenRequest{Command: line}, nil)
		require.ErrorIs(t, err, ErrUnauthorized, "%q", line)
		assert.Nil(t, handle, "%q", line)
	}
	assert.Empty(t, opened, "a refused session reached the opener")

	_, err := engine.OpenSession(t.Context(), CallerIdentity{Username: "operator"}, SessionOpenRequest{Command: "daemon reload"}, nil)
	require.ErrorIs(t, err, errReachedOpener)
	assert.Equal(t, []string{"daemon reload"}, opened)
}
