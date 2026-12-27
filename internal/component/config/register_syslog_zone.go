// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance whose server address names an interface

package config

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/env"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// A configured syslog collector sends from its configured network-instance
// (default when omitted), so a link-local collector address must name an
// interface belonging to that same network instance.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "a link-local connection to the syslog server",
		SchemaPaths: []string{"system/log/syslog/host/address"},
		Kind:        ni.InterfaceUseName,
		Values:      syslogZoneUses,
		InInstance:  syslogZoneInInstanceUses,
	}); err != nil {
		panic("BUG: config: interface use: " + err.Error())
	}
}

// syslogZoneUses answers the interface that each default-instance syslog
// collector address (`system/log/syslog/host[*]/address` without a named
// network-instance, or `ze.log.destination`) names.
func syslogZoneUses(root map[string]any) []ni.InterfaceUseValue {
	if root == nil {
		return nil
	}
	syslogSec := configvalue.Section("system/log/syslog", root)
	var values []ni.InterfaceUseValue
	for _, entry := range configvalue.ListEntries(syslogSec["host"]) {
		rawNI, _ := entry.Fields[defaultNetworkInstanceLeaf].(string) // absent or non-string leaf means default instance
		if normalizeNetworkInstance(rawNI) != ni.DefaultName {
			continue
		}
		setting := "system log syslog host " + configtext.QuoteCommandWord(entry.Key)
		values = append(values, ni.ServerInterfaceUse(entry.Key, setting)...)
	}
	if dest := env.Get("ze.log.destination"); dest != "" {
		values = append(values, ni.ServerInterfaceUse(dest, "ze.log.destination")...)
	}
	return values
}

// syslogZoneInInstanceUses answers the interface that each named-instance
// syslog collector address (`system/log/syslog/host[*]/address` with a named
// `network-instance`) names.
func syslogZoneInInstanceUses(root map[string]any) []ni.InstanceInterfaceValue {
	if root == nil {
		return nil
	}
	syslogSec := configvalue.Section("system/log/syslog", root)
	var values []ni.InstanceInterfaceValue
	for _, entry := range configvalue.ListEntries(syslogSec["host"]) {
		rawNI, _ := entry.Fields[defaultNetworkInstanceLeaf].(string) // absent or non-string leaf means default instance
		inst := normalizeNetworkInstance(rawNI)
		if inst == ni.DefaultName {
			continue
		}
		setting := "system log syslog host " + configtext.QuoteCommandWord(entry.Key)
		for _, v := range ni.ServerInterfaceUse(entry.Key, setting) {
			values = append(values, ni.InstanceInterfaceValue{
				Instance:          inst,
				InterfaceUseValue: v,
			})
		}
	}
	return values
}
