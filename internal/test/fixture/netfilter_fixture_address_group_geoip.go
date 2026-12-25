// Design: docs/architecture/address-group-owner.md -- functional test drivers for country (GeoIP) address groups, interval-level inversion, RIR refresh, restart, and clear.
// Related: register_address_group_geoip.go -- registers every driver defined here.
// Related: netfilter_fixture_address_group_url_server.go -- shared HTTP publisher and isolated daemon helpers.
// Related: netfilter_fixture_address_group.go -- shared address-group constants and nftables helpers.

package fixture

import (
	"context"
	"crypto/md5" //nolint:gosec // test fixture generator for RIR Statistics Exchange Format Section 7 .md5 files
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The registries the scenario publishes a delegation file for: every registry an
// operator can name a source for.
// enumeration: yang ze-system-conf/system/rir/delegation-source/registry
const (
	geoipRegAFRINIC = "afrinic"
	geoipRegAPNIC   = "apnic"
	geoipRegARIN    = "arin"
	geoipRegLACNIC  = "lacnic"
	geoipRegRIPENCC = "ripencc"
)

const (
	geoipGroupHome    = "home"
	geoipGroupAbroad  = "abroad"
	geoipGroupHomeInv = "home-inv"

	geoipTableSD     = "fw_geoip_sd"
	geoipTableEdgeA  = "edge_a"
	geoipTableEdgeB  = "edge_b"
	geoipTableHome   = "fw_geoip_home"
	geoipTableAbroad = "fw_geoip_abroad"

	geoipLocalAFRINICFile = "delegated-afrinic-extended-latest"
	geoipRIRImportSubdir  = "rir-import"

	geoipNLPrefixV4        = "198.51.100.0/24"
	geoipNLFreshPrefixV4   = "198.51.105.0/24"
	geoipNLAfrinicPrefix31 = "198.51.101.0/31"
	geoipNLAfrinicPrefix32 = "198.51.101.2/32"
	geoipRIPEAvailableRow  = "ripencc||ipv4|198.18.2.0|256|20200101|available"
	geoipNLPrefixV6        = "2001:db8:1::/48"
	geoipUSPrefixV4        = "203.0.113.0/24"
	geoipUSPrefixV6        = "2001:db8:2::/48"

	geoipSourceCountry       = "country"
	geoipDoctorFetchFailed   = "doctor-address-group-fetch-failed"
	geoipNFTFlagsInterval    = "flags interval"
	geoipInvertIPv6BlockCnt  = 256
	geoipInvertIPv6MaxElems  = geoipInvertIPv6BlockCnt + 1
	geoipFileDateInitial     = "20261214"
	geoipFileDateUpdated     = "20261215"
	geoipRIRVersion2         = "2"
	geoipRIRVersion23        = "2.3"
	geoipElementsPrefix      = "elements = {"
	geoipShowDoctorCmd       = "show doctor"
	geoipKeepingLastGoodHint = "keeping last good data"
)

// The record types of a delegation file row, its third field (RIR Statistics
// Exchange Format, the record format).
const (
	geoipRIRTypeASN  = "asn"
	geoipRIRTypeIPv4 = "ipv4"
	geoipRIRTypeIPv6 = "ipv6"
)

// geoipShowRIRRow mirrors showRIRRow returned inside `show policy address-group | json`.
type geoipShowRIRRow struct {
	Registry  string `json:"registry"`
	Source    string `json:"source"`
	FetchedAt string `json:"fetched-at"`
	FileDate  string `json:"file-date"`
	Records   int    `json:"records"`
	LastError string `json:"last-error"`
}

// geoipShowRow mirrors showGroupRow returned by `show policy address-group | json`.
type geoipShowRow struct {
	Name        string            `json:"name"`
	Source      string            `json:"source"`
	Countries   []string          `json:"country"`
	MembersIPv4 int               `json:"members-ipv4"`
	MembersIPv6 int               `json:"members-ipv6"`
	FetchedAt   string            `json:"fetched-at"`
	LastOutcome string            `json:"last-outcome"`
	Registries  []geoipShowRIRRow `json:"registries"`
}

type geoipShowEnvelope struct {
	Groups []geoipShowRow `json:"groups"`
}

// geoipRIRSourceCfg describes one system rir delegation-source entry written by a fixture.
type geoipRIRSourceCfg struct {
	registry  string
	url       string
	file      string
	setMD5    bool
	verifyMD5 bool
}

// geoipSourceDestination proves AC-1 end-to-end: five local HTTP RIR feeds
// (carrying EU, AP, UK, blank-cc, and non-power-of-two IPv4 rows alongside
// NL and US allocations) populate two distinct per-side country address groups
// (`@home` for NL and `@abroad` for US) referenced in one firewall inet term,
// lowering to four separate kernel nftables sets (`pg4_home`, `pg6_home`,
// `pg4_abroad`, `pg6_abroad`) with no cross-side contamination.
func geoipSourceDestination(ctx context.Context, args []string) error {
	sshPort, err := parseSSHPortArg(args, 0, "usage: firewall/geoip-source-destination <ssh-port>")
	if err != nil {
		return err
	}
	pub := newAddressGroupHTTPPublisher()
	defer pub.close()

	publishGeoIPFeed(pub, geoipRegRIPENCC, buildGeoIPRIRFile(geoipRegRIPENCC, geoipRIRVersion23, "2026121501", geoipFileDateUpdated, []string{
		"ripencc|NL|asn|64512|1|20200101|allocated|opaque-nl-asn",
		"ripencc|NL|ipv4|198.51.100.0|192|20200101|allocated|opaque-nl-1",
		"ripencc|NL|ipv4|198.51.100.192|64|20200101|assigned",
		"ripencc|NL|ipv6|2001:db8:1::|48|20200101|allocated|opaque-nl-v6",
		"ripencc|EU|ipv4|198.18.0.0|256|20200101|allocated|opaque-eu",
		"ripencc|UK|ipv4|198.18.1.0|256|20200101|allocated|opaque-uk",
		geoipRIPEAvailableRow,
	}), true, true)
	publishGeoIPFeed(pub, geoipRegARIN, buildGeoIPRIRFile(geoipRegARIN, geoipRIRVersion2, "2026121502", geoipFileDateUpdated, []string{
		"arin|US|ipv4|203.0.113.0|256|20200101|allocated|opaque-us-v4",
		"arin|US|ipv6|2001:db8:2::|48|20200101|allocated|opaque-us-v6",
		"arin||ipv4|203.0.114.0|256|20200101|reserved",
	}), true, false)
	publishGeoIPBaselinePeers(pub, geoipFileDateUpdated, true)

	var cfg textbuf.Buffer
	cfg.Str(geoipSystemAndSSHConfig(sshPort, geoipHTTPMirrorSources(pub)))
	cfg.Str("policy {\n")
	cfg.Str("\taddress-group ").Str(geoipGroupHome).Str(" { country [ NL ]; }\n")
	cfg.Str("\taddress-group ").Str(geoipGroupAbroad).Str(" { country [ US ]; }\n")
	cfg.Str("}\n")
	cfg.Str("firewall {\n\tbackend kernel;\n\ttable ").Str(geoipTableSD).Str(" {\n")
	cfg.Str("\t\tfamily inet;\n\t\tchain forward {\n")
	cfg.Str("\t\t\ttype filter;\n\t\t\thook forward;\n\t\t\tpriority 0;\n\t\t\tpolicy accept;\n")
	cfg.Str("\t\t\tterm drop-home-to-abroad {\n\t\t\t\twhen {\n")
	cfg.Str("\t\t\t\t\tsource-address @").Str(geoipGroupHome).Str(";\n")
	cfg.Str("\t\t\t\t\tdestination-address @").Str(geoipGroupAbroad).Str(";\n")
	cfg.Str("\t\t\t\t}\n\t\t\t\tthen { drop; }\n\t\t\t}\n\t\t}\n\t}\n}\n")

	workDir, err := filepath.Abs("geoip-source-destination")
	if err != nil {
		return err
	}
	d, err := startAddressGroupURLDaemon(ctx, workDir, "geoip-sd.conf", cfg.String(), sshPort, nil)
	if err != nil {
		return err
	}
	defer d.stop()

	homeV4, homeV6 := policygroup.SetNames(geoipGroupHome)
	abroadV4, abroadV6 := policygroup.SetNames(geoipGroupAbroad)

	tableOut, err := waitGeoIPTableTokens(ctx, d, geoipTableSD, []string{homeV4, homeV6, abroadV4, abroadV6})
	if err != nil {
		return err
	}
	if err := assertGeoIPGroupExact(ctx, geoipTableSD, geoipGroupHome, []string{geoipNLPrefixV4}, []string{geoipNLPrefixV6}); err != nil {
		return err
	}
	if err := assertGeoIPGroupExact(ctx, geoipTableSD, geoipGroupAbroad, []string{geoipUSPrefixV4}, []string{geoipUSPrefixV6}); err != nil {
		return err
	}
	wantMatches := []string{
		"ip saddr @" + homeV4,
		"ip daddr @" + abroadV4,
		"ip6 saddr @" + homeV6,
		"ip6 daddr @" + abroadV6,
	}
	if err := assertGeoIPTableMatches(geoipTableSD, tableOut, wantMatches); err != nil {
		return err
	}

	var out textbuf.Buffer
	out.Str(tableOut).Byte('\n')
	out.Str("OK: geoip-source-destination verified distinct ").Str(homeV4).Str(", ").Str(homeV6).
		Str(", ").Str(abroadV4).Str(", and ").Str(abroadV6).Str(" sets\n")
	return out.StdOut()
}

// geoipInvert proves AC-2, AC-3, and AC-4 end-to-end: an inverted country
// address group (`country [ NL ]; invert yes;`) with adjacent IPv4 ranges, a
// non-power-of-two IPv4 range, and 256 disjoint IPv6 /48 blocks shares one set
// per family across two rules in `edge_a`, receives its own sets in `edge_b`,
// carries `flags interval`, holds the exact complemented IPv4 intervals, and
// keeps the IPv6 complement compact at <= N+1 intervals in the kernel.
func geoipInvert(ctx context.Context, args []string) error {
	sshPort, err := parseSSHPortArg(args, 0, "usage: firewall/geoip-invert <ssh-port>")
	if err != nil {
		return err
	}
	pub := newAddressGroupHTTPPublisher()
	defer pub.close()

	ripeRows := make([]string, 0, geoipInvertIPv6BlockCnt+4)
	ripeRows = append(ripeRows,
		"ripencc|NL|ipv4|198.51.100.0|128|20200101|allocated",
		"ripencc|NL|ipv4|198.51.100.128|128|20200101|allocated",
		"ripencc|NL|ipv4|198.51.102.0|768|20200101|assigned",
		"ripencc|EU|ipv4|198.18.0.0|256|20200101|allocated",
	)
	for i := range geoipInvertIPv6BlockCnt {
		hextet := uint16(i * 2) //nolint:gosec // i < 256 so i*2 fits in uint16
		var row textbuf.Buffer
		row.Str("ripencc|NL|ipv6|2001:db8:").Hex([]byte{byte(hextet >> 8), byte(hextet)}).Str("::|48|20200101|allocated")
		ripeRows = append(ripeRows, row.String())
	}

	publishGeoIPFeed(pub, geoipRegRIPENCC, buildGeoIPRIRFile(geoipRegRIPENCC, geoipRIRVersion23, "2026121511", geoipFileDateUpdated, ripeRows), true, true)
	publishGeoIPFeed(pub, geoipRegARIN, buildGeoIPRIRFile(geoipRegARIN, geoipRIRVersion2, "2026121512", geoipFileDateUpdated, []string{
		"arin|US|ipv4|203.0.113.0|256|20200101|allocated",
		"arin|US|ipv6|2001:db8:ffff::|48|20200101|allocated",
	}), true, false)
	publishGeoIPBaselinePeers(pub, geoipFileDateUpdated, true)

	var cfg textbuf.Buffer
	cfg.Str(geoipSystemAndSSHConfig(sshPort, geoipHTTPMirrorSources(pub)))
	cfg.Str("policy {\n\taddress-group ").Str(geoipGroupHomeInv).Str(" {\n\t\tcountry [ NL ];\n\t\tinvert yes;\n\t}\n}\n")
	cfg.Str("firewall {\n\tbackend kernel;\n")
	cfg.Str("\ttable ").Str(geoipTableEdgeA).Str(" {\n\t\tfamily inet;\n\t\tchain forward {\n")
	cfg.Str("\t\t\ttype filter;\n\t\t\thook forward;\n\t\t\tpriority 0;\n\t\t\tpolicy accept;\n")
	cfg.Str("\t\t\tterm drop-src-inv { when { source-address @").Str(geoipGroupHomeInv).Str("; } then { drop; } }\n")
	cfg.Str("\t\t\tterm allow-dst-inv { when { destination-address @").Str(geoipGroupHomeInv).Str("; } then { accept; } }\n")
	cfg.Str("\t\t}\n\t}\n")
	cfg.Str("\ttable ").Str(geoipTableEdgeB).Str(" {\n\t\tfamily inet;\n\t\tchain forward {\n")
	cfg.Str("\t\t\ttype filter;\n\t\t\thook forward;\n\t\t\tpriority 10;\n\t\t\tpolicy accept;\n")
	cfg.Str("\t\t\tterm drop-edge-b { when { source-address @").Str(geoipGroupHomeInv).Str("; } then { drop; } }\n")
	cfg.Str("\t\t}\n\t}\n}\n")

	workDir, err := filepath.Abs("geoip-invert")
	if err != nil {
		return err
	}
	d, err := startAddressGroupURLDaemon(ctx, workDir, "geoip-invert.conf", cfg.String(), sshPort, nil)
	if err != nil {
		return err
	}
	defer d.stop()

	v4Set, v6Set := policygroup.SetNames(geoipGroupHomeInv)
	tableA, err := waitGeoIPTableTokens(ctx, d, geoipTableEdgeA, []string{v4Set, v6Set})
	if err != nil {
		return err
	}
	tableB, err := waitGeoIPTableTokens(ctx, d, geoipTableEdgeB, []string{v4Set, v6Set})
	if err != nil {
		return err
	}

	if err := assertGeoIPTableSetCount(geoipTableEdgeA, tableA, v4Set, v6Set); err != nil {
		return err
	}
	if err := assertGeoIPTableMatches(geoipTableEdgeA, tableA, []string{
		"ip saddr @" + v4Set,
		"ip daddr @" + v4Set,
		"ip6 saddr @" + v6Set,
		"ip6 daddr @" + v6Set,
	}); err != nil {
		return err
	}
	if err := assertGeoIPTableSetCount(geoipTableEdgeB, tableB, v4Set, v6Set); err != nil {
		return err
	}
	if err := assertGeoIPTableMatches(geoipTableEdgeB, tableB, []string{
		"ip saddr @" + v4Set,
		"ip6 saddr @" + v6Set,
	}); err != nil {
		return err
	}

	v4CountA, v6CountA, err := verifyInvertedSetsInTable(ctx, geoipTableEdgeA, v4Set, v6Set)
	if err != nil {
		return err
	}
	if _, _, err := verifyInvertedSetsInTable(ctx, geoipTableEdgeB, v4Set, v6Set); err != nil {
		return err
	}

	var out textbuf.Buffer
	out.Str("table ").Str(geoipTableEdgeA).Str(" sets=").Str(v4Set).Str(",").Str(v6Set).
		Str(" ").Str(geoipNFTFlagsInterval).Str(" v4_intervals=").Int(int64(v4CountA)).
		Str(" v6_intervals=").Int(int64(v6CountA)).Byte('\n')
	out.Str("table ").Str(geoipTableEdgeB).Str(" sets=").Str(v4Set).Str(",").Str(v6Set).
		Str(" ").Str(geoipNFTFlagsInterval).Byte('\n')
	out.Str("OK: geoip-invert verified shared sets, separate tables, exact IPv4 complement, and compact IPv6 complement (").
		Int(int64(v6CountA)).Str(" <= ").Int(geoipInvertIPv6MaxElems).Str(" intervals)\n")
	return out.StdOut()
}

func verifyInvertedSetsInTable(ctx context.Context, table, v4Set, v6Set string) (v4Count, v6Count int, err error) {
	v4Out, err := geoipReadNFTSet(ctx, table, v4Set)
	if err != nil {
		return 0, 0, err
	}
	if !strings.Contains(v4Out, geoipNFTFlagsInterval) {
		return 0, 0, errors.New(table + " " + v4Set + " missing flags interval:\n" + v4Out)
	}
	v4Elems, err := parseNFTSetElements(v4Out)
	if err != nil {
		return 0, 0, err
	}
	wantV4 := []policygroup.AddrInterval{
		{Lo: netip.MustParseAddr("0.0.0.0"), Hi: netip.MustParseAddr("198.51.99.255")},
		{Lo: netip.MustParseAddr("198.51.101.0"), Hi: netip.MustParseAddr("198.51.101.255")},
		{Lo: netip.MustParseAddr("198.51.105.0"), Hi: netip.MustParseAddr("255.255.255.255")},
	}
	mergedV4 := policygroup.MergeIntervals(v4Elems)
	if !slices.Equal(mergedV4, wantV4) {
		var tb textbuf.Buffer
		tb.Str(table).Byte(' ').Str(v4Set).Str(" complemented IPv4 intervals did not match expected complement:\n").Str(v4Out)
		return 0, 0, errors.New(tb.String())
	}
	for _, excluded := range []string{
		"198.51.100.0", "198.51.100.127", "198.51.100.128", "198.51.100.255",
		"198.51.102.0", "198.51.103.42", "198.51.104.255",
	} {
		if policygroup.IntervalsContain(mergedV4, netip.MustParseAddr(excluded)) {
			return 0, 0, errors.New(table + " " + v4Set + " unexpectedly matched excluded NL IPv4 " + excluded)
		}
	}
	for _, included := range []string{"192.0.2.1", "198.51.99.255", "198.51.101.1", "198.51.105.0"} {
		if !policygroup.IntervalsContain(mergedV4, netip.MustParseAddr(included)) {
			return 0, 0, errors.New(table + " " + v4Set + " failed to match non-NL IPv4 " + included)
		}
	}

	v6Out, err := geoipReadNFTSet(ctx, table, v6Set)
	if err != nil {
		return 0, 0, err
	}
	if !strings.Contains(v6Out, geoipNFTFlagsInterval) {
		return 0, 0, errors.New(table + " " + v6Set + " missing flags interval:\n" + v6Out)
	}
	v6Elems, err := parseNFTSetElements(v6Out)
	if err != nil {
		return 0, 0, err
	}
	if len(v6Elems) > geoipInvertIPv6MaxElems {
		var tb textbuf.Buffer
		tb.Str(table).Byte(' ').Str(v6Set).Str(" IPv6 complement blew up to ").
			Int(int64(len(v6Elems))).Str(" elements, want <= ").Int(geoipInvertIPv6MaxElems)
		return 0, 0, errors.New(tb.String())
	}
	if len(v6Elems) == 0 {
		return 0, 0, errors.New(table + " " + v6Set + " IPv6 complement was empty")
	}
	mergedV6 := policygroup.MergeIntervals(v6Elems)
	for _, excluded := range []string{"2001:db8:0::1", "2001:db8:2::1", "2001:db8:1fe::1"} {
		if policygroup.IntervalsContain(mergedV6, netip.MustParseAddr(excluded)) {
			return 0, 0, errors.New(table + " " + v6Set + " unexpectedly matched excluded NL IPv6 " + excluded)
		}
	}
	for _, included := range []string{"::1", "2001:db8:1::1", "2001:db8:1ff::1", "2001:db9::1"} {
		if !policygroup.IntervalsContain(mergedV6, netip.MustParseAddr(included)) {
			return 0, 0, errors.New(table + " " + v6Set + " failed to match non-NL IPv6 " + included)
		}
	}
	return len(v4Elems), len(v6Elems), nil
}

// geoipRefresh proves AC-5, AC-6, and AC-9..AC-12 end-to-end across local file
// import, verify-md5 false, 1-of-5 RIR bad-MD5 failure keeping last-good data
// while picking up healthy updates and surfacing doctor/show diagnostics,
// offline restart from persisted chunks, and single-group clear/rebuild
// preserving shared RIR chunks.
func geoipRefresh(ctx context.Context, args []string) error {
	sshPort, err := parseSSHPortArg(args, 0, "usage: plugin/geoip-refresh <ssh-port>")
	if err != nil {
		return err
	}
	workDir, err := filepath.Abs("geoip-refresh")
	if err != nil {
		return err
	}
	if err := seedLocalAFRINICFile(workDir); err != nil {
		return err
	}

	pub := newAddressGroupHTTPPublisher()
	pubClosed := false
	defer func() {
		if !pubClosed {
			pub.close()
		}
	}()

	seedRefreshHTTPFeeds(pub)
	cfg := geoipRefreshConfig(sshPort, pub)

	first, err := startAddressGroupURLDaemon(ctx, workDir, "geoip-refresh.conf", cfg, sshPort, nil)
	if err != nil {
		return err
	}
	firstStopped := false
	defer func() {
		if !firstStopped {
			first.stop()
		}
	}()

	wantHomeInit := []string{geoipNLPrefixV4, geoipNLAfrinicPrefix31, geoipNLAfrinicPrefix32}
	if err := waitGeoIPGroupSets(ctx, first, geoipTableHome, geoipGroupHome, wantHomeInit, []string{geoipNLPrefixV6}); err != nil {
		return err
	}
	if err := waitGeoIPGroupSets(ctx, first, geoipTableAbroad, geoipGroupAbroad, []string{geoipUSPrefixV4}, []string{geoipUSPrefixV6}); err != nil {
		return err
	}

	rawInitialShow, err := verifyGeoIPInitialShow(ctx, first)
	if err != nil {
		return err
	}
	rawDoctorFail, err := exercisePartialRIRFailure(ctx, first, pub)
	if err != nil {
		return err
	}

	first.stop()
	firstStopped = true
	if err := agWaitTableAbsent(ctx, geoipTableHome); err != nil {
		return err
	}
	if err := agWaitTableAbsent(ctx, geoipTableAbroad); err != nil {
		return err
	}

	// Stop all HTTP mirrors so the restart and post-clear rebuild must rely on persisted RIR chunks.
	pub.close()
	pubClosed = true

	second, err := startAddressGroupURLDaemon(ctx, workDir, "geoip-refresh.conf", cfg, sshPort, nil)
	if err != nil {
		return err
	}
	defer second.stop()

	wantHomeAfter := []string{geoipNLPrefixV4, geoipNLFreshPrefixV4, geoipNLAfrinicPrefix31, geoipNLAfrinicPrefix32}
	if err := waitGeoIPGroupSets(ctx, second, geoipTableHome, geoipGroupHome, wantHomeAfter, []string{geoipNLPrefixV6}); err != nil {
		return err
	}
	if err := waitGeoIPGroupSets(ctx, second, geoipTableAbroad, geoipGroupAbroad, []string{geoipUSPrefixV4}, []string{geoipUSPrefixV6}); err != nil {
		return err
	}

	clearOut, err := second.cli(ctx, agClearGroupCmd+geoipGroupHome+addressGroupJSONPipe)
	if err != nil {
		return err
	}
	if !strings.Contains(clearOut, "cleared") {
		return errors.New("clear policy address-group home did not report cleared: " + clearOut)
	}
	if !strings.Contains(clearOut, "confirmed") {
		return errors.New("clear policy address-group home did not report confirmed: " + clearOut)
	}
	if err := agWaitTableAbsent(ctx, geoipTableHome); err != nil {
		return err
	}
	if err := assertGeoIPGroupExact(ctx, geoipTableAbroad, geoipGroupAbroad, []string{geoipUSPrefixV4}, []string{geoipUSPrefixV6}); err != nil {
		return err
	}

	// Rebuild home from persisted shared RIR chunks while HTTP mirrors remain stopped.
	if _, err := second.cli(ctx, agUpdateGroupCmd+geoipGroupHome+addressGroupJSONPipe); err != nil {
		return err
	}
	if err := waitGeoIPGroupSets(ctx, second, geoipTableHome, geoipGroupHome, wantHomeAfter, []string{geoipNLPrefixV6}); err != nil {
		return err
	}

	var out textbuf.Buffer
	out.Str(rawInitialShow).Byte('\n').Str(rawDoctorFail).Byte('\n')
	out.Str("OK: geoip-refresh verified local file import, verify-md5 false, partial RIR failure, offline restart, and clear/rebuild\n")
	return out.StdOut()
}

func seedLocalAFRINICFile(workDir string) error {
	importDir := filepath.Join(workDir, geoipRIRImportSubdir)
	if err := os.MkdirAll(importDir, 0o750); err != nil {
		return err
	}
	body := buildGeoIPRIRFile(geoipRegAFRINIC, geoipRIRVersion23, "2026121401", geoipFileDateInitial, []string{
		"afrinic|ZA|ipv4|196.25.1.0|256|20200101|allocated",
		"afrinic||ipv4|196.25.2.0|256|20200101|reserved",
		"afrinic|NL|ipv4|198.51.101.0|3|20200101|assigned|opaque-afr-nl",
	})
	if err := os.WriteFile(filepath.Join(importDir, geoipLocalAFRINICFile), []byte(body), 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(importDir, geoipLocalAFRINICFile+".md5"), []byte(geoipMD5Line(geoipLocalAFRINICFile, body, true)), 0o600)
}

func seedRefreshHTTPFeeds(pub *addressGroupURLPublisher) {
	publishGeoIPBaselinePeers(pub, geoipFileDateInitial, false)
	publishGeoIPFeed(pub, geoipRegRIPENCC, buildGeoIPRIRFile(geoipRegRIPENCC, geoipRIRVersion23, "2026121403", geoipFileDateInitial, []string{
		"ripencc|NL|asn|64512|1|20200101|allocated",
		"ripencc|NL|ipv4|198.51.100.0|256|20200101|allocated|opaque-nl-1",
		"ripencc|NL|ipv6|2001:db8:1::|48|20200101|allocated",
		"ripencc|EU|ipv4|198.18.0.0|256|20200101|allocated",
		"ripencc|UK|ipv4|198.18.1.0|256|20200101|allocated",
		geoipRIPEAvailableRow,
	}), true, true)
	publishGeoIPFeed(pub, geoipRegARIN, buildGeoIPRIRFile(geoipRegARIN, geoipRIRVersion2, "2026121404", geoipFileDateInitial, []string{
		"arin|US|ipv4|203.0.113.0|256|20200101|allocated|opaque-us-1",
		"arin|US|ipv6|2001:db8:2::|48|20200101|allocated",
	}), true, false)
}

func publishGeoIPBaselinePeers(pub *addressGroupURLPublisher, fileDate string, includeAPNICMD5 bool) {
	publishGeoIPFeed(pub, geoipRegAPNIC, buildGeoIPRIRFile(geoipRegAPNIC, geoipRIRVersion23, fileDate+"03", fileDate, []string{
		"apnic|AP|ipv4|198.19.0.0|256|20200101|assigned",
		"apnic|JP|ipv4|192.0.2.0|3|20200101|allocated",
		"apnic|JP|ipv6|2001:db8:3::|48|20200101|allocated",
	}), includeAPNICMD5, true)
	publishGeoIPFeed(pub, geoipRegAFRINIC, buildGeoIPRIRFile(geoipRegAFRINIC, geoipRIRVersion23, fileDate+"04", fileDate, []string{
		"afrinic|ZA|ipv4|196.25.1.0|256|20200101|allocated",
		"afrinic||ipv4|196.25.2.0|256|20200101|reserved",
	}), true, true)
	publishGeoIPFeed(pub, geoipRegLACNIC, buildGeoIPRIRFile(geoipRegLACNIC, geoipRIRVersion23, fileDate+"05", fileDate, []string{
		"lacnic|BR|ipv4|200.0.1.0|256|20200101|allocated",
		"lacnic|BR|ipv6|2001:db8:4::|48|20200101|allocated",
	}), true, false)
}

func geoipRefreshConfig(sshPort string, pub *addressGroupURLPublisher) string {
	sources := []geoipRIRSourceCfg{
		{registry: geoipRegAFRINIC, file: geoipLocalAFRINICFile, setMD5: true, verifyMD5: true},
		{registry: geoipRegAPNIC, url: pub.url("/" + geoipRegAPNIC), setMD5: true, verifyMD5: false},
		{registry: geoipRegARIN, url: pub.url("/" + geoipRegARIN), setMD5: true, verifyMD5: true},
		{registry: geoipRegLACNIC, url: pub.url("/" + geoipRegLACNIC), setMD5: true, verifyMD5: true},
		{registry: geoipRegRIPENCC, url: pub.url("/" + geoipRegRIPENCC), setMD5: true, verifyMD5: true},
	}
	var cfg textbuf.Buffer
	cfg.Str(geoipSystemAndSSHConfig(sshPort, sources))
	cfg.Str("policy {\n")
	cfg.Str("\taddress-group ").Str(geoipGroupHome).Str(" { country [ NL ]; }\n")
	cfg.Str("\taddress-group ").Str(geoipGroupAbroad).Str(" { country [ US ]; }\n")
	cfg.Str("}\n")
	cfg.Str("firewall {\n\tbackend kernel;\n")
	cfg.Str("\ttable ").Str(geoipTableHome).Str(" {\n\t\tfamily inet;\n\t\tchain input {\n")
	cfg.Str("\t\t\ttype filter;\n\t\t\thook input;\n\t\t\tpriority 0;\n\t\t\tpolicy accept;\n")
	cfg.Str("\t\t\tterm drop-home { when { source-address @").Str(geoipGroupHome).Str("; } then { drop; } }\n")
	cfg.Str("\t\t}\n\t}\n")
	cfg.Str("\ttable ").Str(geoipTableAbroad).Str(" {\n\t\tfamily inet;\n\t\tchain input {\n")
	cfg.Str("\t\t\ttype filter;\n\t\t\thook input;\n\t\t\tpriority 1;\n\t\t\tpolicy accept;\n")
	cfg.Str("\t\t\tterm drop-abroad { when { source-address @").Str(geoipGroupAbroad).Str("; } then { drop; } }\n")
	cfg.Str("\t\t}\n\t}\n}\n")
	return cfg.String()
}

func verifyGeoIPInitialShow(ctx context.Context, d *addressGroupURLDaemon) (string, error) {
	rows, rawShow, err := geoipShowGroups(ctx, d, "")
	if err != nil {
		return "", err
	}
	if len(rows) != 2 {
		var tb textbuf.Buffer
		tb.Str("expected 2 country rows in show policy address-group, got ").Int(int64(len(rows))).Str(": ").Str(rawShow)
		return "", errors.New(tb.String())
	}
	var homeRow *geoipShowRow
	for i := range rows {
		r := &rows[i]
		if r.Source != geoipSourceCountry {
			return "", errors.New("expected source country for " + r.Name + ", got " + r.Source)
		}
		if r.Name == geoipGroupHome {
			homeRow = r
		}
	}
	if homeRow == nil {
		return "", errors.New("show policy address-group missing home row: " + rawShow)
	}
	if homeRow.MembersIPv4 != 3 {
		var tb textbuf.Buffer
		tb.Str("expected home members-ipv4=3 (256 + exact cover of 3), got ").Int(int64(homeRow.MembersIPv4))
		return "", errors.New(tb.String())
	}
	if homeRow.MembersIPv6 != 1 {
		var tb textbuf.Buffer
		tb.Str("expected home members-ipv6=1, got ").Int(int64(homeRow.MembersIPv6))
		return "", errors.New(tb.String())
	}
	tokens := irr.RegistryTokens()
	if len(homeRow.Registries) != len(tokens) {
		var tb textbuf.Buffer
		tb.Str("expected ").Int(int64(len(tokens))).Str(" nested registries, got ").Int(int64(len(homeRow.Registries)))
		return "", errors.New(tb.String())
	}
	seen := make(map[string]geoipShowRIRRow, len(homeRow.Registries))
	for _, rir := range homeRow.Registries {
		if rir.Registry == "" {
			return "", errors.New("nested registry row missing registry name: " + rawShow)
		}
		if rir.Source == "" {
			return "", errors.New("nested registry row missing source for " + rir.Registry)
		}
		if rir.FetchedAt == "" {
			return "", errors.New("nested registry row missing fetched-at for " + rir.Registry)
		}
		if rir.FileDate == "" {
			return "", errors.New("nested registry row missing file-date for " + rir.Registry)
		}
		if rir.Records <= 0 {
			return "", errors.New("nested registry row had zero records for " + rir.Registry)
		}
		if rir.LastError != "" {
			return "", errors.New("unexpected initial last-error for " + rir.Registry + ": " + rir.LastError)
		}
		seen[rir.Registry] = rir
	}
	for _, token := range tokens {
		if _, ok := seen[token]; !ok {
			return "", errors.New("nested registries missing " + token + ": " + rawShow)
		}
	}
	wantLocalSource := "file:" + geoipLocalAFRINICFile
	if seen[geoipRegAFRINIC].Source != wantLocalSource {
		return "", errors.New("expected afrinic source " + wantLocalSource + ", got " + seen[geoipRegAFRINIC].Source)
	}
	return rawShow, nil
}

func exercisePartialRIRFailure(ctx context.Context, d *addressGroupURLDaemon, pub *addressGroupURLPublisher) (string, error) {
	// Corrupt arin's companion MD5 while advertising a different US prefix that MUST be rejected.
	badARINBody := buildGeoIPRIRFile(geoipRegARIN, geoipRIRVersion2, "2026121599", geoipFileDateUpdated, []string{
		"arin|US|ipv4|203.0.114.0|256|20200101|allocated",
		"arin|US|ipv6|2001:db8:2::|48|20200101|allocated",
	})
	pub.setResource("/"+geoipRegARIN, addressGroupURLResource{name: geoipRegARIN, body: []byte(badARINBody)})
	pub.setResource("/"+geoipRegARIN+".md5", addressGroupURLResource{
		name: geoipRegARIN + ".md5",
		body: []byte("00000000000000000000000000000000  delegated-arin-extended-latest\n"),
	})

	// Update healthy ripencc with a fresh NL /24 and a valid companion MD5.
	freshRIPEBody := buildGeoIPRIRFile(geoipRegRIPENCC, geoipRIRVersion23, "2026121506", geoipFileDateUpdated, []string{
		"ripencc|NL|asn|64512|1|20200101|allocated",
		"ripencc|NL|ipv4|198.51.100.0|256|20200101|allocated|opaque-nl-1",
		"ripencc|NL|ipv4|198.51.105.0|256|20200101|allocated|opaque-nl-fresh",
		"ripencc|NL|ipv6|2001:db8:1::|48|20200101|allocated",
		"ripencc|EU|ipv4|198.18.0.0|256|20200101|allocated",
		"ripencc|UK|ipv4|198.18.1.0|256|20200101|allocated",
		geoipRIPEAvailableRow,
	})
	publishGeoIPFeed(pub, geoipRegRIPENCC, freshRIPEBody, true, true)

	// Trigger refresh; update returns an error because arin failed MD5, while still publishing ripencc's fresh data.
	updateOut, updateErr := d.cliOnce(ctx, agUpdateGroupCmd+geoipGroupHome+addressGroupJSONPipe)
	if updateErr == nil {
		return "", errors.New("expected update policy address-group home to report arin MD5 error, got: " + updateOut)
	}

	homeV4, _ := policygroup.SetNames(geoipGroupHome)
	abroadV4, _ := policygroup.SetNames(geoipGroupAbroad)
	wantHome := []string{geoipNLPrefixV4, geoipNLFreshPrefixV4, geoipNLAfrinicPrefix31, geoipNLAfrinicPrefix32}
	if err := waitGeoIPSetPrefixes(ctx, d, geoipTableHome, homeV4, wantHome); err != nil {
		return "", err
	}
	if err := assertGeoIPSetExactPrefixes(ctx, geoipTableAbroad, abroadV4, []string{geoipUSPrefixV4}); err != nil {
		return "", err
	}

	rows, rawShow, err := geoipShowGroups(ctx, d, " "+geoipGroupHome)
	if err != nil {
		return "", err
	}
	if len(rows) != 1 {
		return "", errors.New("expected 1 row for home after partial RIR failure: " + rawShow)
	}
	arinErrFound := false
	for _, rir := range rows[0].Registries {
		if rir.Registry != geoipRegARIN {
			continue
		}
		if rir.LastError == "" {
			return "", errors.New("expected non-empty last-error for failed arin registry: " + rawShow)
		}
		if rir.Records <= 0 {
			return "", errors.New("expected failed arin registry to retain last-good record count: " + rawShow)
		}
		arinErrFound = true
	}
	if !arinErrFound {
		return "", errors.New("show policy address-group home missing arin registry row: " + rawShow)
	}

	var lastDoctor string
	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		raw, docErr := d.cliOnce(ctx, geoipShowDoctorCmd+addressGroupJSONPipe)
		// refuse-by-default: guards Poll -- failed show doctor cannot prove RIR diagnostic is visible.
		if docErr != nil {
			return false
		}
		lastDoctor = raw
		if !strings.Contains(raw, geoipDoctorFetchFailed) {
			return false
		}
		if !strings.Contains(raw, geoipRegARIN) {
			return false
		}
		if !strings.Contains(raw, geoipKeepingLastGoodHint) {
			return false
		}
		return strings.Contains(raw, agUpdateGroupCmd)
	}) {
		var tb textbuf.Buffer
		tb.Str("show doctor never reported ").Str(geoipDoctorFetchFailed).Str(" for arin\nlast:\n").
			Str(lastDoctor).Str("\ndaemon log:\n").Str(d.logContents())
		return "", errors.New(tb.String())
	}
	return lastDoctor, nil
}

