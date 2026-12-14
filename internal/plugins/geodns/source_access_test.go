// Design: docs/architecture/dns/geodns.md -- Server
// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: source_access.go -- buildGeoDNSAccess

package geodns

import (
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/miekg/dns"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/dnsserver"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

type accessCaptureWriter struct {
	dns.ResponseWriter
	remote  net.Addr
	written *dns.Msg
}

func (w *accessCaptureWriter) RemoteAddr() net.Addr      { return w.remote }
func (w *accessCaptureWriter) WriteMsg(m *dns.Msg) error { w.written = m; return nil }

func askGeoDNS(t *testing.T, src string) *dns.Msg {
	t.Helper()
	h := dnsserver.Authoritative(nil, answerQuery)
	r := new(dns.Msg)
	r.SetQuestion("app.geo.test.", dns.TypeA)
	w := &accessCaptureWriter{remote: &net.UDPAddr{IP: net.ParseIP(src), Port: 53000}}
	h(w, r)
	require.NotNil(t, w.written, "GeoDNS must send a DNS reply (REFUSED or answer)")
	return w.written
}

func geodnsServiceJSON(extra string) string {
	return `{"service":{"geodns":{"enabled":"true","zone":["geo.test."],"nameserver":["127.0.0.1"],` +
		`"host-set":{"local":{"host":{"app.geo.test.":{"address":["198.51.100.42"]}}}},` +
		`"source":{"0.0.0.0/0":{"host-set":"local"},"::/0":{"host-set":"local"}}` + extra + `}}}`
}

// VALIDATES: spec-service-source-access-lists AC-15 and AC-24 for GeoDNS --
// absent lists admit every client, allow-from and deny-from refuse disallowed
// sources with RCODE REFUSED (AA clear) before zone/ECS lookup and count
// refusals by reason, and @group references resolve across config sections.
// PREVENTS: GeoDNS answering refused clients, setting AA on REFUSED, or using
// an untrusted EDNS0 client-subnet option to bypass source access lists.
func TestGeoDNSSourceAccess(t *testing.T) {
	t.Run("absent lists admit all", func(t *testing.T) {
		t.Cleanup(func() { storeState(nil) })
		cfg, err := parseConfig(geodnsServiceJSON(""))
		require.NoError(t, err)
		storeApplied(cfg, 1)

		reply := askGeoDNS(t, "127.0.0.2")
		require.Equal(t, dns.RcodeSuccess, reply.Rcode)
		require.True(t, reply.Authoritative)
		require.Equal(t, "198.51.100.42", firstA(reply))
	})

	t.Run("allow-from admits listed source and refuses others with not-allowed", func(t *testing.T) {
		t.Cleanup(func() { storeState(nil) })
		reg := metrics.NewPrometheusRegistry()
		setMetricsRegistry(reg)
		t.Cleanup(func() { setMetricsRegistry(metrics.NopRegistry{}) })

		cfg, err := parseConfig(geodnsServiceJSON(`,"allow-from":["127.0.0.1"]`))
		require.NoError(t, err)
		storeApplied(cfg, 1)

		allowed := askGeoDNS(t, "127.0.0.1")
		require.Equal(t, dns.RcodeSuccess, allowed.Rcode)
		require.Equal(t, "198.51.100.42", firstA(allowed))

		before := geodnsAccessCounters.NotAllowed()
		refused := askGeoDNS(t, "127.0.0.2")
		require.Equal(t, dns.RcodeRefused, refused.Rcode)
		require.False(t, refused.Authoritative, "REFUSED reply must have AA clear")
		require.Empty(t, refused.Answer)
		require.Equal(t, before+1, geodnsAccessCounters.NotAllowed())

		rec := httptest.NewRecorder()
		reg.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
		require.Contains(t, rec.Body.String(), `ze_geodns_source_refused_total{reason="not-allowed"} 1`)
	})

	t.Run("deny-from refuses denied source with denied reason and admits others", func(t *testing.T) {
		t.Cleanup(func() { storeState(nil) })
		reg := metrics.NewPrometheusRegistry()
		setMetricsRegistry(reg)
		t.Cleanup(func() { setMetricsRegistry(metrics.NopRegistry{}) })

		cfg, err := parseConfig(geodnsServiceJSON(`,"deny-from":["127.0.0.2"]`))
		require.NoError(t, err)
		storeApplied(cfg, 1)

		before := geodnsAccessCounters.Denied()
		refused := askGeoDNS(t, "127.0.0.2")
		require.Equal(t, dns.RcodeRefused, refused.Rcode)
		require.False(t, refused.Authoritative)
		require.Empty(t, refused.Answer)
		require.Equal(t, before+1, geodnsAccessCounters.Denied())

		// A denied transport source carrying an admitted ECS subnet is still
		// refused before EDNS0 processing and gets no ECS option echoed.
		h := dnsserver.Authoritative(nil, answerQuery)
		ecsQuery := new(dns.Msg)
		ecsQuery.SetQuestion("app.geo.test.", dns.TypeA)
		opt := &dns.OPT{Hdr: dns.RR_Header{Name: ".", Rrtype: dns.TypeOPT}}
		opt.SetUDPSize(512)
		opt.Option = []dns.EDNS0{&dns.EDNS0_SUBNET{
			Code:          dns.EDNS0SUBNET,
			Family:        1,
			SourceNetmask: 32,
			Address:       net.ParseIP("127.0.0.1"),
		}}
		ecsQuery.Extra = append(ecsQuery.Extra, opt)
		w := &accessCaptureWriter{remote: &net.UDPAddr{IP: net.ParseIP("127.0.0.2"), Port: 53000}}
		h(w, ecsQuery)
		require.NotNil(t, w.written)
		require.Equal(t, dns.RcodeRefused, w.written.Rcode)
		require.Nil(t, w.written.IsEdns0(), "refused source must not receive an ECS echo")

		allowed := askGeoDNS(t, "127.0.0.1")
		require.Equal(t, dns.RcodeSuccess, allowed.Rcode)
		require.Equal(t, "198.51.100.42", firstA(allowed))

		rec := httptest.NewRecorder()
		reg.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
		require.Contains(t, rec.Body.String(), `ze_geodns_source_refused_total{reason="denied"} 2`)
	})

	t.Run("policy address-group resolves across sections in either order", func(t *testing.T) {
		t.Cleanup(func() { storeState(nil) })
		sections := []sdk.ConfigSection{
			{Root: configRootService, Data: geodnsServiceJSON(`,"allow-from":["@lan"],"deny-from":["127.0.0.2"]`)},
			{Root: policy.RootName, Data: `{"policy":{"address-group":{"lan":{"cidr":["127.0.0.0/8"]}}}}`},
		}
		cfg, present, err := parseGeoDNSSections(sections)
		require.NoError(t, err)
		require.True(t, present)
		storeApplied(cfg, 1)

		require.Equal(t, dns.RcodeSuccess, askGeoDNS(t, "127.0.0.1").Rcode)
		require.Equal(t, dns.RcodeRefused, askGeoDNS(t, "127.0.0.2").Rcode)
		require.Equal(t, dns.RcodeRefused, askGeoDNS(t, "192.0.2.1").Rcode)
	})

	t.Run("host bits refused with canonical fix", func(t *testing.T) {
		_, err := parseConfig(geodnsServiceJSON(`,"deny-from":["10.0.0.1/24"]`))
		require.Error(t, err)
		require.ErrorContains(t, err, "10.0.0.0/24")
	})
}

// VALIDATES: geodns registers policy as a ConfigReads root so policy address
// groups are delivered alongside service in both in-process and forked modes.
// PREVENTS: a missing ConfigReads declaration leaving @group references
// unresolved on start or reload.
func TestGeoDNSConfigReadsPolicy(t *testing.T) {
	reg := registry.Lookup(pluginName)
	require.NotNil(t, reg)
	require.True(t, slices.Contains(reg.ConfigReads, policy.RootName), "ConfigReads = %v, want %q", reg.ConfigReads, policy.RootName)
}
