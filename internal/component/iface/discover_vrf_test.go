package iface

import (
	"slices"
	"testing"
)

// VALIDATES: spec-vrf-3-linux-instances AC-19 -- `vrf` is an interface type that finds the
// device of a network instance, on a host with none too, and `ethernet` does not find it.
// The configuration has no such type, and discovery for `ze init` answers for the device
// what it did before the type was known.
// PREVENTS: a VRF device listed as a port because it has a MAC address, `limit type vrf`
// refused on a router whose instance has no device, and a device that `ze init` claims no
// longer.
//
// MUTATION: take the case of linkTypeVRF out of infoToZeType, linkTypeVRF out of
// KnownInterfaceTypes, or the branch for it out of DiscoverInterfaces.
func TestVRFInterfaceType(t *testing.T) {
	red := InterfaceInfo{Name: "red", Index: 7, Type: "vrf", MAC: "02:00:00:00:00:07"}
	port := InterfaceInfo{Name: "eth0", Index: 2, Type: "device", MAC: "02:00:00:00:00:02"}

	if got := CanonicalInterfaceType(&red); got != "vrf" {
		t.Errorf("type of a VRF device = %q, want vrf", got)
	}
	for wanted, want := range map[string]bool{"vrf": true, "VRF": true, "ethernet": false} {
		if got := HasInterfaceType(&red, wanted); got != want {
			t.Errorf("a VRF device has type %q: %v, want %v", wanted, got, want)
		}
	}
	if HasInterfaceType(&port, "vrf") {
		t.Error("a port has type vrf")
	}
	if !slices.Contains(KnownInterfaceTypes(), "vrf") {
		t.Errorf("the known types lack vrf: %v", KnownInterfaceTypes())
	}
	if slices.Contains(SupportedTypes(), "vrf") {
		t.Error("vrf is offered as an interface list of the configuration, which has none")
	}

	_, restore := withStubBackend(t, []InterfaceInfo{red, port})
	defer restore()
	found, err := DiscoverInterfaces()
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(found))
	for i := range found {
		got = append(got, found[i].Type+" "+found[i].Name)
	}
	if want := []string{"ethernet eth0", "ethernet red"}; !slices.Equal(got, want) {
		t.Errorf("discovery answers %v, want %v", got, want)
	}
}
