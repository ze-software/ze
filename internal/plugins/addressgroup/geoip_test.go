// Design: docs/architecture/address-group-owner.md -- unit tests for country address groups, RIR parsing, chunked state, GC, and clear
// Related: iso3166.go -- ISO 3166-1 alpha-2 country code table and validators
// Related: rir_parse.go -- RIR delegated-extended parser and companion MD5 verifier
// Related: rir_fetch.go -- hardened HTTP/HTTPS fetch and os.Root + O_NOFOLLOW local import
// Related: rir_store.go -- chunked persistence, ambiguous-write recovery, and bounded GC

package addressgroup

import (
	"context"
	"crypto/md5" //nolint:gosec // test fixture generator for RIR Statistics Exchange Format Section 7 .md5 files
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

func buildRIRFixture(registry, version, serial, fileDate string, dataRows []string) string {
	var asnCount, v4Count, v6Count int
	for _, row := range dataRows {
		parts := strings.Split(row, "|")
		if len(parts) < 7 {
			continue
		}
		switch parts[2] {
		case "asn":
			asnCount++
		case "ipv4":
			v4Count++
		case "ipv6":
			v6Count++
		}
	}
	total := asnCount + v4Count + v6Count
	var b strings.Builder
	b.WriteString("# RIR test fixture\n")
	b.WriteString(version + "|" + registry + "|" + serial + "|" + strconv.Itoa(total) + "|20000101|" + fileDate + "|+0000\n")
	b.WriteString(registry + "|*|ipv6|*|" + strconv.Itoa(v6Count) + "|summary\n")
	b.WriteString(registry + "|*|asn|*|" + strconv.Itoa(asnCount) + "|summary\n")
	b.WriteString(registry + "|*|ipv4|*|" + strconv.Itoa(v4Count) + "|summary\n")
	for _, row := range dataRows {
		b.WriteString(row)
		b.WriteByte('\n')
	}
	return b.String()
}

func bsdMD5Line(filename, body string) string {
	sum := md5.Sum([]byte(body)) //nolint:gosec // test fixture .md5
	return "MD5 (" + filename + ") = " + hex.EncodeToString(sum[:]) + "\n"
}

func gnuMD5Line(filename, body string) string {
	sum := md5.Sum([]byte(body)) //nolint:gosec // test fixture .md5
	return hex.EncodeToString(sum[:]) + "  " + filename + "\n"
}

// TestGeoIPSourceParse validates the ISO 3166-1 alpha-2 table, AC-7 config
// refusals, RIR delegated-extended v2/v2.3 parsing, EU/AP/UK/blank tolerance,
// non-power-of-two IPv4 exact covers, IPv4 overflow and IPv6 length bounds,
// companion MD5 formats, and source identity sensitivity.
//
// VALIDATES: AC-7, AC-9, AC-10, and every numeric boundary for RIR parsing.
// PREVENTS: accepting invalid/regional country codes in config, rejecting
// valid RIR files carrying EU/AP/UK/blank cc, rounding IPv4 ranges outward,
// or accepting truncated/corrupt/oversized RIR inputs.
func TestGeoIPSourceParse(t *testing.T) {
	// 1. Verify complete 249 assigned ISO 3166-1 alpha-2 table.
	codes := isoCountryCodeList()
	if len(codes) != 249 {
		t.Fatalf("len(isoCountryCodeList()) = %d, want 249", len(codes))
	}
	if !slices.IsSorted(codes) {
		t.Fatal("isoCountryCodeList() must be sorted")
	}
	seen := make(map[string]struct{}, len(codes))
	for _, c := range codes {
		if len(c) != 2 || c != strings.ToUpper(c) {
			t.Fatalf("invalid table code %q", c)
		}
		if _, dup := seen[c]; dup {
			t.Fatalf("duplicate code %q in table", c)
		}
		seen[c] = struct{}{}
		if describeISOCountryCode(c) == "" {
			t.Fatalf("missing description for ISO code %q", c)
		}
	}
	for _, forbidden := range []string{"EU", "AP", "UK", "XX", "ZZ"} {
		if isAssignedISO3166(forbidden) {
			t.Fatalf("non-ISO code %q must not be in assigned table", forbidden)
		}
	}

	// 2. AC-7: invalid country codes refused with clear ISO 3166-1 alpha-2 message and uppercase fix.
	invalidCases := []struct {
		name     string
		codes    []string
		wantSub  string
		wantHint string
	}{
		{name: "unknown", codes: []string{"XX"}, wantSub: "ISO 3166-1 alpha-2", wantHint: "XX"},
		{name: "lowercase", codes: []string{"nl"}, wantSub: "uppercase", wantHint: "NL"},
		{name: "regional-EU", codes: []string{"EU"}, wantSub: "ISO 3166-1 alpha-2", wantHint: "EU"},
		{name: "regional-AP", codes: []string{"AP"}, wantSub: "ISO 3166-1 alpha-2", wantHint: "AP"},
		{name: "legacy-UK", codes: []string{"UK"}, wantSub: "ISO 3166-1 alpha-2", wantHint: "GB"},
		{name: "too-short", codes: []string{"N"}, wantSub: "ISO 3166-1 alpha-2", wantHint: "N"},
		{name: "too-long", codes: []string{"NLD"}, wantSub: "ISO 3166-1 alpha-2", wantHint: "NLD"},
		{name: "duplicate", codes: []string{"NL", "NL"}, wantSub: "more than once", wantHint: "NL"},
		{name: "empty", codes: nil, wantSub: "empty", wantHint: "NL"},
	}
	for _, tc := range invalidCases {
		t.Run("AC7_"+tc.name, func(t *testing.T) {
			_, err := validateCountryCodes("home", tc.codes)
			if err == nil {
				t.Fatalf("expected error for %v", tc.codes)
			}
			msg := err.Error()
			if !strings.Contains(msg, tc.wantSub) {
				t.Errorf("error %q missing %q", msg, tc.wantSub)
			}
			if !strings.Contains(msg, tc.wantHint) {
				t.Errorf("error %q missing hint %q", msg, tc.wantHint)
			}
		})
	}

	// 3. Valid v2.3 RIR file with 7-field and 8-field rows, EU/AP/UK/blank cc,
	// available/reserved statuses, non-power-of-two IPv4 counts, and IPv6.
	v23 := buildRIRFixture("ripencc", "2.3", "20261215", "20261215", []string{
		"ripencc|NL|asn|64512|1|20200101|allocated|opaque-1",
		"ripencc||ipv4|192.0.2.0|256|20200101|available",
		"ripencc||ipv4|192.0.3.0|256|20200101|reserved|opaque-res",
		"ripencc|EU|ipv4|198.18.0.0|256|20200101|allocated|opaque-eu",
		"ripencc|AP|ipv4|198.19.0.0|256|20200101|assigned",
		"ripencc|UK|ipv4|198.51.100.128|128|20200101|allocated|opaque-uk",
		"ripencc|NL|ipv4|198.51.100.0|3|20200101|allocated|opaque-nl-1",
		"ripencc|NL|ipv4|255.255.255.254|2|20200101|assigned",
		"ripencc|GB|ipv4|203.0.113.0|256|20200101|allocated|opaque-gb",
		"ripencc|NL|ipv6|2001:db8:1::|48|20200101|allocated|opaque-nl-v6",
		"ripencc|NL|ipv6|2001:db8:2::1|128|20200101|assigned",
		"ripencc|EU|ipv6|2001:db8:e::|48|20200101|allocated",
	})
	parsed, err := parseRIRDelegatedFile("ripencc", []byte(v23))
	if err != nil {
		t.Fatalf("parseRIRDelegatedFile(v2.3) failed: %v", err)
	}
	if parsed.Version != "2.3" || parsed.RecordCount != 12 || parsed.FileDate != "20261215" {
		t.Fatalf("unexpected header metadata: %+v", parsed)
	}
	// EU, AP, UK, and blank cc MUST NOT appear in ByCountry, and UK MUST NOT merge into GB.
	for _, excluded := range []string{"", "EU", "AP", "UK"} {
		if _, exists := parsed.ByCountry[excluded]; exists {
			t.Errorf("non-ISO country %q must not appear in ByCountry", excluded)
		}
	}
	gbV4 := parsed.ByCountry["GB"].IPv4
	if !slices.Equal(gbV4, []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}) {
		t.Errorf("GB IPv4 = %v, want only 203.0.113.0/24 (UK must not merge into GB)", gbV4)
	}
	// Non-power-of-two 198.51.100.0 count 3 -> exact minimal cover 198.51.100.0/31 + 198.51.100.2/32,
	// plus boundary 255.255.255.254 count 2 -> 255.255.255.254/31.
	wantNLV4 := []netip.Prefix{
		netip.MustParsePrefix("198.51.100.0/31"),
		netip.MustParsePrefix("198.51.100.2/32"),
		netip.MustParsePrefix("255.255.255.254/31"),
	}
	if !slices.Equal(parsed.ByCountry["NL"].IPv4, wantNLV4) {
		t.Errorf("NL IPv4 = %v, want %v", parsed.ByCountry["NL"].IPv4, wantNLV4)
	}
	wantNLV6 := []netip.Prefix{
		netip.MustParsePrefix("2001:db8:1::/48"),
		netip.MustParsePrefix("2001:db8:2::1/128"),
	}
	if !slices.Equal(parsed.ByCountry["NL"].IPv6, wantNLV6) {
		t.Errorf("NL IPv6 = %v, want %v", parsed.ByCountry["NL"].IPv6, wantNLV6)
	}

	// Valid v2 header with IPv6 /0 boundary.
	v2 := buildRIRFixture("arin", "2", "1001", "20261214", []string{
		"arin|US|ipv6|::|0|20200101|allocated",
	})
	if _, err := parseRIRDelegatedFile("arin", []byte(v2)); err != nil {
		t.Fatalf("parseRIRDelegatedFile(v2 /0) failed: %v", err)
	}

	// 4. Negative parse & boundary tests (AC-9, AC-10).
	badFiles := []struct {
		name string
		reg  string
		body string
	}{
		{
			name: "ipv4-count-zero",
			reg:  "ripencc",
			body: buildRIRFixture("ripencc", "2", "1", "20261215", []string{
				"ripencc|NL|ipv4|198.51.100.0|0|20200101|allocated",
			}),
		},
		{
			name: "ipv4-uint32-overflow",
			reg:  "ripencc",
			body: buildRIRFixture("ripencc", "2", "1", "20261215", []string{
				"ripencc|NL|ipv4|255.255.255.254|3|20200101|allocated",
			}),
		},
		{
			name: "ipv6-len-negative",
			reg:  "ripencc",
			body: buildRIRFixture("ripencc", "2", "1", "20261215", []string{
				"ripencc|NL|ipv6|2001:db8::|-1|20200101|allocated",
			}),
		},
		{
			name: "ipv6-len-129",
			reg:  "ripencc",
			body: buildRIRFixture("ripencc", "2", "1", "20261215", []string{
				"ripencc|NL|ipv6|2001:db8::|129|20200101|allocated",
			}),
		},
		{
			name: "ipv6-unmasked-host-bits",
			reg:  "ripencc",
			body: buildRIRFixture("ripencc", "2", "1", "20261215", []string{
				"ripencc|NL|ipv6|2001:db8::1|64|20200101|allocated",
			}),
		},
		{
			name: "summary-mismatch-truncated",
			reg:  "ripencc",
			body: "2|ripencc|1|2|20000101|20261215|+0000\nripencc|*|ipv4|*|2|summary\nripencc|NL|ipv4|198.51.100.0|256|20200101|allocated\n",
		},
		{
			name: "wrong-registry",
			reg:  "arin",
			body: buildRIRFixture("ripencc", "2", "1", "20261215", []string{
				"ripencc|NL|ipv4|198.51.100.0|256|20200101|allocated",
			}),
		},
		{
			name: "bad-status",
			reg:  "ripencc",
			body: buildRIRFixture("ripencc", "2", "1", "20261215", []string{
				"ripencc|NL|ipv4|198.51.100.0|256|20200101|bogus",
			}),
		},
		{
			name: "unreadable-line",
			reg:  "ripencc",
			body: "2|ripencc|1|1|20000101|20261215|+0000\nripencc|*|ipv4|*|1|summary\ngarbage-line\n",
		},
	}
	for _, tc := range badFiles {
		t.Run("bad_"+tc.name, func(t *testing.T) {
			if _, err := parseRIRDelegatedFile(tc.reg, []byte(tc.body)); err == nil {
				t.Fatalf("expected parse refusal for %s", tc.name)
			}
		})
	}

	// Oversized file boundary (> rirMaxFileBytes).
	savedMax := rirMaxFileBytes
	rirMaxFileBytes = 128
	t.Cleanup(func() { rirMaxFileBytes = savedMax })
	if _, err := parseRIRDelegatedFile("ripencc", make([]byte, 129)); !errors.Is(err, errRIRTooLarge) {
		t.Fatalf("oversized error = %v, want errRIRTooLarge", err)
	}
	rirMaxFileBytes = savedMax

	// 5. Companion MD5 parser (both BSD and GNU/ARIN syntaxes + refusals).
	sample := "hello rir\n"
	wantMD5 := md5.Sum([]byte(sample)) //nolint:gosec // test fixture
	if got, err := parseCompanionMD5([]byte(bsdMD5Line("delegated-ripencc-extended-latest", sample))); err != nil || got != wantMD5 {
		t.Fatalf("BSD MD5 parse = (%x, %v), want %x", got, err, wantMD5)
	}
	if got, err := parseCompanionMD5([]byte(gnuMD5Line("delegated-arin-extended-20261215", sample))); err != nil || got != wantMD5 {
		t.Fatalf("GNU MD5 parse = (%x, %v), want %x", got, err, wantMD5)
	}
	if _, err := parseCompanionMD5([]byte("")); err == nil {
		t.Fatal("expected empty MD5 refusal")
	}
	if _, err := parseCompanionMD5(make([]byte, maxRIRMD5Bytes+1)); err == nil {
		t.Fatal("expected oversized MD5 refusal")
	}

	// 6. Source identity changes when country codes OR system/rir source changes.
	grp := map[string]any{"country": []any{"NL", "BE"}}
	id1, err := countrySourceIdentity(grp, nil)
	if err != nil {
		t.Fatalf("countrySourceIdentity(default) failed: %v", err)
	}
	id2, err := countrySourceIdentity(grp, map[string]map[string]any{
		configPathSystemRIR: {
			leafDelegationSource: map[string]any{
				"ripencc": map[string]any{"url": "https://mirror.example.net/ripencc"},
			},
		},
	})
	if err != nil {
		t.Fatalf("countrySourceIdentity(mirror) failed: %v", err)
	}
	if id1.Equal(id2) {
		t.Fatal("mirror-only change under system/rir MUST change country SourceIdentity")
	}
}

