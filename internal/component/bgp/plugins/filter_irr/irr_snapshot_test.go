package filter_irr

import (
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// irrRoute is one route as the chain hands it to the evaluator, carrying the
// route fields the filter reads.
func irrRoute(fields []byte) rpc.FilterRoute {
	return rpc.InputFilterRoute(&rpc.FilterUpdateInput{
		Filter: filterDefault, Direction: "import", Peer: readmitTestPeer, PeerAS: boundASN,
		Fields: withSession(testPeerName, "", fields),
	})
}

// evaluateWithin calls the evaluator on its own goroutine and fails the test
// when it has not answered within bound: the evaluator never waits.
func evaluateWithin(t *testing.T, plug *irrPlugin, fields []byte, bound time.Duration) *sdk.FilterUpdateOutput {
	t.Helper()
	answered := make(chan *sdk.FilterUpdateOutput, 1)
	go func() {
		route := irrRoute(fields)
		out, err := plug.evaluate(&route)
		if err != nil {
			t.Errorf("evaluate(%s): %v", fields, err)
		}
		answered <- out
	}()
	select {
	case out := <-answered:
		return out
	case <-time.After(bound):
		t.Fatalf("evaluate(%s) did not answer within %v: the evaluator waited", fields, bound)
		return nil
	}
}

// VALIDATES: AC-32 at the evaluator. An UPDATE that arrives while its ASN has
// no stored list yet is judged at once: the announced prefix takes the
// filter's on-error reject, the withdrawal in the same UPDATE is kept, and the
// prefix is held; once the irr plugin stores the list and its notice is read,
// the readmitter asks the peer for its routes again and the re-sent prefix is
// accepted (AC-5).
// PREVENTS: the evaluator blocking an engine goroutine on data not stored yet
// (R-8), the wait firstResolveWait bounded before D-12.
func TestIRRUnresolvedTakesOnError(t *testing.T) {
	engine := newFakeReadmitEngine()
	plug := readmitPlugin(t, "", engine, time.Hour)
	readStored(plug)

	out := evaluateWithin(t, plug, routeFields(map[string][]string{"ipv4/unicast": {"10.0.0.0/24"}},
		map[string][]string{"ipv4/unicast": {"198.51.100.0/24"}}), time.Second)
	if out.Action != sdk.FilterModify {
		t.Fatalf("unresolved verdict = %v, want modify keeping the withdrawal alone", out.Action)
	}
	if got := removedValues(t, out); !slices.Equal(got, []string{`"10.0.0.0/24"`}) {
		t.Fatalf("removes = %v, want the unjudged announcement 10.0.0.0/24 alone", got)
	}
	if got := plug.readmit.heldCount(); got != 1 {
		t.Fatalf("held = %d, want the rejected announcement held", got)
	}

	deliver(plug, testState(plug).storeList(t, "AS-TEST", "10.0.0.0/24"))
	select {
	case sent := <-engine.sent:
		if sent.peer != netip.MustParseAddr(readmitTestPeer) || sent.family != "ipv4/unicast" {
			t.Fatalf("ROUTE-REFRESH sent for %v, want %s ipv4/unicast", sent, readmitTestPeer)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no ROUTE-REFRESH after the list was published")
	}
	if out := evaluateWithin(t, plug, announceFields("10.0.0.0/24"), time.Second); out.Action != sdk.FilterAccept {
		t.Fatalf("re-sent in-list prefix = %v, want accept", out.Action)
	}
}

// VALIDATES: AC-34. A config reload that changes the ASN's as-set swaps the
// snapshot while UPDATEs are judged on other goroutines, and every route is
// judged wholly by one snapshot: the old list authorizes both prefixes and
// the new config has none, so the only answers are accept (old) and reject
// (new). A modify would mean one route read two lists. Run under -race, the
// swap and the reads share no unsynchronized state.
// PREVENTS: an evaluator reading the config and lists beside a reload that replaces them.
func TestIRRSnapshotSwap(t *testing.T) {
	tx := newTestTx(t)
	both := &irrPrefixList{entries: mustPrefixListFromIRR(t, irr.PrefixList{IPv4: []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/24"), netip.MustParsePrefix("10.1.0.0/24"),
	}})}
	resolveAs := func(asSet string) {
		if err := tx.Verify(irrSection(asSet)); err != nil {
			t.Errorf("verify %s: %v", asSet, err)
			return
		}
		if err := tx.Apply(); err != nil {
			t.Errorf("apply %s: %v", asSet, err)
			return
		}
		if asSet != "AS-OLD" {
			return
		}
		// AS-OLD resolves to both prefixes, published as the reader's apply does.
		tx.plug.mu.Lock()
		stateOf(tx.plug).list = both
		tx.plug.publishLocked()
		tx.plug.mu.Unlock()
	}
	if err := tx.Configure(irrSection("AS-NEW")); err != nil {
		t.Fatalf("configure: %v", err)
	}
	resolveAs("AS-OLD")

	var wg sync.WaitGroup
	stop := make(chan struct{})
	var accepted, rejected sync.Map
	for worker := range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				route := irrRoute(announceFields("10.0.0.0/24", "10.1.0.0/24"))
				out, err := tx.plug.evaluate(&route)
				if err != nil {
					t.Errorf("evaluate: %v", err)
					return
				}
				switch out.Action {
				case sdk.FilterAccept:
					accepted.Store(worker, true)
				case sdk.FilterReject:
					rejected.Store(worker, true)
				case sdk.FilterModify, sdk.FilterUnspecified, sdk.FilterWithdraw:
					t.Errorf("verdict %v %+v: one route was judged by two snapshots", out.Action, out.Sets)
					return
				}
			}
		})
	}
	for i := range 50 {
		if i%2 == 0 {
			resolveAs("AS-NEW")
			// The reload itself swapped the snapshot: AS-NEW has no list yet.
			route := irrRoute(announceFields("10.0.0.0/24", "10.1.0.0/24"))
			if out, err := tx.plug.evaluate(&route); err != nil || out.Action != sdk.FilterReject {
				t.Fatalf("after the reload to AS-NEW: %v %v, want reject: the reload did not swap the snapshot", out, err)
			}
		} else {
			resolveAs("AS-OLD")
		}
	}
	close(stop)
	wg.Wait()

	// After the last reload (AS-OLD, resolved) the snapshot is the new one.
	route := irrRoute(announceFields("10.0.0.0/24", "10.1.0.0/24"))
	if out, err := tx.plug.evaluate(&route); err != nil || out.Action != sdk.FilterAccept {
		t.Fatalf("after the last swap: %v %v, want accept by AS-OLD's list", out, err)
	}
}

