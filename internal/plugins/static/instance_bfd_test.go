// Design: docs/architecture/static-routes.md -- BFD sessions for static next hops in network instances
// Related: inject.go -- setupBFDLocked, reportBFDRefusalLocked, clearBFDRefusalLocked
// Related: diff.go -- routesEqual, routeHasBFD

package static

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/routingtable"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// recordingBFDService records EnsureSession requests and ReleaseSession calls
// and can fail EnsureSession selectively for negative tests.
type recordingBFDService struct {
	mu       sync.Mutex
	requests []bfdapi.SessionRequest
	handles  []*stopTestBFDHandle
	released []bfdapi.Key
	fail     func(bfdapi.SessionRequest) error
}

func (s *recordingBFDService) Snapshot() []bfdapi.SessionState              { return nil }
func (s *recordingBFDService) Profiles() []bfdapi.ProfileState              { return nil }
func (s *recordingBFDService) SessionDetail(_ string) []bfdapi.SessionState { return nil }

func (s *recordingBFDService) EnsureSession(req bfdapi.SessionRequest) (bfdapi.SessionHandle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, req)
	if s.fail != nil {
		if err := s.fail(req); err != nil {
			return nil, err
		}
	}
	h := &stopTestBFDHandle{key: req.Key(), ch: make(chan bfdapi.StateChange, 4)}
	s.handles = append(s.handles, h)
	return h, nil
}

func (s *recordingBFDService) ReleaseSession(h bfdapi.SessionHandle) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.released = append(s.released, h.Key())
	return nil
}

// subjectWarningRecorder records active report-bus warnings keyed by (code, subject).
type subjectWarningRecorder struct {
	mu      sync.Mutex
	active  map[string]sdk.Issue
	cleared []string
}

func newSubjectWarningRecorder() *subjectWarningRecorder {
	return &subjectWarningRecorder{active: make(map[string]sdk.Issue)}
}

func warningMapKey(code, subject string) string { return code + "\x00" + subject }

func (r *subjectWarningRecorder) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if issue.Severity == rpc.ReportWarning {
		r.active[warningMapKey(issue.Code, issue.Subject)] = issue
	}
	return nil
}

func (r *subjectWarningRecorder) ClearIssue(_ context.Context, code, subject string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.active, warningMapKey(code, subject))
	r.cleared = append(r.cleared, warningMapKey(code, subject))
	return nil
}

func (r *subjectWarningRecorder) warningsFor(code string) []sdk.Issue {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []sdk.Issue
	for _, issue := range r.active {
		if issue.Code == code {
			out = append(out, issue)
		}
	}
	return out
}

