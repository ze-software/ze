package cmd

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/command/grammar"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

// stubService is a tiny api.Service impl that returns canned snapshot
// data. Used to drive the CLI handlers without spinning up the real
// BFD engine.
type stubService struct {
	sessions []bfdapi.SessionState
	profiles []bfdapi.ProfileState
}

func (s *stubService) EnsureSession(_ bfdapi.SessionRequest) (bfdapi.SessionHandle, error) {
	return nil, nil //nolint:nilnil // unused in these tests
}
func (s *stubService) ReleaseSession(_ bfdapi.SessionHandle) error { return nil }
func (s *stubService) Snapshot() []bfdapi.SessionState             { return s.sessions }
func (s *stubService) SessionDetail(peer string) []bfdapi.SessionState {
	var matching []bfdapi.SessionState
	for i := range s.sessions {
		if s.sessions[i].Peer == peer {
			matching = append(matching, s.sessions[i])
		}
	}
	return matching
}
func (s *stubService) Profiles() []bfdapi.ProfileState { return s.profiles }

func withStubService(t *testing.T, svc bfdapi.Service) {
	t.Helper()
	prev := bfdapi.GetService()
	bfdapi.SetService(svc)
	t.Cleanup(func() { bfdapi.SetService(prev) })
}

func marshalBFDRespJSON(t *testing.T, resp *plugin.Response) []byte {
	t.Helper()
	if resp == nil {
		t.Fatal("nil response")
	}
	if resp.Status != plugin.StatusDone {
		t.Fatalf("status = %q, want %q (error: %s)", resp.Status, plugin.StatusDone, resp.Error)
	}
	raw, err := json.Marshal(resp.Data)
	if err != nil {
		t.Fatalf("marshal response data: %v", err)
	}
	return raw
}

// VALIDATES: handleShowBFD returns StatusDone with a named {"sessions": [...]}
// envelope containing every session surfaced by Service.Snapshot, in the order
// Service returned them, and a non-nil empty slice when Snapshot is nil.
// PREVENTS: regressions in the CLI -> pluginserver -> bfd.api call chain that
// would emit a bare array or silently return an empty array.
func TestHandleShowSessions(t *testing.T) {
	withStubService(t, &stubService{sessions: []bfdapi.SessionState{
		{Peer: "203.0.113.1", VRF: "default", Mode: "single-hop", State: "up"},
		{Peer: "203.0.113.2", VRF: "default", Mode: "single-hop", State: "down"},
	}})
	resp, err := handleShowBFD(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("handleShowBFD: %v", err)
	}
	if resp.Status != plugin.StatusDone {
		t.Fatalf("status = %q, want %q", resp.Status, plugin.StatusDone)
	}
	envelope, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("expected plugin.Map, got %T", resp.Data)
	}
	out, ok := envelope[fieldSessions].([]bfdapi.SessionState)
	if !ok {
		t.Fatalf("expected []bfdapi.SessionState under %q, got %T", fieldSessions, envelope[fieldSessions])
	}
	if len(out) != 2 || out[0].Peer != "203.0.113.1" || out[1].Peer != "203.0.113.2" {
		t.Fatalf("payload = %+v", out)
	}

	// Nil snapshot becomes non-nil empty slice so JSON encodes {"sessions":[]}.
	withStubService(t, &stubService{sessions: nil})
	emptyResp, err := handleShowBFD(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("handleShowBFD empty: %v", err)
	}
	if raw := string(marshalBFDRespJSON(t, emptyResp)); raw != `{"sessions":[]}` {
		t.Fatalf("empty JSON = %s, want %s", raw, `{"sessions":[]}`)
	}
}

// VALIDATES: handleShowBFD returns StatusError when the BFD
// plugin has not published its Service (e.g., plugin not loaded).
// PREVENTS: bare nil dereference if a future refactor drops the nil
// check.
func TestHandleShowSessions_ServiceUnavailable(t *testing.T) {
	withStubService(t, nil)
	resp, err := handleShowBFD(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("handleShowBFD: %v", err)
	}
	if resp.Status != plugin.StatusError {
		t.Fatalf("status = %q, want %q", resp.Status, plugin.StatusError)
	}
	msg := resp.Error
	if !strings.Contains(msg, "bfd: plugin not loaded") {
		t.Fatalf("message = %q", msg)
	}
}

