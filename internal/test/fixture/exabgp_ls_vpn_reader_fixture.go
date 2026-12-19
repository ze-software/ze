// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: register_exabgp_ls_vpn_reader.go -- the registration of this reader
// Related: exabgp_script_fixture.go -- the line reader this one runs on
// Related: exabgp_document.go -- how a member of an event is read

package fixture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	lsVPNReaderUsage = "usage: exabgp/ls-vpn-reader <up-file>"

	// What Ze announces and withdraws, as the .ci's source peer sent it.
	lsVPNNextHopIPv4  = addrLoopbackFourth
	lsVPNNextHopIPv6  = "2001:db8::fe"
	lsVPNFirstRD      = "65001:7"
	lsVPNFirstRouter  = "192.0.2.9"
	lsVPNSecondRD     = "65001:8"
	lsVPNSecondRouter = "192.0.2.10"
	lsVPNControl      = "10.88.0.0/24"
	lsVPNControlAfter = "10.88.1.0/24"

	// lsVPNConfirm tells the source peer, through Ze, that ExaBGP decoded the
	// first node. Only then does that peer withdraw it.
	lsVPNConfirm = "neighbor 127.0.0.4 announce route 198.51.100.0/24 next-hop 192.0.2.9"

	lsVPNKeySystem = "autonomous-system"
	lsVPNKeyRouter = "router-id"
	lsVPNKeyRD     = "route-distinguisher"
	lsVPNKeyRDOld  = "rd"
)

// lsVPNFamilies are the names ExaBGP gives the family, the current one first.
var lsVPNFamilies = []string{"bgp-ls bgp-ls-vpn", "bgp-ls bgp-ls"}

// lsVPNSeen is what ExaBGP has decoded so far.
type lsVPNSeen struct {
	announcedIPv4 bool
	announcedIPv6 bool
	control       bool
	withdrawn     bool
	controlAfter  bool
}

func (s lsVPNSeen) complete() bool {
	return s == lsVPNSeen{announcedIPv4: true, announcedIPv6: true, control: true, withdrawn: true, controlAfter: true}
}

// lsVPNReader is one run of the helper a real ExaBGP starts.
type lsVPNReader struct {
	script *exabgpScript
	// upFile is written once the session is up, which releases the source peer.
	upFile      string
	established bool
	seen        lsVPNSeen
}

// lsVPNReaderDriver implements `le test fixture exabgp/ls-vpn-reader <up-file>`.
// ExaBGP changes to `/` before it starts a helper, so upFile MUST be absolute.
func lsVPNReaderDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New(lsVPNReaderUsage)
	}
	return runLSVPNReader(ctx, args[0], os.Stdin, os.Stdout, os.Stderr)
}

