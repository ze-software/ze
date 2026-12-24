// Design: docs/architecture/rib/unified-locrib.md -- show rib rpf and show rib nexthop in each placement
// Related: show_rib_children.go -- the answers and refusals under test

package sysrib

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// rpfTestCover is the selected route the rpf and nexthop tests look up: a
// gateway route whose next hop is reached through rpfTestConnected.
const (
	rpfTestCover     = "192.0.2.0/24"
	rpfTestGateway   = "198.51.100.1"
	rpfTestConnected = "198.51.100.0/24"
)

// childPlacements builds the two readers a consumer holds over the same
// selected routes: the daemon Loc-RIB itself (internal) and a completed
// selected projection behind its reader lock (forked). The Loc-RIB resolves
// each path's distance itself, so each projected entry carries the distance
// the Loc-RIB resolved, as the daemon's feed does.
func childPlacements(t *testing.T) map[string]igpcost.Reader {
	t.Helper()
	cover := projectionEntry(rpfTestCover)
	cover.Path.NextHop = netip.MustParseAddr(rpfTestGateway)
	return childPlacementsOf(t, cover, projectionEntry(rpfTestConnected))
}

// childPlacementsOf builds the two readers a consumer holds over entries, the
// selected routes: the Loc-RIB itself and a selected projection that
// completed one snapshot of them. Each entry goes into the Loc-RIB under its
// own family, the AFI and SAFI the projection keys it by, so a multicast
// entry is a multicast route in both placements.
func childPlacementsOf(t *testing.T, entries ...rpc.RouteViewEntry) map[string]igpcost.Reader {
	t.Helper()
	projection := projectionFixture(t)
	local := locrib.NewRIB()
	for i := range entries {
		var value selectedProjectionPath
		require.NoError(t, projectionPath(&entries[i].Path, &value))
		fam := family.Family{AFI: family.AFI(entries[i].AFI), SAFI: family.SAFI(entries[i].SAFI)}
		local.Insert(fam, entries[i].Prefix, value.path)
		stored, prefix, found := local.LPM(fam, entries[i].Prefix.Addr())
		require.True(t, found, "the Loc-RIB holds %s", entries[i].Prefix)
		require.Equal(t, entries[i].Prefix, prefix)
		entries[i].Path.Distance = stored.AdminDistance
	}
	// One complete snapshot page from cursor zero: each record advances the
	// cursor once and the completion marker once more, as the feed counts them.
	completedCursor := uint64(len(entries)) + 1
	_, err := projection.Apply(projectionPage(completedCursor, rpc.RouteViewPhaseSnapshot, true, entries...))
	require.NoError(t, err)
	return map[string]igpcost.Reader{
		"internal": local,
		"forked":   &routeViewProjectionReader{projection: projection},
	}
}

// childHandler is the command handler of a started consumer whose resolver
// reads reader.
func childHandler(reader igpcost.Reader) (*sysRIB, func(string, []string) (string, any, error)) {
	s := newSysRIB()
	s.resolvers.Store(newNHResolvers(reader, nil))
	handler := routeViewCommandHandler(context.Background(), s, &routeViewClient{})
	return s, func(name string, args []string) (string, any, error) {
		return handler(sdk.CommandInstance{}, "", name, args, "", nil)
	}
}

func rpfWords(familyName, address string) []string {
	return []string{rpfLeafFamily, familyName, rpfLeafAddress, address}
}

func encodedAnswer(t *testing.T, data any) string {
	t.Helper()
	encoded, err := json.Marshal(data)
	require.NoError(t, err)
	return string(encoded)
}

// VALIDATES: spec-show-rib-3-sysrib AC-7 and AC-9 for show rib rpf: through
// the system RIB's command handler, in each placement, the lookup answers the
// RPF lookup fields (source, family, found, matched-prefix,
// next-hop, distance, metric) from the consumer's own reader, a hit with the
// covering prefix's selected path and a miss with every lookup field null, and
// both placements answer the same JSON; each column of the one order show rib
// rpf declares is a key of the hit (AC-21, the rpf half of the deleted
// TestDeclaredColumnsExistInPayload).
// PREVENTS: show rib rpf reading anything but the placement's own view of the
// Loc-RIB, a miss written as zero or empty values, the forked system RIB
// answering differently from the internal one, or a declared column the
// lookup never writes.
func TestShowRIBRPFAnswersFromEachPlacement(t *testing.T) {
	answers := map[string]map[string]string{}
	for placement, reader := range childPlacements(t) {
		_, run := childHandler(reader)
		answers[placement] = map[string]string{}
		for _, address := range []string{"192.0.2.1", "203.0.113.9"} {
			status, data, err := run(cmdShowRIBRPF, rpfWords("ipv4/unicast", address))
			require.NoError(t, err, "%s: show rib rpf %s", placement, address)
			require.Equal(t, "done", status)
			answers[placement][address] = encodedAnswer(t, data)
		}
		var hit map[string]any
		require.NoError(t, json.Unmarshal([]byte(answers[placement]["192.0.2.1"]), &hit))
		// Each column show rib rpf declares is a key the lookup writes.
		orders := command.ColumnsForCommand(cmdShowRIBRPF)
		require.Len(t, orders, 1)
		for _, column := range orders[0] {
			assert.Contains(t, hit, column, placement)
		}
		assert.Equal(t, "192.0.2.1", hit["source"], placement)
		assert.Equal(t, "ipv4/unicast", hit["family"], placement)
		assert.Equal(t, true, hit["found"], placement)
		assert.Equal(t, rpfTestCover, hit["matched-prefix"], placement)
		assert.Equal(t, rpfTestGateway, hit["next-hop"], placement)
		assert.NotNil(t, hit["distance"], "%s: a hit carries the distance the Loc-RIB resolved", placement)
		assert.Equal(t, float64(7), hit["metric"], placement)
		assert.JSONEq(t,
			`{"source":"203.0.113.9","family":"ipv4/unicast","found":false,"matched-prefix":null,"next-hop":null,"distance":null,"metric":null}`,
			answers[placement]["203.0.113.9"], "%s: a miss writes every lookup field null", placement)
	}
	assert.Equal(t, answers["internal"], answers["forked"], "the forked system RIB answers show rib rpf as the internal one does")
}

