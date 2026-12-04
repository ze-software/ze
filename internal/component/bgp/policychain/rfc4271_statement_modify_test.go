// Design: docs/architecture/core-design.md -- in-process BGP policy statement MED removal
// Related: statement_ops.go -- del { med; } parsing and export-direction refusal
// RFC: standards/rfc/short/rfc4271.md -- Section 5.1.4 and Section 9.1.2.2 MED deletion before selection

package policychain

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
)

// VALIDATES: RFC 4271 Section 5.1.4 configured MED removal via `del { med; }`
// inside a policy statement rule, and refusal of conflicting or unknown keys.
// PREVENTS: Regression of RFC 4271 Section 5.1.4 MED removal configuration or
// silent removal when `del { med; }` is omitted.
//
// RFC requirement: RFC4271-5.1.4-4 positive -- "A BGP speaker MUST implement a
// mechanism (based on local configuration) that allows the MULTI_EXIT_DISC
// attribute to be removed from a route" (Section 5.1.4). The configuration is
// policy { statement NAME { rule R { del { med; } action continue; } } },
// which compiles and suppresses MULTI_EXIT_DISC on matching import routes.
// RFC requirement: RFC4271-5.1.4-4 negative -- the mechanism is opt-in. A
// statement rule without del { med; } leaves MULTI_EXIT_DISC untouched, and
// conflicting or unknown del/set keys are refused at compile time.
func TestStatementMEDRemoveConfigAndExecution(t *testing.T) {
	family.RegisterTestFamilies()

	dropMED := policy.Instance{
		Name: "DROP-MED",
		Type: policy.StatementFilterType,
		Config: makeStatementConfig("", stmtRuleSpec{
			name: "strip",
			cfg: map[string]any{
				"del":    map[string]any{"med": true},
				"action": "continue",
			},
		}),
	}
	lpOnly := policy.Instance{
		Name: "LP-ONLY",
		Type: policy.StatementFilterType,
		Config: makeStatementConfig("", stmtRuleSpec{
			name: "set-lp",
			cfg: map[string]any{
				"set":    map[string]any{"local-preference": "200"},
				"action": "continue",
			},
		}),
	}

	wire := buildTestUpdateWithPrefixes(t, [][]byte{uint32Attr(0x80, attribute.AttrMED, 50)},
		netip.MustParsePrefix("203.0.113.0/24"))

	// Positive: del { med; } removes MULTI_EXIT_DISC.
	dropChain := compileStatementChain(t, stmtTestImportAttach, policy.FinalAccept, Bases{},
		[]policy.Instance{dropMED}, Member{Name: "DROP-MED"})
	var view policyview.View
	var sets RunSets
	var acc filterapi.ModAccumulator
	view.Reset(wire, policyview.Session{})
	if outcome := dropChain.Run(&view, &sets); outcome.Action != OutcomeAccept {
		t.Fatalf("DROP-MED outcome = %+v, want accept", outcome)
	}
	if err := dropChain.Apply(&view, &sets, &acc); err != nil {
		t.Fatalf("DROP-MED Apply: %v", err)
	}
	view.Clear()
	if !hasAttrOp(acc.Ops(), uint8(attribute.AttrMED), filterapi.AttrModSuppress) {
		t.Fatalf("DROP-MED ops = %+v, want AttrMED AttrModSuppress", acc.Ops())
	}

	// Negative: a statement without del { med; } does not remove MULTI_EXIT_DISC.
	lpChain := compileStatementChain(t, stmtTestImportAttach, policy.FinalAccept, Bases{},
		[]policy.Instance{lpOnly}, Member{Name: "LP-ONLY"})
	view.Reset(wire, policyview.Session{})
	if outcome := lpChain.Run(&view, &sets); outcome.Action != OutcomeAccept {
		t.Fatalf("LP-ONLY outcome = %+v, want accept", outcome)
	}
	acc.Reset()
	if err := lpChain.Apply(&view, &sets, &acc); err != nil {
		t.Fatalf("LP-ONLY Apply: %v", err)
	}
	view.Clear()
	if hasAttrOp(acc.Ops(), uint8(attribute.AttrMED), filterapi.AttrModSuppress) {
		t.Fatalf("LP-ONLY unexpectedly suppressed AttrMED: %+v", acc.Ops())
	}
	if !hasAttrOp(acc.Ops(), uint8(attribute.AttrLocalPref), filterapi.AttrModSet) {
		t.Fatalf("LP-ONLY ops = %+v, want AttrLocalPref AttrModSet", acc.Ops())
	}

	// Unknown set/del keys are refused.
	for _, invalid := range []struct {
		name string
		key  string
		cfg  map[string]any
	}{
		{"legacy_set_key", "med-remove", map[string]any{"set": map[string]any{"med-remove": true}, "action": "continue"}},
		{"unknown_del_key", "origin", map[string]any{"del": map[string]any{"origin": true}, "action": "continue"}},
	} {
		t.Run(invalid.name, func(t *testing.T) {
			inst := policy.Instance{
				Name:   "BAD",
				Type:   policy.StatementFilterType,
				Config: makeStatementConfig("", stmtRuleSpec{name: "r1", cfg: invalid.cfg}),
			}
			reg, err := policy.NewRegistry(inst)
			if err != nil {
				t.Fatalf("NewRegistry: %v", err)
			}
			_, err = Compile(stmtTestImportAttach, reg, []Member{{Name: "BAD"}}, policy.FinalAccept, Bases{})
			if err == nil {
				t.Fatalf("expected %s to be refused", invalid.name)
			}
			if !strings.Contains(err.Error(), invalid.key) {
				t.Errorf("error %q does not identify key %q", err.Error(), invalid.key)
			}
		})
	}

	// Combining del { med; } with set/increment/decrement med in the same rule is refused.
	for _, conflict := range []struct {
		name string
		cfg  map[string]any
	}{
		{"del_and_set", map[string]any{"del": map[string]any{"med": true}, "set": map[string]any{"med": "50"}, "action": "continue"}},
		{"del_and_increment", map[string]any{"del": map[string]any{"med": true}, "increment": map[string]any{"med": "10"}, "action": "continue"}},
		{"del_and_decrement", map[string]any{"del": map[string]any{"med": true}, "decrement": map[string]any{"med": "10"}, "action": "continue"}},
	} {
		t.Run(conflict.name, func(t *testing.T) {
			inst := policy.Instance{
				Name:   "CONFLICT",
				Type:   policy.StatementFilterType,
				Config: makeStatementConfig("", stmtRuleSpec{name: "r1", cfg: conflict.cfg}),
			}
			reg, err := policy.NewRegistry(inst)
			if err != nil {
				t.Fatalf("NewRegistry: %v", err)
			}
			_, err = Compile(stmtTestImportAttach, reg, []Member{{Name: "CONFLICT"}}, policy.FinalAccept, Bases{})
			if err == nil {
				t.Fatalf("expected conflict error for %s", conflict.name)
			}
			if !strings.Contains(err.Error(), "mutually exclusive") && !strings.Contains(err.Error(), "conflicts") {
				t.Errorf("error %q does not report mutual exclusion", err.Error())
			}
		})
	}
}

