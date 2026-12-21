// Design: docs/features/interfaces.md -- Interface-kind registry: pppoe-client
// Related: kind_registry.go -- registry definition

package iface

import "fmt"

const zeTypePPPoEClient = "pppoe-client"

func init() {
	registerKind(ifaceKind{
		Order:      80,
		Name:       zeTypePPPoEClient,
		Supported:  false,
		Manageable: false,
		Parse: func(cfg *ifaceConfig, raw map[string]any, _ parseIfaceOptions) error {
			pppoeSchema, err := loadPPPoEClientSchema()
			if err != nil {
				return err
			}
			for name, v := range raw {
				if err := ValidateIfaceName(name); err != nil {
					return fmt.Errorf("pppoe-client: %w", err)
				}
				m, _ := v.(map[string]any)
				entry, err := parsePPPoEClientEntry(name, m, pppoeSchema)
				if err != nil {
					return fmt.Errorf("pppoe-client %q: %w", name, err)
				}
				cfg.PPPoEClient = append(cfg.PPPoEClient, entry)
			}
			return nil
		},
		DuplicateNames: func(cfg *ifaceConfig, record func(string, string) error, _ func(string, string) error) error {
			for i := range cfg.PPPoEClient {
				if err := record(cfg.PPPoEClient[i].Name, zeTypePPPoEClient); err != nil {
					return err
				}
			}
			return nil
		},
	})
}
