// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: config.go -- ExtractParameters, the parser of the same list

package pppoe

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// The PPPoE sessions and their routes are in the default instance, so the
// access server cannot serve an interface of a named one. The commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "the PPPoE access server",
		SchemaPaths: []string{"pppoe/interface/name"},
		Kind:        ni.InterfaceUseName,
		Values:      accessInterfaceUses,
	}); err != nil {
		panic("BUG: pppoe: interface use: " + err.Error())
	}
}

// accessInterfaceUses answers each access interface. A disabled access server
// counts, because the checks of its config judge it too.
func accessInterfaceUses(root map[string]any) []ni.InterfaceUseValue {
	entries := configvalue.ListEntries(configvalue.Section(configRoot, root)["interface"])
	values := make([]ni.InterfaceUseValue, 0, len(entries))
	for _, access := range entries {
		values = append(values, ni.InterfaceUseValue{
			Value: access.Key,
			Path:  "pppoe interface " + configtext.QuoteCommandWord(access.Key),
		})
	}
	return values
}
