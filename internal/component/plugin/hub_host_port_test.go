// Design: docs/architecture/fleet-config.md -- the address a hub listens on and a client dials
// Related: types.go -- HubServerConfig.Address, HubClientConfig.Address, hubHostPort

package plugin

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: the address of a hub client, and of a hub server, is one that
// net.SplitHostPort reads back as the host and the port of the block: IPv4,
// IPv6 with and without written brackets, a link-local address with its zone, a
// host name, and a server with no ip leaf.
// PREVENTS: "2001:db8::1:1791", which net.Dial and net.Listen refuse with "too
// many colons in address", and "[[2001:db8::1]]:1791" for a written pair.
//
// MUTATION: join with a plain ":" in either Address method, and the IPv6 rows
// without brackets are red for that method. Remove the two strings.Cut calls of
// hubHostPort, and the rows with brackets are red.
func TestHubAddressHostPort(t *testing.T) {
	for _, tc := range []struct{ name, host, want, split string }{
		{"IPv4", "192.0.2.1", "192.0.2.1:1791", "192.0.2.1"},
		{"IPv6", "2001:db8::1", "[2001:db8::1]:1791", "2001:db8::1"},
		{"IPv6 in brackets", "[2001:db8::1]", "[2001:db8::1]:1791", "2001:db8::1"},
		{"IPv6 wildcard", "::", "[::]:1791", "::"},
		{"zone", "fe80::1%eth0", "[fe80::1%eth0]:1791", "fe80::1%eth0"},
		{"zone in brackets", "[fe80::1%eth0]", "[fe80::1%eth0]:1791", "fe80::1%eth0"},
		{"host name", "hub.example.net", "hub.example.net:1791", "hub.example.net"},
		{"no host", "", ":1791", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for side, got := range map[string]string{
				"client": HubClientConfig{Host: tc.host, Port: 1791}.Address(),
				"server": HubServerConfig{Host: tc.host, Port: 1791}.Address(),
			} {
				assert.Equal(t, tc.want, got, side)
				host, port, err := net.SplitHostPort(got)
				require.NoError(t, err, side)
				assert.Equal(t, tc.split, host, side)
				assert.Equal(t, "1791", port, side)
			}
		})
	}
}
