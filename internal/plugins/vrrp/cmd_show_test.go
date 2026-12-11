// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- show/clear command tests
//
// VALIDATES: AC-8 (show payload shapes + interface selector), AC-9 (clear
// resets counters without touching state).
// PREVENTS: the CommandDecl list and the dispatch switch drifting apart (a
// declared command that answers nothing), and a selector-less interface view
// silently returning every instance.

package vrrp

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// waitSettled returns the engine's instance views once none is still in
// Initialize, so a caller samples protocol state that has stopped moving.
//
// The engine drives an instance's startup transition on the instance's own
// goroutine, so `apply` returning says nothing about the FSM having left
// Initialize. Any test that compares two snapshots either side of an operation
// has to settle first, otherwise the startup transition lands between the
// samples and is attributed to whatever ran in between.
//
// Bounded and loud: a state that never settles is a real defect, and reporting
// it as "waited 2s, still initialize" is more use than a hang.
//
// The comparison goes through viewState, the same producer that FILLS the
// field. It read fsm.StateInitialize.String() until 2026-08-23, and those two
// spell one concept two ways -- "Initialize" against "initialize" -- so the
// guard matched nothing, waitSettled returned on its first poll, and the settle
// it exists to perform never happened. The symptom was the very failure this
// helper was written to remove, still arriving under load.
func waitSettled(t *testing.T, eng *engine) []instanceView {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	var views []instanceView
	for {
		views = eng.snapshots()
		moving := false
		for i := range views {
			if views[i].State == viewState(fsm.StateInitialize) {
				moving = true
				break
			}
		}
		if !moving {
			return views
		}
		if time.Now().After(deadline) {
			t.Fatalf("instances never left %v: %+v", fsm.StateInitialize, views)
		}
		time.Sleep(time.Millisecond)
	}
}

// TestWaitSettledActuallySettles proves the settle helper waits for the startup
// transition rather than returning on its first poll.
//
// The engine starts an instance's FSM on the instance's OWN goroutine, so
// `apply` returning says nothing about the state. An owner reaches Master, and
// reading Initialize here means waitSettled did not wait -- which is what a
// guard comparing the view's spelling against fsm.State.String() produced,
// silently, for every caller of this helper.
//
// VALIDATES: waitSettled's guard fires.
// PREVENTS: a settle helper that settles nothing, so every test built on it
// attributes the startup transition to whatever ran between its two samples.
func TestWaitSettledActuallySettles(t *testing.T) {
	eng, _ := newTestEngine(t)
	spec := testSpec()
	spec.IsOwner = true // reaches Master at startup, never stays in Initialize
	eng.apply([]GroupSpec{spec})

	views := waitSettled(t, eng)
	if len(views) != 1 {
		t.Fatalf("views = %d, want 1", len(views))
	}
	if views[0].State != viewState(fsm.StateMaster) {
		t.Fatalf("state after settling = %q, want %q: waitSettled returned before the FSM moved",
			views[0].State, viewState(fsm.StateMaster))
	}
}

// TestCommandDeclsMatchDispatch proves every declared command is answered.
//
// The SDK declaration and the handler switch are two lists of the same strings;
// nothing but a test stops one from growing without the other, and the symptom
// would be a command that exists in the CLI and errors at runtime.
func TestCommandDeclsMatchDispatch(t *testing.T) {
	eng, _ := newTestEngine(t)
	// A virtual router on eth0, so the `| limit name eth0` below names a
	// parent this plugin holds (refuseUnhostedParent refuses one it does not).
	eng.apply([]GroupSpec{testSpec()})
	for _, decl := range commandDecls() {
		var pipe []sdk.PipeOperation
		if decl.Name == cmdShowVRRP {
			pipe = []sdk.PipeOperation{{Name: pipeOpLimit, Args: []string{selectorKeyword, "eth0"}}}
		}
		status, payload, err := handleCommand(eng, decl.Name, pipe)
		if err != nil {
			t.Errorf("declared command %q returned an error: %v", decl.Name, err)
			continue
		}
		if status != rpc.StatusDone {
			t.Errorf("declared command %q returned status %q, want %q", decl.Name, status, rpc.StatusDone)
		}
		if payload == nil {
			t.Errorf("declared command %q returned no payload", decl.Name)
		}
	}
}