func geoipHTTPMirrorSources(pub *addressGroupURLPublisher) []geoipRIRSourceCfg {
	tokens := irr.RegistryTokens()
	out := make([]geoipRIRSourceCfg, 0, len(tokens))
	for _, reg := range tokens {
		out = append(out, geoipRIRSourceCfg{registry: reg, url: pub.url("/" + reg)})
	}
	return out
}

func geoipSystemAndSSHConfig(sshPort string, sources []geoipRIRSourceCfg) string {
	var tb textbuf.Buffer
	tb.Str("system {\n\tdns { resolv-conf-path \"\"; }\n\trir {\n")
	for _, s := range sources {
		tb.Str("\t\tdelegation-source ").Str(s.registry).Str(" {\n")
		if s.file == "" {
			tb.Str("\t\t\turl \"").Str(s.url).Str("\";\n")
			tb.Str("\t\t\tsource-address auto;\n")
		} else {
			tb.Str("\t\t\tfile \"").Str(s.file).Str("\";\n")
		}
		if s.setMD5 {
			tb.Str("\t\t\tverify-md5 ").Bool(s.verifyMD5).Str(";\n")
		}
		tb.Str("\t\t}\n")
	}
	tb.Str("\t}\n\tauthentication {\n\t\tuser ").Str(addressGroupUser).Str(" {\n\t\t\tpassword \"").Str(extra1AdminHash).Str("\";\n\t\t}\n\t}\n}\n")
	tb.Str("environment {\n\tssh {\n\t\tenabled true;\n\t\tserver main {\n\t\t\tip 127.0.0.1;\n\t\t\tport ").Str(sshPort).Str(";\n\t\t}\n\t}\n}\n")
	return tb.String()
}

