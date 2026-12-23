// Design: docs/architecture/policyroute/policy-routing.md -- a next hop behind an interface that is down
// Related: installer.go -- installWriter, which owes the route of such a next hop
// Related: placement.go -- the member that leads to a next hop

package policyroute

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/iface/ifacekind"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// configRootInterface is the section the configured addresses are read from.
const configRootInterface = "interface"

const (
	interfaceUnitKey    = "unit"
	interfaceVLANKey    = "vlan-id"
	interfaceIPv4Key    = "ipv4"
	interfaceAddressKey = "address"
)

// configuredAddress is one IPv4 address of the interface section, with its prefix
// length, and the interface that has it, as the configuration names it.
type configuredAddress struct {
	Interface string
	Prefix    netip.Prefix
	// Instance is the named network instance of the interface, and empty for the default.
	Instance string
}

// configuredAddresses reads every IPv4 address the interface section of a delivery
// gives to an interface, a disabled one included. The interface component owns the
// checks of that section, so a value of another shape is left out here.
func configuredAddresses(sections []sdk.ConfigSection) ([]configuredAddress, error) {
	var addresses []configuredAddress
	for _, section := range sections {
		if section.Root != configRootInterface {
			continue
		}
		if strings.TrimSpace(section.Data) == "" {
			continue
		}
		var root map[string]any
		if err := json.Unmarshal([]byte(section.Data), &root); err != nil {
			return nil, fmt.Errorf("policy-routes config: decode interface: %w", err)
		}
		for kind, value := range configvalue.Section(configRootInterface, root) {
			entries, ok := value.(map[string]any)
			if !ok {
				continue // A leaf of the section, such as backend.
			}
			// The loopback block holds its units itself. Every other kind is a list.
			addresses = appendUnitAddresses(addresses, kind, entries)
			for name, entry := range entries {
				fields, ok := entry.(map[string]any)
				if !ok {
					continue
				}
				for _, device := range ifacekind.Devices(kind, name, fields) {
					addresses = appendUnitAddresses(addresses, device.Name, device.Fields)
				}
			}
		}
	}
	layout, err := readInstances(sections)
	if err != nil {
		return nil, err
	}
	for i := range addresses {
		addresses[i].Instance = layout.members[addresses[i].Interface]
	}
	slices.SortFunc(addresses, func(a, b configuredAddress) int {
		return cmp.Or(cmp.Compare(a.Interface, b.Interface), a.Prefix.Compare(b.Prefix))
	})
	return addresses, nil
}

func appendUnitAddresses(addresses []configuredAddress, name string, entry map[string]any) []configuredAddress {
	units, ok := entry[interfaceUnitKey].(map[string]any)
	if !ok {
		return addresses
	}
	for _, value := range units {
		unit, ok := value.(map[string]any)
		if !ok {
			continue
		}
		ipv4, ok := unit[interfaceIPv4Key].(map[string]any)
		if !ok {
			continue
		}
		device := name
		if vlan, ok := unit[interfaceVLANKey].(string); ok {
			device = name + "." + vlan
		}
		for _, text := range configvalue.LeafList(ipv4[interfaceAddressKey]) {
			prefix, err := netip.ParsePrefix(text)
			if err != nil {
				continue // The interface component refuses the commit for it.
			}
			addresses = append(addresses, configuredAddress{Interface: device, Prefix: prefix})
		}
	}
	return addresses
}

// awaitedInterface answers the configured interface that a next hop waits for: one
// whose IPv4 prefix holds it, and whose address no interface that is up has. That
// interface is down, has no device or has no address yet. up holds the addresses of
// the interfaces that are up. It answers false when no configured prefix holds the next
// hop, or when each interface that has one is there: the kernel then refused the next
// hop for another reason.
//
// It compares addresses and not device names, because an ethernet entry can select its
// device by a hardware address. A route of a network instance waits for its member alone,
// and one of the default instance for no member.
func awaitedInterface(route autoRouteSpec, configured []configuredAddress, up map[netip.Addr]bool) (string, bool) {
	for _, address := range configured {
		if route.Member == "" && address.Instance != "" {
			continue
		}
		if route.Member != "" && address.Interface != route.Member {
			continue
		}
		if !address.Prefix.Contains(route.NextHop) {
			continue
		}
		if !up[address.Prefix.Addr()] {
			return address.Interface, true
		}
	}
	return "", false
}
