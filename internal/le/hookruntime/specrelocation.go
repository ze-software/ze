// Design: docs/contributing/spec-workflow.md -- a relocation re-files a spec and edits no design
// Related: ../spec/status/relocation.go -- Relocated, the one rule every gate here asks
// Related: writeedit.go -- writeLineCitation and writeDesignEvidence, two of the pre-write gates that ask
// Related: specdoors.go -- writeSpecDoorsRead, which asks
// Related: specmechanisms.go -- writeSpecMechanisms, which asks
// Related: specready.go -- writeSpecReady, which asks
// Related: specwip.go -- writeSpecWIP, which asks
// Related: lifecycle.go -- hookValidateSpec, the post-write gate that asks
package hookruntime

import (
	stdcontext "context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	specpath "github.com/ze-software/ze/internal/le/spec/path"
	specstatus "github.com/ze-software/ze/internal/le/spec/status"
)

// planTree is the tree a relocation is written in: the specs, and the plan
// files that cite them.
const planTree = specpath.Root + "/"

// relocationState holds the one relocation judgment of a write call, made by
// the first check that asks (context.relocated) and read by every later check
// of the same call. It is not safe for concurrent use: Run calls its checks
// one after another.
type relocationState struct {
	rows string
	only bool
}

// relocated answers whether the write of this call only re-files specs, only
// adds a spec's Subsystem row, or both, or only adds a spec's Split from row
// (specstatus.ExemptRowAdded), and the metadata rows it rewrote or
// added, one a line: the only prose such a write adds. The gates that judge a
// design ask it and stand aside for such a write, because it edits no design:
// the text they would refuse is text the spec already held. A gate that judges
// the prose a write adds judges those rows. A context built without newContext
// holds no call state, so the judgment is made for each asker.
func (ctx context) relocated() (rows string, only bool) {
	if ctx.call == nil {
		return writeRelocation(ctx)
	}
	if ctx.call.relocation == nil {
		rows, only = writeRelocation(ctx)
		ctx.call.relocation = &relocationState{rows: rows, only: only}
	}
	return ctx.call.relocation.rows, ctx.call.relocation.only
}

// writeRelocation judges a Write, Edit or MultiEdit of a file under plan/
// before it lands. The text the write leaves is compared with the file as it
// is on disk, where only citations of specs may change; or, for a spec the
// write creates, with the text HEAD holds for the same file name in another
// bucket, where the Priority and Release reason rows may change too
// (specstatus.Relocated). A cited spec is filed where the write says when the
// checkout holds a file there, or when it is the spec this write creates.
// A spec whose base holds no Subsystem row may gain one in its metadata table
// (specstatus.ExemptRowAdded): the text without that row must be the base
// itself, or a relocation of it, as the commit gate reads the same write
// (internal/le/commit, specTextUnedited), and the row joins the rows answered.
// A spec whose base holds no Split from row may gain one with a value the
// split rule reads, and only alone: the text without it must be the file as
// it is on disk, written in place.
// A base holding a merge conflict over the Subsystem row alone is read
// without that block (specstatus.SubsystemConflictRemoved), so resolving the
// conflict to one row is the same row-only write.
// Every case the rule does not name answers false, and each gate then judges
// the write as it judges any other.
func writeRelocation(ctx context) (rows string, only bool) {
	if !oneOf(ctx.tool, toolWrite, toolEdit, toolMultiEdit) {
		return "", false
	}
	checkout, file, inside := gatedCheckout(ctx, absolutePath(ctx))
	if !inside {
		return "", false
	}
	if !strings.HasPrefix(file, planTree) {
		return "", false
	}
	before, moves, found := relocationBase(checkout.root, file, absolutePath(ctx))
	if !found {
		return "", false
	}
	current := before
	if moves {
		current = ""
	}
	proposed, applied := proposedSpec(ctx, current)
	if !applied {
		return "", false
	}
	if !specpath.IsSpec(file) {
		return judgeRelocation(checkout.root, file, before, proposed, moves)
	}
	base := before
	if resolved, conflicted := specstatus.SubsystemConflictRemoved(before); conflicted {
		base = resolved
	}
	unrowed, withMove, added := specstatus.ExemptRowAdded(base, proposed)
	if !added {
		return judgeRelocation(checkout.root, file, before, proposed, moves)
	}
	row := addedRow(proposed, unrowed)
	if withMove {
		// A spec that only gains its Subsystem row adds no design: the row
		// names the component the homepage countdown counts it in. A rebase
		// conflict over that row, resolved to one row, adds none either. A
		// move that also adds the row is judged as a relocation of base.
		if moves {
			return rowRelocation(checkout.root, file, base, unrowed, row, moves)
		}
		if unrowed == base {
			return row, true
		}
		return rowRelocation(checkout.root, file, base, unrowed, row, moves)
	}
	// A Split from row passes only alone: no move, no conflict resolution and
	// no other changed line (Thomas, 2026-12-16). The commit gate's split
	// rule still judges the split it declares.
	if moves {
		return "", false
	}
	if unrowed != before {
		return "", false
	}
	return row, true
}

// rowRelocation judges unrowed, the written text without row, the Subsystem
// row the write added, as a relocation of base (judgeRelocation), and answers
// the rows that relocation rewrote with row joined to them.
func rowRelocation(root, file, base, unrowed, row string, moves bool) (rows string, only bool) {
	rows, only = judgeRelocation(root, file, base, unrowed, moves)
	if !only {
		return "", false
	}
	if rows == "" {
		return row, true
	}
	return rows + "\n" + row, true
}

