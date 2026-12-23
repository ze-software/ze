// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface of another one
// Related: config.go -- parseInterface, which reads the entries this file names

package isis

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// init declares the interfaces IS-IS names. It runs in the default network
// instance only, so a config that names an interface of another one is refused.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "IS-IS",
		SchemaPaths: []string{"isis/interfaces/interface/name"},
		Kind:        ni.InterfaceUseName,
		Values:      interfaceUseValues,
	}); err != nil {
		panic("BUG: isis: interface use: " + err.Error())
	}
}

// interfaceUseValues answers the entries of the IS-IS interface list. One with
// `enabled false` counts too: it would be refused on the day it is enabled.
func interfaceUseValues(root map[string]any) []ni.InterfaceUseValue {
	interfaces := configvalue.Section(Namespace+"/interfaces", root)
	var values []ni.InterfaceUseValue
	for _, entry := range configvalue.ListEntries(interfaces[labelInterface]) {
		name, err := configvalue.EntryKey(entry.Key, entry.Fields)
		if err != nil {
			continue // no config tree writes such a key record, so the entry names no interface
		}
		values = append(values, ni.InterfaceUseValue{
			Value: name,
			Path:  "isis interfaces interface " + configtext.QuoteCommandWord(entry.Key),
		})
	}
	return values
}
