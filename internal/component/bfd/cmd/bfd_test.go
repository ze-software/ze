package cmd

import (
	"slices"
	"strings"
	"testing"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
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

// VALIDATES: handleShowSessions returns StatusDone with a JSON array
// containing every session surfaced by Service.Snapshot, in the order
// Service returned them. A stub service is wired in so the handler
// path runs without the real engine.
// PREVENTS: regressions in the CLI -> pluginserver -> bfd.api call
// chain that would silently return an empty array.
func TestHandleShowSessions(t *testing.T) {
	withStubService(t, &stubService{sessions: []bfdapi.SessionState{
		{Peer: "203.0.113.1", VRF: "default", Mode: "single-hop", State: "up"},
		{Peer: "203.0.113.2", VRF: "default", Mode: "single-hop", State: "down"},
	}})
	resp, err := handleShowSessions(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("handleShowSessions: %v", err)
	}
	if resp.Status != plugin.StatusDone {
		t.Fatalf("status = %q, want %q", resp.Status, plugin.StatusDone)
	}
	out, ok := resp.Data.(plugin.Slice[bfdapi.SessionState])
	if !ok {
		t.Fatalf("expected plugin.Slice[bfdapi.SessionState], got %T", resp.Data)
	}
	if len(out) != 2 || out[0].Peer != "203.0.113.1" || out[1].Peer != "203.0.113.2" {
		t.Fatalf("payload = %+v", out)
	}
}

// VALIDATES: handleShowSessions returns StatusError when the BFD
// plugin has not published its Service (e.g., plugin not loaded).
// PREVENTS: bare nil dereference if a future refactor drops the nil
// check.
func TestHandleShowSessions_ServiceUnavailable(t *testing.T) {
	withStubService(t, nil)
	resp, err := handleShowSessions(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("handleShowSessions: %v", err)
	}
	if resp.Status != plugin.StatusError {
		t.Fatalf("status = %q, want %q", resp.Status, plugin.StatusError)
	}
	msg := resp.Error
	if !strings.Contains(msg, "bfd: plugin not loaded") {
		t.Fatalf("message = %q", msg)
	}
}

// VALIDATES: handleShowSession with an unknown peer returns a
// StatusError containing "no session for peer", matching AC-3.
// PREVENTS: silent empty response for typos.
func TestHandleShowSession_NotFound(t *testing.T) {
	withStubService(t, &stubService{sessions: []bfdapi.SessionState{{Peer: "203.0.113.1"}}})
	resp, err := handleShowSession(nil, commandtest.Args("198.51.100.9"))
	if err != nil {
		t.Fatalf("handleShowSession: %v", err)
	}
	if resp.Status != plugin.StatusError {
		t.Fatalf("status = %q, want %q", resp.Status, plugin.StatusError)
	}
	msg := resp.Error
	if !strings.Contains(msg, "no session for peer") {
		t.Fatalf("message = %q", msg)
	}
}

// VALIDATES: handleShowSession rejects invalid peer arguments at parse
// time so operators see a descriptive error instead of "not found".
// PREVENTS: confusing error when the operator types garbage.
func TestHandleShowSession_InvalidPeer(t *testing.T) {
	withStubService(t, &stubService{})
	resp, err := handleShowSession(nil, commandtest.Args("not-an-ip"))
	if err != nil {
		t.Fatalf("handleShowSession: %v", err)
	}
	if resp.Status != plugin.StatusError {
		t.Fatalf("status = %q, want %q", resp.Status, plugin.StatusError)
	}
	msg := resp.Error
	if !strings.Contains(msg, "invalid peer") {
		t.Fatalf("message = %q", msg)
	}
}

// VALIDATES: handleShowProfile returns the full list when no limit pipe is
// supplied, and the single matching profile when `| limit name <name>` is given.
// Mismatched names and retired positional arguments return a StatusError.
// PREVENTS: AC-4 / AC-5 regressions in the profile handler.
func TestHandleShowProfile(t *testing.T) {
	svc := &stubService{profiles: []bfdapi.ProfileState{
		{Name: "fast", DetectMult: 3, DesiredMinTxUs: 50_000, RequiredMinRxUs: 50_000},
		{Name: "slow", DetectMult: 3, DesiredMinTxUs: 1_000_000, RequiredMinRxUs: 1_000_000},
	}}
	withStubService(t, svc)

	// AC-5: bare command returns every profile.
	resp, err := handleShowProfile(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("handleShowProfile empty: %v", err)
	}
	if resp.Status != plugin.StatusDone {
		t.Fatalf("empty status = %q", resp.Status)
	}
	all, ok := resp.Data.(plugin.Slice[bfdapi.ProfileState])
	if !ok {
		t.Fatalf("expected plugin.Slice[ProfileState], got %T", resp.Data)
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

// VALIDATES: `show bfd profile` declares `| limit name <n>` through
// RegisterPipeFilters, partitions valid keyed pipes through ReadDispatchLine,
// refuses unknown keys, and rejects retired positional arguments.
// PREVENTS: Class K display-selector regressions on BFD profiles.
func TestClassKDisplayCommandsLimitByKey(t *testing.T) {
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
