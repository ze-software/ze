// Design: docs/architecture/resolve.md -- Team Cymru ASN name resolution
// Related: ../dns/resolver.go -- DNS resolver used for TXT queries
// Related: known_servers.go -- single declaration of the suggested Team Cymru zone
//
// Package cymru resolves AS numbers to organization names and IP addresses to
// origin ASNs via DNS TXT queries under an explicitly configured DNS zone.
// Query format: TXT AS<asn>.<zone>., <rev4>.origin.<zone>., <rev6>.origin6.<zone>.
// Response format: "ASN | CC | RIR | Date | LABEL - Org Name, CC"
//
// Uses the shared resolve/cache for 1h TTL caching. DNS keeps its own
// TTL-from-response cache underneath.
package cymru

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/resolve/cache"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// defaultCacheTTL is the cache duration for Cymru results.
const defaultCacheTTL = time.Hour

// MaxZoneLength is the maximum permitted length of an AS-lookup DNS zone.
// A DNS name has at most 253 characters, and a reversed IPv6 address with
// ".origin6." consumes 72 characters (63 + 9), leaving 181 characters.
const MaxZoneLength = 181

// maxDNSLabelLength is the RFC 1035 per-label length limit (63 octets).
const maxDNSLabelLength = 63

// ErrEmptyZone is returned when New receives an empty or
// whitespace-only DNS zone.
var ErrEmptyZone = errors.New("cymru: AS lookup zone is required")

// validateZone checks that zone is a valid DNS domain name of 1 to
// MaxZoneLength characters (matching the system/asn-lookup/zone YANG type).
func validateZone(zone string) error {
	if strings.TrimSpace(zone) == "" {
		return ErrEmptyZone
	}
	if len(zone) > MaxZoneLength {
		return fmt.Errorf("cymru: AS lookup zone length %d exceeds maximum %d", len(zone), MaxZoneLength)
	}
	trimmed := strings.TrimSuffix(zone, ".")
	if trimmed == "" {
		return fmt.Errorf("cymru: invalid AS lookup zone %q: empty domain name", zone)
	}
	for label := range strings.SplitSeq(trimmed, ".") {
		if label == "" {
			return fmt.Errorf("cymru: invalid AS lookup zone %q: label length must be 1..%d", zone, maxDNSLabelLength)
		}
		if len(label) > maxDNSLabelLength {
			return fmt.Errorf("cymru: invalid AS lookup zone %q: label length must be 1..%d", zone, maxDNSLabelLength)
		}
		if !isZoneLabelAlnum(label[0]) {
			return fmt.Errorf("cymru: invalid AS lookup zone %q: labels must start and end with an ASCII letter or digit", zone)
		}
		if !isZoneLabelAlnum(label[len(label)-1]) {
			return fmt.Errorf("cymru: invalid AS lookup zone %q: labels must start and end with an ASCII letter or digit", zone)
		}
		for i := range len(label) {
			b := label[i]
			if !isZoneLabelAlnum(b) && b != '-' {
				return fmt.Errorf("cymru: invalid AS lookup zone %q: invalid character %q", zone, b)
			}
		}
	}
	return nil
}

func isZoneLabelAlnum(b byte) bool {
	if b >= 'a' && b <= 'z' {
		return true
	}
	if b >= 'A' && b <= 'Z' {
		return true
	}
	return b >= '0' && b <= '9'
}

// TXTResolver is a function that resolves TXT records for a DNS name. It
// MUST answer a name that does not exist as no records and no error, and a
// query it could not complete as an error: dns.Resolver.ResolveTXTWithin is
// that function, and it ends the query at ctx's deadline.
type TXTResolver func(ctx context.Context, name string) ([]string, error)

// CymruResolver resolves AS numbers to organization names via DNS TXT queries
// under its configured zone. Safe for concurrent use.
type CymruResolver struct {
	zone       string
	resolveTXT TXTResolver
	cache      *cache.Cache[string]
}

