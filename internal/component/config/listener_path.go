// Design: docs/architecture/config/syntax.md -- the setting a refused listen address is written in
// Overview: listener.go -- ListenerEndpoint, which carries the path

package config

import (
	"strings"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// listenerAddressPath answers the config path of the `ip` leaf of the entry
// called key in svc's server list, such as `environment web server main ip`.
func listenerAddressPath(svc ListenerService, key string) string {
	return listenerEntryPath(svc, key) + " ip"
}

// listenerEntryPath answers the config path of the entry called key in svc's
// server list, such as `environment web server main`.
func listenerEntryPath(svc ListenerService, key string) string {
	var path textbuf.Buffer
	for _, name := range svc.Containers {
		path.Str(name).Byte(' ')
	}
	return path.Str(svc.ListName).Byte(' ').Str(configtext.QuoteCommandWord(key)).String()
}

// splitZone parts an address from its zone, which is empty for most addresses.
func splitZone(address string) (bare, zone string) {
	bare, zone, _ = strings.Cut(address, "%")
	return bare, zone
}
