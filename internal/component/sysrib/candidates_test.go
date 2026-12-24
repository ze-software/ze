package sysrib

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type candidateChain func(r ribpolicy.Route) ribpolicy.Verdict

func (f candidateChain) Evaluate(r ribpolicy.Route) ribpolicy.Verdict { return f(r) } //nolint:gocritic // hugeParam: the Chain signature passes Route by value

// candidateRequests records the route-view-candidates requests that reached
// the daemon authority. Safe for concurrent use: the peer goroutine records,
// the test reads.
type candidateRequests struct {
	mu     sync.Mutex
	inputs []rpc.RouteViewCandidatesInput
}

func (r *candidateRequests) add(input rpc.RouteViewCandidatesInput) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.inputs = append(r.inputs, input)
}

func (r *candidateRequests) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.inputs)
}

// candidatesThroughAuthority starts a routing-view client whose
// route-view-candidates requests a real routeViewAuthority over rib answers.
// That is the path `show rib` takes in both placements: the command handler
// calls routeViewClient.ShowRIB, which reads the pipes (parseShowRIBQuery)
// before routeViewClient.Candidates, whose worker pages the RPC that the
// daemon answers with readCandidates, rendering each prefix with
// candidateEntryOf. The
// client's lease comes from the runtime feed, so its session token and epoch
// differ from the authority's own; the bridge translates those two identities
// and nothing else, so the selector, snapshot, cursor and rows pass unchanged.
// The caller MUST close the returned client.
func candidatesThroughAuthority(t *testing.T, ctx context.Context, rib *locrib.RIB) (*routeViewClient, *candidateRequests) {
	t.Helper()
	var authority routeViewAuthority
	owner, opened := routeViewOpenTest(t, &authority, rib)
	requests := &candidateRequests{}
	feed := runtimeFeedOverride(t, ctx, func(request *rpc.Request) (any, bool, error) {
		if request.Method != rpc.MethodRouteViewCandidates {
			return nil, false, nil
		}
		var input rpc.RouteViewCandidatesInput
		if err := json.Unmarshal(request.Params, &input); err != nil {
			return nil, true, err
		}
		requests.add(input)
		clientSession := input.Session
		input.Session = opened.Session
		page, err := authority.readCandidates(ctx, owner, input)
		if err != nil {
			return nil, true, err
		}
		page.Session, page.Epoch = clientSession, "daemon"
		return page, true, nil
	})
	feed.pages <- runtimeSnapshot(1, true)
	client := openRuntimeFeedClient(t, ctx, feed)
	if err := client.Start(ctx); err != nil {
		closeRuntimeFeedClient(t, ctx, client)
		t.Fatal(err)
	}
	return client, requests
}

// candidateAnswer decodes the rows routeViewClient.Candidates answered.
func candidateAnswer(t *testing.T, rows []json.RawMessage) ([]candidateEntry, []byte) {
	t.Helper()
	entries := make([]candidateEntry, len(rows))
	var raw []byte
	for i := range rows {
		if err := json.Unmarshal(rows[i], &entries[i]); err != nil {
			t.Fatalf("row %d %s: %v", i, rows[i], err)
		}
		raw = append(raw, rows[i]...)
	}
	return entries, raw
}

