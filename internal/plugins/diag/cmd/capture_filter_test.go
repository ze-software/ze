// Design: docs/architecture/diagnostics/packet-capture.md -- capture filter host-name refusal
// Related: capture_filter.go -- validateCaptureFilterNoHostNames

package cmd

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// TestCaptureFilterRefusesHostName verifies AC-27 across every filter position
// where BPF expects a host, net, or gateway target, and confirms that numeric
// IPv4/IPv6 addresses, CIDR prefixes, MAC addresses, port names, protocol
// keywords, and slice expressions remain accepted. Runs on macOS and Linux.
//
// VALIDATES: spec-names-never-through-resolv-conf AC-27, Section 3.
// PREVENTS: a capture filter hostname reaching vendored go-pcap's private net.Resolver.
func TestCaptureFilterRefusesHostName(t *testing.T) {
	refusedCases := []struct {
		name     string
		iface    string
		filter   string
		wantHost string
	}{
		{name: "host", iface: "eth0", filter: "host router1", wantHost: "router1"},
		{name: "src host", iface: "eth0", filter: "src host router1.example.net", wantHost: "router1.example.net"},
		{name: "dst host", iface: "lo", filter: "dst host peer-a.example", wantHost: "peer-a.example"},
		{name: "src or dst host", iface: "eth0", filter: "src or dst host router1", wantHost: "router1"},
		{name: "ip host", iface: "eth0", filter: "ip host router1", wantHost: "router1"},
		{name: "ip6 host", iface: "eth0", filter: "ip6 host v6peer.example", wantHost: "v6peer.example"},
		{name: "net", iface: "eth0", filter: "net corp-net", wantHost: "corp-net"},
		{name: "src net", iface: "eth0", filter: "src net backbone.example", wantHost: "backbone.example"},
		{name: "gateway", iface: "eth0", filter: "gateway gw1", wantHost: "gw1"},
		{name: "bare host token", iface: "eth0", filter: "router1", wantHost: "router1"},
		{name: "dir plus bare host", iface: "eth0", filter: "src router1", wantHost: "router1"},
		{name: "negated bare host", iface: "eth0", filter: "not router1", wantHost: "router1"},
		{name: "bang bare host", iface: "eth0", filter: "!router1", wantHost: "router1"},
		{name: "conjunction bare host", iface: "eth0", filter: "tcp port 179 and router2", wantHost: "router2"},
		{name: "abbreviated host conjunction", iface: "eth0", filter: "host 192.0.2.1 and router2", wantHost: "router2"},
		{name: "parenthesized port then bare host", iface: "eth0", filter: "(tcp port bgp) and router2", wantHost: "router2"},
		{name: "host localhost", iface: "lo", filter: "host localhost", wantHost: "localhost"},
		{name: "after slice expression", iface: "eth0", filter: "tcp[tcpflags] & (tcp-syn|tcp-ack) != 0 and host router1", wantHost: "router1"},
	}

	for _, tc := range refusedCases {
		t.Run("refuse_"+tc.name, func(t *testing.T) {
			err := validateCaptureFilterNoHostNames(tc.iface, tc.filter)
			require.Error(t, err, "filter %q must be refused", tc.filter)
			opErr, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "expected *opererr.Error, got %T", err)
			assert.Equal(t, `show capture interface: the filter names the host "`+tc.wantHost+`"`, opErr.Problem())
			assert.Equal(t, "a capture filter compares addresses, and Ze looks up no name for it", opErr.Why())
			assert.Equal(t, "show capture interface "+tc.iface+" host 192.0.2.1", opErr.Fix())
		})
	}

	acceptedCases := []struct {
		name   string
		filter string
	}{
		{name: "empty", filter: ""},
		{name: "ipv4 host", filter: "host 192.0.2.1"},
		{name: "ipv6 host", filter: "host 2001:db8::1"},
		{name: "src and dst ipv4", filter: "src host 192.0.2.1 and dst host 198.51.100.2"},
		{name: "ipv4 cidr", filter: "net 192.0.2.0/24"},
		{name: "ipv6 cidr", filter: "net 2001:db8::/32"},
		{name: "partial ipv4 net", filter: "net 192.168"},
		{name: "net with mask", filter: "net 10.0.0.0 mask 255.0.0.0"},
		{name: "ether mac host", filter: "ether host aa:bb:cc:dd:ee:ff"},
		{name: "ether src mac", filter: "ether src 00:11:22:33:44:55"},
		{name: "tcp port number", filter: "tcp port 179"},
		{name: "tcp port name bgp", filter: "tcp port bgp"},
		{name: "abbreviated port names", filter: "port bgp or https"},
		{name: "portrange numeric", filter: "tcp dst portrange 1024-65535"},
		{name: "portrange named", filter: "portrange http-https"},
		{name: "ip proto name", filter: "ip proto ospf"},
		{name: "protocols and boolean", filter: "tcp and not port 22 or icmp6"},
		{name: "vlan with numeric id", filter: "vlan 100 and tcp port 179"},
		{name: "vlan standalone", filter: "vlan and host 192.0.2.1"},
		{name: "tcp flags slice", filter: "tcp[tcpflags] & (tcp-syn|tcp-ack) != 0"},
		{name: "ip slice expression", filter: "ip[0:2] > 64"},
		{name: "packet length", filter: "less 128 or greater 1500"},
		{name: "arp broadcast", filter: "arp or ip broadcast"},
	}

	for _, tc := range acceptedCases {
		t.Run("accept_"+tc.name, func(t *testing.T) {
			err := validateCaptureFilterNoHostNames("eth0", tc.filter)
			assert.NoError(t, err, "filter %q must be accepted", tc.filter)
		})
	}
}
