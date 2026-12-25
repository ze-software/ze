// Design: docs/architecture/iface/management.md -- per-instance interface listing
// Related: instance_members.go -- ListInstanceInterfaces and ListDefaultInstanceInterfaces

package iface

import (
	"errors"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: spec-vrf-4f A-2 / K-20 -- ListInstanceInterfaces returns only the
// Ze-owned VRF device and enslaved members of the named instance, delegates ""
// and "default" to ListDefaultInstanceInterfaces, ignores hand-made VRF devices
// lacking Ze's ownership alias, returns empty for an absent instance, and
// propagates backend listing errors.
// PREVENTS: named-instance protocols (OSPF Router ID derivation) reading
// addresses from the default instance, another VRF, or an unowned VRF device.
func TestListInstanceInterfaces(t *testing.T) {
	const mac = "02:00:00:00:00:02"
	all := []InterfaceInfo{
		{Name: "eth0", Index: 1, Type: "device", MAC: mac},
		{Name: "red", Index: 10, Type: vrfnet.LinkKindVRF, MAC: mac, Alias: vrfnet.OwnedAliasPrefix + "red"},
		{Name: "eth1", Index: 2, Type: "device", MAC: mac, MasterIndex: 10},
		{Name: "lo-red", Index: 3, Type: "loopback", MAC: mac, MasterIndex: 10},
		{Name: "blue", Index: 20, Type: vrfnet.LinkKindVRF, MAC: mac, Alias: vrfnet.OwnedAliasPrefix + "blue"},
		{Name: "eth2", Index: 4, Type: "device", MAC: mac, MasterIndex: 20},
		{Name: "hand", Index: 30, Type: vrfnet.LinkKindVRF, MAC: mac, Alias: "user-created"},
		{Name: "eth3", Index: 5, Type: "device", MAC: mac, MasterIndex: 30},
	}
	stub, restore := withStubBackend(t, all)
	defer restore()

	namesFor := func(name string) []string {
		t.Helper()
		infos, err := ListInstanceInterfaces(name)
		if err != nil {
			t.Fatalf("ListInstanceInterfaces(%q): %v", name, err)
		}
		out := make([]string, 0, len(infos))
		for i := range infos {
			out = append(out, infos[i].Name)
		}
		return out
	}

	if got, want := namesFor("red"), []string{"red", "eth1", "lo-red"}; !slices.Equal(got, want) {
		t.Errorf("ListInstanceInterfaces(red) = %v, want %v", got, want)
	}
	if got, want := namesFor("blue"), []string{"blue", "eth2"}; !slices.Equal(got, want) {
		t.Errorf("ListInstanceInterfaces(blue) = %v, want %v", got, want)
	}
	if got := namesFor("hand"); len(got) != 0 {
		t.Errorf("ListInstanceInterfaces(hand) = %v, want empty (unowned VRF device)", got)
	}
	if got := namesFor("green"); len(got) != 0 {
		t.Errorf("ListInstanceInterfaces(green) = %v, want empty (absent instance)", got)
	}
	wantDefault := []string{"eth0", "hand", "eth3"}
	if got := namesFor(""); !slices.Equal(got, wantDefault) {
		t.Errorf("ListInstanceInterfaces(\"\") = %v, want %v", got, wantDefault)
	}
	if got := namesFor(networkinstance.DefaultName); !slices.Equal(got, wantDefault) {
		t.Errorf("ListInstanceInterfaces(%q) = %v, want %v", networkinstance.DefaultName, got, wantDefault)
	}

	stub.err = errors.New("netlink unavailable")
	for _, name := range []string{"", networkinstance.DefaultName, "red"} {
		if infos, err := ListInstanceInterfaces(name); !errors.Is(err, stub.err) || infos != nil {
			t.Errorf("ListInstanceInterfaces(%q) on error = (%v, %v), want (nil, %v)", name, infos, err, stub.err)
		}
	}
}

// VALIDATES: ConfiguredInstanceInterfaces extracts configured IPv4/IPv6
// addresses strictly for enabled interfaces named in members, ignoring default
// and sibling-VRF interfaces as well as disabled units.
// PREVENTS: offline validation or pre-boot commit verification failing to
// derive an instance-scoped Router ID before the kernel VRF device exists, or
// borrowing an address from an interface outside members.
func TestConfiguredInstanceInterfaces(t *testing.T) {
	sections := []sdk.ConfigSection{{
		Root: ConfigRoot,
		Data: `{"interface":{"ethernet":{"eth0":{"unit":{"0":{"ipv4":{"address":["192.0.2.1/24"]},"ipv6":{"address":["2001:db8:1::1/64"]}}}},"peer0":{"unit":{"0":{"ipv4":{"address":["203.0.113.99/24"]}}}},"eth2":{"unit":{"0":{"disable":"true","ipv4":{"address":["198.51.100.1/24"]}}}}}}}`,
	}}
	infos, err := ConfiguredInstanceInterfaces(sections, []string{"eth0", "eth2"})
	if err != nil {
		t.Fatalf("ConfiguredInstanceInterfaces: %v", err)
	}
	if len(infos) != 1 || infos[0].Name != "eth0" {
		t.Fatalf("ConfiguredInstanceInterfaces = %+v, want only enabled member eth0", infos)
	}
	if len(infos[0].Addresses) != 2 || infos[0].Addresses[0].Address != "192.0.2.1" || infos[0].Addresses[1].Address != "2001:db8:1::1" {
		t.Errorf("eth0 addresses = %+v, want 192.0.2.1 and 2001:db8:1::1", infos[0].Addresses)
	}
	none, err := ConfiguredInstanceInterfaces(sections, nil)
	if err != nil || len(none) != 0 {
		t.Errorf("ConfiguredInstanceInterfaces(nil) = (%+v, %v), want empty", none, err)
	}
}
