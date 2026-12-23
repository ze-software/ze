// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface of another one
// Related: config.go -- the reader of a probe, ip-setup included

package healthcheck

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// init declares the interface a probe adds its service addresses to. BGP
// announces them from the default network instance, so a config that names an
// interface of another one is refused.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "a BGP health check",
		SchemaPaths: []string{"bgp/healthcheck/probe/ip-setup/interface"},
		Kind:        ni.InterfaceUseName,
		Values:      interfaceUseValues,
	}); err != nil {
		panic("BUG: bgp-healthcheck: interface use: " + err.Error())
	}
}

// interfaceUseValues answers the ip-setup interface of each probe. A disabled
// probe, or one with no service address, counts too: it would be refused on the
// day it gets one.
func interfaceUseValues(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, probe := range configvalue.ListEntries(configvalue.Section(configRootBGP+"/healthcheck", root)["probe"]) {
		name, _ := configvalue.Section("ip-setup", probe.Fields)["interface"].(string) // an unset leaf names no interface
		if name == "" {
			continue
		}
		values = append(values, ni.InterfaceUseValue{
			Value: name,
			Path:  "bgp healthcheck probe " + configtext.QuoteCommandWord(probe.Key) + " ip-setup interface",
		})
	}
	return values
}
