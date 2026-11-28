// Design: docs/contributing/spec-workflow.md -- moving a spec between queues
// Related: recite.go -- the citation rewrite each written text goes through
// Related: report.go -- the answer and the commit line that lands the move
// Related: register.go -- the `le spec move` grammar
// Related: ../status/relocation.go -- Relocated, the rule every written text is held to

// Package specmove re-files a spec in another queue directory. It writes the
// spec at the same file name under the new directory, re-points every tracked
// citation of the old path outside the files it never rewrites (unrewritten,
// and the snapshots a manifest pins), and answers the commit that lands the
// move. It runs in process, so a spec too large for one Write tool call moves
// too, and nothing is copied through an agent's context. Every text it writes passes
// specstatus.Relocated first, the rule the write hooks and the commit gate ask,
// so the move it prepares is one those gates read as a relocation.
package specmove

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/derived"
	doccheck "github.com/ze-software/ze/internal/le/doc/check"
	"github.com/ze-software/ze/internal/le/doc/linecitation"
	"github.com/ze-software/ze/internal/le/gitenv"
	speccitation "github.com/ze-software/ze/internal/le/spec/citation"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
	specstatus "github.com/ze-software/ze/internal/le/spec/status"
)

// gitTimeout bounds each git query the move asks.
const gitTimeout = 30 * time.Second

// Request is one move: the spec, the queue directory it moves to, and the
// re-filing rows to rewrite. An empty Priority or Reason keeps that row as
// the spec holds it.
type Request struct {
	Spec     string
	Dir      string
	Priority string
	Reason   string
}

// edit is one file the move writes: its root-relative path, its new text, the
// mode it keeps, and the text the move read there. write refuses to publish
// over a citer that no longer holds read, so an edit made while the move ran
// is never overwritten. The moved spec's destination held no text, and
// refuseFiled asks it again instead.
type edit struct {
	path string
	text string
	mode fs.FileMode
	read string
}

// move is a prepared move: every refusal has been asked, and nothing is
// written yet.
type move struct {
	from, to string
	// rerun is the `le spec move` line that asks this move again, with the
	// priority and reason it was given.
	rerun string
	rows  []string
	kept  []string
	// edits holds the moved spec first, then each citing file in path order.
	edits []edit
	// held holds each file that cites the spec and that the move leaves as
	// written (unrewritten), in path order.
	held []heldBack
}

// Move re-files the spec request names inside the checkout at root and
// answers what it wrote. It writes nothing until every refusal has been
// asked: a refusal is an operator error naming the fix, and the tree is then
// as it was. A failure after every text is published (a file mode, a stale
// derived artifact) is answered in Report.Problems beside the commit line.
func Move(root string, request Request) (Report, error) {
	prepared, err := prepare(root, request)
	if err != nil {
		return Report{}, err
	}
	problems, err := prepared.write(root)
	if err != nil {
		return Report{}, err
	}
	report := prepared.report()
	if problems != nil {
		report.Problems = problems
	}
	return report, nil
}