// TestCandidateScanListsHiddenPaths is the candidate scan contract show rib reads,
// through routeViewClient.Candidates and the daemon's readCandidates: a prefix
// the central chain hides still appears, with every source's path marked
// hidden by the central chain and named by its attachment, a selected prefix
// shows its selected path, a tagged path shows its tag (zero included), the
// answer is sorted by prefix, a scan asked for one prefix answers that prefix
// alone, and the JSON keys are kebab-case.
func TestCandidateScanListsHiddenPaths(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	static := redistevents.RegisterProtocol("static")
	bogon := netip.MustParsePrefix("192.0.2.0/24")
	kept := netip.MustParsePrefix("10.70.0.0/24")
	previous := ribpolicy.Current()
	snap, err := ribpolicy.NewSnapshot(nil, candidateChain(func(r ribpolicy.Route) ribpolicy.Verdict {
		if r.Prefix == bogon {
			return ribpolicy.Verdict{Action: ribpolicy.ActionReject}
		}
		return ribpolicy.Verdict{Action: ribpolicy.ActionAccept}
	}))
	if err != nil {
		t.Fatalf("NewSnapshot: %v", err)
	}
	ribpolicy.Set(snap)
	t.Cleanup(func() { ribpolicy.Set(previous) })

	loc := locrib.NewRIB()
	loc.Insert(family.IPv4Unicast, bogon, locrib.Path{Source: static, NextHop: netip.MustParseAddr("192.0.2.1")})
	loc.Insert(family.IPv4Unicast, kept, locrib.Path{Source: static, NextHop: netip.MustParseAddr("192.0.2.1"), HasTag: true})

	client, _ := candidatesThroughAuthority(t, ctx, loc)
	defer closeRuntimeFeedClient(t, ctx, client)

	data, err := candidateRows(ctx, client, netip.Prefix{})
	if err != nil {
		t.Fatalf("candidate scan: %v", err)
	}
	entries, raw := candidateAnswer(t, data)
	if len(entries) != 2 {
		t.Fatalf("answer lists %d prefixes, want 2 (the hidden one included): %+v", len(entries), entries)
	}
	hidden := entries[1].Paths
	if entries[1].Prefix != bogon || len(hidden) != 1 {
		t.Fatalf("second entry %+v, want %s with one path", entries[1], bogon)
	}
	if !hidden[0].Hidden || hidden[0].Selected {
		t.Fatalf("bogon path %+v: want hidden and not selected", hidden[0])
	}
	if hidden[0].HiddenBy != "central" || hidden[0].Chain != "rib import" {
		t.Fatalf("bogon path hidden by %q chain %q, want central / rib import", hidden[0].HiddenBy, hidden[0].Chain)
	}
	if hidden[0].Source != "static" {
		t.Fatalf("bogon path source %q, want static", hidden[0].Source)
	}
	sel := entries[0].Paths
	if entries[0].Prefix != kept || len(sel) != 1 || !sel[0].Selected || sel[0].Hidden {
		t.Fatalf("first entry %+v, want %s with its one path selected", entries[0], kept)
	}
	if sel[0].Tag == nil || *sel[0].Tag != 0 {
		t.Fatalf("tag %v, want a present tag 0: zero is a real tag", sel[0].Tag)
	}
	if sel[0].HiddenBy != "" || sel[0].Chain != "" {
		t.Fatalf("selected path names hiding chain %q/%q", sel[0].HiddenBy, sel[0].Chain)
	}

	for _, key := range []string{`"hidden-by":"central"`, `"chain":"rib import"`, `"next-hop":"192.0.2.1"`, `"selected":true`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("JSON %s lacks %s", raw, key)
		}
	}

	one, err := candidateRows(ctx, client, bogon)
	if err != nil {
		t.Fatalf("candidate scan of %s: %v", bogon, err)
	}
	got, _ := candidateAnswer(t, one)
	if len(got) != 1 || got[0].Prefix != bogon {
		t.Fatalf("prefix selector answered %+v, want only %s", got, bogon)
	}
}

