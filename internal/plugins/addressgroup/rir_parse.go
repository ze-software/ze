// Design: docs/architecture/address-group-owner.md -- RIR delegated-extended statistics and companion MD5 parser
// Related: rir_fetch.go -- downloads or imports raw RIR bytes and verifies companion MD5
// Related: rir_store.go -- persists validated RIR files and merges country group prefixes

package addressgroup

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math"
	"math/bits"
	"net/netip"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// maxRIRFileBytes caps one decompressed RIR delegated-extended statistics file (64 MiB).
	maxRIRFileBytes = 64 << 20
	// maxRIRMD5Bytes caps one companion .md5 checksum file (4 KiB).
	maxRIRMD5Bytes = 4 << 10
)

// rirMaxFileBytes is a package var so unit tests can exercise the 64 MiB cap
// boundary without allocating 64 MiB in memory. Production code never mutates it.
var rirMaxFileBytes = maxRIRFileBytes

var (
	errRIRTooLarge     = errors.New("address-group: RIR statistics file exceeds 64 MiB cap")
	errRIRMalformed    = errors.New("address-group: RIR statistics file is malformed")
	errRIRMD5Malformed = errors.New("address-group: companion MD5 file is malformed")
	errRIRMD5Mismatch  = errors.New("address-group: RIR statistics file failed companion MD5 verification")
	errCountryEmpty    = errors.New("address-group: selected country codes matched zero RIR records")
)

// rirCountryPrefixes holds the raw IPv4 and IPv6 prefixes registered to one
// assigned ISO 3166-1 alpha-2 country inside one RIR delegated-extended file.
type rirCountryPrefixes struct {
	IPv4 []netip.Prefix
	IPv6 []netip.Prefix
}

// parsedRIRFile holds the validated header metadata and per-country prefixes
// extracted from one RIR delegated-extended statistics file.
type parsedRIRFile struct {
	Registry    string
	Version     string
	Serial      string
	FileDate    string
	RecordCount int
	ByCountry   map[string]rirCountryPrefixes
}

// parseRIRDelegatedFile parses and strictly validates one RIR delegated-extended
// statistics file following RIR Statistics Exchange Format sections 3.1-3.4.
//
// Any malformed header, registry mismatch, summary count mismatch, invalid IPv4
// count or uint32 overflow, invalid IPv6 prefix length or unmasked host bits,
// unknown record type or status, or unreadable row fails the whole file.
// Tolerates EU, AP, UK, and blank cc values by counting them toward summary
// totals without adding them to any ISO 3166-1 alpha-2 country bucket.
func parseRIRDelegatedFile(expectedRegistry string, raw []byte) (*parsedRIRFile, error) {
	if len(raw) > rirMaxFileBytes {
		return nil, errRIRTooLarge
	}

	var (
		hasHeader     bool
		seenData      bool
		version       string
		serial        string
		fileDate      string
		headerRecords uint64
		summaries     = make(map[string]uint64, 3)
		observed      = make(map[string]uint64, 3)
		byCountry     = make(map[string]rirCountryPrefixes)
	)

	rest := raw
	lineNum := 0
	for len(rest) > 0 {
		lineNum++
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
		if len(rawLine) == 0 {
			continue
		}
		if rawLine[0] == '#' {
			continue
		}

		line := string(rawLine)
		fields := strings.Split(line, "|")

		if !hasHeader {
			ver, ser, recCount, fDate, err := parseRIRVersionHeader(expectedRegistry, fields, lineNum)
			if err != nil {
				return nil, err
			}
			hasHeader = true
			version = ver
			serial = ser
			headerRecords = recCount
			fileDate = fDate
			continue
		}

		if len(fields) == 6 && fields[5] == "summary" {
			if seenData {
				return nil, rirParseError(expectedRegistry, lineNum, "summary line appeared after data rows")
			}
			recType, count, err := parseRIRSummaryLine(expectedRegistry, fields, lineNum)
			if err != nil {
				return nil, err
			}
			if _, dup := summaries[recType]; dup {
				return nil, rirParseError(expectedRegistry, lineNum, "duplicate summary line for "+recType)
			}
			summaries[recType] = count
			continue
		}

		seenData = true
		if err := parseRIRDataRow(expectedRegistry, fields, lineNum, observed, byCountry); err != nil {
			return nil, err
		}
	}

	if !hasHeader {
		return nil, rirParseError(expectedRegistry, 0, "missing version header")
	}
	if len(summaries) == 0 {
		return nil, rirParseError(expectedRegistry, 0, "missing summary lines")
	}

	var totalObserved uint64
	for _, recType := range []string{rirTypeASN, familyLabelV4, familyLabelV6} {
		obs := observed[recType]
		totalObserved += obs
		declared, hasSummary := summaries[recType]
		if !hasSummary {
			if obs > 0 {
				return nil, rirParseError(expectedRegistry, 0, "missing summary line for "+recType)
			}
			continue
		}
		if obs != declared {
			var tb textbuf.Buffer
			tb.Str(recType).Str(" summary declared ").Uint(declared).Str(" records, observed ").Uint(obs)
			return nil, rirParseError(expectedRegistry, 0, tb.String())
		}
	}
	if totalObserved != headerRecords {
		var tb textbuf.Buffer
		tb.Str("header declared ").Uint(headerRecords).Str(" records, observed ").Uint(totalObserved)
		return nil, rirParseError(expectedRegistry, 0, tb.String())
	}

	return &parsedRIRFile{
		Registry:    expectedRegistry,
		Version:     version,
		Serial:      serial,
		FileDate:    fileDate,
		RecordCount: int(totalObserved),
		ByCountry:   byCountry,
	}, nil
}