// VALIDATES: handleShowBFD with `| limit address <peer>` for an unknown peer
// returns a StatusError containing "no session for peer", matching AC-4.
// PREVENTS: silent empty response for typos.
func TestHandleShowSession_NotFound(t *testing.T) {
	withStubService(t, &stubService{sessions: []bfdapi.SessionState{{Peer: "203.0.113.1"}}})
	args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyAddress, "198.51.100.9"}},
	})
	resp, err := handleShowBFD(nil, args)
	if err != nil {
		t.Fatalf("handleShowBFD: %v", err)
	}
	if resp.Status != plugin.StatusError {
		t.Fatalf("status = %q, want %q", resp.Status, plugin.StatusError)
	}
	msg := resp.Error
	if !strings.Contains(msg, "no session for peer") {
		t.Fatalf("message = %q", msg)
	}
}

// VALIDATES: an invalid peer on `| limit address` is refused by the key's
// ip-address kind before the command runs, with problem, why and fix (AC-11,
// AC-13: netip.ParseAddr judged it in the handler before), and a value that
// reaches the handler unjudged is answered as a disagreement, never looked up.
// PREVENTS: confusing error when the operator types garbage.
func TestHandleShowSession_InvalidPeer(t *testing.T) {
	require.NoError(t, command.RegisterCommandPath(cmdShowBFD))
	_, err := command.CanonicalLine("show bfd | limit address not-an-ip")
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("CanonicalLine accepted an invalid peer: %v", err)
	}
	if refusal.Problem() != "invalid IP address in | limit address" {
		t.Fatalf("problem = %q", refusal.Problem())
	}
	if refusal.Fix() != "show bfd | limit address 192.0.2.1" {
		t.Fatalf("fix = %q", refusal.Fix())
	}

	withStubService(t, &stubService{})
	args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyAddress, "not-an-ip"}},
	})
	resp, err := handleShowBFD(nil, args)
	if err != nil {
		t.Fatalf("handleShowBFD: %v", err)
	}
	if resp.Status != plugin.StatusError {
		t.Fatalf("status = %q, want %q", resp.Status, plugin.StatusError)
	}
	if !strings.Contains(resp.Error, "disagree") {
		t.Fatalf("message = %q", resp.Error)
	}
}

// VALIDATES: handleShowBFD with `| limit address <peer>` selects the matching
// session into a named {"sessions": [...]} envelope and refuses multiple
// address limits.
// PREVENTS: broken peer narrowing or unguarded duplicate limit pipes.
func TestHandleShowBFD_LimitAddress(t *testing.T) {
	withStubService(t, &stubService{sessions: []bfdapi.SessionState{
		{Peer: "203.0.113.1", VRF: "default", Mode: "single-hop", State: "up", Profile: "fast"},
		{Peer: "203.0.113.2", VRF: "default", Mode: "single-hop", State: "down"},
	}})

	hitArgs := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyAddress, "203.0.113.1"}},
	})
	resp, err := handleShowBFD(nil, hitArgs)
	if err != nil {
		t.Fatalf("handleShowBFD limit hit: %v", err)
	}
	if resp.Status != plugin.StatusDone {
		t.Fatalf("hit status = %q, want %q (%s)", resp.Status, plugin.StatusDone, resp.Error)
	}
	envelope, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("expected plugin.Map, got %T", resp.Data)
	}
	rows, ok := envelope[fieldSessions].([]bfdapi.SessionState)
	if !ok || len(rows) != 1 || rows[0].Peer != "203.0.113.1" {
		t.Fatalf("limit hit payload = %+v", envelope)
	}

	dupArgs := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyAddress, "203.0.113.1"}},
		{Name: pipeOpLimit, Args: []string{limitKeyAddress, "203.0.113.2"}},
	})
	resp, err = handleShowBFD(nil, dupArgs)
	if err != nil {
		t.Fatalf("handleShowBFD multiple limits: %v", err)
	}
	if resp.Status != plugin.StatusError {
		t.Fatalf("dup status = %q, want %q", resp.Status, plugin.StatusError)
	}
}

