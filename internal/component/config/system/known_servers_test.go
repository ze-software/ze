// Design: docs/architecture/config/yang-config-design.md -- well-known public DNS server suggestions
// Related: register_known_servers.go -- single declaration of DNS, PeeringDB, and RIR suggestions

package system

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
)

// VALIDATES: spec-no-built-in-servers section 3 -- every suggested DNS address
// is a valid IP address, appears once with no duplicates, carries a non-empty
// comment matching the 40 entries of section 3, and registers alongside the
// PeeringDB and RIR delegation-source suggestions.
// PREVENTS: malformed, duplicate, missing, or uncommented DNS suggestions.
func TestKnownDNSServers(t *testing.T) {
	values := knownDNSServerValues()
	require.Len(t, values, 40, "spec section 3 defines 10 groups of 4 DNS addresses")

	seen := make(map[string]bool, len(values))
	for _, raw := range values {
		addr, err := netip.ParseAddr(raw)
		require.NoErrorf(t, err, "DNS suggestion %q must parse as an IP address", raw)
		assert.Equal(t, addr.String(), raw, "DNS suggestion %q must be in canonical form", raw)
		assert.Falsef(t, seen[raw], "DNS suggestion %q appears more than once", raw)
		seen[raw] = true

		comment := describeKnownDNSServer(raw)
		assert.NotEmptyf(t, comment, "DNS suggestion %q must have a comment", raw)
	}

	assert.Equal(t, "Google. No filtering, except rare legal or security blocks", describeKnownDNSServer("8.8.8.8"))
	assert.Equal(t, "Cloudflare. No filtering", describeKnownDNSServer("1.1.1.1"))
	assert.Equal(t, "Cloudflare. Blocks malware and phishing", describeKnownDNSServer("1.1.1.2"))
	assert.Equal(t, "Quad9. Blocks malware, checks DNSSEC", describeKnownDNSServer("9.9.9.9"))
	assert.Equal(t, "Quad9. No malware blocking, checks DNSSEC", describeKnownDNSServer("9.9.9.10"))
	assert.Equal(t, "Cisco OpenDNS. Filters by the settings of the account", describeKnownDNSServer("208.67.222.222"))
	assert.Equal(t, "AdGuard. Blocks advertising and trackers", describeKnownDNSServer("94.140.14.14"))
	assert.Equal(t, "AdGuard. No filtering", describeKnownDNSServer("94.140.14.140"))
	assert.Equal(t, "DNS4EU. Blocks malware and phishing, and what a court orders", describeKnownDNSServer("86.54.11.1"))
	assert.Equal(t, "DNS4EU. No filtering, except court orders", describeKnownDNSServer("86.54.11.100"))
	assert.Empty(t, describeKnownDNSServer("192.0.2.53"), "unlisted address must return empty description")

	reg := yang.NewValidatorRegistry()
	config.RegisterValidators(reg)
	reg.MergeGlobalCompletions()

	dnsValidator := reg.Get(knownDNSServersValidatorName)
	require.NotNil(t, dnsValidator)
	assert.Nil(t, dnsValidator.ValidateFn, "DNS suggestion must refuse nothing")
	require.NotNil(t, dnsValidator.CompleteFn)
	require.NotNil(t, dnsValidator.DescribeFn)
	assert.Len(t, dnsValidator.CompleteFn(), 40)

	pdbValidator := reg.Get(knownPeeringDBURLsValidatorName)
	require.NotNil(t, pdbValidator)
	assert.Nil(t, pdbValidator.ValidateFn, "PeeringDB suggestion must refuse nothing")
	assert.Equal(t, []string{KnownPeeringDBURL}, pdbValidator.CompleteFn())
	assert.Equal(t, knownPeeringDBComment, pdbValidator.DescribeFn(KnownPeeringDBURL))

	rirValidator := reg.Get(delegationSourceURLValidator)
	require.NotNil(t, rirValidator)
	assert.NotNil(t, rirValidator.ValidateFn, "delegation-source-url must preserve its existing ValidateFn")
	require.NotNil(t, rirValidator.CompleteFn)
	require.NotNil(t, rirValidator.DescribeFn)
	rirURLs := rirValidator.CompleteFn()
	require.Len(t, rirURLs, 5)
	for _, src := range KnownRIRDelegationSources() {
		assert.Contains(t, rirURLs, src.URL)
		assert.Equal(t, src.Name, rirValidator.DescribeFn(src.URL))
	}
}