type rirMockServer struct {
	mu       sync.Mutex
	bodies   map[string]string
	md5s     map[string]string
	failRegs map[string]bool
	noMD5    map[string]bool
	srv      *httptest.Server
}

func newRIRMockServer(t *testing.T, initial map[string]string) *rirMockServer {
	t.Helper()
	m := &rirMockServer{
		bodies:   make(map[string]string, len(initial)),
		md5s:     make(map[string]string, len(initial)),
		failRegs: make(map[string]bool),
		noMD5:    make(map[string]bool),
	}
	for reg, body := range initial {
		m.bodies[reg] = body
		if reg == "arin" {
			m.md5s[reg] = gnuMD5Line("delegated-"+reg+"-extended-latest", body)
		} else {
			m.md5s[reg] = bsdMD5Line("delegated-"+reg+"-extended-latest", body)
		}
	}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/")
		isMD5 := false
		reg := path
		if trimmed, ok := strings.CutSuffix(path, ".md5"); ok {
			isMD5 = true
			reg = trimmed
		}
		m.mu.Lock()
		fail := m.failRegs[reg]
		omitMD5 := m.noMD5[reg]
		body, ok := m.bodies[reg]
		md5Text := m.md5s[reg]
		m.mu.Unlock()
		if fail || !ok {
			http.Error(w, "registry unavailable", http.StatusServiceUnavailable)
			return
		}
		if isMD5 {
			if omitMD5 {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(md5Text))
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *rirMockServer) setBody(reg, body string) {
	m.mu.Lock()
	m.bodies[reg] = body
	m.md5s[reg] = bsdMD5Line("delegated-"+reg+"-extended-latest", body)
	m.mu.Unlock()
}

func (m *rirMockServer) setFail(reg string, fail bool) {
	m.mu.Lock()
	m.failRegs[reg] = fail
	m.mu.Unlock()
}

func (m *rirMockServer) setNoMD5(reg string, omit bool) {
	m.mu.Lock()
	m.noMD5[reg] = omit
	m.mu.Unlock()
}

func (m *rirMockServer) sources(verifyMD5 bool) map[string]rirSourceSpec { //nolint:unparam // parameterized for readability across test cases
	out := make(map[string]rirSourceSpec, 5)
	for _, reg := range irr.RegistryTokens() {
		out[reg] = rirSourceSpec{
			Registry:      reg,
			URL:           m.srv.URL + "/" + reg,
			VerifyMD5:     verifyMD5,
			SourceAddress: network.SourceAddressAuto(),
			SourceRaw:     "auto",
		}
	}
	return out
}

func standardFiveRIRFixtures() map[string]string {
	return map[string]string{
		"afrinic": buildRIRFixture("afrinic", "2.3", "101", "20261215", []string{
			"afrinic|ZA|ipv4|196.0.0.0|256|20200101|allocated",
		}),
		"apnic": buildRIRFixture("apnic", "2.3", "102", "20261215", []string{
			"apnic|JP|ipv4|203.0.113.0|256|20200101|allocated",
			"apnic|NL|ipv4|198.51.100.128|128|20200101|assigned",
		}),
		"arin": buildRIRFixture("arin", "2", "103", "20261215", []string{
			"arin|US|ipv4|192.0.2.0|256|20200101|allocated",
			"arin|US|ipv6|2001:db8:2::|48|20200101|allocated",
		}),
		"lacnic": buildRIRFixture("lacnic", "2.3", "104", "20261215", []string{
			"lacnic|BR|ipv4|200.0.0.0|256|20200101|allocated",
		}),
		"ripencc": buildRIRFixture("ripencc", "2.3", "105", "20261215", []string{
			"ripencc|NL|ipv4|198.51.100.0|128|20200101|allocated",
			"ripencc|NL|ipv6|2001:db8:1::|48|20200101|allocated",
		}),
	}
}

func makeCountryOwnerConfig(t *testing.T, sources map[string]rirSourceSpec, groups map[string][]string) ownerConfig {
	t.Helper()
	rirEntries := make(map[string]any, len(sources))
	for reg, spec := range sources {
		entry := map[string]any{
			leafVerifyMD5: spec.VerifyMD5,
		}
		if spec.File == "" {
			entry[sourceKindURL] = spec.URL
			srcRaw := spec.SourceRaw
			if srcRaw == "" && spec.SourceAddress.IsAuto() {
				srcRaw = "auto"
			} else if srcRaw == "" && spec.SourceAddress.IsAddr() {
				srcRaw = spec.SourceAddress.Addr().String()
			}
			if srcRaw != "" {
				entry[leafSourceAddress] = srcRaw
			}
		} else {
			entry[leafFile] = spec.File
		}
		rirEntries[reg] = entry
	}
	polGroups := make(map[string]any, len(groups))
	for name, countries := range groups {
		anyCodes := make([]any, len(countries))
		for i, c := range countries {
			anyCodes[i] = c
		}
		polGroups[name] = map[string]any{sourceKindCountry: anyCodes}
	}
	rirJSON, err := json.Marshal(map[string]any{leafDelegationSource: rirEntries})
	if err != nil {
		t.Fatalf("marshal rir: %v", err)
	}
	polJSON, err := json.Marshal(map[string]any{leafAddressGroup: polGroups})
	if err != nil {
		t.Fatalf("marshal policy: %v", err)
	}
	cfg, err := parseOwnerConfig([]rpc.ConfigSection{
		{Root: configPathSystemRIR, Data: string(rirJSON)},
		{Root: policy.RootName, Data: string(polJSON)},
	})
	if err != nil {
		t.Fatalf("parseOwnerConfig: %v", err)
	}
	return cfg
}

// TestGeoIPRefreshKeepsLastGood proves that when 1 of 5 RIRs fails on refresh,
// that RIR's last good data stays in force beside the other 4 RIRs' fresh data,
// a doctor finding names the RIR/URL/age/fix, and `show policy address-group`
// exposes nested per-RIR status rows.
//
// VALIDATES: AC-5, AC-12, empty-selection refusal, and per-family oversize refusal.
// PREVENTS: dropping a country's prefixes when one RIR is unreachable or
// hiding per-RIR failure diagnostics from doctor and show output.
func TestGeoIPRefreshKeepsLastGood(t *testing.T) {
	ctx := context.Background()
	mock := newRIRMockServer(t, standardFiveRIRFixtures())
	store := newMemStateStore()
	notices := &memNoticeSink{store: store}
	o := newOwner(store, notices, nil, nil, nil)
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	o.clock = func() time.Time { return now }

	cfg := makeCountryOwnerConfig(t, mock.sources(true), map[string][]string{
		"home": {"NL"},
	})
	o.installConfig(ctx, cfg)

	if changed, err := o.refreshGroupNow(ctx, "home"); err != nil || changed != 1 {
		t.Fatalf("initial refreshGroupNow(home) = (%d, %v), want (1, nil)", changed, err)
	}
	// NL had 198.51.100.0/25 from ripencc + 198.51.100.128/25 from apnic -> coalesced 198.51.100.0/24!
	ds := o.datasets["home"]
	if !slices.Equal(ds.IPv4(), []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}) {
		t.Fatalf("initial coalesced NL IPv4 = %v, want [198.51.100.0/24]", ds.IPv4())
	}

	// Advance clock by 2 hours; apnic fails while ripencc adds 198.51.102.0/24 for NL.
	now = now.Add(2 * time.Hour)
	mock.setFail("apnic", true)
	mock.setBody("ripencc", buildRIRFixture("ripencc", "2.3", "106", "20261215", []string{
		"ripencc|NL|ipv4|198.51.100.0|128|20200101|allocated",
		"ripencc|NL|ipv4|198.51.102.0|256|20200101|allocated",
		"ripencc|NL|ipv6|2001:db8:1::|48|20200101|allocated",
	}))

	_, refreshErr := o.refreshGroupNow(ctx, "home")
	if refreshErr == nil {
		t.Fatal("expected error reporting apnic failure")
	}
	o.publishView(ctx)

	// Verify apnic's last-good 198.51.100.128/25 is STILL merged with ripencc's
	// fresh 198.51.100.0/25 (forming 198.51.100.0/24) beside ripencc's fresh
	// non-adjacent 198.51.102.0/24 (2 IPv4 prefixes total).
	wantMerged := []netip.Prefix{
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("198.51.102.0/24"),
	}
	if got := o.datasets["home"].IPv4(); !slices.Equal(got, wantMerged) {
		t.Fatalf("merged IPv4 after 1-RIR failure = %v, want %v", got, wantMerged)
	}

	// Verify doctor finding names apnic, redacted URL, age (7200s), and fix.
	findings, err := o.answerDoctorCheck(runtimeCheckName)
	if err != nil {
		t.Fatalf("answerDoctorCheck: %v", err)
	}
	foundAPNIC := false
	for _, f := range findings {
		if strings.Contains(f.Message, "apnic") &&
			strings.Contains(f.Message, mock.srv.URL+"/apnic") &&
			strings.Contains(f.Message, "7200s") &&
			f.Fix == "update policy address-group home" {
			foundAPNIC = true
		}
	}
	if !foundAPNIC {
		t.Fatalf("doctor findings missing expected apnic RIR/URL/age/fix entry: %+v", findings)
	}

	// Verify show policy address-group exposes nested registries slice (AC-12).
	status, rawAns, err := o.showAddressGroup(nil)
	if err != nil || status != statusDone {
		t.Fatalf("showAddressGroup = (%s, %v)", status, err)
	}
	ans, ok := rawAns.(showAnswer)
	if !ok || len(ans.Groups) != 1 {
		t.Fatalf("unexpected showAnswer: %+v", rawAns)
	}
	row := ans.Groups[0]
	if !slices.Equal(row.Countries, []string{"NL"}) {
		t.Errorf("row.Countries = %v, want [NL]", row.Countries)
	}
	if len(row.Registries) != 5 {
		t.Fatalf("len(row.Registries) = %d, want 5", len(row.Registries))
	}
	var apnicRow showRIRRow
	for _, r := range row.Registries {
		if r.Registry == "apnic" {
			apnicRow = r
		}
	}
	if apnicRow.Registry != "apnic" || apnicRow.LastError == "" || apnicRow.FileDate != "20261215" || apnicRow.Records != 2 {
		t.Errorf("unexpected apnic showRIRRow: %+v", apnicRow)
	}

	// Empty selection (valid ISO country with zero RIR records) fails keeping previous dataset.
	emptyGroup := groupConfig{
		Name:      "empty-aq",
		Source:    policygroup.SourceIdentity{Kind: sourceKindCountry, Key: "countries=AQ;rir=0"},
		Countries: []string{"AQ"},
	}
	if _, err := o.rebuildCountryGroup(ctx, emptyGroup, now); !errors.Is(err, errCountryEmpty) {
		t.Fatalf("rebuildCountryGroup(AQ) err = %v, want errCountryEmpty", err)
	}

	// Oversize selection (> datasetFamilyBound) fails keeping previous dataset.
	savedBound := datasetFamilyBound
	datasetFamilyBound = 1
	t.Cleanup(func() { datasetFamilyBound = savedBound })
	if _, err := o.rebuildCountryGroup(ctx, cfg.groups[0], now); !errors.Is(err, errListOversize) {
		t.Fatalf("rebuildCountryGroup(oversize) err = %v, want errListOversize", err)
	}
	datasetFamilyBound = savedBound
}

