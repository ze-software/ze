// Design: docs/architecture/iface/management.md -- which interfaces are in the default network instance

package iface

import (
	"bytes"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/vrfnet"
)

// VALIDATES: spec-vrf-3-linux-instances AC-20 -- the list of the default instance holds no
// device of a named instance and none of its members. It holds an interface in a VRF
// device Ze did not make. `interface dhcp-auto` picks from that list, and never a VRF
// device. A list that cannot be read is an error, and a host with no instance gets the
// list of its backend.
// PREVENTS: a DHCP client of the default instance on a port that is in `red`.
//
// MUTATION: return infos in ListDefaultInstanceInterfaces, or call ListInterfaces in
// discoverPrimaryEthernet.
func TestHostAddressReadersLeaveOutMembers(t *testing.T) {
	const mac = "02:00:00:00:00:01"
	all := []InterfaceInfo{
		{Name: "aa-member", Index: 1, Type: "device", MAC: mac, MasterIndex: 10},
		{Name: "ab-hand", Index: 11, Type: "vrf", MAC: mac, Alias: "made by hand"},
		{Name: "red", Index: 10, Type: "vrf", MAC: mac, Alias: vrfnet.OwnedAliasPrefix + "red"},
		{Name: "eth1", Index: 3, Type: "device", MAC: mac},
		{Name: "eth0", Index: 2, Type: "device", MAC: mac, MasterIndex: 11},
	}
	stub, restore := withStubBackend(t, all)
	defer restore()

	names := func() []string {
		t.Helper()
		infos, err := ListDefaultInstanceInterfaces()
		if err != nil {
			t.Fatal(err)
		}
		out := make([]string, 0, len(infos))
		for i := range infos {
			out = append(out, infos[i].Name)
		}
		return out
	}
	if got, want := names(), []string{"ab-hand", "eth1", "eth0"}; !slices.Equal(got, want) {
		t.Errorf("the default instance has %v, want %v", got, want)
	}
	if got := discoverPrimaryEthernet(slog.New(slog.DiscardHandler)); got != "eth0" {
		t.Errorf("dhcp-auto picks %q, want eth0", got)
	}

	stub.interfaces = []InterfaceInfo{all[3], all[1], all[4]}
	if got, want := names(), []string{"eth1", "ab-hand", "eth0"}; !slices.Equal(got, want) {
		t.Errorf("with no instance the list is %v, want %v", got, want)
	}

	stub.err = errors.New("no answer")
	if infos, err := ListDefaultInstanceInterfaces(); !errors.Is(err, stub.err) {
		t.Errorf("a list that cannot be read gives %v and error %v", infos, err)
	}

	// MUTATION: take the Warn out of discoverPrimaryEthernet, and nobody learns that dhcp-auto
	// started no client.
	var out bytes.Buffer
	if got := discoverPrimaryEthernet(slog.New(slog.NewTextHandler(&out, nil))); got != "" {
		t.Errorf("dhcp-auto picks %q from a list that cannot be read", got)
	}
	for _, want := range []string{"level=WARN", "dhcp-auto starts no DHCP client", "no answer", codeDoctorIfaceStateUnread} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the log %q lacks %q", out.String(), want)
		}
	}
}
