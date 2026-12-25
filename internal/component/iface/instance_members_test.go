// Design: docs/architecture/iface/management.md -- per-instance interface listing
// Related: instance_members.go -- ListInstanceInterfaces and ListDefaultInstanceInterfaces

package iface

import (
	"errors"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/vrfnet"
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