// TestGeoIPMirrorWithoutMD5AndLocalRootNoFollow proves that verify-md5 false
// accepts mirrors without .md5 while verify-md5 true refuses missing/bad .md5,
// and local file import enforces os.Root + O_NOFOLLOW rejecting symlinks and
// path traversal.
//
// VALIDATES: AC-10 and AC-11 local import / verify-md5 security boundaries.
// PREVENTS: accepting corrupted MD5 when verify-md5 is true, breaking mirrors
// with verify-md5 false, or following symlinks/path traversal on local files.
func TestGeoIPMirrorWithoutMD5AndLocalRootNoFollow(t *testing.T) {
	ctx := context.Background()
	fixtures := standardFiveRIRFixtures()
	mock := newRIRMockServer(t, fixtures)
	mock.setNoMD5("ripencc", true)

	fetcher := newURLFetcher(nil, nil)

	// 1. verify-md5 true with missing .md5 fails.
	specStrict := rirSourceSpec{Registry: "ripencc", URL: mock.srv.URL + "/ripencc", VerifyMD5: true, SourceAddress: network.SourceAddressAuto()}
	if _, outcome, err := fetchRIRSource(ctx, fetcher, "", specStrict); err == nil || outcome != outcomeFailedChecksum {
		t.Fatalf("verify-md5 true without .md5 = (%s, %v), want failed-checksum error", outcome, err)
	}

	// 2. verify-md5 false without .md5 succeeds.
	specNoMD5 := rirSourceSpec{Registry: "ripencc", URL: mock.srv.URL + "/ripencc", VerifyMD5: false, SourceAddress: network.SourceAddressAuto()}
	body, _, err := fetchRIRSource(ctx, fetcher, "", specNoMD5)
	if err != nil {
		t.Fatalf("verify-md5 false without .md5 failed: %v", err)
	}
	if _, err := parseRIRDelegatedFile("ripencc", body); err != nil {
		t.Fatalf("parse downloaded body without MD5 failed: %v", err)
	}

	// 3. Local file import inside rir-import directory.
	importDir := t.TempDir()
	outsideDir := t.TempDir()
	ripeBody := fixtures["ripencc"]
	if err := os.WriteFile(filepath.Join(importDir, "ripe.txt"), []byte(ripeBody), 0o600); err != nil {
		t.Fatalf("write ripe.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(importDir, "ripe.txt.md5"), []byte(bsdMD5Line("ripe.txt", ripeBody)), 0o600); err != nil {
		t.Fatalf("write ripe.txt.md5: %v", err)
	}

	localSpec := rirSourceSpec{Registry: "ripencc", File: "ripe.txt", VerifyMD5: true}
	localBody, _, err := fetchRIRSource(ctx, fetcher, importDir, localSpec)
	if err != nil {
		t.Fatalf("local file import with MD5 failed: %v", err)
	}
	if string(localBody) != ripeBody {
		t.Fatal("local file content mismatch")
	}

	// 4. Symlink inside rir-import MUST be rejected via os.Root + O_NOFOLLOW.
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte(ripeBody), 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(importDir, "symlink-outside.txt")); err != nil {
		t.Fatalf("symlink outside: %v", err)
	}
	if err := os.Symlink(filepath.Join(importDir, "ripe.txt"), filepath.Join(importDir, "symlink-inside.txt")); err != nil {
		t.Fatalf("symlink inside: %v", err)
	}
	for _, name := range []string{"symlink-outside.txt", "symlink-inside.txt"} {
		symSpec := rirSourceSpec{Registry: "ripencc", File: name, VerifyMD5: false}
		if _, _, err := fetchRIRSource(ctx, fetcher, importDir, symSpec); err == nil {
			t.Errorf("symlink %q MUST be rejected by os.Root + O_NOFOLLOW", name)
		}
	}

	// 5. Path traversal and dirty filenames MUST be rejected.
	for _, badName := range []string{"../escape", "sub/ripe.txt", ".hidden", "a\\b", ""} {
		if err := validateRIRImportFilename("ripencc", badName); err == nil {
			t.Errorf("validateRIRImportFilename(%q) should fail", badName)
		}
		badSpec := rirSourceSpec{Registry: "ripencc", File: badName, VerifyMD5: false}
		if _, _, err := fetchRIRSource(ctx, fetcher, importDir, badSpec); err == nil {
			t.Errorf("fetchRIRSource(%q) should fail", badName)
		}
	}

	// 6. Mutual exclusivity of url and file in system/rir/delegation-source.
	if _, err := parseOneRIRSourceEntry("ripencc", map[string]any{
		sourceKindURL: mock.srv.URL + "/ripencc",
		leafFile:      "ripe.txt",
	}); err == nil {
		t.Fatal("expected refusal when delegation-source sets both url and file")
	}
}

