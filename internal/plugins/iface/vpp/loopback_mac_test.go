// Design: docs/research/vpp-deployment-reference.md -- deterministic VPP loopback MAC derivation

package ifacevpp

import (
	"crypto/sha256"
	"errors"
	"strconv"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ethernet_types"
	interfaces "go.fd.io/govpp/binapi/interface"

	"github.com/ze-software/ze/internal/component/iface"
)

const (
	testLoopbackMachineA   = "node-a"
	testLoopbackMachineB   = "node-b"
	testLoopbackName0      = "lo0"
	testLoopbackName1      = "lo1"
	testDefaultLoopbackStr = "de:ad:00:00:00:00"
)

var vppDefaultLoopbackMAC = ethernet_types.MacAddress{0xde, 0xad, 0x00, 0x00, 0x00, 0x00}

func assertValidDerivedLoopbackMAC(t *testing.T, label string, mac ethernet_types.MacAddress) {
	t.Helper()
	if mac == (ethernet_types.MacAddress{}) {
		t.Errorf("%s: got all-zero MAC", label)
	}
	if mac == vppDefaultLoopbackMAC {
		t.Errorf("%s: got VPP default MAC %v", label, mac)
	}
	if mac[0]&0x02 == 0 {
		t.Errorf("%s: locally-administered bit (0x02) not set in %v", label, mac)
	}
	if mac[0]&0x01 != 0 {
		t.Errorf("%s: multicast bit (0x01) set in %v", label, mac)
	}
}

func collectCreateLoopbacks(msgs []api.Message) []*interfaces.CreateLoopback {
	var out []*interfaces.CreateLoopback
	for _, msg := range msgs {
		if req, ok := msg.(*interfaces.CreateLoopback); ok {
			out = append(out, req)
		}
	}
	return out
}

func fakeVPPCreateLoopbacks(vpp *fakeVPP) []*interfaces.CreateLoopback {
	vpp.mu.Lock()
	defer vpp.mu.Unlock()
	return collectCreateLoopbacks(vpp.requests)
}

// TestDeriveLoopbackMACProperties covers the deterministic loopback MAC
// derivation properties.
//
// VALIDATES: spec-vpp-loopback-mac AC-1, AC-2 -- SHA-256 over NUL-separated
// domain, machine ID, and name truncated to 6 bytes with (b0 | 0x02) &^ 0x01;
// deterministic, locally-administered, unicast, non-zero, distinct from
// de:ad:00:00:00:00, and distinct across machine IDs, names, and concatenation
// boundaries.
// PREVENTS: VPP's de:ad:00:00:00:<n> collision across nodes, multicast/zero
// MACs copied verbatim by VPP, and ("ab","c") vs ("a","bc") collisions.
func TestDeriveLoopbackMACProperties(t *testing.T) {
	sum := sha256.Sum256([]byte("ze:vpp:loopback-mac:v1\x00node-a\x00lo0"))
	var want ethernet_types.MacAddress
	copy(want[:], sum[:6])
	want[0] = (want[0] | 0x02) &^ 0x01

	gotA0 := deriveLoopbackMAC(testLoopbackMachineA, testLoopbackName0)
	if gotA0 != want {
		t.Fatalf("deriveLoopbackMAC(%q, %q) = %v, want %v", testLoopbackMachineA, testLoopbackName0, gotA0, want)
	}
	if again := deriveLoopbackMAC(testLoopbackMachineA, testLoopbackName0); again != gotA0 {
		t.Fatalf("non-deterministic derivation: %v != %v", again, gotA0)
	}

	gotB0 := deriveLoopbackMAC(testLoopbackMachineB, testLoopbackName0)
	if gotB0 == gotA0 {
		t.Errorf("distinct machine IDs produced identical MAC %v", gotA0)
	}
	gotA1 := deriveLoopbackMAC(testLoopbackMachineA, testLoopbackName1)
	if gotA1 == gotA0 {
		t.Errorf("distinct interface names produced identical MAC %v", gotA0)
	}
	if left, right := deriveLoopbackMAC("ab", "c"), deriveLoopbackMAC("a", "bc"); left == right {
		t.Errorf("NUL boundary collision: (%q,%q) and (%q,%q) both produced %v", "ab", "c", "a", "bc", left)
	}

	samples := [][2]string{
		{testLoopbackMachineA, testLoopbackName0},
		{testLoopbackMachineB, testLoopbackName0},
		{testLoopbackMachineA, testLoopbackName1},
		{"", testLoopbackName0},
		{"ab", "c"},
		{"a", "bc"},
	}
	for _, sample := range samples {
		mac := deriveLoopbackMAC(sample[0], sample[1])
		assertValidDerivedLoopbackMAC(t, sample[0]+"/"+sample[1], mac)
	}
	for i := range 64 {
		name := "lo" + strconv.Itoa(i)
		assertValidDerivedLoopbackMAC(t, name, deriveLoopbackMAC(testLoopbackMachineA, name))
	}
}

