// Design: docs/architecture/address-group-owner.md -- unit tests for plain-text address/prefix list parsing

package addressgroup

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// TestParseListSkipsAndCounts verifies that blank lines and '#' comment lines
// are skipped silently, bare hosts become /32 or /128, and invalid tokens or
// prefixes carrying host bits are skipped and counted with the first bad line
// recorded.
//
// VALIDATES: AC-14 plain-text parsing, family split, deduplication, and
// unparsed-line counting with first-bad-line capture.
// PREVENTS: invalid lines aborting valid entries, silently passing host-bit
// prefixes, or losing diagnostic visibility into skipped lines.
func TestParseListSkipsAndCounts(t *testing.T) {
	body := strings.Join([]string{
		"",
		"   ",
		"# comment at start",
		"   # indented comment",
		"192.0.2.10",
		"192.0.2.10/32",
		"198.51.100.0/24",
		"not-an-address",
		"10.0.0.1/8",
		"2001:db8::1",
		"2001:db8:1::/48",
		"2001:db8::1/64",
	}, "\n")

	res, err := parseAddressList("drop", []byte(body))
	if err != nil {
		t.Fatalf("parseAddressList failed: %v", err)
	}

	wantV4 := []netip.Prefix{
		netip.MustParsePrefix("192.0.2.10/32"),
		netip.MustParsePrefix("198.51.100.0/24"),
	}
	wantV6 := []netip.Prefix{
		netip.MustParsePrefix("2001:db8::1/128"),
		netip.MustParsePrefix("2001:db8:1::/48"),
	}
	if !slices.Equal(res.ipv4, wantV4) {
		t.Errorf("ipv4 = %v, want %v", res.ipv4, wantV4)
	}
	if !slices.Equal(res.ipv6, wantV6) {
		t.Errorf("ipv6 = %v, want %v", res.ipv6, wantV6)
	}
	if res.unparsedLines != 3 {
		t.Errorf("unparsedLines = %d, want 3", res.unparsedLines)
	}
	if res.firstBadLine != "not-an-address" {
		t.Errorf("firstBadLine = %q, want %q", res.firstBadLine, "not-an-address")
	}
}

// TestParseListFirstFieldOnly verifies that only the first token before spaces,
// tabs, or ';' is parsed so Spamhaus DROP and FireHOL inline annotations work.
//
// VALIDATES: AC-14 first-field extraction across spaces, tabs, ';', and CRLF.
// PREVENTS: trailing SBL identifiers or inline comments from rejecting valid
// list rows.
func TestParseListFirstFieldOnly(t *testing.T) {
	body := "1.2.3.0/24 ; SBL123456\r\n" +
		"\t198.51.100.1\tinline note\r\n" +
		"203.0.113.0/24   extra words\n" +
		"2001:db8:abcd::/48;no-space-semicolon\n"

	res, err := parseAddressList("spamhaus", []byte(body))
	if err != nil {
		t.Fatalf("parseAddressList failed: %v", err)
	}
	if res.unparsedLines != 0 {
		t.Errorf("unparsedLines = %d, want 0 (firstBad=%q)", res.unparsedLines, res.firstBadLine)
	}
	wantV4 := []netip.Prefix{
		netip.MustParsePrefix("1.2.3.0/24"),
		netip.MustParsePrefix("198.51.100.1/32"),
		netip.MustParsePrefix("203.0.113.0/24"),
	}
	wantV6 := []netip.Prefix{
		netip.MustParsePrefix("2001:db8:abcd::/48"),
	}
	if !slices.Equal(res.ipv4, wantV4) {
		t.Errorf("ipv4 = %v, want %v", res.ipv4, wantV4)
	}
	if !slices.Equal(res.ipv6, wantV6) {
		t.Errorf("ipv6 = %v, want %v", res.ipv6, wantV6)
	}
}

// TestParseListEmptyFails proves a response with zero usable addresses or
// prefixes fails with errListEmpty rather than publishing an empty dataset.
//
// VALIDATES: AC-15 empty or all-comment/all-invalid URL lists are refused.
// PREVENTS: an upstream outage returning an empty page from clearing active
// firewall sets.
func TestParseListEmptyFails(t *testing.T) {
	cases := []struct {
		name         string
		body         string
		wantUnparsed int
	}{
		{name: "empty", body: "", wantUnparsed: 0},
		{name: "comments-only", body: "# header\n  # another\n\n", wantUnparsed: 0},
		{name: "all-invalid", body: "garbage\n10.0.0.1/8\n", wantUnparsed: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := parseAddressList("drop", []byte(tc.body))
			if !errors.Is(err, errListEmpty) {
				t.Fatalf("err = %v, want errors.Is(errListEmpty)", err)
			}
			if res.unparsedLines != tc.wantUnparsed {
				t.Errorf("unparsedLines = %d, want %d", res.unparsedLines, tc.wantUnparsed)
			}
		})
	}
}

// TestParseListOversizeFails proves a list exceeding the per-family bound fails
// whole with errListOversize naming IPv4 count, IPv6 count, and bound.
//
// VALIDATES: AC-4 oversized downloaded lists are refused whole with counts and
// bound in the error.
// PREVENTS: silent truncation of oversized prefix lists.
func TestParseListOversizeFails(t *testing.T) {
	orig := datasetFamilyBound
	datasetFamilyBound = 2
	t.Cleanup(func() { datasetFamilyBound = orig })

	body := "192.0.2.1\n192.0.2.2\n192.0.2.3\n2001:db8::1\n"
	_, err := parseAddressList("big", []byte(body))
	if !errors.Is(err, errListOversize) {
		t.Fatalf("err = %v, want errors.Is(errListOversize)", err)
	}
	msg := err.Error()
	for _, want := range []string{"3 IPv4", "1 IPv6", "bound of 2"} {
		if !strings.Contains(msg, want) {
			t.Errorf("oversize error %q missing %q", msg, want)
		}
	}
}