// prepare asks every refusal and builds every text the move writes.
func prepare(root string, request Request) (*move, error) {
	from, err := specArgument(root, request.Spec)
	if err != nil {
		return nil, err
	}
	dir, err := dirArgument(root, from, request)
	if err != nil {
		return nil, err
	}
	to := dir + "/" + path.Base(from)
	if err := refuseFiled(root, from, to); err != nil {
		return nil, err
	}
	head, err := headPaths(root)
	if err != nil {
		return nil, err
	}
	if err := refuseUncommitted(root, from, head); err != nil {
		return nil, err
	}
	text, mode, err := readText(root, from)
	if err != nil {
		return nil, err
	}
	refiled, err := refileRows(text, from, dir, request)
	if err != nil {
		return nil, err
	}
	// A rewritten citation names the spec's new path, or another spec HEAD
	// holds: what the commit gate (specFiled, internal/le/commit) reads as
	// filed once the commit lands. A file only the working tree holds is not
	// filed there, so its citation is kept as written rather than re-pointed
	// at a path the gate would refuse. A spec staged but not yet committed is
	// read the same way, which keeps its citation and asks nothing more.
	filed := func(candidate string) bool {
		if candidate == to {
			return true
		}
		if candidate == from {
			return false
		}
		// A path outside every current queue is never where a spec is filed,
		// whatever HEAD holds there (a spec left at the plan/ root, say):
		// Relocated refuses a citation re-pointed at one, so such a citation
		// is kept as written and reported rather than failing the move.
		if !specpath.IsSpec(candidate) {
			return false
		}
		return head[candidate]
	}
	moving := citation{from: from, to: to, citer: from, placed: to, filed: filed}
	moved := moving.recite(refiled)
	rows, only := specstatus.Relocated(text, moved, to, true, filed)
	if !only {
		return nil, notRelocation(from, to)
	}
	prepared := &move{from: from, to: to, rerun: rerun(from, dir, request), rows: rows,
		kept: moving.keptReferences, edits: []edit{{path: to, text: moved, mode: mode}}}
	citers, held, err := citersOf(root, from)
	if err != nil {
		return nil, err
	}
	for _, citer := range citers {
		if err := prepared.addCiter(root, citer, head, filed); err != nil {
			return nil, err
		}
	}
	for _, file := range held {
		if err := prepared.holdBack(root, file, filed); err != nil {
			return nil, err
		}
	}
	return prepared, nil
}

// holdBack records file, which the move leaves as written, when it cites the
// moved spec, so the report names each citation of the old path that stays.
func (m *move) holdBack(root string, file heldBack, filed func(string) bool) error {
	text, _, err := readText(root, file.path)
	if err != nil {
		return err
	}
	rewrite := citation{from: m.from, to: m.to, citer: file.path, placed: file.path, filed: filed}
	if rewrite.recite(text) == text {
		return nil
	}
	m.held = append(m.held, file)
	return nil
}

// addCiter re-points the citations of the moved spec in the tracked file at
// citer, when it holds any. A citer that is a spec is refused unless HEAD
// holds it unedited: the commit gate judges a spec it carries against HEAD's
// text, so a rewrite of another session's uncommitted edit would read there
// as a design edit, and the commit line would also carry that edit.
func (m *move) addCiter(root, citer string, head map[string]bool, filed func(string) bool) error {
	text, mode, err := readText(root, citer)
	if err != nil {
		return err
	}
	rewrite := citation{from: m.from, to: m.to, citer: citer, placed: citer, filed: filed}
	written := rewrite.recite(text)
	if written == text {
		return nil
	}
	if specpath.IsSpec(citer) {
		if err := m.refuseUncommittedCiter(root, citer, head); err != nil {
			return err
		}
	}
	if _, only := specstatus.Relocated(text, written, citer, false, filed); !only {
		return notRelocation(citer, m.to)
	}
	m.edits = append(m.edits, edit{path: citer, text: written, mode: mode, read: text})
	return nil
}

// write publishes every prepared text, each with one rename, then restores
// the mode each file had (derived.WriteAtomicAll writes 0644, and a citing
// script keeps its execute bit) and removes the derived artifacts the writes
// make stale. An error means the texts were not all published. Once they are,
// a later failure is answered as a problem beside the report, never as an
// error, so the caller still gets the commit line for what is on disk.
func (m *move) write(root string) ([]string, error) {
	// Asked before the queue directory is made, so a refusal leaves the tree
	// exactly as it was.
	if err := m.refuseChanged(root); err != nil {
		return nil, err
	}
	queue := path.Dir(m.to)
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(queue)), 0o755); err != nil { //nolint:gosec // a queue directory, as git creates it
		return nil, opererr.Wrap(err, "spec move cannot create the queue directory "+queue,
			"the spec is written there under its own file name", "ls -ld "+path.Dir(queue))
	}
	files := make([]derived.File, 0, len(m.edits))
	for _, change := range m.edits {
		files = append(files, derived.File{Path: filepath.Join(root, filepath.FromSlash(change.path)), Content: []byte(change.text)})
	}
	if err := derived.WriteAtomicAll(files); err != nil {
		renamed := m.published(root)
		why := "the files are renamed into place one by one, and none holds the new text yet"
		if len(renamed) > 0 {
			why = "the files are renamed into place one by one, and these already hold the new text: " +
				strings.Join(renamed, ", ")
		}
		return nil, opererr.Wrap(err, "spec move did not write every file of the move", why,
			"git status --short -- "+shellWords(append([]string{m.from}, renamed...)))
	}
	var problems []string
	for index, change := range m.edits {
		if change.mode == 0o644 {
			continue
		}
		if err := os.Chmod(files[index].Path, change.mode); err != nil {
			problems = append(problems, opererr.Wrap(err, "spec move wrote "+change.path+" without its file mode",
				"the file had mode "+change.mode.String()+" before the move",
				"chmod "+octal(change.mode)+" "+shellWord(change.path)).Error())
		}
	}
	return append(problems, invalidateDerived(root, m.edits, derived.All())...), nil
}

