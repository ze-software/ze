// Design: docs/architecture/irr-owner.md -- single declaration of known IRRd whois servers
// Related: internal/plugins/irr/register_completion.go -- registers these servers for completion

package irr

// SuggestedWhoisServer is the single declaration of the primary known
// IRRd-speaking whois server offered by completion and cited in refusal fix
// lines. No client uses it as a default.
const SuggestedWhoisServer = "whois.radb.net"

// KnownWhoisServer describes one well-known IRRd-speaking whois server offered
// by completion on system irr server.
type KnownWhoisServer struct {
	Host    string
	Comment string
}

var knownWhoisServers = []KnownWhoisServer{
	{Host: SuggestedWhoisServer, Comment: "RADb, run by Merit. Also holds copies of other registries"},
	{Host: "rr.ntt.net", Comment: "NTT's registry"},
	{Host: "rr.arin.net", Comment: "ARIN's registry"},
}

// KnownWhoisServers returns a copy of the known IRRd-speaking whois servers.
func KnownWhoisServers() []KnownWhoisServer {
	out := make([]KnownWhoisServer, len(knownWhoisServers))
	copy(out, knownWhoisServers)
	return out
}