func buildGeoIPRIRFile(registry, version, serial, fileDate string, dataRows []string) string {
	var asnCount, v4Count, v6Count int
	for _, row := range dataRows {
		parts := strings.Split(row, "|")
		if len(parts) < 7 {
			continue
		}
		switch parts[2] {
		case geoipRIRTypeASN:
			asnCount++
		case geoipRIRTypeIPv4:
			v4Count++
		case geoipRIRTypeIPv6:
			v6Count++
		}
	}
	total := asnCount + v4Count + v6Count
	var tb textbuf.Buffer
	tb.Str("# RIR fixture\n")
	tb.Str(version).Byte('|').Str(registry).Byte('|').Str(serial).Byte('|').Int(int64(total)).
		Str("|20000101|").Str(fileDate).Str("|+0000\n")
	tb.Str(registry).Str("|*|asn|*|").Int(int64(asnCount)).Str("|summary\n")
	tb.Str(registry).Str("|*|ipv4|*|").Int(int64(v4Count)).Str("|summary\n")
	tb.Str(registry).Str("|*|ipv6|*|").Int(int64(v6Count)).Str("|summary\n")
	for _, row := range dataRows {
		tb.Str(row).Byte('\n')
	}
	return tb.String()
}

func geoipMD5Line(filename, body string, bsdStyle bool) string {
	sum := md5.Sum([]byte(body)) //nolint:gosec // test fixture generator for RIR Statistics Exchange Format Section 7 .md5 files
	digest := hex.EncodeToString(sum[:])
	var tb textbuf.Buffer
	if bsdStyle {
		tb.Str("MD5 (").Str(filename).Str(") = ").Str(digest).Byte('\n')
		return tb.String()
	}
	tb.Str(digest).Str("  ").Str(filename).Byte('\n')
	return tb.String()
}

