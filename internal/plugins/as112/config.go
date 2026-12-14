// Design: docs/architecture/dns/as112.md -- as112 config parse + validation
// RFC: standards/rfc/short/rfc7534.md -- address-family single-stack option (Section 3.4)

package as112

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/dnsserver"
	"github.com/ze-software/ze/internal/core/policygroup"
)

// maxHostnameLen is the DNS label length limit (spec Boundary Tests table).
// maxFacilityLen/maxLocationLen are chosen so the combined "facility, location"
// TXT string (finding M3) stays well under the 255-byte single-TXT-string wire
// limit and the assembled response stays under 512 octets -- proven by
// TestHostnameTXT_TotalResponseUnder512, not by this arithmetic alone.
const (
	maxHostnameLen = 63
	maxFacilityLen = 100
	maxLocationLen = 100
)

// enumeration: gated by TestAddressFamiliesMatchTheModel
const (
	addressFamilyBoth     = "both"
	addressFamilyIPv4Only = "ipv4-only"
	addressFamilyIPv6Only = "ipv6-only"
)

// validAddressFamilies is the one place Go names the address families: each
// word selects which anycast addresses hostAddresses registers and which
// covering prefixes familiesFor announces. The enumeration at
// service/as112/address-family in ze-as112-conf.yang offers the same words to
// an operator, and TestAddressFamiliesMatchTheModel holds the two together,
// because neither side can be derived from the other (ai/rules/principles.md).
var validAddressFamilies = map[string]bool{
	addressFamilyBoth:     true,
	addressFamilyIPv4Only: true,
	addressFamilyIPv6Only: true,
}

// addressFamilyNames answers the words validAddressFamilies holds, sorted, for
// a refusal that names what an operator may write.
func addressFamilyNames() []string {
	return slices.Sorted(maps.Keys(validAddressFamilies))
}

// as112DefaultASN is the origin AS a redistributed AS112 covering prefix carries
// when the operator does not set `asn`: the well-known AS112 number (RFC 7534
// Section 3.2). The redistribute source models an AS112 virtual router, so 112
// is the natural default; an operator or private ASN is an explicit override.
const as112DefaultASN uint32 = 112

// configValueTrue is the canonical boolean-true spelling in config leaf values.
const configValueTrue = "true"

// maxCommunities bounds the community leaf-list so the COMMUNITIES attribute on
// the covering-prefix UPDATE cannot grow past the BGP message-size limit.
// Mirrored by `max-elements 32` on the community leaf-list in ze-as112-conf.yang;
// enforced here because the config validator does not enforce leaf-list
// cardinality for this leaf. TestMaxCommunitiesMatchesYANG guards the two against
// drift, so change both together.
const maxCommunities = 32

// as112Config is the parsed, validated configuration.
type as112Config struct {
	Enabled       bool
	AddressFamily string
	Hostname      string
	Facility      string
	Location      string
	Access        as112Access
	// ASN is the origin AS the redistributed covering prefixes carry as a
	// single-ASN AS_PATH (default as112DefaultASN). Used only by the
	// redistribute producer, never by the DNS server.
	ASN uint32
	// Community is the optional standard BGP community list (each packed
	// asn<<16|value) the redistributed covering prefixes carry. Parsed via
	// attribute.ParseCommunity so well-known names (nopeer/no-export, RFC
	// 1997/3765) as well as AA:NN are accepted.
	Community []uint32
	// Watchdog gates announcement on serving state: when true (default) the
	// covering prefixes are announced only while the DNS node is serving (RFC
	// 7534 Section 3.3); false announces as soon as enabled + imported.
	Watchdog bool
	// Secure holds the optional DNS-over-TLS (RFC 7858) and DNS-over-HTTPS (RFC
	// 8484) listener configuration; both bind the anycast addresses on their own
	// ports and share the tls cert material.
	Secure dnsserver.SecureConfig
}

const configRootService = "service"

// defaultConfig is what an absent section runs: disabled, with the YANG
// defaults and an unrestricted source access policy (with on-box exceptions).
func defaultConfig() as112Config {
	return as112Config{
		AddressFamily: addressFamilyBoth,
		Access:        defaultAS112Access(),
		ASN:           as112DefaultASN,
		Watchdog:      true,
		Secure:        dnsserver.DefaultSecureConfig(),
	}
}

