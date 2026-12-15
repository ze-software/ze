// Design: docs/architecture/address-group-owner.md -- plain-text address/prefix list parser
// Related: fetch.go -- calls parseAddressList on complete 200 OK bodies
// Related: datasets.go -- stores validated raw IPv4 and IPv6 prefix slices

package addressgroup

import (
	"bytes"
	"cmp"
	"errors"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Package-level bounds exposed as vars so unit tests can exercise AC-4 and AC-5
// without allocating 500,001 entries or 64 MiB responses. Production code never
// mutates these.
var (
	datasetFamilyBound = policygroup.DatasetFamilyMax
	maxBodyBytes       = 64 << 20
)

// Named parse failure sentinels so the owner classifies outcomes cleanly.
var (
	errListEmpty    = errors.New("address-group: downloaded list contains zero usable addresses or prefixes")
	errListOversize = errors.New("address-group: downloaded list exceeds the per-family member bound")
)

// parseResult holds the deduplicated, sorted raw prefixes parsed from one
// downloaded plain-text list along with unparsed-line diagnostics.
type parseResult struct {
	ipv4          []netip.Prefix
	ipv6          []netip.Prefix
	unparsedLines int
	firstBadLine  string
}

// parseAddressList parses a plain-text list of IPv4/IPv6 host addresses and
// CIDR prefixes, one per line.
//
// Rules (AC-4, AC-14, AC-15):
//   - Blank lines and lines starting with '#' after leading spaces/tabs are skipped silently.
//   - The first field up to space, tab, or ';' is validated via policygroup.Classify.
//   - Bare host addresses become /32 or /128; prefixes carrying host bits (e.g. 10.0.0.1/8)
//     and non-addresses are skipped, counted in unparsedLines, and the first offending line
//     text is recorded in firstBadLine.
//   - Valid prefixes are split by family, deduplicated, and canonically sorted.
//   - Zero usable members returns errListEmpty (failed-empty).
//   - Either family exceeding datasetFamilyBound returns errListOversize (failed-oversize)
//     naming both family counts and the bound, never truncating the list.
func parseAddressList(groupName string, body []byte) (parseResult, error) {
	seenV4 := make(map[netip.Prefix]struct{})
	seenV6 := make(map[netip.Prefix]struct{})
	var res parseResult

	rest := body
	for len(rest) > 0 {
		var rawLine []byte
		if nl := bytes.IndexByte(rest, '\n'); nl >= 0 {
			rawLine = rest[:nl]
			rest = rest[nl+1:]
		} else {
			rawLine = rest
			rest = nil
		}
		if len(rawLine) > 0 && rawLine[len(rawLine)-1] == '\r' {
			rawLine = rawLine[:len(rawLine)-1]
		}
		trimmed := strings.Trim(string(rawLine), " \t")
		if trimmed == "" {
			continue
		}
		if trimmed[0] == '#' {
			continue
		}
		token := firstListField(trimmed)
		if token == "" {
			continue
		}
		prefix, hostBits, err := policygroup.Classify("url list", token)
		invalid := err != nil
		if !invalid {
			invalid = hostBits
		}
		if invalid {
			res.unparsedLines++
			if res.firstBadLine == "" {
				res.firstBadLine = trimmed
			}
			continue
		}
		if prefix.Addr().Is4() {
			if _, dup := seenV4[prefix]; !dup {
				seenV4[prefix] = struct{}{}
				res.ipv4 = append(res.ipv4, prefix)
			}
			continue
		}
		if _, dup := seenV6[prefix]; !dup {
			seenV6[prefix] = struct{}{}
			res.ipv6 = append(res.ipv6, prefix)
		}
	}

	if len(res.ipv4) == 0 && len(res.ipv6) == 0 {
		var tb textbuf.Buffer
		tb.Str("address-group ").Str(groupName).Str(": list contains zero usable addresses or prefixes")
		if res.unparsedLines > 0 {
			tb.Str(" (").Int(int64(res.unparsedLines)).Str(" unparsed lines)")
		}
		return res, errors.Join(errListEmpty, errors.New(tb.String()))
	}

	bound := datasetFamilyBound
	if len(res.ipv4) > bound {
		return res, oversizeListError(groupName, len(res.ipv4), len(res.ipv6), bound)
	}
	if len(res.ipv6) > bound {
		return res, oversizeListError(groupName, len(res.ipv4), len(res.ipv6), bound)
	}

	sortPrefixes(res.ipv4)
	sortPrefixes(res.ipv6)
	return res, nil
}

func oversizeListError(groupName string, v4Count, v6Count, bound int) error {
	var tb textbuf.Buffer
	tb.Str("address-group ").Str(groupName).Str(": downloaded list holds ")
	tb.Int(int64(v4Count)).Str(" IPv4 and ").Int(int64(v6Count))
	tb.Str(" IPv6 entries, over the per-family bound of ").Int(int64(bound))
	return errors.Join(errListOversize, errors.New(tb.String()))
}

// firstListField extracts the prefix/address token before the first space, tab,
// or ';' comment delimiter.
func firstListField(line string) string {
	for i := range len(line) {
		switch line[i] {
		case ' ', '\t', ';':
			return line[:i]
		}
	}
	return line
}

func sortPrefixes(prefixes []netip.Prefix) {
	slices.SortFunc(prefixes, comparePrefix)
}

func comparePrefix(a, b netip.Prefix) int {
	if c := a.Addr().Compare(b.Addr()); c != 0 {
		return c
	}
	return cmp.Compare(a.Bits(), b.Bits())
}
