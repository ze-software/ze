// Design: docs/architecture/pool-architecture.md -- a route holds its path and one shared list of its other attributes
// Related: attributes.go -- the readers these call
// Related: bundle.go -- attributeList

package storage

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
)

// storedRoute stores a route that carries attrs, each a whole path attribute.
// The caller MUST release it.
func storedRoute(t testing.TB, attrs ...[]byte) RouteEntry {
	t.Helper()
	entry, err := ParseAttributes(concat(attrs...))
	require.NoError(t, err)
	return entry
}

// listOf is the stored attribute list of the route.
func listOf(t testing.TB, entry *RouteEntry) attributeList {
	t.Helper()
	list, err := entry.storedList()
	require.NoError(t, err)
	return list
}

// asPathOf is the stored AS_PATH value of the route.
func asPathOf(t testing.TB, entry *RouteEntry) []byte {
	t.Helper()
	path, err := entry.AppendASPath(nil)
	require.NoError(t, err)
	return path
}

// valueOf is the octets one reader of Attributes answers with.
func valueOf(t testing.TB, read func() ([]byte, error)) []byte {
	t.Helper()
	value, err := read()
	require.NoError(t, err)
	return value
}

// requireValueFreed expects that nothing holds the value any more. The caller
// drains first (requireNothingWaits), because a release does not free at once. A
// table refuses one more reference to a freed value, and only to that.
func requireValueFreed[K any](t testing.TB, table *attrtable.Values[K], ref attrtable.ValueRef[K], what string) {
	t.Helper()
	require.ErrorIs(t, table.Retain(ref), attrtable.ErrNotHeld, what)
}

// retainStoredPath is paths.Retain for a test whose own routes are named paths.
func retainStoredPath(ref ASPathRef) error { return paths.Retain(ref) }

// requireStoredPath expects that something still holds the AS_PATH.
func requireStoredPath(t testing.TB, ref ASPathRef, what string) {
	t.Helper()
	require.NoError(t, retainStoredPath(ref), what)
	require.NoError(t, paths.Release(ref))
}

// requireNothingWaits frees everything that was released.
func requireNothingWaits(t testing.TB) {
	t.Helper()
	require.Zero(t, pool.DrainForTest(), "a marked read did not end")
}