// VALIDATES: spec-show-rib-3-sysrib AC-7: show rib rpf refuses with a problem,
// a why and a whole-line fix a family whose routes are not IP prefixes and an
// address of the other IP version; it refuses as a defect in Ze a family the
// process does not hold and words the proxy never forwards; and a consumer
// that cannot answer (none, failed, no reader yet, a forked projection a reset
// left incomplete) is refused, never answered with found false.
// PREVENTS: show rib rpf answering found false for a lookup it never ran, or a
// non-CIDR family read as an empty table.
func TestShowRIBRPFRefusals(t *testing.T) {
	refusalOf := func(t *testing.T, err error) *opererr.Error {
		t.Helper()
		refusal, refused := errors.AsType[*opererr.Error](err)
		require.True(t, refused, "want an operator refusal, got %v", err)
		return refusal
	}

	notCIDR := refusalOf(t, rpfLooksUp(family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}, netip.MustParseAddr("192.0.2.1")))
	assert.True(t, strings.HasPrefix(notCIDR.Problem(), "show rib rpf cannot look up family "), notCIDR.Problem())
	assert.Contains(t, notCIDR.Why(), "longest-prefix match")
	assert.Equal(t, "ze show rib rpf family ipv4/unicast address 192.0.2.1", notCIDR.Fix())

	readers := childPlacements(t)
	_, run := childHandler(readers["internal"])

	_, _, err := run(cmdShowRIBRPF, rpfWords("ipv4/unicast", "2001:db8::1"))
	mismatch := refusalOf(t, err)
	assert.Equal(t, "show rib rpf cannot look up 2001:db8::1 in family ipv4/unicast", mismatch.Problem())
	assert.Equal(t, "ze show rib rpf family ipv6/unicast address 2001:db8::1", mismatch.Fix())

	_, evpn := family.LookupFamily("l2vpn/evpn")
	require.False(t, evpn, "the system RIB test binary links no BGP family")
	for _, words := range [][]string{
		rpfWords("l2vpn/evpn", "192.0.2.1"),
		rpfWords("ipv4/unicast", "not-an-address"),
		{rpfLeafAddress, "192.0.2.1", rpfLeafFamily, "ipv4/unicast"},
		{rpfLeafFamily, "ipv4/unicast"},
	} {
		_, _, err := run(cmdShowRIBRPF, words)
		guard := refusalOf(t, err)
		assert.Contains(t, guard.Problem(), "unjudged", "%q", words)
		assert.Contains(t, guard.Why(), "defect in Ze", "%q", words)
		assert.Equal(t, rpfExampleLine, guard.Fix(), "%q", words)
	}

	noConsumer := routeViewCommandHandler(context.Background(), newSysRIB(), nil)
	_, _, err = noConsumer(sdk.CommandInstance{}, "", cmdShowRIBRPF, rpfWords("ipv4/unicast", "192.0.2.1"), "", nil)
	notStarted := refusalOf(t, err)
	assert.Contains(t, notStarted.Problem(), "has not started", "no consumer")
	assert.Equal(t, "ze show rib rpf family ipv4/unicast address 192.0.2.1", notStarted.Fix(),
		"no consumer: the fix is the line the operator typed, which answers once the system RIB starts")

	noReader := routeViewCommandHandler(context.Background(), newSysRIB(), &routeViewClient{})
	_, _, err = noReader(sdk.CommandInstance{}, "", cmdShowRIBRPF, rpfWords("ipv4/unicast", "192.0.2.1"), "", nil)
	noWorker := refusalOf(t, err)
	assert.Contains(t, noWorker.Problem(), "has not started", "a consumer with no reader yet")
	assert.Equal(t, "ze show rib rpf family ipv4/unicast address 192.0.2.1", noWorker.Fix(),
		"a consumer with no reader yet: the fix is the line the operator typed")

	failure := errors.New("routing view failed")
	failed := routeViewCommandHandler(context.Background(), newSysRIB(), &routeViewClient{failure: failure})
	_, _, err = failed(sdk.CommandInstance{}, "", cmdShowRIBRPF, rpfWords("ipv4/unicast", "192.0.2.1"), "", nil)
	assert.ErrorIs(t, err, failure, "a failed consumer answers its failure")

	_, rebuilding := childHandler(&routeViewProjectionReader{projection: projectionFixture(t)})
	_, _, err = rebuilding(cmdShowRIBRPF, rpfWords("ipv4/unicast", "192.0.2.1"))
	incomplete := refusalOf(t, err)
	assert.Contains(t, incomplete.Problem(), "rebuilding", "an incomplete forked projection")
	assert.Equal(t, "ze show rib rpf family ipv4/unicast address 192.0.2.1", incomplete.Fix(),
		"the fix is the line the operator typed, which answers once the snapshot completes")
}