// refuseChanged asks, just before the write, whether every citer still holds
// the text prepare read and the destination still holds nothing. A citer
// another session edited since would otherwise be overwritten with a rewrite
// of its older text, and its edit lost.
func (m *move) refuseChanged(root string) error {
	if err := refuseFiled(root, m.from, m.to); err != nil {
		return err
	}
	for _, change := range m.edits[1:] {
		now, _, err := readText(root, change.path)
		if err != nil {
			return err
		}
		if now != change.read {
			return opererr.New("spec move: "+change.path+" changed while the move ran",
				"the move rewrote the text it read there, and writing that now would drop the edit made since;"+
					" nothing was written, so the move can be asked again",
				m.rerun)
		}
	}
	return nil
}

// published answers each file of the move that holds its new text, for a
// write that stopped part way.
func (m *move) published(root string) []string {
	var out []string
	for _, change := range m.edits {
		now, _, err := readText(root, change.path)
		if err != nil {
			continue
		}
		if now == change.text {
			out = append(out, change.path)
		}
	}
	return out
}

// shellWords answers files as shellWord words joined by spaces.
func shellWords(files []string) string {
	words := make([]string, 0, len(files))
	for _, file := range files {
		words = append(words, shellWord(file))
	}
	return strings.Join(words, " ")
}

// invalidateWait bounds the wait for the checkout's derived-artifact lock.
const invalidateWait = 10 * time.Second

// invalidateDerived removes every untracked artifact of artifacts that a
// written file feeds, through derived.Invalidate, the removal the post-write
// hook asks after a Write or an Edit tool call: the move's writes reach no
// such hook, and an artifact left in place would describe specs where they no
// longer are. It answers each artifact left in place, a tracked one included,
// which is never removed, because git would read the removal as a deletion
// another session's commit could carry.
func invalidateDerived(root string, edits []edit, artifacts []derived.Artifact) []string {
	written := make([]string, 0, len(edits))
	for _, change := range edits {
		written = append(written, change.path)
	}
	// The move cannot be asked again once it has written, so the step a
	// refusal names is the removal itself, once its cause is gone.
	outcome := derived.Invalidate(root, written, artifacts, invalidateWait,
		func(artifact string) string { return "run rm -r " + shellWord(artifact) })
	return outcome.Refused
}

// octal answers the permission bits of mode as chmod reads them.
func octal(mode fs.FileMode) string {
	var tb textbuf.Buffer
	tb.Byte('0' + byte(mode>>6&7)).Byte('0' + byte(mode>>3&7)).Byte('0' + byte(mode&7))
	return tb.String()
}

// specArgument answers the spec the line names, root-relative, refusing a
// path that is no current spec or holds no file.
func specArgument(root, typed string) (string, error) {
	from := rootRelative(root, typed)
	if !specpath.IsSpec(from) {
		return "", opererr.New("spec move: "+typed+" is not a spec in a current queue",
			"a spec is a spec-<name>.md file directly inside one of "+strings.Join(specpath.Dirs(), ", "),
			"./le spec status report")
	}
	// A name the reference expression cannot match (an upper-case letter, an
	// underscore) is a spec no citation can name, so its citers could not be
	// re-pointed, and the move would leave them naming the old path.
	if !citable(from) {
		return "", opererr.New("spec move: "+typed+" has a name no spec citation can match",
			"a citation names spec-<name>.md with <name> in lower-case letters, digits and hyphens,"+
				" and the move re-points only what a citation matches; rename the spec to that form"+
				" in a commit of its own, then move it",
			"./le spec status report")
	}
	regular, err := regularFile(root, from)
	if err != nil {
		return "", opererr.Wrap(err, "spec move cannot read "+from, "the spec is copied from that file", "ls -l "+from)
	}
	if !regular {
		return "", opererr.New("spec move: no spec file at "+from,
			"the spec is copied from the file the line names",
			"./le spec status report")
	}
	return from, nil
}

