// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface

package irr

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// A binding becomes a firewall rule on its interface, and such a rule never sees
// a packet of an interface that belongs to a named instance. The commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "the IRR check of source addresses",
		SchemaPaths: []string{"firewall/irr/interface/name"},
		Kind:        ni.InterfaceUseName,
		Values:      boundInterfaces,
	}); err != nil {
		panic("BUG: firewall-irr: interface use: " + err.Error())
	}
}

// boundInterfaces answers the interface of every `firewall irr interface` entry.
func boundInterfaces(root map[string]any) []ni.InterfaceUseValue {
	section, _ := root[configRoot].(map[string]any) // no firewall block has no binding
	irr, _ := section["irr"].(map[string]any)       // nor has a firewall block with no irr block
	entries := configvalue.ListEntries(irr["interface"])
	values := make([]ni.InterfaceUseValue, 0, len(entries))
	for _, binding := range entries {
		values = append(values, ni.InterfaceUseValue{
			Value: binding.Key,
			Path:  configRoot + " irr interface " + configtext.QuoteCommandWord(binding.Key),
		})
	}
	return values
}
