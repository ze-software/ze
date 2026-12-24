// Design: docs/architecture/address-group-owner.md -- unit tests for config section parsing, integer shapes, and boundaries
// Related: config.go -- parseOwnerConfig, parseDNSGroup, parseURLGroup, parseUint32Range

package addressgroup

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestParseDomainConfigReadsGroupsAndNames verifies parseOwnerConfig decodes
// delivered system and policy JSON config sections, normalizes and sorts DNS
// names, reads URL and timer leaves, and skips static cidr-only groups.
//
// VALIDATES: parseOwnerConfig over []rpc.ConfigSection JSON delivery.
// PREVENTS: silent loss of sourced groups, unsorted DNS names, or misparsed
// system and group interval settings.
func TestParseDomainConfigReadsGroupsAndNames(t *testing.T) {
	sections := []rpc.ConfigSection{
		{
			Root: configPathSystem,
			Data: `{"refresh-interval":"1800","retry-interval":"30"}`,
		},
		{
			Root: policy.RootName,
			Data: `{
				"address-group": {
					"static-net": {"cidr": ["10.0.0.0/8"]},
					"cdn": {
						"dns": ["B.Example.Net.", "a.example.net", "a.example.net."],
						"ttl-floor": "120"
					},
					"drop": {
						"url": "https://lists.example.net/drop.txt",
						"source-address": "auto",
						"refresh-interval": "7200",
						"retry-interval": "45"
					}
				}
			}`,
		},
	}

	cfg, err := parseOwnerConfig(sections)
	if err != nil {
		t.Fatalf("parseOwnerConfig failed: %v", err)
	}
	if cfg.systemRefresh != 1800 {
		t.Errorf("systemRefresh = %d, want 1800", cfg.systemRefresh)
	}
	if cfg.systemRetry != 30 {
		t.Errorf("systemRetry = %d, want 30", cfg.systemRetry)
	}
	if len(cfg.groups) != 2 {
		t.Fatalf("len(groups) = %d, want 2 (%+v)", len(cfg.groups), cfg.groups)
	}

	cdn, ok := cfg.groupByName("cdn")
	if !ok {
		t.Fatal("missing cdn group")
	}
	wantNames := []string{"a.example.net", "b.example.net"}
	if !slices.Equal(cdn.DNSNames, wantNames) {
		t.Errorf("cdn.DNSNames = %v, want %v", cdn.DNSNames, wantNames)
	}
	if cdn.TTLFloor != 120 {
		t.Errorf("cdn.TTLFloor = %d, want 120", cdn.TTLFloor)
	}

	drop, ok := cfg.groupByName("drop")
	if !ok {
		t.Fatal("missing drop group")
	}
	if drop.URL != "https://lists.example.net/drop.txt" {
		t.Errorf("drop.URL = %q, want https://lists.example.net/drop.txt", drop.URL)
	}
	if !drop.SourceAddress.IsAuto() || drop.SourceErr != nil {
		t.Errorf("drop source = (%v, %v), want (auto, nil)", drop.SourceAddress, drop.SourceErr)
	}
	if drop.RefreshInterval != 7200 {
		t.Errorf("drop.RefreshInterval = %d, want 7200", drop.RefreshInterval)
	}
	if drop.RetryInterval != 45 {
		t.Errorf("drop.RetryInterval = %d, want 45", drop.RetryInterval)
	}
}

