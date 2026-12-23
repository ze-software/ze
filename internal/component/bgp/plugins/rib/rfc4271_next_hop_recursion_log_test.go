// Design: docs/architecture/route-selection.md -- why a next hop does not resolve
// Related: rib_next_hop.go, rib_next_hop_doctor.go, rfc4271_next_hop_reachability_test.go
// RFC: standards/rfc/short/rfc4271.md -- Section 9.1.2.1
package rib

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	recursionDoctorText = "(this next hop resolves through itself)"
	nextHopLoopText     = "route excluded from best-path: its next hop resolves through itself"
	srv6SIDLoopText     = "route excluded from best-path: its SRv6 Service SID resolves through itself"
)

// warnRecords returns the attributes of each WARN logged under code.
func warnRecords(t *testing.T, logs *syncLogBuffer, code string) []map[string]any {
	t.Helper()
	logs.mu.Lock()
	raw := bytes.Clone(logs.buf.Bytes())
	logs.mu.Unlock()
	var records []map[string]any
	for line := range bytes.Lines(raw) {
		var record map[string]any
		require.NoError(t, json.Unmarshal(line, &record))
		if record["level"] == "WARN" && record["code"] == code {
			records = append(records, record)
		}
	}
	return records
}

// selectExcludedPath runs the best-path selection of the only path of wirePrefix
// and requires that the path stays excluded.
func selectExcludedPath(t *testing.T, r *RIBManager, wirePrefix []byte) {
	t.Helper()
	_, changed := r.checkBestPathChange(family.IPv4Unicast, wirePrefix, false, nil)
	require.False(t, changed, "a path whose next hop does not resolve must stay excluded")
}

// nextHopDoctorMessage returns the text of the one unresolved next-hop finding.
func nextHopDoctorMessage(t *testing.T, r *RIBManager) string {
	t.Helper()
	findings, err := r.doctorCheck(unresolvedNextHopDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	return findings[0].Message
}

// VALIDATES: a path excluded by a self or mutual static recursion is logged once
// over several best-path runs, and the doctor finding names the recursion.
// PREVENTS: a silent exclusion, and one log line for each best-path run.
// MUTATION: return RecursionLoop false from igpcost.resolve.
// RFC requirement: RFC4271-9.1.2.1-5 positive -- a received path whose next hop resolves only through a self or mutual static recursion is excluded, and one WARN names it.
func TestRFC4271NextHopRecursionIsLoggedOnce(t *testing.T) {
	for _, mutual := range []bool{false, true} {
		name := "self"
		if mutual {
			name = "mutual"
		}
		t.Run(name, func(t *testing.T) {
			logs := captureRIBLogs(t)
			r, loc := nextHopReachabilityRIB(t)
			nextHop := netip.MustParseAddr("198.51.100.1")
			recursive := igpRoute(0)
			recursive.MetricRecursive = true
			recursive.NextHop = nextHop
			if mutual {
				recursive.NextHop = netip.MustParseAddr("203.0.113.1")
				back := recursive
				back.NextHop = nextHop
				loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("203.0.113.0/24"), back)
			}
			loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), recursive)
			wirePrefix := ipv4Prefix(24, 10, 44, 0)
			nextHopReachabilityPath(t, r, 1, netip.MustParseAddr("192.0.2.1"), nextHop, 100, wirePrefix)

			for range 3 {
				selectExcludedPath(t, r, wirePrefix)
			}

			_, found := loc.Best(family.IPv4Unicast, netip.MustParsePrefix("10.44.0.0/24"))
			require.False(t, found)
			warnings := warnRecords(t, logs, codeDoctorBGPNextHopUnresolvable)
			require.Len(t, warnings, 1)
			require.Equal(t, nextHopLoopText, warnings[0]["msg"])
			require.Equal(t, "10.44.0.0/24", warnings[0]["prefix"])
			require.Equal(t, "198.51.100.1", warnings[0]["next-hop"])
			require.Equal(t, "192.0.2.1", warnings[0]["peer"])
			require.Contains(t, nextHopDoctorMessage(t, r), "10.44.0.0/24 via 198.51.100.1 "+recursionDoctorText)
		})
	}
}

