// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Design: docs/architecture/config/yang-config-design.md -- per-server listener-aware source-address check, closed leaves, and network-instance check
// Related: config.go -- parseForwardSources and parseForward, the parsers of the same block

package dnsresolver

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/dnssource"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// dnsResolverListenerSourceSpec resolves Option A (source-address listener and
// source-listener <name>) against declared service dns-resolver listener entries.
var dnsResolverListenerSourceSpec = config.ListenerSourceSpec{
	ServicePath: "service dns-resolver",
	Listeners:   dnsResolverListenerCandidatesFromTree,
}

// Ze gives the DNS servers it learns on an interface of a named instance to no
// service of the default one. So the resolver cannot take servers from such an
// interface, and the commit refuses it. The listen addresses are not registered
// here: the check of the network block reads those of every service.
//
// Register the shared listener-aware source-address check, startup closed
// leaves (source-address and source-listener), and default-instance
// InterfaceUse check together for every forward server entry.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "the DNS resolver",
		SchemaPaths: []string{"service/dns-resolver/forward/dns-source/received-interface"},
		Kind:        ni.InterfaceUseName,
		Values:      receivedInterfaceUses,
	}); err != nil {
		panic("BUG: dns-resolver: interface use: " + err.Error())
	}
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:                    "dns-resolver-source-address",
		Path:                    "service/dns-resolver/forward/server[*]",
		Service:                 "DNS resolver",
		Feature:                 "the DNS resolver",
		Effect:                  "the upstream server is kept in the configuration and not contacted",
		SupportsNetworkInstance: true,
		Target: func(_ *config.Tree, key string) string {
			return key
		},
		Listener: &dnsResolverListenerSourceSpec,
	}); err != nil {
		panic("BUG: dns-resolver: source-address registration: " + err.Error())
	}
}

func dnsResolverListenerCandidatesFromTree(root *config.Tree) []config.ListenerCandidate {
	if root == nil {
		return nil
	}
	svc := root.GetContainer(configRootService)
	if svc == nil {
		return nil
	}
	res := svc.GetContainer("dns-resolver")
	if res == nil {
		return nil
	}
	listeners := res.GetListOrdered("listener")
	out := make([]config.ListenerCandidate, 0, len(listeners))
	for _, l := range listeners {
		ip, _ := l.Value.Get("ip")
		networkInstance, _ := l.Value.Get("network-instance")
		out = append(out, config.ListenerCandidate{
			Name:            l.Key,
			IP:              ip,
			NetworkInstance: networkInstance,
		})
	}
	return out
}

// receivedInterfaceUses answers the interfaces whose learned DNS servers an
// enabled resolver forwards to. A disabled one forwards nothing, and
// checkEnabled lets it stay incomplete.
func receivedInterfaceUses(root map[string]any) []ni.InterfaceUseValue {
	resolver := configvalue.Section("service/dns-resolver", root)
	// The default of the leaf is false, and the commit that enables the resolver judges its interfaces.
	if enabled, _ := configvalue.Bool(resolver["enabled"]); !enabled {
		return nil
	}
	source := configvalue.Section("forward/"+dnssource.ContainerKey, resolver)
	var values []ni.InterfaceUseValue
	for _, name := range configvalue.LeafList(source["received-interface"]) {
		if name == "" {
			continue
		}
		values = append(values, ni.InterfaceUseValue{Value: name, Path: forwardDNSSourcePath + " received-interface"})
	}
	return values
}
