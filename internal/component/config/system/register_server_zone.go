// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance whose server address names an interface

package system

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// Ze asks PeeringDB, downloads the delegation files and the update manifest,
// and uploads the config archives from the default instance. So it cannot reach
// such a server on a link of a named instance. The commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature: "a link-local connection to the server of a system URL",
		SchemaPaths: []string{
			"system/peeringdb/url",
			"system/rir/delegation-source/url",
			"system/update-check/url",
			"system/archive/location",
		},
		Kind:   ni.InterfaceUseName,
		Values: serverZoneUses,
	}); err != nil {
		panic("BUG: system: interface use: " + err.Error())
	}
}

// serverZoneUses answers the interface that each URL under `system` names. A
// file:// archive names none.
func serverZoneUses(root map[string]any) []ni.InterfaceUseValue {
	section := configvalue.Section("system", root)
	var values []ni.InterfaceUseValue
	add := func(fields map[string]any, leaf, path string) {
		location, _ := fields[leaf].(string) // no leaf names no interface
		values = append(values, ni.ServerInterfaceUse(location, path+" "+leaf)...)
	}

	add(configvalue.Section("peeringdb", section), "url", "system peeringdb")
	for _, source := range configvalue.ListEntries(configvalue.Section("rir", section)["delegation-source"]) {
		add(source.Fields, "url", "system rir delegation-source "+configtext.QuoteCommandWord(source.Key))
	}
	add(configvalue.Section("update-check", section), "url", "system update-check")
	for _, archive := range configvalue.ListEntries(section["archive"]) {
		add(archive.Fields, "location", "system archive "+configtext.QuoteCommandWord(archive.Key))
	}
	return values
}
