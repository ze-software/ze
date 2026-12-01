// Design: docs/architecture/api/process-protocol.md -- transaction-scoped restore input reads.
// Related: dispatch_state_test.go -- the normal SDK state dispatch over both transports.

package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/zefs"
)

// A historical raw record can have this spelling before the dispatcher reserves
// it for scoped reads. Even a native key grant must never authorize that fallback.
var restoreViewCollision = zefs.MustRegister(zefs.KeyEntry{
	Pattern:     "meta/filter-restore-view/operation-test/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	Description: "Fixture key for the collision with a scoped restore input read",
	Private:     true,
})

// VALIDATES: A scoped request without an enrolled, live transaction refuses on both plugin transports.
// PREVENTS: The dispatcher serving a similarly named native record to a stale restore input reader.
func TestRestoreViewNeverReadsOrdinaryStorage(t *testing.T) {
	const owner = "restore-view-collision-test"
	statestore.RegisterPluginKeys(owner, restoreViewCollision, zefs.KeyIRRSet)
	for _, direct := range []bool{false, true} {
		name := "socket"
		if direct {
			name = "direct"
		}
		t.Run(name, func(t *testing.T) {
			p := stateRPCClientAs(t, direct, owner)
			useStateTestStore(t)
			ctx, cancel := stateRPCContext(t)
			defer cancel()

			ordinary := zefs.KeyIRRSet.Key("AS-RESTORE-TEST")
			require.NoError(t, statestore.Write(ordinary, []byte("ordinary input")))
			require.NoError(t, statestore.Write(restoreViewCollision.Key(), []byte("ordinary collision")))
			data, found, err := p.StateGet(ctx, ordinary)
			require.NoError(t, err)
			require.True(t, found)
			assert.Equal(t, []byte("ordinary input"), data)

			data, found, err = p.StateGet(ctx, restoreViewCollision.Key())
			require.Error(t, err)
			assert.False(t, found)
			assert.Empty(t, data)
		})
	}
}

// VALIDATES: Write operations cannot use the scoped restore input namespace even with a native grant.
// PREVENTS: A scoped token falling through to ordinary mutation of the store.
func TestRestoreViewNeverMutatesOrdinaryStorage(t *testing.T) {
	const owner = "restore-view-write-test"
	statestore.RegisterPluginKeys(owner, restoreViewCollision)
	p := stateRPCClientAs(t, false, owner)
	useStateTestStore(t)
	ctx, cancel := stateRPCContext(t)
	defer cancel()

	key := restoreViewCollision.Key()
	native := []byte{0, 0, 0, 7}
	require.NoError(t, statestore.Write(key, native))

	assert.Error(t, p.StatePut(ctx, key, []byte{0, 0, 0, 8}))
	_, err := p.StateIncrement(ctx, key)
	assert.Error(t, err)
	assert.Error(t, p.StateRemove(ctx, key))
	data, found, err := statestore.Read(key)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, native, data)
}
