// Design: docs/contributing/spec-workflow.md -- an edit that keeps an approved design owes the producers it names
// Related: ../spec/design/approval.go -- DesignDigest, what an approval covers, and ApprovedOrJudged, its lookup
// Related: specapprovedready.go -- approvedReady, the sibling judgment of the move to ready
// Related: designevidence.go -- designEvidenceProblem, a read gate that asks for changedSubjects
// Related: specdoors.go -- writeSpecDoorsRead, a read gate that asks
// Related: docsread.go -- checkPlanDocsRead, a read gate that asks
package hookruntime

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	specdesign "github.com/ze-software/ze/internal/le/spec/design"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
	specstatus "github.com/ze-software/ze/internal/le/spec/status"
)

// statusInProgressWord is the Status of a spec whose work has started.
const statusInProgressWord = "in-progress"

// designKept answers whether the write of this call edits a spec around its
// approved design and leaves that design as it was (writeDesignKept). Such a
// write owes what it says and no more: the design it keeps was judged against
// its pages when it was approved, so the page and door gates stand aside.
// writeDesignEvidence asks only for the producers its changed blocks name
// (changedSubjects): Current Behavior lies outside the approval, so a claim
// about the code still owes its source.
// The first gate that asks makes the judgment and later gates of the same
// call read it. A context built without newContext holds no call state, so
// the judgment is made for each asker.
func (ctx context) designKept() bool {
	if ctx.call == nil {
		return writeDesignKept(ctx)
	}
	if ctx.call.designKept == nil {
		kept := writeDesignKept(ctx)
		ctx.call.designKept = &kept
	}
	return *ctx.call.designKept
}

// writeDesignKept judges a Write, Edit or MultiEdit of a spec on disk before
// it lands. It answers true only when all of these hold: the design digest is
// the same before and after; the write moves the metadata Status to neither
// ready nor in-progress, the two moves that open work on the design; the write
// declares no path the spec did not declare, since a new one owes pages nobody
// read for it; and the text on disk is an approved or judged design, an
// admission recorded while Thomas was away excluded. Every other write, one it
// cannot read or look up included, answers false, and each gate then judges it
// as it judges any other. A subagent's write is judged like the main
// session's: it approves nothing.
func writeDesignKept(ctx context) bool {
	if !oneOf(ctx.tool, toolWrite, toolEdit, toolMultiEdit) {
		return false
	}
	checkout, file, inside := gatedCheckout(ctx, absolutePath(ctx))
	if !inside {
		return false
	}
	if !specpath.IsSpec(file) {
		return false
	}
	body, err := os.ReadFile(absolutePath(ctx))
	// refuse-by-default: guards designKept -- a spec that cannot be read, or a new one, keeps no approved design
	if err != nil {
		return false
	}
	current := string(body)
	proposed, applied := proposedSpec(ctx, current)
	if !applied {
		return false
	}
	was, err := specstatus.MetadataStatus(current)
	// refuse-by-default: guards designKept -- a Status that cannot be read may be moving to ready
	if err != nil {
		return false
	}
	now, err := specstatus.MetadataStatus(proposed)
	// refuse-by-default: guards designKept -- a Status that cannot be read may be moving to ready
	if err != nil {
		return false
	}
	if was != now && oneOf(now, statusReadyWord, statusInProgressWord) {
		return false
	}
	if specdesign.DesignDigest(current) != specdesign.DesignDigest(proposed) {
		return false
	}
	declared := extractSpecDeclaredRepoPaths(checkout.root, current)
	for _, declares := range extractSpecDeclaredRepoPaths(checkout.root, proposed) {
		if !slices.Contains(declared, declares) {
			return false
		}
	}
	stem := strings.TrimSuffix(path.Base(file), ".md")
	approval, found, err := specdesign.ApprovedOrJudged(checkout.root, stem, current)
	// refuse-by-default: guards designKept -- an approval that cannot be read is never read as one given
	if err != nil {
		return false
	}
	if !found {
		return false
	}
	return !approval.Away
}

// changedSubjects answers the producers an edit that keeps an approved design
// owes a read of: each source file on disk that a block the edit writes or
// takes away names, in any section, because a claim dropped or reversed is
// judged against the code as a new one is. A name that is no such file owes
// nothing: a directory, a page, a test, a path outside the checkout, a file
// not written yet, and shorthand that several tracked files match, which
// designSubjects refuses where the spec states its producers.
func changedSubjects(ctx context, repository *os.Root, current, proposed string) ([]string, error) {
	changed := changedBlocks(current, proposed) + "\n" + changedBlocks(proposed, current)
	var subjects []string
	for _, named := range specRepoPaths(ctx.root, changed) {
		subject := ctx
		subject.path = named
		producer, err := checkoutRelativeBelowFile(subject)
		if err != nil {
			continue // Outside the checkout, or a directory.
		}
		if !sourceKind(producer) {
			continue
		}
		if strings.HasSuffix(producer, "_test.go") {
			continue
		}
		anchored, err := rootAnchored(repository, producer)
		if err != nil {
			return nil, fmt.Errorf("%s: inspect producer: %w", named, err)
		}
		if !anchored {
			matches, err := trackedSuffixMatches(ctx.root, producer)
			if err != nil {
				return nil, fmt.Errorf("%s: resolve package-relative producer: %w", named, err)
			}
			if len(matches) != 1 {
				continue
			}
			producer = matches[0]
		}
		info, err := repository.Stat(filepath.FromSlash(producer))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: inspect producer: %w", named, err)
		}
		if info.Mode().IsRegular() && !slices.Contains(subjects, producer) {
			subjects = append(subjects, producer)
		}
	}
	return subjects, nil
}

// changedBlocks answers the blocks of proposed that current does not hold, one
// after the other. A changed line is read with its whole block, because a
// claim wraps: the path stands on the first line and the changed words, or the
// line the edit drops, on another.
func changedBlocks(current, proposed string) string {
	held := make(map[string]bool)
	for _, block := range markdownBlocks(current) {
		held[block] = true
	}
	var changed []string
	for _, block := range markdownBlocks(proposed) {
		if !held[block] {
			changed = append(changed, block)
		}
	}
	return strings.Join(changed, "\n")
}

// markdownBlocks splits text where one statement ends and the next starts: at
// a blank line, and at a line that opens a list item, a table row or a heading
// at the margin. An indented line stays with the block above it, past a blank
// line too, so a nested item or a second paragraph is read with the item that
// names its subject.
func markdownBlocks(text string) []string {
	var blocks []string
	open := false
	for line := range strings.SplitSeq(text, "\n") {
		if strings.TrimSpace(line) == "" {
			open = false
			continue
		}
		indented := strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")
		starts := !indented && (!open || opensBlock(line))
		if starts || len(blocks) == 0 {
			blocks = append(blocks, line)
		} else {
			blocks[len(blocks)-1] += "\n" + line
		}
		open = true
	}
	return blocks
}

// opensBlock answers whether an unindented line starts a statement of its own
// with no blank line before it: a list item, a table row or a heading.
func opensBlock(line string) bool {
	for _, marker := range []string{"|", "#", "- ", "* ", "+ "} {
		if strings.HasPrefix(line, marker) {
			return true
		}
	}
	rest := strings.TrimLeft(line, "0123456789")
	if rest == line {
		return false
	}
	return strings.HasPrefix(rest, ". ") || strings.HasPrefix(rest, ") ")
}
