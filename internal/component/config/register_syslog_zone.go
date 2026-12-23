// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance whose server address names an interface

package config

import (
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// The logger and the crash log send to the syslog server from the default
// instance, so they cannot reach one on a link of a named instance. The commit
// refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "a link-local connection to the syslog server",
		SchemaPaths: []string{"environment/log/destination"},
		Kind:        ni.InterfaceUseName,
		Values:      syslogZoneUses,
	}); err != nil {
		panic("BUG: config: interface use: " + err.Error())
	}
}

// syslogZoneUses answers the interface that the address of the syslog server
// names. The log backend is not read: the crash log sends to this address
// whatever the backend is.
func syslogZoneUses(root map[string]any) []ni.InterfaceUseValue {
	destination, _ := configvalue.Section("environment/log", root)["destination"].(string) // no leaf names no interface
	return ni.ServerInterfaceUse(destination, "environment log destination")
}
