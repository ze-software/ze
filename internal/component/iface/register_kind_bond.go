// Design: docs/features/interfaces.md -- Interface-kind registry: bond
// Related: kind_registry.go -- registry definition
// Related: bond.go -- BondSpec and parser

package iface

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/core/opererr"
)

func init() {
	registerKind(ifaceKind{
		Order:           35,
		Name:            TypeBond,
		Supported:       true,
		SupportedOrder:  15,
		Manageable:      true,
		HostSide:        HostSideOwned,
		KernelLinkTypes: []string{TypeBond},
		Parse: func(cfg *ifaceConfig, raw map[string]any, _ parseIfaceOptions) error {
			for _, name := range slices.Sorted(maps.Keys(raw)) {
				if err := ValidateIfaceName(name); err != nil {
					return fmt.Errorf("bond: %w", err)
				}
				m, _ := raw[name].(map[string]any)
				entry, err := parseBondEntry(name, m)
				if err != nil {
					if _, isOp := errors.AsType[*opererr.Error](err); isOp {
						return err
					}
					return fmt.Errorf("bond %q: %w", name, err)
				}
				cfg.Bond = append(cfg.Bond, entry)
			}
			return nil
		},
		Entries: func(cfg *ifaceConfig) []ifaceEntry {
			out := make([]ifaceEntry, 0, len(cfg.Bond))
			for i := range cfg.Bond {
				out = append(out, cfg.Bond[i].ifaceEntry)
			}
			return out
		},
		DesiredManaged: func(cfg *ifaceConfig, addIfaceAddrs func(string, []unitEntry), managed map[string]bool) {
			for i := range cfg.Bond {
				e := &cfg.Bond[i]
				if e.Disable {
					continue
				}
				managed[e.Name] = true
				addIfaceAddrs(e.Name, e.Units)
			}
		},
		DuplicateNames: func(cfg *ifaceConfig, record func(string, string) error, _ func(string, string) error) error {
			for i := range cfg.Bond {
				if err := record(cfg.Bond[i].Name, TypeBond); err != nil {
					return err
				}
			}
			return nil
		},
		ValidateVPPQoS: func(cfg *ifaceConfig, check func(string, []unitEntry) error) error {
			for i := range cfg.Bond {
				if err := check(cfg.Bond[i].Name, cfg.Bond[i].Units); err != nil {
					return err
				}
			}
			return nil
		},
		Recreate: func(cfg *ifaceConfig, _ map[string]string, name string, _ Backend, creator DeviceCreator) (bool, error) {
			for i := range cfg.Bond {
				e := &cfg.Bond[i]
				if !e.Disable && e.Name == name {
					return true, creator.CreateBond(e.Spec)
				}
			}
			return false, nil
		},
		HasName: func(cfg *ifaceConfig, name string) bool {
			for i := range cfg.Bond {
				if cfg.Bond[i].Name == name {
					return true
				}
			}
			return false
		},
		CheckOffload: func(cfg *ifaceConfig, check func(*offloadConfig)) {
			for i := range cfg.Bond {
				if cfg.Bond[i].Disable {
					continue
				}
				check(cfg.Bond[i].Offload)
			}
		},
	})
}
