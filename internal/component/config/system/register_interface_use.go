// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: dns_source.go -- RouterDNSSource, the parser of the same block

package system

import (
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/dnssource"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// Ze gives the DNS servers it learns on an interface of a named instance to no
// service of the default one. So the router cannot take its own servers from
// such an interface, and the commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "the DNS server list of the router",
		SchemaPaths: []string{"system/dns-source/received-interface"},
		Kind:        ni.InterfaceUseName,
		Values:      receivedInterfaceUses,
	}); err != nil {
		panic("BUG: system: interface use: " + err.Error())
	}
}

// receivedInterfaceUses answers the interfaces whose learned DNS servers the
// router uses.
func receivedInterfaceUses(root map[string]any) []ni.InterfaceUseValue {
	source := configvalue.Section("system/"+dnssource.ContainerKey, root)
	var values []ni.InterfaceUseValue
	for _, name := range configvalue.LeafList(source["received-interface"]) {
		if name == "" {
			continue
		}
		values = append(values, ni.InterfaceUseValue{Value: name, Path: routerDNSSourcePath + " received-interface"})
	}
	return values
}
