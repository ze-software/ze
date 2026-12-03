// Design: docs/architecture/iface/management.md -- restoring configured IPv6 addresses.

package iface

import "testing"

type staticIPv6TestBackend struct {
	Backend
	live InterfaceInfo
	adds int
}

func (b *staticIPv6TestBackend) GetInterface(string) (*InterfaceInfo, error) {
	return &b.live, nil
}

func (b *staticIPv6TestBackend) AddAddress(string, string) error {
	b.adds++
	return nil
}

// VALIDATES: recovery writes a missing static address only when the device
// still matches the configuration and the address has no registered lease.
func TestStaticIPv6RestoreChecksDeviceAndLease(t *testing.T) {
	const device = "wgissue51"
	const cidr = "2001:db8:253:3::/127"
	cfg := &ifaceConfig{
		Backend: "kernel",
		Wireguard: []wireguardEntry{{ifaceEntry: ifaceEntry{
			Name: device, Units: []unitEntry{{IPv6: &ipv6Settings{Addresses: []string{cidr}}}},
		}}},
	}
	for _, tc := range []struct {
		name       string
		deviceKind string
		generation uint64
		lease      bool
		wantAdds   int
	}{
		{name: "configured device", deviceKind: zeTypeWireguard, generation: 1, wantAdds: 1},
		{name: "wrong device kind", deviceKind: TypeDummy, generation: 1},
		{name: "index reused since sample", deviceKind: zeTypeWireguard, generation: 2},
		{name: "registered lease", deviceKind: zeTypeWireguard, generation: 1, lease: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sample := InterfaceInfo{
				Name: device, Type: tc.deviceKind, Index: 42, CounterGeneration: 1,
				AdminState: AdminStateUp, AddressesRead: true,
			}
			backend := &staticIPv6TestBackend{live: sample}
			backend.live.CounterGeneration = tc.generation
			if tc.lease {
				owner := t.Name()
				if err := RegisterLeasedAddresses(device, owner, []string{cidr}); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { UnregisterLeasedAddresses(owner) })
			}
			restoreStaticIPv6(cfg, backend, []InterfaceInfo{sample})
			if backend.adds != tc.wantAdds {
				t.Fatalf("address writes = %d, want %d", backend.adds, tc.wantAdds)
			}
		})
	}
}
