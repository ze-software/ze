//go:build linux

// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- the local address snapshot a drop rests on
package rsvpte

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
)

// VALIDATES: a netlink dump the kernel interrupted is asked again a bounded number of
// times, and only a complete answer is used.
// PREVENTS: an address change elsewhere in the table dropping an RSVP message.
func TestCompleteDumpRetriesInterruptedDump(t *testing.T) {
	refused := errors.New("netlink refused")
	for _, tc := range []struct {
		name        string
		interrupted int
		final       error
		wantDumps   int
		wantErr     error
	}{
		{"complete at once", 0, nil, 1, nil},
		{"complete on the last try", dumpRetries, nil, dumpRetries + 1, nil},
		{"never complete", dumpRetries + 1, nil, dumpRetries + 1, netlink.ErrDumpInterrupted},
		{"another error is not retried", 0, refused, 1, refused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dumps := 0
			entries, err := completeDump(func() ([]int, error) {
				dumps++
				if dumps <= tc.interrupted {
					return []int{dumps}, netlink.ErrDumpInterrupted
				}
				if tc.final != nil {
					return nil, tc.final
				}
				return []int{42}, nil
			})
			require.Equal(t, tc.wantDumps, dumps)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Empty(t, entries, "a torn answer is not returned")
				return
			}
			require.NoError(t, err)
			require.Equal(t, []int{42}, entries)
		})
	}
}
