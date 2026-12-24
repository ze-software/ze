// Design: docs/features/interfaces.md -- Interface-kind registry: wireguard
// Related: kind_registry.go -- registry definition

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
		Order:           60,
		Name:            zeTypeWireguard,
		Supported:       true,
		SupportedOrder:  60,
		Manageable:      true,
		HostSide:        HostSideTunnel,
		KernelLinkTypes: []string{zeTypeWireguard},
		Parse: func(cfg *ifaceConfig, raw map[string]any, opts parseIfaceOptions) error {
			for _, name := range slices.Sorted(maps.Keys(raw)) {
				if err := ValidateIfaceName(name); err != nil {
					return fmt.Errorf("wireguard: %w", err)
				}
				m, _ := raw[name].(map[string]any)
				var entry wireguardEntry
				var err error
				if opts.resolveWireguard {
					entry, err = parseWireguardEntry(name, m, opts.groups)
				} else {
					entry, err = parseWireguardEntryUnresolved(name, m)
				}
				if err != nil {
					if _, isOp := errors.AsType[*opererr.Error](err); isOp {
						return err
					}
					return fmt.Errorf("wireguard %q: %w", name, err)
				}
				cfg.Wireguard = append(cfg.Wireguard, entry)
			}
			return nil
		},
		Entries: func(cfg *ifaceConfig) []ifaceEntry {
			out := make([]ifaceEntry, 0, len(cfg.Wireguard))
			for i := range cfg.Wireguard {
				out = append(out, cfg.Wireguard[i].ifaceEntry)
			}
			return out
		},
		DesiredManaged: func(cfg *ifaceConfig, addIfaceAddrs func(string, []unitEntry), managed map[string]bool) {
			for i := range cfg.Wireguard {
				e := &cfg.Wireguard[i]
				if e.Disable {
					continue
				}
				managed[e.Name] = true
				addIfaceAddrs(e.Name, e.Units)
			}
		},
		DuplicateNames: func(cfg *ifaceConfig, record func(string, string) error, _ func(string, string) error) error {
			for i := range cfg.Wireguard {
				if err := record(cfg.Wireguard[i].Name, zeTypeWireguard); err != nil {
					return err
				}
			}
			return nil
		},
		Recreate: func(cfg *ifaceConfig, _ map[string]string, name string, b Backend, creator DeviceCreator) (bool, error) {
			for i := range cfg.Wireguard {
				e := &cfg.Wireguard[i]
				if !e.Disable && e.Name == name {
					if err := creator.CreateWireguardDevice(e.Name); err != nil {
						return true, err
					}
					return true, b.ConfigureWireguardDevice(e.Spec)
				}
			}
			return false, nil
		},
		HasName: func(cfg *ifaceConfig, name string) bool {
			for i := range cfg.Wireguard {
				if cfg.Wireguard[i].Name == name {
					return true
				}
			}
			return false
		},
	})
}
