// Design: docs/architecture/config/yang-config-design.md -- Stored address-group dataset codec
// Related: setname.go -- DatasetFamilyMax bound shared across owners
// Related: pointer.go -- pointer referencing a dataset by its SHA-256 digest
// Related: consumer.go -- consumer reader verifying stored datasets

package policygroup

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/ze-software/ze/pkg/zefs"
)

// The dataset value, version 1. Integers are big-endian. Times are Unix
// seconds, UTC, and 0 means unset.
//
//	offset  size  field
//	0       1     version (1)
//	1       1     raw-families bitmap (bit 0 = IPv4, bit 1 = IPv6)
//	2       8     fetched-at    int64
//	10      8     validated-at  int64
//	18      8     stale-since   int64
//	26      2     group length L1, then L1 bytes
//	.       2     source-kind length L2, then L2 bytes
//	.       2     source-key length L3, then L3 bytes
//	.       4     ipv4 count N4, then N4 prefixes
//	.       4     ipv6 count N6, then N6 prefixes
//	.       32    SHA-256 over every byte before it
//
//	prefix: 1 byte of prefix length in bits, then the ceil(bits/8)
//	significant bytes of the masked address, as BGP NLRI writes a prefix.
const (
	// FamilyBitIPv4 marks IPv4 presence in a dataset's raw family bitmap.
	FamilyBitIPv4 uint8 = 1 << 0
	// FamilyBitIPv6 marks IPv6 presence in a dataset's raw family bitmap.
	FamilyBitIPv6 uint8 = 1 << 1

	familyBitsMask = FamilyBitIPv4 | FamilyBitIPv6

	// DatasetPrefix is the state-store listing prefix of all stored datasets.
	DatasetPrefix = "meta/address-group/data/"

	datasetVersion      = 1
	datasetTimesLen     = 3 * 8
	datasetDigestLen    = sha256.Size
	datasetFixedLen     = 1 + 1 + datasetTimesLen + 2 + 2 + 2 + 4 + 4 + datasetDigestLen
	datasetNameMax      = 512
	datasetSourceKeyMax = 4096
)

// Named errors a dataset encode or decode can return. A consumer treats each
// decode refusal as an unusable stored copy, never as an empty group.
var (
	ErrDatasetTruncated = errors.New("policygroup dataset: value is truncated")
	ErrDatasetDigest    = errors.New("policygroup dataset: digest does not match the content")
	ErrDatasetVersion   = errors.New("policygroup dataset: unknown format version")
	ErrDatasetMalformed = errors.New("policygroup dataset: value is malformed")
	ErrDatasetIdentity  = errors.New("policygroup dataset: value names another group or digest than its key")
	ErrDatasetTooLarge  = errors.New("policygroup dataset: over the stored size bound")
)

// DatasetInput is what the address-group owner passes to NewDataset: the
// validated raw (uninverted) prefix lists, source identity metadata, and
// timestamps of one sourced address-group.
type DatasetInput struct {
	Group       string
	SourceKind  string
	SourceKey   string
	RawFamilies uint8
	IPv4        []netip.Prefix
	IPv6        []netip.Prefix
	FetchedAt   time.Time
	ValidatedAt time.Time
	StaleSince  time.Time
}

// Dataset is a validated raw address-group dataset. Only NewDataset and
// DecodeDataset return one, so every Dataset encodes within zefs.DatasetValueMax
// and its prefix lists satisfy DatasetFamilyMax. The slices IPv4 and IPv6
// return are the dataset's own and MUST NOT be modified. Safe for concurrent
// reads.
type Dataset struct {
	group       string
	sourceKind  string
	sourceKey   string
	rawFamilies uint8
	ipv4        []netip.Prefix
	ipv6        []netip.Prefix
	fetchedAt   time.Time
	validatedAt time.Time
	staleSince  time.Time
	encodedLen  int
}

