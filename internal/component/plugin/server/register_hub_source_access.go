// Design: docs/architecture/config/yang-config-design.md -- Service blocks in shared containers
// Related: ../../managed/register.go -- bus/hub/server[*] and bus/hub/client[*] entry blocks

package server

import "github.com/ze-software/ze/internal/component/config"

func init() {
	// Register the plugin hub's listener children block under the shared
	// bus/hub container. A startup refusal inside one server entry still
	// matches the more specific bus/hub/server[*] block and drops only that
	// entry, whereas a refusal on allow-from or deny-from drops server,
	// allow-from, and deny-from together while keeping client and allowing
	// the auto-generated local hub for Ze's own forked plugins.
	if err := config.RegisterServiceChildren("bus/hub", "plugin-hub", "server", "allow-from", "deny-from"); err != nil {
		panic("BUG: plugin server: hub service children registration: " + err.Error())
	}
	// The block of one server entry is registered in
	// internal/component/managed/register.go.
	config.RegisterListenerDefaultInstanceOnly("bus-hub",
		"the plugin programs that Ze starts connect to it in the main router")
}