// VALIDATES: a path whose SRv6 Service SID resolves through itself is logged once
// over several best-path runs, under the SID's own code, with the SID named. Its
// next hop resolves, so no next-hop warning is written.
// PREVENTS: a silent exclusion of an SRv6 path, or one that blames the next hop.
// MUTATION: drop the logSRv6SIDLoops call.
func TestSRv6SIDRecursionIsLoggedOnce(t *testing.T) {
	logs := captureRIBLogs(t)
	r, loc := nextHopReachabilityRIB(t)
	nextHop := netip.MustParseAddr("198.51.100.1")
	sid := netip.MustParseAddr("fc00:10::1")
	loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), igpRoute(10))
	recursive := ipv6IGPRoute(0)
	recursive.MetricRecursive = true
	recursive.NextHop = sid
	loc.Insert(family.IPv6Unicast, netip.MustParsePrefix("fc00:10::/48"), recursive)
	wirePrefix := ipv4Prefix(24, 10, 47, 0)
	srv6IPv4Path(t, r, 1, netip.MustParseAddr("192.0.2.1"), nextHop, 100, sid, wirePrefix)

	for range 3 {
		selectExcludedPath(t, r, wirePrefix)
	}

	warnings := warnRecords(t, logs, codeDoctorBGPSRv6SIDUnresolvable)
	require.Len(t, warnings, 1)
	require.Equal(t, srv6SIDLoopText, warnings[0]["msg"])
	require.Equal(t, "10.47.0.0/24", warnings[0]["prefix"])
	require.Equal(t, "fc00:10::1", warnings[0]["srv6-sid"])
	require.Empty(t, warnRecords(t, logs, codeDoctorBGPNextHopUnresolvable))
}

// VALIDATES: a path that looped, then resolved, then loops again is logged again.
// PREVENTS: the first warning hiding every later loop of the same path.
// MUTATION: keep the tracker entry of a path that resolved.
func TestNextHopRecursionIsLoggedAgainAfterItResolved(t *testing.T) {
	logs := captureRIBLogs(t)
	r, loc := nextHopReachabilityRIB(t)
	nextHop := netip.MustParseAddr("198.51.100.1")
	cover := netip.MustParsePrefix("198.51.100.0/24")
	prefix := netip.MustParsePrefix("10.48.0.0/24")
	recursive := igpRoute(0)
	recursive.MetricRecursive = true
	recursive.NextHop = nextHop
	wirePrefix := ipv4Prefix(24, 10, 48, 0)
	nextHopReachabilityPath(t, r, 1, netip.MustParseAddr("192.0.2.1"), nextHop, 100, wirePrefix)

	loc.Insert(family.IPv4Unicast, cover, recursive)
	selectExcludedPath(t, r, wirePrefix)
	require.Len(t, warnRecords(t, logs, codeDoctorBGPNextHopUnresolvable), 1)

	loc.Insert(family.IPv4Unicast, cover, igpRoute(10))
	r.checkBestPathChange(family.IPv4Unicast, wirePrefix, false, nil)
	_, found := loc.Best(family.IPv4Unicast, prefix)
	require.True(t, found, "precondition: the path resolves and is selected")
	require.Len(t, warnRecords(t, logs, codeDoctorBGPNextHopUnresolvable), 1)

	loc.Insert(family.IPv4Unicast, cover, recursive)
	r.checkBestPathChange(family.IPv4Unicast, wirePrefix, false, nil)
	_, found = loc.Best(family.IPv4Unicast, prefix)
	require.False(t, found)
	require.Len(t, warnRecords(t, logs, codeDoctorBGPNextHopUnresolvable), 2)
}

