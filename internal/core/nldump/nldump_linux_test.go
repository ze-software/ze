package nldump

import (
	"errors"
	"testing"

	"github.com/vishvananda/netlink"
)

// VALIDATES: Complete asks again after an interrupted dump and gives the whole one,
// gives up after four with an error and no entries, and passes any other error on at
// once.
// PREVENTS: a caller that acts on a list with an entry missing, and an endless read of
// a table that never rests.
func TestComplete(t *testing.T) {
	other := errors.New("other failure")
	cases := map[string]struct {
		interrupted int
		then        error
		calls       int
		want        error
	}{
		"a quiet table":      {0, nil, 1, nil},
		"three changes":      {3, nil, 4, nil},
		"no rest":            {9, nil, 4, netlink.ErrDumpInterrupted},
		"another failure":    {0, other, 1, other},
		"a change, then one": {1, other, 2, other},
	}
	for name, tc := range cases {
		calls := 0
		entries, err := Complete(func() ([]int, error) {
			calls++
			if calls <= tc.interrupted {
				return []int{1}, netlink.ErrDumpInterrupted
			}
			if tc.then != nil {
				return nil, tc.then
			}
			return []int{1, 2}, nil
		})
		if !errors.Is(err, tc.want) || calls != tc.calls {
			t.Errorf("%s: %d calls, error %v; want %d, %v", name, calls, err, tc.calls, tc.want)
		}
		wantEntries := 2
		if tc.want != nil {
			wantEntries = 0
		}
		if len(entries) != wantEntries {
			t.Errorf("%s: entries %v, want %d", name, entries, wantEntries)
		}
	}
}
