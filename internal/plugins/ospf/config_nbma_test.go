// VALIDATES: nbma + point-to-multipoint network types parse on both family leaves,
// the nbma-neighbor list and poll-interval resolve per family, and the IPv4/IPv6
// network-type enums stay independent.
// PREVENTS: a new enum value bleeding across family leaves; the NBMA neighbor list or
// poll-interval failing to thread through parseInterface.
package ospf

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

func TestOSPFParsePtMPInterface(t *testing.T) {
	cfg, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0","network-type":"point-to-multipoint"}}}}}`), nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig: %v", err)
	}
	if cfg.Interfaces[0].NetworkType != types.NetworkPointToMultipoint {
		t.Fatalf("network-type = %q, want point-to-multipoint", cfg.Interfaces[0].NetworkType)
	}
}

func TestOSPFv3ParsePtMPInterface(t *testing.T) {
	cfg, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0"}}},"address-family":{"ipv6":{"areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth1":{"area":"0","network-type":"point-to-multipoint"}}}}}}}`), nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig: %v", err)
	}
	if cfg.V6 == nil || len(cfg.V6.Interfaces) != 1 {
		t.Fatalf("v6 interfaces = %+v", cfg.V6)
	}
	if cfg.V6.Interfaces[0].NetworkType != types.NetworkPointToMultipoint {
		t.Fatalf("v6 network-type = %q, want point-to-multipoint", cfg.V6.Interfaces[0].NetworkType)
	}
}

func TestOSPFParseNBMAInterface(t *testing.T) {
	cfg, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0","network-type":"nbma","poll-interval":"90","nbma-neighbor":{"10.0.0.2":{"address":"10.0.0.2","priority":"5"},"10.0.0.3":{"address":"10.0.0.3","priority":"0"}}}}}}}`), nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig: %v", err)
	}
	ic := cfg.Interfaces[0]
	if ic.NetworkType != types.NetworkNBMA {
		t.Fatalf("network-type = %q, want nbma", ic.NetworkType)
	}
	if ic.pollInterval() != 90 {
		t.Fatalf("poll-interval = %d, want 90", ic.pollInterval())
	}
	neighbors := ic.nbmaNeighborList()
	if len(neighbors) != 2 {
		t.Fatalf("nbma-neighbors = %d, want 2", len(neighbors))
	}
	// keyedList sorts by key: 10.0.0.2 then 10.0.0.3.
	if neighbors[0].Address != netip.MustParseAddr("10.0.0.2") || neighbors[0].Priority != 5 {
		t.Fatalf("neighbor[0] = %+v, want 10.0.0.2 priority 5", neighbors[0])
	}
	if neighbors[1].Address != netip.MustParseAddr("10.0.0.3") || neighbors[1].Priority != 0 {
		t.Fatalf("neighbor[1] = %+v, want 10.0.0.3 priority 0", neighbors[1])
	}
}

func TestOSPFParseNBMAInterfaceDefaultPoll(t *testing.T) {
	cfg, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0","network-type":"nbma"}}}}}`), nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig: %v", err)
	}
	if cfg.Interfaces[0].pollInterval() != DefaultPollInterval {
		t.Fatalf("default poll-interval = %d, want %d", cfg.Interfaces[0].pollInterval(), DefaultPollInterval)
	}
}

func TestOSPFv3ParseNBMAInterface(t *testing.T) {
	cfg, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0"}}},"address-family":{"ipv6":{"areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth1":{"area":"0","network-type":"nbma","poll-interval":"60","nbma-neighbor":{"2.2.2.2":{"router-id":"2.2.2.2","link-local":"fe80::2","priority":"3"}}}}}}}}}`), nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig: %v", err)
	}
	ic := cfg.V6.Interfaces[0]
	if ic.NetworkType != types.NetworkNBMA || ic.pollInterval() != 60 {
		t.Fatalf("v6 nbma iface = %+v", ic)
	}
	neighbors := ic.nbmaNeighborList()
	if len(neighbors) != 1 {
		t.Fatalf("v6 nbma-neighbors = %d, want 1", len(neighbors))
	}
	n := neighbors[0]
	if n.RouterID != ridOf("2.2.2.2") || n.LinkLocal != netip.MustParseAddr("fe80::2") || n.Priority != 3 {
		t.Fatalf("v6 neighbor = %+v, want rid 2.2.2.2 ll fe80::2 priority 3", n)
	}
}

