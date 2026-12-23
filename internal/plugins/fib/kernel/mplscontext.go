// Design: docs/architecture/mpls/mpls-kernel.md -- private MPLS push contexts.
package fibkernel

import (
	"errors"
	"net/netip"

	"github.com/ze-software/ze/internal/core/iprule"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
)

// mplsContextMark and mplsContextMask select every mark of iprule.MPLSContextMarks.
// RSVP bypass tunnel IDs occupy the bits the mask leaves out. The owner-level
// unreachable rule covers this namespace even after its last private route is
// withdrawn.
var (
	mplsContextMark = iprule.MPLSContextMarks.First
	mplsContextMask = ^(iprule.MPLSContextMarks.First ^ iprule.MPLSContextMarks.Last)
)

// errTableZeroPushRefused guards fib-kernel against table-0 OpPush entries:
// table-0 IP pushes flow through sysrib rather than (mpls-fib, entry).
var errTableZeroPushRefused = errors.New("mpls-fib: table-0 push is refused; table-0 MPLS pushes flow through sysrib")

// mplsContextBackend acknowledges a push only after both route and selector are
// usable. Close removes each private context, but fixed namespace guards remain
// fail-closed across concurrent producer shutdown and owner restart.
type mplsContextBackend interface {
	addMPLSContext(RichRoute) error
	delMPLSContext(netip.Prefix, uint32) error
	mplsContextCount() int
}

func (f *fibKernel) addMPLSPushLocked(e *mplsfibevents.Entry) error {
	if e.TableID == 0 {
		return errTableZeroPushRefused
	}
	backend, ok := f.backend.(mplsContextBackend)
	if !ok {
		return errors.New("mpls-fib: backend cannot select private push contexts")
	}
	route := RichRoute{Prefix: e.FEC, NextHop: e.NextHop, Labels: e.OutLabels, TableID: e.TableID, PathMTU: e.PathMTU}
	return backend.addMPLSContext(route)
}