// VALIDATES: injecting a route whose next hop resolves through itself writes one
// warning, the one with the reason, and injecting it again writes no second one.
// The answer to each command still says that the route is hidden.
// PREVENTS: two warnings with one code for one injected route.
// MUTATION: make tracksLoop return false.
func TestInjectedRecursiveNextHopIsLoggedOnce(t *testing.T) {
	logs := captureRIBLogs(t)
	r, loc := nextHopReachabilityRIB(t)
	recursive := igpRoute(0)
	recursive.MetricRecursive = true
	recursive.NextHop = netip.MustParseAddr("198.51.100.1")
	loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), recursive)

	for range 2 {
		status, payload, err := r.handleCommand("request bgp rib inject", "", []string{
			"192.0.2.1", "ipv4/unicast", "10.49.0.0/24", "nexthop", "198.51.100.1",
		})
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		answer, ok := payload.(map[string]any)
		require.True(t, ok)
		require.Equal(t, true, answer[rowKeyHidden])
		require.Contains(t, answer[jsonKeyWarning], "198.51.100.1")

		warnings := warnRecords(t, logs, codeDoctorBGPNextHopUnresolvable)
		require.Len(t, warnings, 1)
		require.Equal(t, nextHopLoopText, warnings[0]["msg"])
		require.Equal(t, "10.49.0.0/24", warnings[0]["prefix"])
		require.Equal(t, "192.0.2.1", warnings[0]["peer"])
	}
}

// VALIDATES: an injected route beyond the tracker cap writes the command's own
// warning, also when the peer it names sent the same prefix with the same
// looping next hop and that path is tracked.
// PREVENTS: the peer's older warning standing in for the injected route's, which
// leaves the injected route with no line at all.
// MUTATION: drop the owner test from tracksLoop.
func TestInjectedRecursiveNextHopBeyondTheCapIsLogged(t *testing.T) {
	logs := captureRIBLogs(t)
	r, loc := nextHopReachabilityRIB(t)
	nextHop := netip.MustParseAddr("198.51.100.1")
	recursive := igpRoute(0)
	recursive.MetricRecursive = true
	recursive.NextHop = nextHop
	loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), recursive)
	wirePrefix := ipv4Prefix(24, 10, 51, 0)
	nextHopReachabilityPath(t, r, 1, netip.MustParseAddr("192.0.2.1"), nextHop, 100, wirePrefix)
	selectExcludedPath(t, r, wirePrefix)
	require.Len(t, warnRecords(t, logs, codeDoctorBGPNextHopUnresolvable), 1, "precondition: the peer's own path is tracked and logged")

	for i := range maxTrackedUnresolvedNextHops - 1 {
		other := netip.PrefixFrom(netip.AddrFrom4([4]byte{100, byte(i >> 8), byte(i), 0}), 24) //nolint:gosec // two octets of a counter below 4096
		r.unresolvedNextHops.reconcilePrefixRoute(family.IPv4Unicast, other, []unresolvedCandidate{
			{owner: 9, peerAddr: "192.0.2.9", nextHop: nextHop},
		})
	}
	require.Len(t, r.unresolvedNextHops.entries, maxTrackedUnresolvedNextHops, "precondition: the tracker is full")

	status, _, err := r.handleCommand("request bgp rib inject", "", []string{
		"192.0.2.1", "ipv4/unicast", "10.51.0.0/24", "nexthop", "198.51.100.1",
	})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	warnings := warnRecords(t, logs, codeDoctorBGPNextHopUnresolvable)
	require.Len(t, warnings, 2)
	require.Equal(t, "injected BGP route has an unresolvable next hop", warnings[1]["msg"])
	require.Equal(t, "10.51.0.0/24", warnings[1]["prefix"])
}

