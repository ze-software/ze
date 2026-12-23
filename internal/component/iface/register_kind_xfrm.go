// Design: docs/features/interfaces.md -- Interface-kind registry: xfrm
// Related: kind_registry.go -- registry definition

package iface

import "fmt"

func init() {
	registerKind(ifaceKind{
		Order:           70,
		Name:            zeTypeXFRM,
		Supported:       true,
		SupportedOrder:  70,
		Manageable:      false,
		KernelLinkTypes: []string{zeTypeXFRM},
		Parse: func(cfg *ifaceConfig, raw map[string]any, _ parseIfaceOptions) error {
			for name, v := range raw {
				if err := ValidateIfaceName(name); err != nil {
					return fmt.Errorf("xfrm: %w", err)
				}
				m, _ := v.(map[string]any)
				entry, err := parseXFRMEntry(name, m)
				if err != nil {
					return fmt.Errorf("xfrm %q: %w", name, err)
				}
				cfg.XFRM = append(cfg.XFRM, entry)
			}
			return nil
		},
		Entries: func(cfg *ifaceConfig) []ifaceEntry {
			out := make([]ifaceEntry, 0, len(cfg.XFRM))
			for i := range cfg.XFRM {
				out = append(out, cfg.XFRM[i].ifaceEntry)
			}
			return out
		},
		DesiredManaged: func(cfg *ifaceConfig, addIfaceAddrs func(string, []unitEntry), managed map[string]bool) {
			for i := range cfg.XFRM {
				e := &cfg.XFRM[i]
				if e.Disable {
					continue
				}
				managed[e.Name] = true
				addIfaceAddrs(e.Name, e.Units)
			}
		},
		DuplicateNames: func(cfg *ifaceConfig, record func(string, string) error, _ func(string, string) error) error {
			for i := range cfg.XFRM {
				if err := record(cfg.XFRM[i].Name, zeTypeXFRM); err != nil {
					return err
				}
			}
			return nil
		},
		Recreate: func(cfg *ifaceConfig, _ map[string]string, name string, _ Backend, creator DeviceCreator) (bool, error) {
			for i := range cfg.XFRM {
				if !cfg.XFRM[i].Disable && cfg.XFRM[i].Name == name {
					return true, creator.CreateXFRM(cfg.XFRM[i].Spec)
				}
			}
			return false, nil
		},
		HasName: func(cfg *ifaceConfig, name string) bool {
			for i := range cfg.XFRM {
				if cfg.XFRM[i].Name == name {
					return true
				}
			}
			return false
		},
	})
}
