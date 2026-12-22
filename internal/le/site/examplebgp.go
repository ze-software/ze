// Design: docs/contributing/gh-pages.md -- validate published routing examples with their enclosing configuration.
// Related: examplecontext.go prepares individual fences, examplecredentials.go issues temporary identities.
package site

import (
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	siteRoutingPeer = siteBGPStart + `peer transit-a {
    connection { local { ip 192.0.2.1; } remote { ip 192.0.2.2; } }
`
	siteRoutingASN      = "asn { local 64500; remote 64501; }"
	siteRoutingFamilies = `family {
    ipv4/unicast { prefix { maximum 1000; } }
    ipv6/unicast { prefix { maximum 1000; } }
}
`
	siteRedistBGP  = siteBGPStart + siteTransitPeer + "}\n"
	siteRedistISIS = "isis { net 49.0001.0000.0000.0001.00; }\n"
	siteOSPFArea   = `areas { area 0.0.0.0 { area-type normal; } }
interfaces { interface eth0 { area 0.0.0.0; } }
`
	siteRedistOSPF  = "ospf {\nrouter-id 10.0.0.1;\n" + siteOSPFArea
	siteRedistPPPoE = `interface { ethernet eth0 { } }
pppoe { enabled true; interface eth0 { } }
`
)

// siteRoutingInput supplies the peer, probe or credentials the guide says
// to configure first. The validator receives every setting in the excerpt.
func siteRoutingInput(kind, body string) (string, error) {
	switch kind {
	case "ze-routing-redist-bgp":
		return siteRedistributionExample(body, siteRedistBGP)
	case "ze-routing-redist-ospf":
		return siteRedistributionExample(body, siteRedistOSPF+"}\n")
	case "ze-routing-redist-bgp-isis":
		return siteRedistributionExample(body, siteRedistBGP+siteRedistISIS)
	case "ze-routing-redist-bgp-isis-ospf":
		const ospf = siteRedistOSPF + "address-family { ipv6 {\n" + siteOSPFArea + "} } }\n"
		return siteRedistributionExample(body, siteRedistBGP+siteRedistISIS+ospf)
	case "ze-routing-redist-bgp-pppoe":
		return siteRedistributionExample(body, siteRedistBGP+siteRedistPPPoE)
	case "ze-routing-drain":
		return siteDrainExample(body)
	case "ze-routing-session":
		session, err := siteExampleInsert(body, siteRoutingASN, "session {")
		if err != nil {
			return "", err
		}
		return siteRoutingPeer + session + "\n}\n}\n", nil
	case "ze-routing-family", "ze-routing-capability":
		header := "family {"
		families := ""
		if kind == "ze-routing-capability" {
			header = "capability {"
			families = siteRoutingFamilies
		}
		if _, err := siteExampleInsert(body, "", header); err != nil {
			return "", err
		}
		return siteRoutingPeer + "session {\n" + siteRoutingASN + "\n" + families + body + "\n}\n}\n}\n", nil
	case "ze-routing-probe":
		if !strings.HasPrefix(siteExampleStart(body), "on-up ") {
			if _, err := siteExampleInsert(body, "", "ip-setup {"); err != nil {
				return "", err
			}
		}
		return siteBGPStart + siteTransitPeer + `healthcheck {
    probe dns {
        command "dig @127.0.0.1 example.com +short"
        group hc-dns
` + body + "\n}\n}\n}\n", nil
	case "ze-routing-rtr":
		if _, err := siteExampleInsert(body, "", "bgp {"); err != nil {
			return "", err
		}
		identity, err := siteIssuedIdentity("rtr-router", []net.IP{net.IPv4(192, 0, 2, 2)}, false)
		if err != nil {
			return "", err
		}
		var input textbuf.Buffer
		input.Str("pki {\n    ca rtr-ca { certificate ").Str(identity.ca).
			Str("; }\n    certificate rtr-router { certificate ").Str(identity.certificate).
			Str("; private-key ").Str(identity.key).Str("; }\n}\n").Str(body)
		return input.String(), nil
	default:
		return "", fmt.Errorf("unknown routing example label %q", kind)
	}
}

// The drain excerpt sets one value per protocol and tells the reader to merge
// it into a configured one. Each protocol must open its own line, in order.
func siteDrainExample(body string) (string, error) {
	pending := []struct{ header, context string }{
		{"bgp {", "router-id 192.0.2.1;"},
		{"ospf {", "router-id 10.0.0.1;\n" + siteOSPFArea},
		{"isis {", "net 49.0001.0000.0000.0001.00;"},
	}
	var input strings.Builder
	for line := range strings.Lines(body) {
		if len(pending) > 0 && strings.HasPrefix(line, pending[0].header) {
			configured, err := siteExampleInsert(line, pending[0].context, pending[0].header)
			if err != nil {
				return "", err
			}
			line = configured
			pending = pending[1:]
		}
		input.WriteString(line)
	}
	if len(pending) > 0 {
		return "", fmt.Errorf("expected a line opening with %q in the drain example", pending[0].header)
	}
	return input.String(), nil
}

// Some examples define an import policy before the redistribution rules.
// Keep that policy and all comments in the input sent to Ze.
func siteRedistributionExample(body, context string) (string, error) {
	rest := body
	for line := range strings.Lines(body) {
		if strings.HasPrefix(strings.TrimSpace(line), "redistribute {") {
			if _, err := siteExampleInsert(rest, "", "redistribute {"); err != nil {
				return "", err
			}
			return context + body, nil
		}
		rest = rest[len(line):]
	}
	return "", errors.New("missing redistribute block in routing example")
}
