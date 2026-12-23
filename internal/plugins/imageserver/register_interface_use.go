// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: config.go -- parseConfigMap, the parser of the same leaf

package imageserver

import (
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// The sockets of the image server are in the default instance, so it cannot
// serve an interface of a named one. The commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "the image server",
		SchemaPaths: []string{"service/image-server/listen-interface"},
		Kind:        ni.InterfaceUseName,
		Values:      listenInterfaceUses,
	}); err != nil {
		panic("BUG: image-server: interface use: " + err.Error())
	}
}

// listenInterfaceUses answers each listen interface of an enabled server. A
// disabled one listens nowhere, and verifyConfig does not judge its interfaces.
func listenInterfaceUses(root map[string]any) []ni.InterfaceUseValue {
	server := configvalue.Section("service/image-server", root)
	// The default of the leaf is false, and the commit that enables the server judges its interfaces.
	if enabled, _ := configvalue.Bool(server["enabled"]); !enabled {
		return nil
	}
	var values []ni.InterfaceUseValue
	for _, name := range configvalue.LeafList(server["listen-interface"]) {
		if name == "" {
			continue
		}
		values = append(values, ni.InterfaceUseValue{Value: name, Path: "service image-server listen-interface"})
	}
	return values
}