// VALIDATES: D-10, AC-13. The Stage 1 declaration covers exactly the filter
// names referenceOf reads as the set of an AS number, AS<asn> with the number
// in 1..4294967295, so a reference with any other number fails config load
// against the declaration. The bare number is no name at all.
func TestIRRNamePatternCoversTheASNs(t *testing.T) {
	declared, err := registry.CompileFilterDeclarations(pluginName, filterDecls())
	if err != nil {
		t.Fatalf("declaration refused: %v", err)
	}
	covers := func(name string) bool {
		_, ok := registry.FindDeclaredFilter(declared, name)
		return ok
	}
	for _, name := range []string{"AS1", "AS65001", "AS4199999999", "AS4294967294", "AS4294967295", "AS999999999"} {
		if !covers(name) {
			t.Errorf("the declaration refuses %q, the set of an AS number", name)
		}
		if reference, err := referenceOf(pluginName + ":" + name); err != nil || reference != name {
			t.Errorf("referenceOf(%q) = %q, %v for a name the declaration covers", name, reference, err)
		}
	}
	for _, name := range []string{
		"AS0", "abc", "AS065001", "AS4294967296", "AS9999999999", "AS65001a", "", "AS",
		"0", "1", "65001", "4294967294", "4294967295", "4294967296",
	} {
		if covers(name) {
			t.Errorf("the declaration covers %q, which names no set", name)
		}
		if reference, err := referenceOf(pluginName + ":" + name); err == nil {
			t.Errorf("referenceOf(%q) = %q, want a refusal", name, reference)
		}
	}
	for digits := range 11 {
		name := "AS" + strings.Repeat("9", digits+1)
		_, err := referenceOf(pluginName + ":" + name)
		if covered := covers(name); covered != (err == nil) {
			t.Errorf("%q: the declaration covers=%v, referenceOf error=%v", name, covered, err)
		}
	}
}
