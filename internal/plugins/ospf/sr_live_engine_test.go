// Design: docs/architecture/wire/ospf.md -- OSPF Segment Routing Adj-SID lifecycle.
// Related: sr_adjsid.go -- srAllocateAdjSID and reconcileSRAdjacencies, the code these tests drive.
// Related: instance.go -- reconcile, the reload step of one engine.
// Related: sr_release_test.go -- the graceful-restart tests, which use the same engine.
//
// VALIDATES: the Adj-SID of a neighbor that is already Full follows a config reload, and a
// neighbor that left Full meanwhile gets none.
// PREVENTS: an Adj-SID advertised from a block a reload removed, or for a lost neighbor.
package ospf

import (
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/transport"
)

// srLive is one OSPFv2 engine running on an open eth0 (192.0.2.1/24, point-to-point), whose
// label entries go to a capture bus. Its SPF timer is an hour, so SPF runs only when a test
// calls it, on the test's goroutine.
type srLive struct {
	*engine
	running ospfTransactionConfig
}

// newSRLive starts the engine from a config whose segment-routing block is segmentRouting.
// Its caller MUST NOT run in parallel: the interface backend and srWire are process-wide.
func newSRLive(t *testing.T, bus *srCaptureBus, segmentRouting string) *srLive {
	t.Helper()
	srTestReset(t)
	resetOpaqueConsumers()
	t.Cleanup(resetOpaqueConsumers)
	installOSPFAddressBackend(t)
	l := &srLive{engine: newEngine(transport.New(&fakeBackend{}))}
	t.Cleanup(l.shutdown)
	l.srInstaller = newTestInstaller(bus)
	l.srAdj.fib = l.srInstaller.fib // one srFIB per engine, as initSPFWithLocRIB wires it
	next := parseOwnSIDReload(t, segmentRouting, uint32(time.Hour/time.Millisecond))
	installSegmentRouting(&l.running, &next)
	l.running = next
	l.setConfig(next.cfg)
	if err := l.openInterfaces(); err != nil {
		t.Fatalf("openInterfaces: %v", err)
	}
	return l
}

// reload applies a config that differs in its segment-routing block alone, with the two
// calls runOSPFEngine makes for a running engine.
func (l *srLive) reload(t *testing.T, segmentRouting string) {
	t.Helper()
	next := parseOwnSIDReload(t, segmentRouting, uint32(time.Hour/time.Millisecond))
	installSegmentRouting(&l.running, &next)
	l.running = next
	l.reconcile(next.cfg)
}

// neighborFull brings 10.0.0.2 to Full through the neighbor state machine.
func (l *srLive) neighborFull(t *testing.T) {
	t.Helper()
	driveNeighborFull(t, l.engine, ownSIDPeer, netip.MustParseAddr(bfdTestPeerAddr))
}

// ownPrefixAdvertised waits until this router's Router-LSA carries 192.0.2.0/24.
func (l *srLive) ownPrefixAdvertised(t *testing.T) {
	t.Helper()
	waitFor(t, func() bool {
		l.originateSelfLSAs()
		for _, adv := range l.selfPrefixAdverts(ownSIDSelf) {
			if adv.prefix == netip.MustParsePrefix("192.0.2.0/24") {
				return true
			}
		}
		return false
	})
}

// TestSRReloadReconcilesAdjSIDs proves a reload reaches a neighbor that is already Full:
// enabling the SRLB gives it an Adj-SID, moving the SRLB moves the label, and removing
// Segment Routing withdraws it. Method: one adjacency brought Full with no SR config, then
// engine.reconcile with each config. Without its reconcileSRAdjacencies call the neighbor
// never gets a label.
func TestSRReloadReconcilesAdjSIDs(t *testing.T) {
	l := newSRLive(t, &srCaptureBus{}, "")
	l.neighborFull(t)
	if adj, ok := l.srAdj.adjFor(bfdTestIface, ownSIDPeer); ok {
		t.Fatalf("precondition: Adj-SID %+v with no Segment Routing config", adj)
	}

	for _, step := range []struct {
		srlb  string
		label uint32
	}{
		{`{"lower-bound":15000,"upper-bound":15009}`, 15000},
		{`{"lower-bound":17000,"upper-bound":17009}`, 17000},
	} {
		l.reload(t, `"segment-routing":{"enabled":true,"srgb":{"lower-bound":16000,"upper-bound":16999},"srlb":`+step.srlb+`},`)

		adj, ok := l.srAdj.adjFor(bfdTestIface, ownSIDPeer)
		if !ok || adj.Label != step.label {
			t.Fatalf("Adj-SID = %+v (present %v), want the first label of the SRLB at %d", adj, ok, step.label)
		}
		pops, _ := ownSIDWanted(l.srAdj.fib)
		if _, wanted := pops[step.label]; len(pops) != 1 || !wanted {
			t.Fatalf("wanted pops = %+v, want %d alone", pops, step.label)
		}
	}

	l.reload(t, "")
	if adj, ok := l.srAdj.adjFor(bfdTestIface, ownSIDPeer); ok {
		t.Fatalf("Adj-SID %+v survives the removal of Segment Routing", adj)
	}
	if left := srWire.adjList(ownSIDSelf); len(left) != 0 {
		t.Fatalf("Adj-SIDs still advertised after the removal: %+v", left)
	}
	if pops, _ := ownSIDWanted(l.srAdj.fib); len(pops) != 0 {
		t.Fatalf("pops still wanted after the removal: %+v", pops)
	}
}

// TestSRAdjSIDNotKeptForALostNeighbor proves a neighbor that left Full after its state was
// read gets no Adj-SID (RFC 8665 Section 7.4.1). Method: the neighbor is Full and lost while
// there is no SRLB, so its loss withdraws nothing, then the allocation a reload decided on
// the older state runs.
func TestSRAdjSIDNotKeptForALostNeighbor(t *testing.T) {
	l := newSRLive(t, &srCaptureBus{}, "")
	l.neighborFull(t)
	l.neighbors.NeighborDown(bfdTestIface, ownSIDPeer)
	if _, known := l.neighbors.NeighborAddress(bfdTestIface, ownSIDPeer); !known {
		t.Fatal("precondition: the lost neighbor has no address, so the allocation stops before it")
	}
	next := parseOwnSIDReload(t, srLiveConfig, 1)
	installSegmentRouting(&l.running, &next)

	l.srAllocateAdjSID(bfdTestIface, ownSIDPeer)

	if adj, ok := l.srAdj.adjFor(bfdTestIface, ownSIDPeer); ok {
		t.Fatalf("Adj-SID %+v held for a neighbor that is not Full", adj)
	}
	if pops, _ := ownSIDWanted(l.srAdj.fib); len(pops) != 0 {
		t.Fatalf("wanted pops = %+v, want none", pops)
	}
	if n := l.srAdj.alloc.InUse(); n != 0 {
		t.Fatalf("%d SRLB labels in use, want the label freed", n)
	}
}

// srLiveConfig has an SRLB at 15000 and a no-php Prefix-SID whose label is 16200 for the
// subnet of eth0.
const srLiveConfig = `"segment-routing":{"enabled":true,"srgb":{"lower-bound":16000,"upper-bound":16999},` +
	`"srlb":{"lower-bound":15000,"upper-bound":15009},` +
	`"prefix-sid":{"192.0.2.0/24":{"index":200,"no-php":true}}},`
