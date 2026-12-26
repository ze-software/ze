// Design: docs/architecture/resolve.md -- DNS resolution CLI
package cli

import (
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

	resolveDNS "github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var dnsOperations = []string{"a", "aaaa", "txt", "ptr"}

func cmdDNS(args []string) int {
	if len(args) > 0 && isHelp(args[0]) {
		dnsUsage()
		return exitOK
	}

	fs := flag.NewFlagSet("ze resolve dns", flag.ContinueOnError)
	dnsServer := fs.String("server", "", "DNS server IP address (overrides --system-name-server, env, and local ze.conf)")
	dnssec := fs.String("dnssec", "", "DNSSEC validation: "+strings.Join(resolveDNS.ValidationModes(), "|")+" (default off)")
	fs.Usage = func() { dnsUsage() }

	if err := fs.Parse(args); err != nil {
		return exitError
	}
	// The empty flag means the operator named no mode, which the resolver reads
	// as off. Every other word MUST be one the resolver acts on: an unlisted
	// one is refused here rather than carried in and ignored.
	if *dnssec != "" && !slices.Contains(resolveDNS.ValidationModes(), *dnssec) {
		dnsUsage()
		return exitError
	}

	remaining := fs.Args()
	if len(remaining) < 2 {
		dnsUsage()
		return exitError
	}

	op := remaining[0]
	name := remaining[1]

	var servers []resolveDNS.Server
	var addrCmd textbuf.Buffer
	addrCmd.Str("ze resolve dns --server ").Str(exampleDNSServerIP).Byte(' ').Str(op).Byte(' ').Str(name)

	if strings.TrimSpace(*dnsServer) == "" {
		res, err := ResolveOfflineNameServers(OfflineDNSOptions{})
		if err != nil {
			_, _ = os.Stderr.WriteString("error: " + err.Error() + "\n")
			return exitError
		}
		if len(res.Servers) == 0 {
			var subCmd textbuf.Buffer
			subCmd.Str("resolve dns ").Str(op).Byte(' ').Str(name)
			refusal := network.NoServerError(name, network.NoServerSpec{
				Reason:                network.NoServerOfflineCommand,
				OfflineCommand:        subCmd.String(),
				OfflineAddressCommand: addrCmd.String(),
			})
			_, _ = os.Stderr.WriteString("error: " + refusal.Error() + "\n")
			return exitError
		}
		servers = res.Servers
	} else {
		srv, err := ValidateServerIPFlag(*dnsServer, addrCmd.String())
		if err != nil {
			_, _ = os.Stderr.WriteString("error: " + err.Error() + "\n")
			return exitError
		}
		servers = []resolveDNS.Server{srv}
	}

	cfg := resolveDNS.ResolverConfig{DNSSECValidation: *dnssec}
	resolver := resolveDNS.NewResolver(cfg)
	resolver.SetServerEntries(servers)
	defer resolver.Close()

	var records []string
	var err error

	switch op {
	case "a":
		records, err = resolver.ResolveA(name)
	case "aaaa":
		records, err = resolver.ResolveAAAA(name)
	case "txt":
		records, err = resolver.ResolveTXT(name)
	case "ptr":
		records, err = resolver.ResolvePTR(name)
	default:
		fmt.Fprintf(os.Stderr, "unknown dns operation: %s\n", op)
		fmt.Fprintf(os.Stderr, "valid operations: %s\n", textbuf.Join(dnsOperations, ", "))
		return exitError
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitError
	}

	for _, r := range records {
		fmt.Println(r)
	}

	return exitOK
}

func dnsUsage() {
	p := helpfmt.Page{
		Command:   "ze resolve dns",
		ShortHelp: "DNS record queries",
		Usage:     []string{"ze resolve dns [--server <ip>] <operation> <hostname|address>"},
		Sections: []helpfmt.HelpSection{
			{Title: usageSectionOperations, Entries: []helpfmt.HelpEntry{
				{Name: "a <hostname>", Desc: "IPv4 address records"},
				{Name: "aaaa <hostname>", Desc: "IPv6 address records"},
				{Name: "txt <hostname>", Desc: "TXT records"},
				{Name: "ptr <address>", Desc: "Reverse DNS (PTR) records"},
			}},
			{Title: usageSectionFlags, Entries: []helpfmt.HelpEntry{
				{Name: "--server <ip>", Desc: "DNS server IP address (optional; overrides --system-name-server, env, and local ze.conf)"},
				{Name: "--dnssec <mode>", Desc: "DNSSEC validation: off|permissive|strict (default off)"},
			}},
		},
		Examples: []string{
			"ze resolve dns --server 8.8.8.8 a example.com",
			"ze resolve dns --server 8.8.8.8 aaaa example.com",
			"ze resolve dns --server 8.8.8.8 txt example.com",
			"ze resolve dns --server 8.8.8.8 ptr 8.8.8.8",
		},
	}
	p.WriteErr()
}