func publishGeoIPFeed(pub *addressGroupURLPublisher, reg, body string, includeMD5, bsdStyle bool) {
	pub.setResource("/"+reg, addressGroupURLResource{name: reg, body: []byte(body)})
	if includeMD5 {
		filename := "delegated-" + reg + "-extended-latest"
		pub.setResource("/"+reg+".md5", addressGroupURLResource{
			name: reg + ".md5",
			body: []byte(geoipMD5Line(filename, body, bsdStyle)),
		})
	}
}

func geoipReadNFTTable(ctx context.Context, table string) (string, error) {
	return netfilterCommandOutput(ctx, "nft", "-n", "list", "table", "inet", addressGroupTablePrefix+table)
}

func geoipReadNFTSet(ctx context.Context, table, setName string) (string, error) {
	return netfilterCommandOutput(ctx, "nft", "-n", "list", "set", "inet", addressGroupTablePrefix+table, setName)
}

func waitGeoIPTableTokens(ctx context.Context, d *addressGroupURLDaemon, table string, tokens []string) (string, error) {
	var tableOut string
	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		out, readErr := geoipReadNFTTable(ctx, table)
		// refuse-by-default: guards Poll -- an unreadable table cannot prove expected sets landed.
		if readErr != nil {
			return false
		}
		tableOut = out
		for _, tok := range tokens {
			if !strings.Contains(out, tok) {
				return false
			}
		}
		return true
	}) {
		var tb textbuf.Buffer
		tb.Str("nftables table ").Str(table).Str(" never held expected sets\nlast:\n").
			Str(tableOut).Str("\ndaemon log:\n").Str(d.logContents())
		return "", errors.New(tb.String())
	}
	return tableOut, nil
}

