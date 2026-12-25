package instancekey_test

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/instancekey"
)

// VALIDATES: a list of keys has one order: the default instance first, then the
// named ones by name, and the plugins of one instance by name.
// PREVENTS: a list that a person reads changing its order from one answer to
// the next, or mixing the plugins of two instances.
//
// MUTATION: drop one of the two IsDefault checks of Compare, or compare the
// names before the scopes.
func TestKeysAreInOneOrder(t *testing.T) {
	amber, red := named(t, "amber"), named(t, "red")
	want := []instancekey.Key{
		pair(t, instancekey.Default(), "rib"),
		pair(t, instancekey.Default(), "role"),
		pair(t, amber, "role"),
		pair(t, red, "bgp"),
		pair(t, red, "role"),
	}
	reversed := slices.Clone(want)
	slices.Reverse(reversed)
	for _, start := range [][]instancekey.Key{want, reversed, {want[2], want[4], want[0], want[3], want[1]}} {
		got := slices.Clone(start)
		slices.SortFunc(got, instancekey.Key.Compare)
		if !slices.Equal(got, want) {
			t.Errorf("sorted %v: %v, want %v", start, got, want)
		}
	}
}