// TestHandleUnknownCommand proves an undeclared command is refused, not
// silently answered with an empty result.
func TestHandleUnknownCommand(t *testing.T) {
	eng, _ := newTestEngine(t)
	status, _, err := handleCommand(eng, "show vrrp nonsense", nil)
	if err == nil {
		t.Fatal("unknown command must return an error")
	}
	if status != rpc.StatusError {
		t.Errorf("status = %q, want %q", status, rpc.StatusError)
	}
}

// TestShowInterfaceRequiresSelector proves retired `show vrrp interface` and
// `show vrrp statistics` fail loudly naming the `show vrrp` pipe replacements
// rather than executing silently.
func TestShowInterfaceRequiresSelector(t *testing.T) {
	eng, _ := newTestEngine(t)
	status, _, err := handleCommand(eng, retiredShowVRRPInterface, nil)
	if err == nil {
		t.Fatal("retired show vrrp interface must error")
	}
	if status != rpc.StatusError {
		t.Errorf("status = %q, want %q", status, rpc.StatusError)
	}
	if !strings.Contains(err.Error(), "| limit name <interface>") {
		t.Errorf("error = %q, want | limit name <interface> fix", err.Error())
	}

	status, _, err = handleCommand(eng, retiredShowVRRPStatistics, nil)
	if err == nil {
		t.Fatal("retired show vrrp statistics must error")
	}
	if status != rpc.StatusError {
		t.Errorf("status = %q, want %q", status, rpc.StatusError)
	}
	if !strings.Contains(err.Error(), "| statistics") {
		t.Errorf("error = %q, want | statistics fix", err.Error())
	}
}

// TestSelectorValue pins `parseVRRPShowPipe` for `show vrrp | limit name <name>`,
// `| statistics`, `| status`, and `| summary`.
func TestSelectorValue(t *testing.T) {
	cases := []struct {
		name     string
		pipe     []sdk.PipeOperation
		want     string
		wantView vrrpShowView
		wantErr  bool
	}{
		{"valid limit name", []sdk.PipeOperation{{Name: pipeOpLimit, Args: []string{"name", "eth0"}}}, "eth0", vrrpViewDefault, false},
		{"no pipe", nil, "", vrrpViewDefault, false},
		{"interface literally named name", []sdk.PipeOperation{{Name: pipeOpLimit, Args: []string{"name", "name"}}}, "name", vrrpViewDefault, false},
		{"statistics view", []sdk.PipeOperation{{Name: pipeOpStatistics}}, "", vrrpViewStatistics, false},
		{"limit name with statistics", []sdk.PipeOperation{{Name: pipeOpLimit, Args: []string{"name", "eth0"}}, {Name: pipeOpStatistics}}, "eth0", vrrpViewStatistics, false},
		{"status view", []sdk.PipeOperation{{Name: pipeOpStatus}}, "", vrrpViewStatus, false},
		{"summary view", []sdk.PipeOperation{{Name: pipeOpSummary}}, "", vrrpViewSummary, false},
		{"missing value", []sdk.PipeOperation{{Name: pipeOpLimit, Args: []string{"name"}}}, "", vrrpViewDefault, true},
		{"unknown key", []sdk.PipeOperation{{Name: pipeOpLimit, Args: []string{"bogus", "eth0"}}}, "", vrrpViewDefault, true},
		{"empty value", []sdk.PipeOperation{{Name: pipeOpLimit, Args: []string{"name", ""}}}, "", vrrpViewDefault, true},
		{"conflicting views", []sdk.PipeOperation{{Name: pipeOpStatistics}, {Name: pipeOpSummary}}, "", vrrpViewDefault, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseVRRPShowPipe(tc.pipe)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseVRRPShowPipe(%v) = %+v, nil; want error", tc.pipe, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseVRRPShowPipe(%v) unexpected error: %v", tc.pipe, err)
			}
			if got.ifaceName != tc.want || got.view != tc.wantView {
				t.Fatalf("parseVRRPShowPipe(%v) = %+v, want iface=%q view=%v", tc.pipe, got, tc.want, tc.wantView)
			}
		})
	}
}

