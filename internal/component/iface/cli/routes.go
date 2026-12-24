// Design: docs/features/interfaces.md -- kernel routing table CLI entry point

package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"text/tabwriter"

	ifacepkg "github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// defaultRouteLimit bounds the offline `ze interface routes` dump. The
// backend slice is capped so a full-DFZ dump on a busy host cannot
// blow the Go heap through a single read. Operators who want more can
// raise this via --limit.
const defaultRouteLimit = 1000

// cmdRoutes lists entries from the kernel routing table. An optional
// positional CIDR restricts the dump. --limit caps the result size.
// Returns exit code.
func cmdRoutes(args []string) int { return listRoutes(networkinstance.Ref{}, args) }

// listRoutes is cmdRoutes for one network instance.
func listRoutes(instance networkinstance.Ref, args []string) int {
	fs := flag.NewFlagSet(cmdPathRoutes, flag.ContinueOnError)
	limit := fs.Int("limit", defaultRouteLimit, "Maximum number of routes to return (must be > 0)")
	fs.Usage = func() {
		p := helpfmt.Page{
			Command:   cmdPathRoutes,
			ShortHelp: "List kernel routing table entries",
			Usage:     []string{"ze interface routes [<cidr>] [--limit N]"},
			Sections: []helpfmt.HelpSection{
				{Title: helpSectionOptions, Entries: []helpfmt.HelpEntry{
					{Name: "--limit N", Desc: fmt.Sprintf("Maximum number of routes (default %d, must be > 0)", defaultRouteLimit)},
				}},
			},
			Examples: []string{
				cmdPathRoutes,
				"ze interface routes 10.0.0.0/8",
				"ze interface routes --limit 50000",
				"ze interface network instance red routes",
				`ze cli -c "show route | json"`,
			},
		}
		p.WriteErr()
	}

	if refuseUndefinedFlag(fs, "show route", args) {
		return 1
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}

	if *limit <= 0 {
		fmt.Fprintf(os.Stderr, "error: --limit must be > 0\n")
		return 1
	}

	remaining := fs.Args()
	filter := ""
	switch len(remaining) {
	case 0:
		// default: full dump (capped by --limit)
	case 1:
		if remaining[0] != "default" {
			if _, err := netip.ParsePrefix(remaining[0]); err != nil {
				fmt.Fprintf(os.Stderr, "error: invalid prefix %q: %v\n", remaining[0], err)
				return 1
			}
		}
		filter = remaining[0]
	default:
		fmt.Fprintf(os.Stderr, "error: too many arguments\n")
		fs.Usage()
		return 1
	}

	// Request one extra row so we can flag truncation without a second
	// call. Same pattern as handleShowIPRoute in internal/component/cmd/show.
	// Clamp against int overflow: the backend treats limit <= 0 as
	// unbounded, so *limit == math.MaxInt would overflow to MinInt and
	// silently lift the cap. The clamp keeps the cap meaningful even
	// with a pathological --limit.
	backendLimit := *limit + 1
	if *limit > 1<<30 { // arbitrary sane ceiling; 1 B rows = ~O(GiB) anyway
		backendLimit = *limit
	}
	routes, err := ifacepkg.ListKernelRoutes(instance, filter, backendLimit)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	truncated := false
	if len(routes) > *limit {
		routes = routes[:*limit]
		truncated = true
	}

	if err := writeRouteTable(os.Stdout, routes); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	if truncated {
		fmt.Fprintf(os.Stderr, "warning: result truncated at --limit %d; raise --limit to see more\n", *limit)
	}
	return 0
}

// writeRouteTable prints the kernel routes as the offline route table. Its
// column headers spell the `show route` row keys (`prefix`, `next-hop`,
// `interface`, `protocol`, `metric`, `family`) in lowercase kebab-case, so the
// offline table and the daemon answer name one field one way. A route with no
// gateway or no egress interface prints `-` in that column.
func writeRouteTable(out io.Writer, routes []ifacepkg.KernelRoute) error {
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	printRow(w, "prefix", "next-hop", "interface", "protocol", "metric", "family")
	printRow(w, "------", "--------", "---------", "--------", "------", "------")
	for _, r := range routes {
		nextHop := r.NextHop
		if nextHop == "" {
			nextHop = "-"
		}
		device := r.Device
		if device == "" {
			device = "-"
		}
		printRow(w, r.Destination, nextHop, device, r.Protocol, fmt.Sprint(r.Metric), r.Family)
	}
	return w.Flush()
}