// New creates a Cymru resolver querying under zone. An empty, overlong, or
// malformed zone is refused with an error without issuing any DNS query.
// If c is nil, a default 1h TTL cache is created.
func New(zone string, resolveTXT TXTResolver, c *cache.Cache[string]) (*CymruResolver, error) {
	if err := validateZone(zone); err != nil {
		return nil, err
	}
	if c == nil {
		c = cache.New[string](defaultCacheTTL)
	}
	return &CymruResolver{
		zone:       strings.TrimSuffix(zone, "."),
		resolveTXT: resolveTXT,
		cache:      c,
	}, nil
}

// Zone returns the normalized DNS zone this resolver queries (without trailing dot).
func (r *CymruResolver) Zone() string {
	return r.zone
}

// ClearCache empties the resolver's cache, address origins and AS names alike,
// and returns the number of entries it removed. Safe for concurrent use.
func (r *CymruResolver) ClearCache() int {
	return r.cache.Clear()
}

// ClearCachedAddress removes the cached origin of addr, and returns how many
// entries it removed: 0 or 1. The AS name the origin pointed at stays cached:
// it belongs to the AS, not to the address. Safe for concurrent use.
func (r *CymruResolver) ClearCachedAddress(addr netip.Addr) int {
	if r.cache.Delete(originKeyPrefix + addr.String()) {
		return 1
	}
	return 0
}

// originKeyPrefix starts the cache key of an address origin.
const originKeyPrefix = "origin:"

// originCacheKey is the key LookupOrigin caches the origin of ip under. An
// address is keyed in its canonical text, so 2001:DB8::1 and 2001:db8:0::1
// share one entry and ClearCachedAddress finds it under either spelling. Text
// that is not an address is keyed as given.
func originCacheKey(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return originKeyPrefix + ip
	}
	return originKeyPrefix + addr.String()
}

// LookupASNName returns the organization name for the given ASN.
//
// It has three answers, and a caller branches on each: a name; "" and no
// error when Team Cymru names nothing for the AS number (no TXT record: a
// private, documentation or unallocated AS number answers NXDOMAIN); and an
// error when the name could not be learned (the TXT query failed, or its
// answer is not the record format Team Cymru publishes). "Nobody names this
// AS" and "I could not find out" are never reported as each other. Only a
// name is cached, so an AS Team Cymru does not name is asked again on the
// next lookup. The lookup ends at ctx's deadline when the TXT resolver
// honors it, as the hub's does (cmd/ze/hub/main_system.go newResolvers).
func (r *CymruResolver) LookupASNName(ctx context.Context, asn uint32) (string, error) {
	key := "asn:" + textbuf.StringUint32(asn)

	// Check cache first.
	if name, ok := r.cache.Get(key); ok {
		return name, nil
	}

	var qb textbuf.Buffer
	query := qb.Str("AS").Uint32(asn).Byte('.').Str(r.zone).Byte('.').String()

	records, err := r.resolveTXT(ctx, query)
	if err != nil {
		return "", fmt.Errorf("team cymru name of AS%d: %w", asn, err)
	}

	if len(records) == 0 {
		return "", nil
	}

	name, ok := parseASNName(records[0])
	if !ok {
		return "", fmt.Errorf("team cymru name of AS%d: unreadable answer %q", asn, records[0])
	}

	r.cache.Set(key, name)

	return name, nil
}

// Origin holds the result of an IP-to-ASN origin lookup.
type Origin struct {
	ASN    uint32
	Prefix string
	Name   string
}

