// Design: docs/architecture/dns/lan-resolver.md -- Request path
// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: config_tx.go -- parseResolverSections

package dnsresolver

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/miekg/dns"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// An enabled resolver must have at least one address in its allow list.
func TestResolverRequiresAnAllowedAddress(t *testing.T) {
	const group = `{"policy":{"address-group":{"quarantine":{"cidr":["none"]},"all":{"cidr":["0.0.0.0/0"],"invert":"yes"}}}}`
	const start = `{"service":{"dns-resolver":{"enabled":"true","listener":{"lan":{"ip":"127.0.0.1"}}`
	for _, lists := range []string{
		"",
		`,"allow-from":["none"]`,
		`,"allow-from":["@quarantine"]`,
		`,"allow-from":["@all"]`,
	} {
		sections := []sdk.ConfigSection{{Root: "service", Data: start + lists + "}}}"}, {Root: "policy", Data: group}}
		err := verifyResolverConfig(sections)
		require.ErrorContains(t, err, "would refuse every client", lists)
		require.ErrorContains(t, err, "allow-from <LAN or subscriber prefix>", lists)
	}
	// A tie still supplies a real allow address. Deny wins on the query.
	const tied = start + `,"allow-from":["10.0.0.0/8"],"deny-from":["10.0.0.0/8"]}}}`
	cfg, err := parseConfig(tied)
	require.NoError(t, err)
	r := newTestResolver(t, cfg, newTestClock())
	require.Equal(t, dns.RcodeRefused, ask(r, query("a.test", dns.TypeA), "10.1.1.1", false).Rcode)
}

// A bare host survives delivery as exactly one admitted address.
func TestResolverAllowsBareHost(t *testing.T) {
	cfg, err := parseConfig(`{"service":{"dns-resolver":{"enabled":"true","listener":{"lan":{"ip":"127.0.0.1","port":"53"}},"allow-from":["10.0.0.0"],"forward":{"server":[{"ip":"192.0.2.1"}]}}}}`)
	require.NoError(t, err)
	up := aUpstream(t, 0)
	cfg.Forward = []upstream{up.upstream()}
	r := newTestResolver(t, cfg, newTestClock())
	require.Equal(t, dns.RcodeSuccess, ask(r, query("a.test", dns.TypeA), "10.0.0.0", false).Rcode)
	require.Equal(t, dns.RcodeRefused, ask(r, query("a.test", dns.TypeA), "10.0.0.1", false).Rcode)
}

// The resolver's own no-client rule drops only its block at startup.
func TestResolverNeedsAnAddressIsScoped(t *testing.T) {
	const input = `policy { address-group quarantine { cidr [ none ]; } }
service { dns-resolver { enabled true; listener lan { ip 127.0.0.1; } allow-from [ @quarantine ]; } }`
	path := filepath.Join(t.TempDir(), "resolver.conf")
	_, err := config.ReadConfig(input, path, nil)
	require.ErrorContains(t, err, "would refuse every client")
	start, err := config.ReadConfigForStart(input, path, nil)
	require.NoError(t, err)
	require.Len(t, start.ExcludedBlocks, 1)
	require.Equal(t, "service/dns-resolver", start.ExcludedBlocks[0].Path)
	require.ErrorContains(t, start.ExcludedBlocks[0].Cause, "allow-from <LAN or subscriber prefix>")
	require.Nil(t, start.Tree.GetContainerPath("service/dns-resolver"))
	require.NotNil(t, start.Tree.GetContainerPath("policy"))
}

// Unresolvable members belong to the reference walk. Its exact cause must
// survive startup exclusion and strict validation alike.
func TestStartDropsBlockOfUnresolvableList(t *testing.T) {
	for member, fix := range map[string]string{
		"@missing":      "set policy address-group missing cidr <prefix>",
		"127.0.0.5/8":   "set service dns-resolver allow-from 127.0.0.0/8",
		"banana":        "delete service dns-resolver allow-from banana",
		`"bad address"`: `delete service dns-resolver allow-from "bad address"`,
	} {
		input := "service { dns-resolver { enabled true; listener lan { ip 127.0.0.1; } allow-from [ " + member + " ]; } }"
		path := filepath.Join(t.TempDir(), "resolver.conf")
		_, err := config.ReadConfig(input, path, nil)
		require.ErrorContains(t, err, fix)
		start, err := config.ReadConfigForStart(input, path, nil)
		require.NoError(t, err)
		require.Len(t, start.ExcludedBlocks, 1)
		require.Equal(t, "service/dns-resolver", start.ExcludedBlocks[0].Path)
		require.ErrorContains(t, start.ExcludedBlocks[0].Cause, fix)
		require.Nil(t, start.Tree.GetContainerPath("service/dns-resolver"))
	}
}

// The policy section may arrive after service. Each refusal counts once.
func TestResolverGroupRefusalReasons(t *testing.T) {
	service := `{"service":{"dns-resolver":{"enabled":"true","listener":{"lan":{"ip":"127.0.0.1"}},"allow-from":["@lan"],"deny-from":["127.0.0.2"]}}}`
	sections := []sdk.ConfigSection{
		{Root: "service", Data: service},
		{Root: "policy", Data: `{"policy":{"address-group":{"lan":{"cidr":["127.0.0.0/8"]}}}}`},
	}
	cfg, present, err := parseResolverSections(sections)
	require.NoError(t, err)
	require.True(t, present)
	r := newTestResolver(t, cfg, newTestClock())
	for _, client := range []string{"127.0.0.2", "192.0.2.1"} {
		require.Equal(t, dns.RcodeRefused, ask(r, query("a.test", dns.TypeA), client, false).Rcode)
	}
	status := r.show()
	require.Equal(t, 1, status["allow-from"])
	require.Equal(t, 1, status["deny-from"])
	require.Equal(t, uint64(2), status["refused-acl"])
	require.Equal(t, uint64(1), status["refused-denied"])
	require.Equal(t, uint64(1), status["refused-not-allowed"])
}

// A registry attached after the resolver starts must see source refusals.
func TestResolverSourceMetrics(t *testing.T) {
	r := newTestResolver(t, testConfig(), newTestClock())
	old := metricsPtr.Load()
	t.Cleanup(func() { metricsPtr.Store(old) })
	registry := metrics.NewPrometheusRegistry()
	setMetricsRegistry(registry)
	require.Equal(t, dns.RcodeRefused, ask(r, query("a.test", dns.TypeA), "192.0.2.1", false).Rcode)
	response := httptest.NewRecorder()
	registry.Handler().ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
	require.Contains(t, response.Body.String(), `ze_dns_resolver_source_refused_total{reason="not-allowed"} 1`)
	require.Contains(t, response.Body.String(), `ze_dns_resolver_refused_total{reason="acl"} 1`)
}