// faultStateStore wraps memStateStore to record StateList prefixes and inject
// pre-commit or post-commit ambiguous errors on StatePut.
type faultStateStore struct {
	*memStateStore
	faultMu      sync.Mutex
	listPrefixes []string
	postPutFail  map[string]error // writes into memStateStore THEN returns error (post-commit ambiguity)
}

func newFaultStateStore() *faultStateStore {
	return &faultStateStore{
		memStateStore: newMemStateStore(),
		postPutFail:   make(map[string]error),
	}
}

func (f *faultStateStore) StateList(ctx context.Context, prefix string) ([]string, error) {
	f.faultMu.Lock()
	f.listPrefixes = append(f.listPrefixes, prefix)
	f.faultMu.Unlock()
	return f.memStateStore.StateList(ctx, prefix)
}

func (f *faultStateStore) StatePut(ctx context.Context, key string, data []byte) error {
	f.faultMu.Lock()
	postErr, hasPost := f.postPutFail[key]
	if hasPost {
		delete(f.postPutFail, key)
	}
	f.faultMu.Unlock()

	if err := f.memStateStore.StatePut(ctx, key, data); err != nil {
		return err
	}
	if hasPost {
		return postErr
	}
	return nil
}

// TestRegistryManifestRestore proves chunks are written before the manifest,
// pre-commit and post-commit ambiguous manifest StatePut failures pin both
// digests and reconcile via StateGet, restart rebuilds country groups from
// persisted chunks/manifests while servers are unreachable, and restore
// publisher orders RIR chunks ahead of manifests.
//
// VALIDATES: AC-5 and AC-11 persistence, ambiguous-write recovery, and restore.
// PREVENTS: pointers/manifests referencing unwritten chunks, premature GC
// during ambiguous manifest writes, or restart losing country data offline.
func TestRegistryManifestRestore(t *testing.T) {
	ctx := context.Background()
	savedChunk := rirChunkBytes
	rirChunkBytes = 64 // force multiple chunks per RIR fixture
	t.Cleanup(func() { rirChunkBytes = savedChunk })

	fixtures := standardFiveRIRFixtures()
	mock := newRIRMockServer(t, fixtures)
	store := newFaultStateStore()
	o := newOwner(store, &memNoticeSink{store: store.memStateStore}, nil, nil, nil)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	o.clock = func() time.Time { return now }

	sources := mock.sources(true)
	cfg := makeCountryOwnerConfig(t, sources, map[string][]string{"home": {"NL"}})
	o.installConfig(ctx, cfg)

	if _, err := o.refreshGroupNow(ctx, "home"); err != nil {
		t.Fatalf("initial refreshGroupNow: %v", err)
	}

	// 1. Verify chunks 0..N-1 were written BEFORE manifest for ripencc.
	manifestKey := zefs.KeyAddressGroupRIRManifest.Key("ripencc")
	manifestPutIdx := -1
	lastChunkPutIdx := -1
	for i, op := range store.ops {
		if op == "put:"+manifestKey {
			manifestPutIdx = i
		}
		if strings.HasPrefix(op, "put:"+rirChunkPrefixForRegistry("ripencc")) {
			lastChunkPutIdx = i
		}
	}
	if lastChunkPutIdx < 0 || manifestPutIdx < 0 || lastChunkPutIdx >= manifestPutIdx {
		t.Fatalf("expected all ripencc chunks written before manifest (lastChunk=%d, manifest=%d)", lastChunkPutIdx, manifestPutIdx)
	}
	prevDigest := o.rir.regState("ripencc").manifest.Digest

	// 2. Pre-commit ambiguous manifest write failure: failPut stops manifest write BEFORE store mutates.
	v2Body := buildRIRFixture("ripencc", "2.3", "200", "20261215", []string{
		"ripencc|NL|ipv4|198.51.100.0|128|20200101|allocated",
		"ripencc|NL|ipv4|198.51.102.0|256|20200101|allocated",
		"ripencc|NL|ipv6|2001:db8:1::|48|20200101|allocated",
	})
	mock.setBody("ripencc", v2Body)
	store.mu.Lock()
	store.failPut[manifestKey] = errors.New("simulated transport timeout before commit")
	store.mu.Unlock()

	if _, err := o.refreshRIRRegistry(ctx, "ripencc"); err == nil {
		t.Fatal("expected ambiguous error on pre-commit manifest failure")
	}
	st := o.rir.regState("ripencc")
	if !st.ambiguous || len(st.pinned) != 2 {
		t.Fatalf("expected ambiguous=true with 2 pinned digests, got ambiguous=%v pinned=%v", st.ambiguous, st.pinned)
	}
	if o.rir.allReady(sources) {
		t.Fatal("derived publication MUST be suspended while ripencc is ambiguous")
	}
	// Clear injected error and reconcile via StateGet: previous manifest stays active, candidate chunks GC'd.
	store.mu.Lock()
	delete(store.failPut, manifestKey)
	store.mu.Unlock()
	if err := o.rir.reconcileRegistry(ctx, "ripencc"); err != nil {
		t.Fatalf("reconcileRegistry(pre-commit): %v", err)
	}
	if st.ambiguous || st.manifest.Digest != prevDigest {
		t.Fatalf("pre-commit reconcile should retain prevDigest=%s, got ambiguous=%v digest=%s", prevDigest, st.ambiguous, st.manifest.Digest)
	}

	// 3. Post-commit ambiguous manifest write failure: store writes manifest THEN returns error.
	store.faultMu.Lock()
	store.postPutFail[manifestKey] = errors.New("simulated transport reset after commit")
	store.faultMu.Unlock()

	if _, err := o.refreshRIRRegistry(ctx, "ripencc"); err == nil {
		t.Fatal("expected ambiguous error on post-commit manifest failure")
	}
	if !st.ambiguous || len(st.pinned) != 2 {
		t.Fatalf("expected ambiguous=true with 2 pinned digests after post-commit error, got %+v", st)
	}
	// Reconcile via StateGet: promotes the durable new manifest and GCs old chunks.
	if err := o.rir.reconcileRegistry(ctx, "ripencc"); err != nil {
		t.Fatalf("reconcileRegistry(post-commit): %v", err)
	}
	if st.ambiguous || st.manifest.Digest == prevDigest || st.manifest.Serial != "200" {
		t.Fatalf("post-commit reconcile should promote serial 200, got ambiguous=%v serial=%s", st.ambiguous, st.manifest.Serial)
	}

	// 4. Restart with ALL 5 RIR servers unreachable: fresh owner rebuilds country group from persisted chunks/manifests.
	mock.srv.Close()
	// Delete derived dataset/pointer to prove restart rebuilds from raw persisted RIR chunks/manifests alone.
	_ = store.StateRemove(ctx, policygroup.PointerKey("home"))
	restarted := newOwner(store, &memNoticeSink{store: store.memStateStore}, nil, nil, nil)
	restarted.clock = func() time.Time { return now.Add(time.Minute) }
	restarted.cfg = cfg
	restarted.loadStored(ctx)

	rebuiltDS, ok := restarted.datasets["home"]
	if !ok {
		t.Fatal("restarted owner failed to rebuild country group from persisted RIR chunks/manifests")
	}
	wantRestartV4 := []netip.Prefix{
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("198.51.102.0/24"),
	}
	if !slices.Equal(rebuiltDS.IPv4(), wantRestartV4) {
		t.Fatalf("rebuilt IPv4 after offline restart = %v, want %v", rebuiltDS.IPv4(), wantRestartV4)
	}

	// 5. Restore publisher places RIR chunks ahead of manifests and rejects missing chunks.
	var captured []storage.RestoreNativeValue
	store.mu.Lock()
	for k, v := range store.data {
		if zefs.KeyAddressGroupRIRChunk.Matches(k) || zefs.KeyAddressGroupRIRManifest.Matches(k) {
			captured = append(captured, storage.RestoreNativeValue{Key: k, Data: slices.Clone(v)})
		}
	}
	store.mu.Unlock()
	readDest := func(string) ([]byte, error) { return nil, fs.ErrNotExist }
	prepared, err := prepareRestoreAddressGroupInputs(readDest, captured)
	if err != nil {
		t.Fatalf("prepareRestoreAddressGroupInputs(RIR): %v", err)
	}
	seenManifest := false
	for _, item := range prepared {
		if zefs.KeyAddressGroupRIRManifest.Matches(item.Key) {
			seenManifest = true
		}
		if zefs.KeyAddressGroupRIRChunk.Matches(item.Key) && seenManifest {
			t.Fatalf("RIR chunk %s ordered after manifest in restore plan", item.Key)
		}
	}
	// Dropping one chunk must fail prepareRestoreAddressGroupInputs.
	var broken []storage.RestoreNativeValue
	dropped := false
	for _, item := range captured {
		if !dropped && zefs.KeyAddressGroupRIRChunk.Matches(item.Key) {
			dropped = true
			continue
		}
		broken = append(broken, item)
	}
	if _, err := prepareRestoreAddressGroupInputs(readDest, broken); err == nil {
		t.Fatal("expected prepareRestoreAddressGroupInputs to reject missing RIR chunk")
	}
}

