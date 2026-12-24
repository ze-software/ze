// Design: docs/contributing/spec-workflow.md -- an approved or judged design moves to ready without the read gates
// Related: ../spec/status/statusmove.go -- MovesOnlyToReady, the one rule of what the write may change
// Related: ../spec/design/approval.go -- Approved, the one lookup of a design's approval (judged or historical owner/carried)
// Related: specrelocation.go -- relocated, the sibling judgment of a write that edits no design
// Related: specready.go -- writeSpecReady, which still judges the move and refuses it from a subagent
// Related: writeedit.go -- writeDesignEvidence, a read gate that asks
// Related: specdoors.go -- writeSpecDoorsRead, a read gate that asks
// Related: docsread.go -- checkPlanDocsRead, a read gate that asks
package hookruntime

import (
	"os"
	"path"
	"strings"

	specdesign "github.com/ze-software/ze/internal/le/spec/design"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
	specstatus "github.com/ze-software/ze/internal/le/spec/status"
)

// approvedReady answers whether the write of this call is the main session's
// move to ready of a judged or historically approved design
// (writeApprovedReady). The read gates of a spec edit ask it and stand aside
// for such a write: the approval already covers the design, and the Status row
// makes no new claim (ai/META-DECISIONS.md, "How agents work"). The judgment is
// made by the first gate that asks and read by every later gate of the same
// call. A context built without newContext holds no call state, so the
// judgment is made for each asker.
func (ctx context) approvedReady() bool {
	if ctx.call == nil {
		return writeApprovedReady(ctx)
	}
	if ctx.call.approvedReady == nil {
		only := writeApprovedReady(ctx)
		ctx.call.approvedReady = &only
	}
	return *ctx.call.approvedReady
}

// writeApprovedReady judges a Write, Edit or MultiEdit of a spec on disk
// before it lands. It answers true only when all of these hold: the caller is
// the main session (fromSubagent), since only the main session moves a spec
// to ready; the text the write leaves differs from the file on disk in the
// metadata Status row alone, from design to ready
// (specstatus.MovesOnlyToReady); and the text on disk is a judged or
// historically approved design, by the one approval lookup (specdesign.Approved)
// over its design digest, an admission recorded while Thomas was away excluded.
// Every other write answers false, a lookup that cannot read the record or the
// history included, and each gate then judges the write as it judges any other.
func writeApprovedReady(ctx context) bool {
	if !oneOf(ctx.tool, toolWrite, toolEdit, toolMultiEdit) {
		return false
	}
	if fromSubagent(ctx) {
		return false
	}
	checkout, file, inside := gatedCheckout(ctx, absolutePath(ctx))
	if !inside {
		return false
	}
	if !specpath.IsSpec(file) {
		return false
	}
	current, err := os.ReadFile(absolutePath(ctx))
	// refuse-by-default: guards approvedReady -- a spec that cannot be read, or a new one, is no approved design
	if err != nil {
		return false
	}
	proposed, applied := proposedSpec(ctx, string(current))
	if !applied {
		return false
	}
	moves, err := specstatus.MovesOnlyToReady(string(current), proposed)
	// refuse-by-default: guards approvedReady -- a Status that cannot be read is no move to ready, so every read gate judges the write
	if err != nil {
		return false
	}
	if !moves {
		return false
	}
	stem := strings.TrimSuffix(path.Base(file), ".md")
	approval, found, err := specdesign.ApprovedOrJudged(checkout.root, stem, string(current))
	// refuse-by-default: guards approvedReady -- an approval that cannot be read is never read as one Thomas gave
	if err != nil {
		return false
	}
	if !found {
		return false
	}
	return !approval.Away
}
