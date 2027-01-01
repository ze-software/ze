// Design: docs/architecture/mpls/mpls-kernel.md -- a listing beside a route write
// Related: nexthop_object_linux.go -- nexthopManager.dumpAndSync, the code under test

package fibkernel

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
)

// lateWriteKernel runs afterDump when the kernel has answered a nexthop dump and the
// caller does not have the answer yet.
type lateWriteKernel struct {
	*fakeNexthopKernel
	afterDump func()
}

func (k *lateWriteKernel) DumpNexthops() ([]dumpedNexthop, error) {
	dumped, err := k.fakeNexthopKernel.DumpNexthops()
	if run := k.afterDump; run != nil {
		k.afterDump = nil
		run()
	}
	return dumped, err
}

// TestListingKeepsAGroupCreatedDuringIt writes a multipath route while a listing of
// the routes, as the drift check makes one, reads the nexthop objects.
//
// VALIDATES: the cache still knows the group and the members of that route after the
// listing.
// PREVENTS: a listing that makes Ze forget a group it just created, so that the next
// route creates a second one and nothing deletes the first.
// Red when: dumpAndSync takes the lock after the dump.
func TestListingKeepsAGroupCreatedDuringIt(t *testing.T) {
	kernel := &lateWriteKernel{fakeNexthopKernel: newFakeNexthopKernel()}
	backend, _ := newFakeNHBackend(kernel.fakeNexthopKernel)
	backend.nhOps = kernel

	written := make(chan error, 1)
	kernel.afterDump = func() {
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			written <- backend.addRichRoute(RichRoute{
				Prefix: netip.MustParsePrefix("10.40.0.0/24"), NextHop: netip.MustParseAddr("192.0.2.1"),
				TableID: mainTableID, Distance: 20,
				ECMPPaths: []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("192.0.2.2")}},
			})
		}()
		// The write waits for the listing. Without the lock it ends here.
		select {
		case <-ended:
		case <-time.After(200 * time.Millisecond):
		}
	}

	_, err := backend.listZeRoutes()
	require.NoError(t, err)
	select {
	case err := <-written:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("the route was not written")
	}

	mgr, _ := backend.ensureNexthopManager()
	mgr.mu.Lock()
	defer mgr.mu.Unlock()
	assert.Len(t, mgr.groups, 1, "the listing made Ze forget the group")
	assert.Len(t, mgr.members, 2, "the listing made Ze forget the members")
}
