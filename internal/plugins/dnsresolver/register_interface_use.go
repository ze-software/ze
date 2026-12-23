// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: config.go -- parseForwardSources, the parser of the same block

package dnsresolver

import (
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/dnssource"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// Ze gives the DNS servers it learns on an interface of a named instance to no
// service of the default one. So the resolver cannot take servers from such an
// interface, and the commit refuses it. The listen addresses are not registered
// here: the check of the network block reads those of every service.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "the DNS resolver",
		SchemaPaths: []string{"service/dns-resolver/forward/dns-source/received-interface"},
		Kind:        ni.InterfaceUseName,
		Values:      receivedInterfaceUses,
	}); err != nil {
		panic("BUG: dns-resolver: interface use: " + err.Error())
	}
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