func parseRIRVersionHeader(expectedRegistry string, fields []string, lineNum int) (version, serial string, records uint64, fileDate string, err error) {
	if len(fields) != 7 {
		return "", "", 0, "", rirParseError(expectedRegistry, lineNum, "version header must have 7 fields")
	}
	version = fields[0]
	if version != "2" && version != "2.3" {
		return "", "", 0, "", rirParseError(expectedRegistry, lineNum, "unsupported RIR format version "+version)
	}
	if fields[1] != expectedRegistry {
		var tb textbuf.Buffer
		tb.Str("header registry ").Quoted(fields[1]).Str(" does not match expected ").Quoted(expectedRegistry)
		return "", "", 0, "", rirParseError(expectedRegistry, lineNum, tb.String())
	}
	serial = fields[2]
	if serial == "" {
		return "", "", 0, "", rirParseError(expectedRegistry, lineNum, "empty serial in version header")
	}
	records, err = strconv.ParseUint(fields[3], 10, 64)
	if err != nil {
		return "", "", 0, "", rirParseError(expectedRegistry, lineNum, "invalid record count in version header")
	}
	startDate := fields[4]
	endDate := fields[5]
	if startDate == "" && endDate == "" {
		return "", "", 0, "", rirParseError(expectedRegistry, lineNum, "missing dates in version header")
	}
	fileDate = endDate
	if fileDate == "" {
		fileDate = startDate
	}
	return version, serial, records, fileDate, nil
}

func parseRIRSummaryLine(expectedRegistry string, fields []string, lineNum int) (recType string, count uint64, err error) {
	if fields[0] != expectedRegistry {
		var tb textbuf.Buffer
		tb.Str("summary registry ").Quoted(fields[0]).Str(" does not match expected ").Quoted(expectedRegistry)
		return "", 0, rirParseError(expectedRegistry, lineNum, tb.String())
	}
	if fields[1] != "*" {
		return "", 0, rirParseError(expectedRegistry, lineNum, "summary line field 2 must be '*'")
	}
	if fields[3] != "*" {
		return "", 0, rirParseError(expectedRegistry, lineNum, "summary line field 4 must be '*'")
	}
	recType = fields[2]
	switch recType {
	case rirTypeASN, familyLabelV4, familyLabelV6:
	default:
		return "", 0, rirParseError(expectedRegistry, lineNum, "unknown summary resource type "+recType)
	}
	count, err = strconv.ParseUint(fields[4], 10, 64)
	if err != nil {
		return "", 0, rirParseError(expectedRegistry, lineNum, "invalid summary count for "+recType)
	}
	return recType, count, nil
}