// dirArgument answers the queue directory the line names, refusing one that
// is not a current queue and the one the spec already sits in.
func dirArgument(root, from string, request Request) (string, error) {
	dir := rootRelative(root, request.Dir)
	if !slices.Contains(specpath.Dirs(), dir) {
		fix := "./le help spec move"
		if suggested := suggestedDir(dir, from); suggested != "" {
			fix = rerun(from, suggested, request)
		}
		return "", opererr.New("spec move: "+request.Dir+" is not a spec queue directory",
			"a spec is filed only in "+strings.Join(specpath.Dirs(), ", ")+", the directories specpath declares",
			fix)
	}
	// No queue is offered here: which one the spec belongs in is the
	// developer's call, and the help page lists them all.
	if dir == path.Dir(from) {
		return "", opererr.New("spec move: "+from+" is already filed in "+dir,
			"a move writes the spec in another queue directory, and this one is its own",
			"./le help spec move")
	}
	return dir, nil
}

// suggestedDir answers the queue directory a refusal offers: the one, other
// than the spec's own, whose last element is the one typed, and "" when none
// is, because any other queue would be a guess at what was meant.
func suggestedDir(typed, from string) string {
	for _, dir := range specpath.Dirs() {
		if dir == path.Dir(from) {
			continue
		}
		if path.Base(dir) == path.Base(typed) {
			return dir
		}
	}
	return ""
}

// rerun answers the `le spec move` line that moves from to dir with the
// priority and reason request gives, so a fix line pasted as printed asks the
// move the developer asked.
func rerun(from, dir string, request Request) string {
	var tb textbuf.Buffer
	tb.Str("./le spec move spec ").Str(shellWord(from)).Str(" to ").Str(shellWord(dir))
	if request.Priority != "" {
		tb.Str(" priority ").Str(shellWord(request.Priority))
	}
	if reason := strings.TrimSpace(request.Reason); reason != "" {
		tb.Str(" reason ").Str(shellWord(reason))
	}
	return tb.String()
}

// citable reports whether the reference expression matches spec, a root-form
// spec path, whole.
func citable(spec string) bool {
	span := specReference.FindStringIndex(spec)
	if span == nil {
		return false
	}
	if span[0] != 0 {
		return false
	}
	return span[1] == len(spec)
}

// rootRelative answers typed as a clean, slash-separated path from root. An
// absolute path outside root keeps its form, and the caller's check refuses it.
func rootRelative(root, typed string) string {
	if filepath.IsAbs(typed) {
		if relative, err := filepath.Rel(root, typed); err == nil {
			typed = relative
		}
	}
	return path.Clean(filepath.ToSlash(typed))
}

// refuseFiled refuses a move whose destination already holds a file.
func refuseFiled(root, from, to string) error {
	_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(to)))
	if err == nil {
		return opererr.New("spec move: "+to+" already exists",
			"the move would overwrite it, and it may be another session's work or an earlier move of "+from,
			"git status --short -- "+to)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return opererr.Wrap(err, "spec move cannot tell whether "+to+" exists",
		"the move refuses to overwrite a file", "ls -l "+to)
}

// headPaths answers every file HEAD holds. It is read once per move: the
// commit gate reads a spec as filed when HEAD holds it, and a spec the move
// rewrites as committed when HEAD holds it unedited.
func headPaths(root string) (map[string]bool, error) {
	listing, err := gitQuery(root, "ls-tree", "-r", "-z", "--name-only", "--full-tree", "HEAD")
	if err != nil {
		return nil, opererr.Wrap(err, "spec move cannot list the files HEAD holds",
			"a relocation is judged against HEAD, so a move needs to know what it holds", "git log -1 --oneline")
	}
	held := make(map[string]bool)
	for name := range strings.SplitSeq(listing, "\x00") {
		if name != "" {
			held[name] = true
		}
	}
	return held, nil
}