// VALIDATES: RFC 4271 Section 5.1.4 and Section 9.1.2.2 -- configured MED
// removal executes on BGP import chains (prior to Decision Process phases 1
// and 2) and is refused on BGP export chains.
// PREVENTS: Removing MULTI_EXIT_DISC after route selection on export, which
// RFC 4271 Section 9.1.2.2 warns can cause routing loops.
//
// RFC requirement: RFC4271-5.1.4-2 positive -- "If a BGP speaker is configured
// to remove the MULTI_EXIT_DISC attribute from a route, then this removal MUST
// be done prior to determining the degree of preference of the route and prior
// to performing route selection (Decision Process phases 1 and 2)" (Section
// 5.1.4). The import chain runs before those phases, so del { med; } compiles
// and removes MULTI_EXIT_DISC on import (alone or paired with local-preference).
// RFC requirement: RFC4271-5.1.4-2 negative -- attaching del { med; } to an
// export chain runs after Decision Process phases 1 and 2, so the export chain
// compiler refuses it to uphold RFC 4271 Section 5.1.4 and Section 9.1.2.2.
func TestStatementMEDRemoveIsImportOnly(t *testing.T) {
	family.RegisterTestFamilies()

	dropMED := policy.Instance{
		Name: "DROP-MED",
		Type: policy.StatementFilterType,
		Config: makeStatementConfig("", stmtRuleSpec{
			name: "strip",
			cfg: map[string]any{
				"del":    map[string]any{"med": true},
				"action": "continue",
			},
		}),
	}
	dropAndLP := policy.Instance{
		Name: "DROP-AND-LP",
		Type: policy.StatementFilterType,
		Config: makeStatementConfig("", stmtRuleSpec{
			name: "strip-and-lp",
			cfg: map[string]any{
				"del":    map[string]any{"med": true},
				"set":    map[string]any{"local-preference": "200"},
				"action": "continue",
			},
		}),
	}

	wire := buildTestUpdateWithPrefixes(t, [][]byte{uint32Attr(0x80, attribute.AttrMED, 75)},
		netip.MustParsePrefix("203.0.113.0/24"))

	// Positive: import chains compile and remove MED before route selection.
	for _, tc := range []struct {
		name      string
		inst      policy.Instance
		wantLPSet bool
	}{
		{"import_alone", dropMED, false},
		{"import_with_a_set", dropAndLP, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalAccept, Bases{},
				[]policy.Instance{tc.inst}, Member{Name: tc.inst.Name})
			var view policyview.View
			var sets RunSets
			var acc filterapi.ModAccumulator
			view.Reset(wire, policyview.Session{})
			if outcome := chain.Run(&view, &sets); outcome.Action != OutcomeAccept {
				t.Fatalf("outcome = %+v, want accept", outcome)
			}
			if err := chain.Apply(&view, &sets, &acc); err != nil {
				t.Fatalf("Apply: %v", err)
			}
			view.Clear()
			if !hasAttrOp(acc.Ops(), uint8(attribute.AttrMED), filterapi.AttrModSuppress) {
				t.Fatalf("ops = %+v, want AttrMED AttrModSuppress", acc.Ops())
			}
			if gotLP := hasAttrOp(acc.Ops(), uint8(attribute.AttrLocalPref), filterapi.AttrModSet); gotLP != tc.wantLPSet {
				t.Fatalf("AttrLocalPref set = %v, want %v (ops: %+v)", gotLP, tc.wantLPSet, acc.Ops())
			}
		})
	}

	// Negative: export chains refuse del { med; } at compile time.
	for _, inst := range []policy.Instance{dropMED, dropAndLP} {
		t.Run("export_refused_"+inst.Name, func(t *testing.T) {
			reg, err := policy.NewRegistry(inst)
			if err != nil {
				t.Fatalf("NewRegistry: %v", err)
			}
			_, err = Compile(stmtTestExportAttach, reg, []Member{{Name: inst.Name}}, policy.FinalAccept, Bases{})
			if err == nil {
				t.Fatalf("export chain accepted %s with del { med; }", inst.Name)
			}
			if !strings.Contains(err.Error(), "RFC 4271 Section 5.1.4") {
				t.Errorf("export refusal %q does not cite RFC 4271 Section 5.1.4", err.Error())
			}
		})
	}
}

func hasAttrOp(ops []filterapi.AttrOp, code, action uint8) bool {
	for _, op := range ops {
		if op.Code == code && op.Action == action {
			return true
		}
	}
	return false
}