func parseRIRDataRow(
	expectedRegistry string,
	fields []string,
	lineNum int,
	observed map[string]uint64,
	byCountry map[string]rirCountryPrefixes,
) error {
	if len(fields) < 7 {
		return rirParseError(expectedRegistry, lineNum, "data row has fewer than 7 fields")
	}
	if fields[0] != expectedRegistry {
		var tb textbuf.Buffer
		tb.Str("data row registry ").Quoted(fields[0]).Str(" does not match expected ").Quoted(expectedRegistry)
		return rirParseError(expectedRegistry, lineNum, tb.String())
	}
	cc := fields[1]
	if !isToleratedRIRCountryField(cc) {
		var tb textbuf.Buffer
		tb.Str("unrecognized country code ").Quoted(cc)
		return rirParseError(expectedRegistry, lineNum, tb.String())
	}
	recType := fields[2]
	startText := fields[3]
	valueText := fields[4]
	status := fields[6]

	var delegated bool
	switch status {
	case "allocated", "assigned":
		delegated = true
	case "available", "reserved":
		delegated = false
	default:
		var tb textbuf.Buffer
		tb.Str("invalid status ").Quoted(status)
		return rirParseError(expectedRegistry, lineNum, tb.String())
	}

	contribute := delegated && isAssignedISO3166(cc)

	switch recType {
	case rirTypeASN:
		if _, err := asn.Parse(startText); err != nil {
			return rirParseError(expectedRegistry, lineNum, "invalid ASN start "+startText)
		}
		count, err := strconv.ParseUint(valueText, 10, 64)
		if err != nil {
			return rirParseError(expectedRegistry, lineNum, "invalid ASN count "+valueText)
		}
		if count == 0 {
			return rirParseError(expectedRegistry, lineNum, "ASN count must be >= 1")
		}
		observed[rirTypeASN]++
		return nil

	case familyLabelV4:
		// RIR Statistics Exchange Format Section 3.3:
		// "This count does not have to represent a CIDR range."
		addr, err := netip.ParseAddr(startText)
		if err != nil {
			return rirParseError(expectedRegistry, lineNum, "invalid IPv4 start address "+startText)
		}
		if !addr.Is4() {
			return rirParseError(expectedRegistry, lineNum, "expected IPv4 address, got "+startText)
		}
		if addr.Zone() != "" {
			return rirParseError(expectedRegistry, lineNum, "IPv4 start address carries a zone "+startText)
		}
		count, err := strconv.ParseUint(valueText, 10, 64)
		if err != nil {
			return rirParseError(expectedRegistry, lineNum, "invalid IPv4 host count "+valueText)
		}
		if count == 0 {
			return rirParseError(expectedRegistry, lineNum, "IPv4 host count must be >= 1")
		}
		b4 := addr.As4()
		startU32 := binary.BigEndian.Uint32(b4[:])
		if count > uint64(math.MaxUint32)-uint64(startU32)+1 {
			return rirParseError(expectedRegistry, lineNum, "IPv4 range overflows 255.255.255.255")
		}
		observed[familyLabelV4]++
		if contribute {
			endU32 := uint32(uint64(startU32) + count - 1)
			entry := byCountry[cc]
			entry.IPv4 = append(entry.IPv4, ipv4RangeToPrefixes(startU32, endU32)...)
			byCountry[cc] = entry
		}
		return nil

	case familyLabelV6:
		// RIR Statistics Exchange Format Section 3.3:
		// "In the case of an IPv6 address the value will be the CIDR prefix length
		// from the 'first address' value of <start>."
		addr, err := netip.ParseAddr(startText)
		if err != nil {
			return rirParseError(expectedRegistry, lineNum, "invalid IPv6 start address "+startText)
		}
		if !addr.Is6() {
			return rirParseError(expectedRegistry, lineNum, "expected IPv6 address, got "+startText)
		}
		if addr.Zone() != "" {
			return rirParseError(expectedRegistry, lineNum, "IPv6 start address carries a zone "+startText)
		}
		parsedLen, err := strconv.ParseUint(valueText, 10, 8)
		if err != nil {
			return rirParseError(expectedRegistry, lineNum, "invalid IPv6 prefix length "+valueText)
		}
		if parsedLen > 128 {
			return rirParseError(expectedRegistry, lineNum, "IPv6 prefix length must be <= 128")
		}
		prefixLen := int(parsedLen)
		pfx := netip.PrefixFrom(addr, prefixLen)
		if pfx.Masked().Addr() != addr {
			return rirParseError(expectedRegistry, lineNum, "IPv6 start address has host bits set for prefix length "+valueText)
		}
		observed[familyLabelV6]++
		if contribute {
			entry := byCountry[cc]
			entry.IPv6 = append(entry.IPv6, pfx)
			byCountry[cc] = entry
		}
		return nil

	default:
		var tb textbuf.Buffer
		tb.Str("unknown resource type ").Quoted(recType)
		return rirParseError(expectedRegistry, lineNum, tb.String())
	}
}

