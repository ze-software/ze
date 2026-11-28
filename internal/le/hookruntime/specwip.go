// Design: docs/contributing/spec-workflow.md -- only locked claims admit new WIP
// Related: specmechanisms.go -- proposedSpec replays the proposed tool edit
// Related: specrelocation.go -- relocated, the move this gate stands aside for
package hookruntime

import (
	"errors"
	"io/fs"
	"os"

	"github.com/ze-software/ze/internal/le/spec"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// ze point: planning/spec-metadata-blocking/update-spec-status-at-each-transition
// writeSpecWIP leaves every new in-progress transition to the locked Claim
// publisher, whether claimed or not. It MUST check before the tool publishes.
// A spec is found in the checkout it lies in (gatedCheckout), so a spec in a
// worktree is judged too, never skipped. A spec written at a new bucket path
// by a write that only re-files it (ctx.relocated) takes no new WIP slot: a
// relocation never changes Status, so an in-progress spec was in progress at
// the path it leaves, and a spec that was not cannot enter in-progress this
// way.
func writeSpecWIP(ctx context) *verdict {
	if !oneOf(ctx.tool, toolWrite, toolEdit, toolMultiEdit) {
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
	named := checkout.name(file)
	current, err := os.ReadFile(absolutePath(ctx))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return &verdict{2, "❌ BLOCKED: WIP transition cannot be judged for " + named + ": " + err.Error() +
			"\n  Make the spec readable, then retry the edit."}
	}
	proposed, applied := proposedSpec(ctx, string(current))
	if !applied {
		return nil
	}
	if err := spec.CheckWIPTransition(file, string(current), proposed); err != nil {
		return &verdict{2, "❌ BLOCKED: " + named + ": " + err.Error() + "\n  Inspect active work with ./le spec wip."}
	}
	return nil
}