// refuseUncommitted refuses a spec HEAD does not hold, and one whose file
// differs from HEAD's. The gates judge a relocation against the committed
// text, so an edit carried by the move would be judged as a design edit; it
// is committed first.
func refuseUncommitted(root, from string, head map[string]bool) error {
	if !head[from] {
		return opererr.New("spec move: "+from+" is not committed",
			"a relocation is judged against the text HEAD holds, and HEAD holds none at this path",
			`./le commit create subject "plan: add `+path.Base(from)+`" file `+from)
	}
	status, err := gitQuery(root, "status", "--porcelain", "--", from)
	if err != nil {
		return opererr.Wrap(err, "spec move cannot read the git status of "+from,
			"a spec with uncommitted edits is refused, and this one cannot be checked", "git status -- "+from)
	}
	if strings.TrimSpace(status) != "" {
		return opererr.New("spec move: "+from+" has uncommitted edits",
			"a relocation changes only where the spec is filed, so an edit it carried would be judged as a design edit",
			`./le commit create subject "plan: update `+path.Base(from)+`" file `+from)
	}
	return nil
}

// refuseUncommittedCiter refuses a citing spec HEAD does not hold unedited.
// Its edit may be another session's, so the fix shows the file's state
// rather than committing it on that session's behalf.
func (m *move) refuseUncommittedCiter(root, citer string, head map[string]bool) error {
	why := citer + " cites " + m.from + ", and the commit gate judges a citing spec against the text HEAD holds," +
		" so a rewrite of other text would read there as a design edit, and the commit line would carry" +
		" that text, which may be another session's work; once it is committed, run the move again"
	if !head[citer] {
		return opererr.New("spec move: the citing spec "+citer+" is not committed", why,
			"git status --short -- "+shellWord(citer))
	}
	status, err := gitQuery(root, "status", "--porcelain", "--", citer)
	if err != nil {
		return opererr.Wrap(err, "spec move cannot read the git status of "+citer,
			"a citing spec with uncommitted edits is refused, and this one cannot be checked", "git status -- "+citer)
	}
	if strings.TrimSpace(status) != "" {
		return opererr.New("spec move: the citing spec "+citer+" has uncommitted edits", why,
			"git diff -- "+shellWord(citer))
	}
	return nil
}

// refileRows rewrites the Priority and Release reason rows the request gives.
func refileRows(text, from, dir string, request Request) (string, error) {
	if request.Priority != "" {
		if _, ranked := specstatus.PriorityRank(request.Priority); !ranked {
			return "", opererr.New("spec move: "+request.Priority+" is not a priority",
				"the Priority row holds one rank of the spec vocabulary, P0 the most urgent",
				"./le help spec move")
		}
		rewritten, found := specstatus.RefileRow(text, specstatus.FieldPriority, request.Priority)
		if !found {
			without := request
			without.Priority = ""
			return "", missingRow(from, dir, specstatus.FieldPriority, without)
		}
		text = rewritten
	}
	if request.Reason != "" {
		reason := strings.TrimSpace(request.Reason)
		if strings.ContainsAny(reason, "|\r\n") {
			flattened := request
			flattened.Reason = strings.Join(strings.FieldsFunc(reason, func(character rune) bool {
				return strings.ContainsRune("|\r\n", character)
			}), ",")
			return "", opererr.New("spec move: the reason holds a | or a line break",
				"the Release reason row is one cell of the metadata table, and either would break the table",
				rerun(from, dir, flattened))
		}
		// The write hook refuses a line-number citation in a Release reason row
		// a relocation rewrites (writeLineCitation), and the move writes past
		// that hook, so it asks the same rule.
		if cited := linecitation.Find(reason); len(cited) > 0 {
			stripped := request
			stripped.Reason = linecitation.Strip(reason)
			return "", opererr.New("spec move: the reason cites a line number: "+strings.Join(cited, ", "),
				"a line number goes stale with the next edit above it, so prose cites the file and the symbol,"+
					" and the write hook refuses the same citation in a Release reason row",
				rerun(from, dir, stripped))
		}
		if len(reason) > reasonOctetsMax {
			return "", opererr.New("spec move: the reason is longer than "+strconv.Itoa(reasonOctetsMax)+" characters",
				"the Release reason row is one cell a reader takes in at a glance, and the spec's own prose"+
					" carries the argument",
				"./le help spec move")
		}
		rewritten, found := specstatus.RefileRow(text, specstatus.FieldReleaseReason, reason)
		if !found {
			without := request
			without.Reason = ""
			return "", missingRow(from, dir, specstatus.FieldReleaseReason, without)
		}
		text = rewritten
	}
	return text, nil
}

