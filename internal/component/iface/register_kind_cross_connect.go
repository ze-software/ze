// Design: docs/features/interfaces.md -- Interface-kind registry: cross-connect
// Related: kind_registry.go -- registry definition
// Related: cross_connect_apply.go -- makes, replaces and refuses the pairs

package iface

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/iface/ifacekind"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// zeTypeCrossConnect is the configuration list of a cable inside the router: a
// pair of connected ports.
const zeTypeCrossConnect = "cross-connect"

// crossConnectPort is the list of a cross-connect that holds its ports.
const crossConnectPort = "port"

// crossConnect is one cross-connect of a config: a veth pair of the kernel with
// a configured interface at each end. The name is that of the entry, and no
// device has it.
type crossConnect struct {
	Name string
	// Ports holds both ends, sorted by name, so that one pair has one form. The
	// kernel makes and deletes them together, so the first stands for the pair.
	Ports [2]ifaceEntry
}

// pair answers the two devices.
func (c *crossConnect) pair() [2]string {
	return [2]string{c.Ports[0].Name, c.Ports[1].Name}
}

// The kernel calls a port a veth, and that link type belongs to the veth kind,
// so this kind claims none. Its ports have no operations: configure-interfaces
// makes them.
func init() {
	registerKind(ifaceKind{
		Order:          32,
		Name:           zeTypeCrossConnect,
		Supported:      true,
		SupportedOrder: 32,
		Manageable:     true,
		HostSide:       HostSideTunnel,
		Names:          ifacekind.Names{PortList: crossConnectPort, HostSide: true},
		FurtherDevices: func(cfg *ifaceConfig) []furtherDevice {
			further := make([]furtherDevice, 0, len(cfg.CrossConnect))
			for i := range cfg.CrossConnect {
				pair := cfg.CrossConnect[i].pair()
				further = append(further, furtherDevice{name: pair[1], maker: pair[0]})
			}
			return further
		},
		Parse: func(cfg *ifaceConfig, raw map[string]any, _ parseIfaceOptions) error {
			for _, entry := range configvalue.ListEntries(raw) {
				parsed, err := parseCrossConnect(entry.Key, entry.Fields)
				if err != nil {
					return err
				}
				cfg.CrossConnect = append(cfg.CrossConnect, parsed)
			}
			return nil
		},
		Entries: func(cfg *ifaceConfig) []ifaceEntry {
			ports := make([]ifaceEntry, 0, 2*len(cfg.CrossConnect))
			for i := range cfg.CrossConnect {
				ports = append(ports, cfg.CrossConnect[i].Ports[:]...)
			}
			return ports
		},
		DesiredManaged: func(cfg *ifaceConfig, addIfaceAddrs func(string, []unitEntry), managed map[string]bool) {
			for i := range cfg.CrossConnect {
				for j := range cfg.CrossConnect[i].Ports {
					port := &cfg.CrossConnect[i].Ports[j]
					managed[port.Name] = true
					addIfaceAddrs(port.Name, port.Units)
				}
			}
		},
		DuplicateNames: func(cfg *ifaceConfig, record func(string, string) error, _ func(string, string) error) error {
			for i := range cfg.CrossConnect {
				for _, port := range cfg.CrossConnect[i].pair() {
					if err := record(port, zeTypeCrossConnect+" "+cfg.CrossConnect[i].Name+" "+crossConnectPort); err != nil {
						return err
					}
				}
			}
			return nil
		},
		Recreate: func(cfg *ifaceConfig, _ map[string]string, name string, _ Backend, creator DeviceCreator) (bool, error) {
			for i := range cfg.CrossConnect {
				switch pair := cfg.CrossConnect[i].pair(); name {
				case pair[0]:
					return true, creator.CreateVeth(pair[0], pair[1])
				case pair[1]:
					return true, nil // It comes back with the first port.
				}
			}
			return false, nil
		},
		HasName: func(cfg *ifaceConfig, name string) bool {
			return slices.ContainsFunc(cfg.CrossConnect, func(c crossConnect) bool {
				pair := c.pair()
				return slices.Contains(pair[:], name)
			})
		},
	})
}

// parseCrossConnect reads one entry. The schema asks for two ports too, but a
// start and an inactive port do not pass that check.
func parseCrossConnect(name string, fields map[string]any) (crossConnect, error) {
	kind := zeTypeCrossConnect + " " + configtext.QuoteCommandWord(name)
	path := configRootInterface + " " + kind
	parsed := crossConnect{Name: name}
	ports := configvalue.ListEntries(fields[crossConnectPort])
	slices.SortFunc(ports, func(a, b configvalue.ListEntry) int { return cmp.Compare(a.Key, b.Key) })
	if len(ports) != len(parsed.Ports) {
		return parsed, refusePortCount(path, ports)
	}
	mtu := 0
	if text, set := fields["mtu"].(string); set {
		var err error
		if mtu, err = strconv.Atoi(text); err != nil {
			return parsed, opererr.New(path+": mtu "+strconv.Quote(text)+" is not a number",
				"both ports get this value as their largest packet", "set "+path+" mtu 1500")
		}
	}
	for i := range ports {
		if err := ValidateIfaceName(ports[i].Key); err != nil {
			return parsed, opererr.Wrap(err, path+": the name of a port is no interface name",
				"Ze makes a Linux device with the name of the port",
				"delete "+path+" "+crossConnectPort+" "+configtext.QuoteCommandWord(ports[i].Key))
		}
		port, err := parseIfaceEntry(kind+" "+crossConnectPort, ports[i].Key, ports[i].Fields)
		if err != nil {
			return parsed, err
		}
		port.MTU = mtu
		port.path = path + " " + crossConnectPort + " " + configtext.QuoteCommandWord(port.Name)
		parsed.Ports[i] = port
	}
	return parsed, nil
}

func refusePortCount(path string, ports []configvalue.ListEntry) error {
	var problem, fix textbuf.Buffer
	problem.Str(path).Str(": it has ").Int(int64(len(ports))).Str(" active ports, and it needs two")
	if len(ports) > 2 {
		fix.Str("delete ").Str(path).Byte(' ').Str(crossConnectPort).Byte(' ').
			Str(configtext.QuoteCommandWord(ports[len(ports)-1].Key))
	} else {
		fix.Str("set ").Str(path).Byte(' ').Str(crossConnectPort).Str(" <name of the other port>")
	}
	return opererr.New(problem.String(), "a cross-connect is one link, and a link has two ends", fix.String())
}