// resetDuringLookup is a forked reader that a reset reaches between the
// lookups a command makes and the command's answer: each LPM answers from the
// table as it stands, then a reset page lands under the reader's write lock,
// as the worker's publication takes it.
type resetDuringLookup struct {
	*routeViewProjectionReader
	t *testing.T
}

func (reader resetDuringLookup) LPM(fam family.Family, addr netip.Addr) (locrib.Path, netip.Prefix, bool) {
	path, prefix, found := reader.routeViewProjectionReader.LPM(fam, addr)
	reader.mu.Lock()
	_, err := reader.projection.Apply(projectionPage(reader.projection.Cursor(), rpc.RouteViewPhaseReset, false))
	reader.mu.Unlock()
	require.NoError(reader.t, err)
	return path, prefix, found
}

// VALIDATES: spec-show-rib-3-sysrib AC-17: a forked projection that was
// synchronized when show rib rpf or show rib nexthop checked it, and that a
// reset discarded while the command looked it up, is refused with the
// rebuilding refusal and the line the operator typed, never answered from the
// lookups it made.
// PREVENTS: a reset landing between the readiness check and the lookup
// answering found false or resolved false, a silently wrong answer
// (readConsumer's check after the read).
func TestShowRIBChildrenRefuseAResetDuringTheLookup(t *testing.T) {
	for _, check := range []struct {
		command string
		args    []string
		fix     string
	}{
		{cmdShowRIBRPF, rpfWords("ipv4/unicast", "192.0.2.1"), "ze show rib rpf family ipv4/unicast address 192.0.2.1"},
		{cmdShowRIBNexthop, nil, "ze show rib nexthop"},
	} {
		forked, projected := childPlacements(t)["forked"].(*routeViewProjectionReader)
		require.True(t, projected, "the forked placement reads the selected projection")
		require.True(t, forked.Synchronized(), "%s: the projection is complete when the command checks it", check.command)
		s, run := childHandler(resetDuringLookup{routeViewProjectionReader: forked, t: t})
		s.nextHopResolver().Track(netip.MustParseAddr(rpfTestGateway), inMain(netip.MustParsePrefix("10.0.0.0/24")))

		status, data, err := run(check.command, check.args)
		refusal, refused := errors.AsType[*opererr.Error](err)
		require.True(t, refused, "%s: want an operator refusal, got %v answering %s", check.command, err, encodedAnswer(t, data))
		assert.False(t, forked.Synchronized(), "%s: the lookup met the reset", check.command)
		assert.Equal(t, "error", status, check.command)
		assert.Equal(t, "", data, "%s: a refusal writes no answer", check.command)
		assert.Equal(t, "The system routing view is rebuilding its selected table", refusal.Problem(), check.command)
		assert.Equal(t, check.fix, refusal.Fix(), check.command)
	}
}

