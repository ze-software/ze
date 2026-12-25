// Design: docs/architecture/resolve.md -- CLI for resolution services
//
// Package resolve provides the ze resolve subcommand for querying DNS,
// Team Cymru, PeeringDB, and IRR resolution services.
package cli

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/component/resolve/peeringdb"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/suggest"
)

const (
	exitOK    = 0
	exitError = 1

	defaultTimeout = 30 * time.Second

	// opASSet is the operation keyword that resolves an AS-SET. Both
	// `ze resolve irr` and `ze resolve peeringdb` accept it.
	opASSet = "as-set"
)

var subcommands = []string{"dns", "cymru", "peeringdb", "irr", "rir"}

func isHelp(s string) bool {
	return s == "help" || s == "-h" || s == "--help"
}

// Run executes the resolve subcommand with the given arguments.
// Returns exit code.
func Run(args []string) int {
	if len(args) == 0 {
		usage()
		return exitError
	}

	subcmd := args[0]
	subArgs := args[1:]

	if isHelp(subcmd) {
		usage()
		return exitOK
	}

	switch subcmd {
	case "dns":
		return cmdDNS(subArgs)
	case "cymru":
		return cmdCymru(subArgs)
	case "peeringdb":
		ctx, cancel := context.WithTimeout(context.Background(), defaultTimeout)
		defer cancel()
		return cmdPeeringDB(ctx, subArgs)
	case "irr":
		ctx, cancel := context.WithTimeout(context.Background(), defaultTimeout)
		defer cancel()
		return cmdIRR(ctx, subArgs)
	case "rir":
		// No timeout: the RIR delegation table is local data, so this
		// subcommand reaches neither the network nor the daemon.
		return cmdRIR(subArgs)
	default:
		fmt.Fprintf(os.Stderr, "unknown resolve subcommand: %s\n", subcmd)
		if s := suggest.Command(subcmd, subcommands); s != "" {
			fmt.Fprintf(os.Stderr, "hint: did you mean '%s'?\n", s)
		}
		usage()
		return exitError
	}
}

func usage() {
	p := helpfmt.Page{
		Command:   "ze resolve",
		ShortHelp: "query resolution services",
		Usage:     []string{"ze resolve <service> <operation> [args]"},
		Sections: []helpfmt.HelpSection{
			{Title: "Services", Entries: []helpfmt.HelpEntry{
				{Name: "dns <op> <name>", Desc: "DNS record queries (a, aaaa, txt, ptr)"},
				{Name: "cymru asn-name <asn>", Desc: "Team Cymru ASN-to-name resolution"},
				{Name: "peeringdb <op> <asn>", Desc: "PeeringDB prefix count and AS-SET queries"},
				{Name: "irr <op> <name|asn>", Desc: "IRR AS-SET expansion and prefix lookup"},
				{Name: "rir <asn>", Desc: "Which Regional Internet Registry holds an AS number"},
			}},
		},
		Examples: []string{
			"ze resolve dns --server 8.8.8.8 a example.com",
			"ze resolve dns --server 8.8.8.8 ptr 8.8.8.8",
			"ze resolve cymru --zone asn.cymru.com --dns-server 8.8.8.8 asn-name 13335",
			"ze resolve peeringdb --url " + peeringdb.KnownURL + " max-prefix 13335",
			"ze resolve irr --server " + irr.SuggestedWhoisServer + " as-set AS-CLOUDFLARE",
			"ze resolve rir 15169",
		},
	}
	p.WriteErr()
}