// VALIDATES: `show vrrp` declares `| limit name <interface>`, `| statistics`,
// `| status`, and `| summary`, narrows server-side to one parent interface,
// refuses unknown limit keys, and refuses retired positional arguments.
// PREVENTS: Class K display-selector regressions on VRRP inspection.
func TestClassKDisplayCommandsLimitByKey(t *testing.T) {
	registerVRRPPipesForTest(t)

	filters := command.PipeFiltersForCommand(cmdShowVRRP)
	if len(filters) != 4 {
		t.Fatalf("PipeFiltersForCommand(%q) = %+v, want 4 filters", cmdShowVRRP, filters)
	}
	var limitFilter *command.PipeFilter
	for i := range filters {
		if filters[i].Name == pipeOpLimit {
			limitFilter = &filters[i]
			break
		}
	}
	if limitFilter == nil {
		t.Fatalf("PipeFiltersForCommand(%q) missing limit filter: %+v", cmdShowVRRP, filters)
	}
	if limitFilter.Argument != command.ArgText {
		t.Fatalf("filter argument = %v, want ArgText", limitFilter.Argument)
	}
	if !slices.Equal(limitFilter.Keys, []string{selectorKeyword}) {
		t.Fatalf("filter keys = %v, want [%s]", limitFilter.Keys, selectorKeyword)
	}

	line, err := command.ReadDispatchLine("show vrrp | limit name eth1")
	if err != nil {
		t.Fatalf("ReadDispatchLine valid limit: %v", err)
	}
	declared := line.DeclaredOperations()
	if len(declared) != 1 || !slices.Equal(declared[0].Args, []string{selectorKeyword, "eth1"}) {
		t.Fatalf("declared operations = %+v", declared)
	}

	badLine, err := command.ReadDispatchLine("show vrrp | limit bogus eth1")
	if err != nil {
		t.Fatalf("ReadDispatchLine unknown limit key: %v", err)
	}
	if badLine.ResidualRefusal() == nil {
		t.Fatal("ReadDispatchLine accepted unknown limit key")
	}

	eng, _ := newTestEngine(t)
	eth0 := testSpec()
	eth1 := testSpec()
	eth1.Interface = "eth1"
	eng.apply([]GroupSpec{eth0, eth1})

	status, payload, err := handleCommand(eng, cmdShowVRRP, []sdk.PipeOperation{
		{Name: pipeOpLimit, Args: []string{selectorKeyword, "eth1"}},
	})
	if err != nil {
		t.Fatalf("handleCommand narrowed: %v", err)
	}
	if status != rpc.StatusDone {
		t.Fatalf("status = %q, want %q", status, rpc.StatusDone)
	}
	m, ok := payload.(map[string]any)
	if !ok {
		t.Fatalf("payload type = %T, want map[string]any", payload)
	}
	views, ok := m["instances"].([]instanceView)
	if !ok {
		t.Fatalf("instances payload type = %T, want []instanceView", m["instances"])
	}
	if len(views) != 1 || views[0].Interface != "eth1" {
		t.Fatalf("narrowed views = %+v, want only eth1", views)
	}

	// The owner rule of the `name` kind (AC-13): a parent hosting no virtual
	// router is refused, naming the parents that do, never answered with an
	// empty list. The retired positional words are the dispatcher's to refuse
	// (TestVRRPStage4PayloadContractAndPipes).
	for _, pipe := range [][]sdk.PipeOperation{
		{{Name: pipeOpLimit, Args: []string{selectorKeyword, "eth9"}}},
		{{Name: pipeOpLimit, Args: []string{selectorKeyword, "eth9"}}, {Name: pipeOpStatistics}},
	} {
		status, _, err = handleCommand(eng, cmdShowVRRP, pipe)
		if err == nil || status != rpc.StatusError {
			t.Fatalf("unhosted parent %v = (%q, %v), want a refusal", pipe, status, err)
		}
		for _, want := range []string{`"eth9"`, "eth0, eth1", cmdShowVRRP} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("unhosted parent refusal %q does not name %q", err.Error(), want)
			}
		}
	}
}

