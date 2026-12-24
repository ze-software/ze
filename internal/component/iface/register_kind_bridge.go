// Design: docs/features/interfaces.md -- Interface-kind registry: bridge
// Related: kind_registry.go -- registry definition

package iface

import (
	"fmt"

	"github.com/ze-software/ze/internal/core/configvalue"
)

func init() {
	registerKind(ifaceKind{
		Order:              40,
		Name:               TypeBridge,
		Supported:          true,
		SupportedOrder:     20,
		Manageable:         true,
		SupportsOperations: true,
		KernelLinkTypes:    []string{TypeBridge},
		Parse: func(cfg *ifaceConfig, raw map[string]any, _ parseIfaceOptions) error {
			for name, v := range raw {
				if err := ValidateIfaceName(name); err != nil {
					return fmt.Errorf("bridge: %w", err)
				}
				m, _ := v.(map[string]any)
				entryIface, err := parseIfaceEntry(TypeBridge, name, m)
				if err != nil {
					return fmt.Errorf("bridge %q: %w", name, err)
				}
				entry := bridgeEntry{ifaceEntry: entryIface}
				if stp, ok := m["stp"].(string); ok {
					entry.STP = stp == yangTrue
				}
				// configvalue.LeafList, not a []any assertion: a leaf-list carrying ONE
				// value arrives as a bare string, and the assertion dropped it.
				entry.Members = configvalue.LeafList(m["member"])
				cfg.Bridge = append(cfg.Bridge, entry)
			}
			return nil
		},
		Entries: func(cfg *ifaceConfig) []ifaceEntry {
			out := make([]ifaceEntry, 0, len(cfg.Bridge))
			for i := range cfg.Bridge {
				out = append(out, cfg.Bridge[i].ifaceEntry)
			}
			return out
		},
		DesiredManaged: func(cfg *ifaceConfig, addIfaceAddrs func(string, []unitEntry), managed map[string]bool) {
			for i := range cfg.Bridge {
				e := &cfg.Bridge[i]
				if e.Disable {
					continue
				}
				managed[e.Name] = true
				addIfaceAddrs(e.Name, e.Units)
			}
		},
		DuplicateNames: func(cfg *ifaceConfig, record func(string, string) error, _ func(string, string) error) error {
			for i := range cfg.Bridge {
				if err := record(cfg.Bridge[i].Name, TypeBridge); err != nil {
					return err
				}
			}
			return nil
		},
		ValidateVPPQoS: func(cfg *ifaceConfig, check func(string, []unitEntry) error) error {
			for i := range cfg.Bridge {
				e := &cfg.Bridge[i]
				if err := check(e.Name, e.Units); err != nil {
					return err
				}
			}
			return nil
		},
		Recreate: func(cfg *ifaceConfig, _ map[string]string, name string, _ Backend, creator DeviceCreator) (bool, error) {
			for i := range cfg.Bridge {
				e := &cfg.Bridge[i]
				if !e.Disable && e.Name == name {
					return true, creator.CreateBridge(e.Name)
				}
			}
			return false, nil
		},
		HasName: func(cfg *ifaceConfig, name string) bool {
			for i := range cfg.Bridge {
				if cfg.Bridge[i].Name == name {
					return true
				}
			}
			return false
		},
		CheckOffload: func(cfg *ifaceConfig, check func(*offloadConfig)) {
			for i := range cfg.Bridge {
				e := &cfg.Bridge[i]
				if e.Disable {
					continue
				}
				check(e.Offload)
			}
		},
	})
}
