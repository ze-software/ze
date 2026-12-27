// Design: docs/features/interfaces.md -- Interface-kind registry
// Overview: iface.go -- shared types and topic constants
// Related: register_kind_ethernet.go, register_kind_dummy.go, register_kind_veth.go
// Related: register_kind_bond.go, register_kind_bridge.go, register_kind_tunnel.go
// Related: register_kind_wireguard.go, register_kind_xfrm.go, register_kind_pppoe_client.go
// Related: register_kind_cross_connect.go

package iface

import (
	"slices"

	"github.com/ze-software/ze/internal/core/iface/ifacekind"
	"github.com/ze-software/ze/internal/core/policygroup"
)

// parseIfaceOptions carries cross-section context passed to kind parsers.
type parseIfaceOptions struct {
	groups           policygroup.Lookup
	resolveWireguard bool
}

// ifaceKind describes one configurable interface list kind under `interface`.
// Each kind registers itself from init() in register_kind_<name>.go so config
// parsing, discovery, duplicate checks, desired-state calculation, QoS
// validation, and operation planning derive from one declaration.
type ifaceKind struct {
	// Order fixes deterministic iteration order across registry consumers.
	Order int
	// Name is the YANG list name and canonical Ze interface type word.
	Name string
	// Supported marks kinds returned by SupportedTypes().
	Supported bool
	// SupportedOrder overrides Order for SupportedTypes() when display order differs.
	SupportedOrder int
	// Manageable marks kinds Ze creates and deletes in Phase 4 prune.
	Manageable bool
	// SupportsOperations marks kinds with dedicated add/remove operations.
	SupportsOperations bool
	// HostSide says what the kind is to a backend that gives its interfaces a
	// Linux device (host_side.go). It is left out for a kind that gets none, and
	// a kind that has it MUST have Entries.
	HostSide HostSideKind
	// KernelLinkTypes lists rtnetlink link types mapped to Name.
	KernelLinkTypes []string
	// Parse parses the JSON list map for this kind into cfg.
	Parse func(cfg *ifaceConfig, raw map[string]any, opts parseIfaceOptions) error
	// Entries returns ifaceEntry values for kinds that carry units.
	Entries func(cfg *ifaceConfig) []ifaceEntry
	// DesiredManaged registers enabled entries and their VLAN units.
	DesiredManaged func(cfg *ifaceConfig, addIfaceAddrs func(name string, units []unitEntry), managed map[string]bool)
	// DuplicateNames records entry names (and auxiliary names such as veth peers).
	DuplicateNames func(cfg *ifaceConfig, record func(name, kind string) error, checkGranted func(kind, name string) error) error
	// ValidateVPPQoS checks identity ingress QoS maps for kinds supporting qos-maps.
	ValidateVPPQoS func(cfg *ifaceConfig, check func(iface string, units []unitEntry) error) error
	// Recreate rebuilds a deleted device owned by this kind. creator makes the device, and b
	// does the rest.
	Recreate func(cfg *ifaceConfig, devices map[string]string, name string, b Backend, creator DeviceCreator) (matched bool, err error)
	// HasName reports whether cfg contains an entry of this kind named name.
	HasName func(cfg *ifaceConfig, name string) bool
	// CheckOffload visits offload configs on enabled entries of this kind.
	CheckOffload func(cfg *ifaceConfig, check func(*offloadConfig))
	// Names says which devices an entry declares. It is left out for a kind whose entry is
	// one device with the name of the entry.
	Names ifacekind.Names
	// FurtherDevices answers the devices that Ze makes together with another one. It is nil
	// for a kind that makes one device for each entry.
	FurtherDevices func(cfg *ifaceConfig) []furtherDevice
}

// furtherDevice is a device that comes and goes with the device maker. Both have the name
// that the config gives them.
type furtherDevice struct {
	name, maker string
	disabled    bool
}

// furtherDevices answers those of every kind.
func (cfg *ifaceConfig) furtherDevices() []furtherDevice {
	var further []furtherDevice
	for i := range registeredKinds {
		if registeredKinds[i].FurtherDevices != nil {
			further = append(further, registeredKinds[i].FurtherDevices(cfg)...)
		}
	}
	return further
}

var (
	registeredKinds    []ifaceKind
	registeredKindsMap = map[string]int{}
	kernelLinkTypeMap  = map[string]string{}
)

// registerKind registers one interface kind from package init().
// Duplicate kind names or duplicate kernel link types panic because they are
// compile-time Ze defects.
func registerKind(k ifaceKind) {
	if k.Name == "" {
		panic("BUG: iface: registerKind called with empty name")
	}
	if _, dup := registeredKindsMap[k.Name]; dup {
		panic("BUG: iface: duplicate interface kind " + k.Name)
	}
	if k.HostSide != HostSideUnspecified {
		k.Names.HostSide = true
	}
	if k.Names != (ifacekind.Names{}) {
		if err := ifacekind.Register(k.Name, k.Names); err != nil {
			panic("BUG: iface: " + err.Error())
		}
	}
	registeredKinds = append(registeredKinds, k)
	slices.SortFunc(registeredKinds, func(a, b ifaceKind) int {
		if a.Order != b.Order {
			return a.Order - b.Order
		}
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})
	registeredKindsMap = make(map[string]int, len(registeredKinds))
	kernelLinkTypeMap = make(map[string]string)
	for i := range registeredKinds {
		kind := &registeredKinds[i]
		registeredKindsMap[kind.Name] = i
		for _, linkType := range kind.KernelLinkTypes {
			if prev, dup := kernelLinkTypeMap[linkType]; dup {
				panic("BUG: iface: duplicate kernel link type " + linkType + " registered by " + prev + " and " + kind.Name)
			}
			kernelLinkTypeMap[linkType] = kind.Name
		}
	}
}

func lookupKindByName(name string) (*ifaceKind, bool) {
	idx, ok := registeredKindsMap[name]
	if !ok {
		return nil, false
	}
	return &registeredKinds[idx], true
}

func kindNameForKernelLink(linkType string) (string, bool) {
	name, ok := kernelLinkTypeMap[linkType]
	return name, ok
}

func registeredSupportedTypes() []string {
	type item struct {
		order int
		name  string
	}
	items := make([]item, 0, len(registeredKinds))
	for i := range registeredKinds {
		k := &registeredKinds[i]
		if !k.Supported {
			continue
		}
		order := k.SupportedOrder
		if order == 0 {
			order = k.Order
		}
		items = append(items, item{order: order, name: k.Name})
	}
	slices.SortFunc(items, func(a, b item) int {
		if a.order != b.order {
			return a.order - b.order
		}
		if a.name < b.name {
			return -1
		}
		if a.name > b.name {
			return 1
		}
		return 0
	})
	out := make([]string, 0, len(items)+1)
	for _, it := range items {
		out = append(out, it.name)
	}
	return append(out, zeTypeLoopback)
}

func registeredKindManageable(linkType string) bool {
	name, ok := kindNameForKernelLink(linkType)
	if !ok {
		return false
	}
	k, ok := lookupKindByName(name)
	if !ok {
		return false
	}
	return k.Manageable
}