// TestCreateDummySendsDerivedMAC covers CreateDummy populating CreateLoopback
// with the derived MAC across nodes, names, and delete/recreate cycles.
//
// VALIDATES: spec-vpp-loopback-mac AC-1, AC-2 -- CreateDummy sends exact
// deriveLoopbackMAC(machineID, name) bytes in CreateLoopback.MacAddress,
// distinct across machine IDs and names, and identical after delete+recreate.
// PREVENTS: CreateDummy sending an all-zero MacAddress and falling back to
// VPP's de:ad:00:00:00:<n> default.
func TestCreateDummySendsDerivedMAC(t *testing.T) {
	chA := &progChannel{loopbackIndex: 10}
	bA := &vppBackendImpl{
		ch: chA,
		backendState: &backendState{
			names:       newNameMap(),
			machineIDFn: func() string { return testLoopbackMachineA },
		},
	}

	if err := bA.CreateDummy(testLoopbackName0); err != nil {
		t.Fatalf("CreateDummy(%s) on node-a: %v", testLoopbackName0, err)
	}
	if err := bA.CreateDummy(testLoopbackName1); err != nil {
		t.Fatalf("CreateDummy(%s) on node-a: %v", testLoopbackName1, err)
	}
	if err := bA.DeleteInterface(testLoopbackName0); err != nil {
		t.Fatalf("DeleteInterface(%s) on node-a: %v", testLoopbackName0, err)
	}
	if err := bA.CreateDummy(testLoopbackName0); err != nil {
		t.Fatalf("recreate CreateDummy(%s) on node-a: %v", testLoopbackName0, err)
	}

	createsA := collectCreateLoopbacks(chA.requests)
	if len(createsA) != 3 {
		t.Fatalf("node-a CreateLoopback count = %d, want 3", len(createsA))
	}
	wantA0 := deriveLoopbackMAC(testLoopbackMachineA, testLoopbackName0)
	wantA1 := deriveLoopbackMAC(testLoopbackMachineA, testLoopbackName1)
	if createsA[0].MacAddress != wantA0 {
		t.Errorf("first lo0 MAC = %v, want %v", createsA[0].MacAddress, wantA0)
	}
	assertValidDerivedLoopbackMAC(t, "node-a/lo0", createsA[0].MacAddress)
	if createsA[1].MacAddress != wantA1 {
		t.Errorf("lo1 MAC = %v, want %v", createsA[1].MacAddress, wantA1)
	}
	if createsA[1].MacAddress == createsA[0].MacAddress {
		t.Errorf("lo0 and lo1 received identical MAC %v", createsA[0].MacAddress)
	}
	if createsA[2].MacAddress != wantA0 {
		t.Errorf("recreated lo0 MAC = %v, want %v", createsA[2].MacAddress, wantA0)
	}

	chB := &progChannel{loopbackIndex: 10}
	bB := &vppBackendImpl{
		ch: chB,
		backendState: &backendState{
			names:       newNameMap(),
			machineIDFn: func() string { return testLoopbackMachineB },
		},
	}
	if err := bB.CreateDummy(testLoopbackName0); err != nil {
		t.Fatalf("CreateDummy(%s) on node-b: %v", testLoopbackName0, err)
	}
	createsB := collectCreateLoopbacks(chB.requests)
	if len(createsB) != 1 {
		t.Fatalf("node-b CreateLoopback count = %d, want 1", len(createsB))
	}
	wantB0 := deriveLoopbackMAC(testLoopbackMachineB, testLoopbackName0)
	if createsB[0].MacAddress != wantB0 {
		t.Errorf("node-b lo0 MAC = %v, want %v", createsB[0].MacAddress, wantB0)
	}
	if createsB[0].MacAddress == createsA[0].MacAddress {
		t.Errorf("node-a and node-b lo0 received identical MAC %v", createsB[0].MacAddress)
	}
}