// VALIDATES: spec-vrf-4d AC-3 and AC-5: `| limit address <peer>` answers the
// session of that peer in each instance, in the whole answer and in both views,
// and every row names its instance under network-instance.
// PREVENTS: an operator who sees one of two sessions, or two rows that do not say
// which is which.
// MUTATION: keep only sessions[:1] of the answer of SessionDetail in
// handleShowBFD, and red is missing. Name the constant fieldNetworkInstance or the
// JSON key of SessionState.VRF "vrf", and that view has no network-instance.
func TestHandleShowBFD_LimitAddressListsEachInstance(t *testing.T) {
	withStubService(t, &stubService{sessions: []bfdapi.SessionState{
		{Peer: "192.0.2.7", VRF: "default", Mode: "single-hop", State: "up"},
		{Peer: "192.0.2.9", VRF: "default", Mode: "single-hop", State: "up"},
		{Peer: "192.0.2.7", VRF: "red", Mode: "single-hop", State: "down"},
	}})
	limit := command.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyAddress, "192.0.2.7"}}
	for name, operations := range map[string][]command.PipeOperation{
		"whole":   {limit},
		"status":  {limit, {Name: pipeOpStatus}},
		"summary": {limit, {Name: pipeOpSummary}},
	} {
		t.Run(name, func(t *testing.T) {
			resp, err := handleShowBFD(nil, commandtest.Args().WithPipeOperations(operations))
			require.NoError(t, err)
			var answer struct {
				Sessions []map[string]any `json:"sessions"`
			}
			require.NoError(t, json.Unmarshal(marshalBFDRespJSON(t, resp), &answer))
			require.Len(t, answer.Sessions, 2)
			for i, instance := range []string{"default", "red"} {
				require.Equal(t, "192.0.2.7", answer.Sessions[i]["peer"])
				require.Equal(t, instance, answer.Sessions[i]["network-instance"])
				require.NotContains(t, answer.Sessions[i], "vrf")
			}
		})
	}
}

// VALIDATES: handleShowBFD projects `| status` and `| summary` views, composes
// them with `| limit address <peer>`, and is handed `| status` alone for
// `show bfd | status | summary`, the summary left to the engine's generic.
// PREVENTS: broken status/summary view projections, or two views reaching the
// handler, which refuses them as an internal fault
// (TestHandleShowBFD_TwoViewsAreAnInternalFault).
func TestHandleShowBFD_StatusAndSummary(t *testing.T) {
	withStubService(t, &stubService{sessions: []bfdapi.SessionState{
		{Peer: "203.0.113.1", VRF: "default", Mode: "single-hop", State: "up", Diag: "none", DetectMult: 3, TxInterval: 50 * time.Millisecond, RxInterval: 50 * time.Millisecond, DetectionInterval: 150 * time.Millisecond, Profile: "fast"},
		{Peer: "203.0.113.2", VRF: "default", Mode: "single-hop", State: "down", Diag: "control-detection-time-expired", DetectMult: 3},
		{Peer: "203.0.113.3", VRF: "default", Mode: "multi-hop", State: "init", Diag: "none", DetectMult: 3},
		{Peer: "203.0.113.4", VRF: "default", Mode: "single-hop", State: "admin-down", Diag: "administratively-down", DetectMult: 3},
	}})

	statusResp, err := handleShowBFD(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: pipeOpStatus}}))
	if err != nil {
		t.Fatalf("handleShowBFD status: %v", err)
	}
	if statusResp.Status != plugin.StatusDone {
		t.Fatalf("status = %q, want %q (%s)", statusResp.Status, plugin.StatusDone, statusResp.Error)
	}
	statusMap, ok := statusResp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("expected plugin.Map, got %T", statusResp.Data)
	}
	if statusMap["total"] != 4 || statusMap["up"] != 1 || statusMap["down"] != 1 || statusMap["init"] != 1 || statusMap["admin-down"] != 1 {
		t.Fatalf("status counts = %+v", statusMap)
	}

	summaryResp, err := handleShowBFD(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyAddress, "203.0.113.1"}},
		{Name: pipeOpSummary},
	}))
	if err != nil {
		t.Fatalf("handleShowBFD summary: %v", err)
	}
	if summaryResp.Status != plugin.StatusDone {
		t.Fatalf("summary status = %q, want %q (%s)", summaryResp.Status, plugin.StatusDone, summaryResp.Error)
	}
	summaryMap, ok := summaryResp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("expected plugin.Map, got %T", summaryResp.Data)
	}
	if summaryMap[fieldCount] != 1 {
		t.Fatalf("summary count = %v, want 1", summaryMap[fieldCount])
	}

	// `| summary` typed after `| status` is not handed to the command: the
	// status view replaced its answer, so the engine runs the generic
	// `| summary` over it, and the handler sees one view.
	twoViews, err := command.ReadDispatchLine("show bfd | status | summary")
	if err != nil {
		t.Fatalf("ReadDispatchLine two views: %v", err)
	}
	if refusal := twoViews.ResidualRefusal(); refusal != nil {
		t.Fatalf("show bfd | status | summary refused: %v", refusal)
	}
	declared := twoViews.DeclaredOperations()
	if len(declared) != 1 || declared[0].Name != pipeOpStatus {
		t.Fatalf("show bfd | status | summary handed %+v, want | status alone", declared)
	}
}

// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view": handleShowBFD handed both `| status` and `| summary`, which the
// dispatcher never hands, answers the internal fault naming both views.
// PREVENTS: the handler answering one view and dropping the other, a silently
// wrong answer to a fault between the dispatcher and the handler.
func TestHandleShowBFD_TwoViewsAreAnInternalFault(t *testing.T) {
	withStubService(t, &stubService{sessions: []bfdapi.SessionState{
		{Peer: "203.0.113.1", VRF: "default", Mode: "single-hop", State: "up", DetectMult: 3},
	}})

	for _, ops := range [][]command.PipeOperation{
		{{Name: pipeOpStatus}, {Name: pipeOpSummary}},
		{{Name: pipeOpSummary}, {Name: pipeOpStatus}},
	} {
		resp, err := handleShowBFD(nil, commandtest.Args().WithPipeOperations(ops))
		if err != nil {
			t.Fatalf("handleShowBFD %+v: %v", ops, err)
		}
		if resp.Status != plugin.StatusError {
			t.Fatalf("%+v status = %q, want %q", ops, resp.Status, plugin.StatusError)
		}
		want := command.TwoViewsFault(cmdShowBFD, pipeOpStatus, pipeOpSummary).Problem()
		if !strings.Contains(resp.Error, want) {
			t.Fatalf("%+v error = %q, want it to hold %q", ops, resp.Error, want)
		}
	}
}