// addedRow answers the line of proposed that unrowed lacks: the exempt row
// specstatus.ExemptRowAdded removed, the one line it removes, so unrowed
// holds every other line of proposed in order.
func addedRow(proposed, unrowed string) string {
	lines := strings.Split(proposed, "\n")
	for index, line := range strings.Split(unrowed, "\n") {
		if lines[index] != line {
			return lines[index]
		}
	}
	return lines[len(lines)-1]
}

// landedRelocation judges a spec write after it landed, for the post-write
// validation: text, the spec as the write left it at file, is compared with
// the text HEAD holds for it (committedSpec), so a finding that was true of
// the committed spec is not reported against a write that only re-filed it.
func landedRelocation(root, file, text string) bool {
	committed, elsewhere, found := committedSpec(root, file)
	if !found {
		return false
	}
	_, only := judgeRelocation(root, file, committed, text, elsewhere)
	return only
}

// judgeRelocation asks the one rule (specstatus.Relocated) whether proposed,
// the text written at file, is before with nothing changed but where specs are
// filed, in the checkout at root. A citation relative to file is resolved from
// where file lies. A cited spec is filed at a path when a regular file is
// there, or, when file itself moves, when the path is file: the write creates
// it. A closed citation replaces a path when HEAD confirms the commit it names
// closed that spec (closedAtHead).
func judgeRelocation(root, file, before, proposed string, moves bool) (rows string, only bool) {
	rewritten, only := specstatus.Relocated(before, proposed, file, moves, func(filed string) bool {
		if moves {
			if filed == file {
				return true
			}
		}
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(filed)))
		if err != nil {
			return false
		}
		return info.Mode().IsRegular()
	}, closedAtHead(root))
	return strings.Join(rewritten, "\n"), only
}

// closedAtHead answers the relocation rule's check of a closed citation in the
// checkout at root: specstatus.ClosedIn over HEAD, within gitTimeout. A git
// that cannot answer confirms nothing, so the write is judged as an edit.
func closedAtHead(root string) specstatus.Closed {
	return func(target, commit string) bool {
		timeout, cancel := stdcontext.WithTimeout(stdcontext.Background(), gitTimeout)
		defer cancel()
		closed, err := specstatus.ClosedIn(timeout, root, "HEAD", target, commit)
		if err != nil {
			return false
		}
		return closed
	}
}

// relocationBase answers the text a write of file, at absolute, is compared
// with: the file on disk, or, for a spec the checkout does not hold yet, the
// text HEAD holds for the same file name in another bucket (moves). found is
// false for a file that cannot be read, for a new file that is no spec, and
// for a new spec HEAD holds nowhere else: none of them is a relocation.
func relocationBase(root, file, absolute string) (before string, moves, found bool) {
	current, err := os.ReadFile(absolute) //nolint:gosec // the path of the file this hook call writes
	if err == nil {
		return string(current), false, true
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", false, false
	}
	if !specpath.IsSpec(file) {
		return "", false, false
	}
	committed, elsewhere, found := committedSpec(root, file)
	if !found {
		return "", false, false
	}
	// A spec HEAD holds at this very path is not moving here: the write
	// restores a deleted file, which every gate judges.
	if !elsewhere {
		return "", false, false
	}
	return committed, true, true
}

// committedSpec answers the text HEAD holds for the spec file names: at file
// itself, or, when HEAD holds no such path, at the one other bucket directory,
// current or historical, that holds the same file name (elsewhere). found is
// false when HEAD holds the name nowhere, when two other buckets hold it, and
// when git cannot answer within gitTimeout: a base that cannot be read is
// never a relocation's base, so every gate then judges the write. One
// `git ls-tree` names the candidates HEAD holds and one `git show` reads the
// text, and neither runs unless a spec is created or validated.
func committedSpec(root, file string) (text string, elsewhere, found bool) {
	name := path.Base(file)
	candidates := []string{file}
	for _, dir := range specpath.HistoricalDirs() {
		if candidate := dir + "/" + name; candidate != file {
			candidates = append(candidates, candidate)
		}
	}
	listed, err := gitRead(root, append([]string{"ls-tree", "-z", "--name-only", "HEAD", "--"}, candidates...)...)
	if err != nil {
		return "", false, false
	}
	var held []string
	for entry := range strings.SplitSeq(string(listed), "\x00") {
		if entry != "" {
			held = append(held, entry)
		}
	}
	source := file
	if !slices.Contains(held, file) {
		if len(held) != 1 {
			return "", false, false
		}
		source, elsewhere = held[0], true
	}
	body, err := gitRead(root, "show", "HEAD:"+source)
	if err != nil {
		return "", false, false
	}
	return string(body), elsewhere, true
}

// gitRead runs one git read verb in root, within gitTimeout, and answers what
// it printed. A git that cannot answer is an error, never an empty answer.
func gitRead(root string, args ...string) ([]byte, error) {
	timeout, cancel := stdcontext.WithTimeout(stdcontext.Background(), gitTimeout)
	defer cancel()
	command := exec.CommandContext(timeout, "git", args...) //nolint:gosec // a git read verb over bucket paths specpath declares and the file name of the spec being written
	command.Dir = root
	return command.Output()
}
