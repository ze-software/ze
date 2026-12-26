// Design: docs/architecture/resolve.md -- IRR resolution CLI
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var irrOperations = []string{opASSet, "prefix"}

func cmdIRR(ctx context.Context, args []string) int {
	if len(args) > 0 && isHelp(args[0]) {
		irrUsage()
		return exitOK
	}

	fs := flag.NewFlagSet("ze resolve irr", flag.ContinueOnError)
	serverFlag := fs.String("server", "", "IRR whois server (required)")
	fs.Usage = func() { irrUsage() }

	if err := fs.Parse(args); err != nil {
		return exitError
	}

	remaining := fs.Args()
	if len(remaining) < 2 {
		irrUsage()
		return exitError
	}

	op := remaining[0]
	name := remaining[1]

	if strings.TrimSpace(*serverFlag) == "" {
		var fix textbuf.Buffer
		fix.Str("ze ")
		if !HasOfflineDNSServer() {
			fix.Str(`--system-name-server "`).Str(exampleNameServerFlagVal).Str(`" `)
		}
		fix.Str(formatOfflineResolveSubcommand("irr", "--server", irr.SuggestedWhoisServer, op, name))
		refusal := opererr.New(
			"ze resolve irr: --server is required",
			"Ze contacts no whois server that the command does not name",
			fix.String(),
		)
		_, _ = os.Stderr.WriteString("error: " + refusal.Error() + "\n")
		return exitError
	}

	subCmd := formatOfflineResolveSubcommand("irr", "--server", *serverFlag, op, name)
	var addrCmd textbuf.Buffer
	addrCmd.Str("ze resolve irr --server 192.0.2.1 ").Str(op).Byte(' ').Str(name)
	cleanupDNS, dnsErr := InitOfflineDNS(OfflineDNSOptions{
		OfflineCommand:        subCmd,
		OfflineAddressCommand: addrCmd.String(),
	})
	if dnsErr != nil {
		_, _ = os.Stderr.WriteString("error: " + dnsErr.Error() + "\n")
		return exitError
	}
	defer cleanupDNS()

	c, err := irr.NewIRR(*serverFlag)
	if err != nil {
		_, _ = os.Stderr.WriteString("error: " + err.Error() + "\n")
		return exitError
	}
	// Offline commands run on the operator's workstation without router config.
	c.SetSourceAddress("auto")

	switch op {
	case opASSet:
		asns, err := c.ResolveASSet(ctx, name)
		if err != nil {
			writeResolveCLIError(err)
			return exitError
		}
		if len(asns) == 0 {
			fmt.Fprintf(os.Stderr, "no members found for %s\n", name)
			return exitError
		}
		for _, asn := range asns {
			fmt.Printf("AS%d\n", asn)
		}

	case "prefix":
		pl, err := c.LookupPrefixes(ctx, name)
		if err != nil {
			writeResolveCLIError(err)
			return exitError
		}
		if pl.Empty() {
			fmt.Fprintf(os.Stderr, "no prefixes found for %s\n", name)
			return exitError
		}
		for _, p := range pl.IPv4 {
			fmt.Println(p)
		}
		for _, p := range pl.IPv6 {
			fmt.Println(p)
		}

	default:
		fmt.Fprintf(os.Stderr, "unknown irr operation: %s\n", op)
		fmt.Fprintf(os.Stderr, "valid operations: %s\n", textbuf.Join(irrOperations, ", "))
		return exitError
	}

	return exitOK
}

func writeResolveCLIError(err error) {
	if opErr, ok := errors.AsType[*opererr.Error](err); ok {
		_, _ = os.Stderr.WriteString("error: " + opErr.Error() + "\n")
		return
	}
	fmt.Fprintf(os.Stderr, "error: %v\n", err)
}

func irrUsage() {
	p := helpfmt.Page{
		Command:   "ze resolve irr",
		ShortHelp: "IRR AS-SET expansion and prefix lookup",
		Usage:     []string{"ze resolve irr --server <host> <operation> <as-set-name>"},
		Sections: []helpfmt.HelpSection{
			{Title: usageSectionOperations, Entries: []helpfmt.HelpEntry{
				{Name: "as-set <name>", Desc: "Expand AS-SET to member ASNs"},
				{Name: "prefix <name>", Desc: "Lookup announced prefixes for AS-SET"},
			}},
			{Title: usageSectionFlags, Entries: []helpfmt.HelpEntry{
				{Name: "--server <host>", Desc: "IRR whois server (required; port 43 when omitted)"},
			}},
		},
		Examples: []string{
			"ze resolve irr --server rr.ntt.net as-set AS-EXAMPLE",
			"ze resolve irr --server rr.ntt.net prefix AS-EXAMPLE",
		},
	}
	p.WriteErr()
}
