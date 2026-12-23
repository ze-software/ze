// Design: docs/architecture/iface/logical-name-resolution.md -- the config-tree reading of a VLAN unit's device

package iface

import (
	"testing"

	"github.com/ze-software/ze/internal/component/config"
)

// selectorTree holds four ethernet entries: lan, which an os-name binds to
// enp1s0, wan, whose mac match names no device of any host, eth0, which has no
// selector, and lan.200, an entry of its own. The first three have a unit
// called isp with vlan-id 100, and lan has a unit 200 too.
func selectorTree() *config.Tree {
	tree := config.NewTree()
	ifaceBlock := tree.GetOrCreateContainer(configRootInterface)
	addUnit := func(entry *config.Tree, label, vlanID string) {
		unit := config.NewTree()
		unit.Set("vlan-id", vlanID)
		entry.AddListEntry("unit", label, unit)
	}

	lan := config.NewTree()
	lan.Set("os-name", "enp1s0")
	addUnit(lan, "isp", "100")
	addUnit(lan, "200", "200")
	ifaceBlock.AddListEntry("ethernet", "lan", lan)

	wan := config.NewTree()
	wan.GetOrCreateContainer("mac").Set("match", "02:00:5e:00:fe:42")
	addUnit(wan, "isp", "100")
	ifaceBlock.AddListEntry("ethernet", "wan", wan)

	plain := config.NewTree()
	addUnit(plain, "isp", "100")
	ifaceBlock.AddListEntry("ethernet", "eth0", plain)

	whole := config.NewTree()
	whole.Set("os-name", "enp7s0")
	ifaceBlock.AddListEntry("ethernet", "lan.200", whole)
	return tree
}

// TestSelectedNetDeviceResolvesVLANUnits asks for the units of a selected
// parent by the name the daemon serves them under.
//
// VALIDATES: a unit is found by its vlan-id and is the VLAN on its parent's
// device, an entry with the whole name wins, and a name that is no unit is its
// own device.
// PREVENTS: ze doctor reporting lan.100 absent while the daemon serves it on
// enp1s0.100.
// MUTATION: return name, nil before the configuredVLANUnit call; or compare
// name with the unit's label instead of its vlan-id.
func TestSelectedNetDeviceResolvesVLANUnits(t *testing.T) {
	tree := selectorTree()
	for name, want := range map[string]string{
		"lan":      "enp1s0",
		"lan.100":  "enp1s0.100",
		"lan.200":  "enp7s0",
		"eth0.100": "eth0.100",
		"lan.isp":  "lan.isp",
		"lan.300":  "lan.300",
		"br0.100":  "br0.100",
	} {
		device, selector := SelectedNetDevice(tree, name)
		if selector != nil {
			t.Errorf("SelectedNetDevice(%q) reports %+v, want %q", name, *selector, want)
			continue
		}
		if device != want {
			t.Errorf("SelectedNetDevice(%q) = %q, want %q", name, device, want)
		}
	}
}

// TestSelectedNetDeviceReportsTheUnitOfAnUnboundParent asks for a unit whose
// parent selects no device.
//
// VALIDATES: the finding of the parent's selector is the unit's finding.
// PREVENTS: a probe of wan.100, a name that can belong to another device.
// MUTATION: ignore the diagnostic of the parent in SelectedNetDevice.
func TestSelectedNetDeviceReportsTheUnitOfAnUnboundParent(t *testing.T) {
	device, selector := SelectedNetDevice(selectorTree(), "wan.100")
	if selector == nil {
		t.Fatalf("SelectedNetDevice(wan.100) = %q with no finding", device)
	}
	if device != "" {
		t.Errorf("SelectedNetDevice(wan.100) answered %q beside its finding", device)
	}
}
