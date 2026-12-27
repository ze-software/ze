// Design: docs/architecture/web-interface.md -- per-instance self-signed TLS certificates
// Related: selfcert.go -- WebCertHostsInInstance, GenerateWebCertInInstance

package selfcert

import (
	"crypto/x509"
	"encoding/pem"
	"net"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

func parseCertIPStrings(t *testing.T, certPEM []byte) []string {
	t.Helper()
	block, _ := pem.Decode(certPEM)
	require.NotNil(t, block, "expected PEM certificate block")
	cert, err := x509.ParseCertificate(block.Bytes)
	require.NoError(t, err)
	out := make([]string, 0, len(cert.IPAddresses))
	for _, ip := range cert.IPAddresses {
		out = append(out, ip.String())
	}
	return out
}

// VALIDATES: spec-vrf-management-listeners AC-21 -- a wildcard web certificate
// in a named network instance (mgmt) names the addresses of mgmt and none of
// the default instance's addresses or another named instance's addresses, while
// the default instance certificate names only the default instance's addresses.
// PREVENTS: a wildcard listener in mgmt presenting the main router's addresses,
// or the default listener leaking mgmt's addresses in its SANs.
//
// MUTATION: in interfaceHostsInInstance ignore scope and always return default
// hosts; mgmtCert will contain 192.0.2.10 and omit 198.51.100.10.
func TestWebCertificateNamesInstanceAddresses(t *testing.T) {
	saved := hostInterfacesReader
	t.Cleanup(func() { hostInterfacesReader = saved })
	hostInterfacesReader = func() ([]hostInterface, map[int]string, error) {
		ifaces := []hostInterface{
			{
				Index: 1, Up: true, Loopback: true,
				Addrs: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
			},
			{
				Index: 2, Up: true,
				Addrs: []net.IP{net.ParseIP("192.0.2.10"), net.ParseIP("2001:db8:1::10"), net.ParseIP("fe80::1")},
			},
			{
				Index: 3, Up: true,
				Addrs: []net.IP{net.ParseIP("198.51.100.10"), net.ParseIP("2001:db8:2::10")},
			},
			{
				Index: 4, Up: true,
				Addrs: []net.IP{net.ParseIP("203.0.113.10")},
			},
		}
		instances := map[int]string{
			3: "mgmt",
			4: "blue",
		}
		return ifaces, instances, nil
	}

	mgmtScope, err := networkinstance.NamedScope("mgmt")
	require.NoError(t, err)

	mgmtCertPEM, _, err := GenerateWebCertInInstance(mgmtScope, "0.0.0.0:3443", nil, 0)
	require.NoError(t, err)
	mgmtIPs := parseCertIPStrings(t, mgmtCertPEM)

	assert.True(t, slices.Contains(mgmtIPs, "198.51.100.10"), "mgmt cert should name mgmt IPv4: %v", mgmtIPs)
	assert.True(t, slices.Contains(mgmtIPs, "2001:db8:2::10"), "mgmt cert should name mgmt IPv6: %v", mgmtIPs)
	assert.False(t, slices.Contains(mgmtIPs, "192.0.2.10"), "mgmt cert must not name default IPv4: %v", mgmtIPs)
	assert.False(t, slices.Contains(mgmtIPs, "2001:db8:1::10"), "mgmt cert must not name default IPv6: %v", mgmtIPs)
	assert.False(t, slices.Contains(mgmtIPs, "203.0.113.10"), "mgmt cert must not name another instance IP: %v", mgmtIPs)
	assert.False(t, slices.Contains(mgmtIPs, "127.0.0.1"), "mgmt cert must not name loopback: %v", mgmtIPs)

	defaultCertPEM, _, err := GenerateWebCertInInstance(networkinstance.DefaultScope(), "0.0.0.0:3443", nil, 0)
	require.NoError(t, err)
	defaultIPs := parseCertIPStrings(t, defaultCertPEM)

	assert.True(t, slices.Contains(defaultIPs, "192.0.2.10"), "default cert should name default IPv4: %v", defaultIPs)
	assert.True(t, slices.Contains(defaultIPs, "2001:db8:1::10"), "default cert should name default IPv6: %v", defaultIPs)
	assert.True(t, slices.Contains(defaultIPs, "127.0.0.1"), "default cert should keep loopback IPv4: %v", defaultIPs)
	assert.False(t, slices.Contains(defaultIPs, "198.51.100.10"), "default cert must not name mgmt IP: %v", defaultIPs)
	assert.False(t, slices.Contains(defaultIPs, "203.0.113.10"), "default cert must not name blue IP: %v", defaultIPs)
}
