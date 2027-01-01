// Design: docs/architecture/rib/unified-locrib.md -- bgp-rpki publishes its ROACache to the shared policy seam
// Related: rpki.go -- validateOriginForPolicy, startSessions
// Related: ../../reactor/rfc8893_egress_validation_test.go -- export policy asking the seam
//
// RFC naming: untagged -- the seam's answers alone: no export policy runs here. The RFC8893-1-1 tags are in reactor/rfc8893_egress_validation_test.go.

package rpki

import (
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

// TestRPKIPluginPublishesOriginValidatorSeam proves what the seam answers, not
// that export policy asks it.
//
// VALIDATES: the shared ribpolicy origin-validator seam, set to
// validateOriginForPolicy over a live ROACache, answers RFC 6811 Section 2
// states (Valid, Invalid, NotFound, maxLength, AS 0 VRP, and OriginNone for
// AS_SET) when the plugin is active and ValidationNotValidated when it is not.
// PREVENTS: a policy member reading a wrong state, or a state from a plugin
// that no longer validates.
func TestRPKIPluginPublishesOriginValidatorSeam(t *testing.T) {
	t.Cleanup(func() { ribpolicy.SetOriginValidator(nil) })

	rp := &rPKIPlugin{
		cache: newROACache(),
	}
	_, ipnet, err := net.ParseCIDR("198.51.100.0/24")
	require.NoError(t, err)
	rp.cache.Add(VRP{Prefix: *ipnet, MaxLength: 24, ASN: 65001})

	_, as0Net, err := net.ParseCIDR("192.0.2.0/24")
	require.NoError(t, err)
	rp.cache.Add(VRP{Prefix: *as0Net, MaxLength: 24, ASN: 0})

	rp.active.Store(true)
	ribpolicy.SetOriginValidator(rp.validateOriginForPolicy)

	pfx := netip.MustParsePrefix("198.51.100.0/24")
	require.Equal(t, ribpolicy.ValidationValid, ribpolicy.ValidateOrigin(pfx, 65001))
	require.Equal(t, ribpolicy.ValidationInvalid, ribpolicy.ValidateOrigin(pfx, 65099))
	// More-specific prefix exceeding VRP maxLength (25 > 24) is Invalid.
	require.Equal(t, ribpolicy.ValidationInvalid, ribpolicy.ValidateOrigin(netip.MustParsePrefix("198.51.100.0/25"), 65001))
	// AS_SET (OriginNone) covered by a VRP is Invalid; uncovered is NotFound.
	require.Equal(t, ribpolicy.ValidationInvalid, ribpolicy.ValidateOrigin(pfx, ribpolicy.OriginNone))
	require.Equal(t, ribpolicy.ValidationNotFound, ribpolicy.ValidateOrigin(netip.MustParsePrefix("203.0.113.0/24"), ribpolicy.OriginNone))
	// AS 0 VRP rejects any origin AS including 0.
	require.Equal(t, ribpolicy.ValidationInvalid, ribpolicy.ValidateOrigin(netip.MustParsePrefix("192.0.2.0/24"), 65001))
	require.Equal(t, ribpolicy.ValidationInvalid, ribpolicy.ValidateOrigin(netip.MustParsePrefix("192.0.2.0/24"), 0))
	require.Equal(t, ribpolicy.ValidationNotFound, ribpolicy.ValidateOrigin(netip.MustParsePrefix("203.0.113.0/24"), 65001))

	// Inactive plugin stops answering validation states (fail closed to NotValidated).
	rp.active.Store(false)
	require.Equal(t, ribpolicy.ValidationNotValidated, ribpolicy.ValidateOrigin(pfx, 65001))
}
