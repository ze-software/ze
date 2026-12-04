// Design: docs/architecture/api/commands.md — per-command failure declarations in generated docs
//go:build ze_bgp

package clicatalog

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

// TestRenderIncludesRFC2545CommandFailureDeclarations proves AC-12 generated
// catalog rendering in the live compiled tree: clear bgp rib out-excluding-owner
// appears in visible Collect() with its **Failures:** table, and the three
// hidden RFC 2545 commands appear in CollectHiddenFailures() and under
// "## Hidden commands" in Render without entering Collect() or inflating the
// operator command total.
//
// VALIDATES: AC-12 (spec-rfc2545-readvertise-on-condition-flip) — live catalog
// collection and Markdown rendering of visible and hidden command failures.
// PREVENTS: missing **Failures:** tables on out-excluding-owner, hidden
// commands leaking into Collect() or operator totals, or hidden failure
// declarations missing from "## Hidden commands".
func TestRenderIncludesRFC2545CommandFailureDeclarations(t *testing.T) {
	const (
		visiblePath  = "clear bgp rib out-excluding-owner"
		refreshPath  = "request bgp rib refresh-selected"
		refeedPath   = "request bgp rib refeed-local"
		replayPath   = "request bgp adj-rib-in replay-routes"
		ownerBGPRIB  = "bgp-rib"
		ownerAdjRIBI = "bgp-adj-rib-in"
	)

	entries := collectForTest(t)
	hidden, err := CollectHiddenFailures()
	if err != nil {
		t.Fatalf("CollectHiddenFailures: %v", err)
	}

	visibleByPath := make(map[string]Entry, len(entries))
	for _, entry := range entries {
		visibleByPath[entry.Path] = entry
	}
	hiddenByPath := make(map[string]HiddenFailureEntry, len(hidden))
	for _, entry := range hidden {
		hiddenByPath[entry.Path] = entry
	}

	// 1. Visible command clear bgp rib out-excluding-owner is in Collect() with
	// its declared failures and absent from CollectHiddenFailures().
	visibleEntry, found := visibleByPath[visiblePath]
	if !found {
		t.Fatalf("visible command %q missing from Collect()", visiblePath)
	}
	wantVisibleFailures := command.DeclaredForCommand(visiblePath).Failures
	if len(wantVisibleFailures) == 0 {
		t.Fatalf("command.DeclaredForCommand(%q).Failures is empty", visiblePath)
	}
	if !slices.Equal(visibleEntry.Failures, wantVisibleFailures) {
		t.Errorf("visible %q failures mismatch:\ngot:  %+v\nwant: %+v", visiblePath, visibleEntry.Failures, wantVisibleFailures)
	}
	if _, leaked := hiddenByPath[visiblePath]; leaked {
		t.Errorf("visible command %q must not appear in CollectHiddenFailures()", visiblePath)
	}

	// 2. The three hidden commands are absent from Collect() and present in
	// CollectHiddenFailures() with their owners and declared failures.
	hiddenChecks := []struct {
		path  string
		owner string
	}{
		{path: refreshPath, owner: ownerBGPRIB},
		{path: refeedPath, owner: ownerBGPRIB},
		{path: replayPath, owner: ownerAdjRIBI},
	}
	for _, check := range hiddenChecks {
		if _, leaked := visibleByPath[check.path]; leaked {
			t.Errorf("hidden command %q leaked into visible Collect()", check.path)
		}
		got, ok := hiddenByPath[check.path]
		if !ok {
			t.Fatalf("hidden command %q missing from CollectHiddenFailures()", check.path)
		}
		if got.Owner != check.owner {
			t.Errorf("hidden command %q owner = %q, want %q", check.path, got.Owner, check.owner)
		}
		want := command.DeclaredForCommand(check.path).Failures
		if len(want) == 0 {
			t.Fatalf("command.DeclaredForCommand(%q).Failures is empty", check.path)
		}
		if !slices.Equal(got.Failures, want) {
			t.Errorf("hidden command %q failures mismatch:\ngot:  %+v\nwant: %+v", check.path, got.Failures, want)
		}
	}

	// 3. Rendered Markdown puts clear bgp rib out-excluding-owner's **Failures:**
	// table in the operator section and the three hidden commands under
	// "## Hidden commands" without changing the operator command total.
	renderedBytes, err := Render(entries, hidden...)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	rendered := string(renderedBytes)
	operatorPart, hiddenPart, hasHidden := strings.Cut(rendered, "\n## Hidden commands\n")
	if !hasHidden {
		t.Fatalf("Render omitted ## Hidden commands section")
	}
	wantTotal := fmt.Sprintf("*%d commands total.*", len(entries))
	if !strings.Contains(operatorPart, wantTotal) {
		t.Errorf("operator total %q missing from rendered operator section", wantTotal)
	}

	_, afterVisibleHeading, hasVisibleDetail := strings.Cut(operatorPart, "### `"+visiblePath+"`")
	if !hasVisibleDetail {
		t.Fatalf("rendered operator section missing detail heading for %q", visiblePath)
	}
	visibleBlock, _, _ := strings.Cut(afterVisibleHeading, "\n### `")
	if !strings.Contains(visibleBlock, "**Failures:**\n\n| Error | Why | Fix |\n|-------|-----|-----|") {
		t.Errorf("visible %q detail block missing **Failures:** table:\n%s", visiblePath, visibleBlock)
	}
	for _, failure := range wantVisibleFailures {
		wantMsg := markdownLiteralProse(tableProse(normalizeLineBreaks(failure.Message)))
		wantFix := "`" + tableCodeValue(tableProse(normalizeLineBreaks(failure.Fix))) + "`"
		if !strings.Contains(visibleBlock, wantMsg) {
			t.Errorf("visible %q detail block missing failure message %q", visiblePath, failure.Message)
		}
		if !strings.Contains(visibleBlock, wantFix) {
			t.Errorf("visible %q detail block missing failure fix %q", visiblePath, failure.Fix)
		}
	}

	for _, check := range hiddenChecks {
		if strings.Contains(operatorPart, check.path) {
			t.Errorf("hidden command %q leaked into operator section", check.path)
		}
		_, afterHiddenHeading, foundHidden := strings.Cut(hiddenPart, "### `"+check.path+"`")
		if !foundHidden {
			t.Fatalf("Hidden commands section missing heading for %q", check.path)
		}
		hiddenBlock, _, _ := strings.Cut(afterHiddenHeading, "\n### `")
		wantOwnerLine := "Owner: `" + check.owner + "`"
		if !strings.Contains(hiddenBlock, wantOwnerLine) {
			t.Errorf("hidden %q block missing %q", check.path, wantOwnerLine)
		}
		if !strings.Contains(hiddenBlock, "**Failures:**\n\n| Error | Why | Fix |\n|-------|-----|-----|") {
			t.Errorf("hidden %q block missing **Failures:** table", check.path)
		}
		for _, failure := range hiddenByPath[check.path].Failures {
			wantMsg := markdownLiteralProse(tableProse(normalizeLineBreaks(failure.Message)))
			wantFix := "`" + tableCodeValue(tableProse(normalizeLineBreaks(failure.Fix))) + "`"
			if !strings.Contains(hiddenBlock, wantMsg) {
				t.Errorf("hidden %q block missing failure message %q", check.path, failure.Message)
			}
			if !strings.Contains(hiddenBlock, wantFix) {
				t.Errorf("hidden %q block missing failure fix %q", check.path, failure.Fix)
			}
		}
	}
}
