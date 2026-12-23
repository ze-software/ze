// Design: docs/features/interfaces.md -- Interface-kind registry: veth
// Related: kind_registry.go -- registry definition

package iface

import (
	"fmt"

	"github.com/ze-software/ze/internal/core/iface/ifacekind"
)

func init() {
	registerKind(ifaceKind{
		Order:              30,
		Name:               TypeVeth,
		Supported:          true,
		SupportedOrder:     30,
		Manageable:         true,
		SupportsOperations: true,
		KernelLinkTypes:    []string{TypeVeth},
		Names:              ifacekind.Names{PeerLeaf: "peer"},
		FurtherDevices: func(cfg *ifaceConfig) []furtherDevice {
			var peers []furtherDevice
			for i := range cfg.Veth {
				if e := &cfg.Veth[i]; e.Peer != "" {
					peers = append(peers, furtherDevice{name: e.Peer, maker: e.Name, disabled: e.Disable})
				}
			}
			return peers
		},
		Parse: func(cfg *ifaceConfig, raw map[string]any, _ parseIfaceOptions) error {
			for name, v := range raw {
				if err := ValidateIfaceName(name); err != nil {
					return fmt.Errorf("veth: %w", err)
				}
				m, _ := v.(map[string]any)
				entryIface, err := parseIfaceEntry(TypeVeth, name, m)
				if err != nil {
					return fmt.Errorf("veth %q: %w", name, err)
				}
				entry := vethEntry{ifaceEntry: entryIface}
				if peer, ok := m["peer"].(string); ok {
					if err := ValidateIfaceName(peer); err != nil {
						return fmt.Errorf("veth %q peer: %w", name, err)
					}
					entry.Peer = peer
				}
				cfg.Veth = append(cfg.Veth, entry)
			}
			return nil
		},
		Entries: func(cfg *ifaceConfig) []ifaceEntry {
			out := make([]ifaceEntry, 0, len(cfg.Veth))
			for _, e := range cfg.Veth {
				out = append(out, e.ifaceEntry)
			}
			return out
		},
		DesiredManaged: func(cfg *ifaceConfig, addIfaceAddrs func(string, []unitEntry), managed map[string]bool) {
			for _, e := range cfg.Veth {
				if e.Disable {
					continue
				}
				managed[e.Name] = true
				addIfaceAddrs(e.Name, e.Units)
			}
		},
		DuplicateNames: func(cfg *ifaceConfig, record func(string, string) error, checkGranted func(string, string) error) error {
			for i := range cfg.Veth {
				if err := record(cfg.Veth[i].Name, TypeVeth); err != nil {
					return err
				}
				if err := checkGranted("veth peer", cfg.Veth[i].Peer); err != nil {
					return err
				}
			}
			return nil
		},
		ValidateVPPQoS: func(cfg *ifaceConfig, check func(string, []unitEntry) error) error {
			for _, e := range cfg.Veth {
				if err := check(e.Name, e.Units); err != nil {
					return err
				}
			}
			return nil
		},
		Recreate: func(cfg *ifaceConfig, _ map[string]string, name string, _ Backend, creator DeviceCreator) (bool, error) {
			for _, e := range cfg.Veth {
				if e.Disable {
					continue
				}
				if e.Name != name {
					continue
				}
				return true, creator.CreateVeth(e.Name, e.peerDevice())
			}
			return false, nil
		},
		HasName: func(cfg *ifaceConfig, name string) bool {
			for i := range cfg.Veth {
				if cfg.Veth[i].Name == name {
					return true
				}
			}
			return false
		},
		CheckOffload: func(cfg *ifaceConfig, check func(*offloadConfig)) {
			for _, e := range cfg.Veth {
				if e.Disable {
					continue
				}
				check(e.Offload)
			}
		},
	})
}