// VALIDATES: spec-vrf-4d-bfd AC-6 and parent AC-18 -- a static next hop in a
// named network instance asks BFD for a session in that instance (`req.VRF == "red"`),
// a default-table static next hop asks in the default instance (`req.VRF == ""`),
// and a BFD Down event on `red`'s session withdraws the next hop from `red`'s
// table 1001 Loc-RIB while leaving the default table's Loc-RIB untouched.
// PREVENTS: static routes in a named instance opening BFD sessions in the default
// instance or cross-contaminating Loc-RIB state when the same peer IP exists in
// both instances.
//
// MUTATION: clear `VRF: rs.route.NetworkInstance` in setupBFDLocked, and red's
// request has VRF == "".
func TestClientSessionFollowsInstance(t *testing.T) {
	tables := locrib.NewTableSet()
	rm := newRouteManager(&mockStaticBackend{})
	rm.setLocRIB(tables.Main(), nil)
	rm.setInstanceStores(localInstanceStores(tables))
	svc := &recordingBFDService{}
	rm.setBFD(svc)
	t.Cleanup(rm.shutdown)

	peer := netip.MustParseAddr("192.0.2.2")
	redPrefix := netip.MustParsePrefix("10.99.0.0/24")
	defPrefix := netip.MustParsePrefix("10.98.0.0/24")
	routes := []staticRoute{
		{
			Prefix:          redPrefix,
			Table:           1001,
			TableName:       "red",
			NetworkInstance: "red",
			Action:          actionForward,
			NextHops:        []nextHop{{Address: peer, Weight: 1, BFDEnabled: true, BFDProfile: "fast"}},
		},
		{
			Prefix:   defPrefix,
			Table:    0,
			Action:   actionForward,
			NextHops: []nextHop{{Address: peer, Weight: 1, BFDEnabled: true, BFDProfile: "fast"}},
		},
	}
	require.NoError(t, rm.applyRoutes(routes))

	require.Len(t, svc.requests, 2)
	require.Equal(t, "red", svc.requests[0].VRF)
	require.Equal(t, peer, svc.requests[0].Peer)
	require.Equal(t, "fast", svc.requests[0].Profile)
	require.Empty(t, svc.requests[1].VRF)
	require.Equal(t, peer, svc.requests[1].Peer)

	redHandle := svc.handles[0]
	defHandle := svc.handles[1]

	// Both sessions come Up: both Loc-RIBs hold their routes.
	redHandle.ch <- bfdapi.StateChange{Key: redHandle.key, State: bfdapi.StateUp, When: time.Now()}
	defHandle.ch <- bfdapi.StateChange{Key: defHandle.key, State: bfdapi.StateUp, When: time.Now()}
	awaitNextHop(t, rm, routeKey{table: 1001, prefix: redPrefix}, "red active", func(n nhState) bool { return n.active })
	awaitNextHop(t, rm, routeKey{table: 0, prefix: defPrefix}, "default active", func(n nhState) bool { return n.active })

	redRIB, err := tables.Table(1001)
	require.NoError(t, err)
	_, held := redRIB.Best(family.IPv4Unicast, redPrefix)
	require.True(t, held, "red table 1001 must hold 10.99.0.0/24 while BFD is Up")
	_, held = tables.Main().Best(family.IPv4Unicast, defPrefix)
	require.True(t, held, "default table must hold 10.98.0.0/24 while BFD is Up")

	// BFD Down on red withdraws 10.99.0.0/24 from table 1001 only; default stays Up.
	redHandle.ch <- bfdapi.StateChange{Key: redHandle.key, State: bfdapi.StateDown, When: time.Now()}
	awaitNextHop(t, rm, routeKey{table: 1001, prefix: redPrefix}, "red inactive after BFD Down", func(n nhState) bool { return !n.active })

	_, held = redRIB.Best(family.IPv4Unicast, redPrefix)
	require.False(t, held, "red table 1001 must withdraw 10.99.0.0/24 when BFD is Down")
	_, held = tables.Main().Best(family.IPv4Unicast, defPrefix)
	require.True(t, held, "default table must keep 10.98.0.0/24 untouched when red BFD is Down")

	// BFD Up on red restores 10.99.0.0/24 in table 1001.
	redHandle.ch <- bfdapi.StateChange{Key: redHandle.key, State: bfdapi.StateUp, When: time.Now()}
	awaitNextHop(t, rm, routeKey{table: 1001, prefix: redPrefix}, "red active after recovery", func(n nhState) bool { return n.active })
	_, held = redRIB.Best(family.IPv4Unicast, redPrefix)
	require.True(t, held, "red table 1001 must restore 10.99.0.0/24 when BFD recovers")
}

