// Design: docs/architecture/testing/interop.md -- OSPFv3 Segment Routing against freeRouter.
// Related: register_ospfv3_sr_freertr.go -- its registration.
// Related: prepare_freertr.go -- the freeRouter peer and freeRtrShow.
// Related: prepare_ze_sysctls.go -- the MPLS label space the kernel readings need.
// RFC: standards/rfc/short/rfc8666.md Section 6 (Prefix-SID), Section 7.1 (Adj-SID).
// freeRouter: https://github.com/mc36/freeRtr, at the commit
// test/interop-rsvpte/Dockerfile.freertr pins. rtr/rtrOspf6.java showNeighs
// prints the neighbor row and tab/tabLabelEntry.java getShow the label entry
// judged below. rtr/rtrOspfSr.java putPref and getPref write and read the
// Prefix-SID, and spf/spfCalc.java populateRoute programs the label.
package bgp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	ospfv3SRScenario = "ospfv3-sr-labels-freertr"

	// ospfv3SRZePrefix is the prefix of Ze's Prefix-SID, and ospfv3SRZeRouter
	// Ze's Router ID, both as the scenario's ze.conf has them.
	ospfv3SRZePrefix = "2001:db8:cafe::2/128"
	ospfv3SRZeRouter = "192.0.2.2"

	// ospfv3SRFreeRtrNextHop is the link-local freertr-sw.txt gives ethernet1.
	ospfv3SRFreeRtrNextHop = "fe80::14"

	// ospfv3SRFreeRtrInLabel is freeRouter's own label for Ze's prefix, its
	// base 30000 plus Ze's index 200. ospfv3SRZeLabel is the label Ze asked
	// for, Ze's base 16000 plus the same index.
	ospfv3SRFreeRtrInLabel = "30200"
	ospfv3SRZeLabel        = "16200"

	ospfv3SRWait = 120 * time.Second
	ospfv3SRPoll = time.Second
)

var (
	// ospfv3SRAdjacencyRoute is Ze's own Adjacency-SID, the first label of the
	// SRLB (15000), as a pop out of the interface the neighbor is on. A next
	// hop that lost its interface is refused by the label writer, so the row
	// would be missing rather than different.
	ospfv3SRAdjacencyRoute = []string{"15000", "via", "inet6", ospfv3SRFreeRtrNextHop, ipOptionDevice, containerInterface}

	// ospfv3SRPrefixRoute is Ze's label for freeRouter's prefix (16000 + 100)
	// swapped to freeRouter's own (30000 + 100). It exists only when Ze read
	// freeRouter's Prefix-SID and its SRGB.
	ospfv3SRPrefixRoute = []string{"16100", "as", "to", "30100", "via", "inet6", ospfv3SRFreeRtrNextHop, ipOptionDevice, containerInterface}
)

// prepareOSPFv3SRFreeRtr puts ospfv3SRZePrefix on Ze's loopback before Ze
// starts. The core start wrapper runs a Prestart under sh -e, so a refused
// address stops the container instead of becoming a missing label at freeRouter.
func prepareOSPFv3SRFreeRtr(peers []interoplab.PeerConfig, _ string) ([]interoplab.PeerConfig, error) {
	at := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == "ze" })
	if at < 0 {
		return peers, errors.New(ospfv3SRScenario + " starts no ze peer to carry its Prefix-SID prefix")
	}
	peers[at].Prestart += "ip -6 address add " + ospfv3SRZePrefix + " dev lo nodad\n"
	return peers, nil
}

// ospfv3SRReading is one assertion: a command on one peer, and the judgement of
// its answer, nil once the answer holds what the assertion needs.
type ospfv3SRReading struct {
	what    string
	peer    string
	command []string
	verdict func(output string) error
}

// ospfv3SRReadings lists the assertions in the order they are made. The last
// one re-reads the adjacency, so labels that appeared while it was failing do
// not pass.
func ospfv3SRReadings() []ospfv3SRReading {
	labels := []string{"ip", "-f", ipFamilyMPLS, ipObjectRoute, ipActionShow}
	neighbor := freeRtrShow("show ipv6 ospf 1 neighbor")
	full := func(output string) error { return freeRtrFullWith(output, ospfv3SRZeRouter) }
	return []ospfv3SRReading{
		{"freeRouter is Full with Ze", peerFreeRtr, neighbor, full},
		{"Ze reports its own SRGB", "ze", zeCommand("show ospf ipv6 segment-routing | limit address-family ipv6-unicast"),
			func(output string) error { return requireContains(output, "16000") }},
		{"Ze's kernel pops its Adjacency-SID out of the neighbor's interface", "ze", labels,
			func(output string) error { return mplsRouteVerdict(output, ospfv3SRAdjacencyRoute) }},
		{"Ze's kernel swaps to the label freeRouter's Prefix-SID asks for", "ze", labels,
			func(output string) error { return mplsRouteVerdict(output, ospfv3SRPrefixRoute) }},
		{"freeRouter swaps to the label Ze's Prefix-SID asks for", peerFreeRtr, freeRtrShow("show mpls forwarding " + ospfv3SRFreeRtrInLabel),
			func(output string) error { return freeRtrLabelVerdict(output, ospfv3SRZeLabel) }},
		{"freeRouter is still Full with Ze", peerFreeRtr, neighbor, full},
	}
}

