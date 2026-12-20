// Design: docs/architecture/container/network.md -- published ports and listener conflict detection (V-9)
// Related: port.go -- port range parsing and port validation rules
// Related: register.go -- registers containerPortEndpoints with config.RegisterListenerContributor

package network

import (
	"net"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const enabledFalse = "false"

type bindAddress struct {
	ip     net.IP
	v6Only bool
}

// containerPortEndpoints contributes published container ports to Ze's
// listener conflict check (rule V-9). Disabled instances are skipped because
// they publish no translation rules while disabled.
func containerPortEndpoints(tree *config.Tree, _ *config.Schema) []config.ListenerEndpoint {
	if tree == nil {
		return nil
	}
	root := tree.GetContainer(containerRoot)
	if root == nil {
		return nil
	}
	networks := root.GetList(listNetwork)
	var endpoints []config.ListenerEndpoint
	for _, inst := range root.GetListOrdered(listInstance) {
		if inst.Value == nil {
			continue
		}
		if enabled, ok := inst.Value.Get(leafEnabled); ok {
			if enabled == enabledFalse {
				continue
			}
		}
		instNetworks := inst.Value.GetListOrdered(listNetwork)
		for _, portEntry := range inst.Value.GetListOrdered(listPort) {
			if portEntry.Value == nil {
				continue
			}
			eps, ok := portEntryEndpoints(inst.Key, portEntry.Key, portEntry.Value, instNetworks, networks)
			if ok {
				endpoints = append(endpoints, eps...)
			}
		}
	}
	return endpoints
}

func portEntryEndpoints(
	instanceName, portName string,
	portTree *config.Tree,
	instNetworks []struct {
		Key   string
		Value *config.Tree
	},
	networks map[string]*config.Tree,
) ([]config.ListenerEndpoint, bool) {
	protocol, ok := portEntryProtocol(portTree)
	if !ok {
		return nil, false
	}
	rawPublicPort, ok := portTree.Get(leafPublicPort)
	if !ok {
		return nil, false
	}
	span, ok := parsePortRangeWord(rawPublicPort)
	if !ok {
		return nil, false
	}
	addrs, ok := portBindAddresses(portTree, instNetworks, networks)
	if !ok {
		return nil, false
	}
	end := span.last
	if end == span.first {
		end = 0
	}
	service := containerPortService(instanceName, portName)
	endpoints := make([]config.ListenerEndpoint, 0, len(addrs))
	for _, addr := range addrs {
		endpoints = append(endpoints, config.ListenerEndpoint{
			Service:  service,
			Protocol: protocol,
			IP:       addr.ip,
			Port:     span.first,
			EndPort:  end,
			V6Only:   addr.v6Only,
		})
	}
	return endpoints, true
}

func portEntryProtocol(portTree *config.Tree) (string, bool) {
	raw, present := portTree.Get(leafProtocol)
	if present {
		switch raw {
		case "", protocolTCP:
			return config.ProtocolTCP, true
		case protocolUDP:
			return config.ProtocolUDP, true
		default:
			return "", false
		}
	}
	return config.ProtocolTCP, true
}

// parsePortRangeWord parses a single port or inclusive first-last range using
// portNumber from port.go.
func parsePortRangeWord(word string) (portRange, bool) {
	firstWord, lastWord, isRange := strings.Cut(word, "-")
	first, ok := portNumber(firstWord)
	if !ok {
		return portRange{}, false
	}
	if isRange {
		last, lastOK := portNumber(lastWord)
		if !lastOK {
			return portRange{}, false
		}
		if last < first {
			return portRange{}, false
		}
		return portRange{first: first, last: last}, true
	}
	return portRange{first: first, last: first}, true
}

func portBindAddresses(
	portTree *config.Tree,
	instNetworks []struct {
		Key   string
		Value *config.Tree
	},
	networks map[string]*config.Tree,
) ([]bindAddress, bool) {
	publicAddrs := portTree.GetSlice(leafPublicAddress)
	if len(publicAddrs) > 0 {
		out := make([]bindAddress, 0, len(publicAddrs))
		for _, raw := range publicAddrs {
			addr, err := netip.ParseAddr(raw)
			if err != nil {
				continue
			}
			addr = addr.Unmap()
			out = append(out, bindAddress{ip: net.IP(addr.AsSlice())})
		}
		return out, len(out) > 0
	}
	if len(instNetworks) == 0 {
		return nil, false
	}
	firstNet, defined := networks[instNetworks[0].Key]
	if !defined {
		return nil, false
	}
	if firstNet == nil {
		return nil, false
	}
	var hasV4, hasV6 bool
	for _, rawPrefix := range firstNet.GetSlice(leafPrefix) {
		prefix, err := netip.ParsePrefix(rawPrefix)
		if err != nil {
			continue
		}
		if prefix.Addr().Is4() {
			hasV4 = true
			continue
		}
		hasV6 = true
	}
	var out []bindAddress
	if hasV4 {
		out = append(out, bindAddress{ip: net.IPv4zero})
	}
	if hasV6 {
		out = append(out, bindAddress{ip: net.IPv6unspecified, v6Only: true})
	}
	return out, len(out) > 0
}

func containerPortService(instanceName, portName string) string {
	var tb textbuf.Buffer
	return tb.Str("container ").Str(instanceName).Str(" port ").Str(portName).String()
}