// NewDataset validates in and returns the Dataset it describes. If RawFamilies
// is zero, it is populated automatically from the non-empty IPv4 and IPv6
// slices (leaving 0 for a complete empty DNS negative result). Any family over
// DatasetFamilyMax, wrong-family or unmasked prefix, or total size over
// zefs.DatasetValueMax is refused whole.
func NewDataset(in DatasetInput) (Dataset, error) {
	if !ValidName(in.Group) {
		return Dataset{}, fmt.Errorf("%w: invalid group name %q", ErrDatasetMalformed, in.Group)
	}
	if len(in.Group) > datasetNameMax {
		return Dataset{}, fmt.Errorf("%w: group name is %d bytes", ErrDatasetTooLarge, len(in.Group))
	}
	if in.SourceKind == "" {
		return Dataset{}, fmt.Errorf("%w: empty source kind", ErrDatasetMalformed)
	}
	if len(in.SourceKind) > datasetNameMax {
		return Dataset{}, fmt.Errorf("%w: source kind is %d bytes", ErrDatasetTooLarge, len(in.SourceKind))
	}
	if in.SourceKey == "" {
		return Dataset{}, fmt.Errorf("%w: empty source key", ErrDatasetMalformed)
	}
	if len(in.SourceKey) > datasetSourceKeyMax {
		return Dataset{}, fmt.Errorf("%w: source key is %d bytes", ErrDatasetTooLarge, len(in.SourceKey))
	}
	if len(in.IPv4) > DatasetFamilyMax {
		return Dataset{}, fmt.Errorf("%w: %s holds %d IPv4 and %d IPv6 prefixes, over %d per family",
			ErrDatasetTooLarge, in.Group, len(in.IPv4), len(in.IPv6), DatasetFamilyMax)
	}
	if len(in.IPv6) > DatasetFamilyMax {
		return Dataset{}, fmt.Errorf("%w: %s holds %d IPv4 and %d IPv6 prefixes, over %d per family",
			ErrDatasetTooLarge, in.Group, len(in.IPv4), len(in.IPv6), DatasetFamilyMax)
	}
	rawFamilies := in.RawFamilies
	if rawFamilies == 0 {
		if len(in.IPv4) > 0 {
			rawFamilies |= FamilyBitIPv4
		}
		if len(in.IPv6) > 0 {
			rawFamilies |= FamilyBitIPv6
		}
	}
	if err := validateRawFamilies(rawFamilies, len(in.IPv4), len(in.IPv6)); err != nil {
		return Dataset{}, err
	}
	size := datasetFixedLen + len(in.Group) + len(in.SourceKind) + len(in.SourceKey)
	for _, prefix := range in.IPv4 {
		if !prefix.IsValid() {
			return Dataset{}, fmt.Errorf("%w: %s IPv4 list holds an invalid prefix", ErrDatasetMalformed, in.Group)
		}
		if !prefix.Addr().Is4() {
			return Dataset{}, fmt.Errorf("%w: %s IPv4 list holds %s", ErrDatasetMalformed, in.Group, prefix)
		}
		if prefix.Masked() != prefix {
			return Dataset{}, fmt.Errorf("%w: %s IPv4 prefix %s carries host bits", ErrDatasetMalformed, in.Group, prefix)
		}
		size += 1 + significantBytes(prefix.Bits())
	}
	for _, prefix := range in.IPv6 {
		if !prefix.IsValid() {
			return Dataset{}, fmt.Errorf("%w: %s IPv6 list holds an invalid prefix", ErrDatasetMalformed, in.Group)
		}
		if !prefix.Addr().Is6() {
			return Dataset{}, fmt.Errorf("%w: %s IPv6 list holds %s", ErrDatasetMalformed, in.Group, prefix)
		}
		if prefix.Masked() != prefix {
			return Dataset{}, fmt.Errorf("%w: %s IPv6 prefix %s carries host bits", ErrDatasetMalformed, in.Group, prefix)
		}
		size += 1 + significantBytes(prefix.Bits())
	}
	if size > zefs.DatasetValueMax {
		return Dataset{}, fmt.Errorf("%w: %s holds %d IPv4 and %d IPv6 prefixes, %d bytes stored, over %d",
			ErrDatasetTooLarge, in.Group, len(in.IPv4), len(in.IPv6), size, zefs.DatasetValueMax)
	}
	for _, at := range []time.Time{in.FetchedAt, in.ValidatedAt, in.StaleSince} {
		if at.IsZero() {
			continue
		}
		if at.Unix() <= 0 {
			return Dataset{}, fmt.Errorf("%w: time %s is not after the Unix epoch", ErrDatasetMalformed, at)
		}
	}
	return Dataset{
		group:       in.Group,
		sourceKind:  in.SourceKind,
		sourceKey:   in.SourceKey,
		rawFamilies: rawFamilies,
		ipv4:        in.IPv4,
		ipv6:        in.IPv6,
		fetchedAt:   storedTime(in.FetchedAt),
		validatedAt: storedTime(in.ValidatedAt),
		staleSince:  storedTime(in.StaleSince),
		encodedLen:  size,
	}, nil
}

