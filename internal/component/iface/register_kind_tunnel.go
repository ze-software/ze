// Design: docs/features/interfaces.md -- Interface-kind registry: tunnel
// Related: kind_registry.go -- registry definition

package iface

import (
	"fmt"
	"maps"
	"slices"
)

func init() {
	registerKind(ifaceKind{
		Order:           50,
		Name:            zeTypeTunnel,
		Supported:       true,
		SupportedOrder:  50,
		Manageable:      true,
		HostSide:        HostSideTunnel,
		KernelLinkTypes: slices.Sorted(maps.Keys(kernelTunnelKinds)),
		Parse: func(cfg *ifaceConfig, raw map[string]any, _ parseIfaceOptions) error {
			if len(raw) == 0 {
				return nil
			}
			tunnels, err := loadTunnelSchema()
			if err != nil {
				return err
			}
			for name, v := range raw {
				if err := ValidateIfaceName(name); err != nil {
					return fmt.Errorf("tunnel: %w", err)
				}
				m, _ := v.(map[string]any)
				entry, err := parseTunnelEntry(name, m, tunnels)
				if err != nil {
					return fmt.Errorf("tunnel %q: %w", name, err)
				}
				cfg.Tunnel = append(cfg.Tunnel, entry)
			}
			return nil
		},
		Entries: func(cfg *ifaceConfig) []ifaceEntry {
			out := make([]ifaceEntry, 0, len(cfg.Tunnel))
			for i := range cfg.Tunnel {
				out = append(out, cfg.Tunnel[i].ifaceEntry)
			}
			return out
		},
		DesiredManaged: func(cfg *ifaceConfig, addIfaceAddrs func(string, []unitEntry), managed map[string]bool) {
			for i := range cfg.Tunnel {
				e := &cfg.Tunnel[i]
				if e.Disable {
					continue
				}
				managed[e.Name] = true
				addIfaceAddrs(e.Name, e.Units)
			}
		},
		DuplicateNames: func(cfg *ifaceConfig, record func(string, string) error, _ func(string, string) error) error {
			for i := range cfg.Tunnel {
				if err := record(cfg.Tunnel[i].Name, zeTypeTunnel); err != nil {
					return err
				}
			}
			return nil
		},
		Recreate: func(cfg *ifaceConfig, devices map[string]string, name string, _ Backend, creator DeviceCreator) (bool, error) {
			for i := range cfg.Tunnel {
				e := &cfg.Tunnel[i]
				if !e.Disable && e.Name == name {
					spec, err := tunnelSpecOnDevices(e.Spec, newInterfaceTargets(cfg, devices), e.Name)
					if err != nil {
						return true, err
					}
					return true, creator.CreateTunnel(spec)
				}
			}
			return false, nil
		},
		HasName: func(cfg *ifaceConfig, name string) bool {
			for i := range cfg.Tunnel {
				if cfg.Tunnel[i].Name == name {
					return true
				}
			}
			return false
		},
	})
}
