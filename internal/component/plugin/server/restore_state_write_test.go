package server

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

// A queued socket request counts before its storage handler runs. Rebasing
// must wait for that request and refuse a later mutation from the same owner.
func TestFilterRestoreDrainsAdmittedStateWrite(t *testing.T) {
	const owner = "filter-restore-state-writer-test"
	statestore.RegisterPluginKeys(owner, restoreViewCollision, zefs.KeyIRRSet)
	useStateTestStore(t)
	s := newTestReloadServer(t, &mockReloadReactor{}, nil)
	s.procManager.Store(process.NewProcessManager(nil))
	proc, conn, p := newRestoreViewSocket(t, s, owner, owner)
	other, otherConn, _ := newRestoreViewSocket(t, s, "independent-state-writer", "independent-state-writer")
	ctx, finish, err := s.admitStateWrite(t.Context(), proc, conn, rpc.MethodStatePut)
	require.NoError(t, err)
	t.Cleanup(finish)
	joined := make(chan func(), 1)
	go func() {
		release, _ := s.stateWrites.freeze(t.Context(), []string{owner})
		joined <- release
	}()
	require.Eventually(t, func() bool {
		s.stateWrites.Lock()
		defer s.stateWrites.Unlock()
		return s.stateWrites.owners[owner].frozen
	}, time.Second, time.Millisecond)
	select {
	case <-joined:
		t.Fatal("fence acknowledged before the admitted write ran")
	default:
	}
	_, otherFinish, err := s.admitStateWrite(t.Context(), other, otherConn, rpc.MethodStatePut)
	require.NoError(t, err)
	otherFinish()
	key := zefs.KeyIRRSet.Key("AS-RESTORE-WRITE-TEST")
	require.Error(t, p.StatePut(t.Context(), key, []byte("new unauthorized publication")))
	params, err := json.Marshal(rpc.StateInput{Key: key, Data: []byte("admitted prior publication")})
	require.NoError(t, err)
	result, err := s.opStatePut(withStateReadConnection(ctx, rpc.MethodStatePut, conn), proc, params)
	require.NoError(t, err)
	stateOut, ok := result.(rpc.StateOutput)
	require.True(t, ok, "expected rpc.StateOutput, got %T", result)
	require.Equal(t, rpc.StateOK, stateOut.Status)
	var release func()
	select {
	case release = <-joined:
	case <-t.Context().Done():
		t.Fatal("fence did not acknowledge the completed write")
	}
	require.NotNil(t, release)
	require.Error(t, p.StateRemove(t.Context(), key))
	release()
	require.NoError(t, p.StatePut(t.Context(), key, []byte("publication after settlement")))
}
