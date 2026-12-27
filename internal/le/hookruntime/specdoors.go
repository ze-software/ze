// Design: docs/architecture/core-design.md -- native edit hook policy
// Related: writeedit.go -- writeDesignDoorsRead, the code-edit side of the door gate, and unreadDoors
// Related: sectionread.go -- specDesignPages, the one derivation of the pages and doors a spec owes
// Related: readgate.go -- the read records; the door headers are internal/le/doc/doorindex
package hookruntime

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/le/doc/doorindex"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// specDoorReason is why a spec edit waits for the doors its derivation lists.
const specDoorReason = "a spec's design is written against\n" +
	"  ai/doors/system.md and any design door `./le spec design documents` derives for the spec as this edit\n" +
	"  leaves it, from each directory under its Subsystems changed (an older spec's Files to Modify and Files\n" +
	"  to Create files). A path the spec only cites owes no door. A design written before them drops the contracts\n" +
	"  they hold.\n"

// ze point: architecture/directives/read-the-design-doors-before-writing-a-spec
// ze point: architecture/directives/read-the-design-decisions-a-files-design-page-records-before-editing-it
// writeSpecDoorsRead refuses a Write, Edit or MultiEdit of a spec under plan/
// (specpath.IsSpec) from a context with no record of reading ai/doors/system.md
// and every door `./le spec design documents` derives for the spec, each in
// full, or with no current record of the `## Design decisions` section of each
// page that derivation lists, and of no other page (specDesignPages), in the
// copies of the checkout the spec lies in (gatedCheckout), so a spec in a
// worktree owes the worktree's doors. The derivation runs once, over the spec
// as the edit leaves it (ai/META-DECISIONS.md, "How agents work": "The pages
// and doors the spec owes are the ones the tooling derives from those
// directories, and no others"): a path the spec names in Current Behavior or
// in prose owes no door, and a subsystem the edit removes owes nothing. An
// edit whose old_string the file lacks lands nothing, so the spec it leaves is
// the one on disk. A brand-new spec that declares nothing owes system.md
// alone. The doors are the derived pages the checkout's door index holds
// (doorindex.Index.Holds), so no list of subsystems exists here. A spec
// written through a Bash heredoc never reaches this check; bashGovernedWrite
// refuses that. A write that only re-files specs or adds the Subsystem row
// (ctx.relocated) owes no read: the doors bind a design being written, and
// such a write writes none. Nor does the main session's move to ready of a
// design Thomas approved (ctx.approvedReady), which changes its Status row
// alone, nor an edit that keeps the approved design and declares no new path
// (ctx.designKept).
func writeSpecDoorsRead(ctx context) *verdict {
	if !oneOf(ctx.tool, toolWrite, "Edit", "MultiEdit") {
		return nil
	}
	checkout, file, inside := gatedCheckout(ctx, absolutePath(ctx))
	if !inside {
		return nil
	}
	if !specpath.IsSpec(file) {
		return nil
	}
	if _, only := ctx.relocated(); only {
		return nil
	}
	if ctx.approvedReady() {
		return nil
	}
	if ctx.designKept() {
		return nil
	}
	current, err := os.ReadFile(absolutePath(ctx))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return &verdict{2, "❌ BLOCKED: " + checkout.name(file) + " cannot be read: " + err.Error() +
			"\n  Why: the design-door gate derives the doors of the subsystems the spec changes from its text, and is fail-closed.\n  Fix: make the file readable, then retry.\n  ai/rules/architecture.md"}
	}
	proposed, applied := proposedSpec(ctx, string(current))
	if !applied {
		proposed = string(current)
	}
	pages, refusal := specDesignPages(checkout, file, proposed)
	if refusal != nil {
		return refusal
	}
	owed, refusal := unreadDoors(ctx, checkout, func(doors doorindex.Index) []string { return derivedDoors(doors, pages) }, pages)
	if refusal != nil {
		return refusal
	}
	if owed.empty() {
		return nil
	}
	return &verdict{2, doorRefusal(checkout, file, owed, specDoorReason)}
}

// derivedDoors answers the pages among derived that doors holds, in the
// derivation's order: the doors a spec owes whole. A derived page under
// ai/doors that is no door (the README index, a door the spec creates) owes
// no whole read; its Design decisions, if any, stay owed through
// unreadSections.
func derivedDoors(doors doorindex.Index, derived []designPage) []string {
	var owed []string
	for _, page := range derived {
		if doors.Holds(page.page) {
			owed = append(owed, page.page)
		}
	}
	return owed
}

// specRepoPaths answers every checkout-relative path the text names: each run
// of path characters that holds a slash, with a leading `./` or the checkout
// root dropped and trailing sentence punctuation trimmed. A run that only looks
// like a path (`and/or`) is answered too, and each caller (designevidence.go,
// specproof.go) keeps the paths that name what it judges; a
// bare word such as `test` is never a path, because it holds no slash.
func specRepoPaths(root, text string) []string {
	rootPrefix := filepath.ToSlash(root) + "/"
	var paths []string
	for token := range strings.FieldsFuncSeq(text, notPathRune) {
		token = strings.TrimPrefix(token, rootPrefix)
		token = strings.TrimPrefix(token, "./")
		token = strings.TrimRight(token, ".")
		token = strings.TrimSuffix(token, "/")
		if !strings.Contains(token, "/") {
			continue
		}
		if strings.HasPrefix(token, "/") {
			continue
		}
		if slices.Contains(paths, token) {
			continue
		}
		paths = append(paths, token)
	}
	return paths
}

// notPathRune reports whether r ends a run of repository path characters.
func notPathRune(r rune) bool {
	if r >= 'a' && r <= 'z' {
		return false
	}
	if r >= 'A' && r <= 'Z' {
		return false
	}
	if r >= '0' && r <= '9' {
		return false
	}
	return !strings.ContainsRune("_./-", r)
}