// VALIDATES: spec-vrf-4d-bfd AC-13 -- renaming a network instance (`red` -> `blue`)
// while keeping its table ID (1001) releases the `red` BFD session and opens a `blue`
// BFD session for a route with BFD, while a control route without BFD in the same
// instance is not reprogrammed and emits no redistribute events.
// PREVENTS: a renamed instance leaving BFD sessions pinned to the old instance name,
// or needlessly churning routes that do not use BFD.
//
// MUTATION: remove the NetworkInstance + routeHasBFD check in routesEqual, and the
// BFD route never releases `red` or requests `blue`. Compare NetworkInstance
// unconditionally in routesEqual, and the non-BFD control route emits redistribute
// events on rename.
func TestInstanceRenameMovesBFDSession(t *testing.T) {
	bus := &staticRecordingBus{}
	setEventBus(bus)
	t.Cleanup(func() { eventBusPtr.Store(nil) })

	tables := locrib.NewTableSet()
	rm := newRouteManager(&mockStaticBackend{})
	rm.setLocRIB(tables.Main(), nil)
	rm.setInstanceStores(localInstanceStores(tables))
	svc := &recordingBFDService{}
	rm.setBFD(svc)
	t.Cleanup(rm.shutdown)

	bfdPrefix := netip.MustParsePrefix("10.99.0.0/24")
	plainPrefix := netip.MustParsePrefix("10.97.0.0/24")
	peer := netip.MustParseAddr("192.0.2.2")

	makeRoutes := func(instance string) []staticRoute {
		return []staticRoute{
			{
				Prefix:          bfdPrefix,
				Table:           1001,
				TableName:       instance,
				NetworkInstance: instance,
				Action:          actionForward,
				NextHops:        []nextHop{{Address: peer, Weight: 1, BFDEnabled: true, BFDProfile: "fast"}},
			},
			{
				Prefix:          plainPrefix,
				Table:           1001,
				TableName:       instance,
				NetworkInstance: instance,
				Action:          actionForward,
				NextHops:        []nextHop{{Address: peer, Weight: 1}},
			},
		}
	}

	require.NoError(t, rm.applyRoutes(makeRoutes("red")))
	require.Len(t, svc.requests, 1)
	require.Equal(t, "red", svc.requests[0].VRF)
	require.Empty(t, svc.released)

	bus.reset()
	require.NoError(t, rm.applyRoutes(makeRoutes("blue")))

	// The BFD route released `red` and requested `blue`.
	require.Len(t, svc.released, 1)
	require.Equal(t, "red", svc.released[0].VRF)
	require.Len(t, svc.requests, 2)
	require.Equal(t, "blue", svc.requests[1].VRF)

	// Control: the non-BFD route emitted no redistribute event on rename, and
	// its routeState kept the updated instance name.
	for _, batch := range bus.events() {
		for _, entry := range batch.Entries {
			require.NotEqual(t, plainPrefix, entry.Prefix,
				"non-BFD route must not reprogram or emit redistribute events on instance rename")
		}
	}
	rm.mu.Lock()
	plainState := rm.routes[routeKey{table: 1001, prefix: plainPrefix}]
	rm.mu.Unlock()
	require.NotNil(t, plainState)
	require.Equal(t, "blue", plainState.route.NetworkInstance)
	require.Equal(t, "blue", plainState.route.TableName)
}