// VALIDATES: spec-show-rib-3-sysrib AC-17 through the forked worker's own
// reopen: before the worker starts, show rib nexthop is refused with the
// not-started refusal; after a reset reopened the view, which withdraws the
// next-hop resolver until the replacement snapshot completes, show rib nexthop
// and show rib rpf are refused with the rebuilding refusal and the line the
// operator typed; once the replacement completes, both answer.
// PREVENTS: a worker that runs and rebuilds its table answering that it has
// not started (routeViewClient.withoutResolver).
func TestShowRIBChildrenRefuseWhileAResetRebuilds(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	var opens atomic.Int32
	replacementRead := make(chan struct{})
	var firstReplacementRead sync.Once
	feed := runtimeFeedOverride(t, ctx, func(request *rpc.Request) (any, bool, error) {
		switch request.Method {
		case rpc.MethodRouteViewOpen:
			if opens.Add(1) == 1 {
				return nil, false, nil
			}
			return rpc.RouteViewOpenOutput{Session: "replacement", Epoch: "daemon", Snapshot: "replacement-snapshot"}, true, nil
		case rpc.MethodRouteViewClose:
			var input rpc.RouteViewCloseInput
			if err := json.Unmarshal(request.Params, &input); err != nil {
				return nil, true, err
			}
			return rpc.RouteViewCloseOutput(input), true, nil
		case rpc.MethodRouteViewDistances:
			var input rpc.RouteViewDistancesInput
			if err := json.Unmarshal(request.Params, &input); err != nil {
				return nil, true, err
			}
			return rpc.RouteViewDistancesOutput{Session: input.Session, Operation: input.Operation}, true, nil
		case rpc.MethodRouteViewRead:
			var input rpc.RouteViewReadInput
			if err := json.Unmarshal(request.Params, &input); err != nil {
				return nil, true, err
			}
			// The worker reads the replacement session only once reopenOnce
			// has withdrawn the resolver and configured the new view; the feed
			// then holds the read until the test sends the replacement snapshot.
			if input.Session == "replacement" {
				firstReplacementRead.Do(func() { close(replacementRead) })
			}
		}
		return nil, false, nil
	})
	feed.pages <- runtimeSnapshot(1, true)
	client := openRuntimeFeedClient(t, ctx, feed)
	defer closeRuntimeFeedClient(t, ctx, client)
	handler := routeViewCommandHandler(ctx, client.rib, client)
	run := func(command string, args []string) error {
		_, _, err := handler(sdk.CommandInstance{}, "", command, args, "", nil)
		return err
	}
	refusalOf := func(command string, err error) *opererr.Error {
		t.Helper()
		refusal, refused := errors.AsType[*opererr.Error](err)
		require.True(t, refused, "%s: want an operator refusal, got %v", command, err)
		return refusal
	}

	notStarted := refusalOf(cmdShowRIBNexthop, run(cmdShowRIBNexthop, nil))
	assert.Equal(t, "The system routing-view worker has not started", notStarted.Problem())
	assert.Equal(t, "ze show rib nexthop", notStarted.Fix(), "the fix is the line the operator typed, which answers once the system RIB starts")

	require.NoError(t, client.Start(ctx))
	awaitRouteViewDoctor(t, ctx, client.health, "")
	require.NoError(t, run(cmdShowRIBNexthop, nil), "the completed initial snapshot answers")

	feed.pages <- rpc.RouteViewReadOutput{Session: "runtime-owner", Epoch: "daemon", Cursor: 1, Phase: rpc.RouteViewPhaseReset}
	select {
	case <-replacementRead:
	case <-ctx.Done():
		t.Fatalf("the reset never reopened the view: %v", client.Failure())
	}
	require.Nil(t, client.rib.nextHopResolver(), "the reopen withdrew the resolver until the replacement snapshot completes")
	for _, check := range []struct {
		command string
		args    []string
		fix     string
	}{
		{cmdShowRIBNexthop, nil, "ze show rib nexthop"},
		{cmdShowRIBRPF, rpfWords("ipv4/unicast", "192.0.2.1"), "ze show rib rpf family ipv4/unicast address 192.0.2.1"},
	} {
		refusal := refusalOf(check.command, run(check.command, check.args))
		assert.Equal(t, "The system routing view is rebuilding its selected table", refusal.Problem(), check.command)
		assert.Equal(t, "A reset discarded the table this command reads, and the replacement snapshot has not completed", refusal.Why(), check.command)
		assert.Equal(t, check.fix, refusal.Fix(), check.command)
	}

	feed.pages <- rpc.RouteViewReadOutput{Session: "replacement", Epoch: "daemon", Snapshot: "replacement-snapshot", Cursor: 1, Phase: rpc.RouteViewPhaseSnapshot, Complete: true}
	awaitRouteViewDoctor(t, ctx, client.health, "")
	require.NoError(t, run(cmdShowRIBNexthop, nil), "the completed replacement snapshot answers show rib nexthop")
	require.NoError(t, run(cmdShowRIBRPF, rpfWords("ipv4/unicast", "192.0.2.1")), "the completed replacement snapshot answers show rib rpf")
}