// TestRegistryGCBoundedBelowStateListMax proves chunk GC uses per-registry
// prefixes only (never global meta/address-group/rir/), bounds disk generations
// to <= 2, and refuses to stage a 3rd generation when 2 digests remain pinned
// by an unreconciled ambiguous state while surfacing a doctor finding.
//
// VALIDATES: A-3, R-2, and AC-11 bounded GC below StateListMax.
// PREVENTS: global StateList hitting 4,096 keys or unbounded chunk accumulation.
func TestRegistryGCBoundedBelowStateListMax(t *testing.T) {
	ctx := context.Background()
	savedChunk := rirChunkBytes
	rirChunkBytes = 64
	t.Cleanup(func() { rirChunkBytes = savedChunk })

	fixtures := standardFiveRIRFixtures()
	mock := newRIRMockServer(t, fixtures)
	store := newFaultStateStore()
	o := newOwner(store, &memNoticeSink{store: store.memStateStore}, nil, nil, nil)
	now := time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC)
	o.clock = func() time.Time { return now }

	sources := mock.sources(true)
	cfg := makeCountryOwnerConfig(t, sources, map[string][]string{"home": {"NL"}})
	o.installConfig(ctx, cfg)

	// Gen 1 succeeds.
	if _, err := o.refreshRIRRegistry(ctx, "ripencc"); err != nil {
		t.Fatalf("gen1 refresh: %v", err)
	}
	// Gen 2 hits ambiguous manifest write -> pins gen 1 and gen 2 (2 distinct digests on disk).
	manifestKey := zefs.KeyAddressGroupRIRManifest.Key("ripencc")
	store.mu.Lock()
	store.failPut[manifestKey] = errors.New("ambiguous write timeout")
	store.mu.Unlock()
	mock.setBody("ripencc", buildRIRFixture("ripencc", "2.3", "301", "20261215", []string{
		"ripencc|NL|ipv4|198.51.100.0|256|20200101|allocated",
	}))
	if _, err := o.refreshRIRRegistry(ctx, "ripencc"); err == nil {
		t.Fatal("expected gen2 ambiguous error")
	}

	// Block StateGet on manifestKey so reconciliation cannot unpin gen 1 & gen 2,
	// then attempt to stage a 3rd distinct generation via storeFile directly.
	store.mu.Lock()
	delete(store.failPut, manifestKey)
	store.failGet[manifestKey] = errors.New("store read failure")
	store.mu.Unlock()

	gen3Body := buildRIRFixture("ripencc", "2.3", "302", "20261215", []string{
		"ripencc|NL|ipv4|198.51.103.0|256|20200101|allocated",
	})
	gen3Parsed, err := parseRIRDelegatedFile("ripencc", []byte(gen3Body))
	if err != nil {
		t.Fatalf("parse gen3: %v", err)
	}
	// Clear ambiguous flag so storeFile reaches the >= 2 pinned generations cap check.
	o.rir.regState("ripencc").ambiguous = false
	if err := o.rir.storeFile(ctx, "ripencc", sources["ripencc"], []byte(gen3Body), gen3Parsed, now); !errors.Is(err, errRIRGCBlocked) {
		t.Fatalf("expected errRIRGCBlocked on 3rd generation while 2 are pinned, got %v", err)
	}

	// Verify disk holds at most 2 distinct digests for ripencc.
	keys, _ := store.memStateStore.StateList(ctx, rirChunkPrefixForRegistry("ripencc"))
	digests := make(map[string]struct{})
	for _, k := range keys {
		if d, _, ok := parseRIRChunkKey("ripencc", k); ok {
			digests[d] = struct{}{}
		}
	}
	if len(digests) > rirMaxGenerationsOnDisk {
		t.Fatalf("distinct digests on disk = %d, want <= %d", len(digests), rirMaxGenerationsOnDisk)
	}

	// Verify doctor finding is surfaced.
	o.publishView(ctx)
	findings, err := o.answerDoctorCheck(runtimeCheckName)
	if err != nil {
		t.Fatalf("answerDoctorCheck: %v", err)
	}
	hasBlockedFinding := false
	for _, f := range findings {
		if f.Code == codeAddressGroupUnsaved && strings.Contains(f.Message, "ripencc") {
			hasBlockedFinding = true
		}
	}
	if !hasBlockedFinding {
		t.Fatalf("expected doctor finding with %s for ripencc blocked GC, got %+v", codeAddressGroupUnsaved, findings)
	}

	// Verify EVERY StateList call under meta/address-group/rir/ used a per-registry prefix.
	store.faultMu.Lock()
	prefixes := slices.Clone(store.listPrefixes)
	store.faultMu.Unlock()
	for _, p := range prefixes {
		if p == zefs.AddressGroupRIRChunkPrefix {
			t.Fatalf("StateList called with global prefix %q; must use per-registry prefix", p)
		}
	}
}

