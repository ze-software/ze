// Design: docs/architecture/resolve.md -- Team Cymru ASN resolution CLI
package cli

import (
	"context"
	"flag"
	"fmt"
	"os"

	asnpkg "github.com/ze-software/ze/internal/core/bgp/asn"

	"github.com/ze-software/ze/internal/component/resolve/cymru"
	resolveDNS "github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/core/helpfmt"
)

const usageSectionFlags = "Flags"
const usageSectionOperations = "Operations"

func cmdCymru(args []string) int {
	if len(args) > 0 && isHelp(args[0]) {
		cymruUsage()
		return exitOK
	}

	fs := flag.NewFlagSet("ze resolve cymru", flag.ContinueOnError)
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

	cfg := resolveDNS.ResolverConfig{}
	cfg.Servers = localServers(*dnsServer)

	dns := resolveDNS.NewResolver(cfg)
	defer dns.Close()

	// ResolveTXTWithin, as the daemon's Cymru asks: a server failure is an
	// error here, not "no name found".
	r := cymru.New(dns.ResolveTXTWithin, nil)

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
		Usage:     []string{"ze resolve cymru --dns-server <host> asn-name <asn>"},
		Sections: []helpfmt.HelpSection{
			{Title: usageSectionOperations, Entries: []helpfmt.HelpEntry{
				{Name: "asn-name <asn>", Desc: "Resolve ASN to organization name"},
			}},
			{Title: usageSectionFlags, Entries: []helpfmt.HelpEntry{
				{Name: "--dns-server <host>", Desc: "DNS server address for TXT queries (required offline)"},
			}},
		},
		Examples: []string{
			"ze resolve cymru --dns-server 8.8.8.8 asn-name 13335",
			"ze resolve cymru --dns-server 8.8.8.8 asn-name 65001",
		},
	}
	p.WriteErr()
}