func assertGeoIPTableSetCount(table, tableOut, v4Set, v6Set string) error {
	for _, setName := range []string{v4Set, v6Set} {
		if n := strings.Count(tableOut, "set "+setName+" {"); n != 1 {
			var tb textbuf.Buffer
			tb.Str(table).Str(" expected 1 ").Str(setName).Str(" set, found ").Int(int64(n))
			return errors.New(tb.String())
		}
	}
	return nil
}

func assertGeoIPTableMatches(table, tableOut string, wantMatches []string) error {
	norm := strings.Join(strings.Fields(tableOut), " ")
	for _, want := range wantMatches {
		if !strings.Contains(norm, want) {
			var tb textbuf.Buffer
			tb.Str(table).Str(" missing rule match ").Quoted(want).Str(":\n").Str(tableOut)
			return errors.New(tb.String())
		}
	}
	return nil
}

func waitGeoIPGroupSets(ctx context.Context, d *addressGroupURLDaemon, table, group string, wantV4, wantV6 []string) error {
	v4Set, v6Set := policygroup.SetNames(group)
	if err := waitGeoIPSetPrefixes(ctx, d, table, v4Set, wantV4); err != nil {
		return err
	}
	return waitGeoIPSetPrefixes(ctx, d, table, v6Set, wantV6)
}