// TestGeoIPClearRetainsSharedChunks proves that clearing one country group
// removes only its derived dataset/pointer while retaining shared RIR manifests
// and chunks for other country groups, `update` rebuilds the cleared group from
// stored RIR inputs even offline, and removing all country groups from config
// collects the unreferenced RIR manifests and chunks per registry.
//
// VALIDATES: AC-11 clear semantics and unused RIR garbage collection.
// PREVENTS: clearing one country group from breaking sibling country groups or
// leaking RIR chunks after all country groups are removed.
func TestGeoIPClearRetainsSharedChunks(t *testing.T) {
	ctx := context.Background()
	fixtures := standardFiveRIRFixtures()
	mock := newRIRMockServer(t, fixtures)
	store := newMemStateStore()
	notices := &memNoticeSink{store: store}
	barrier := &stubBarrier{}
	o := newOwner(store, notices, nil, barrier, nil)
	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	o.clock = func() time.Time { return now }

	cfg := makeCountryOwnerConfig(t, mock.sources(true), map[string][]string{
		"home":   {"NL"},
		"abroad": {"US"},
	})
	o.installConfig(ctx, cfg)
	if _, err := o.refreshGroupNow(ctx, "home"); err != nil {
		t.Fatalf("refresh home: %v", err)
	}
	if _, err := o.refreshGroupNow(ctx, "abroad"); err != nil {
		t.Fatalf("refresh abroad: %v", err)
	}

	// Close all 5 RIR servers to prove clear preserves shared inputs and update rebuilds offline.
	mock.srv.Close()

	// Clear "home" directly on worker via writeClearTombstone.
	gHome, _ := o.cfg.groupByName("home")
	if _, _, err := o.writeClearTombstone(ctx, gHome); err != nil {
		t.Fatalf("writeClearTombstone(home): %v", err)
	}
	if _, hasHomeDS := o.datasets["home"]; hasHomeDS {
		t.Fatal("home dataset must be removed after clear")
	}
	if !o.pointers["home"].Removed {
		t.Fatal("home pointer must be tombstoned after clear")
	}
	if _, hasAbroadDS := o.datasets["abroad"]; !hasAbroadDS {
		t.Fatal("abroad dataset must stay active after clearing home")
	}
	// All 5 RIR manifests and chunks MUST still exist in store.
	for _, reg := range irr.RegistryTokens() {
		if _, found, _ := store.StateGet(ctx, zefs.KeyAddressGroupRIRManifest.Key(reg)); !found {
			t.Fatalf("RIR manifest for %s was deleted on single-group clear", reg)
		}
		chunks, _ := store.StateList(ctx, rirChunkPrefixForRegistry(reg))
		if len(chunks) == 0 {
			t.Fatalf("RIR chunks for %s were deleted on single-group clear", reg)
		}
	}

	// Explicit update on "home" rebuilds cleanly from retained stored RIR inputs while offline!
	changed, err := o.refreshGroupNow(ctx, "home")
	if err != nil || changed != 1 {
		t.Fatalf("offline update(home) from retained RIR chunks = (%d, %v), want (1, nil)", changed, err)
	}
	if _, hasHomeDS := o.datasets["home"]; !hasHomeDS {
		t.Fatal("home dataset missing after rebuild from retained RIR chunks")
	}

	// Removing all country groups from config collects all RIR manifests & chunks per registry.
	o.installConfig(ctx, defaultOwnerConfig())
	for _, reg := range irr.RegistryTokens() {
		if _, found, _ := store.StateGet(ctx, zefs.KeyAddressGroupRIRManifest.Key(reg)); found {
			t.Fatalf("RIR manifest for %s should be GC'd after removing all country groups", reg)
		}
		chunks, _ := store.StateList(ctx, rirChunkPrefixForRegistry(reg))
		if len(chunks) != 0 {
			t.Fatalf("RIR chunks for %s should be GC'd after removing all country groups, left %v", reg, chunks)
		}
	}

	// Sanity check unused binary import isn't needed: verify generation counter is valid 4-byte uint32.
	genBytes, found, _ := store.StateGet(ctx, policygroup.GenerationKey())
	if !found || len(genBytes) != 4 || binary.BigEndian.Uint32(genBytes) == 0 {
		t.Fatalf("unexpected generation counter bytes: found=%v len=%d", found, len(genBytes))
	}
}