// VALIDATES: spec-show-rib-3-sysrib AC-7 and AC-9 for show rib nexthop: in
// each placement the answer is the next-hops envelope holding today's next-hop
// table rows, in address order with each row's dependents in prefix order, a
// next hop the reader reaches resolved and one it does not unresolved, and
// both placements answer the same JSON; a consumer with no reader is refused.
// PREVENTS: show rib nexthop answering an empty table for a resolver that does
// not exist, rows in map order, or the forked answer differing.
func TestShowRIBNexthopAnswersFromEachPlacement(t *testing.T) {
	answers := map[string]string{}
	for placement, reader := range childPlacements(t) {
		s, run := childHandler(reader)
		resolver := s.nextHopResolver()
		require.NotNil(t, resolver, placement)
		gateway := netip.MustParseAddr(rpfTestGateway)
		resolver.Track(netip.MustParseAddr("203.0.113.1"), inMain(netip.MustParsePrefix("10.2.0.0/24")))
		resolver.Track(gateway, inMain(netip.MustParsePrefix("10.1.0.0/24")))
		resolver.Track(gateway, inMain(netip.MustParsePrefix("10.0.0.0/24")))

		status, data, err := run(cmdShowRIBNexthop, nil)
		require.NoError(t, err, placement)
		require.Equal(t, "done", status)
		answers[placement] = encodedAnswer(t, data)

		var answer map[string][]map[string]any
		require.NoError(t, json.Unmarshal([]byte(answers[placement]), &answer))
		rows, enveloped := answer["next-hops"]
		require.True(t, enveloped, "%s: the rows sit under next-hops: %s", placement, answers[placement])
		require.Len(t, rows, 2, placement)
		assert.Equal(t, rpfTestGateway, rows[0]["next-hop"], placement)
		assert.Equal(t, true, rows[0]["resolved"], "%s: the connected route reaches %s", placement, rpfTestGateway)
		assert.Equal(t, []any{
			map[string]any{"prefix": "10.0.0.0/24", "table-id": float64(254)},
			map[string]any{"prefix": "10.1.0.0/24", "table-id": float64(254)},
		}, rows[0]["dependents"], placement)
		assert.Equal(t, rpfTestGateway, rows[0]["direct-next-hop"], "%s: the gateway is on the connected route", placement)
		assert.Equal(t, float64(7), rows[0]["igp-metric"], "%s: the connected route's metric", placement)
		assert.Equal(t, "203.0.113.1", rows[1]["next-hop"], placement)
		assert.Equal(t, false, rows[1]["resolved"], "%s: no route reaches 203.0.113.1", placement)
	}
	assert.Equal(t, answers["internal"], answers["forked"], "the forked system RIB answers show rib nexthop as the internal one does")

	noReader := routeViewCommandHandler(context.Background(), newSysRIB(), &routeViewClient{})
	_, _, err := noReader(sdk.CommandInstance{}, "", cmdShowRIBNexthop, nil, "", nil)
	refusal, refused := errors.AsType[*opererr.Error](err)
	require.True(t, refused, "want an operator refusal, got %v", err)
	assert.Contains(t, refusal.Problem(), "has not started")
	assert.Equal(t, "ze show rib nexthop", refusal.Fix(), "the fix is the line the operator typed, which answers once the system RIB starts")
}

// VALIDATES: spec-show-rib-3-sysrib AC-17 for show rib nexthop: in each
// placement every row writes all six keys: a resolved next hop its direct
// next hop and its IGP metric, a real metric of zero included, and an
// unresolved one direct-next-hop and igp-metric JSON null; both placements answer
// the same JSON.
// PREVENTS: a resolved next hop whose IGP metric is zero losing its
// igp-metric key, or an unresolved next hop omitting direct-next-hop and
// igp-metric, an absence a reader cannot tell from a zero (the null rule of
// E-1).
func TestShowRIBNexthopWritesEveryKey(t *testing.T) {
	connected := projectionEntry(rpfTestConnected)
	connected.Path.Metric = 0
	answers := map[string]string{}
	for placement, reader := range childPlacementsOf(t, connected) {
		s, run := childHandler(reader)
		resolver := s.nextHopResolver()
		require.NotNil(t, resolver, placement)
		resolver.Track(netip.MustParseAddr(rpfTestGateway), inMain(netip.MustParsePrefix("10.0.0.0/24")))
		resolver.Track(netip.MustParseAddr("203.0.113.1"), inMain(netip.MustParsePrefix("10.2.0.0/24")))

		status, data, err := run(cmdShowRIBNexthop, nil)
		require.NoError(t, err, placement)
		require.Equal(t, "done", status, placement)
		answers[placement] = encodedAnswer(t, data)

		var answer map[string][]map[string]any
		require.NoError(t, json.Unmarshal([]byte(answers[placement]), &answer))
		rows := answer["next-hops"]
		require.Len(t, rows, 2, "%s: %s", placement, answers[placement])

		resolved := rows[0]
		assert.Len(t, resolved, 6, "%s: every key is written: %s", placement, answers[placement])
		assert.Equal(t, rpfTestGateway, resolved["next-hop"], placement)
		assert.Equal(t, true, resolved["resolved"], "%s: the connected route reaches %s", placement, rpfTestGateway)
		assert.Equal(t, rpfTestGateway, resolved["direct-next-hop"], placement)
		metric, written := resolved["igp-metric"]
		assert.True(t, written, "%s: a resolved next hop writes its IGP metric: %s", placement, answers[placement])
		assert.Equal(t, float64(0), metric, "%s: the connected route's metric is zero", placement)

		unresolved := rows[1]
		assert.Len(t, unresolved, 6, "%s: every key is written: %s", placement, answers[placement])
		assert.Equal(t, "203.0.113.1", unresolved["next-hop"], placement)
		assert.Equal(t, false, unresolved["resolved"], "%s: no route reaches 203.0.113.1", placement)
		for _, key := range []string{"direct-next-hop", "igp-metric"} {
			value, keyWritten := unresolved[key]
			assert.True(t, keyWritten, "%s: an unresolved next hop writes %s: %s", placement, key, answers[placement])
			assert.Nil(t, value, "%s: an unresolved next hop writes %s null", placement, key)
		}
	}
	assert.Equal(t, answers["internal"], answers["forked"], "the forked system RIB answers show rib nexthop as the internal one does")
}

