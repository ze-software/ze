// Design: docs/architecture/address-group-owner.md -- URL source-address start preservation and socket binding tests
// Related: register.go -- registers config.RegisterSourceAddress for policy/address-group[*]
// Related: config.go -- parseURLSourceAddress retains groups with unusable sources at start
// Related: fetch.go -- urlFetcher binds outbound sockets through network.RealDialer

package addressgroup

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestStartKeepsURLGroupWithoutSource proves AC-21 and AC-31: a URL address
// group lacking a usable source-address stays defined at start with no download
// scheduled or run, reports doctor-service-not-started with the exact fix, is
// refused by strict validation, and merges both reports when a second error
// removes the group whole.
//
// VALIDATES: spec-outbound-source-address-explicit AC-21, AC-31, A-5, A-9.
// PREVENTS: a missing/unspecified/mismatched source-address deleting a policy
// address-group at start, launching an HTTP fetch, or splitting reports when
// the same group carries a second fatal error.
func TestStartKeepsURLGroupWithoutSource(t *testing.T) {
	t.Run("missing-source-kept-and-never-fetched", func(t *testing.T) {
		input := `policy {
	address-group feed {
		url "http://127.0.0.1:1/list.txt";
	}
}`
		if _, err := config.ReadConfig(input, "", nil); err == nil {
			t.Fatal("strict ReadConfig accepted URL group without source-address")
		} else if !strings.Contains(err.Error(), "set policy address-group feed source-address auto") {
			t.Fatalf("strict ReadConfig error = %q, want fix line", err.Error())
		}

		res, err := config.LoadConfigForStart(input, "", nil)
		if err != nil {
			t.Fatalf("LoadConfigForStart failed: %v", err)
		}
		if policyTree := res.Tree.GetContainer("policy"); policyTree == nil || policyTree.GetList("address-group")["feed"] == nil {
			t.Fatal("LoadConfigForStart removed policy address-group feed")
		}
		if len(res.ExcludedBlocks) != 1 {
			t.Fatalf("len(ExcludedBlocks) = %d, want 1: %+v", len(res.ExcludedBlocks), res.ExcludedBlocks)
		}
		if res.ExcludedBlocks[0].KeptEffect == "" {
			t.Fatalf("ExcludedBlocks[0].KeptEffect = %q, want non-empty: %+v", res.ExcludedBlocks[0].KeptEffect, res.ExcludedBlocks[0])
		}
		if !strings.Contains(res.ExcludedBlocks[0].Cause.Error(), "set policy address-group feed source-address auto") {
			t.Fatalf("ExcludedBlocks[0].Cause = %q, want fix line", res.ExcludedBlocks[0].Cause.Error())
		}
	})

	t.Run("owner-skips-schedule-and-reports-doctor", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("192.0.2.1/32\n"))
		}))
		defer srv.Close()

		sections := []rpc.ConfigSection{
			{
				Root: "policy",
				Data: `{"policy":{"address-group":{"feed":{"url":"` + srv.URL + `"}}}}`,
			},
		}
		cfg, err := parseOwnerConfig(sections)
		if err != nil {
			t.Fatalf("parseOwnerConfig failed: %v", err)
		}
		g, ok := cfg.groupByName("feed")
		if !ok {
			t.Fatal("feed group dropped by parseOwnerConfig")
		}
		if g.SourceErr == nil {
			t.Fatal("expected SourceErr on feed without source-address")
		}
		if g.SourceAddress.IsStated() {
			t.Fatalf("SourceAddress = %v, want unstated", g.SourceAddress)
		}

		st := newMemStateStore()
		o := newOwner(st, nil, nil, nil, nil)
		now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
		o.clock = func() time.Time { return now }
		o.installConfig(context.Background(), cfg)
		o.publishView(context.Background())

		if _, _, found := o.sched.nextDue(); found {
			t.Fatal("schedule armed a refresh for URL group without source-address")
		}
		if _, err := o.refreshGroupNow(context.Background(), "feed"); err == nil {
			t.Fatal("refreshGroupNow succeeded without source-address")
		}
		if hits.Load() != 0 {
			t.Fatalf("HTTP server received %d requests, want 0", hits.Load())
		}

		diags := evaluateStoredGroupDiagnostics(context.Background(), cfg, st, now)
		if len(diags) != 1 {
			t.Fatalf("post-config diags = %+v, want 1", diags)
		}
		if diags[0].Code != codeDoctorServiceNotStarted {
			t.Errorf("diags[0].Code = %q, want %q", diags[0].Code, codeDoctorServiceNotStarted)
		}
		if diags[0].Fix != "set policy address-group feed source-address auto" {
			t.Errorf("diags[0].Fix = %q, want exact fix", diags[0].Fix)
		}

		runtimeDiags, err := o.answerDoctorCheck(runtimeCheckName)
		if err != nil {
			t.Fatalf("answerDoctorCheck failed: %v", err)
		}
		if len(runtimeDiags) != 1 {
			t.Fatalf("runtime diags = %+v, want 1", runtimeDiags)
		}
		if runtimeDiags[0].Code != codeDoctorServiceNotStarted {
			t.Errorf("runtimeDiags[0].Code = %q, want %q", runtimeDiags[0].Code, codeDoctorServiceNotStarted)
		}
		if runtimeDiags[0].Fix != "set policy address-group feed source-address auto" {
			t.Errorf("runtimeDiags[0].Fix = %q, want exact fix", runtimeDiags[0].Fix)
		}
		if runtimeDiags[0].Severity != string(diagnostic.SeverityWarning) {
			t.Errorf("runtimeDiags[0].Severity = %q, want warning", runtimeDiags[0].Severity)
		}

		// Verify stored list stays readable via SourceIdentity unchanged (AC-21).
		seedStoredGroup(t, st, g, []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}, now, now, time.Time{})
		stored, err := policygroup.ReadGroup(context.Background(), st, "feed", g.Source)
		if err != nil {
			t.Fatalf("stored dataset should remain readable without source-address: %v", err)
		}
		if len(stored.Dataset.IPv4()) != 1 {
			t.Fatalf("stored IPv4 count = %d, want 1", len(stored.Dataset.IPv4()))
		}
	})

	t.Run("second-error-removes-group-and-merges-both-reports", func(t *testing.T) {
		input := `policy {
	address-group bad {
		cidr [ 192.0.2.0/24 ];
		url "http://127.0.0.1:1/list.txt";
	}
}`
		res, err := config.LoadConfigForStart(input, "", nil)
		if err != nil {
			t.Fatalf("LoadConfigForStart failed: %v", err)
		}
		if policyTree := res.Tree.GetContainer("policy"); policyTree != nil && policyTree.GetList("address-group")["bad"] != nil {
			t.Fatal("LoadConfigForStart kept group bad despite two-source error")
		}
		if len(res.ExcludedBlocks) != 1 {
			t.Fatalf("len(ExcludedBlocks) = %d, want 1 merged report: %+v", len(res.ExcludedBlocks), res.ExcludedBlocks)
		}
		ex := res.ExcludedBlocks[0]
		if ex.KeptEffect != "" {
			t.Fatalf("ExcludedBlocks[0].KeptEffect = %q, want empty: %+v", ex.KeptEffect, ex)
		}
		cause := ex.Cause.Error()
		if !strings.Contains(cause, "source-address is not set") {
			t.Errorf("merged report missing source-address error: %q", cause)
		}
		if !strings.Contains(cause, "set policy address-group bad source-address auto") {
			t.Errorf("merged report missing source-address fix: %q", cause)
		}
		if !strings.Contains(cause, "has both cidr and url") {
			t.Errorf("merged report missing two-source error: %q", cause)
		}
	})

	t.Run("unspecified-and-family-mismatch-refused-strictly", func(t *testing.T) {
		cases := []struct {
			name  string
			input string
			want  string
		}{
			{
				name:  "zero-v4",
				input: `policy { address-group g { url "http://127.0.0.1:1/list.txt"; source-address 0.0.0.0; } }`,
				want:  "0.0.0.0",
			},
			{
				name:  "zero-v6",
				input: `policy { address-group g { url "http://[::1]:1/list.txt"; source-address ::; } }`,
				want:  "::",
			},
			{
				name:  "zero-v6-alt",
				input: `policy { address-group g { url "http://[::1]:1/list.txt"; source-address ::0; } }`,
				want:  "::0",
			},
			{
				name:  "zero-v4-mapped",
				input: `policy { address-group g { url "http://127.0.0.1:1/list.txt"; source-address ::ffff:0:0; } }`,
				want:  "::ffff:0:0",
			},
			{
				name:  "family-mismatch",
				input: `policy { address-group g { url "http://127.0.0.1:1/list.txt"; source-address 2001:db8::1; } }`,
				want:  "different address families",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := config.ReadConfig(tc.input, "", nil)
				if err == nil {
					t.Fatalf("ReadConfig(%s) succeeded, want refusal", tc.name)
				}
				if !strings.Contains(err.Error(), tc.want) {
					t.Errorf("ReadConfig(%s) error = %q, want %q", tc.name, err.Error(), tc.want)
				}
				res, startErr := config.LoadConfigForStart(tc.input, "", nil)
				if startErr != nil {
					t.Fatalf("LoadConfigForStart(%s) failed: %v", tc.name, startErr)
				}
				if policyTree := res.Tree.GetContainer("policy"); policyTree == nil || policyTree.GetList("address-group")["g"] == nil {
					t.Fatalf("LoadConfigForStart(%s) removed group g", tc.name)
				}
			})
		}
	})

	t.Run("non-url-groups-need-no-source", func(t *testing.T) {
		input := `policy {
	address-group static-g { cidr [ 192.0.2.0/24 ]; }
	address-group dns-g { dns [ example.test ]; }
	address-group empty-g { }
}`
		if _, err := config.ReadConfig(input, "", nil); err != nil {
			t.Fatalf("ReadConfig rejected non-URL groups without source-address: %v", err)
		}
	})
}