// isToleratedRIRCountryField reports whether cc is valid in an RIR delegated
// file: blank (used on available/reserved rows), one of the observed non-ISO
// RIR regional/legacy markers (EU, AP, UK), or an officially assigned uppercase
// ISO 3166-1 alpha-2 country code.
func isToleratedRIRCountryField(cc string) bool {
	if cc == "" {
		return true
	}
	if cc == "EU" {
		return true
	}
	if cc == "AP" {
		return true
	}
	if cc == "UK" {
		return true
	}
	return isAssignedISO3166(cc)
}

func rirParseError(registry string, lineNum int, detail string) error {
	var tb textbuf.Buffer
	tb.Str("address-group: RIR ").Str(registry)
	if lineNum > 0 {
		tb.Str(" line ").Int(int64(lineNum))
	}
	tb.Str(": ").Str(detail)
	return errors.Join(errRIRMalformed, errors.New(tb.String()))
}

// ipv4RangeToPrefixes decomposes the inclusive IPv4 range [start, end] into
// the exact minimal sequence of aligned CIDR prefixes without rounding outward.
func ipv4RangeToPrefixes(start, end uint32) []netip.Prefix {
	var out []netip.Prefix
	cur := uint64(start)
	last := uint64(end)
	for cur <= last {
		maxAlign := 32
		if cur != 0 {
			maxAlign = min(bits.TrailingZeros64(cur), 32)
		}
		rem := last - cur + 1
		maxSize := bits.Len64(rem) - 1
		blockBits := min(maxAlign, maxSize)
		prefixLen := 32 - blockBits
		var b4 [4]byte
		binary.BigEndian.PutUint32(b4[:], uint32(cur))
		out = append(out, netip.PrefixFrom(netip.AddrFrom4(b4), prefixLen))
		cur += uint64(1) << blockBits
	}
	return out
}

// ipv6RangeToPrefixes decomposes the inclusive IPv6 range [lo, hi] into the
// exact minimal sequence of aligned IPv6 CIDR prefixes.
func ipv6RangeToPrefixes(lo, hi netip.Addr) []netip.Prefix {
	loB := lo.As16()
	hiB := hi.As16()
	cHi := binary.BigEndian.Uint64(loB[:8])
	cLo := binary.BigEndian.Uint64(loB[8:])
	eHi := binary.BigEndian.Uint64(hiB[:8])
	eLo := binary.BigEndian.Uint64(hiB[8:])

	if cHi == 0 && cLo == 0 && eHi == math.MaxUint64 && eLo == math.MaxUint64 {
		return []netip.Prefix{netip.PrefixFrom(netip.IPv6Unspecified(), 0)}
	}

	var out []netip.Prefix
	for u128LessEq(cHi, cLo, eHi, eLo) {
		maxAlign := u128TrailingZeros(cHi, cLo)
		dHi, dLo := u128Sub(eHi, eLo, cHi, cLo)
		rHi, rLo, overflow := u128Add1(dHi, dLo)
		maxSize := 128
		if !overflow {
			maxSize = u128BitLen(rHi, rLo) - 1
		}
		blockBits := min(maxAlign, maxSize)
		prefixLen := 128 - blockBits
		var b16 [16]byte
		binary.BigEndian.PutUint64(b16[:8], cHi)
		binary.BigEndian.PutUint64(b16[8:], cLo)
		out = append(out, netip.PrefixFrom(netip.AddrFrom16(b16), prefixLen))
		if blockBits == 128 {
			break
		}
		var stepHi, stepLo uint64
		if blockBits < 64 {
			stepLo = uint64(1) << blockBits
		} else {
			stepHi = uint64(1) << (blockBits - 64)
		}
		nextHi, nextLo, wrapped := u128Add(cHi, cLo, stepHi, stepLo)
		if wrapped {
			break
		}
		cHi, cLo = nextHi, nextLo
	}
	return out
}

func u128LessEq(aHi, aLo, bHi, bLo uint64) bool {
	if aHi != bHi {
		return aHi < bHi
	}
	return aLo <= bLo
}