// TestParseTTLFloorReadsEveryDeliveredShape proves parseDNSGroup and
// parseUint32Range accept string, float64, int, int64, uint32, uint64,
// json.Number, and absent ttl-floor (defaulting to 60), while refusing
// malformed or non-numeric values.
//
// VALIDATES: config coercion across JSON-string and typed Go integer shapes.
// PREVENTS: rejecting YANG string-encoded integers or silently accepting invalid shapes.
func TestParseTTLFloorReadsEveryDeliveredShape(t *testing.T) {
	validCases := []struct {
		name  string
		value any
		want  uint32
	}{
		{name: "string", value: "300", want: 300},
		{name: "string-trimmed", value: " 300 ", want: 300},
		{name: "float64", value: float64(300), want: 300},
		{name: "int", value: int(300), want: 300},
		{name: "int64", value: int64(300), want: 300},
		{name: "uint32", value: uint32(300), want: 300},
		{name: "uint64", value: uint64(300), want: 300},
		{name: "json-number", value: json.Number("300"), want: 300},
	}
	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			g, err := parseDNSGroup("cdn", map[string]any{
				sourceKindDNS: []any{"a.example.net"},
				leafTTLFloor:  tc.value,
			})
			if err != nil {
				t.Fatalf("parseDNSGroup(%s) failed: %v", tc.name, err)
			}
			if g.TTLFloor != tc.want {
				t.Errorf("TTLFloor = %d, want %d", g.TTLFloor, tc.want)
			}
		})
	}

	// Absent ttl-floor uses the 60s schema default.
	gDefault, err := parseDNSGroup("cdn", map[string]any{
		sourceKindDNS: []any{"a.example.net"},
	})
	if err != nil {
		t.Fatalf("parseDNSGroup(absent ttl-floor) failed: %v", err)
	}
	if gDefault.TTLFloor != defaultTTLFloor {
		t.Errorf("default TTLFloor = %d, want %d", gDefault.TTLFloor, defaultTTLFloor)
	}

	invalidCases := []struct {
		name  string
		value any
	}{
		{name: "empty-string", value: ""},
		{name: "non-numeric-string", value: "abc"},
		{name: "negative-string", value: "-300"},
		{name: "overflow-string", value: "9999999999999"},
		{name: "fractional-float", value: 300.5},
		{name: "bool", value: true},
		{name: "slice", value: []any{"300"}},
	}
	for _, tc := range invalidCases {
		t.Run("invalid-"+tc.name, func(t *testing.T) {
			if _, err := parseDNSGroup("cdn", map[string]any{
				sourceKindDNS: []any{"a.example.net"},
				leafTTLFloor:  tc.value,
			}); err == nil {
				t.Errorf("parseDNSGroup(%s) succeeded, want error", tc.name)
			}
		})
	}
}

// TestParseTTLFloorBoundaries verifies exact lower and upper numeric bounds for
// ttl-floor (1..86400), refresh-interval (60..604800), and retry-interval
// (10..86400) across both numeric and JSON-string representations.
//
// VALIDATES: schema range boundaries on ttl-floor, refresh-interval, and retry-interval.
// PREVENTS: off-by-one boundary acceptance or rejection on interval settings.
func TestParseTTLFloorBoundaries(t *testing.T) {
	ttlCases := []struct {
		name   string
		val    any
		wantOK bool
		want   uint32
	}{
		{name: "zero-int", val: 0, wantOK: false},
		{name: "neg-int", val: -1, wantOK: false},
		{name: "zero-str", val: "0", wantOK: false},
		{name: "neg-str", val: "-1", wantOK: false},
		{name: "min-int", val: 1, wantOK: true, want: 1},
		{name: "min-str", val: "1", wantOK: true, want: 1},
		{name: "max-int", val: 86400, wantOK: true, want: 86400},
		{name: "max-str", val: "86400", wantOK: true, want: 86400},
		{name: "over-int", val: 86401, wantOK: false},
		{name: "over-str", val: "86401", wantOK: false},
	}
	for _, tc := range ttlCases {
		t.Run("ttl-floor-"+tc.name, func(t *testing.T) {
			g, err := parseDNSGroup("cdn", map[string]any{
				sourceKindDNS: []any{"a.example.net"},
				leafTTLFloor:  tc.val,
			})
			if tc.wantOK {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if g.TTLFloor != tc.want {
					t.Errorf("TTLFloor = %d, want %d", g.TTLFloor, tc.want)
				}
				return
			}
			if err == nil {
				t.Errorf("expected error for ttl-floor=%v, got %d", tc.val, g.TTLFloor)
			}
		})
	}

	refreshCases := []struct {
		name   string
		val    any
		wantOK bool
		want   uint32
	}{
		{name: "below-int", val: 59, wantOK: false},
		{name: "below-str", val: "59", wantOK: false},
		{name: "min-int", val: 60, wantOK: true, want: 60},
		{name: "min-str", val: "60", wantOK: true, want: 60},
		{name: "max-int", val: 604800, wantOK: true, want: 604800},
		{name: "max-str", val: "604800", wantOK: true, want: 604800},
		{name: "above-int", val: 604801, wantOK: false},
		{name: "above-str", val: "604801", wantOK: false},
	}
	for _, tc := range refreshCases {
		t.Run("refresh-interval-"+tc.name, func(t *testing.T) {
			g, err := parseURLGroup("drop", map[string]any{
				sourceKindURL:       "https://lists.example.net/drop.txt",
				leafSourceAddress:   "auto",
				leafRefreshInterval: tc.val,
			})
			if tc.wantOK {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if g.RefreshInterval != tc.want {
					t.Errorf("RefreshInterval = %d, want %d", g.RefreshInterval, tc.want)
				}
				return
			}
			if err == nil {
				t.Errorf("expected error for refresh-interval=%v, got %d", tc.val, g.RefreshInterval)
			}
		})
	}

	retryCases := []struct {
		name   string
		val    any
		wantOK bool
		want   uint32
	}{
		{name: "below-int", val: 9, wantOK: false},
		{name: "below-str", val: "9", wantOK: false},
		{name: "min-int", val: 10, wantOK: true, want: 10},
		{name: "min-str", val: "10", wantOK: true, want: 10},
		{name: "max-int", val: 86400, wantOK: true, want: 86400},
		{name: "max-str", val: "86400", wantOK: true, want: 86400},
		{name: "above-int", val: 86401, wantOK: false},
		{name: "above-str", val: "86401", wantOK: false},
	}
	for _, tc := range retryCases {
		t.Run("retry-interval-"+tc.name, func(t *testing.T) {
			g, err := parseURLGroup("drop", map[string]any{
				sourceKindURL:     "https://lists.example.net/drop.txt",
				leafSourceAddress: "auto",
				leafRetryInterval: tc.val,
			})
			if tc.wantOK {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if g.RetryInterval != tc.want {
					t.Errorf("RetryInterval = %d, want %d", g.RetryInterval, tc.want)
				}
				return
			}
			if err == nil {
				t.Errorf("expected error for retry-interval=%v, got %d", tc.val, g.RetryInterval)
			}
		})
	}
}

