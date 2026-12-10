// Design: docs/architecture/cli/root-namespace-grammar.md -- Gates 1-3 wiring tests
// Related: cligrammar.go -- grammar gate entry point under test

package cligrammar

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/grammar"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// VALIDATES: spec-cli-catalog-and-pipe-gates AC-5, AC-6, AC-7 -- cligrammar.Check
// runs Gates 1-3 (M1/M2 display metadata, P1/P2 display path purity, N1/N2 pipe
// naming and alias parity) over non-zero populations on the real checkout with
// zero open findings and empty debt ledgers (spec-cli-command-rationalization-families
// AC-6), and each pure gate function and
// debt partition catches unlisted violations while reporting fixed entries as
// `FIXED, delete this entry` without failing.
// PREVENTS: Gates 1-3 staying unwired, silently passing over zero-count
// populations, forgiving unlisted violations on debt-listed commands, or
// reddening concurrent sessions when tracked debt is resolved.
func TestTheRealCheckoutPassesGatesOneThroughThreeAndWasRead(t *testing.T) {
	tree, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}

	result, err := Check(tree, DefaultFloor, leProbeRoots())
	if err != nil {
		t.Fatalf("Check() failed to read checkout: %v", err)
	}
	if result.DisplayMetadataChecked == 0 {
		t.Errorf("Gate 1 DisplayMetadataChecked = 0, want > 0")
	}
	if result.DisplayPathPurityChecked == 0 {
		t.Errorf("Gate 2 DisplayPathPurityChecked = 0, want > 0")
	}
	if result.PipeDeclarationsChecked == 0 {
		t.Errorf("Gate 3 PipeDeclarationsChecked = 0, want > 0")
	}
	if len(result.DisplayFindings) > 0 {
		t.Errorf("real checkout has %d open Gate 1-3 finding(s):\n%s", len(result.DisplayFindings), result.Text())
	}

	page := result.Text()
	for _, want := range []string{
		"Display metadata checked (M1/M2):",
		"Display path purity checked (P1/P2):",
		"Pipe declarations checked (N1/N2):",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("report missing population line %q:\n%s", want, page)
		}
	}
	for _, ledger := range []struct {
		name    string
		entries []DisplayDebt
	}{
		{"displayMetadataDebt", result.DisplayMetadataDebt},
		{"displayPathDebt", result.DisplayPathDebt},
		{"pipeNamingDebt", result.PipeNamingDebt},
	} {
		// spec-cli-command-rationalization-families AC-6 burned every
		// ledger to zero: an entry here is debt someone listed instead of
		// fixing, or a resolved entry nobody deleted.
		for _, entry := range ledger.entries {
			t.Errorf("%s still tracks %q (present %d); fix the command's registration and delete the entry",
				ledger.name, entry.Entry, entry.Present)
		}
	}

	metaFindings := grammar.CheckDisplayMetadata([]grammar.DisplayMetadataEntry{{
		Command:          "show wiring-missing-shape",
		PipeLayerReached: true,
		ShapeDeclared:    false,
	}})
	if len(metaFindings) == 0 {
		t.Errorf("CheckDisplayMetadata returned 0 findings for missing answer-shape, want M1")
	}

	pathFindings := grammar.CheckDisplayPathPurity([]grammar.DisplayPathEntry{{
		Command: "show wiring-subject detail",
	}})
	if len(pathFindings) == 0 {
		t.Errorf("CheckDisplayPathPurity returned 0 findings for path-baked detail word, want P1")
	}

	pipeFindings := grammar.CheckPipeNaming([]grammar.PipeNamingEntry{{
		Command: "show wiring-pipes",
		Operations: []command.PipeFilter{{
			Name:     "peer",
			Argument: command.ArgText,
		}},
	}})
	if len(pipeFindings) == 0 {
		t.Errorf("CheckPipeNaming returned 0 findings for ad-hoc single-key ArgText pipe, want N1")
	}

	aliasFindings := grammar.CheckPipeAliasFields([]grammar.PipeAliasEntry{{
		Command: "show wiring-alias",
		Aliases: []command.Alias{{
			Name:      "compact",
			Expansion: "select missing_camel",
		}},
		ColumnOrders: []command.ColumnOrder{{"name", "state"}},
	}})
	if len(aliasFindings) == 0 {
		t.Errorf("CheckPipeAliasFields returned 0 findings for invalid alias field, want N2")
	}

	// Verify exact-item debt partitioning: an unlisted item on a debt-listed
	// command still fails, and a resolved debt entry prints `FIXED, delete this
	// entry` without failing the gate.
	syntheticLedger := map[displayDebtKey]string{
		{grammar.RulePipeAdHocName, "show wiring-pipes", "peer"}: "tracked peer debt",
		{grammar.RulePipeAdHocName, "show resolved-cmd", "old"}:  "resolved in concurrent session",
	}
	open, debt := partitionDisplayDebt([]grammar.DisplayGateFinding{
		{Command: "show wiring-pipes", Rule: grammar.RulePipeAdHocName, Item: "peer", Message: "tracked"},
		{Command: "show wiring-pipes", Rule: grammar.RulePipeAdHocName, Item: "new-key", Message: "unlisted new item on debt-listed command"},
	}, syntheticLedger)
	if len(open) != 1 || open[0].Item != "new-key" {
		t.Fatalf("partitionDisplayDebt open = %+v, want only unlisted item new-key", open)
	}
	if len(debt) != 2 {
		t.Fatalf("partitionDisplayDebt debt len = %d, want 2: %+v", len(debt), debt)
	}

	resolvedReport := (&Result{
		PipeDeclarationsChecked: 1,
		PipeNamingDebt:          debt,
		Valid:                   true,
	}).Text()
	if !strings.Contains(resolvedReport, "FIXED, delete this entry") {
		t.Errorf("resolved debt report missing `FIXED, delete this entry`:\n%s", resolvedReport)
	}
	// Every tracked entry is printed under a pointer to its ledger. The reason
	// is printed beside an entry that needs action (the resolved one here);
	// renderDisplayDebt leaves it off a still-present entry on purpose, so a
	// long ledger does not bury the rows a reader has to act on.
	for _, entry := range debt {
		if strings.TrimSpace(entry.Reason) == "" {
			t.Errorf("synthetic entry %q states no reason", entry.Entry)
		}
		if !strings.Contains(resolvedReport, entry.Entry) {
			t.Errorf("synthetic entry %q is tracked but never printed:\n%s", entry.Entry, resolvedReport)
		}
	}
	if !strings.Contains(resolvedReport, "The reason each entry is still here is in pipeNamingDebt") {
		t.Errorf("tracked debt section does not point at its ledger:\n%s", resolvedReport)
	}
	if !strings.Contains(resolvedReport, "resolved in concurrent session") {
		t.Errorf("resolved debt entry's reason is not printed beside it:\n%s", resolvedReport)
	}
	if !strings.Contains(resolvedReport, "cli-grammar: OK") {
		t.Errorf("resolved debt report should remain OK without open findings:\n%s", resolvedReport)
	}
}