// VALIDATES: spec-show-rib-3-sysrib AC-19: show rib nexthop declares, before
// any Stage 1, exactly the keys its row writes, in the row's order, and as
// address fields the two of them that hold an address. The dependents are
// records, so they are none.
// PREVENTS: the declaration derived from the row (nextHopRowKeys) losing a key,
// its order or an address field, which | table, | select and | resolve read.
func TestShowRIBNexthopDeclaresItsRowKeys(t *testing.T) {
	columns := []string{"next-hop", "table-id", "resolved", "direct-next-hop", "igp-metric", "dependents"}
	orders := command.ColumnsForCommand(cmdShowRIBNexthop)
	require.Len(t, orders, 1)
	assert.Equal(t, columns, []string(orders[0]))
	assert.Equal(t, []string{"next-hop", "direct-next-hop"}, command.AddressFieldsForCommand(cmdShowRIBNexthop))

	var row map[string]any
	require.NoError(t, json.Unmarshal([]byte(encodedAnswer(t, nextHopRow{})), &row))
	assert.ElementsMatch(t, columns, slices.Collect(maps.Keys(row)), "the declared columns are the keys a row writes")
}

// VALIDATES: spec-show-rib-3-sysrib AC-17 for show rib rpf: through the system
// RIB's command handler, in each placement, an address whose covering selected
// path has no gateway (the connected path, which forwards out of its
// interface) answers found true with all seven keys, the matched prefix, its
// distance and metric, and next-hop JSON null, the same JSON from both.
// PREVENTS: a path with no gateway written as next-hop "" or as the invalid
// address's text, or read as a miss.
func TestShowRIBRPFNoGatewayAnswersNullNextHop(t *testing.T) {
	const address = "198.51.100.5"
	connected := netip.MustParsePrefix(rpfTestConnected)
	answers := map[string]string{}
	for placement, reader := range childPlacements(t) {
		path, prefix, found := reader.LPM(familyForPrefix(connected), netip.MustParseAddr(address))
		require.True(t, found, "%s: the fixture covers %s", placement, address)
		require.Equal(t, connected, prefix, placement)
		require.False(t, path.NextHop.IsValid(), "%s: the fixture's covering path has no gateway", placement)

		_, run := childHandler(reader)
		status, data, err := run(cmdShowRIBRPF, rpfWords("ipv4/unicast", address))
		require.NoError(t, err, "%s: show rib rpf %s", placement, address)
		require.Equal(t, "done", status, placement)
		answers[placement] = encodedAnswer(t, data)

		var answer map[string]any
		require.NoError(t, json.Unmarshal([]byte(answers[placement]), &answer))
		assert.Len(t, answer, 7, "%s: every key is written: %s", placement, answers[placement])
		assert.Equal(t, address, answer["source"], placement)
		assert.Equal(t, "ipv4/unicast", answer["family"], placement)
		assert.Equal(t, true, answer["found"], placement)
		assert.Equal(t, rpfTestConnected, answer["matched-prefix"], placement)
		nextHop, written := answer["next-hop"]
		assert.True(t, written, "%s: next-hop is written: %s", placement, answers[placement])
		assert.Nil(t, nextHop, "%s: a path with no gateway writes a null next-hop", placement)
		assert.NotNil(t, answer["distance"], "%s: a hit carries the distance the Loc-RIB resolved", placement)
		assert.Equal(t, float64(7), answer["metric"], placement)
	}
	assert.Equal(t, answers["internal"], answers["forked"], "the forked system RIB answers a path with no gateway as the internal one does")
}

// rpfMulticastEntry is a selected multicast route over prefix whose gateway is
// nextHop, in the family of prefix's IP version.
func rpfMulticastEntry(prefix, nextHop string) rpc.RouteViewEntry {
	entry := projectionEntry(prefix)
	entry.SAFI = uint8(family.SAFIMulticast)
	entry.Path.NextHop = netip.MustParseAddr(nextHop)
	return entry
}

