// Design: docs/architecture/container/network.md -- show container network/interface listings and instance summary
// Related: register.go -- registers both commands as container siblings
// Related: apply.go -- holds the last applied config, records and live links

package network

import (
	"context"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	cmdShowNetworkList    = "show container network list"
	cmdShowInterfaceList  = "show container interface list"
	wireShowNetworkList   = "ze-container:show-network-list"
	wireShowInterfaceList = "ze-container:show-interface-list"
	keyNetworks           = "networks"
	keyInterfaces         = "interfaces"
	linkStateUp           = "up"
	linkStateStopped      = "stopped"
)

// NetworkRow is one row of show container network list.
type NetworkRow struct {
	Name        string   `json:"name"`
	Prefix      []string `json:"prefix"`
	Gateway     []string `json:"gateway"`
	Interface   string   `json:"interface"`
	MTU         uint32   `json:"mtu"`
	Masquerade  bool     `json:"masquerade"`
	Attached    int      `json:"attached"`
	Description string   `json:"description,omitempty"`
}

// InterfaceRow is one row of show container interface list.
type InterfaceRow struct {
	Instance   string `json:"instance"`
	Network    string `json:"network"`
	Interface  string `json:"interface"`
	Address    string `json:"address"`
	MACAddress string `json:"mac-address"`
	State      string `json:"state"`
}

// PublishedPortSummary describes one published port of an instance for detail views.
type PublishedPortSummary struct {
	Name            string   `json:"name"`
	Protocol        string   `json:"protocol"`
	PublicAddresses []string `json:"public-address,omitempty"`
	PublicPort      string   `json:"public-port"`
	ContainerPort   string   `json:"container-port"`
}

// NetworkSummary holds one instance's attachments and published ports as last applied.
type NetworkSummary struct {
	Attachments []InterfaceRow         `json:"attachments"`
	Ports       []PublishedPortSummary `json:"ports"`
}

func networkListDecl() sdk.CommandDecl {
	return sdk.CommandDecl{
		Name:    cmdShowNetworkList,
		Shape:   rpc.AnswerTypeTable,
		Columns: []string{"name", "prefix", "gateway", "interface", "mtu", "masquerade", "attached"},
	}
}

func interfaceListDecl() sdk.CommandDecl {
	return sdk.CommandDecl{
		Name:          cmdShowInterfaceList,
		Shape:         rpc.AnswerTypeTable,
		Columns:       []string{"instance", "network", "interface", "address", "mac-address", "state"},
		AddressFields: []string{"address"},
	}
}

// InstanceNetworkSummary returns the attachments and published ports of the
// named instance from the last applied configuration and live link state.
func InstanceNetworkSummary(instance string) NetworkSummary {
	return registered.instanceSummary(instance)
}

func instanceNetworkDetail(_ context.Context, instance string) map[string]any {
	summary := InstanceNetworkSummary(instance)
	return map[string]any{
		"attachments": summary.Attachments,
		"ports":       summary.Ports,
	}
}

func (m *manager) handleShowNetworkList(_ context.Context, _ []string) (any, error) {
	return map[string]any{keyNetworks: m.networkRows()}, nil
}

func (m *manager) handleShowInterfaceList(_ context.Context, _ []string) (any, error) {
	return map[string]any{keyInterfaces: m.interfaceRows()}, nil
}

func (m *manager) networkRows() []NetworkRow {
	m.mu.Lock()
	defer m.mu.Unlock()

	attachedCounts := make(map[string]int, len(m.cfg.Networks))
	for _, instance := range m.cfg.Instances {
		for _, attachment := range instance.Attachments {
			attachedCounts[attachment.Network]++
		}
	}

	rows := make([]NetworkRow, 0, len(m.cfg.Networks))
	for _, network := range m.cfg.Networks {
		prefixes := make([]string, len(network.Prefixes))
		for i, prefix := range network.Prefixes {
			prefixes[i] = prefix.String()
		}
		gateways := make([]string, len(network.Gateways))
		for i, gateway := range network.Gateways {
			gateways[i] = gateway.String()
		}
		rows = append(rows, NetworkRow{
			Name:        network.Name,
			Prefix:      prefixes,
			Gateway:     gateways,
			Interface:   network.Bridge,
			MTU:         network.MTU,
			Masquerade:  network.Masquerade,
			Attached:    attachedCounts[network.Name],
			Description: network.Description,
		})
	}
	slices.SortFunc(rows, func(a, b NetworkRow) int { return strings.Compare(a.Name, b.Name) })
	return rows
}

func (m *manager) interfaceRows() []InterfaceRow {
	m.mu.Lock()
	defer m.mu.Unlock()

	instances := slices.Clone(m.cfg.Instances)
	slices.SortFunc(instances, func(a, b Instance) int { return strings.Compare(a.Name, b.Name) })

	total := 0
	for _, instance := range instances {
		total += len(instance.Attachments)
	}
	rows := make([]InterfaceRow, 0, total)
	for _, instance := range instances {
		rows = append(rows, m.instanceInterfaceRowsLocked(instance)...)
	}
	return rows
}

func (m *manager) instanceSummary(name string) NetworkSummary {
	m.mu.Lock()
	defer m.mu.Unlock()

	summary := NetworkSummary{
		Attachments: []InterfaceRow{},
		Ports:       []PublishedPortSummary{},
	}
	for _, instance := range m.cfg.Instances {
		if instance.Name != name {
			continue
		}
		summary.Attachments = m.instanceInterfaceRowsLocked(instance)
		summary.Ports = summarizePorts(instance.Ports)
		return summary
	}
	return summary
}

// instanceInterfaceRowsLocked builds the attachment rows for one instance.
// MUST be called with m.mu held.
func (m *manager) instanceInterfaceRowsLocked(instance Instance) []InterfaceRow {
	live := m.live[instance.Name]
	rows := make([]InterfaceRow, 0, len(instance.Attachments))
	for _, attachment := range instance.Attachments {
		hostEnd, state := liveLinkState(live, attachment.Network)
		var assigned []netip.Addr
		if record, ok := m.records[attachment.Network]; ok {
			assigned = record.Instances[instance.Name].Addresses
		}
		rows = append(rows, InterfaceRow{
			Instance:   instance.Name,
			Network:    attachment.Network,
			Interface:  hostEnd,
			Address:    formatAddresses(assigned),
			MACAddress: attachment.HardwareAddress,
			State:      state,
		})
	}
	return rows
}

func liveLinkState(links []liveLink, network string) (hostEnd, state string) {
	for _, link := range links {
		if link.plan.network == network {
			return link.hostEnd, linkStateUp
		}
	}
	return "", linkStateStopped
}

func formatAddresses(addresses []netip.Addr) string {
	if len(addresses) == 0 {
		return ""
	}
	if len(addresses) == 1 {
		return addresses[0].String()
	}
	var tb textbuf.Buffer
	for i, addr := range addresses {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(addr.String())
	}
	return tb.String()
}

func summarizePorts(ports []Port) []PublishedPortSummary {
	out := make([]PublishedPortSummary, 0, len(ports))
	for _, port := range ports {
		var pubAddrs []string
		if len(port.PublicAddresses) > 0 {
			pubAddrs = make([]string, len(port.PublicAddresses))
			for i, addr := range port.PublicAddresses {
				pubAddrs[i] = addr.String()
			}
		}
		out = append(out, PublishedPortSummary{
			Name:            port.Name,
			Protocol:        port.Protocol,
			PublicAddresses: pubAddrs,
			PublicPort:      port.PublicPorts.String(),
			ContainerPort:   port.ContainerPorts.String(),
		})
	}
	return out
}