// Group returns the address-group name the dataset belongs to.
func (d Dataset) Group() string { return d.group }

// SourceKind returns the registered source kind (node name) that produced d.
func (d Dataset) SourceKind() string { return d.sourceKind }

// SourceKey returns the canonical source identity string that produced d.
func (d Dataset) SourceKey() string { return d.sourceKey }

// RawFamilies returns the raw family presence bitmap.
func (d Dataset) RawFamilies() uint8 { return d.rawFamilies }

// HasIPv4 reports whether IPv4 was present in the raw dataset.
func (d Dataset) HasIPv4() bool { return d.rawFamilies&FamilyBitIPv4 != 0 }

// HasIPv6 reports whether IPv6 was present in the raw dataset.
func (d Dataset) HasIPv6() bool { return d.rawFamilies&FamilyBitIPv6 != 0 }

// IPv4 returns the raw IPv4 prefixes. The caller MUST NOT modify the slice.
func (d Dataset) IPv4() []netip.Prefix { return d.ipv4 }

// IPv6 returns the raw IPv6 prefixes. The caller MUST NOT modify the slice.
func (d Dataset) IPv6() []netip.Prefix { return d.ipv6 }

// FetchedAt returns when the dataset's members were fetched.
func (d Dataset) FetchedAt() time.Time { return d.fetchedAt }

// ValidatedAt returns when the dataset was last confirmed current.
func (d Dataset) ValidatedAt() time.Time { return d.validatedAt }

// StaleSince returns when refreshes first failed; zero means current.
func (d Dataset) StaleSince() time.Time { return d.staleSince }

// EncodedLen returns the exact byte length WriteTo writes.
func (d Dataset) EncodedLen() int { return d.encodedLen }

// WriteTo encodes the dataset into buf starting at off and returns the number
// of bytes written. buf[off:] MUST have length at least EncodedLen(); WriteTo
// performs zero allocations.
func (d Dataset) WriteTo(buf []byte, off int) int {
	pos := off
	buf[pos] = datasetVersion
	pos++
	buf[pos] = d.rawFamilies
	pos++
	pos += writeDatasetTime(buf, pos, d.fetchedAt)
	pos += writeDatasetTime(buf, pos, d.validatedAt)
	pos += writeDatasetTime(buf, pos, d.staleSince)
	pos += writeDatasetString(buf, pos, d.group)
	pos += writeDatasetString(buf, pos, d.sourceKind)
	pos += writeDatasetString(buf, pos, d.sourceKey)
	pos += writeDatasetFamily(buf, pos, d.ipv4)
	pos += writeDatasetFamily(buf, pos, d.ipv6)
	digest := sha256.Sum256(buf[off:pos])
	pos += copy(buf[pos:], digest[:])
	return pos - off
}

// DatasetDigest returns the trailing SHA-256 digest of an encoded dataset.
// value MUST have been produced by WriteTo (at least sha256.Size bytes).
func DatasetDigest(value []byte) [sha256.Size]byte {
	var digest [sha256.Size]byte
	copy(digest[:], value[len(value)-datasetDigestLen:])
	return digest
}

