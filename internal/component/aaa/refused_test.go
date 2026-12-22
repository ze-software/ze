package aaa

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestRefusedIsAJudgement asks about each answer an Authenticator gives.
//
// VALIDATES: only a backend that judged the credentials wrong refused them.
// PREVENTS: a login nobody judged counted as a wrong password.
func TestRefusedIsAJudgement(t *testing.T) {
	accepted := AuthResult{Authenticated: true}
	assert.False(t, Refused(accepted, nil))
	assert.True(t, Refused(AuthResult{}, nil))
	assert.True(t, Refused(AuthResult{}, ErrAuthRejected))
	assert.True(t, Refused(AuthResult{}, fmt.Errorf("radius: %w", ErrAuthRejected)))
	assert.False(t, Refused(AuthResult{}, errors.New("radius: no answer")))
}

// TestRefusedByAChain asks about the answer of a chain whose remote server does
// not answer.
//
// VALIDATES: the login is refused when the next backend judged the credentials
// wrong, and is not when no backend judged them.
// PREVENTS: unlimited guesses at local passwords while a remote server is down.
func TestRefusedByAChain(t *testing.T) {
	silent := &fakeBackend{err: errors.New("radius: no answer")}
	local := &fakeBackend{err: ErrAuthRejected}

	judged := &ChainAuthenticator{Backends: []Authenticator{silent, local}}
	assert.True(t, Refused(judged.Authenticate(AuthRequest{Username: "alice"})))

	unjudged := &ChainAuthenticator{Backends: []Authenticator{silent, silent}}
	assert.False(t, Refused(unjudged.Authenticate(AuthRequest{Username: "alice"})))
}