// checkOSPFv3SRLabels proves the RFC 8666 Prefix-SID exchange in both
// directions, each read where the receiver programs it, and that Ze's own
// Adjacency-SID reaches its kernel. It does not prove that freeRouter reads an
// Adjacency-SID: rtrOspfSr has a writer for one and no reader.
func checkOSPFv3SRLabels(ctx context.Context, check *interoplab.CheckContext) error {
	for index, reading := range ospfv3SRReadings() {
		if err := waitOSPFv3SRReading(ctx, check.Lab, &reading); err != nil {
			return fmt.Errorf("assertion %d, %s: %w%s", index+1, reading.what, err, freeRtrConsoleTail(ctx, check.Lab))
		}
	}
	return nil
}

func waitOSPFv3SRReading(ctx context.Context, lab interoplab.CheckerLab, reading *ospfv3SRReading) error {
	var last string
	var verdict error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: ospfv3SRWait, Interval: ospfv3SRPoll, Description: reading.what,
	}, func(ctx context.Context) (string, error) {
		output, err := lab.Query(ctx, reading.peer, reading.command, queryEnvironment(reading.peer, reading.command))
		last = output
		return output, err
	}, func(output string) bool {
		verdict = reading.verdict(output)
		return verdict == nil
	})
	if err != nil {
		return fmt.Errorf("%w (last verdict: %s); last reply: %s", err, ospfSRAnycastVerdictText(verdict), last)
	}
	return nil
}

// freeRtrConsoleTail is the end of the jar's log for a failure report. The log
// is a file, so the container logs the engine prints do not hold it.
func freeRtrConsoleTail(ctx context.Context, lab interoplab.CheckerLab) string {
	output, err := lab.Query(ctx, peerFreeRtr, []string{"tail", "-n", "40", freeRtrConsole}, nil)
	if err != nil {
		return "\n--- freeRouter console unavailable: " + err.Error()
	}
	return "\n--- freeRouter console (last 40 lines) ---\n" + output
}

// freeRtrFullWith judges `show ipv6 ospf <process> neighbor`. The Router ID and
// the state are read from one row, so another neighbor's state cannot satisfy
// it, and neither can the command line the session echoes.
func freeRtrFullWith(output, router string) error {
	for line := range strings.Lines(output) {
		fields := strings.Fields(line)
		if !slices.Contains(fields, router) {
			continue
		}
		if slices.Contains(fields, "full") {
			return nil
		}
		return fmt.Errorf("the neighbor %s is not full: %s", router, strings.Join(fields, " "))
	}
	return fmt.Errorf("no neighbor row for %s", router)
}

// freeRtrLabelVerdict judges `show mpls forwarding <label>`, which prints one
// `<category> <value>` row per line: the entry MUST belong to the OSPFv3 label
// block and forward to an IPv6 link-local next hop with remoteLabel and no
// other label. A label freeRouter reserved and never programmed prints
// `unlabelled` there.
func freeRtrLabelVerdict(output, remoteLabel string) error {
	for _, row := range []struct {
		category string
		valid    func(value string) bool
	}{
		{"key", func(value string) bool { return strings.HasPrefix(value, "ospf6srgb-") }},
		{"nexthop", func(value string) bool { return strings.HasPrefix(value, "fe80:") }},
		{"remote label", func(value string) bool { return value == remoteLabel }},
	} {
		value, found := freeRtrCategory(output, row.category)
		if !found {
			return fmt.Errorf("the label entry has no %q row", row.category)
		}
		if !row.valid(value) {
			return fmt.Errorf("the label entry's %s is %q, want remote label %s through OSPFv3 toward a link-local next hop", row.category, value, remoteLabel)
		}
	}
	return nil
}

// freeRtrCategory answers the value of the row that category opens.
func freeRtrCategory(output, category string) (string, bool) {
	for line := range strings.Lines(output) {
		value, found := strings.CutPrefix(strings.TrimSpace(line), category+" ")
		if found {
			return strings.TrimSpace(value), true
		}
	}
	return "", false
}

// mplsRouteVerdict judges `ip -f mpls route show`. iproute2 prints one row per
// route: its in-label, `as to <label>` for a swap, `via <family> <address>` and
// `dev <interface>`, then the protocol. Exactly one row MUST open with the
// in-label want[0], and it MUST open with the whole of want, so a pop does not
// pass for a swap and a route out of another interface fails.
func mplsRouteVerdict(output string, want []string) error {
	var route []string
	for line := range strings.Lines(output) {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if fields[0] != want[0] {
			continue
		}
		if route != nil {
			return fmt.Errorf("two label routes for in-label %s", want[0])
		}
		route = fields
	}
	if route == nil {
		return fmt.Errorf("no label route for in-label %s", want[0])
	}
	if !slices.Equal(route[:min(len(route), len(want))], want) {
		return fmt.Errorf("the label route is %q, want %q", strings.Join(route, " "), strings.Join(want, " "))
	}
	return nil
}