// LookupOrigin returns the origin ASN, prefix, and name for an IP address.
// Uses DNS TXT queries: <reversed-IP>.origin.<zone>. (IPv4) or
// <reversed-IP>.origin6.<zone>. (IPv6).
// Response format: "ASN | prefix | CC | RIR | Date"
// Returns (zero Origin, nil) on any failure -- graceful degradation.
func (r *CymruResolver) LookupOrigin(ctx context.Context, ip string) (Origin, error) {
	key := originCacheKey(ip)

	if name, ok := r.cache.Get(key); ok {
		return parseOriginCached(name), nil
	}

	query := buildOriginQuery(ip, r.zone)
	if query == "" {
		return Origin{}, nil
	}

	records, err := r.resolveTXT(ctx, query)
	if err != nil || len(records) == 0 {
		return Origin{}, nil //nolint:nilerr // graceful degradation
	}

	o := parseOriginResponse(records[0])
	if o.ASN == 0 {
		return Origin{}, nil
	}

	// A name the lookup could not learn leaves the origin unnamed, and the
	// origin is not cached, so the next lookup asks for the name again. The
	// origin itself was answered, and this method already answers a failed
	// origin query as no origin (above), so the pipe it serves shows what it
	// has rather than nothing.
	name, nameErr := r.LookupASNName(ctx, o.ASN)
	if nameErr != nil {
		return o, nil //nolint:nilerr // the origin was learned; only its name was not (see above)
	}
	o.Name = name

	// Cache as "ASN|prefix|name" for compact storage.
	var b textbuf.Buffer
	b.Uint32(o.ASN).Byte('|').Str(o.Prefix).Byte('|').Str(o.Name)
	r.cache.Set(key, b.String())

	return o, nil
}

func buildOriginQuery(ip, zone string) string {
	if zone == "" {
		return ""
	}
	if strings.Contains(ip, ":") {
		return buildOrigin6Query(ip, zone)
	}
	return buildOrigin4Query(ip, zone)
}

func buildOrigin4Query(ip, zone string) string {
	parts := strings.Split(ip, ".")
	if len(parts) != 4 {
		return ""
	}
	var b textbuf.Buffer
	b.Str(parts[3]).Byte('.').Str(parts[2]).Byte('.').Str(parts[1]).Byte('.').Str(parts[0])
	b.Str(".origin.").Str(zone).Byte('.')
	return b.String()
}

func buildOrigin6Query(ip, zone string) string {
	// Expand IPv6 to full form, then reverse nibbles.
	addr := net.ParseIP(ip)
	if addr == nil {
		return ""
	}
	addr = addr.To16()
	if addr == nil {
		return ""
	}
	var b textbuf.Buffer
	b.Grow(128)
	for i, octet := range slices.Backward(addr) {
		lo := octet & 0x0f
		hi := octet >> 4
		b.Byte("0123456789abcdef"[lo]).Byte('.')
		b.Byte("0123456789abcdef"[hi])
		if i > 0 {
			b.Byte('.')
		}
	}
	b.Str(".origin6.").Str(zone).Byte('.')
	return b.String()
}

// parseOriginResponse parses a Cymru origin TXT response.
// Format: "ASN | prefix | CC | RIR | Date".
func parseOriginResponse(txt string) Origin {
	parts := strings.Split(txt, " | ")
	if len(parts) < 2 {
		return Origin{}
	}
	asn := parseUint32(strings.TrimSpace(parts[0]))
	prefix := strings.TrimSpace(parts[1])
	return Origin{ASN: asn, Prefix: prefix}
}

func parseUint32(s string) uint32 {
	var n uint64
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + uint64(c-'0')
		if n > math.MaxUint32 {
			return 0
		}
	}
	return uint32(n)
}

func parseOriginCached(s string) Origin {
	parts := strings.SplitN(s, "|", 3)
	if len(parts) < 3 {
		return Origin{}
	}
	return Origin{
		ASN:    parseUint32(parts[0]),
		Prefix: parts[1],
		Name:   parts[2],
	}
}

// parseASNName extracts the organization name from a Team Cymru TXT response.
// Format: "ASN | CC | RIR | Date | LABEL - Org Name, CC"
// Returns the org name portion (after " - " and before ", CC" if present),
// or the full label if no dash separator exists.
func parseASNName(txt string) (string, bool) {
	if txt == "" {
		return "", false
	}

	parts := strings.Split(txt, " | ")
	if len(parts) < 5 {
		return "", false
	}

	label := strings.TrimSpace(parts[4])
	if label == "" {
		return "", false
	}

	// Try to extract "Org Name" from "LABEL - Org Name, CC" format.
	if _, after, found := strings.Cut(label, " - "); found {
		// Strip trailing ", CC" (country code suffix).
		if name, _, found := strings.CutLast(after, ", "); found {
			return name, true
		}

		return after, true
	}

	// No dash separator -- return full label (e.g., "CLOUDFLARENET").
	return label, true
}
