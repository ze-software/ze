// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance whose server address names an interface

package config

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/env"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// The logger and the crash log send to configured syslog collectors from the
// default instance, so they cannot reach one on a link of a named instance.
// The commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "a link-local connection to the syslog server",
		SchemaPaths: []string{"system/log/syslog/host/address"},
		Kind:        ni.InterfaceUseName,
		Values:      syslogZoneUses,
	}); err != nil {
		panic("BUG: config: interface use: " + err.Error())
	}
}

// syslogZoneUses answers the interface that each configured syslog collector
// address (`system/log/syslog/host[*]/address` or `ze.log.destination`) names.
func syslogZoneUses(root map[string]any) []ni.InterfaceUseValue {
	if root == nil {
		return nil
	}
	syslogSec := configvalue.Section("system/log/syslog", root)
	var values []ni.InterfaceUseValue
	for _, entry := range configvalue.ListEntries(syslogSec["host"]) {
		setting := "system log syslog host " + configtext.QuoteCommandWord(entry.Key)
		values = append(values, ni.ServerInterfaceUse(entry.Key, setting)...)
	}
	if dest := env.Get("ze.log.destination"); dest != "" {
		values = append(values, ni.ServerInterfaceUse(dest, "ze.log.destination")...)
	}
	return values
}