// VALIDATES: spec-vrf-4d-bfd AC-17 -- when BFD refuses a session at route apply
// (for example an IPv6 peer while `bfd { bind-v6 false }` is set), the next hop
// stays active without BFD, a WARN line carries `doctor-static-bfd-untracked`,
// and one report-bus warning under `doctor-static-bfd-untracked` names the
// instance, prefix, next hop, refusal reason, and operator fix command. Removing
// the route (or re-applying once BFD accepts the session) withdraws the warning.
// PREVENTS: a refused BFD session silently leaving a static route unmonitored with
// no report-bus warning, or leaking a stale warning after the route is removed.
//
// MUTATION: skip reportBFDRefusalLocked in setupBFDLocked, and no warning is raised.
// Skip clearBFDRefusalLocked in releaseBFDLocked, and the warning survives removal.
func TestRefusedBFDSessionIsReported(t *testing.T) {
	meta := diagnostic.Lookup(doctorCodeStaticBFD)
	require.NotNil(t, meta, "doctorCodeStaticBFD must be registered in diagnostic registry")

	var logBuf bytes.Buffer
	prevLog := logger()
	setLogger(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { setLogger(prevLog) })

	tables := locrib.NewTableSet()
	rm := newRouteManager(&mockStaticBackend{})
	rm.setLocRIB(tables.Main(), nil)
	rm.setInstanceStores(localInstanceStores(tables))

	recorder := newSubjectWarningRecorder()
	queue := issuequeue.Start(recorder)
	t.Cleanup(queue.Stop)
	rm.setIssueQueue(queue)

	refusalErr := errors.New("bfd: IPv6 peer refused because no IPv6 socket is bound (bfd > bind-v6 is false)")
	shouldFail := true
	svc := &recordingBFDService{
		fail: func(_ bfdapi.SessionRequest) error {
			if shouldFail {
				return refusalErr
			}
			return nil
		},
	}
	rm.setBFD(svc)
	t.Cleanup(rm.shutdown)

	redPrefix := netip.MustParsePrefix("2001:db8:1::/48")
	redPeer := netip.MustParseAddr("2001:db8::2")
	defPrefix := netip.MustParsePrefix("2001:db8:2::/48")
	defPeer := netip.MustParseAddr("2001:db8::3")

	redRoute := staticRoute{
		Prefix:          redPrefix,
		Table:           1001,
		TableName:       "red",
		NetworkInstance: "red",
		Action:          actionForward,
		NextHops:        []nextHop{{Address: redPeer, Weight: 1, BFDEnabled: true, BFDProfile: "fast"}},
	}
	defRoute := staticRoute{
		Prefix:   defPrefix,
		Table:    0,
		Action:   actionForward,
		NextHops: []nextHop{{Address: defPeer, Weight: 1, BFDEnabled: true, BFDProfile: "fast"}},
	}

	require.NoError(t, rm.applyRoutes([]staticRoute{redRoute, defRoute}))
	queue.Flush()

	// Both next hops remain active without BFD in their respective Loc-RIBs.
	redRIB, err := tables.Table(1001)
	require.NoError(t, err)
	_, held := redRIB.Best(family.IPv6Unicast, redPrefix)
	require.True(t, held, "red route must stay active without BFD when EnsureSession fails")
	_, held = tables.Main().Best(family.IPv6Unicast, defPrefix)
	require.True(t, held, "default route must stay active without BFD when EnsureSession fails")

	// Two distinct warnings are raised, one per (table, prefix, next-hop).
	warnings := recorder.warningsFor(doctorCodeStaticBFD)
	require.Len(t, warnings, 2)

	bySubject := make(map[string]sdk.Issue, len(warnings))
	for _, w := range warnings {
		bySubject[w.Subject] = w
	}
	redWarn, ok := bySubject[staticBFDWarningSubject(redRoute, redPeer)]
	require.True(t, ok, "missing warning for red route")
	require.Contains(t, redWarn.Message, "network instance red")
	require.Contains(t, redWarn.Message, redPrefix.String())
	require.Contains(t, redWarn.Message, redPeer.String())
	require.Contains(t, redWarn.Message, refusalErr.Error())
	require.Equal(t, "set bfd bind-v6 true", redWarn.Fix)

	defWarn, ok := bySubject[staticBFDWarningSubject(defRoute, defPeer)]
	require.True(t, ok, "missing warning for default route")
	require.Contains(t, defWarn.Message, "default")
	require.Contains(t, defWarn.Message, defPrefix.String())
	require.Contains(t, defWarn.Message, defPeer.String())
	require.Equal(t, "set bfd bind-v6 true", defWarn.Fix)

	require.Contains(t, logBuf.String(), doctorCodeStaticBFD)

	// Removing redRoute withdraws red's warning while keeping default's.
	require.NoError(t, rm.applyRoutes([]staticRoute{defRoute}))
	queue.Flush()
	warnings = recorder.warningsFor(doctorCodeStaticBFD)
	require.Len(t, warnings, 1)
	require.Equal(t, staticBFDWarningSubject(defRoute, defPeer), warnings[0].Subject)

	// Once EnsureSession succeeds (e.g. setBFD / re-apply), default's warning clears too.
	shouldFail = false
	rm.setBFD(svc)
	queue.Flush()
	require.Empty(t, recorder.warningsFor(doctorCodeStaticBFD))
}