// VALIDATES: AC-9 and AC-11 on `show bfd`: one word is the peer address of
// the default key, judged by its ip-address kind, a view word runs the view,
// and any word the command does not take (`sessions`, `session address
// <peer>`, `address <peer>` among them) gets the ordinary leftover-word
// refusal, whose fix is the `| limit address` usage.
// PREVENTS: silent acceptance of a word the command does not take, and a
// positional word reaching the handler.
func TestHandleShowBFD_RefusesRetiredPositionalArgs(t *testing.T) {
	for _, path := range []string{cmdShowBFD, cmdShowBFDProfile} {
		require.NoError(t, command.RegisterCommandPath(path))
	}
	for _, tc := range []struct{ input, want string }{
		{"show bfd 203.0.113.1", "show bfd | limit address 203.0.113.1"},
		{"show bfd status", "show bfd | status"},
		{"show bfd profile fast", "show bfd profile | limit name fast"},
	} {
		got, err := command.CanonicalLine(tc.input)
		if err != nil {
			t.Fatalf("CanonicalLine(%q): %v", tc.input, err)
		}
		if got != tc.want {
			t.Fatalf("CanonicalLine(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
	for _, tc := range []struct{ input, wantFix string }{
		{"show bfd sessions", "show bfd | limit address 192.0.2.1"},
		{"show bfd session", "show bfd | limit address 192.0.2.1"},
		{"show bfd session address 203.0.113.1", "show bfd | limit address 192.0.2.1"},
		{"show bfd session address foo", "show bfd | limit address 192.0.2.1"},
		{"show bfd address 203.0.113.1", "show bfd | limit address 192.0.2.1"},
		{"show bfd address", "show bfd | limit address 192.0.2.1"},
		{"show bfd foo", "show bfd | limit address 192.0.2.1"},
		{"show bfd profile name fast", "show bfd profile | limit name name1"},
	} {
		_, err := command.CanonicalLine(tc.input)
		refusal, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("CanonicalLine(%q) = %v, want an operator refusal", tc.input, err)
		}
		if !strings.Contains(refusal.Problem(), "does not take") {
			t.Fatalf("CanonicalLine(%q) problem = %q, want the leftover-word refusal", tc.input, refusal.Problem())
		}
		if refusal.Fix() != tc.wantFix {
			t.Fatalf("CanonicalLine(%q) fix = %q, want %q", tc.input, refusal.Fix(), tc.wantFix)
		}
	}
}

// VALIDATES: handleShowProfile returns a named {"profiles": [...]} envelope
// when no limit pipe is supplied, and the single matching profile when
// `| limit name <name>` is given. Mismatched names and retired positional
// arguments return a StatusError.
// PREVENTS: AC-4 / AC-5 regressions in the profile handler.
func TestHandleShowProfile(t *testing.T) {
	svc := &stubService{profiles: []bfdapi.ProfileState{
		{Name: "fast", DetectMult: 3, DesiredMinTxUs: 50_000, RequiredMinRxUs: 50_000},
		{Name: "slow", DetectMult: 3, DesiredMinTxUs: 1_000_000, RequiredMinRxUs: 1_000_000},
	}}
	withStubService(t, svc)

	// AC-5: bare command returns every profile in a named envelope.
	resp, err := handleShowProfile(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("handleShowProfile empty: %v", err)
	}
	if resp.Status != plugin.StatusDone {
		t.Fatalf("empty status = %q", resp.Status)
	}
	envelope, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("expected plugin.Map, got %T", resp.Data)
	}
	all, ok := envelope[fieldProfiles].([]bfdapi.ProfileState)
	if !ok {
		t.Fatalf("expected []ProfileState under %q, got %T", fieldProfiles, envelope[fieldProfiles])
	}
	if len(all) != 2 {
		t.Fatalf("all len = %d", len(all))
	}

	// AC-4: `| limit name fast` returns single object.
	limitFast := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyName, "fast"}},
	})
	resp, err = handleShowProfile(nil, limitFast)
	if err != nil {
		t.Fatalf("handleShowProfile fast: %v", err)
	}
	if resp.Status != plugin.StatusDone {
		t.Fatalf("fast status = %q", resp.Status)
	}
	one, ok := resp.Data.(bfdapi.ProfileState)
	if !ok {
		t.Fatalf("expected ProfileState, got %T", resp.Data)
	}
	if one.Name != "fast" || one.DesiredMinTxUs != 50_000 {
		t.Fatalf("fast payload = %+v", one)
	}

	// Unknown name: error.
	limitNope := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyName, "nope"}},
	})
	resp, err = handleShowProfile(nil, limitNope)
	if err != nil {
		t.Fatalf("handleShowProfile nope: %v", err)
	}
	if resp.Status != plugin.StatusError {
		t.Fatalf("nope status = %q, want %q", resp.Status, plugin.StatusError)
	}
	if !strings.Contains(resp.Error, "no profile named nope") {
		t.Fatalf("nope error = %q", resp.Error)
	}
	// The name-kind owner rule: the refusal lists the names the owner holds.
	if !strings.Contains(resp.Error, "the configured BFD profiles are fast, slow") {
		t.Fatalf("nope error = %q, want the configured profile names", resp.Error)
	}
}

