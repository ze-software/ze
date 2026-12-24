// Design: docs/features/interfaces.md -- Interface-kind registry: ethernet
// Related: kind_registry.go -- registry definition

package iface

import "fmt"

func init() {
	registerKind(ifaceKind{
		Order:           10,
		Name:            zeTypeEthernet,
		Supported:       true,
		SupportedOrder:  10,
		Manageable:      false,
		HostSide:        HostSidePort,
		KernelLinkTypes: []string{"device"},
		Parse: func(cfg *ifaceConfig, raw map[string]any, _ parseIfaceOptions) error {
			for name, v := range raw {
				if err := ValidateIfaceName(name); err != nil {
					return fmt.Errorf("ethernet: %w", err)
				}
				m, _ := v.(map[string]any)
				entry, err := parseIfaceEntry(zeTypeEthernet, name, m)
				if err != nil {
					return fmt.Errorf("ethernet %q: %w", name, err)
				}
				cfg.Ethernet = append(cfg.Ethernet, entry)
			}
			return nil
		},
		Entries: func(cfg *ifaceConfig) []ifaceEntry {
			return cfg.Ethernet
		},
		DesiredManaged: func(cfg *ifaceConfig, addIfaceAddrs func(string, []unitEntry), _ map[string]bool) {
			for _, e := range cfg.Ethernet {
				if e.Disable {
					continue
				}
				addIfaceAddrs(e.Name, e.Units)
			}
		},
		DuplicateNames: func(cfg *ifaceConfig, record func(string, string) error, _ func(string, string) error) error {
			for i := range cfg.Ethernet {
				if err := record(cfg.Ethernet[i].Name, zeTypeEthernet); err != nil {
					return err
				}
			}
			return nil
		},
		ValidateVPPQoS: func(cfg *ifaceConfig, check func(string, []unitEntry) error) error {
			for _, e := range cfg.Ethernet {
				if err := check(e.Name, e.Units); err != nil {
					return err
				}
			}
			return nil
		},
		HasName: func(cfg *ifaceConfig, name string) bool {
			for i := range cfg.Ethernet {
				if cfg.Ethernet[i].Name == name {
					return true
				}
			}
			return false
		},
		CheckOffload: func(cfg *ifaceConfig, check func(*offloadConfig)) {
			for _, e := range cfg.Ethernet {
				if e.Disable {
					continue
				}
				check(e.Offload)
			}
		},
	})
}
