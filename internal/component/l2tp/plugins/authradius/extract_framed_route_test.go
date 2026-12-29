// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- RFC 2865 Section 5.22 Framed-Route parsing.
// Related: extract.go -- parseFramedRoute, parseFramedRoutePrefix, extractFramedRoutes.
package l2tpauthradius

import (
	"bytes"
	"log/slog"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/report"
)

// VALIDATES: RFC 2865 Section 5.22: a Framed-Route without a slash length
// defaults to the class A (/8), B (/16), or C (/24) prefix length. The rest is
// Ze's choice, because neither RFC 2865 nor RFC 3162 settles it: an IPv6
// Framed-IPv6-Route without a slash length defaults to /128, a multi-metric
// list keeps its first metric, and a token in the metric position that does
// not fit an unsigned 32-bit decimal makes the parse fail rather than give
// Metric=0.
// PREVENTS: silently dropping valid subscriber routes lacking /len, or
// silently turning non-numeric metric words into Metric=0.
func TestParseFramedRouteRFC2865Formats(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		wantOK  bool
		prefix  string
		gateway string
		metric  uint32
	}{
		// Classful IPv4 defaults per RFC 2865 Section 5.22.
		{
			name:   "class_a_unmasked_no_len",
			text:   "10.1.2.3 0.0.0.0",
			wantOK: true, prefix: "10.0.0.0/8", gateway: "0.0.0.0", metric: 0,
		},
		{
			name:   "class_a_upper_bound_127",
			text:   "127.0.0.0 0.0.0.0 1",
			wantOK: true, prefix: "127.0.0.0/8", gateway: "0.0.0.0", metric: 1,
		},
		{
			name:   "class_b_lower_bound_128",
			text:   "128.0.5.1 0.0.0.0 2",
			wantOK: true, prefix: "128.0.0.0/16", gateway: "0.0.0.0", metric: 2,
		},
		{
			name:   "class_b_172_16",
			text:   "172.16.4.0 192.0.2.1 5",
			wantOK: true, prefix: "172.16.0.0/16", gateway: "192.0.2.1", metric: 5,
		},
		{
			name:   "class_b_upper_bound_191",
			text:   "191.255.1.9 0.0.0.0",
			wantOK: true, prefix: "191.255.0.0/16", gateway: "0.0.0.0", metric: 0,
		},
		{
			name:   "class_c_rfc2865_example",
			text:   "192.168.1.0 192.168.1.1 1",
			wantOK: true, prefix: "192.168.1.0/24", gateway: "192.168.1.1", metric: 1,
		},
		{
			name:   "class_c_upper_bound_223",
			text:   "223.255.255.5 0.0.0.0 3",
			wantOK: true, prefix: "223.255.255.0/24", gateway: "0.0.0.0", metric: 3,
		},
		{
			name:   "class_d_no_len_refused",
			text:   "224.0.0.1 0.0.0.0 1",
			wantOK: false,
		},
		{
			name:   "class_e_no_len_refused",
			text:   "240.0.0.1 0.0.0.0 1",
			wantOK: false,
		},
		{
			name:   "explicit_len_above_223_still_accepted",
			text:   "224.0.0.0/4 0.0.0.0 1",
			wantOK: true, prefix: "224.0.0.0/4", gateway: "0.0.0.0", metric: 1,
		},
		// IPv6 omitted prefix length per RFC 3162 Section 2.5 ("optionally followed by a slash").
		{
			name:   "ipv6_host_no_len",
			text:   "2001:db8::1 :: 1",
			wantOK: true, prefix: "2001:db8::1/128", gateway: "::", metric: 1,
		},
		{
			name:   "ipv6_zoned_no_len_refused",
			text:   "fe80::1%eth0 :: 1",
			wantOK: false,
		},
		// RFC 2865 Section 5.22 multi-metric list takes leading numeric metric.
		{
			name:   "rfc2865_multiple_metrics_example",
			text:   "192.168.1.0/24 192.168.1.1 1 2 -1 3 400",
			wantOK: true, prefix: "192.168.1.0/24", gateway: "192.168.1.1", metric: 1,
		},
		// Ze refuses a word or a negative value as the first metric. Neither RFC prescribes it.
		{
			name:   "non_numeric_word_tag_refused",
			text:   "192.168.1.0/24 0.0.0.0 tag 100",
			wantOK: false,
		},
		{
			name:   "non_numeric_word_permanent_refused",
			text:   "10.0.0.0/8 0.0.0.0 permanent",
			wantOK: false,
		},
		{
			name:   "negative_metric_refused",
			text:   "192.168.1.0/24 192.168.1.1 -1",
			wantOK: false,
		},
		{
			name:   "metric_uint32_overflow_refused",
			text:   "10.0.0.0/8 0.0.0.0 99999999999",
			wantOK: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseFramedRoute(tt.text)
			if (err == nil) != tt.wantOK {
				t.Fatalf("parseFramedRoute(%q) ok = %v (err=%v), want %v", tt.text, err == nil, err, tt.wantOK)
			}
			if !tt.wantOK {
				return
			}
			if want := netip.MustParsePrefix(tt.prefix); got.Prefix != want {
				t.Errorf("prefix = %v, want %v", got.Prefix, want)
			}
			if want := netip.MustParseAddr(tt.gateway); got.Gateway != want {
				t.Errorf("gateway = %v, want %v", got.Gateway, want)
			}
			if got.Metric != tt.metric {
				t.Errorf("metric = %d, want %d", got.Metric, tt.metric)
			}
		})
	}
}

func TestExtractAuthMetadataAcceptsRFC2865FramedRoutesWithoutSlash(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	var logs bytes.Buffer
	previous := logger()
	loggerPtr.Store(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { loggerPtr.Store(previous) })

	resp := &radius.Packet{
		Code: radius.CodeAccessAccept,
		Attrs: []radius.Attr{
			{Type: radius.AttrFramedRoute, Value: radius.AttrString("192.168.1.0 192.168.1.1 1")},
			{Type: radius.AttrFramedRoute, Value: radius.AttrString("10.0.0.0 0.0.0.0 permanent")},
			{Type: radius.AttrFramedIPv6Route, Value: radius.AttrString("2001:db8::1 :: 5")},
		},
	}

	meta := extractAuthMetadata(resp, "sub-rfc2865")
	if meta == nil {
		t.Fatal("extractAuthMetadata = nil, want 2 valid routes")
	}
	if len(meta.FramedRoutes) != 2 {
		t.Fatalf("FramedRoutes len = %d (%v), want 2", len(meta.FramedRoutes), meta.FramedRoutes)
	}
	if meta.FramedRoutes[0].Prefix != netip.MustParsePrefix("192.168.1.0/24") {
		t.Errorf("route[0].Prefix = %v, want 192.168.1.0/24", meta.FramedRoutes[0].Prefix)
	}
	if meta.FramedRoutes[1].Prefix != netip.MustParsePrefix("2001:db8::1/128") {
		t.Errorf("route[1].Prefix = %v, want 2001:db8::1/128", meta.FramedRoutes[1].Prefix)
	}
	if got := strings.Count(logs.String(), "level=WARN"); got != 1 {
		t.Fatalf("WARN count = %d, want 1 for the skipped non-numeric metric route:\n%s", got, logs.String())
	}
	if errs := report.Errors(0); len(errs) != 1 || errs[0].Code != codeDoctorRADIUSFramedRouteSkipped {
		t.Fatalf("report errors = %+v, want 1 %s", errs, codeDoctorRADIUSFramedRouteSkipped)
	}
}