// VALIDATES: spec-show-rib-3-sysrib AC-7 for the multicast families: through
// the system RIB's command handler, in each placement, an ipv4/multicast lookup
// answers the longest of two covering multicast prefixes with its gateway, an
// ipv6/multicast lookup answers its covering prefix with its gateway, and an
// ipv4/multicast address no multicast prefix covers answers found false with
// every lookup field null; both placements answer the same JSON.
// PREVENTS: show rib rpf refusing a multicast family as non-CIDR, looking a
// multicast lookup up in the unicast table, answering a shorter cover than
// the longest match, or the forked system RIB answering multicast differently
// from the internal one.
func TestShowRIBRPFAnswersMulticastFromEachPlacement(t *testing.T) {
	readers := childPlacementsOf(t,
		rpfMulticastEntry("224.0.0.0/4", "10.0.0.1"),
		rpfMulticastEntry("224.1.0.0/16", "10.0.0.2"),
		rpfMulticastEntry("ff00::/8", "2001:db8::1"),
	)
	runs := map[string]func(string, []string) (string, any, error){}
	for placement, reader := range readers {
		_, run := childHandler(reader)
		runs[placement] = run
	}
	// answers holds each claim's JSON answer per placement.
	answers := map[string]map[string]string{"internal": {}, "forked": {}}
	lookUp := func(t *testing.T, claim, familyName, address string) map[string]map[string]any {
		t.Helper()
		decoded := map[string]map[string]any{}
		for placement, run := range runs {
			status, data, err := run(cmdShowRIBRPF, rpfWords(familyName, address))
			require.NoError(t, err, "%s: show rib rpf family %s address %s", placement, familyName, address)
			require.Equal(t, "done", status, placement)
			answers[placement][claim] = encodedAnswer(t, data)
			var answer map[string]any
			require.NoError(t, json.Unmarshal([]byte(answers[placement][claim]), &answer))
			decoded[placement] = answer
		}
		return decoded
	}

	for _, hit := range []struct {
		claim, family, address, matched, nextHop string
	}{
		{"ipv4-multicast-longest-match", "ipv4/multicast", "224.1.2.5", "224.1.0.0/16", "10.0.0.2"},
		{"ipv6-multicast", "ipv6/multicast", "ff02::1", "ff00::/8", "2001:db8::1"},
	} {
		t.Run(hit.claim, func(t *testing.T) {
			for placement, answer := range lookUp(t, hit.claim, hit.family, hit.address) {
				assert.Equal(t, hit.address, answer["source"], placement)
				assert.Equal(t, hit.family, answer["family"], placement)
				assert.Equal(t, true, answer["found"], placement)
				assert.Equal(t, hit.matched, answer["matched-prefix"], placement)
				assert.Equal(t, hit.nextHop, answer["next-hop"], placement)
			}
		})
	}

	t.Run("ipv4-multicast-miss", func(t *testing.T) {
		const claim = "ipv4-multicast-miss"
		lookUp(t, claim, "ipv4/multicast", "192.168.1.1")
		for placement := range runs {
			assert.JSONEq(t,
				`{"source":"192.168.1.1","family":"ipv4/multicast","found":false,"matched-prefix":null,"next-hop":null,"distance":null,"metric":null}`,
				answers[placement][claim], "%s: a miss writes every lookup field null", placement)
		}
	})

	t.Run("placements-agree", func(t *testing.T) {
		for placement := range runs {
			require.Len(t, answers[placement], 3, "%s: every claim answered, so the comparison is not of two empty sets", placement)
		}
		assert.Equal(t, answers["internal"], answers["forked"], "the forked system RIB answers show rib rpf for multicast as the internal one does")
	})
}

// VALIDATES: spec-show-rib-3-sysrib AC-17 for show rib nexthop: a forked
// consumer whose selected projection answered from a completed snapshot, then
// took a reset, refuses show rib nexthop with the rebuilding refusal (its
// problem, why and fix) until a replacement snapshot completes, and writes no
// table in its place.
// PREVENTS: show rib nexthop answering the resolver's table, or an empty one,
// from a projection a reset discarded (consumerResolvers' readiness guard).
func TestShowRIBNexthopRefusesProjectionAResetLeftIncomplete(t *testing.T) {
	reader, forked := childPlacements(t)["forked"].(*routeViewProjectionReader)
	require.True(t, forked, "the forked placement reads the selected projection")
	s, run := childHandler(reader)
	resolver := s.nextHopResolver()
	require.NotNil(t, resolver)
	resolver.Track(netip.MustParseAddr(rpfTestGateway), inMain(netip.MustParsePrefix("10.0.0.0/24")))

	status, data, err := run(cmdShowRIBNexthop, nil)
	require.NoError(t, err, "the completed projection answers")
	require.Equal(t, "done", status)
	require.Contains(t, encodedAnswer(t, data), rpfTestGateway, "the completed projection answers the tracked next hop")

	// A reset from the frontier the completed snapshot reached: it carries no
	// record and no completion, so it names the same cursor. Its publication
	// takes the reader's write lock, as the worker's does.
	reader.mu.Lock()
	_, err = reader.projection.Apply(projectionPage(reader.projection.Cursor(), rpc.RouteViewPhaseReset, false))
	reader.mu.Unlock()
	require.NoError(t, err)
	require.False(t, reader.Synchronized(), "the reset left the projection incomplete")

	status, data, err = run(cmdShowRIBNexthop, nil)
	refusal, refused := errors.AsType[*opererr.Error](err)
	require.True(t, refused, "want an operator refusal, got %v answering %s", err, encodedAnswer(t, data))
	assert.Equal(t, "error", status)
	assert.Equal(t, "", data, "a refusal writes no table")
	assert.Equal(t, "The system routing view is rebuilding its selected table", refusal.Problem())
	assert.Equal(t, "A reset discarded the table this command reads, and the replacement snapshot has not completed", refusal.Why())
	assert.Equal(t, "ze show rib nexthop", refusal.Fix(), "the fix is the line the operator typed, which answers once the snapshot completes")
}