// DecodeDataset decodes and verifies the dataset stored under key. It refuses
// any value that exceeds zefs.DatasetValueMax, is truncated, uses an unknown
// version, fails its SHA-256 digest, is structurally malformed, or names a
// different group or digest than key.
func DecodeDataset(key string, value []byte) (Dataset, error) {
	if len(value) > zefs.DatasetValueMax {
		return Dataset{}, fmt.Errorf("%w: %d bytes", ErrDatasetTooLarge, len(value))
	}
	if len(value) < datasetFixedLen {
		return Dataset{}, fmt.Errorf("%w: %d bytes, under the %d every dataset holds", ErrDatasetTruncated, len(value), datasetFixedLen)
	}
	if value[0] != datasetVersion {
		return Dataset{}, fmt.Errorf("%w: %d", ErrDatasetVersion, value[0])
	}
	body := value[:len(value)-datasetDigestLen]
	digest := sha256.Sum256(body)
	if !bytes.Equal(digest[:], value[len(body):]) {
		return Dataset{}, ErrDatasetDigest
	}
	rawFamilies := value[1]
	if rawFamilies&^familyBitsMask != 0 {
		return Dataset{}, fmt.Errorf("%w: raw families bitmap 0x%02x has unknown bits", ErrDatasetMalformed, rawFamilies)
	}
	reader := datasetReader{body: body, pos: 2}
	var times [3]time.Time
	for i := range times {
		seconds, err := reader.uint64()
		if err != nil {
			return Dataset{}, err
		}
		if int64(seconds) < 0 {
			return Dataset{}, fmt.Errorf("%w: negative timestamp %d", ErrDatasetMalformed, int64(seconds))
		}
		times[i] = timeOrZero(int64(seconds))
	}
	group, err := reader.text(datasetNameMax)
	if err != nil {
		return Dataset{}, err
	}
	if !ValidName(group) {
		return Dataset{}, fmt.Errorf("%w: invalid group name %q", ErrDatasetMalformed, group)
	}
	sourceKind, err := reader.text(datasetNameMax)
	if err != nil {
		return Dataset{}, err
	}
	if sourceKind == "" {
		return Dataset{}, fmt.Errorf("%w: empty source kind", ErrDatasetMalformed)
	}
	sourceKey, err := reader.text(datasetSourceKeyMax)
	if err != nil {
		return Dataset{}, err
	}
	if sourceKey == "" {
		return Dataset{}, fmt.Errorf("%w: empty source key", ErrDatasetMalformed)
	}
	ipv4, err := reader.family(net.IPv4len)
	if err != nil {
		return Dataset{}, err
	}
	ipv6, err := reader.family(net.IPv6len)
	if err != nil {
		return Dataset{}, err
	}
	if reader.pos != len(reader.body) {
		return Dataset{}, fmt.Errorf("%w: %d trailing bytes after the IPv6 list", ErrDatasetMalformed, len(reader.body)-reader.pos)
	}
	if err := validateRawFamilies(rawFamilies, len(ipv4), len(ipv6)); err != nil {
		return Dataset{}, err
	}
	named := zefs.KeyAddressGroupDataset.Key(group, hex.EncodeToString(digest[:]))
	if named != key {
		return Dataset{}, fmt.Errorf("%w: value is %s, key is %s", ErrDatasetIdentity, named, key)
	}
	return Dataset{
		group:       group,
		sourceKind:  sourceKind,
		sourceKey:   sourceKey,
		rawFamilies: rawFamilies,
		ipv4:        ipv4,
		ipv6:        ipv6,
		fetchedAt:   times[0],
		validatedAt: times[1],
		staleSince:  times[2],
		encodedLen:  len(value),
	}, nil
}

// DatasetKey returns the state key for group and lower-case hex SHA-256 digest.
func DatasetKey(group, digest string) (string, error) {
	if !ValidName(group) {
		return "", fmt.Errorf("%w: invalid group name %q", ErrDatasetMalformed, group)
	}
	if len(group) > datasetNameMax {
		return "", fmt.Errorf("%w: group name is %d bytes", ErrDatasetTooLarge, len(group))
	}
	if !isHexDigest(digest) {
		return "", fmt.Errorf("%w: digest %q is not 64 lower-case hex digits", ErrDatasetMalformed, digest)
	}
	return zefs.KeyAddressGroupDataset.Key(group, digest), nil
}

// DatasetKeyGroup extracts the group name from a dataset key under
// DatasetPrefix, returning false if key does not carry exactly group and
// digest segments.
func DatasetKeyGroup(key string) (string, bool) {
	rest, found := strings.CutPrefix(key, DatasetPrefix)
	if !found {
		return "", false
	}
	group, digest, hasSep := strings.Cut(rest, "/")
	if !hasSep {
		return "", false
	}
	if group == "" {
		return "", false
	}
	if digest == "" {
		return "", false
	}
	if strings.Contains(digest, "/") {
		return "", false
	}
	return group, true
}

func validateRawFamilies(rawFamilies uint8, v4Count, v6Count int) error {
	if rawFamilies&^familyBitsMask != 0 {
		return fmt.Errorf("%w: raw families bitmap 0x%02x has unknown bits", ErrDatasetMalformed, rawFamilies)
	}
	hasV4 := rawFamilies&FamilyBitIPv4 != 0
	if hasV4 != (v4Count > 0) {
		return fmt.Errorf("%w: raw IPv4 bit %t disagrees with %d IPv4 prefixes", ErrDatasetMalformed, hasV4, v4Count)
	}
	hasV6 := rawFamilies&FamilyBitIPv6 != 0
	if hasV6 != (v6Count > 0) {
		return fmt.Errorf("%w: raw IPv6 bit %t disagrees with %d IPv6 prefixes", ErrDatasetMalformed, hasV6, v6Count)
	}
	return nil
}