// TestParseDomainNamesReadsBothLeafListShapes proves dnsSourceIdentity reads
// both multi-element slice and collapsed single-string leaf-list shapes.
//
// VALIDATES: configvalue.LeafList handling for single and multi-name dns groups.
// PREVENTS: dropping a single-name dns leaf-list collapsed to a scalar string.
func TestParseDomainNamesReadsBothLeafListShapes(t *testing.T) {
	multi, err := dnsSourceIdentity(map[string]any{
		sourceKindDNS: []any{"b.example.net", "a.example.net"},
	})
	if err != nil {
		t.Fatalf("dnsSourceIdentity(slice) failed: %v", err)
	}
	wantMulti := []string{"a.example.net", "b.example.net"}
	if !slices.Equal(multi.DNSNames, wantMulti) {
		t.Errorf("slice DNSNames = %v, want %v", multi.DNSNames, wantMulti)
	}

	single, err := dnsSourceIdentity(map[string]any{
		sourceKindDNS: "a.example.net",
	})
	if err != nil {
		t.Fatalf("dnsSourceIdentity(bare string) failed: %v", err)
	}
	wantSingle := []string{"a.example.net"}
	if !slices.Equal(single.DNSNames, wantSingle) {
		t.Errorf("single DNSNames = %v, want %v", single.DNSNames, wantSingle)
	}
}

