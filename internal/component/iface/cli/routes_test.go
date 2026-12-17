package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ifacepkg "github.com/ze-software/ze/internal/component/iface"
)

// TestRouteTableNamesTheShowRouteKeys verifies that `ze interface routes`
// heads the columns of its offline route table with the `show route` row keys
// in lowercase kebab-case, and fills each column from the matching route field.
//
// VALIDATES: spec-show-rib-10-kernel-route-keys AC-6: the headers read prefix,
// next-hop, interface, protocol, metric, family, a gatewayed row prints its
// gateway and egress interface under next-hop and interface, and a connected
// row prints `-` under next-hop.
// PREVENTS: the offline table keeping destination, nexthop and device, a second
// spelling of the fields the daemon answer names prefix, next-hop and interface.
func TestRouteTableNamesTheShowRouteKeys(t *testing.T) {
	var out bytes.Buffer
	require.NoError(t, writeRouteTable(&out, []ifacepkg.KernelRoute{
		{Destination: "10.0.0.0/8", NextHop: "192.0.2.2", Device: "eth0", Protocol: "bgp", Metric: 20, Family: "ipv4"},
		{Destination: "192.0.2.0/24", Device: "eth1", Protocol: "kernel", Family: "ipv4"},
	}))

	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	require.Len(t, lines, 4, "a header, a rule and one line per route: %q", out.String())
	assert.Equal(t, []string{"prefix", "next-hop", "interface", "protocol", "metric", "family"}, strings.Fields(lines[0]))
	for _, retired := range []string{"destination", "nexthop", "device", "DESTINATION", "NEXTHOP", "DEVICE"} {
		assert.NotContains(t, lines[0], retired, "the route table header must not name %q", retired)
	}
	assert.Equal(t, []string{"10.0.0.0/8", "192.0.2.2", "eth0", "bgp", "20", "ipv4"}, strings.Fields(lines[2]))
	assert.Equal(t, []string{"192.0.2.0/24", "-", "eth1", "kernel", "0", "ipv4"}, strings.Fields(lines[3]))
}