func u128TrailingZeros(hi, lo uint64) int {
	if lo != 0 {
		return bits.TrailingZeros64(lo)
	}
	if hi != 0 {
		return 64 + bits.TrailingZeros64(hi)
	}
	return 128
}

func u128BitLen(hi, lo uint64) int {
	if hi != 0 {
		return 64 + bits.Len64(hi)
	}
	return bits.Len64(lo)
}

func u128Sub(aHi, aLo, bHi, bLo uint64) (hi, lo uint64) {
	lo, borrow := bits.Sub64(aLo, bLo, 0)
	hi, _ = bits.Sub64(aHi, bHi, borrow)
	return hi, lo
}

func u128Add(aHi, aLo, bHi, bLo uint64) (hi, lo uint64, carryOut bool) {
	lo, carry := bits.Add64(aLo, bLo, 0)
	hi, carry2 := bits.Add64(aHi, bHi, carry)
	return hi, lo, carry2 != 0
}

func u128Add1(hi, lo uint64) (outHi, outLo uint64, carryOut bool) {
	return u128Add(hi, lo, 0, 1)
}

// coalescePrefixes merges overlapping and adjacent prefixes of one address
// family into sorted, disjoint, minimal CIDR prefixes.
func coalescePrefixes(prefixes []netip.Prefix) []netip.Prefix {
	if len(prefixes) == 0 {
		return nil
	}
	intervals := policygroup.PrefixesToIntervals(prefixes)
	out := make([]netip.Prefix, 0, len(intervals))
	for _, iv := range intervals {
		if iv.Lo.Is4() {
			loB := iv.Lo.As4()
			hiB := iv.Hi.As4()
			out = append(out, ipv4RangeToPrefixes(
				binary.BigEndian.Uint32(loB[:]),
				binary.BigEndian.Uint32(hiB[:]),
			)...)
			continue
		}
		out = append(out, ipv6RangeToPrefixes(iv.Lo, iv.Hi)...)
	}
	return out
}

// parseCompanionMD5 extracts a single 32-hex MD5 digest from an RIR companion
// .md5 file in either observed syntax:
//   - BSD style: `MD5 (<filename>) = <32hex>`
//   - GNU/ARIN style: `<32hex>  <filename>` or `<32hex> <filename>` or `<32hex>`
//
// Empty, oversized (>4 KiB), multi-line, or malformed files are refused.
func parseCompanionMD5(raw []byte) ([16]byte, error) {
	var zero [16]byte
	if len(raw) > maxRIRMD5Bytes {
		return zero, errors.Join(errRIRMD5Malformed, errors.New("companion MD5 file exceeds 4 KiB cap"))
	}

	var nonEmpty []string
	for rawLine := range bytes.SplitSeq(raw, []byte{'\n'}) {
		trimmed := strings.TrimSpace(string(rawLine))
		if trimmed == "" {
			continue
		}
		nonEmpty = append(nonEmpty, trimmed)
	}
	if len(nonEmpty) != 1 {
		return zero, errors.Join(errRIRMD5Malformed, errors.New("companion MD5 file must contain exactly one digest line"))
	}
	line := nonEmpty[0]

	var digestText string
	if afterPrefix, isBSD := strings.CutPrefix(line, "MD5 ("); isBSD {
		_, rhs, ok := strings.Cut(afterPrefix, ") = ")
		if !ok {
			return zero, errors.Join(errRIRMD5Malformed, errors.New("malformed BSD MD5 line"))
		}
		digestText = strings.TrimSpace(rhs)
	} else {
		parts := strings.Fields(line)
		if len(parts) < 1 {
			return zero, errors.Join(errRIRMD5Malformed, errors.New("empty MD5 line"))
		}
		if len(parts) > 2 {
			return zero, errors.Join(errRIRMD5Malformed, errors.New("ambiguous tokens in MD5 line"))
		}
		digestText = parts[0]
	}

	if len(digestText) != 32 {
		return zero, errors.Join(errRIRMD5Malformed, errors.New("MD5 digest must be 32 hex characters"))
	}
	decoded, err := hex.DecodeString(digestText)
	if err != nil {
		return zero, errors.Join(errRIRMD5Malformed, err)
	}
	if len(decoded) != 16 {
		return zero, errors.Join(errRIRMD5Malformed, errors.New("MD5 digest must decode to 16 bytes"))
	}
	var sum [16]byte
	copy(sum[:], decoded)
	return sum, nil
}
