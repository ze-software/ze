// Design: docs/features/interfaces.md -- Interface-kind registry: dummy
// Related: kind_registry.go -- registry definition

package iface

import (
	"errors"
	"fmt"
)

func init() {
	registerKind(ifaceKind{
		Order:              20,
		Name:               TypeDummy,
		Supported:          true,
		SupportedOrder:     40,
		Manageable:         true,
		SupportsOperations: true,
		KernelLinkTypes:    []string{TypeDummy},
		Parse: func(cfg *ifaceConfig, raw map[string]any, _ parseIfaceOptions) error {
			for name, v := range raw {
				if err := ValidateIfaceName(name); err != nil {
					return fmt.Errorf("dummy: %w", err)
				}
				m, _ := v.(map[string]any)
				entry, err := parseIfaceEntry(TypeDummy, name, m)
				if err != nil {
					return fmt.Errorf("dummy %q: %w", name, err)
				}
				cfg.Dummy = append(cfg.Dummy, entry)
			}
			return nil
		},
		Entries: func(cfg *ifaceConfig) []ifaceEntry {
			return cfg.Dummy
		},
		DesiredManaged: func(cfg *ifaceConfig, addIfaceAddrs func(string, []unitEntry), managed map[string]bool) {
			for _, e := range cfg.Dummy {
				if e.Disable {
					continue
				}
				managed[e.Name] = true
				addIfaceAddrs(e.Name, e.Units)
			}
		},
		DuplicateNames: func(cfg *ifaceConfig, record func(string, string) error, _ func(string, string) error) error {
			for i := range cfg.Dummy {
				if err := record(cfg.Dummy[i].Name, TypeDummy); err != nil {
					return err
				}
			}
			return nil
		},
		ValidateVPPQoS: func(cfg *ifaceConfig, check func(string, []unitEntry) error) error {
			for _, e := range cfg.Dummy {
				if err := check(e.Name, e.Units); err != nil {
					return err
				}
			}
			return nil
		},
		Recreate: func(cfg *ifaceConfig, _ map[string]string, name string, b Backend, creator DeviceCreator) (bool, error) {
			for _, e := range cfg.Dummy {
				if !e.Disable && e.Name == name {
					if err := creator.CreateDummy(e.Name); err != nil {
						if errors.Is(err, ErrInterfaceExists) {
							// It was never deleted, so it still has its LCP pair.
							return true, nil
						}
						return true, err
					}
					if cfg.Backend == vppBackendName {
						return true, b.SetupLCPPair(e.Name, e.Name)
					}
					return true, nil
				}
			}
			return false, nil
		},
		HasName: func(cfg *ifaceConfig, name string) bool {
			for i := range cfg.Dummy {
				if cfg.Dummy[i].Name == name {
					return true
				}
			}
			return false
		},
		CheckOffload: func(cfg *ifaceConfig, check func(*offloadConfig)) {
			for _, e := range cfg.Dummy {
				if e.Disable {
					continue
				}
				check(e.Offload)
			}
		},
	})
}
