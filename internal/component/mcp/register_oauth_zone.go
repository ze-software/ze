// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance whose server address names an interface

package mcp

import (
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// The MCP server reads the metadata and the keys of its authorization server
// from the default instance, so it cannot reach one on a link of a named
// instance. The commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "a link-local connection to the authorization server of MCP",
		SchemaPaths: []string{"environment/mcp/oauth/authorization-server"},
		Kind:        ni.InterfaceUseName,
		Values:      authorizationServerZoneUses,
	}); err != nil {
		panic("BUG: mcp: interface use: " + err.Error())
	}
}

// authorizationServerZoneUses answers the interface that the address of the
// authorization server names. Another auth-mode contacts no such server, so its
// address is not judged. `enabled` is not read: these settings also apply to a
// listener that `ze --mcp` starts (config.ExtractMCPSettings).
func authorizationServerZoneUses(root map[string]any) []ni.InterfaceUseValue {
	settings := configvalue.Section("environment/mcp", root)
	text, _ := settings["auth-mode"].(string) // an unset mode is never oauth
	mode, err := ParseAuthMode(text)
	// refuse-by-default: guards RegisterInterfaceUse -- an unknown mode contacts no server, and the check of the leaf refuses it.
	if err != nil {
		return nil
	}
	if mode != AuthOAuth {
		return nil
	}
	server, _ := configvalue.Section("oauth", settings)["authorization-server"].(string) // no leaf names no interface
	return ni.ServerInterfaceUse(server, "environment mcp oauth authorization-server")
}