// VALIDATES: a parent refusal on a system that runs no virtual router says
// so, rather than listing nothing.
// PREVENTS: `show vrrp | limit name eth0` with no group answering an empty
// list that reads as "no virtual router on eth0" when none runs anywhere.
func TestShowVRRPRefusesAParentWhenNoneRuns(t *testing.T) {
	eng, _ := newTestEngine(t)
	status, _, err := handleCommand(eng, cmdShowVRRP, []sdk.PipeOperation{
		{Name: pipeOpLimit, Args: []string{selectorKeyword, "eth0"}},
	})
	if err == nil || status != rpc.StatusError {
		t.Fatalf("no groups = (%q, %v), want a refusal", status, err)
	}
	if !strings.Contains(err.Error(), "runs no virtual router") {
		t.Fatalf("refusal %q does not say no virtual router runs", err.Error())
	}
}

// TestShowInterfaceFiltersToOneParent proves the selector actually filters.
func TestShowInterfaceFiltersToOneParent(t *testing.T) {
	eng, _ := newTestEngine(t)
	eth0 := testSpec()
	eth1 := testSpec()
	eth1.Interface = "eth1"
	eng.apply([]GroupSpec{eth0, eth1})

	views := eng.snapshotsForInterface("eth1")
	if len(views) != 1 || views[0].Interface != "eth1" {
		t.Fatalf("interface selector must return only eth1's instances, got %+v", views)
	}
}

// TestClearStatisticsPreservesState proves `clear vrrp statistics all` zeroes
// counters without perturbing the protocol: an operator clearing counters must
// never trigger a failover.
func TestClearStatisticsPreservesState(t *testing.T) {
	eng, _ := newTestEngine(t)
	spec := testSpec()
	spec.IsOwner = true // becomes Master at startup
	eng.apply([]GroupSpec{spec})

	// Settle the startup transition BEFORE sampling, or this test accuses
	// clearStatistics of a state change it did not cause. An owner reaches
	// Master through the instance goroutine, so `before` could still read
	// "initialize" while `after` reads "master" -- the assertion below then
	// fires on scheduling rather than on behavior, which is what made this fail
	// only inside a loaded full run (ai/rules/completion.md: wait for the
	// condition, never for a duration).
	before := waitSettled(t, eng)
	if len(before) != 1 {
		t.Fatalf("instances = %d, want 1", len(before))
	}

	if cleared := eng.clearStatistics(); cleared != 1 {
		t.Errorf("cleared = %d, want 1", cleared)
	}

	after := eng.snapshots()
	if len(after) != 1 || after[0].State != before[0].State {
		t.Fatalf("clear changed state %q -> %q; counters only", before[0].State, after[0].State)
	}
	stats := eng.statistics()
	if len(stats) != 1 {
		t.Fatalf("statistics = %d, want 1", len(stats))
	}
	if stats[0].PriorityZeroSent != 0 || stats[0].PriorityZeroReceived != 0 {
		t.Errorf("priority-zero counters not cleared: %+v", stats[0])
	}
}