// parseConfig reads a single combined JSON snapshot (used by doctor and unit
// tests). A running plugin receives service and policy as separate sections in
// parseAS112Sections.
func parseConfig(data string) (as112Config, error) {
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return defaultConfig(), fmt.Errorf("as112 config: unmarshal: %w", err)
	}
	return parseAS112(root, policygroup.FromSection(configvalue.Section(policy.RootName, root)))
}

// parseAS112 validates every field of service.as112 against groups. An
// empty/missing service.as112 container yields defaultConfig (disabled).
func parseAS112(root map[string]any, groups policygroup.Lookup) (as112Config, error) {
	cfg := defaultConfig()
	svc, ok := asMap(root, configRootService)
	if !ok {
		return cfg, nil
	}
	a, ok := asMap(svc, "as112")
	if !ok {
		return cfg, nil
	}

	if v, ok := asString(a, "enabled"); ok {
		cfg.Enabled = v == configValueTrue
	}

	if v, ok := asString(a, "address-family"); ok {
		if !validAddressFamilies[v] {
			return cfg, fmt.Errorf("as112: address-family %q invalid (%s)", v, strings.Join(addressFamilyNames(), "|"))
		}
		cfg.AddressFamily = v
	}

	if v, ok := asString(a, "hostname"); ok {
		if len(v) > maxHostnameLen {
			return cfg, fmt.Errorf("as112: hostname %d octets, max %d", len(v), maxHostnameLen)
		}
		cfg.Hostname = v
	}

	if v, ok := asString(a, "facility"); ok {
		if len(v) > maxFacilityLen {
			return cfg, fmt.Errorf("as112: facility %d octets, max %d", len(v), maxFacilityLen)
		}
		cfg.Facility = v
	}

	if v, ok := asString(a, "location"); ok {
		if len(v) > maxLocationLen {
			return cfg, fmt.Errorf("as112: location %d octets, max %d", len(v), maxLocationLen)
		}
		cfg.Location = v
	}

	access, err := buildAS112Access(a, groups)
	if err != nil {
		return cfg, err
	}
	cfg.Access = access

	// asn: origin AS for the redistribute path. The default (as112DefaultASN) is
	// applied above; a present value must be a valid 4-byte ASN (0 is reserved).
	if v, ok := asString(a, "asn"); ok {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil || n == 0 {
			return cfg, fmt.Errorf("as112: asn %q invalid (expected 1..4294967295)", v)
		}
		cfg.ASN = uint32(n) //nolint:gosec // G115: bounded by ParseUint bitSize=32
	}

	// community: optional BGP communities for the redistribute path. The
	// canonical parser accepts well-known names (nopeer/no-export) and AA:NN
	// alike (RFC 1997/3765); config time is where a malformed value is rejected,
	// not emit time.
	comms := asStringList(a, "community")
	if len(comms) > maxCommunities {
		return cfg, fmt.Errorf("as112: %d communities exceeds max %d", len(comms), maxCommunities)
	}
	for _, s := range comms {
		c, err := attribute.ParseCommunity(s)
		if err != nil {
			return cfg, fmt.Errorf("as112: community %q invalid: %w", s, err)
		}
		cfg.Community = append(cfg.Community, c)
	}

	// watchdog: health gate. The default (true) is applied above; mirror the
	// enabled leaf's boolean parse (YANG `type boolean` rejects non-true/false
	// values upstream).
	if v, ok := asString(a, "watchdog"); ok {
		cfg.Watchdog = v == configValueTrue
	}

	// tls (DoT) + doh (DoH) listener config: shared parse, native-mirror port
	// validation. Defaults were seeded above via DefaultSecureConfig.
	if err := dnsserver.ParseSecureLeaves(a, &cfg.Secure, "as112"); err != nil {
		return cfg, err
	}

	return cfg, nil
}

func asMap(m map[string]any, key string) (map[string]any, bool) {
	v, ok := m[key].(map[string]any)
	return v, ok
}

func asString(m map[string]any, key string) (string, bool) {
	v, ok := m[key].(string)
	return v, ok
}

// asStringList reads a leaf-list, which arrives as a JSON array of strings or
// a single string.
func asStringList(m map[string]any, key string) []string {
	switch v := m[key].(type) {
	case []any:
		var out []string
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		if v != "" {
			return []string{v}
		}
	}
	return nil
}