func significantBytes(bits int) int {
	return (bits + 7) / 8
}

func storedTime(at time.Time) time.Time {
	if at.IsZero() {
		return time.Time{}
	}
	return time.Unix(at.Unix(), 0).UTC()
}

func timeOrZero(seconds int64) time.Time {
	if seconds == 0 {
		return time.Time{}
	}
	return time.Unix(seconds, 0).UTC()
}

func writeDatasetTime(buf []byte, off int, at time.Time) int {
	var seconds int64
	if !at.IsZero() {
		seconds = at.Unix()
	}
	binary.BigEndian.PutUint64(buf[off:], uint64(seconds))
	return 8
}

func writeDatasetString(buf []byte, off int, text string) int {
	binary.BigEndian.PutUint16(buf[off:], uint16(len(text)))
	return 2 + copy(buf[off+2:], text)
}

func writeDatasetFamily(buf []byte, off int, prefixes []netip.Prefix) int {
	binary.BigEndian.PutUint32(buf[off:], uint32(len(prefixes)))
	pos := off + 4
	for _, prefix := range prefixes {
		bits := prefix.Bits()
		buf[pos] = byte(bits)
		pos++
		masked := prefix.Masked().Addr()
		if masked.Is4() {
			address := masked.As4()
			pos += copy(buf[pos:], address[:significantBytes(bits)])
			continue
		}
		address := masked.As16()
		pos += copy(buf[pos:], address[:significantBytes(bits)])
	}
	return pos - off
}

type datasetReader struct {
	body []byte
	pos  int
}

func (r *datasetReader) take(size int) ([]byte, error) {
	if size > len(r.body)-r.pos {
		return nil, fmt.Errorf("%w: %d bytes needed at offset %d, %d left", ErrDatasetTruncated, size, r.pos, len(r.body)-r.pos)
	}
	field := r.body[r.pos : r.pos+size]
	r.pos += size
	return field, nil
}

func (r *datasetReader) uint64() (uint64, error) {
	field, err := r.take(8)
	if err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint64(field), nil
}

func (r *datasetReader) text(limit int) (string, error) {
	field, err := r.take(2)
	if err != nil {
		return "", err
	}
	length := int(binary.BigEndian.Uint16(field))
	if length > limit {
		return "", fmt.Errorf("%w: field length %d exceeds %d", ErrDatasetMalformed, length, limit)
	}
	field, err = r.take(length)
	if err != nil {
		return "", err
	}
	return string(field), nil
}

func (r *datasetReader) family(addressLen int) ([]netip.Prefix, error) {
	field, err := r.take(4)
	if err != nil {
		return nil, err
	}
	count := int(binary.BigEndian.Uint32(field))
	if count > DatasetFamilyMax {
		return nil, fmt.Errorf("%w: %d prefixes in one family, over %d", ErrDatasetMalformed, count, DatasetFamilyMax)
	}
	if count > len(r.body)-r.pos {
		return nil, fmt.Errorf("%w: %d prefixes announced, %d bytes left", ErrDatasetTruncated, count, len(r.body)-r.pos)
	}
	prefixes := make([]netip.Prefix, 0, count)
	for range count {
		prefix, err := r.prefix(addressLen)
		if err != nil {
			return nil, err
		}
		prefixes = append(prefixes, prefix)
	}
	return prefixes, nil
}

func (r *datasetReader) prefix(addressLen int) (netip.Prefix, error) {
	field, err := r.take(1)
	if err != nil {
		return netip.Prefix{}, err
	}
	bits := int(field[0])
	if bits > addressLen*8 {
		return netip.Prefix{}, fmt.Errorf("%w: prefix length %d in a %d-byte family", ErrDatasetMalformed, bits, addressLen)
	}
	field, err = r.take(significantBytes(bits))
	if err != nil {
		return netip.Prefix{}, err
	}
	var address [net.IPv6len]byte
	copy(address[:], field)
	addr := netip.AddrFrom16(address)
	if addressLen == net.IPv4len {
		addr = netip.AddrFrom4([4]byte(address[:net.IPv4len]))
	}
	prefix := netip.PrefixFrom(addr, bits)
	if prefix.Masked() != prefix {
		return netip.Prefix{}, fmt.Errorf("%w: %s carries host bits", ErrDatasetMalformed, prefix)
	}
	return prefix, nil
}
