// Design: docs/architecture/resolve.md -- Team Cymru ASN resolution CLI
package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/ze-software/ze/internal/component/resolve/cymru"
	resolveDNS "github.com/ze-software/ze/internal/component/resolve/dns"
	asnpkg "github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const usageSectionFlags = "Flags"
const usageSectionOperations = "Operations"

func cmdCymru(args []string) int {
	if len(args) > 0 && isHelp(args[0]) {
		cymruUsage()
		return exitOK
	}

	fs := flag.NewFlagSet("ze resolve cymru", flag.ContinueOnError)
	zoneFlag := fs.String("zone", "", "AS lookup DNS zone (required)")
	dnsServer := fs.String("dns-server", "", "DNS server address for TXT queries (required offline)")
	fs.Usage = func() { cymruUsage() }

	if err := fs.Parse(args); err != nil {
		return exitError
	}

	remaining := fs.Args()
	if len(remaining) < 2 || remaining[0] != "asn-name" {
		cymruUsage()
		return exitError
	}

	// The operator types the AS number in the notation they read it in.
	number, err := asnpkg.Parse(remaining[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: invalid ASN: %s\n", remaining[1])
		return exitError
	}

	dnsArg := strings.TrimSpace(*dnsServer)
	if dnsArg == "" {
		dnsArg = "192.0.2.53"
	}
	var fix textbuf.Buffer
	fix.Str("ze resolve cymru --zone ").Str(cymru.KnownZone).
		Str(" --dns-server ").Str(dnsArg).
		Str(" asn-name ").Str(remaining[1])

	if strings.TrimSpace(*zoneFlag) == "" {
		refusal := opererr.New(
			"ze resolve cymru: --zone is required",
			"Ze contacts no AS name lookup service that the command does not name",
			fix.String(),
		)
		_, _ = os.Stderr.WriteString("error: " + refusal.Error() + "\n")
		return exitError
	}

	cfg := resolveDNS.ResolverConfig{}
	cfg.Servers = localServers(*dnsServer)

	dns := resolveDNS.NewResolver(cfg)
	defer dns.Close()

	// ResolveTXTWithin, as the daemon's Cymru asks: a server failure is an
	// error here, not "no name found".
	r, err := cymru.New(*zoneFlag, dns.ResolveTXTWithin, nil)
	if err != nil {
		refusal := opererr.Wrap(
			err,
			"ze resolve cymru: invalid --zone",
			"Ze contacts no AS name lookup service without a valid DNS zone",
			fix.String(),
		)
		_, _ = os.Stderr.WriteString("error: " + refusal.Error() + "\n")
		return exitError
	}

	name, err := r.LookupASNName(context.Background(), number)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitError
	}

	if name == "" {
		fmt.Fprintf(os.Stderr, "no name found for AS%d\n", number)
		return exitError
	}

	fmt.Println(name)

	return exitOK
}

func cymruUsage() {
	p := helpfmt.Page{
		Command:   "ze resolve cymru",
		ShortHelp: "Team Cymru ASN-to-name resolution",
		Usage:     []string{"ze resolve cymru --zone <domain> --dns-server <host> asn-name <asn>"},
		Sections: []helpfmt.HelpSection{
			{Title: usageSectionOperations, Entries: []helpfmt.HelpEntry{
				{Name: "asn-name <asn>", Desc: "Resolve ASN to organization name"},
			}},
			{Title: usageSectionFlags, Entries: []helpfmt.HelpEntry{
				{Name: "--zone <domain>", Desc: "AS lookup DNS zone (required)"},
				{Name: "--dns-server <host>", Desc: "DNS server address for TXT queries (required offline)"},
			}},
		},
		Examples: []string{
			"ze resolve cymru --zone asn.cymru.com --dns-server 8.8.8.8 asn-name 13335",
			"ze resolve cymru --zone asn.cymru.com --dns-server 8.8.8.8 asn-name 65001",
		},
	}
	p.WriteErr()
}
