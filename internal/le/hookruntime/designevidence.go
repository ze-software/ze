// Design: docs/contributing/spec-workflow.md -- subject-bound current source evidence
// Related: lifecycle.go -- hookSourceRead records reads before writeDesignEvidence
// Related: specdesignkept.go -- designKept, the edit that owes only the producers it names
package hookruntime

import (
	"bytes"
	stdcontext "context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// sourceRead binds one returned Read range to its canonical checkout path and
// tool event. Its zero value and older unbound markers prove nothing.
type sourceRead struct {
	Path       string `json:"path"`
	Digest     string `json:"digest"`
	StartLine  int    `json:"start_line"`
	NumLines   int    `json:"num_lines"`
	TotalLines int    `json:"total_lines"`
	Tool       string `json:"tool"`
	ToolUseID  string `json:"tool_use_id"`
}

func sourceKind(path string) bool {
	if filepath.Base(path) == "Makefile" {
		return true
	}
	switch filepath.Ext(path) {
	case ".go", ".sh", ".py", ".yang", ".mk", ".rs", ".js", ".ts", ".c", ".h", ".templ", ".proto":
		return true
	default:
		return false
	}
}

// sourceReadMarker names the file recording this context's read of path, a
// checkout-relative source of checkout. The digest covers the path as
// checkout.name spells it, so a read in one checkout (a worktree, or the
// session's root) is no record for the same path in another, whose branch may
// hold other source. Every marker lives in the session root's tmp/session,
// whichever checkout the source lies in, so the session reaper removes it.
func sourceReadMarker(ctx context, checkout documentCheckout, path string) string {
	id := resolvedSessionID(ctx)
	if id == "" {
		return ""
	}
	fingerprint, err := lepath.AgentFingerprint(id, ctx.payload.AgentID)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256([]byte(checkout.name(path)))
	return filepath.Join(ctx.root, "tmp", "session", ".source-read-"+hex.EncodeToString(digest[:])+"-"+fingerprint)
}

// inCheckout answers ctx judged in checkout: its root is the checkout's root,
// so a checkout-relative lookup (checkoutRelative, os.OpenRoot, git) reads
// that checkout. Its markers MUST still be named from the session's ctx, whose
// root holds tmp/session.
func inCheckout(ctx context, checkout documentCheckout) context {
	judged := ctx
	judged.root = checkout.root
	return judged
}

// recordSourceRead hashes the native Read result, never a later filesystem
// read. LSP's formatted navigation result carries no source content identity.
// The record names the checkout the source lies in (gatedCheckout), so it
// counts for that checkout's designs alone.
func recordSourceRead(ctx context) int {
	if ctx.tool != toolRead || ctx.payload.ToolUseID == "" {
		return 0
	}
	checkout, _, inside := gatedCheckout(ctx, absolutePath(ctx))
	if !inside {
		return 0
	}
	judged := inCheckout(ctx, checkout)
	path, err := checkoutRelative(judged)
	if err != nil || !sourceKind(path) {
		return 0
	}
	var response struct {
		Type string `json:"type"`
		File struct {
			Path       string  `json:"filePath"`
			Content    *string `json:"content"`
			StartLine  *int    `json:"startLine"`
			NumLines   int     `json:"numLines"`
			TotalLines int     `json:"totalLines"`
		} `json:"file"`
	}
	// refuse-by-default: guards hookSourceRead -- a Read hook never blocks; an unreadable response writes no marker, leaving the source read owed
	if err := json.Unmarshal(ctx.payload.ToolResponse, &response); err != nil {
		return 0
	}
	if response.Type != readResponseTypeText {
		return 0
	}
	if response.File.Content == nil {
		return 0
	}
	if response.File.StartLine == nil {
		return 0
	}
	returned := judged
	returned.path = response.File.Path
	returnedPath, err := checkoutRelative(returned)
	if response.File.Path == "" || err != nil || returnedPath != path {
		return 0
	}
	record := sourceRead{
		Path: path, StartLine: max(1, *response.File.StartLine), NumLines: response.File.NumLines,
		TotalLines: response.File.TotalLines, Tool: ctx.tool, ToolUseID: ctx.payload.ToolUseID,
	}
	if *response.File.StartLine < 0 || !record.validRange() || strings.Count(*response.File.Content, "\n")+1 != record.NumLines {
		return 0
	}
	digest := sha256.Sum256([]byte(*response.File.Content))
	record.Digest = hex.EncodeToString(digest[:])
	body, err := json.Marshal(record)
	// refuse-by-default: guards hookSourceRead -- a Read hook never blocks; an unencoded marker writes nothing, leaving the source read owed
	if err != nil {
		return 0
	}
	return writeMarkerFile(sourceReadMarker(ctx, checkout, path), string(body))
}

func (r sourceRead) validRange() bool {
	return r.StartLine >= 1 && r.NumLines >= 1 && r.TotalLines >= r.StartLine && r.NumLines <= r.TotalLines-r.StartLine+1
}

// designSubjects retains selected and proposed producer obligations. A producer
// the current text names and that exists must still be read, even when the edit
// removes it. A path absent from the checkout is judged only where the proposed
// text cites it: an edit that drops or corrects a stale citation has nothing to
// read, and every path the edit keeps or adds meets the proposed text's rule. A
// genuinely absent path the proposed Files to Create names is new, in that
// section and wherever else the spec cites it (createdPaths), and an absent Current Behavior
// or Files to Modify path whose last commit in git history deleted it is gone: a
// spec whose own work removed a producer it names has nothing left to read.
// Every other lookup error refuses, including a path git never held. A spec
// that declares its subsystems carries no file section: the directories under
// `## Subsystems changed` name no producer, so its Current Behavior alone is
// read.
//
// A name whose first segment is no top-level directory of the checkout, such as
// reactor/filter_format.go, is package-relative shorthand rather than a root
// path, and it is resolved as a path suffix over the files git tracks. One
// tracked match is the producer and must be read. No tracked match leaves
// nothing to read, whether the name was deleted or was never a path. Several
// matches refuse, naming each, because the spec does not say which it means.
// Ambiguity is judged only where the proposed text cites the name, as an
// absent path is: the current text's ambiguous name names no producer, so the
// edit that replaces it with the full path, or drops it, has nothing to read
// for it and is never refused by the citation it repairs. A name the edit adds,
// or writes on a line it changes, refuses. A name the edit keeps on lines it
// leaves unchanged refuses too, so no unrelated edit lands while the spec cites
// a producer nobody can tell apart, unless the edit removes a line citing an
// ambiguous name: such an edit repairs one citation, and a spec citing several
// is repaired one edit at a time (changedLines).
//
// A name under a regular file of the checkout, such as the GitHub check name
// ze/release-evidence-v1 under the root-level ze launcher, names nothing that
// can exist, so it is judged as written by the same rules
// (checkoutRelativeBelowFile).
//
// An edit that keeps an approved design (kept) owes a read only of the
// producers its changed blocks name, wherever in the spec the block stands
// (changedBlocks). Every citation is still resolved, so a wrong one is refused
// as in any edit.
func designSubjects(ctx context, repository *os.Root, current, proposed string, kept bool) ([]string, error) {
	created := createdPaths(ctx, proposed)
	added, removed := changedLines(current, proposed)
	addedNames := specRepoPaths(ctx.root, added)
	removedNames := specRepoPaths(ctx.root, removed)
	var changedNames []string
	if kept {
		changedNames = specRepoPaths(ctx.root, changedBlocks(current, proposed))
	}
	var ambiguousBefore []string
	var subjects []string
	for _, source := range []struct {
		text     string
		proposed bool
	}{{current, false}, {proposed, true}} {
		for _, heading := range []string{"## Current Behavior", "## Files to Modify", "## Files to Create"} {
			for _, named := range specRepoPaths(ctx.root, markdownSection(source.text, heading)) {
				subject := ctx
				subject.path = named
				path, err := checkoutRelativeBelowFile(subject)
				if err != nil {
					directory, statErr := resolvesToDirectory(subject)
					if statErr != nil {
						return nil, fmt.Errorf("%s: resolve producer: %w", named, errors.Join(err, statErr))
					}
					if !directory {
						return nil, fmt.Errorf("%s: resolve producer: %w", named, err)
					}
					continue
				}
				if !sourceKind(path) || strings.HasSuffix(path, "_test.go") {
					continue
				}
				anchored, err := rootAnchored(repository, path)
				if err != nil {
					return nil, fmt.Errorf("%s: inspect producer: %w", named, err)
				}
				if !anchored {
					matches, err := trackedSuffixMatches(ctx.root, path)
					if err != nil {
						return nil, fmt.Errorf("%s: resolve package-relative producer: %w", named, err)
					}
					if len(matches) == 0 {
						continue
					}
					if len(matches) > 1 {
						// The proposed pass judges every ambiguous name the edit keeps or adds.
						if !source.proposed {
							ambiguousBefore = append(ambiguousBefore, named)
							continue
						}
						// A name only on lines the edit leaves unchanged stands aside
						// for an edit that repairs another ambiguous citation, so the
						// citations are repaired one edit at a time.
						if !slices.Contains(addedNames, named) {
							if slices.ContainsFunc(ambiguousBefore, func(repaired string) bool { return slices.Contains(removedNames, repaired) }) {
								continue
							}
						}
						return nil, fmt.Errorf("%s: package-relative producer is ambiguous, it matches %s; write the full path", named, strings.Join(matches, ", "))
					}
					path = matches[0]
				}
				info, err := repository.Stat(filepath.FromSlash(path))
				if err != nil {
					if !os.IsNotExist(err) {
						return nil, fmt.Errorf("%s: inspect producer: %w", named, err)
					}
					// The proposed pass judges every absent path the edit keeps or adds.
					if !source.proposed {
						continue
					}
					// A path the proposed text declares it creates is new
					// wherever the spec cites it, Current Behavior included.
					if slices.Contains(created, path) {
						continue
					}
					deleted, lookup := deletedInHistory(ctx.root, path)
					if lookup != nil {
						return nil, fmt.Errorf("%s: inspect producer: %w; git history: %w", named, err, lookup)
					}
					if deleted {
						continue
					}
					return nil, fmt.Errorf("%s: inspect producer: %w, and git history never deleted it", named, err)
				}
				if !info.Mode().IsRegular() {
					return nil, fmt.Errorf("%s: producer is not a regular file", named)
				}
				if kept && !slices.Contains(changedNames, named) {
					continue
				}
				if !slices.Contains(subjects, path) {
					subjects = append(subjects, path)
				}
			}
		}
	}
	return subjects, nil
}

// changedLines answers the lines of proposed that current does not hold
// (added) and the lines of current that proposed does not hold (removed), each
// joined one a line. A line moved but unchanged is in neither.
func changedLines(current, proposed string) (added, removed string) {
	before := strings.Split(current, "\n")
	after := strings.Split(proposed, "\n")
	held := make(map[string]bool, len(before))
	for _, line := range before {
		held[line] = true
	}
	kept := make(map[string]bool, len(after))
	var addedLines []string
	for _, line := range after {
		kept[line] = true
		if !held[line] {
			addedLines = append(addedLines, line)
		}
	}
	var removedLines []string
	for _, line := range before {
		if !kept[line] {
			removedLines = append(removedLines, line)
		}
	}
	return strings.Join(addedLines, "\n"), strings.Join(removedLines, "\n")
}

// createdPaths answers the checkout-relative paths the Files to Create section
// of proposed names, resolved as designSubjects resolves every cited name. A
// name that does not resolve is left out: designSubjects refuses it when it
// reads that section.
func createdPaths(ctx context, proposed string) []string {
	var created []string
	for _, named := range specRepoPaths(ctx.root, markdownSection(proposed, "## Files to Create")) {
		subject := ctx
		subject.path = named
		path, err := checkoutRelativeBelowFile(subject)
		if err != nil {
			continue
		}
		created = append(created, path)
	}
	return created
}

// resolvesToDirectory answers whether the path a spec names, with symlinks
// followed, is a directory. A directory is no source file wherever it resolves,
// so it names no producer: `cache/go-cache`, which reaches the user's cache
// through the checkout's `cache` symlink, is evidence prose, not a subject. Only
// a caller whose confinement check refused asks, so a file or a missing path
// outside the checkout keeps that refusal.
func resolvesToDirectory(ctx context) (bool, error) {
	info, err := os.Stat(absolutePath(ctx))
	if err != nil {
		return false, err
	}
	return info.IsDir(), nil
}

// checkoutRelativeBelowFile is checkoutRelative for a name a spec cites, with
// one difference: a name whose resolution fails with ENOTDIR, because an
// ancestor at any depth is a regular file, answers its own cleaned spelling.
// Such a path cannot exist, so it has no canonical identity to confine, and
// each gate judges it as written, the way it judges a missing path. The GitHub
// check name ze/release-evidence-v1 sits under the root-level ze launcher.
// A spelling that climbs out of the checkout keeps the ENOTDIR error, so
// confinement still refuses it. Every other error is checkoutRelative's.
func checkoutRelativeBelowFile(ctx context) (string, error) {
	path, err := checkoutRelative(ctx)
	if !errors.Is(err, syscall.ENOTDIR) {
		return path, err
	}
	spelled := filepath.ToSlash(filepath.Clean(ctx.path))
	if !insideRoot(spelled) {
		return "", err
	}
	return spelled, nil
}

// deletedInHistory answers whether the last commit that touched path deleted
// it, so HEAD does not hold it. Rename detection is off, because a file renamed
// away is deleted from the path the spec names. One path-limited `git log -1`
// walks history once, within gitTimeout. A git that cannot answer is an error,
// never "not deleted", so the caller names why it refused.
func deletedInHistory(root, path string) (bool, error) {
	timeout, cancel := stdcontext.WithTimeout(stdcontext.Background(), gitTimeout)
	defer cancel()
	command := exec.CommandContext(timeout, "git", "log", "-1", "--no-renames", "--format=", "--name-status", "--", path) //nolint:gosec // path is checkout-relative and -- ends the option list
	command.Dir = root
	output, err := command.Output()
	if err != nil {
		return false, err
	}
	return bytes.HasPrefix(output, []byte("D\t")), nil
}

// rootAnchored answers whether path starts at the checkout root: its first
// segment is a top-level directory there. An absent first segment is shorthand;
// any other lookup error is an error, never "shorthand".
func rootAnchored(repository *os.Root, path string) (bool, error) {
	first, _, _ := strings.Cut(path, "/")
	info, err := repository.Stat(filepath.FromSlash(first))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.IsDir(), nil
}

// trackedSuffixMatches lists the tracked files whose path ends in "/" + name,
// so a match starts on a segment boundary. Spec path tokens hold only
// [A-Za-z0-9_./-], so the name carries no pathspec wildcard; the leading "*"
// matches across directories. One `git ls-files` reads the index, within
// gitTimeout, and never walks history: a name with no tracked match has no
// live producer, deleted or not. A git that cannot answer is an error.
func trackedSuffixMatches(root, name string) ([]string, error) {
	timeout, cancel := stdcontext.WithTimeout(stdcontext.Background(), gitTimeout)
	defer cancel()
	command := exec.CommandContext(timeout, "git", "ls-files", "-z", "--", "*/"+name) //nolint:gosec // name holds only path characters and -- ends the option list
	command.Dir = root
	output, err := command.Output()
	if err != nil {
		return nil, err
	}
	var matches []string
	for match := range strings.SplitSeq(string(output), "\x00") {
		if match != "" {
			matches = append(matches, match)
		}
	}
	return matches, nil
}

// observedSourceRange applies the native Read text normalization to current
// UTF-8 source, then selects exactly the returned lines, including a final empty
// line when present. Unreturned lines are never hashed as observed evidence.
func observedSourceRange(body []byte, record sourceRead) (string, bool) {
	if !record.validRange() || !utf8.Valid(body) {
		return "", false
	}
	text := strings.TrimPrefix(string(body), "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.TrimSuffix(text, "\r")
	if strings.Count(text, "\n")+1 != record.TotalLines {
		return "", false
	}
	for line := 1; line < record.StartLine; line++ {
		_, text, _ = strings.Cut(text, "\n")
	}
	end := 0
	for line := range record.NumLines {
		next := strings.IndexByte(text[end:], '\n')
		if next < 0 {
			return text, line+1 == record.NumLines
		}
		end += next
		if line+1 == record.NumLines {
			return text[:end], true
		}
		end++
	}
	return "", false
}

// currentSourceReads answers the checkout-relative sources of checkout, opened
// as repository, that this context read and that still hold what it read. It
// reads the markers from the session root's tmp/session (ctx), and keeps only
// those sourceReadMarker names for checkout, so another checkout's reads never
// count.
func currentSourceReads(ctx context, checkout documentCheckout, repository *os.Root) map[string]bool {
	reads := make(map[string]bool)
	entries, err := filepath.Glob(filepath.Join(ctx.root, "tmp", "session", ".source-read-*"))
	if err != nil {
		return reads
	}
	for _, marker := range entries {
		body, err := os.ReadFile(marker) //nolint:gosec // marker comes from the glob of the session root's own tmp/session read markers
		if err != nil {
			continue
		}
		var record sourceRead
		if err := json.Unmarshal(body, &record); err != nil || record.Tool != toolRead || record.ToolUseID == "" || !record.validRange() {
			continue
		}
		if marker != sourceReadMarker(ctx, checkout, record.Path) {
			continue
		}
		source := inCheckout(ctx, checkout)
		source.path = record.Path
		path, err := checkoutRelative(source)
		if err != nil || path != record.Path || !sourceKind(path) {
			continue
		}
		info, err := repository.Stat(filepath.FromSlash(path))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		body, err = repository.ReadFile(filepath.FromSlash(path))
		if err != nil {
			continue
		}
		observed, ok := observedSourceRange(body, record)
		if !ok {
			continue
		}
		digest := sha256.Sum256([]byte(observed))
		if record.Digest == hex.EncodeToString(digest[:]) {
			reads[path] = true
		}
	}
	return reads
}

// designEvidenceProblem judges a design of checkout, the checkout it lies in:
// its producers are that checkout's files, and the reads that count are this
// context's reads of them. An edit that keeps an approved design and names no
// producer owes none, so it passes a context that read nothing.
func designEvidenceProblem(ctx context, checkout documentCheckout) *verdict {
	current, err := os.ReadFile(absolutePath(ctx))
	if err != nil && !os.IsNotExist(err) {
		return &verdict{2, "❌ BLOCKED: cannot read the design being edited: " + err.Error() + "\n  Make it readable, then retry."}
	}
	proposed, applied := proposedSpec(ctx, string(current))
	if !applied {
		return nil
	}
	repository, err := os.OpenRoot(checkout.root)
	if err != nil {
		return &verdict{2, "❌ BLOCKED: cannot open the design's source checkout: " + err.Error() +
			"\n  Make this checkout readable, then retry.\n  ai/rules/evidence.md"}
	}
	defer repository.Close() //nolint:errcheck // read-only checkout capability
	kept := ctx.designKept()
	subjects, err := designSubjects(inCheckout(ctx, checkout), repository, string(current), proposed, kept)
	if err != nil {
		return &verdict{2, "❌ BLOCKED: cannot establish design source subjects: " + err.Error() +
			"\n  Make each existing producer readable inside this checkout, then read it in this context and retry. The producers are the source files Current Behavior names, and, in an older spec, those its Files to Modify and Files to Create name; a directory under Subsystems changed names no producer. Only genuinely new Files to Create paths, Current Behavior or Files to Modify paths whose last commit deleted them, and paths the edit stops citing, may be absent. A package-relative name (reactor/x.go) is matched against tracked files and must name one; write the full path when it matches several. An edit that replaces one ambiguous citation with its full path is accepted while the others stay on lines it does not change.\n  ai/rules/evidence.md"}
	}
	if kept && len(subjects) == 0 {
		return nil
	}
	reads := currentSourceReads(ctx, checkout, repository)
	if len(subjects) == 0 && len(reads) != 0 {
		return nil
	}
	if len(subjects) != 0 {
		missing := make([]string, 0, len(subjects))
		for _, path := range subjects {
			if !reads[path] {
				missing = append(missing, checkout.name(path))
			}
		}
		if len(missing) == 0 {
			return nil
		}
		return &verdict{2, "❌ BLOCKED: read the producing source before writing a design/spec\n  Missing current subject evidence: " + strings.Join(missing, ", ") +
			"\n  Read the producing ranges in this context, then retry. The hook needs the Read tool's returned source content and range; a generic LSP result or another subject does not establish freshness.\n  ai/rules/evidence.md"}
	}
	return &verdict{2, "❌ BLOCKED: read the producing source before writing a design/spec\n  Read the implementation in this context, then retry. Unreadable source or a tool response without usable observed source content has no current evidence.\n  ai/rules/evidence.md"}
}
