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
	"github.com/ze-software/ze/internal/core/network"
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
	dnsServer := fs.String("dns-server", "", "DNS server IP address for TXT queries (overrides --system-name-server, env, and local ze.conf)")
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

	zoneForFix := strings.TrimSpace(*zoneFlag)
	if zoneForFix == "" {
		zoneForFix = cymru.KnownZone
	}

	var defaultFix textbuf.Buffer
	defaultFix.Str("ze resolve cymru --zone ").Str(zoneForFix).
		Str(" --dns-server ").Str(exampleDNSServerIP).
		Str(" asn-name ").Str(remaining[1])

	dnsArg := exampleDNSServerIP
	var explicitServer resolveDNS.Server
	hasExplicitServer := strings.TrimSpace(*dnsServer) != ""
	if hasExplicitServer {
		srv, srvErr := ValidateServerIPFlag(*dnsServer, defaultFix.String())
		if srvErr != nil {
			_, _ = os.Stderr.WriteString("error: " + srvErr.Error() + "\n")
			return exitError
		}
		explicitServer = srv
		dnsArg = srv.Address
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

	var servers []resolveDNS.Server
	if hasExplicitServer {
		servers = []resolveDNS.Server{explicitServer}
	} else {
		res, resErr := ResolveOfflineNameServers(OfflineDNSOptions{})
		if resErr != nil {
			_, _ = os.Stderr.WriteString("error: " + resErr.Error() + "\n")
			return exitError
		}
		if len(res.Servers) == 0 {
			subCmd := formatOfflineResolveSubcommand("cymru", "--zone", *zoneFlag, "asn-name", remaining[1])
			refusal := network.NoServerError(*zoneFlag, network.NoServerSpec{
				Reason:                network.NoServerOfflineCommand,
				OfflineCommand:        subCmd,
				OfflineAddressCommand: defaultFix.String(),
			})
			_, _ = os.Stderr.WriteString("error: " + refusal.Error() + "\n")
			return exitError
		}
		servers = res.Servers
	}

	dns := resolveDNS.NewResolver(resolveDNS.ResolverConfig{})
	dns.SetServerEntries(servers)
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
		Usage:     []string{"ze resolve cymru --zone <domain> [--dns-server <ip>] asn-name <asn>"},
		Sections: []helpfmt.HelpSection{
			{Title: usageSectionOperations, Entries: []helpfmt.HelpEntry{
				{Name: "asn-name <asn>", Desc: "Resolve ASN to organization name"},
			}},
			{Title: usageSectionFlags, Entries: []helpfmt.HelpEntry{
				{Name: "--zone <domain>", Desc: "AS lookup DNS zone (required)"},
				{Name: "--dns-server <ip>", Desc: "DNS server IP address for TXT queries (optional; overrides --system-name-server, env, and local ze.conf)"},
			}},
		},
		Examples: []string{
			"ze resolve cymru --zone asn.cymru.com --dns-server 8.8.8.8 asn-name 13335",
			"ze resolve cymru --zone asn.cymru.com --dns-server 8.8.8.8 asn-name 65001",
		},
	}
	p.WriteErr()
}