func assertGeoIPGroupExact(ctx context.Context, table, group string, wantV4, wantV6 []string) error {
	v4Set, v6Set := policygroup.SetNames(group)
	if err := assertGeoIPSetExactPrefixes(ctx, table, v4Set, wantV4); err != nil {
		return err
	}
	return assertGeoIPSetExactPrefixes(ctx, table, v6Set, wantV6)
}

func waitGeoIPSetPrefixes(ctx context.Context, d *addressGroupURLDaemon, table, setName string, wantCIDRs []string) error {
	want := geoipCanonicalIntervals(wantCIDRs)
	var lastOut string
	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		out, readErr := geoipReadNFTSet(ctx, table, setName)
		// refuse-by-default: guards Poll -- an unreadable nft set cannot prove expected prefixes landed.
		if readErr != nil {
			return false
		}
		lastOut = out
		elems, parseErr := parseNFTSetElements(out)
		// refuse-by-default: guards Poll -- unparseable nft set output cannot prove expected prefixes landed.
		if parseErr != nil {
			return false
		}
		return slices.Equal(policygroup.MergeIntervals(elems), want)
	}) {
		var tb textbuf.Buffer
		tb.Str("nftables set ").Str(table).Byte('/').Str(setName).Str(" never held expected prefixes\nlast:\n").
			Str(lastOut).Str("\ndaemon log:\n").Str(d.logContents())
		return errors.New(tb.String())
	}
	return nil
}

