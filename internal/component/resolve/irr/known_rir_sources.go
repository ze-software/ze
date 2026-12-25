// Design: docs/architecture/resolve.md -- single declaration of known RIR delegation file URLs
// Related: rir.go -- RIR delegation table tokens, parser, and fetcher
// Related: internal/component/config/system/register_known_servers.go -- completion suggestions

package irr

// KnownRIRDelegationSource describes one well-known RIR delegation file URL
// offered by completion, cited in refusal fix lines, and read by
// `./le data asn-delegation update`.
type KnownRIRDelegationSource struct {
	Registry string
	Name     string
	URL      string
}

// knownRIRDelegationSources is the single declaration in the daemon tree of
// the five public RIR delegated-extended statistics URLs. No client falls back
// to these addresses when the operator omits them.
var knownRIRDelegationSources = []KnownRIRDelegationSource{
	{
		Registry: registryRIPE,
		Name:     "RIPE NCC",
		URL:      "https://ftp.ripe.net/pub/stats/ripencc/delegated-ripencc-extended-latest",
	},
	{
		Registry: registryARIN,
		Name:     "ARIN",
		URL:      "https://ftp.arin.net/pub/stats/arin/delegated-arin-extended-latest",
	},
	{
		Registry: registryAPNIC,
		Name:     "APNIC",
		URL:      "https://ftp.apnic.net/pub/stats/apnic/delegated-apnic-extended-latest",
	},
	{
		Registry: registryAFRINIC,
		Name:     "AFRINIC",
		URL:      "https://ftp.afrinic.net/pub/stats/afrinic/delegated-afrinic-extended-latest",
	},
	{
		Registry: registryLACNIC,
		Name:     "LACNIC",
		URL:      "https://ftp.lacnic.net/pub/stats/lacnic/delegated-lacnic-extended-latest",
	},
}

// KnownRIRDelegationSources returns a copy of the five well-known RIR
// delegation-source URLs and registry names.
func KnownRIRDelegationSources() []KnownRIRDelegationSource {
	out := make([]KnownRIRDelegationSource, len(knownRIRDelegationSources))
	copy(out, knownRIRDelegationSources)
	return out
}

// SuggestedRIRDelegationURL returns the suggested public delegation file URL
// for registry, or "" when registry is unknown.
func SuggestedRIRDelegationURL(registry string) string {
	for _, src := range knownRIRDelegationSources {
		if src.Registry == registry {
			return src.URL
		}
	}
	return ""
}