// reasonOctetsMax bounds the Release reason a move writes: a table cell, not
// a paragraph.
const reasonOctetsMax = 200

// missingRow refuses a re-filing row the spec's metadata table does not hold:
// a move may rewrite a row, never add one. The fix moves the spec with the
// row left out and the rest of the request kept; setting the row means adding
// it with the Edit tool and committing it before the move.
func missingRow(from, dir, field string, without Request) error {
	return opererr.New("spec move: "+from+" has no "+field+" row in its metadata table",
		"a relocation may rewrite that row but not add a line; to set it, add `| "+field+
			" | <value> |` to the table with the Edit tool and commit it first, or move the spec without it",
		rerun(from, dir, without))
}

// notRelocation refuses a written text the relocation rule does not accept.
// The rewrite changes only citations and the re-filing rows, so this is a
// text the rewrite cannot express as a relocation, such as a citation that
// runs into the word beside it. Re-pointing it by hand would not help: the
// spec or citer would then carry an uncommitted edit, which the move refuses,
// or cite a path that is not filed yet. So the fix separates each citation
// from its neighbor while it still names the old path, which any commit may
// carry, and the move is asked again after that commit.
func notRelocation(file, to string) error {
	return opererr.New("spec move: the rewritten "+file+" is not a relocation",
		"specstatus.Relocated, which the write hooks and the commit gate ask, would judge it a design edit;"+
			" set each citation of the old path in "+file+" apart from the text beside it (a space or backticks),"+
			" commit that edit, then run the move again to "+to,
		"grep -n "+shellWord(path.Base(to))+" "+shellWord(file))
}

// heldBack is one tracked file that names the spec and that the move leaves
// as written, and why.
type heldBack struct {
	path, why string
}

// unrewritten is each class of tracked file the move never rewrites, though
// it may cite the spec, each told by a marker the file itself carries, and
// why. A file pinned by a snapshot manifest is the one class a registry
// declares instead (doccheck.SnapshotPinned), and citersOf asks it too.
var unrewritten = [...]struct {
	holds func(name string) bool
	why   string
}{
	{
		holds: func(name string) bool { return strings.HasSuffix(name, "_test.go") },
		why:   "a Go test, whose spec path is a fixture its assertions read: its author changes it with the test",
	},
	{
		holds: func(name string) bool { return slices.Contains(strings.Split(path.Dir(name), "/"), "testdata") },
		why:   "under testdata, a golden or fixture a test compares byte for byte",
	},
	{
		holds: func(name string) bool { return strings.HasSuffix(name, ".patch") || strings.HasSuffix(name, ".diff") },
		why:   "a patch, recorded against the bytes it applies to, which a rewrite stops applying",
	},
}

// snapshotWhy is why a file a snapshot manifest pins is left as written.
const snapshotWhy = "a frozen snapshot its manifest pins by digest, which a rewrite would make disagree with that digest"

