// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface of another one
// Related: server_zone.go -- the reader this file judges

package networkinstance

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// VALIDATES: AC-17: the zone of a server address names an interface in each form a config
// writes a server: an address, a host with a port, and a URL.
// PREVENTS: a server on the link of a member that the commit accepts and no packet reaches.
//
// MUTATION: drop the call of net.SplitHostPort, and "address with a port" answers nothing.
// Drop the URL branch, and the URL cases answer nothing. Return server with its brackets,
// and "address in brackets with no port" answers nothing.
func TestServerInterfaceUse(t *testing.T) {
	for _, tc := range []struct{ name, server, want string }{
		{"address", "fe80::1%eth0", "eth0"},
		{"VLAN", "fe80::1%eth0.20", "eth0.20"},
		{"address with a port", "[fe80::1%eth0]:514", "eth0"},
		{"address in brackets with no port", "[fe80::1%eth0]", "eth0"},
		{"URL", "https://[fe80::1%25eth0]/archive", "eth0"},
		{"URL with a user and a port", "http://user:pass@[fe80::1%25eth0]:8080/x", "eth0"},
		{"no zone", "fe80::1", ""},
		{"no zone, with a port", "[2001:db8::1]:514", ""},
		{"IPv4", "192.0.2.1:514", ""},
		{"host name", "log.example.net:514", ""},
		{"URL of a host name", "https://log.example.net/", ""},
		{"wrong URL", "https://[fe80::1%25eth0/", ""},
		{"socket", "/dev/log", ""},
		{"empty", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var want []InterfaceUseValue
			if tc.want != "" {
				want = []InterfaceUseValue{{Value: tc.want, Path: "a path"}}
			}
			assert.Equal(t, want, ServerInterfaceUse(tc.server, "a path"))
		})
	}
}