// VALIDATES: `show bfd` and `show bfd profile` declare keyed `| limit` pipes
// through RegisterPipeFilters, isolate parent pipes via RegisterChildBoundary,
// partition valid keyed pipes through ReadDispatchLine, refuse unknown keys,
// and reject retired positional arguments.
// PREVENTS: Class K display-selector regressions and parent-pipe leakage.
func TestBFDClassKDisplayCommandsLimitByKey(t *testing.T) {
	bfdFilters := command.PipeFiltersForCommand(cmdShowBFD)
	if len(bfdFilters) != 3 || bfdFilters[0].Name != pipeOpLimit || bfdFilters[0].Argument != command.ArgText || !slices.Equal(bfdFilters[0].Keys, []string{limitKeyAddress}) {
		t.Fatalf("PipeFiltersForCommand(%q) = %+v, want limit(address), status, summary", cmdShowBFD, bfdFilters)
	}

	bfdLine, err := command.ReadDispatchLine("show bfd | limit address 203.0.113.1")
	if err != nil {
		t.Fatalf("ReadDispatchLine valid bfd limit: %v", err)
	}
	bfdDeclared := bfdLine.DeclaredOperations()
	if len(bfdDeclared) != 1 || bfdDeclared[0].Name != pipeOpLimit || !slices.Equal(bfdDeclared[0].Args, []string{limitKeyAddress, "203.0.113.1"}) {
		t.Fatalf("bfd declared operations = %+v", bfdDeclared)
	}

	badBFDLine, err := command.ReadDispatchLine("show bfd | limit bogus 203.0.113.1")
	if err != nil {
		t.Fatalf("ReadDispatchLine unknown bfd limit key: %v", err)
	}
	if badBFDLine.ResidualRefusal() == nil {
		t.Fatal("ReadDispatchLine accepted unknown bfd limit key bogus")
	}

	filters := command.PipeFiltersForCommand(cmdShowBFDProfile)
	if len(filters) != 1 || filters[0].Name != pipeOpLimit || filters[0].Argument != command.ArgText || !slices.Equal(filters[0].Keys, []string{limitKeyName}) {
		t.Fatalf("PipeFiltersForCommand(%q) = %+v, want single limit filter with key name", cmdShowBFDProfile, filters)
	}

	line, err := command.ReadDispatchLine("show bfd profile | limit name fast")
	if err != nil {
		t.Fatalf("ReadDispatchLine valid limit: %v", err)
	}
	declared := line.DeclaredOperations()
	if len(declared) != 1 || declared[0].Name != pipeOpLimit || !slices.Equal(declared[0].Args, []string{limitKeyName, "fast"}) {
		t.Fatalf("declared operations = %+v", declared)
	}

	badLine, err := command.ReadDispatchLine("show bfd profile | limit bogus fast")
	if err != nil {
		t.Fatalf("ReadDispatchLine unknown limit key: %v", err)
	}
	if badLine.ResidualRefusal() == nil {
		t.Fatal("ReadDispatchLine accepted unknown limit key bogus")
	}

	// The two words of the retired `show bfd profile name fast` are refused by
	// the dispatcher with the | limit fix; the handler never sees them.
	require.NoError(t, command.RegisterCommandPath(cmdShowBFDProfile))
	_, err = command.CanonicalLine("show bfd profile name fast")
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("CanonicalLine accepted the retired positional form: %v", err)
	}
	if !strings.Contains(refusal.Fix(), "| limit name") {
		t.Fatalf("retired positional fix = %q, want | limit name fix", refusal.Fix())
	}
	if filters[0].KeyKinds[limitKeyName] != command.ValueKindName {
		t.Fatalf("show bfd profile limit name kind = %q, want %q", filters[0].KeyKinds[limitKeyName], command.ValueKindName)
	}
	if bfdFilters[0].KeyKinds[limitKeyAddress] != command.ValueKindIPAddress {
		t.Fatalf("show bfd limit address kind = %q, want %q", bfdFilters[0].KeyKinds[limitKeyAddress], command.ValueKindIPAddress)
	}
}