// runLSVPNReader reads ExaBGP's events until every fact of lsVPNSeen is there,
// asks ExaBGP to shut down, and stays until ExaBGP closes its input: a helper
// that leaves first reads as one that was lost. A session that goes down before
// that, and an input that ends before that, are failures.
func runLSVPNReader(ctx context.Context, upFile string, input io.Reader, output, report io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	reader := &lsVPNReader{script: &exabgpScript{out: output, lines: make(chan string)}, upFile: upFile}
	go reader.script.readLines(ctx, input)

	for !reader.seen.complete() {
		line, err := reader.script.nextLine(ctx)
		if err != nil {
			return fmt.Errorf("the events ended before every one was seen, %+v: %w", reader.seen, err)
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if exabgpTerminator(line) {
			continue
		}
		if _, err := io.WriteString(report, "[exabgp-reader] "+line+"\n"); err != nil {
			return fmt.Errorf("report the event: %w", err)
		}
		event, err := decodeExaBGPLine(line)
		if err != nil {
			return err
		}
		if err := reader.take(event); err != nil {
			return err
		}
	}
	var tb textbuf.Buffer
	tb.Str("OK: exabgp decoded ls72 ipv4=").Str(lsVPNNextHopIPv4).Str(" ipv6=").Str(lsVPNNextHopIPv6).
		Str(" withdraw=").Str(lsVPNFirstRD).Str(" control=").Str(lsVPNControlAfter).Byte('\n')
	if _, err := io.WriteString(report, tb.String()); err != nil {
		return fmt.Errorf("report the verdict: %w", err)
	}
	if err := reader.script.send("shutdown"); err != nil {
		return fmt.Errorf("ask ExaBGP to shut down: %w", err)
	}
	return reader.script.drain(ctx)
}

// take acts on one event: an event of another type than state and update says
// nothing this test reads.
func (r *lsVPNReader) take(event any) error {
	if exabgpMemberIs(event, eventState, exabgpKeyType) {
		return r.takeState(event)
	}
	if !exabgpMemberIs(event, eventUpdate, exabgpKeyType) {
		return nil
	}
	confirmed := r.seen.announcedIPv4
	r.seen.update(event)
	if confirmed {
		return nil
	}
	if !r.seen.announcedIPv4 {
		return nil
	}
	if err := r.script.send(lsVPNConfirm); err != nil {
		return fmt.Errorf("confirm the first node: %w", err)
	}
	return nil
}

func (r *lsVPNReader) takeState(event any) error {
	if exabgpMemberIs(event, linkStateDown, exabgpKeyNeighbor, eventState) {
		return fmt.Errorf("the ExaBGP session went down before every event was seen: %+v", r.seen)
	}
	if r.established {
		return nil
	}
	if !exabgpMemberIs(event, exabgpStateUp, exabgpKeyNeighbor, eventState) {
		return nil
	}
	if err := busWriteAtomicFile(r.upFile, "up\n"); err != nil {
		return err
	}
	r.established = true
	return nil
}

// update records what one UPDATE event says. It never clears a fact: each one is
// about an event that arrived.
func (s *lsVPNSeen) update(event any) {
	if nodes, found := lsVPNFamily(event, fieldAnnounce); found {
		if lsVPNHolds(nodes, lsVPNFirstRD, lsVPNFirstRouter, lsVPNNextHopIPv4) {
			s.announcedIPv4 = true
		}
		if lsVPNHolds(nodes, lsVPNSecondRD, lsVPNSecondRouter, lsVPNNextHopIPv6) {
			s.announcedIPv6 = true
		}
	}
	if routes, found := exabgpMember(event, exabgpUpdatePath(fieldAnnounce, exabgpFamilyIPv4, lsVPNNextHopIPv4)...); found {
		if lsVPNHoldsPrefix(routes, lsVPNControl) {
			s.control = true
		}
		if lsVPNHoldsPrefix(routes, lsVPNControlAfter) {
			s.controlAfter = true
		}
	}
	// A withdrawal names no next hop, so its nodes are the family's own list.
	if nodes, found := lsVPNFamily(event, exabgpKeyWithdraw); found {
		if lsVPNHolds(nodes, lsVPNFirstRD, lsVPNFirstRouter) {
			s.withdrawn = true
		}
	}
}

// lsVPNFamily answers the LS-VPN member of the announce or withdraw block.
func lsVPNFamily(event any, block string) (any, bool) {
	for _, family := range lsVPNFamilies {
		nodes, found := exabgpMember(event, exabgpUpdatePath(block, family)...)
		if found {
			return nodes, true
		}
	}
	return nil, false
}

// lsVPNHolds reports whether the list at path holds the node.
func lsVPNHolds(nodes any, distinguisher, router string, path ...string) bool {
	member, found := exabgpMember(nodes, path...)
	if !found {
		return false
	}
	list, isList := member.([]any)
	if !isList {
		return false
	}
	return slices.ContainsFunc(list, func(entry any) bool { return lsVPNIsNode(entry, distinguisher, router) })
}

// lsVPNIsNode reports whether entry is the node of AS 65001 in topology 256 with
// this route distinguisher and router id.
func lsVPNIsNode(entry any, distinguisher, router string) bool {
	isNode := requireExaBGPMembers(entry, []exabgpMemberCheck{
		{`"bgpls-node"`, []string{"ls-nlri-type"}},
		{"3", []string{"protocol-id"}},
		{"256", []string{"l3-routing-topology"}},
	}) == nil
	if !isNode {
		return false
	}
	name := lsVPNKeyRD
	if _, found := exabgpMember(entry, name); !found {
		name = lsVPNKeyRDOld
	}
	if !exabgpMemberIs(entry, distinguisher, name) {
		return false
	}
	descriptors, found := exabgpMember(entry, "node-descriptors")
	if !found {
		return false
	}
	return lsVPNDescribes(descriptors, router)
}

// lsVPNDescribes reports whether the descriptors name AS 65001 and the router.
// ExaBGP writes them as one object, or as a list of objects with one member each.
func lsVPNDescribes(descriptors any, router string) bool {
	merged := make(map[string]any)
	switch shape := descriptors.(type) {
	case map[string]any:
		merged = shape
	case []any:
		for _, item := range shape {
			for _, name := range []string{lsVPNKeySystem, lsVPNKeyRouter} {
				if value, found := exabgpMember(item, name); found {
					merged[name] = value
				}
			}
		}
	default: // ExaBGP's JSON can hold any type, and no other names a node
		return false
	}
	if !exabgpMemberIs(merged, router, lsVPNKeyRouter) {
		return false
	}
	return requireExaBGPMembers(merged, []exabgpMemberCheck{{"65001", []string{lsVPNKeySystem}}}) == nil
}

// lsVPNHoldsPrefix reports whether the routes of one next hop hold prefix.
// ExaBGP writes a route as an object with an nlri, or as the prefix alone.
func lsVPNHoldsPrefix(routes any, prefix string) bool {
	list, isList := routes.([]any)
	if !isList {
		return false
	}
	return slices.ContainsFunc(list, func(route any) bool {
		if exabgpMemberIs(route, prefix, "nlri") {
			return true
		}
		return exabgpMemberIs(route, prefix)
	})
}
