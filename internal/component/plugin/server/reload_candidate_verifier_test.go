// Design: docs/architecture/api/process-protocol.md -- Config Reload Protocol
// Related: reload.go -- reloadConfig calling config.RunCandidateVerifiers before apply

package server

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
)

const candidateVerifierTestMarker = "candidate-verifier-test-marker"

var (
	reloadCandidateVerifierOnce sync.Once
	reloadCandidateVerifierMu   sync.Mutex
	reloadCandidateVerifierErr  error
)

func installReloadCandidateVerifier(t *testing.T, err error) {
	t.Helper()
	reloadCandidateVerifierOnce.Do(func() {
		if regErr := config.RegisterCandidateVerifier("test-reload-candidate-verifier", func(_, candidate map[string]any) error {
			if _, ok := candidate[candidateVerifierTestMarker]; !ok {
				return nil
			}
			reloadCandidateVerifierMu.Lock()
			defer reloadCandidateVerifierMu.Unlock()
			return reloadCandidateVerifierErr
		}); regErr != nil {
			panic("BUG: register test reload candidate verifier: " + regErr.Error())
		}
	})
	reloadCandidateVerifierMu.Lock()
	reloadCandidateVerifierErr = err
	reloadCandidateVerifierMu.Unlock()
	t.Cleanup(func() {
		reloadCandidateVerifierMu.Lock()
		reloadCandidateVerifierErr = nil
		reloadCandidateVerifierMu.Unlock()
	})
}

// TestReloadCandidateVerifier verifies that reloadConfig aborts before any
// transaction apply when a registered candidate verifier rejects the transition.
//
// VALIDATES: reloadConfig runs config.RunCandidateVerifiers after diffing and
// before bus mutation or runTxCoordinatorWithDeferred, returning the verifier
// error while leaving the reactor's running tree untouched.
// PREVENTS: a daemon reload applying a config transition that static validate
// and editor commit refuse.
func TestReloadCandidateVerifier(t *testing.T) {
	running := map[string]any{"bgp": map[string]any{"router-id": "192.0.2.1"}}
	reactor := &mockReloadReactor{tree: running}
	s := newTestReloadServer(t, reactor, nil)

	refused := errors.New("candidate verifier refused reload")
	installReloadCandidateVerifier(t, refused)

	candidate := map[string]any{
		candidateVerifierTestMarker: map[string]any{"enabled": "true"},
		"bgp":                       map[string]any{"router-id": "192.0.2.2"},
	}
	err := s.ReloadConfig(context.Background(), candidate)

	require.Error(t, err)
	assert.ErrorIs(t, err, refused)
	reactor.mu.Lock()
	defer reactor.mu.Unlock()
	assert.Nil(t, reactor.applyTree, "a refused reload must not reconcile the reactor")
	assert.Nil(t, reactor.setTree, "a refused reload must not republish the running tree")
	assert.Equal(t, running, reactor.tree, "running tree must remain unchanged")
	assert.Nil(t, s.reload.configOwner(), "a refused reload must not own the running configuration")
}

// VALIDATES: spec-bgp-local-address-lifecycle AC-7: a revert and the return
// after a rejected commit give the candidate verifiers no previous tree, and a
// commit gives them the running one.
// PREVENTS: a confirm timeout that a check on a removed address refuses.
//
// MUTATION: pass running for each cause in reloadConfig, and the two returns see
// a previous tree. Pass nil for each cause, and the commit sees none.
func TestCandidateVerifiersOnReturnGetNoPrevious(t *testing.T) {
	const marker = "candidate-verifier-return-marker"
	stop := errors.New("seen")
	var sawPrevious bool
	require.NoError(t, config.RegisterCandidateVerifier("test-return-verifier", func(previous, candidate map[string]any) error {
		if _, ok := candidate[marker]; !ok {
			return nil
		}
		sawPrevious = previous != nil
		return stop
	}))
	for _, tc := range []struct {
		cause transaction.ReloadCause
		want  bool
	}{
		{transaction.ReloadApplies, true},
		{transaction.ReloadReverts, false},
		{transaction.ReloadRejected, false},
	} {
		sawPrevious = !tc.want
		reactor := &mockReloadReactor{tree: map[string]any{"bgp": map[string]any{"router-id": "192.0.2.1"}}}
		s := newTestReloadServer(t, reactor, nil)
		ctx := transaction.WithReloadOrigin(context.Background(), transaction.ReloadOrigin{Cause: tc.cause})
		err := s.ReloadConfig(ctx, map[string]any{
			marker: map[string]any{"enabled": "true"},
			"bgp":  map[string]any{"router-id": "192.0.2.2"},
		})
		require.ErrorIs(t, err, stop)
		assert.Equal(t, tc.want, sawPrevious, "cause %v", tc.cause)
	}
}