// TestStartupLoadStoredClearsPreLoadRIRSchedule proves that when startup runs
// installConfig before loadStored (matching absorbPendingConfig -> loadStored),
// fresh persisted RIR manifests are scheduled at fetchedAt + refreshInterval
// instead of due=now, preventing unnecessary offline fetches at boot.
//
// VALIDATES: AC-11 offline restart with persisted RIR state.
// PREVENTS: startup pre-load due=now entries surviving loadStored and failing
// against unreachable RIR servers on boot.
func TestStartupLoadStoredClearsPreLoadRIRSchedule(t *testing.T) {
	ctx := context.Background()
	fixtures := standardFiveRIRFixtures()
	mock := newRIRMockServer(t, fixtures)
	store := newMemStateStore()
	now := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)

	sources := mock.sources(true)
	cfg := makeCountryOwnerConfig(t, sources, map[string][]string{"home": {"NL"}})

	first := newOwner(store, &memNoticeSink{store: store}, nil, &stubBarrier{}, nil)
	first.clock = func() time.Time { return now }
	first.installConfig(ctx, cfg)
	if _, err := first.refreshGroupNow(ctx, "home"); err != nil {
		t.Fatalf("initial refreshGroupNow: %v", err)
	}

	// Shut down mock server before simulating a cold daemon restart 5 minutes later.
	mock.srv.Close()
	restartNow := now.Add(5 * time.Minute)
	restarted := newOwner(store, &memNoticeSink{store: store}, nil, &stubBarrier{}, nil)
	restarted.clock = func() time.Time { return restartNow }

	// Mirror real startup sequence: installConfig runs before loadStored.
	restarted.installConfig(ctx, cfg)
	restarted.loadStored(ctx)

	// No RIR unit should be due at restartNow (all five are fresh for 24h - 5m).
	for _, reg := range irr.RegistryTokens() {
		u := rirSchedUnit(reg)
		restarted.sched.mu.Lock()
		due, ok := restarted.sched.due[u]
		restarted.sched.mu.Unlock()
		if !ok {
			t.Fatalf("RIR %s missing from schedule after loadStored", reg)
		}
		if !due.After(restartNow) {
			t.Fatalf("RIR %s due=%s <= restartNow=%s; expected fresh stored schedule ahead of boot", reg, due, restartNow)
		}
	}
}

