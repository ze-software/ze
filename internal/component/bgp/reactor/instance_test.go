// Design: docs/guide/bgp-policy.md -- Policy model, the RFC 8212 default for an absent direction
// Related: rfc8212_warning.go -- rfc8212Fix

package reactor

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestRFC8212FixNamesTheInstance checks the command the daemon logs for a peer with
// no policy, at each level a peer is configured at.
//
// VALIDATES: the command is the whole path from the root, instance included.
// PREVENTS: a command that makes a peer in the default instance.
func TestRFC8212FixNamesTheInstance(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings PeerSettings
		want     string
	}{
		{"default instance", PeerSettings{Name: "paris"}, "set bgp peer paris filter import final accept"},
		{"named instance", PeerSettings{Name: "paris", NetworkInstance: "red"}, "set network instance red bgp peer paris filter import final accept"},
		{"group of a named instance", PeerSettings{Name: "paris", GroupName: "transit", NetworkInstance: "red"}, "set network instance red bgp group transit peer paris filter import final accept"},
		{"dynamic member", PeerSettings{Name: "dyn-1", GroupName: "clients", IsDynamic: true, NetworkInstance: "red"}, "set network instance red bgp group clients filter import final accept"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, rfc8212Fix(&tc.settings, "import"))
		})
	}
}
