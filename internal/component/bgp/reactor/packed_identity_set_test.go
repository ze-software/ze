// Design: docs/architecture/behavior/fsm-established.md -- the received route set of every family
// Related: packed_identity_set.go -- the set under test
package reactor

import (
	"maps"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// packedMembers lists a packed set's identities in ascending order.
func packedMembers(p *packedIdentitySet) []uint64 {
	var out []uint64
	p.each(func(k uint64) { out = append(out, k) })
	slices.Sort(out)
	return out
}

// VALIDATES: AC-7 -- the packed identity set answers as a Go map given the same
// operations does: each insert and remove result, the size and a membership
// probe after every operation, and the contents at the end, identity 0
// included, across growth and backward-shift deletion at up to 3/4 load.
// PREVENTS: a removal breaking a probe chain, which would hide a held identity
// and let routes-received drift from the routes the peer holds.
func TestPackedIdentitySetMatchesMap(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	var set packedIdentitySet
	ref := make(map[uint64]struct{})
	for op := range 200_000 {
		k := uint64(rng.IntN(3000))
		_, held := ref[k]
		if rng.IntN(2) == 0 {
			if got := set.insert(k); got == held {
				t.Fatalf("op %d: insert(%d) = %v with the identity held = %v", op, k, got, held)
			}
			ref[k] = struct{}{}
		} else {
			if got := set.remove(k); got != held {
				t.Fatalf("op %d: remove(%d) = %v with the identity held = %v", op, k, got, held)
			}
			delete(ref, k)
		}
		if set.len() != len(ref) {
			t.Fatalf("op %d: len %d, want %d", op, set.len(), len(ref))
		}
		probe := uint64(rng.IntN(3000))
		if _, want := ref[probe]; set.has(probe) != want {
			t.Fatalf("op %d: has(%d) = %v, want %v", op, probe, !want, want)
		}
	}
	require.Equal(t, slices.Sorted(maps.Keys(ref)), packedMembers(&set))
}

// VALIDATES: AC-7 -- a nil set answers as an empty one, so a family that never
// received a packed identity needs no table.
// PREVENTS: a withdrawal for an unseen family allocating a set or panicking.
func TestPackedIdentitySetNilIsEmpty(t *testing.T) {
	var set *packedIdentitySet
	require.Zero(t, set.len())
	require.False(t, set.has(1))
	require.False(t, set.remove(1))
	require.Empty(t, packedMembers(set))
}
