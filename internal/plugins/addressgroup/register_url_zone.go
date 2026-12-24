// Design: docs/architecture/address-group-owner.md -- the url member source, which the default instance downloads

package addressgroup

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// Ze downloads the list of an address group from the default instance, so it
// cannot reach a server on a link of a named instance. The commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "a link-local connection to the server of an address group list",
		SchemaPaths: []string{"policy/address-group/url"},
		Kind:        ni.InterfaceUseName,
		Values:      groupURLZoneUses,
	}); err != nil {
		panic("BUG: addressgroup: interface use: " + err.Error())
	}
}

// groupURLZoneUses answers the interface that the URL of each address group
// names.
func groupURLZoneUses(root map[string]any) []ni.InterfaceUseValue {
	entries := configvalue.ListEntries(configvalue.Section("policy", root)[leafAddressGroup])
	values := make([]ni.InterfaceUseValue, 0, len(entries))
	for _, group := range entries {
		location, _ := group.Fields[sourceKindURL].(string) // a group of another source has no URL
		path := "policy address-group " + configtext.QuoteCommandWord(group.Key) + " url"
		values = append(values, ni.ServerInterfaceUse(location, path)...)
	}
	return values
}
