// Design: docs/guide/vpp.md -- configured interface names and VPP interfaces
// Related: query.go -- detailsByName resolves configured aliases
// Related: apply_test.go -- dumpChannel supplies VPP replies

package ifacevpp

import (
	"errors"
	"slices"
	"testing"

	interfaces "go.fd.io/govpp/binapi/interface"

	"github.com/ze-software/ze/internal/component/iface"
)

// TestVPPQueriesResolveConfiguredAlias validates that link and address reads
// resolve the same registered identity as writes. It prevents VLAN reload
// mistaking qos0.100 for absent because VPP calls it loop1.100.
func TestVPPQueriesResolveConfiguredAlias(t *testing.T) {
	for _, addresses := range []bool{false, true} {
		name := "link"
		if addresses {
			name = "addresses"
		}
		t.Run(name, func(t *testing.T) {
			ch := addressTestChannel()
			ch.details[0].InterfaceName = asciiName("loop1.100")
			ch.details[0].Tag = asciiName(madeTagPrefix + "qos0.100")
			b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
			if err := b.ensureChannel(); err != nil {
				t.Fatal(err)
			}
			b.names.Add("qos0.100", 10, "qos0.100")
			b.recordMade("qos0.100")
			read := b.GetLink
			if addresses {
				read = b.GetInterface
			}
			info, err := read("qos0.100")
			if err != nil {
				t.Fatal(err)
			}
			if info.Name != "loop1.100" {
				t.Fatalf("name = %q, want resolved VPP name", info.Name)
			}
			if addresses {
				want := []string{"192.0.2.1/24 ipv4", "2001:db8::1/64 ipv6"}
				if !info.AddressesRead || !slices.Equal(addressesOf(info), want) {
					t.Fatalf("resolved addresses = %+v", info)
				}
			} else if ch.addressDumps != 0 || info.AddressesRead {
				t.Fatal("link read unexpectedly read addresses")
			}
		})
	}
}

// TestVPPQueriesKeepAliasReadFailures validates that a transport failure on a
// registered alias refuses without ErrInterfaceNotFound and keeps the mapping,
// while a clean SwInterfaceDump reporting zero rows for the index (missed
// external delete, AC-9) evicts the stale mapping and returns
// ErrInterfaceNotFound so config apply can recreate it.
func TestVPPQueriesKeepAliasReadFailures(t *testing.T) {
	transport := errors.New("VPP dump unavailable")
	t.Run("missing-index", func(t *testing.T) {
		ch := addressTestChannel()
		b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
		if err := b.ensureChannel(); err != nil {
			t.Fatal(err)
		}
		b.names.Add("qos0.100", 11, "qos0.100")
		b.recordMade("qos0.100")
		_, err := b.GetLink("qos0.100")
		if !errors.Is(err, iface.ErrInterfaceNotFound) {
			t.Fatalf("clean missing-index read must return ErrInterfaceNotFound (AC-9), got %v", err)
		}
		if _, held := b.names.lookupIndex("qos0.100"); held {
			t.Fatal("stale missing-index alias was not evicted from nameMap")
		}
	})
	t.Run("transport", func(t *testing.T) {
		ch := addressTestChannel()
		b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
		if err := b.ensureChannel(); err != nil {
			t.Fatal(err)
		}
		b.names.Add("qos0.100", 11, "qos0.100")
		b.recordMade("qos0.100")
		ch.receiveErr = transport
		_, err := b.GetLink("qos0.100")
		if err == nil || errors.Is(err, iface.ErrInterfaceNotFound) {
			t.Fatalf("transport failure must refuse without ErrInterfaceNotFound, got %v", err)
		}
		if !errors.Is(err, transport) {
			t.Fatalf("lost transport failure: %v", err)
		}
		if _, held := b.names.lookupIndex("qos0.100"); !held {
			t.Fatal("transport failure must keep registered alias in nameMap")
		}
	})
}

// TestVPPQueriesFindUnmappedRawName validates discovery after initial map
// population, while preventing VPP substring matches from selecting a neighbor.
func TestVPPQueriesFindUnmappedRawName(t *testing.T) {
	ch := &dumpChannel{}
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	if err := b.ensureChannel(); err != nil {
		t.Fatal(err)
	}
	ch.details = []interfaces.SwInterfaceDetails{{SwIfIndex: 10, InterfaceName: asciiName("loop1.100")}}
	if _, err := b.GetLink("loop1.100"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.GetLink("loop1"); !errors.Is(err, iface.ErrInterfaceNotFound) {
		t.Fatalf("substring neighbor must be absent, got %v", err)
	}
}