// citersOf answers every tracked text file, other than the spec itself, that
// holds the spec's file name, in path order, and apart from them each such
// file of a class the move never rewrites (unrewritten, and the files a
// snapshot manifest pins). git grep searches exactly the tracked files git
// ls-files lists, as they stand in the working tree, and recite then keeps
// only the matches of the reference expression that name the spec. The
// citation baseline lists targets already gone, and a derived artifact is
// rebuilt from its sources, so neither is rewritten or reported.
func citersOf(root, from string) ([]string, []heldBack, error) {
	listing, err := gitQuery(root, "grep", "-l", "-z", "-I", "-F", "-e", path.Base(from), "--")
	if err != nil {
		return nil, nil, opererr.Wrap(err, "spec move cannot list the files that cite "+from,
			"each citation of the old path is re-pointed in the same move", "git grep -l -F "+path.Base(from))
	}
	pinned, err := doccheck.SnapshotPinned(root)
	if err != nil {
		return nil, nil, opererr.Wrap(err, "spec move cannot read the snapshot manifests",
			"a file a manifest pins is left as written, so the move needs to know which those are",
			"./le doc check retired-commands")
	}
	var citers []string
	var held []heldBack
	for name := range strings.SplitSeq(listing, "\x00") {
		if name == "" {
			continue
		}
		if name == from {
			continue
		}
		if name == speccitation.BaselinePath {
			continue
		}
		if derivedArtifact(name) {
			continue
		}
		regular, err := regularFile(root, name)
		if err != nil {
			return nil, nil, opererr.Wrap(err, "spec move cannot read "+name, "it cites "+from, "ls -l "+name)
		}
		if !regular {
			continue
		}
		if why := heldBackWhy(name, pinned); why != "" {
			held = append(held, heldBack{path: name, why: why})
			continue
		}
		citers = append(citers, name)
	}
	slices.Sort(citers)
	slices.SortFunc(held, func(left, right heldBack) int { return strings.Compare(left.path, right.path) })
	return citers, held, nil
}

// heldBackWhy answers why the move leaves name as written, and "" when it
// rewrites name.
func heldBackWhy(name string, pinned func(string) bool) string {
	if pinned(name) {
		return snapshotWhy
	}
	for _, class := range &unrewritten {
		if class.holds(name) {
			return class.why
		}
	}
	return ""
}

// derivedArtifact reports whether name is a registered derived artifact or a
// file inside one.
func derivedArtifact(name string) bool {
	for _, artifact := range derived.All() {
		if name == artifact.Path {
			return true
		}
		if strings.HasPrefix(name, artifact.Path+"/") {
			return true
		}
	}
	return false
}

// readText answers the file at relative and its permission bits.
func readText(root, relative string) (string, fs.FileMode, error) {
	full := filepath.Join(root, filepath.FromSlash(relative))
	info, err := os.Stat(full)
	if err != nil {
		return "", 0, opererr.Wrap(err, "spec move cannot read "+relative, "the move rewrites it", "ls -l "+relative)
	}
	data, err := os.ReadFile(full) //nolint:gosec // a tracked file of this checkout
	if err != nil {
		return "", 0, opererr.Wrap(err, "spec move cannot read "+relative, "the move rewrites it", "ls -l "+relative)
	}
	return string(data), info.Mode().Perm(), nil
}

// regularFile reports whether relative names a regular file under root. A
// path that does not exist is no file, and any other failure is returned.
func regularFile(root, relative string) (bool, error) {
	info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(relative)))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return info.Mode().IsRegular(), nil
}

// gitQuery runs one read-only git query in root and answers its stdout. git
// grep answers 1 when no file matches, and that is an empty answer, not a
// failure.
func gitQuery(root string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, "git", append([]string{"--no-replace-objects", "-C", root}, args...)...) //nolint:gosec // fixed git queries; every value is an argv operand
	command.Env = gitenv.ReadOnlyQuery(os.Environ())
	var stdout, complaint bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &complaint
	err := command.Run()
	if err == nil {
		return stdout.String(), nil
	}
	if noMatch(args, err, complaint.Len()) {
		return "", nil
	}
	return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(complaint.String()))
}

// noMatch reports whether a failed git query is a grep that matched no file:
// exit status 1 with nothing on stderr.
func noMatch(args []string, err error, complaintOctets int) bool {
	if args[0] != "grep" {
		return false
	}
	exit, exited := errors.AsType[*exec.ExitError](err)
	if !exited {
		return false
	}
	if exit.ExitCode() != 1 {
		return false
	}
	return complaintOctets == 0
}