// VALIDATES: spec-show-rib-3-sysrib AC-6 and AC-7: the system RIB test binary
// links no BGP (no bgp-rib plugin, no BGP-only address family); with only the
// protocols this build registers, `show rib bgp` is refused, `show rib |
// limit protocol bgp` is refused by the route-protocol kind listing the
// registered protocols, and show rib rpf and show rib nexthop answer.
// PREVENTS: show rib's children needing BGP, or show rib accepting a protocol
// no plugin of this build registered.
func TestShowRibWithoutBGPBuild(t *testing.T) {
	assert.False(t, registry.Has("bgp-rib"), "the system RIB test binary links the BGP RIB plugin")
	_, evpn := family.LookupFamily("l2vpn/evpn")
	assert.False(t, evpn, "the system RIB test binary registers a BGP-only address family")

	t.Cleanup(redistevents.PreserveForTest())
	redistevents.ResetForTest()
	static := redistevents.RegisterProtocol("static", redistevents.NoDrain("test fixture"))
	redistevents.RegisterProtocol("connected", redistevents.NoDrain("test fixture"))
	registerSysRIBDeclarations(t)

	_, err := command.CanonicalLine("show rib bgp")
	_, refused := errors.AsType[*opererr.Error](err)
	assert.True(t, refused, "show rib bgp with no bgp protocol registered: want a refusal, got %v", err)

	_, err = command.CanonicalLine("show rib | limit protocol bgp")
	refusal, refused := errors.AsType[*opererr.Error](err)
	require.True(t, refused, "show rib | limit protocol bgp: want a refusal, got %v", err)
	assert.Contains(t, refusal.Why(), "connected", "the refusal lists the registered protocols")
	assert.Contains(t, refusal.Why(), "static", "the refusal lists the registered protocols")

	local := locrib.NewRIB()
	cover := netip.MustParsePrefix(rpfTestCover)
	local.Insert(familyForPrefix(cover), cover, locrib.Path{Source: static, NextHop: netip.MustParseAddr(rpfTestGateway), Metric: 1})
	_, run := childHandler(local)
	status, data, err := run(cmdShowRIBRPF, rpfWords("ipv4/unicast", "192.0.2.1"))
	require.NoError(t, err)
	assert.Equal(t, "done", status)
	assert.Contains(t, encodedAnswer(t, data), `"found":true`)
	status, data, err = run(cmdShowRIBNexthop, nil)
	require.NoError(t, err)
	assert.Equal(t, "done", status)
	assert.JSONEq(t, `{"next-hops":[]}`, encodedAnswer(t, data))
}

// VALIDATES: spec-show-rib-3-sysrib AC-8: the deleted spellings get Ze's
// ordinary answers and nothing recognizes them. `show rib candidates` and
// `show rib candidates 10.0.0.0/24` are refused as words show rib does not
// take, with no fix naming a replacement; show nexthop-table and show
// ecmp-groups have no command node, no proxy and no declaration, so the
// dispatcher answers them as unknown commands; and the system RIB's own
// refusal of an unknown command names only show rib, show rib rpf and show rib
// nexthop.
// PREVENTS: a deleted spelling kept as an alias, a forwarder or a refusal that
// names its replacement (Ruling 2).
func TestShowRibDeletedSpellingsUnknown(t *testing.T) {
	registerSysRIBDeclarations(t)
	for _, line := range []string{"show rib candidates", "show rib candidates 10.0.0.0/24"} {
		_, err := command.CanonicalLine(line)
		refusal, refused := errors.AsType[*opererr.Error](err)
		if !assert.True(t, refused, "%q: want an operator refusal, got %v", line, err) {
			continue
		}
		assert.Contains(t, refusal.Problem(), "candidates", "%q: the problem quotes the line", line)
		for _, replacement := range []string{"candidates", "rpf", "nexthop", "| best", "| hidden", "| ecmp"} {
			assert.NotContains(t, refusal.Fix(), replacement, "%q: the fix names no replacement", line)
		}
	}

	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	tree := configyang.BuildCommandTree(resolved)
	deleted := []string{"show nexthop-table", "show ecmp-groups", "show rib candidates"}
	for _, path := range deleted {
		assert.Nil(t, command.FindNode(tree, strings.Fields(path)), "the command schema holds no %s node", path)
		for _, rpc := range showCommandRPCs() {
			assert.NotEqual(t, path, rpc.PluginCommand, "no proxy serves %s", path)
		}
		for _, decl := range commandDecls() {
			assert.NotEqual(t, path, decl.Name, "the system RIB declares no %s", path)
		}
	}

	handler := routeViewCommandHandler(context.Background(), newSysRIB(), &routeViewClient{})
	for _, path := range deleted {
		_, _, err := handler(sdk.CommandInstance{}, "", path, nil, "", nil)
		refusal, refused := errors.AsType[*opererr.Error](err)
		if !assert.True(t, refused, "%s: want an operator refusal, got %v", path, err) {
			continue
		}
		assert.Equal(t, "The system RIB serves show rib, show rib rpf and show rib nexthop", refusal.Why(), path)
		assert.Equal(t, "ze show rib", refusal.Fix(), path)
	}
}