// TestDomainGroupVerifyRefusesAGroupWithNoNames proves dnsSourceIdentity and
// parseDNSGroup refuse missing, empty, blank, and invalid DNS hostname lists.
//
// VALIDATES: config validation of DNS address-group name lists.
// PREVENTS: admitting empty or malformed DNS hostnames at verify time.
func TestDomainGroupVerifyRefusesAGroupWithNoNames(t *testing.T) {
	cases := []struct {
		name  string
		entry map[string]any
	}{
		{name: "missing-dns", entry: map[string]any{}},
		{name: "empty-slice", entry: map[string]any{sourceKindDNS: []any{}}},
		{name: "blank-string", entry: map[string]any{sourceKindDNS: ""}},
		{name: "blank-element", entry: map[string]any{sourceKindDNS: []any{""}}},
		{name: "whitespace-element", entry: map[string]any{sourceKindDNS: []any{"   "}}},
		{name: "leading-hyphen", entry: map[string]any{sourceKindDNS: []any{"-bad.example.net"}}},
		{name: "trailing-hyphen", entry: map[string]any{sourceKindDNS: []any{"bad-.example.net"}}},
		{name: "empty-label", entry: map[string]any{sourceKindDNS: []any{"a..b.example.net"}}},
		{name: "illegal-char", entry: map[string]any{sourceKindDNS: []any{"bad_host.example.net"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseDNSGroup("cdn", tc.entry); err == nil {
				t.Errorf("parseDNSGroup(%s) succeeded, want error", tc.name)
			}
		})
	}
}

// TestUpdateDomainGroupRefusesAGroupWithNoNames proves refreshGroupNow returns
// a clear error when asked to refresh a DNS group that has zero DNS names.
//
// VALIDATES: defensive guard in owner.refreshGroupNow for empty DNS groups.
// PREVENTS: silently reporting success (0, nil) on a misconfigured DNS group.
func TestUpdateDomainGroupRefusesAGroupWithNoNames(t *testing.T) {
	st := newMemStateStore()
	o := newOwner(st, nil, nil, nil, nil)
	o.cfg = ownerConfig{
		systemRefresh: defaultRefreshInterval,
		systemRetry:   defaultRetryInterval,
		groups: []groupConfig{
			{
				Name:   "empty-dns",
				Source: policygroup.SourceIdentity{Kind: sourceKindDNS},
			},
		},
	}

	changed, err := o.refreshGroupNow(context.Background(), "empty-dns")
	if err == nil {
		t.Fatalf("refreshGroupNow(empty-dns) = (%d, nil), want error", changed)
	}
	if changed != 0 {
		t.Errorf("changed = %d, want 0", changed)
	}
	if !strings.Contains(err.Error(), "no DNS names") {
		t.Errorf("error = %q, want mention of no DNS names", err.Error())
	}
}

// TestParseOwnerConfigUnwrapsDaemonConfigSections proves parseOwnerConfig reads
// wrapped daemon-delivered rpc.ConfigSection JSON payloads (e.g.
// {"policy":{"address-group":...}} and {"system":{"address-group":...}}) just as
// the plugin server sends them at startup and reload.
//
// VALIDATES: configvalue.Section unwrapping in parseOwnerConfig.
// PREVENTS: a live daemon silently loading zero sourced groups when sections
// arrive wrapped under their root path.
func TestParseOwnerConfigUnwrapsDaemonConfigSections(t *testing.T) {
	sections := []rpc.ConfigSection{
		{
			Root: configPathSystem,
			Data: `{"system":{"address-group":{"refresh-interval":900,"retry-interval":45}}}`,
		},
		{
			Root: policy.RootName,
			Data: `{"policy":{"address-group":{"feed":{"url":"https://lists.example.net/feed.txt","source-address":"auto"},"web":{"dns":["a.example.net"]},"static":{"cidr":["192.0.2.0/24"]}}}}`,
		},
	}

	cfg, err := parseOwnerConfig(sections)
	if err != nil {
		t.Fatalf("parseOwnerConfig failed: %v", err)
	}
	if cfg.systemRefresh != 900 || cfg.systemRetry != 45 {
		t.Fatalf("system intervals = (%d, %d), want (900, 45)", cfg.systemRefresh, cfg.systemRetry)
	}
	if len(cfg.groups) != 2 {
		t.Fatalf("groups count = %d, want 2 (feed and web)", len(cfg.groups))
	}
	if cfg.groups[0].Name != "feed" || cfg.groups[0].Source.Kind != sourceKindURL {
		t.Errorf("group[0] = %+v, want feed/url", cfg.groups[0])
	}
	if cfg.groups[0].SourceAddress != network.SourceAddressAuto() || cfg.groups[0].SourceErr != nil {
		t.Errorf("group[0] source = (%v, %v), want (auto, nil)", cfg.groups[0].SourceAddress, cfg.groups[0].SourceErr)
	}
	if cfg.groups[1].Name != "web" || cfg.groups[1].Source.Kind != sourceKindDNS {
		t.Errorf("group[1] = %+v, want web/dns", cfg.groups[1])
	}
}
