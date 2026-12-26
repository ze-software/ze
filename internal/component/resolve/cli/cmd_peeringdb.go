// Design: docs/architecture/resolve.md -- PeeringDB resolution CLI
package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/ze-software/ze/internal/component/resolve/peeringdb"
	asnpkg "github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var peeringDBOperations = []string{"max-prefix", opASSet}

func cmdPeeringDB(ctx context.Context, args []string) int {
	if len(args) > 0 && isHelp(args[0]) {
		peeringDBUsage()
		return exitOK
	}

	fs := flag.NewFlagSet("ze resolve peeringdb", flag.ContinueOnError)
	urlFlag := fs.String("url", "", "PeeringDB API base URL (required)")
	fs.Usage = func() { peeringDBUsage() }

	if err := fs.Parse(args); err != nil {
		return exitError
	}

	remaining := fs.Args()
	if len(remaining) < 2 {
		peeringDBUsage()
		return exitError
	}

	op := remaining[0]
	asnStr := remaining[1]

	var fix textbuf.Buffer
	fix.Str("ze ")
	if !HasOfflineDNSServer() {
		fix.Str(`--system-name-server "`).Str(exampleNameServerFlagVal).Str(`" `)
	}
	fix.Str(formatOfflineResolveSubcommand("peeringdb", "--url", peeringdb.KnownURL, op, asnStr))

	if strings.TrimSpace(*urlFlag) == "" {
		refusal := opererr.New(
			"ze resolve peeringdb: --url is required",
			"Ze contacts no PeeringDB server that the command does not name",
			fix.String(),
		)
		_, _ = os.Stderr.WriteString("error: " + refusal.Error() + "\n")
		return exitError
	}

	// The operator types the AS number in the notation they read it in.
	number, err := asnpkg.Parse(asnStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: invalid ASN: %s\n", asnStr)
		return exitError
	}
	asn := uint64(number)

	c, err := peeringdb.NewPeeringDB(*urlFlag)
	if err != nil {
		refusal := opererr.Wrap(
			err,
			"ze resolve peeringdb: invalid --url",
			"Ze contacts no PeeringDB server without a valid http:// or https:// URL",
			fix.String(),
		)
		_, _ = os.Stderr.WriteString("error: " + refusal.Error() + "\n")
		return exitError
	}

	subCmd := formatOfflineResolveSubcommand("peeringdb", "--url", *urlFlag, op, asnStr)
	var addrCmd textbuf.Buffer
	addrCmd.Str("ze resolve peeringdb --url https://192.0.2.1 ").Str(op).Byte(' ').Str(asnStr)
	cleanupDNS, dnsErr := InitOfflineDNS(OfflineDNSOptions{
		OfflineCommand:        subCmd,
		OfflineAddressCommand: addrCmd.String(),
	})
	if dnsErr != nil {
		_, _ = os.Stderr.WriteString("error: " + dnsErr.Error() + "\n")
		return exitError
	}
	defer cleanupDNS()

	// Offline commands run on the operator's workstation without router config.
	c.SetSourceAddress("auto")

	switch op {
	case "max-prefix":
		counts, lookupErr := c.LookupASN(ctx, uint32(asn))
		if lookupErr != nil {
			writeResolveCLIError(lookupErr)
			return exitError
		}
		fmt.Printf("ipv4: %d\n", counts.IPv4)
		fmt.Printf("ipv6: %d\n", counts.IPv6)
		if counts.Suspicious() {
			fmt.Fprintf(os.Stderr, "warning: both counts are zero (ASN may not be in PeeringDB)\n")
		}

	case opASSet:
		sets, lookupErr := c.LookupASSet(ctx, uint32(asn))
		if lookupErr != nil {
			writeResolveCLIError(lookupErr)
			return exitError
		}
		if len(sets) == 0 {
			fmt.Fprintf(os.Stderr, "no AS-SET registered for AS%d\n", asn)
			return exitError
		}
		for _, s := range sets {
			fmt.Println(s)
		}

	default:
		fmt.Fprintf(os.Stderr, "unknown peeringdb operation: %s\n", op)
		fmt.Fprintf(os.Stderr, "valid operations: %s\n", textbuf.Join(peeringDBOperations, ", "))
		return exitError
	}

	return exitOK
}

func peeringDBUsage() {
	p := helpfmt.Page{
		Command:   "ze resolve peeringdb",
		ShortHelp: "PeeringDB prefix count and AS-SET queries",
		Usage:     []string{"ze resolve peeringdb --url <url> <operation> <asn>"},
		Sections: []helpfmt.HelpSection{
			{Title: usageSectionOperations, Entries: []helpfmt.HelpEntry{
				{Name: "max-prefix <asn>", Desc: "IPv4 and IPv6 prefix counts"},
				{Name: "as-set <asn>", Desc: "Registered IRR AS-SET names"},
			}},
			{Title: usageSectionFlags, Entries: []helpfmt.HelpEntry{
				{Name: "--url <url>", Desc: "PeeringDB API base URL (required)"},
			}},
		},
		Examples: []string{
			"ze resolve peeringdb --url " + peeringdb.KnownURL + " max-prefix 13335",
			"ze resolve peeringdb --url " + peeringdb.KnownURL + " as-set 13335",
			"ze resolve peeringdb --url http://localhost:8080 max-prefix 65001",
		},
	}
	p.WriteErr()
}