// TestURLFetchBindsSource proves AC-3, AC-4, and AC-28 on fetchURL: concrete
// loopback sources bind the outbound socket, auto succeeds, unstated and
// unresolved/unspecified sources open no socket, and concrete sources query
// and dial only addresses matching their own IP family.
//
// VALIDATES: spec-outbound-source-address-explicit AC-3, AC-4, AC-28.
// PREVENTS: fetchURL dialing from an OS-chosen address when a source IP is
// configured, opening a socket without a stated source, or dialing a wrong-family
// address returned by resolve:dns.
func TestURLFetchBindsSource(t *testing.T) {
	var gotRemoteIP string
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err == nil {
			gotRemoteIP = host
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("192.0.2.42/32\n"))
	}))
	defer srv.Close()

	fetcher := newURLFetcher(nil)
	defer fetcher.closeIdleConnections()

	t.Run("concrete-loopback-source", func(t *testing.T) {
		src, err := network.ParseSourceAddress("127.0.0.1")
		if err != nil {
			t.Fatalf("ParseSourceAddress: %v", err)
		}
		res := fetchURL(context.Background(), fetcher, srv.URL, src)
		if res.err != nil {
			t.Fatalf("fetchURL(127.0.0.1) failed: %v", res.err)
		}
		if gotRemoteIP != "127.0.0.1" {
			t.Fatalf("server observed source IP %q, want 127.0.0.1", gotRemoteIP)
		}
	})

	t.Run("second-loopback-source", func(t *testing.T) {
		var lc net.ListenConfig
		probe, err := lc.Listen(t.Context(), "tcp4", "127.0.0.2:0")
		if err != nil {
			t.Skipf("127.0.0.2 is not bindable on this host: %v", err)
		}
		_ = probe.Close()

		src, err := network.ParseSourceAddress("127.0.0.2")
		if err != nil {
			t.Fatalf("ParseSourceAddress: %v", err)
		}
		res := fetchURL(context.Background(), fetcher, srv.URL, src)
		if res.err != nil {
			t.Fatalf("fetchURL(127.0.0.2) failed: %v", res.err)
		}
		if gotRemoteIP != "127.0.0.2" {
			t.Fatalf("server observed source IP %q, want 127.0.0.2", gotRemoteIP)
		}
	})

	t.Run("auto-source", func(t *testing.T) {
		res := fetchURL(context.Background(), fetcher, srv.URL, network.SourceAddressAuto())
		if res.err != nil {
			t.Fatalf("fetchURL(auto) failed: %v", res.err)
		}
	})

	t.Run("refused-sources-open-no-socket", func(t *testing.T) {
		before := hits.Load()
		if res := fetchURL(context.Background(), fetcher, srv.URL, network.SourceAddress{}); res.err == nil {
			t.Fatal("fetchURL accepted unstated zero SourceAddress")
		}
		if res := fetchURL(context.Background(), fetcher, srv.URL, network.SourceAddressListener()); res.err == nil {
			t.Fatal("fetchURL accepted unresolved SourceListener")
		}
		v6Src, err := network.ParseSourceAddress("::1")
		if err != nil {
			t.Fatalf("ParseSourceAddress(::1): %v", err)
		}
		if res := fetchURL(context.Background(), fetcher, srv.URL, v6Src); res.err == nil {
			t.Fatal("fetchURL accepted IPv6 source for IPv4 literal URL")
		}
		if hits.Load() != before {
			t.Fatalf("server received %d unexpected requests", hits.Load()-before)
		}
	})

	t.Run("hostname-dials-only-source-family", func(t *testing.T) {
		t.Cleanup(network.SetHostsFilePath(""))
		_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
		if err != nil {
			t.Fatalf("split listener addr: %v", err)
		}
		var sawA atomic.Bool
		restoreDNS := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, _ string, qtype uint16) ([]string, uint32, string, error) {
			if qtype == mdns.TypeAAAA {
				return []string{"::1"}, 60, dns.StatusSuccess.String(), nil
			}
			sawA.Store(true)
			return []string{"::1", "127.0.0.1"}, 60, dns.StatusSuccess.String(), nil
		}))
		t.Cleanup(restoreDNS)

		famFetcher := newURLFetcher(nil)
		defer famFetcher.closeIdleConnections()

		v4Src, err := network.ParseSourceAddress("127.0.0.1")
		if err != nil {
			t.Fatalf("ParseSourceAddress: %v", err)
		}
		target := "http://" + net.JoinHostPort("lists.example.invalid", port) + "/drop.txt"
		res := fetchURL(context.Background(), famFetcher, target, v4Src)
		if res.err != nil {
			t.Fatalf("fetchURL(hostname, 127.0.0.1) failed: %v", res.err)
		}
		if !sawA.Load() {
			t.Fatal("expected TypeA query for IPv4 source")
		}
		if gotRemoteIP != "127.0.0.1" {
			t.Fatalf("server observed source IP %q, want 127.0.0.1", gotRemoteIP)
		}

		// When DNS answers only IPv6 for an IPv4 source, RealDialer refuses
		// without opening any socket. Close idle keep-alive connections from
		// the preceding request so the transport dials fresh.
		famFetcher.closeIdleConnections()
		restoreV6Only := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, _ string, qtype uint16) ([]string, uint32, string, error) {
			if qtype == mdns.TypeAAAA {
				return []string{"::1"}, 60, dns.StatusSuccess.String(), nil
			}
			return nil, 60, dns.StatusSuccess.String(), nil
		}))
		t.Cleanup(restoreV6Only)

		before := hits.Load()
		v6OnlyRes := fetchURL(context.Background(), famFetcher, target, v4Src)
		if !errors.Is(v6OnlyRes.err, network.ErrSourceFamilyMismatch) {
			t.Fatalf("fetchURL(v6-only hostname, 127.0.0.1) err = %v, want ErrSourceFamilyMismatch", v6OnlyRes.err)
		}
		if hits.Load() != before {
			t.Fatalf("server received %d unexpected requests", hits.Load()-before)
		}
	})
}