// VALIDATES: a path whose next hop has no covering route is excluded without a
// recursion line, and is logged when a later route makes its next hop recursive.
// PREVENTS: a missing route being reported as a recursion, and an exclusion that
// is already known hiding the recursion that replaces its first reason.
// MUTATION: set looped true for every excluded path.
// RFC requirement: RFC4271-9.1.2.1-5 negative -- a path whose next hop has no covering route is excluded with no recursion line.
func TestRFC4271UncoveredNextHopIsNotLoggedAsRecursion(t *testing.T) {
	logs := captureRIBLogs(t)
	r, loc := nextHopReachabilityRIB(t)
	nextHop := netip.MustParseAddr("198.51.100.1")
	wirePrefix := ipv4Prefix(24, 10, 45, 0)
	nextHopReachabilityPath(t, r, 1, netip.MustParseAddr("192.0.2.1"), nextHop, 100, wirePrefix)

	selectExcludedPath(t, r, wirePrefix)
	require.Zero(t, logs.count(t, "WARN", codeDoctorBGPNextHopUnresolvable))
	message := nextHopDoctorMessage(t, r)
	require.Contains(t, message, "10.45.0.0/24 via 198.51.100.1")
	require.NotContains(t, message, recursionDoctorText)

	recursive := igpRoute(0)
	recursive.MetricRecursive = true
	recursive.NextHop = nextHop
	loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), recursive)
	selectExcludedPath(t, r, wirePrefix)
	require.Equal(t, 1, logs.count(t, "WARN", codeDoctorBGPNextHopUnresolvable))
	require.Contains(t, nextHopDoctorMessage(t, r), recursionDoctorText)
}

// VALIDATES: a RIB in its own process logs the recursion that the engine reports
// in route-metrics once, and its doctor finding names it.
// PREVENTS: the separate-process RIB losing the reason that the in-process RIB gives.
// MUTATION: omit RecursionLoop from the distance that prospectiveDistance caches.
func TestForkedRIBNamesNextHopRecursion(t *testing.T) {
	logs := captureRIBLogs(t)
	nextHop := netip.MustParseAddr("198.51.100.1")
	prefix := netip.MustParsePrefix("10.46.0.0/24")

	clientSide, engineSide := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDeliverEvents(func([]string) error { return nil })
	bridge.SetDispatchRPC(func(_ context.Context, method string, body json.RawMessage) (json.RawMessage, error) {
		if method != rpc.MethodRouteMetrics {
			return nil, errors.New("unexpected engine RPC method: " + method)
		}
		var input rpc.RouteMetricsInput
		if err := json.Unmarshal(body, &input); err != nil {
			return nil, err
		}
		distances := make([]rpc.RouteMetric, len(input.Addresses))
		for i := range distances {
			distances[i] = rpc.RouteMetric{RecursionLoop: true}
		}
		return json.Marshal(rpc.RouteMetricsOutput{Revision: 1, Distances: distances})
	})
	bridge.SetReady()
	client := sdk.NewWithConn("bgp-rib", rpc.NewBridgedConn(clientSide, bridge))
	t.Cleanup(func() {
		require.NoError(t, client.Close())
		require.NoError(t, engineSide.Close())
	})

	r := newRIBManager(client)
	r.forkRIB = &remoteRIB{
		ctx:    t.Context(),
		client: client,
		costs:  make(map[netip.Addr]igpcost.Distance),
	}
	nextHopReachabilityPath(t, r, 1, netip.MustParseAddr("192.0.2.1"), nextHop, 100, ipv4Prefix(24, 10, 46, 0))

	for range 3 {
		candidates := gatherPrefixCandidatesWithLock(r, family.IPv4Unicast, prefix, candidateAdmissionForwarding)
		releaseCandidates(candidates)
		require.Empty(t, candidates)
	}
	require.Equal(t, 1, logs.count(t, "WARN", codeDoctorBGPNextHopUnresolvable))
	require.Contains(t, nextHopDoctorMessage(t, r), "10.46.0.0/24 via 198.51.100.1 "+recursionDoctorText)

	// The address lookup serves a family that is no CIDR prefix.
	distance := r.igpDistance(nextHop)
	require.False(t, distance.Resolved)
	require.True(t, distance.RecursionLoop)
	require.True(t, r.forkRIB.prospectiveDistance(family.IPv4Unicast, prefix, locrib.Path{
		Source: bgpProtocolID, Instance: bgpLocRIBInstance, NextHop: nextHop, IsBGP: true,
	}).RecursionLoop)
}
