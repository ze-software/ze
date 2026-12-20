// Design: docs/architecture/firewall/README.md -- External unary set lowering tests
// Related: lower_linux.go -- external set lowering
// Related: backend_linux.go -- stateful external set preservation
// Related: readback_linux.go -- unary interval address readback

//go:build linux

package firewallnft

import (
	"errors"
	"testing"
	"time"

	"github.com/google/nftables"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: spec-tproxy-intercept-3 AC-2 -- SetFlagExternal lowering
// (Constant: false, Dynamic: false, Interval/Timeout/Size), stateful
// preservation and incompatible external set refusal, and unary interval
// address readback decoding.
// PREVENTS: silent wiping of incompatible pre-existing external sets or
// invalid flags on external sets.
func TestLowerPIPAPOAndExternalSets(t *testing.T) {
	t.Run("lower SetFlagExternal unary sets", func(t *testing.T) {
		kt := &nftables.Table{Name: "ze_edge", Family: nftables.TableFamilyINet}
		cases := []struct {
			name         string
			set          firewall.Set
			wantInterval bool
			wantTimeout  time.Duration
			wantSize     uint32
		}{
			{
				name: "external unary v4 interval with size and timeout",
				set: firewall.Set{
					Name:    "pg4_bypass",
					Type:    firewall.SetTypeIPv4,
					Flags:   firewall.SetFlagExternal | firewall.SetFlagInterval | firewall.SetFlagTimeout,
					Size:    65536,
					Timeout: 300,
				},
				wantInterval: true,
				wantTimeout:  300 * time.Second,
				wantSize:     65536,
			},
			{
				name: "external unary v6 non-interval no timeout",
				set: firewall.Set{
					Name:  "pg6_exact",
					Type:  firewall.SetTypeIPv6,
					Flags: firewall.SetFlagExternal,
					Size:  1024,
				},
				wantInterval: false,
				wantTimeout:  0,
				wantSize:     1024,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				nftSet, elems, err := lowerSet(kt, &tc.set)
				if err != nil {
					t.Fatalf("lowerSet: %v", err)
				}
				if len(elems) != 0 {
					t.Fatalf("external set lowered with %d initial elements, want 0", len(elems))
				}
				if nftSet.Constant {
					t.Fatal("external set Constant = true, want false")
				}
				if nftSet.Dynamic {
					t.Fatal("external set Dynamic = true, want false (populated via netlink, not dynset)")
				}
				if nftSet.Concatenation {
					t.Fatal("external unary set Concatenation = true, want false")
				}
				if nftSet.Interval != tc.wantInterval {
					t.Errorf("Interval = %v, want %v", nftSet.Interval, tc.wantInterval)
				}
				if nftSet.HasTimeout != (tc.wantTimeout > 0) || nftSet.Timeout != tc.wantTimeout {
					t.Errorf("HasTimeout/Timeout = (%v, %v), want (%v, %v)", nftSet.HasTimeout, nftSet.Timeout, tc.wantTimeout > 0, tc.wantTimeout)
				}
				if nftSet.Size != tc.wantSize {
					t.Errorf("Size = %d, want %d", nftSet.Size, tc.wantSize)
				}
			})
		}

		// Refuses Constant or Dynamic combined with External.
		for _, badFlags := range []firewall.SetFlags{
			firewall.SetFlagExternal | firewall.SetFlagConstant,
			firewall.SetFlagExternal | firewall.SetFlagDynamic,
		} {
			_, _, err := lowerSet(kt, &firewall.Set{Name: "pg4_bad", Type: firewall.SetTypeIPv4, Flags: badFlags})
			if err == nil {
				t.Fatalf("lowerSet accepted invalid external flags %v", badFlags)
			}
		}
	})

	t.Run("stateful preservation and incompatible external set refusal", func(t *testing.T) {
		kt := &nftables.Table{Name: "ze_edge", Family: nftables.TableFamilyINet}
		extUnary := firewall.Set{
			Name:      "pg4_bypass",
			Type:      firewall.SetTypeIPv4,
			Flags:     firewall.SetFlagExternal | firewall.SetFlagInterval | firewall.SetFlagTimeout,
			Size:      4096,
			Timeout:   300,
			GroupName: "bypass",
		}
		extSibling := firewall.Set{
			Name:      "pg6_bypass",
			Type:      firewall.SetTypeIPv6,
			Flags:     firewall.SetFlagExternal | firewall.SetFlagInterval,
			Size:      2048,
			GroupName: "bypass6",
		}
		desiredTbl := &firewall.Table{
			Name:   "ze_edge",
			Family: firewall.FamilyInet,
			Sets:   []firewall.Set{extUnary, extSibling},
		}

		ksUnary, _, err := lowerSet(kt, &extUnary)
		if err != nil {
			t.Fatalf("lowerSet(extUnary): %v", err)
		}
		ksSibling, _, err := lowerSet(kt, &extSibling)
		if err != nil {
			t.Fatalf("lowerSet(extSibling): %v", err)
		}

		// 1. Compatible external sets survive in place.
		surviving, err := findSurvivingStatefulSets(desiredTbl, nil, []*nftables.Set{ksUnary, ksSibling})
		if err != nil {
			t.Fatalf("findSurvivingStatefulSets(compatible): %v", err)
		}
		if len(surviving) != 2 || surviving[extUnary.Name] != ksUnary || surviving[extSibling.Name] != ksSibling {
			t.Fatalf("surviving = %+v, want both external sets preserved", surviving)
		}

		// 2. Rollback snapshotFromModelTable preserves surviving external sets.
		snap, ok, err := snapshotFromModelTable(desiredTbl, desiredTbl)
		if err != nil || !ok {
			t.Fatalf("snapshotFromModelTable = (%v, %v, %v), want ok=true", snap, ok, err)
		}
		if len(snap.survivingStatefulSets) != 2 {
			t.Fatalf("rollback survivingStatefulSets = %d, want 2", len(snap.survivingStatefulSets))
		}

		// 3. Operator explicitly changes size/interval/timeout in config -> recreated cleanly when prevSets matches kernel.
		resized := extUnary
		resized.Size = 8192
		resizedTbl := &firewall.Table{
			Name:   "ze_edge",
			Family: firewall.FamilyInet,
			Sets:   []firewall.Set{resized, extSibling},
		}
		surviving, err = findSurvivingStatefulSets(resizedTbl, desiredTbl.Sets, []*nftables.Set{ksUnary, ksSibling})
		if err != nil {
			t.Fatalf("findSurvivingStatefulSets(config-changed): unexpected error %v", err)
		}
		if _, kept := surviving[resized.Name]; kept {
			t.Fatal("resized external set must be recreated, not kept surviving")
		}
		if _, kept := surviving[extSibling.Name]; !kept {
			t.Fatal("unchanged sibling external set must still survive")
		}

		// 4. Unexpected out-of-band incompatible kernel set (prevSets nil or non-matching) -> refused with opererr.Error.
		incompatCases := []struct {
			name   string
			mutate func(s *nftables.Set)
		}{
			{name: "size mismatch", mutate: func(s *nftables.Set) { s.Size = 512 }},
			{name: "interval mismatch", mutate: func(s *nftables.Set) { s.Interval = false }},
			{name: "timeout mismatch", mutate: func(s *nftables.Set) { s.Timeout = 60 * time.Second }},
			{name: "dynamic mismatch", mutate: func(s *nftables.Set) { s.Dynamic = true }},
			{name: "key type mismatch", mutate: func(s *nftables.Set) { s.KeyType = nftables.TypeIP6Addr }},
			{name: "concatenation mismatch", mutate: func(s *nftables.Set) { s.Concatenation = true }},
		}
		for _, tc := range incompatCases {
			t.Run("refuse "+tc.name, func(t *testing.T) {
				badKS := *ksUnary
				tc.mutate(&badKS)
				_, err := findSurvivingStatefulSets(desiredTbl, nil, []*nftables.Set{&badKS, ksSibling})
				if err == nil {
					t.Fatalf("expected refusal for unexpected incompatible kernel set (%s)", tc.name)
				}
				if _, isOp := errors.AsType[*opererr.Error](err); !isOp {
					t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
				}
			})
		}
	})

	t.Run("readback round-trip for unary interval addresses", func(t *testing.T) {
		// Unary interval address readback (external interval set).
		kernelAddrElems := []nftables.SetElement{
			{Key: []byte{0, 0, 0, 0}, IntervalEnd: true},
			{Key: []byte{192, 0, 3, 0}, IntervalEnd: true},
			{Key: []byte{192, 0, 2, 0}, Timeout: 60 * time.Second, Expires: 45 * time.Second},
			{Key: []byte{198, 51, 100, 5}},
			{Key: []byte{198, 51, 100, 6}, IntervalEnd: true},
			{Key: []byte{255, 255, 255, 0}},
		}
		raisedAddrs := raiseAddressIntervalElements(firewall.SetTypeIPv4, kernelAddrElems)
		wantVals := []string{"192.0.2.0/24", "198.51.100.5", "255.255.255.0/24"}
		if len(raisedAddrs) != len(wantVals) {
			t.Fatalf("raisedAddrs = %+v, want %v", raisedAddrs, wantVals)
		}
		for i, wv := range wantVals {
			if raisedAddrs[i].Value != wv {
				t.Errorf("raisedAddrs[%d].Value = %q, want %q", i, raisedAddrs[i].Value, wv)
			}
		}
		if raisedAddrs[0].Expires != 45*time.Second {
			t.Errorf("raisedAddrs[0].Expires = %v, want 45s", raisedAddrs[0].Expires)
		}
	})
}