// VALIDATES: spec-vrf-4d-bfd AC-16 -- an enabled bfd container on a next hop of a named
// network instance is accepted when BFD is active and its profile is valid, and refused
// naming `network instance red static route 0.0.0.0/0 next hop 192.0.2.254` when the
// profile is undefined or passive or when the bfd section is absent or disabled. A route
// of the main table keeps its `static route <prefix> next-hop <addr>` refusal path.
// PREVENTS: a named-instance static route with a bad or disabled BFD config either passing
// commit or printing a refusal path that omits its network instance.
//
// MUTATION: drop the NetworkInstance branch in bfdNextHopPath, and every named-instance
// refusal loses `network instance red`.
func TestInstanceProfileRefusalNamesInstance(t *testing.T) {
	const (
		bfdActive   = `{"bfd":{"profile":{"fast":{"detect-multiplier":"5"},"quiet":{"passive":"true"}}}}`
		bfdDisabled = `{"bfd":{"enabled":"false","profile":{"fast":{"detect-multiplier":"5"}}}}`
		wantPath    = "network instance red static route 0.0.0.0/0 next hop 192.0.2.254"
	)
	for _, tc := range []struct {
		name string
		hops string
	}{
		{"named profile", `"192.0.2.254":{"bfd":{"profile":"fast"}}`},
		{"bare bfd container", `"192.0.2.254":{"bfd":{}}`},
		{"second hop", `"192.0.2.253":{},"192.0.2.254":{"bfd":{"profile":"fast"}}`},
	} {
		t.Run("accepted/"+tc.name, func(t *testing.T) {
			routes, err := verifyInstanceSections([]sdk.ConfigSection{
				{Root: "bfd", Data: bfdActive},
				instanceSection("red", 1001, `"0.0.0.0/0":{"next":{"hop":{`+tc.hops+`}}}`),
			})
			require.NoError(t, err)
			require.Len(t, routes, 1)
			require.Equal(t, "red", routes[0].NetworkInstance)
		})
	}

	for _, tc := range []struct {
		name           string
		bfdData        string
		withBFD        bool
		hops           string
		profileRefusal bool
		wantErr        string
	}{
		{"undefined profile", bfdActive, true, `"192.0.2.254":{"bfd":{"profile":"ghost"}}`, true, `profile "ghost" is not defined`},
		{"second hop undefined profile", bfdActive, true, `"192.0.2.253":{},"192.0.2.254":{"bfd":{"profile":"ghost"}}`, true, `profile "ghost" is not defined`},
		{"passive profile", bfdActive, true, `"192.0.2.254":{"bfd":{"profile":"quiet"}}`, true, `profile "quiet" sets passive`},
		{"no bfd section with profile", "", false, `"192.0.2.254":{"bfd":{"profile":"fast"}}`, false, "the config has no bfd section"},
		{"no bfd section bare", "", false, `"192.0.2.254":{"bfd":{}}`, false, "the config has no bfd section"},
		{"bfd disabled with profile", bfdDisabled, true, `"192.0.2.254":{"bfd":{"profile":"fast"}}`, false, "bfd { enabled false }"},
		{"bfd disabled bare", bfdDisabled, true, `"192.0.2.254":{"bfd":{}}`, false, "bfd { enabled false }"},
	} {
		t.Run("refused/"+tc.name, func(t *testing.T) {
			sections := []sdk.ConfigSection{
				instanceSection("red", 1001, `"0.0.0.0/0":{"next":{"hop":{`+tc.hops+`}}}`),
			}
			if tc.withBFD {
				sections = append([]sdk.ConfigSection{{Root: "bfd", Data: tc.bfdData}}, sections...)
			}
			_, err := verifyInstanceSections(sections)
			require.Error(t, err)
			if tc.profileRefusal {
				require.True(t, strings.HasPrefix(err.Error(), wantPath+": "), "got %q, want prefix %q", err.Error(), wantPath+": ")
			} else {
				require.Contains(t, err.Error(), "remove the bfd opt-in of "+wantPath)
			}
			require.Contains(t, err.Error(), tc.wantErr)
		})
	}

	t.Run("default and named routing table accepted", func(t *testing.T) {
		hop := `{"next":{"hop":{"192.0.2.254":{"bfd":{"profile":"fast"}}}}}`
		_, err := verifyInstanceSections([]sdk.ConfigSection{
			{Root: "bfd", Data: bfdActive},
			{Root: pluginName, Data: wrap("0.0.0.0/0", hop)},
			{Root: routingtable.ConfigRoot, Data: `{"routing":{"table":{"lab":{"id":"100","static":{"route":{"0.0.0.0/0":` + hop + `}}}}}}`},
		})
		require.NoError(t, err)
	})

	t.Run("default table keeps existing path", func(t *testing.T) {
		_, err := verifyInstanceSections([]sdk.ConfigSection{
			{Root: "bfd", Data: bfdActive},
			{Root: pluginName, Data: wrap("0.0.0.0/0", `{"next":{"hop":{"192.0.2.254":{"bfd":{"profile":"ghost"}}}}}`)},
		})
		require.Error(t, err)
		require.True(t, strings.HasPrefix(err.Error(), "static route 0.0.0.0/0 next-hop 192.0.2.254: "), "got %q", err.Error())
		require.NotContains(t, err.Error(), "network instance")
	})
}
