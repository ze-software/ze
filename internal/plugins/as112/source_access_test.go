// Design: docs/architecture/dns/as112.md -- The on-box carve-out covers the anycast address
// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: source_access.go -- buildAS112Access and as112AlwaysAdmitted

package as112

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/miekg/dns"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func mustAccess(t *testing.T, allow, deny []string) as112Access {
	t.Helper()
	p, err := sourceaccess.Build("service as112", allow, deny, policygroup.Lookup{}, as112AlwaysAdmitted...)
	if err != nil {
		t.Fatalf("sourceaccess.Build(%v, %v): %v", allow, deny, err)
	}
	return as112Access{policy: p, allowCount: len(allow), denyCount: len(deny)}
}

// VALIDATES: spec-service-source-access-lists AC-14, AC-23, AC-24 -- an absent
// list admits every source, deny-from [ 0.0.0.0/0 ::/0 ] silently drops remote
// IPv4 and IPv6 clients while still admitting loopback (127.0.0.1, ::1) and all
// four fixed anycast addresses, allow-from [ none ] still admits on-box
// sources, host bits are refused with the canonical fix, and @group references
// resolve across delivered config sections with refusal counters by reason.
// PREVENTS: a deny-all list or group blocking request as112 healthcheck, or
// AS112 keeping a private parser that silently masks host bits.
func TestAS112OnBoxAlwaysAdmitted(t *testing.T) {
	ask := func(src string) bool {
		r := new(dns.Msg)
		r.SetQuestion("1.0.10.in-addr.arpa.", dns.TypePTR)
		msg := new(dns.Msg)
		msg.SetReply(r)
		return answerQuery(msg, r, udpPeer(src))
	}

	t.Run("absent list admits all", func(t *testing.T) {
		resetAS112State(t)
		cfg, err := parseConfig(`{"service":{"as112":{"enabled":"true"}}}`)
		require.NoError(t, err)
		storeState(buildState(cfg, 1))
		for _, src := range []string{
			"203.0.113.1",
			"2001:db8::1",
			"127.0.0.1",
			"::1",
			anycastV4DirectDelegationAddr,
			anycastV6DirectDelegationAddr,
		} {
			require.True(t, ask(src), "absent list must admit %s", src)
		}
	})

	t.Run("deny-all drops remote but admits loopback and all four anycast addresses", func(t *testing.T) {
		resetAS112State(t)
		reg := metrics.NewPrometheusRegistry()
		setMetricsRegistry(reg)
		t.Cleanup(func() { setMetricsRegistry(metrics.NopRegistry{}) })

		cfg, err := parseConfig(`{"service":{"as112":{"enabled":"true","deny-from":["0.0.0.0/0","::/0"]}}}`)
		require.NoError(t, err)
		storeState(buildState(cfg, 1))

		beforeDenied := as112AccessCounters.Denied()
		require.False(t, ask("203.0.113.5"), "remote IPv4 must be silently dropped")
		require.False(t, ask("2001:db8::5"), "remote IPv6 must be silently dropped")
		require.Equal(t, beforeDenied+2, as112AccessCounters.Denied())

		for _, src := range []string{
			"127.0.0.1",
			"127.0.0.2",
			"::1",
			anycastV4DirectDelegationAddr,
			anycastV4DNAMERedirectionAddr,
			anycastV6DirectDelegationAddr,
			anycastV6DNAMERedirectionAddr,
		} {
			require.True(t, ask(src), "on-box source %s must stay admitted under deny-from [ 0.0.0.0/0 ::/0 ]", src)
		}

		rec := httptest.NewRecorder()
		reg.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
		require.Contains(t, rec.Body.String(), `ze_as112_source_refused_total{reason="denied"} 2`)
		require.Contains(t, rec.Body.String(), `ze_as112_dns_denied_total{reason="source-not-allowed"} 2`)
	})

	t.Run("allow-from none drops remote with not-allowed reason and still admits on-box", func(t *testing.T) {
		resetAS112State(t)
		reg := metrics.NewPrometheusRegistry()
		setMetricsRegistry(reg)
		t.Cleanup(func() { setMetricsRegistry(metrics.NopRegistry{}) })

		cfg, err := parseConfig(`{"service":{"as112":{"enabled":"true","allow-from":["none"]}}}`)
		require.NoError(t, err)
		storeState(buildState(cfg, 1))

		beforeNotAllowed := as112AccessCounters.NotAllowed()
		require.False(t, ask("198.51.100.9"))
		require.Equal(t, beforeNotAllowed+1, as112AccessCounters.NotAllowed())
		require.True(t, ask("127.0.0.1"))
		require.True(t, ask(anycastV4DirectDelegationAddr))

		rec := httptest.NewRecorder()
		reg.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
		require.Contains(t, rec.Body.String(), `ze_as112_source_refused_total{reason="not-allowed"} 1`)
	})

	t.Run("longest prefix and deny tie via helper", func(t *testing.T) {
		resetAS112State(t)
		storeState(buildState(as112Config{
			Enabled: true,
			Access:  mustAccess(t, []string{"10.0.0.0/8"}, []string{"10.0.0.2"}),
		}, 1))
		require.True(t, ask("10.0.0.1"))
		require.False(t, ask("10.0.0.2"))
		require.True(t, ask("127.0.0.1"))
	})

	t.Run("host bits refused with canonical fix", func(t *testing.T) {
		_, err := parseConfig(`{"service":{"as112":{"enabled":"true","allow-from":["10.0.0.1/24"]}}}`)
		require.Error(t, err)
		require.ErrorContains(t, err, "10.0.0.0/24")
	})

	t.Run("policy address-group resolves across config sections and surfaces in show", func(t *testing.T) {
		resetAS112State(t)
		sections := []sdk.ConfigSection{
			{Root: configRootService, Data: `{"service":{"as112":{"enabled":"true","allow-from":["@lan"],"deny-from":["10.0.0.2"]}}}`},
			{Root: policy.RootName, Data: `{"policy":{"address-group":{"lan":{"cidr":["10.0.0.0/24"]}}}}`},
		}
		cfg, present, err := parseAS112Sections(sections)
		require.NoError(t, err)
		require.True(t, present)
		storeState(buildState(cfg, 1))

		require.True(t, ask("10.0.0.1"))
		require.False(t, ask("10.0.0.2"))
		require.False(t, ask("192.0.2.1"))

		resp, err := handleShowAS112(nil, commandtest.Args())
		require.NoError(t, err)
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok)
		require.Equal(t, 1, data["allow-from"])
		require.Equal(t, 1, data["deny-from"])
	})
}

// VALIDATES: as112 registers policy as a ConfigReads root so policy address
// groups are delivered alongside service.
// PREVENTS: a missing ConfigReads declaration leaving @group references
// unresolved on start or reload.
func TestAS112ConfigReadsPolicy(t *testing.T) {
	reg := registry.Lookup(pluginName)
	require.NotNil(t, reg)
	require.True(t, slices.Contains(reg.ConfigReads, policy.RootName), "ConfigReads = %v, want %q", reg.ConfigReads, policy.RootName)
}