// TestCreateDummyResolvesMachineIDLazilyAndCaches covers lazy resolution,
// non-caching of empty returns, caching of the first non-empty ID, and sharing
// across OpenCommitView handles.
//
// VALIDATES: spec-vpp-loopback-mac AC-3 -- newVPPBackend does not resolve
// machineID eagerly; an empty return is not cached and still produces a valid
// non-zero locally-administered unicast MAC; the first non-empty return is
// cached on backendState and reused across subsequent creates and
// OpenCommitView handles in either direction.
// PREVENTS: calling identity.Resolve(statestore.Store()) before
// statestore.SetStore runs, caching an empty ID, or commit views bypassing the
// shared cache.
func TestCreateDummyResolvesMachineIDLazilyAndCaches(t *testing.T) {
	const machineView = "node-view"

	vpp, b := newFakeVPPBackend(t)
	if b.machineID != "" {
		t.Fatalf("newVPPBackend resolved machineID eagerly: %q", b.machineID)
	}
	if b.machineIDFn == nil {
		t.Fatal("newVPPBackend left machineIDFn nil")
	}

	var calls int
	nextID := ""
	b.machineIDFn = func() string {
		calls++
		return nextID
	}

	// Empty return: not cached, still emits a valid non-zero LAA unicast MAC.
	if err := b.CreateDummy(testLoopbackName0); err != nil {
		t.Fatalf("CreateDummy(lo0): %v", err)
	}
	if calls != 1 {
		t.Fatalf("machineIDFn calls after empty resolve = %d, want 1", calls)
	}
	if b.machineID != "" {
		t.Fatalf("empty machineID was cached: %q", b.machineID)
	}

	// First non-empty return: cached on backendState.
	nextID = testLoopbackMachineA
	if err := b.CreateDummy(testLoopbackName1); err != nil {
		t.Fatalf("CreateDummy(lo1): %v", err)
	}
	if calls != 2 {
		t.Fatalf("machineIDFn calls after non-empty resolve = %d, want 2", calls)
	}
	if b.machineID != testLoopbackMachineA {
		t.Fatalf("cached machineID = %q, want %q", b.machineID, testLoopbackMachineA)
	}

	// Subsequent call on base handle reuses cache without invoking machineIDFn.
	nextID = "node-changed"
	if err := b.CreateDummy("lo2"); err != nil {
		t.Fatalf("CreateDummy(lo2): %v", err)
	}
	if calls != 2 {
		t.Fatalf("machineIDFn called again after caching: %d, want 2", calls)
	}

	// Commit view opened from b shares backendState.machineID.
	view := b.OpenCommitView()
	t.Cleanup(func() {
		if err := view.Close(); err != nil {
			t.Errorf("view.Close: %v", err)
		}
	})
	if err := view.CreateDummy("lo3"); err != nil {
		t.Fatalf("view.CreateDummy(lo3): %v", err)
	}
	if calls != 2 {
		t.Fatalf("OpenCommitView bypassed cached machineID: calls = %d, want 2", calls)
	}

	creates := fakeVPPCreateLoopbacks(vpp)
	if len(creates) != 4 {
		t.Fatalf("CreateLoopback count = %d, want 4", len(creates))
	}
	assertValidDerivedLoopbackMAC(t, "empty/lo0", creates[0].MacAddress)
	if creates[0].MacAddress != deriveLoopbackMAC("", testLoopbackName0) {
		t.Errorf("lo0 MAC = %v, want %v", creates[0].MacAddress, deriveLoopbackMAC("", testLoopbackName0))
	}
	if creates[1].MacAddress != deriveLoopbackMAC(testLoopbackMachineA, testLoopbackName1) {
		t.Errorf("lo1 MAC = %v, want %v", creates[1].MacAddress, deriveLoopbackMAC(testLoopbackMachineA, testLoopbackName1))
	}
	if creates[2].MacAddress != deriveLoopbackMAC(testLoopbackMachineA, "lo2") {
		t.Errorf("lo2 MAC = %v, want %v", creates[2].MacAddress, deriveLoopbackMAC(testLoopbackMachineA, "lo2"))
	}
	if creates[3].MacAddress != deriveLoopbackMAC(testLoopbackMachineA, "lo3") {
		t.Errorf("lo3 MAC via view = %v, want %v", creates[3].MacAddress, deriveLoopbackMAC(testLoopbackMachineA, "lo3"))
	}

	// Reverse direction: a commit view performing the first resolve populates
	// backendState so subsequent base-handle creates reuse it.
	vpp2, b2 := newFakeVPPBackend(t)
	var calls2 int
	b2.machineIDFn = func() string {
		calls2++
		return machineView
	}
	view2 := b2.OpenCommitView()
	t.Cleanup(func() {
		if err := view2.Close(); err != nil {
			t.Errorf("view2.Close: %v", err)
		}
	})
	if err := view2.CreateDummy(testLoopbackName0); err != nil {
		t.Fatalf("view2.CreateDummy(lo0): %v", err)
	}
	if err := b2.CreateDummy(testLoopbackName1); err != nil {
		t.Fatalf("b2.CreateDummy(lo1): %v", err)
	}
	if calls2 != 1 {
		t.Fatalf("calls2 = %d, want 1", calls2)
	}
	creates2 := fakeVPPCreateLoopbacks(vpp2)
	if len(creates2) != 2 {
		t.Fatalf("vpp2 CreateLoopback count = %d, want 2", len(creates2))
	}
	if creates2[0].MacAddress != deriveLoopbackMAC(machineView, testLoopbackName0) {
		t.Errorf("view2 lo0 MAC = %v, want %v", creates2[0].MacAddress, deriveLoopbackMAC(machineView, testLoopbackName0))
	}
	if creates2[1].MacAddress != deriveLoopbackMAC(machineView, testLoopbackName1) {
		t.Errorf("b2 lo1 MAC = %v, want %v", creates2[1].MacAddress, deriveLoopbackMAC(machineView, testLoopbackName1))
	}
}