// TestShowRIBRefusesWhatItCannotNarrow proves show rib refuses what it cannot
// answer, through routeViewClient.ShowRIB, with the exact line that fixes each
// refusal, and that a refused line never reaches the daemon. A valid
// `| limit exact` afterwards does reach it, as the scan's one prefix, so the
// zero request count is a refusal and not a broken bridge. A `| limit family`
// naming a family this process's registry does not hold, as a forked system
// RIB does not hold a family a plugin declared at Stage 1, is not refused: the
// dispatcher judged it, and it narrows.
func TestShowRIBRefusesWhatItCannotNarrow(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client, requests := candidatesThroughAuthority(t, ctx, locrib.NewRIB())
	defer closeRuntimeFeedClient(t, ctx, client)
	// Each refusal also names its own reason, so a case refused by the wrong
	// check (a bare value caught only by the arity check) is red, and its own
	// fix line, so a refusal that shows a form other than the one that
	// corrects this line is red.
	limit := func(args ...string) sdk.PipeOperation {
		return sdk.PipeOperation{Name: ribrows.OperationLimit, Args: args}
	}
	// A word typed after the command and a value its key's kind refuses are
	// judged by the dispatcher before this runs (TestShowRIBExactAndLongerTailJudged).
	// A `| limit` with no value is refused by the dispatcher too; the rows
	// below reach the shared query as a caller that bypasses it would, and a
	// missing value's fix types the key the operator typed with the example
	// of that key's own value kind, so a fix naming another key is red.
	protocolExample, declared := showRIBKeyExample(ribrows.KeyProtocol)
	if !declared {
		t.Fatalf("show rib declares no example for | limit %s", ribrows.KeyProtocol)
	}
	protocolFix := "ze show rib | limit protocol " + protocolExample
	cases := map[string]struct {
		pipes  []sdk.PipeOperation
		reason string
		fix    string
	}{
		"missing exact value":         {[]sdk.PipeOperation{limit(ribrows.KeyExact)}, "takes one key and one value", "ze show rib | limit exact 192.0.2.0/24"},
		"missing family value":        {[]sdk.PipeOperation{limit(ribrows.KeyFamily)}, "takes one key and one value", "ze show rib | limit family ipv4/unicast"},
		"missing longest-match value": {[]sdk.PipeOperation{limit(ribrows.KeyLongestMatch)}, "takes one key and one value", "ze show rib | limit longest-match 192.0.2.1"},
		"missing key and value":       {[]sdk.PipeOperation{limit()}, "takes one key and one value", protocolFix},
		"unknown key, missing value":  {[]sdk.PipeOperation{limit("peer")}, "takes one key and one value", protocolFix},
		"key twice":                   {[]sdk.PipeOperation{limit(ribrows.KeyExact, "10.0.0.0/24"), limit(ribrows.KeyExact, "10.0.1.0/24")}, "is given twice", "ze show rib | limit exact 10.0.1.0/24"},
		"unknown key":                 {[]sdk.PipeOperation{limit("peer", "10.0.0.1")}, "has no | limit key peer", protocolFix},
		"host bits":                   {[]sdk.PipeOperation{limit(ribrows.KeyExact, "10.0.0.1/24")}, "limit exact was handed 10.0.0.1/24", "ze show rib | limit exact 10.0.0.0/24"},
		"unknown view":                {[]sdk.PipeOperation{{Name: "detail"}}, "has no operation detail", "ze show rib | best"},
		"two answers":                 {[]sdk.PipeOperation{{Name: ribrows.ViewTotals}, {Name: ribrows.ViewHistogram}}, "answers one of", "ze show rib | histogram"},
	}
	for name, tc := range cases {
		_, err := client.ShowRIB(ctx, sdk.CommandInstance{}, tc.pipes)
		if err == nil {
			t.Errorf("%s %v: accepted", name, tc.pipes)
			continue
		}
		refusal, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Errorf("%s: error %q is not an operator error with a fix", name, err)
			continue
		}
		if refusal.Fix() != tc.fix {
			t.Errorf("%s: fix %q, want %q", name, refusal.Fix(), tc.fix)
		}
		if !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("%s: error %q does not give the reason %q", name, err, tc.reason)
		}
	}
	if n := requests.count(); n != 0 {
		t.Fatalf("%d refused lines reached the daemon", n)
	}
	exact := netip.MustParsePrefix("10.0.0.0/24")
	answer, err := client.ShowRIB(ctx, sdk.CommandInstance{}, []sdk.PipeOperation{limit(ribrows.KeyExact, exact.String())})
	if err != nil {
		t.Fatalf("valid | limit exact refused: %v", err)
	}
	if routes, ok := answer.(ribrows.CountedRoutes[showRIBRowAttributes]); !ok || routes.Routes.Routes == nil || routes.RoutesTotal != 0 {
		t.Fatalf("an empty Loc-RIB answered %#v, want the empty routes envelope", answer)
	}
	if n := requests.count(); n != 1 {
		t.Fatalf("valid line sent %d candidate requests, want 1", n)
	}
	// A family the dispatcher judged against the daemon's registry, which
	// holds the families plugins declare at Stage 1, is absent from a forked
	// system RIB's own registry. It narrows to that family's rows, here none,
	// and is never refused again.
	const declaredFamily = "plugin-afi/plugin-declared"
	if _, held := family.LookupFamily(declaredFamily); held {
		t.Fatalf("%s is registered in this process; the case needs a name it does not hold", declaredFamily)
	}
	answer, err = client.ShowRIB(ctx, sdk.CommandInstance{}, []sdk.PipeOperation{limit(ribrows.KeyFamily, declaredFamily)})
	if err != nil {
		t.Fatalf("| limit family %s, judged by the dispatcher, refused: %v", declaredFamily, err)
	}
	if routes, ok := answer.(ribrows.CountedRoutes[showRIBRowAttributes]); !ok || routes.Routes.Routes == nil || routes.RoutesTotal != 0 {
		t.Fatalf("| limit family %s answered %#v, want the empty routes envelope", declaredFamily, answer)
	}
	if n := requests.count(); n != 2 {
		t.Fatalf("| limit family %s sent %d candidate requests in all, want 2", declaredFamily, n)
	}
	requests.mu.Lock()
	sent := requests.inputs[0].Prefix
	requests.mu.Unlock()
	if sent != exact {
		t.Fatalf("the scan was asked for %s, want the exact prefix %s", sent, exact)
	}
}

// TestCandidateScanNoLocRIBRefuses proves that a daemon with no Loc-RIB
// says so rather than answer an empty candidate list: the routing view a
// system RIB must open before `show rib` can read its candidate scan is refused,
// and no lease is left behind for a read to answer from.
func TestCandidateScanNoLocRIBRefuses(t *testing.T) {
	var authority routeViewAuthority
	owner := routeViewOwner()
	_, err := authority.open(context.Background(), owner, nil, rpc.RouteViewOpenInput{})
	if err == nil {
		if cleanupErr := authority.cleanup(owner); cleanupErr != nil {
			t.Error(cleanupErr)
		}
		t.Fatal("no Loc-RIB opened a routing view")
	}
	requireRouteViewRefusal(t, err, "The daemon's selected routing table is unavailable", "Call route-view-open on the daemon's authenticated plugin connection")
	if refusal, _ := errors.AsType[*opererr.Error](err); refusal.Why() != "A complete selected view is required before forwarding" {
		t.Fatalf("refusal why = %q, want the nil Loc-RIB consequence", refusal.Why())
	}
	authority.mu.Lock()
	active := authority.active
	authority.mu.Unlock()
	if active != nil {
		t.Fatal("a refused open left a routing-view lease")
	}
}
