// Design: docs/architecture/policyroute/policy-routing.md -- a listing that is read while the table changes

package nldump

import (
	"errors"
	"fmt"

	"github.com/vishvananda/netlink"
)

// attempts bounds how often Complete asks. Four covers a table that is merely
// churning; one that changes under four dumps is worth reporting.
const attempts = 4

// Complete repeats a dump while the kernel reports it interrupted: the table changed
// during the walk, so the answer can lack an entry the table holds. dump MUST answer
// netlink.ErrDumpInterrupted for such a dump, as the list functions of the netlink
// library do. When every attempt is interrupted, Complete answers that error and no
// entries.
func Complete[T any](dump func() ([]T, error)) ([]T, error) {
	for range attempts {
		entries, err := dump()
		if !errors.Is(err, netlink.ErrDumpInterrupted) {
			return entries, err
		}
	}
	return nil, fmt.Errorf("the table still changes after %d dumps: %w", attempts, netlink.ErrDumpInterrupted)
}