// TestCreateDummyAdoptedKeptLoopbackPreservesMAC covers reconnect/upgrade
// beside a running VPP holding a pre-existing "ze:lo0" loopback.
//
// VALIDATES: spec-vpp-loopback-mac AC-6 -- CreateDummy returns
// iface.ErrInterfaceExists without sending CreateLoopback or
// SwInterfaceSetMacAddress, and the adopted loopback retains its existing MAC.
// PREVENTS: L2/ARP/BVI churn on live loopbacks when Ze upgrades or reconnects.
func TestCreateDummyAdoptedKeptLoopbackPreservesMAC(t *testing.T) {
	ch := &progChannel{
		loopbackIndex: 10,
		swDetails: []interfaces.SwInterfaceDetails{
			{
				SwIfIndex:        1,
				SupSwIfIndex:     1,
				InterfaceName:    "loop0",
				InterfaceDevType: vppDevClassLoopback,
				Tag:              "ze:lo0",
				L2Address:        vppDefaultLoopbackMAC,
			},
		},
	}
	var machineIDCalls int
	b := &vppBackendImpl{
		ch: ch,
		backendState: &backendState{
			names: newNameMap(),
			machineIDFn: func() string {
				machineIDCalls++
				return testLoopbackMachineA
			},
		},
	}

	if err := b.CreateDummy(testLoopbackName0); !errors.Is(err, iface.ErrInterfaceExists) {
		t.Fatalf("CreateDummy(lo0) = %v, want iface.ErrInterfaceExists", err)
	}
	if machineIDCalls != 0 {
		t.Errorf("machineIDFn called %d times for adopted loopback, want 0", machineIDCalls)
	}
	if made := messageNames(ch.changes()); len(made) != 0 {
		t.Fatalf("CreateDummy on adopted loopback sent VPP mutations: %v", made)
	}
	gotMAC, err := b.GetMACAddress(testLoopbackName0)
	if err != nil {
		t.Fatalf("GetMACAddress(lo0): %v", err)
	}
	if gotMAC != testDefaultLoopbackStr {
		t.Errorf("adopted loopback MAC = %q, want %q", gotMAC, testDefaultLoopbackStr)
	}
}
