// Design: docs/architecture/diagnostics/production-diagnostics.md -- support archive DNS module
// Related: support.go -- collectDNS, collectDNSFromResolvers

package support

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/core/dnssource"
)

var testSupportDHCPOrigin = system.RegisterResolverOrigin("support-test-dhcp", 55100)

// VALIDATES: AC-19 -- the support archive dns module lists Ze's active DNS
// servers and their origins (matching show system dns) from system.Resolvers
// and holds zero bytes from /etc/resolv.conf.
// PREVENTS: leaking host /etc/resolv.conf contents into support archives.
func TestSupportArchiveListsZeServers(t *testing.T) {
	var reg system.Resolvers
	dhcpSrc := testSupportDHCPOrigin.Source("eth0", "0")
	require.NoError(t, reg.SetLease(dhcpSrc, []string{"198.51.100.53"}, system.ValidFor(time.Hour)))
	require.NoError(t, reg.Prepare([]system.NameServer{
		{Address: "192.0.2.53", SourceAddress: "auto"},
	}, system.DefaultRouterDNSSource()))
	require.NoError(t, reg.SetPublication(&dnssource.Publication{
		Consumer: "dhcpserver",
		Selections: []dnssource.ConsumerSelection{{
			Path:     "service dhcp-server",
			Instance: "10.0.0.0/24",
			Sources:  []dnssource.Class{dnssource.ClassReceived},
			Mode:     "first-usable",
			Used:     []dnssource.Class{dnssource.ClassReceived},
			Servers:  []netip.Addr{netip.MustParseAddr("198.51.100.53")},
		}},
	}))

	info := collectDNSFromResolvers(&reg, &collectOptions{})
	require.Len(t, info.Records, 1)
	assert.Equal(t, "support-test-dhcp", info.Records[0].Origin)
	assert.Equal(t, "eth0", info.Records[0].Interface)
	require.Equal(t, []netip.Addr{netip.MustParseAddr("198.51.100.53")}, info.Records[0].Addresses)

	require.Len(t, info.Consumers, 2)
	assert.Equal(t, "system", info.Consumers[0].Consumer)
	require.Len(t, info.Consumers[0].Selections, 1)
	assert.Equal(t, []dnssource.Class{dnssource.ClassConfigured}, info.Consumers[0].Selections[0].Used)
	assert.Equal(t, []netip.Addr{netip.MustParseAddr("192.0.2.53")}, info.Consumers[0].Selections[0].Servers)
	assert.Equal(t, "dhcpserver", info.Consumers[1].Consumer)

	// Render into an actual support archive tar.gz and verify dns.json carries
	// Ze's servers and origins and zero bytes from /etc/resolv.conf.
	dnsJSON, err := json.MarshalIndent(info, "", "  ")
	require.NoError(t, err)
	manifestJSON, err := json.MarshalIndent(&SupportManifest{
		SchemaVersion: 1,
		Hostname:      "router1",
		Modules: map[string]ModuleResult{
			"dns": {Collected: true},
		},
	}, "", "  ")
	require.NoError(t, err)

	var archiveBuf bytes.Buffer
	require.NoError(t, writeArchive(&archiveBuf, manifestJSON, []moduleData{
		{name: "dns", data: dnsJSON},
	}))

	gz, err := gzip.NewReader(&archiveBuf)
	require.NoError(t, err)
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)

	var gotDNS []byte
	for {
		hdr, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		require.NoError(t, nextErr)
		if hdr.Name == "dns.json" {
			gotDNS, err = io.ReadAll(tr)
			require.NoError(t, err)
		}
	}
	require.NotEmpty(t, gotDNS, "support archive must contain dns.json")
	assert.Contains(t, string(gotDNS), "192.0.2.53")
	assert.Contains(t, string(gotDNS), "198.51.100.53")
	assert.Contains(t, string(gotDNS), "support-test-dhcp")
	assert.NotContains(t, string(gotDNS), `"content":`, "dns.json must not embed raw /etc/resolv.conf content")

	// If /etc/resolv.conf exists on this host, verify none of its non-trivial
	// comment/search lines appear in dns.json.
	if hostResolv, readErr := os.ReadFile("/etc/resolv.conf"); readErr == nil {
		for line := range strings.SplitSeq(string(hostResolv), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "search ") || strings.HasPrefix(trimmed, "domain ") {
				assert.NotContains(t, string(gotDNS), trimmed, "dns.json must never contain host /etc/resolv.conf lines")
			}
		}
	}
}