func TestOSPFParseNBMAInterfaceRejectsBadLinkLocal(t *testing.T) {
	_, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","address-family":{"ipv6":{"interfaces":{"interface":{"eth1":{"area":"0","network-type":"nbma","nbma-neighbor":{"2.2.2.2":{"router-id":"2.2.2.2","link-local":"2001:db8::1"}}}}}}}}}`), nil)
	if err == nil || !strings.Contains(err.Error(), "link-local") {
		t.Fatalf("expected a link-local rejection, got %v", err)
	}
}

// TestOSPFNBMARequiresNeighbor: RFC 2328 App C.6 -- an nbma interface with an empty
// nbma-neighbor list has no one to unicast to (no multicast fallback), so validateConfig
// rejects it; one neighbor is enough. A point-to-multipoint interface with an empty list
// stays valid (it discovers neighbors via multicast Hellos).
func TestOSPFNBMARequiresNeighbor(t *testing.T) {
	empty, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0","network-type":"nbma"}}}}}`), nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig(empty nbma): %v", err)
	}
	if err := validateConfig(empty); !errors.Is(err, ErrNBMANoNeighbors) {
		t.Fatalf("validateConfig(nbma, no neighbor) = %v, want ErrNBMANoNeighbors", err)
	}

	withNbr, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0","network-type":"nbma","nbma-neighbor":{"10.0.0.2":{"address":"10.0.0.2","priority":"1"}}}}}}}`), nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig(nbma w/ neighbor): %v", err)
	}
	if err := validateConfig(withNbr); err != nil {
		t.Fatalf("validateConfig(nbma, one neighbor) = %v, want nil", err)
	}

	ptmp, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0","network-type":"point-to-multipoint"}}}}}`), nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig(ptmp): %v", err)
	}
	if err := validateConfig(ptmp); err != nil {
		t.Fatalf("validateConfig(point-to-multipoint, no neighbor) = %v, want nil", err)
	}
}

// VALIDATES: the resolved interface model keeps the OSPFv2 and OSPFv3 network
// types and NBMA list keys distinct after the common groupings expand.
// PREVENTS: offering loopback in an OSPFv3 family or losing NBMA in either version.
func TestOSPFNetworkTypeV4V6Isolation(t *testing.T) {
	loader := loadOSPFModel(t)
	for _, family := range []string{"", "ipv6", "ipv6-unicast", "ipv6-multicast", "ipv4-unicast", "ipv4-multicast"} {
		path := []string{"ospf"}
		key := "address"
		if family != "" {
			path = append(path, "address-family", family)
			key = "router-id"
		}
		path = append(path, "interfaces", "interface")
		networks := modelEnum(t, loader, append(slices.Clone(path), "network-type"))
		for _, network := range []string{"nbma", "point-to-multipoint"} {
			if !slices.Contains(networks, network) {
				t.Errorf("%v network-type is missing %q", path, network)
			}
		}
		if got := slices.Contains(networks, "loopback"); got != (family == "") {
			t.Errorf("%v offers loopback = %t, want loopback only on OSPFv2", path, got)
		}
		iface := loader.ModuleRoot(ospfModule)
		for _, name := range path {
			iface = iface.Child(name)
		}
		neighbors := iface.Child("nbma-neighbor").Node()
		if !neighbors.IsList() {
			t.Fatalf("%v has no nbma-neighbor list", path)
		}
		if neighbors.List == nil {
			t.Fatalf("%v nbma-neighbor has no key", path)
		}
		if neighbors.List.Key != key {
			t.Errorf("%v nbma-neighbor key = %q, want %q", path, neighbors.List.Key, key)
		}
	}
}
