// Design: docs/architecture/cli/command-namespacing.md -- a server address that names an interface of another instance
// Related: register_interface_use.go -- the local addresses of a container port
// Related: imagestore/registry_list.go -- parseMirror, which accepts an address with a zone

package container

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// The image fetch runs in the default network instance. A mirror whose
// link-local address names an interface of another one is refused.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "a link-local connection to a registry mirror",
		SchemaPaths: []string{"container/registry/mirror/address"},
		Kind:        ni.InterfaceUseName,
		Values:      mirrorZoneValues,
	}); err != nil {
		panic("BUG: container: mirror zone: " + err.Error())
	}
}

// mirrorZoneValues answers the interface the mirror of each registry names.
func mirrorZoneValues(root map[string]any) []ni.InterfaceUseValue {
	registries := configvalue.ListEntries(configvalue.Section(configRoot, root)["registry"])
	values := make([]ni.InterfaceUseValue, 0, len(registries))
	for _, registry := range registries {
		address, _ := configvalue.Section("mirror", registry.Fields)["address"].(string) // a registry with no mirror names no server
		values = append(values, ni.ServerInterfaceUse(address,
			"container registry "+configtext.QuoteCommandWord(registry.Key)+" mirror address")...)
	}
	return values
}
