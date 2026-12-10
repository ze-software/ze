// Design: docs/features/interfaces.md -- neighbor table CLI entry point

package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	ifacepkg "github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// fixNeighborsIPv4 is the command an unknown family word is answered with: the
// same command narrowed by a family the parser accepts.
const fixNeighborsIPv4 = "ze interface neighbors ipv4"

// cmdNeighbors lists the kernel neighbor table (IPv4 ARP + IPv6 ND).
// An optional positional family word (iface.NeighborFamilyTokens) narrows the
// dump.
// Returns exit code.
func cmdNeighbors(args []string) int {
	fs := flag.NewFlagSet(cmdPathNeighbors, flag.ContinueOnError)
	jsonOutput := fs.Bool("json", false, "Output in JSON format")
	fs.Usage = func() {
		p := helpfmt.Page{
			Command:   cmdPathNeighbors,
			ShortHelp: "List the kernel neighbor table (IPv4 ARP + IPv6 ND)",
			Usage:     []string{"ze interface neighbors [" + textbuf.Join(ifacepkg.NeighborFamilyTokens(), "|") + "] [--json]"},
			Sections: []helpfmt.HelpSection{
				{Title: helpSectionOptions, Entries: []helpfmt.HelpEntry{
					{Name: flagJSONLong, Desc: helpDescJSON},
				}},
			},
			Examples: []string{
				cmdPathNeighbors,
				"ze interface neighbors ipv4",
				"ze interface neighbors ipv6 --json",
			},
		}
		p.WriteErr()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}

	remaining := fs.Args()
	family := ifacepkg.NeighborFamilyAny
	switch len(remaining) {
	case 0:
		// default: both families
	case 1:
		// The token is lowered first: the parser reads the spelling the YANG
		// leaf declares, and this command has always taken the word in any
		// case.
		parsed, known := ifacepkg.ParseNeighborFamily(strings.ToLower(remaining[0]))
		if !known {
			var problem, why textbuf.Buffer
			problem.Str("unknown family ").Quoted(remaining[0])
			why.Str("the neighbor table is narrowed by one of ").
				Str(textbuf.Join(ifacepkg.NeighborFamilyTokens(), ", "))
			// The fix is the last line the operator reads, so no usage page
			// follows it: the fix names a command that runs.
			refusal := opererr.New(problem.String(), why.String(), fixNeighborsIPv4)
			fmt.Fprintln(os.Stderr, "error: "+refusal.Error())
			return 1
		}
		family = parsed
	default:
		fmt.Fprintf(os.Stderr, "error: too many arguments\n")
		fs.Usage()
		return 1
	}

	neighbors, err := ifacepkg.ListNeighbors(family)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	if *jsonOutput {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(neighbors); err != nil {
			fmt.Fprintf(os.Stderr, "error: encoding JSON: %v\n", err)
			return 1
		}
		return 0
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	printRow(w, "ADDRESS", "MAC", "DEVICE", "FAMILY", "STATE")
	printRow(w, "-------", "---", "------", "------", "-----")
	for _, n := range neighbors {
		mac := n.MAC
		if mac == "" {
			mac = "-"
		}
		printRow(w, n.Address, mac, n.Device, n.Family, n.State)
	}
	if err := w.Flush(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	return 0
}
