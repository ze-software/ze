// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names a local address
// Related: config.go -- ParseConfig, the parser of the same list

package flowexport

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// The socket towards a collector is in the default instance, so it cannot bind
// an address that only an interface of a named one holds. The commit refuses
// it. The interfaces of `sampling` are not a use: Ze samples their frames below
// the instance.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "the export to a flow collector",
		SchemaPaths: []string{"flow-export/collector/source-address"},
		Kind:        ni.InterfaceUseLocalAddress,
		Values:      collectorSourceUses,
	}); err != nil {
		panic("BUG: flow-export: interface use: " + err.Error())
	}
}

// collectorSourceUses answers the source address of each collector. The word
// auto is no address, so it is left out with every other text that is none.
func collectorSourceUses(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, collector := range configvalue.ListEntries(configvalue.Section(configRootFlowExport, root)["collector"]) {
		address, _ := collector.Fields["source-address"].(string) // no leaf names no address
		if _, err := netip.ParseAddr(address); err != nil {
			continue
		}
		values = append(values, ni.InterfaceUseValue{
			Value: address,
			Path:  "flow-export collector " + configtext.QuoteCommandWord(collector.Key) + " source-address",
		})
	}
	return values
}
