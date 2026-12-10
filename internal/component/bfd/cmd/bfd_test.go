package cmd

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/command/grammar"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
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
func (s *stubService) SessionDetail(peer string) (bfdapi.SessionState, bool) {
	for i := range s.sessions {
		if s.sessions[i].Peer == peer {
			return s.sessions[i], true
		}
	}
	return bfdapi.SessionState{}, false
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

// VALIDATES: handleShowBFD rejects invalid peer arguments on `| limit address`
// at parse time so operators see a descriptive error instead of "not found".
// PREVENTS: confusing error when the operator types garbage.
func TestHandleShowSession_InvalidPeer(t *testing.T) {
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
	msg := resp.Error
	if !strings.Contains(msg, "invalid peer") {
		t.Fatalf("message = %q", msg)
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

// VALIDATES: handleShowBFD projects `| status` and `| summary` views, composes
// them with `| limit address <peer>`, and refuses combining `| status | summary`.
// PREVENTS: broken status/summary view projections or silent precedence conflicts.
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

	conflictResp, err := handleShowBFD(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpStatus},
		{Name: pipeOpSummary},
	}))
	if err != nil {
		t.Fatalf("handleShowBFD conflict: %v", err)
	}
	if conflictResp.Status != plugin.StatusError {
		t.Fatalf("conflict status = %q, want %q", conflictResp.Status, plugin.StatusError)
	}
}

// VALIDATES: retired positional forms (`sessions`, `session`, `address`) on
// `show bfd` are refused with actionable pipe guidance.
// PREVENTS: silent acceptance or unhelpful errors for retired subcommand paths.
func TestHandleShowBFD_RefusesRetiredPositionalArgs(t *testing.T) {
	withStubService(t, &stubService{sessions: []bfdapi.SessionState{{Peer: "203.0.113.1", State: "up"}}})

	for _, tc := range []struct {
		name    string
		args    []string
		wantFix string
	}{
		{name: "sessions", args: []string{"sessions"}, wantFix: "show bfd"},
		{name: "session", args: []string{"session", "address", "203.0.113.1"}, wantFix: "| limit address"},
		{name: "address", args: []string{"address", "203.0.113.1"}, wantFix: "| limit address"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := handleShowBFD(nil, commandtest.Args(tc.args...))
			if err != nil {
				t.Fatalf("handleShowBFD(%v): %v", tc.args, err)
			}
			if resp.Status != plugin.StatusError {
				t.Fatalf("status = %q, want %q", resp.Status, plugin.StatusError)
			}
			if !strings.Contains(resp.Error, tc.wantFix) {
				t.Fatalf("error = %q, want substring %q", resp.Error, tc.wantFix)
			}
		})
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
}

// VALIDATES: `show bfd` and `show bfd profile` declare keyed `| limit` pipes
// through RegisterPipeFilters, isolate parent pipes via RegisterChildBoundary,
// partition valid keyed pipes through ReadDispatchLine, refuse unknown keys,
// and reject retired positional arguments.
// PREVENTS: Class K display-selector regressions and parent-pipe leakage.
func TestClassKDisplayCommandsLimitByKey(t *testing.T) {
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

	svc := &stubService{profiles: []bfdapi.ProfileState{
		{Name: "fast", DetectMult: 3, DesiredMinTxUs: 50_000, RequiredMinRxUs: 50_000},
	}}
	withStubService(t, svc)

	resp, err := handleShowProfile(nil, commandtest.Args("name", "fast"))
	if err != nil {
		t.Fatalf("handleShowProfile retired positional: %v", err)
	}
	if resp.Status != plugin.StatusError {
		t.Fatalf("retired positional status = %q, want %q", resp.Status, plugin.StatusError)
	}
	if !strings.Contains(resp.Error, "| limit name") {
		t.Fatalf("retired positional error = %q, want | limit name fix", resp.Error)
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
	for _, rpc := range pluginserver.AllBuiltinRPCs() {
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
