// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- the Flowtriq report client, which works in the default instance

package flowtriq

import (
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// The reporter posts to the Flowtriq API from the default instance, so it
// cannot reach a server on a link of a named instance. The commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "a link-local connection to the Flowtriq API",
		SchemaPaths: []string{configRoot + "/api-base"},
		Kind:        ni.InterfaceUseName,
		Values:      apiBaseZoneUses,
	}); err != nil {
		panic("BUG: flowtriq: interface use: " + err.Error())
	}
}

// apiBaseZoneUses answers the interface that the URL of the API names. A
// reporter that is not enabled posts nothing, and Config.Validate does not
// judge its URL, so neither does this.
func apiBaseZoneUses(root map[string]any) []ni.InterfaceUseValue {
	section := configvalue.Section(configRoot, root)
	if enabled, _ := cfgBool(section["enabled"]); !enabled {
		return nil
	}
	base, _ := section["api-base"].(string) // the default URL names a host, not an address
	return ni.ServerInterfaceUse(base, "ddos flowtriq api-base")
}
