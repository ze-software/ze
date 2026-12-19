// Design: docs/functional-tests.md -- service clients that read what a daemon serves
// Related: register_lg_next_hop_name.go -- the registration of this client
// Related: lg_named_next_hop.go -- the row and node readers, and the reload test of the same names

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	lgNextHopNameUsage = "client/lg-next-hop-name needs <port> <prefix> <next hop> <name>, or `none <text>` in place of a name, where <text> must stand nowhere in the row"

	// lgNextHopNameNone asks for a next hop that shows its address alone. The
	// argument after it is the text the row must not hold.
	lgNextHopNameNone = "none"
	// lgNextHopNameClass marks the name of a next hop in a route table row
	// (nextHopText, internal/component/lg/route_table.templ).
	lgNextHopNameClass = "next-hop-name"
)

// lgNextHopName runs `client/lg-next-hop-name <port> <prefix> <next hop>
// <name>` or `... none <text>`: it searches the looking glass on
// 127.0.0.1:<port> for prefix and asks its next-hop graph, and requires both
// pages to show the next hop under the same name, or both to show it with no
// name. With none, <text> is the name another next hop of the test has, and it
// must stand nowhere in the row.
//
// Each page is asked once. The .ci waits for the route before it runs this.
func lgNextHopName(ctx context.Context, args []string) error {
	if len(args) < 4 {
		return errors.New(lgNextHopNameUsage)
	}
	absent, err := lgNextHopAbsentText(args[3], args[4:])
	if err != nil {
		return err
	}
	port, err := strconv.ParseUint(args[0], 10, 16)
	if err != nil {
		return fmt.Errorf("port: %w: %s", err, lgNextHopNameUsage)
	}
	if port == 0 {
		return fmt.Errorf("port 0 names no listener: %s", lgNextHopNameUsage)
	}
	prefix, err := netip.ParsePrefix(args[1])
	if err != nil {
		return fmt.Errorf("prefix: %w: %s", err, lgNextHopNameUsage)
	}
	nextHop, err := netip.ParseAddr(args[2])
	if err != nil {
		return fmt.Errorf("next hop: %w: %s", err, lgNextHopNameUsage)
	}
	name := args[3]
	// The graph's text form splits a node line on spaces, so a name with one
	// could not be told from two fields.
	if !slices.Equal(strings.Fields(name), []string{name}) {
		return fmt.Errorf("name %q is not one word: %s", name, lgNextHopNameUsage)
	}

	conn, err := dialLGNamed(ctx, net.JoinHostPort(addrLoopback, args[0]))
	if err != nil {
		return err
	}
	defer conn.close()
	row, err := lgNamedSearchRow(ctx, conn, prefix.String())
	if err != nil {
		return err
	}
	if err := judgeLGNextHopRow(row, nextHop.String(), name, absent); err != nil {
		return fmt.Errorf("the route table row of %s: %w", prefix, err)
	}
	node, err := lgNamedGraphNode(ctx, conn, prefix.String(), nextHop.String())
	if err != nil {
		return err
	}
	if err := judgeLGNextHopNode(node, name); err != nil {
		return fmt.Errorf("the next-hop graph node of %s: %w", nextHop, err)
	}

	var tb textbuf.Buffer
	tb.Str("OK: ").Str(prefix.String()).Str(" shows next hop ").Addr(nextHop)
	if name == lgNextHopNameNone {
		return tb.Str(" with no name\n").StdOut()
	}
	return tb.Str(" named ").Str(name).Byte('\n').StdOut()
}

// lgNextHopAbsentText reads the arguments after the name: the text the row must
// not hold when the name is none, and nothing for any other name, which answers
// an empty text.
func lgNextHopAbsentText(name string, rest []string) (string, error) {
	if name != lgNextHopNameNone {
		if len(rest) != 0 {
			return "", fmt.Errorf("unexpected argument %q: %s", rest[0], lgNextHopNameUsage)
		}
		return "", nil
	}
	if len(rest) != 1 {
		return "", fmt.Errorf("none takes one text: %s", lgNextHopNameUsage)
	}
	// Every row holds an empty text.
	if rest[0] == "" {
		return "", fmt.Errorf("the text after none is empty: %s", lgNextHopNameUsage)
	}
	return rest[0], nil
}

// judgeLGNextHopRow reads one route table row. A named next hop is its address,
// a space and the name in its own span, in one cell. An unnamed one is a cell
// that holds the address alone, in a row with no name span, and the text absent
// stands nowhere in that row: neither in another cell nor in an attribute.
func judgeLGNextHopRow(row, nextHop, name, absent string) error {
	cell := "<td>" + nextHop
	if name == lgNextHopNameNone {
		if strings.Contains(row, lgNextHopNameClass) {
			return fmt.Errorf("a name is shown, want none: %.400q", row)
		}
		if strings.Contains(row, absent) {
			return fmt.Errorf("the row holds %q, want it nowhere: %.400q", absent, row)
		}
	} else {
		cell += ` <span class="` + lgNextHopNameClass + `">` + name + `</span>`
	}
	cell += "</td>"
	if !strings.Contains(row, cell) {
		return fmt.Errorf("no cell reads %s: %.400q", cell, row)
	}
	return nil
}

// judgeLGNextHopNode reads the fields of one node line of the graph's text form.
func judgeLGNextHopNode(node []string, name string) error {
	var names []string
	for _, field := range node {
		if value, isName := strings.CutPrefix(field, lgNamedGraphNameField); isName {
			names = append(names, value)
		}
	}
	if name == lgNextHopNameNone {
		if len(names) != 0 {
			return fmt.Errorf("it carries the name %q, want none: %v", names[0], node)
		}
		return nil
	}
	if !slices.Equal(names, []string{name}) {
		return fmt.Errorf("its names are %q, want %s: %v", names, name, node)
	}
	return nil
}