// TestGeoIPCredentialRedaction proves mirror credentials in system rir
// delegation-source URLs never leak through redactRIRFetchError or persisted
// rirManifest JSON.
//
// VALIDATES: Spec 7 Design §1 credential redaction boundary.
// PREVENTS: userinfo passwords or bearer tokens in RIR mirror URLs leaking into
// logs, show output, doctor findings, or persisted zefs manifests.
func TestGeoIPCredentialRedaction(t *testing.T) {
	ctx := context.Background()
	const secret = "s3cr3t-rir-tok"
	rawURL := "https://mirroruser:" + secret + "@127.0.0.1:4443/ripencc"
	spec := rirSourceSpec{Registry: "ripencc", URL: rawURL, VerifyMD5: true, SourceAddress: network.SourceAddressAuto()}

	rawErr := &url.Error{Op: "Get", URL: rawURL, Err: errors.New("connection refused")}
	wrapped := redactRIRFetchError(spec, rawErr)
	if strings.Contains(wrapped.Error(), secret) {
		t.Fatalf("redactRIRFetchError leaked secret credential: %q", wrapped.Error())
	}
	if strings.Contains(wrapped.Error(), "\n") {
		t.Fatalf("redactRIRFetchError produced multi-line error: %q", wrapped.Error())
	}

	store := newMemStateStore()
	rs := newRIRStore(store, nil)
	body := standardFiveRIRFixtures()["ripencc"]
	parsed, err := parseRIRDelegatedFile("ripencc", []byte(body))
	if err != nil {
		t.Fatalf("parseRIRDelegatedFile: %v", err)
	}
	now := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	if err := rs.storeFile(ctx, "ripencc", spec, []byte(body), parsed, now); err != nil {
		t.Fatalf("storeFile: %v", err)
	}
	rawManifest, found, err := store.StateGet(ctx, zefs.KeyAddressGroupRIRManifest.Key("ripencc"))
	if err != nil || !found {
		t.Fatalf("manifest missing after storeFile: found=%v err=%v", found, err)
	}
	if strings.Contains(string(rawManifest), secret) {
		t.Fatalf("persisted rirManifest leaked plaintext credential: %s", string(rawManifest))
	}
	if !rs.registryReady("ripencc", spec) {
		t.Fatal("registryReady returned false for matching hashed source digest")
	}
}

// TestGeoIPAmbiguousRefusesDownloadAndRecoversFromCorruptManifest proves:
//  1. While an ambiguous manifest write cannot be reconciled due to transient
//     store read errors, refreshRIRRegistry refuses to start a new HTTP download.
//  2. When reconciliation observes confirmed on-disk manifest corruption, it
//     keeps publication suspended but clears ambiguous pinning so the next valid
//     fetch overwrites the corrupt manifest and restores publication cleanly.
//  3. Resuming a cleared sole country group when 1 RIR fails still re-arms the
//     4 fresh RIR units in the schedule.
//
// VALIDATES: AC-11 ambiguous-write recovery, corrupt-manifest recovery, and schedule integrity.
// PREVENTS: downloading 64 MiB while GC is blocked, permanent corruption wedges,
// or dropping fresh RIR schedules on early error returns.
func TestGeoIPAmbiguousRefusesDownloadAndRecoversFromCorruptManifest(t *testing.T) {
	ctx := context.Background()
	fixtures := standardFiveRIRFixtures()
	var reqCount int
	var reqMu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqMu.Lock()
		reqCount++
		reqMu.Unlock()
		path := strings.TrimPrefix(r.URL.Path, "/")
		if reg, ok := strings.CutSuffix(path, ".md5"); ok {
			_, _ = w.Write([]byte(bsdMD5Line(reg, fixtures[reg])))
			return
		}
		_, _ = w.Write([]byte(fixtures[path]))
	}))
	t.Cleanup(srv.Close)

	sources := make(map[string]rirSourceSpec, 5)
	for _, reg := range irr.RegistryTokens() {
		sources[reg] = rirSourceSpec{Registry: reg, URL: srv.URL + "/" + reg, VerifyMD5: true, SourceAddress: network.SourceAddressAuto(), SourceRaw: "auto"}
	}

	store := newFaultStateStore()
	o := newOwner(store, &memNoticeSink{store: store.memStateStore}, nil, &stubBarrier{}, nil)
	now := time.Date(2026, 12, 15, 16, 30, 0, 0, time.UTC)
	o.clock = func() time.Time { return now }

	cfg := makeCountryOwnerConfig(t, sources, map[string][]string{"home": {"NL"}})
	o.installConfig(ctx, cfg)
	if _, err := o.refreshGroupNow(ctx, "home"); err != nil {
		t.Fatalf("initial refreshGroupNow: %v", err)
	}

	// 1. Trigger ambiguous manifest write, then inject transient StateGet error on manifest.
	manifestKey := zefs.KeyAddressGroupRIRManifest.Key("ripencc")
	store.mu.Lock()
	store.failPut[manifestKey] = errors.New("simulated manifest put timeout")
	store.mu.Unlock()
	if _, err := o.refreshRIRRegistry(ctx, "ripencc"); err == nil {
		t.Fatal("expected error on ambiguous manifest put")
	}
	store.mu.Lock()
	delete(store.failPut, manifestKey)
	store.failGet[manifestKey] = errors.New("transient store read failure")
	store.mu.Unlock()

	reqMu.Lock()
	beforeReqs := reqCount
	reqMu.Unlock()
	if _, err := o.refreshRIRRegistry(ctx, "ripencc"); err == nil {
		t.Fatal("expected error while ambiguous manifest cannot be read")
	}
	reqMu.Lock()
	afterReqs := reqCount
	reqMu.Unlock()
	if afterReqs != beforeReqs {
		t.Fatalf("refreshRIRRegistry issued %d HTTP requests while unreconciled ambiguous; want 0", afterReqs-beforeReqs)
	}

	// 2. Replace transient store read error with confirmed corrupt manifest bytes.
	store.mu.Lock()
	delete(store.failGet, manifestKey)
	store.data[manifestKey] = []byte("{not-valid-json")
	store.mu.Unlock()

	// Next refreshRIRRegistry reconciles (sees corruption -> clears ambiguous), then fetches & overwrites cleanly!
	if changed, err := o.refreshRIRRegistry(ctx, "ripencc"); err != nil || !changed {
		t.Fatalf("expected valid fetch to recover corrupt manifest, got changed=%v err=%v", changed, err)
	}
	if !o.rir.registryReady("ripencc", sources["ripencc"]) {
		t.Fatal("ripencc should be ready after valid fetch overwrote corrupt manifest")
	}

	// 3. Clear sole country group, break one RIR manifest+source, run refreshGroupNow -> 4 fresh RIRs still scheduled!
	gHome, _ := o.cfg.groupByName("home")
	if _, _, err := o.writeClearTombstone(ctx, gHome); err != nil {
		t.Fatalf("writeClearTombstone: %v", err)
	}
	o.rir.regState("apnic").hasData = false
	o.rir.regState("apnic").parsed = nil
	store.mu.Lock()
	store.failPut[zefs.KeyAddressGroupRIRManifest.Key("apnic")] = errors.New("apnic store down")
	store.mu.Unlock()

	if _, err := o.refreshGroupNow(ctx, "home"); err == nil {
		t.Fatal("expected refreshGroupNow to fail when apnic cannot store")
	}
	for _, reg := range []string{"afrinic", "arin", "lacnic", "ripencc"} {
		o.sched.mu.Lock()
		_, scheduled := o.sched.due[rirSchedUnit(reg)]
		o.sched.mu.Unlock()
		if !scheduled {
			t.Fatalf("fresh RIR %s missing from schedule after early return in refreshCountryGroupNow", reg)
		}
	}
}
