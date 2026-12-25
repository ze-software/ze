// Design: docs/architecture/config/yang-config-design.md -- known server suggestions for DNS, PeeringDB, RIR delegation sources, and AS-lookup zones
// Related: register.go -- system component startup registrations
// Related: internal/component/config/yang/validator_registry.go -- RegisterSuggestion

package system

import (
	"slices"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/resolve/cymru"
	resolveirr "github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/component/resolve/peeringdb"
)

const (
	knownDNSServersValidatorName    = "known-dns-servers"
	knownPeeringDBURLsValidatorName = "known-peeringdb-urls"
	knownASNLookupZonesValidator    = "known-asn-lookup-zones"
	delegationSourceURLValidator    = "delegation-source-url"
)

// KnownPeeringDBURL re-exports the single declaration of the public PeeringDB
// API base URL from resolve/peeringdb.
const KnownPeeringDBURL = peeringdb.KnownURL

const knownPeeringDBComment = "PeeringDB. Free and public"

type knownDNSGroup struct {
	comment   string
	addresses []string
}

// knownDNSGroups holds the single declaration of the 40 well-known public DNS
// resolver addresses offered by completion on system name-server,
// service dns-resolver forward server, and container instance name-server.
var knownDNSGroups = []knownDNSGroup{
	{
		comment:   "Google. No filtering, except rare legal or security blocks",
		addresses: []string{"8.8.8.8", "8.8.4.4", "2001:4860:4860::8888", "2001:4860:4860::8844"},
	},
	{
		comment:   "Cloudflare. No filtering",
		addresses: []string{"1.1.1.1", "1.0.0.1", "2606:4700:4700::1111", "2606:4700:4700::1001"},
	},
	{
		comment:   "Cloudflare. Blocks malware and phishing",
		addresses: []string{"1.1.1.2", "1.0.0.2", "2606:4700:4700::1112", "2606:4700:4700::1002"},
	},
	{
		comment:   "Quad9. Blocks malware, checks DNSSEC",
		addresses: []string{"9.9.9.9", "149.112.112.112", "2620:fe::fe", "2620:fe::9"},
	},
	{
		comment:   "Quad9. No malware blocking, checks DNSSEC",
		addresses: []string{"9.9.9.10", "149.112.112.10", "2620:fe::10", "2620:fe::fe:10"},
	},
	{
		comment:   "Cisco OpenDNS. Filters by the settings of the account",
		addresses: []string{"208.67.222.222", "208.67.220.220", "2620:119:35::35", "2620:119:53::53"},
	},
	{
		comment:   "AdGuard. Blocks advertising and trackers",
		addresses: []string{"94.140.14.14", "94.140.15.15", "2a10:50c0::ad1:ff", "2a10:50c0::ad2:ff"},
	},
	{
		comment:   "AdGuard. No filtering",
		addresses: []string{"94.140.14.140", "94.140.14.141", "2a10:50c0::1:ff", "2a10:50c0::2:ff"},
	},
	{
		comment:   "DNS4EU. Blocks malware and phishing, and what a court orders",
		addresses: []string{"86.54.11.1", "86.54.11.201", "2a13:1001::86:54:11:1", "2a13:1001::86:54:11:201"},
	},
	{
		comment:   "DNS4EU. No filtering, except court orders",
		addresses: []string{"86.54.11.100", "86.54.11.200", "2a13:1001::86:54:11:100", "2a13:1001::86:54:11:200"},
	},
}

// KnownRIRDelegationSource re-exports the single declaration from resolve/irr.
type KnownRIRDelegationSource = resolveirr.KnownRIRDelegationSource

// KnownRIRDelegationSources returns a copy of the five well-known RIR
// delegation-source URLs and registry names from their single declaration in
// resolve/irr.
func KnownRIRDelegationSources() []KnownRIRDelegationSource {
	return resolveirr.KnownRIRDelegationSources()
}

func init() {
	configyang.RegisterSuggestion(knownDNSServersValidatorName, knownDNSServerValues, describeKnownDNSServer)
	configyang.RegisterSuggestion(knownPeeringDBURLsValidatorName, knownPeeringDBURLValues, describeKnownPeeringDBURL)
	configyang.RegisterSuggestion(knownASNLookupZonesValidator, knownASNLookupZoneValues, describeKnownASNLookupZone)
	// delegation-source-url already carries ValidateFn in config/validators_register.go;
	// MergeGlobalCompletions preserves ValidateFn while attaching CompleteFn and DescribeFn.
	configyang.RegisterSuggestion(delegationSourceURLValidator, knownRIRDelegationURLValues, describeKnownRIRDelegationURL)
}

func knownDNSServerValues() []string {
	out := make([]string, 0, len(knownDNSGroups)*4)
	for _, group := range knownDNSGroups {
		out = append(out, group.addresses...)
	}
	return out
}

func describeKnownDNSServer(value string) string {
	for _, group := range knownDNSGroups {
		if slices.Contains(group.addresses, value) {
			return group.comment
		}
	}
	// refuse-by-default: guards configyang.RegisterSuggestion -- unknown values return empty so the completer falls back to its generic label.
	return ""
}

func knownPeeringDBURLValues() []string {
	return []string{KnownPeeringDBURL}
}

func describeKnownPeeringDBURL(value string) string {
	if value == KnownPeeringDBURL {
		return knownPeeringDBComment
	}
	// refuse-by-default: guards configyang.RegisterSuggestion -- unknown values return empty so the completer falls back to its generic label.
	return ""
}

func knownRIRDelegationURLValues() []string {
	known := resolveirr.KnownRIRDelegationSources()
	out := make([]string, 0, len(known))
	for _, src := range known {
		out = append(out, src.URL)
	}
	return out
}

func describeKnownRIRDelegationURL(value string) string {
	for _, src := range resolveirr.KnownRIRDelegationSources() {
		if src.URL == value {
			return src.Name
		}
	}
	// refuse-by-default: guards configyang.RegisterSuggestion -- unknown values return empty so the completer falls back to its generic label.
	return ""
}

func knownASNLookupZoneValues() []string {
	return []string{cymru.KnownZone}
}

func describeKnownASNLookupZone(value string) string {
	if value == cymru.KnownZone {
		return cymru.KnownZoneComment
	}
	// refuse-by-default: guards configyang.RegisterSuggestion -- unknown values return empty so the completer falls back to its generic label.
	return ""
}