func assertGeoIPSetExactPrefixes(ctx context.Context, table, setName string, wantCIDRs []string) error {
	out, err := geoipReadNFTSet(ctx, table, setName)
	if err != nil {
		return err
	}
	elems, err := parseNFTSetElements(out)
	if err != nil {
		return err
	}
	want := geoipCanonicalIntervals(wantCIDRs)
	if !slices.Equal(policygroup.MergeIntervals(elems), want) {
		var tb textbuf.Buffer
		tb.Str("nftables set ").Str(table).Byte('/').Str(setName).Str(" elements did not match expected prefixes\nactual:\n").Str(out)
		return errors.New(tb.String())
	}
	return nil
}

func geoipCanonicalIntervals(cidrs []string) []policygroup.AddrInterval {
	out := make([]policygroup.AddrInterval, 0, len(cidrs))
	for _, cidr := range cidrs {
		out = append(out, policygroup.PrefixInterval(netip.MustParsePrefix(cidr)))
	}
	return policygroup.MergeIntervals(out)
}

// parseNFTSetElements parses the `elements = { ... }` body printed by
// `nft -n list set ...` into closed AddrIntervals, accepting CIDR prefixes,
// inclusive lo-hi ranges, and bare host addresses.
func parseNFTSetElements(nftOutput string) ([]policygroup.AddrInterval, error) {
	_, rest, found := strings.Cut(nftOutput, geoipElementsPrefix)
	if !found {
		return nil, errors.New("nft set output contained no elements block:\n" + nftOutput)
	}
	body, _, closed := strings.Cut(rest, "}")
	if !closed {
		return nil, errors.New("nft set elements block was not terminated:\n" + nftOutput)
	}
	var out []policygroup.AddrInterval
	for part := range strings.SplitSeq(body, ",") {
		tok := strings.TrimSpace(part)
		if tok == "" {
			continue
		}
		iv, err := parseNFTElementToken(tok)
		if err != nil {
			return nil, err
		}
		out = append(out, iv)
	}
	return out, nil
}