// VALIDATES: Gate 1 (M1/M2 display metadata), Gate 3 (N1 pipe naming), and
// clean removal of retired wire methods (`ze-bfd:show-sessions`,
// `ze-bfd:show-session`) across every surviving BFD display command.
// PREVENTS: missing metadata debt or lingering retired RPC registrations.
func TestBFDStage4DisplayGates(t *testing.T) {
	commands := []string{cmdShowBFD, cmdShowBFDProfile}
	metaEntries := make([]grammar.DisplayMetadataEntry, 0, len(commands))
	pipeEntries := make([]grammar.PipeNamingEntry, 0, len(commands))
	for _, cmdPath := range commands {
		decl := command.DeclaredForCommand(cmdPath)
		metaEntries = append(metaEntries, grammar.DisplayMetadataEntry{
			Command:          cmdPath,
			PipeLayerReached: true,
			ShapeDeclared:    decl.ShapeDeclared,
			Shape:            decl.Shape,
			ColumnOrders:     len(decl.Columns),
		})
		pipeEntries = append(pipeEntries, grammar.PipeNamingEntry{
			Command:    cmdPath,
			Operations: command.PipeFiltersForCommand(cmdPath),
		})
	}

	if findings := grammar.CheckDisplayMetadata(metaEntries); len(findings) > 0 {
		t.Errorf("Gate 1 M1/M2 violations: %+v", findings)
	}
	if findings := grammar.CheckPipeNaming(pipeEntries); len(findings) > 0 {
		t.Errorf("Gate 3 N1 violations: %+v", findings)
	}

	seenShowBFD := false
	seenShowProfile := false
	for _, rpc := range plugindispatch.AllBuiltinRPCs() {
		switch rpc.WireMethod {
		case "ze-bfd:show-sessions", "ze-bfd:show-session":
			t.Errorf("retired wire method %q must not remain registered", rpc.WireMethod)
		case "ze-bfd:show-bfd":
			seenShowBFD = true
		case "ze-bfd:show-profile":
			seenShowProfile = true
		}
	}
	if !seenShowBFD || !seenShowProfile {
		t.Fatalf("expected ze-bfd:show-bfd (%v) and ze-bfd:show-profile (%v) registered", seenShowBFD, seenShowProfile)
	}
}

// VALIDATES: Gate 4 (CheckCommandPayloadContract) on bare, empty, and
// limit-narrowed payloads for `show bfd` and bare `show bfd profile`,
// plus single-key array unwrapping through `| json`.
// PREVENTS: bare JSON arrays, undeclared columns, or broken pipe rendering.
func TestBFDStage4PayloadContracts(t *testing.T) {
	sampleSvc := &stubService{
		sessions: []bfdapi.SessionState{
			{
				Peer:              "203.0.113.1",
				Local:             "203.0.113.2",
				Interface:         "eth0",
				VRF:               "default",
				Mode:              "single-hop",
				State:             "up",
				Diag:              "none",
				LocalDiscr:        1001,
				RemoteDiscr:       2002,
				TxInterval:        50 * time.Millisecond,
				RxInterval:        50 * time.Millisecond,
				DetectionInterval: 150 * time.Millisecond,
				DetectMult:        3,
				Refcount:          1,
				Profile:           "fast",
				TxPackets:         10,
				RxPackets:         12,
			},
		},
		profiles: []bfdapi.ProfileState{
			{Name: "fast", DetectMult: 3, DesiredMinTxUs: 50_000, RequiredMinRxUs: 50_000, Passive: false},
		},
	}
	withStubService(t, sampleSvc)

	bareBFD, err := handleShowBFD(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("bare show bfd: %v", err)
	}
	bareBFDRaw := marshalBFDRespJSON(t, bareBFD)
	commandtest.AssertCommandPayloadContract(t, cmdShowBFD, bareBFDRaw)

	limitBFD, err := handleShowBFD(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyAddress, "203.0.113.1"}},
	}))
	if err != nil {
		t.Fatalf("limit show bfd: %v", err)
	}
	commandtest.AssertCommandPayloadContract(t, cmdShowBFD, marshalBFDRespJSON(t, limitBFD))

	bareProf, err := handleShowProfile(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("bare show bfd profile: %v", err)
	}
	commandtest.AssertCommandPayloadContract(t, cmdShowBFDProfile, marshalBFDRespJSON(t, bareProf))

	// `| json` unwraps single-key {"sessions": [...]} to [...] for CLI JSON consumers.
	_, formatJSON, prepErr := command.ProcessPipesDefaultFormatResult("show bfd | json compact", "")
	if prepErr != "" {
		t.Fatalf("prepare json pipe: %s", prepErr)
	}
	unwrapped, pipeErr := formatJSON(string(bareBFDRaw))
	if pipeErr != "" {
		t.Fatalf("apply json pipe: %s", pipeErr)
	}
	var decoded []bfdapi.SessionState
	if err := json.Unmarshal([]byte(unwrapped), &decoded); err != nil {
		t.Fatalf("unwrapped show bfd | json is not a session array (%s): %v", unwrapped, err)
	}
	if len(decoded) != 1 || decoded[0].Peer != "203.0.113.1" {
		t.Fatalf("unwrapped sessions = %+v", decoded)
	}
}