func parseNFTElementToken(tok string) (policygroup.AddrInterval, error) {
	if strings.Contains(tok, "/") {
		p, err := netip.ParsePrefix(tok)
		if err != nil {
			return policygroup.AddrInterval{}, geoipNFTParseErr("CIDR", tok, err)
		}
		return policygroup.PrefixInterval(p), nil
	}
	if loText, hiText, isRange := strings.Cut(tok, "-"); isRange {
		lo, err := netip.ParseAddr(strings.TrimSpace(loText))
		if err != nil {
			return policygroup.AddrInterval{}, geoipNFTParseErr("range start", tok, err)
		}
		hi, err := netip.ParseAddr(strings.TrimSpace(hiText))
		if err != nil {
			return policygroup.AddrInterval{}, geoipNFTParseErr("range end", tok, err)
		}
		return policygroup.AddrInterval{Lo: lo, Hi: hi}, nil
	}
	addr, err := netip.ParseAddr(tok)
	if err != nil {
		return policygroup.AddrInterval{}, geoipNFTParseErr("address", tok, err)
	}
	return policygroup.AddrInterval{Lo: addr, Hi: addr}, nil
}

func geoipNFTParseErr(kind, tok string, err error) error {
	var tb textbuf.Buffer
	tb.Str("parse nftables ").Str(kind).Str(" element ").Quoted(tok).Str(": ").Err(err)
	return errors.New(tb.String())
}

func geoipShowGroups(ctx context.Context, d *addressGroupURLDaemon, suffix string) ([]geoipShowRow, string, error) {
	cmd := agShowGroupCmd + suffix + addressGroupJSONPipe
	raw, err := d.cli(ctx, cmd)
	if err != nil {
		return nil, "", err
	}
	trimmed := strings.TrimSpace(raw)
	var rows []geoipShowRow
	if strings.HasPrefix(trimmed, "[") {
		err = json.Unmarshal([]byte(trimmed), &rows)
	} else {
		var env geoipShowEnvelope
		err = json.Unmarshal([]byte(trimmed), &env)
		rows = env.Groups
	}
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("decode ").Str(cmd).Str(" response ").Quoted(raw).Str(": ").Err(err)
		return nil, raw, errors.New(tb.String())
	}
	return rows, raw, nil
}
