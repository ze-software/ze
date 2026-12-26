// Design: docs/contributing/rfc-conformance-gates.md -- commit-scoped overlay isolation for ./le rfc record
// Overview: discriminate_action.go -- recordDiscrimination and observeFor
// Detail: discriminate_observe.go -- observationRunner applying the overlay to go test
//
// discriminate_overlay.go isolates `./le rfc record` from unrelated concurrent
// sessions' uncommitted Go edits on a shared checkout. When the caller passes
// `file`, `file-list`, or `hunks` (matching `./le commit create`), every dirty
// or untracked Go file outside that commit selection is masked back to its
// HEAD blob (or Absent for untracked files) in Go's -overlay and in the source
// reader used for breaks, coverage spans, and sealing. Nothing on disk is
// modified.
package rfc

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/commit/hunks"
	testoverlay "github.com/ze-software/ze/internal/le/test/overlay"
)

// commitScopeOverlay holds the Go -overlay entries and fast lookup map for a
// commit-scoped `./le rfc record` observation.
type commitScopeOverlay struct {
	files []testoverlay.File
	byRel map[string]testoverlay.File
}

// buildCommitScopeOverlay resolves `file`, `file-list`, `hunks`, `remove`, and
// `remove-list` into a deterministic Go -overlay. When none of `file`,
// `file-list`, or `hunks` is supplied, only `remove`/`remove-list` entries are
// produced and other working-tree files remain visible as on disk.
func buildCommitScopeOverlay(tree string, request *recordRequest) (commitScopeOverlay, error) {
	removed, err := loadRemovedOverlayPaths(tree, request.removeDirect, request.removeLists)
	if err != nil {
		return commitScopeOverlay{}, err
	}
	isolate := len(request.fileDirect) > 0 || len(request.fileLists) > 0 || len(request.hunkSpecs) > 0
	if !isolate {
		return commitScopeOverlayFromRemoved(removed), nil
	}
	selected, err := loadRemovedOverlayPaths(tree, request.fileDirect, request.fileLists)
	if err != nil {
		return commitScopeOverlay{}, err
	}
	hunkContents, err := loadHunkOverlayContents(tree, request.hunkSpecs)
	if err != nil {
		return commitScopeOverlay{}, err
	}
	selectedSet := make(map[string]bool, len(selected))
	for _, rel := range selected {
		selectedSet[rel] = true
	}
	removedSet := make(map[string]bool, len(removed))
	for _, rel := range removed {
		removedSet[rel] = true
	}
	byRel := make(map[string]testoverlay.File, len(removed)+len(hunkContents))
	for _, rel := range removed {
		byRel[rel] = testoverlay.File{Rel: rel, Absent: true}
	}
	for rel, content := range hunkContents {
		byRel[rel] = testoverlay.File{Rel: rel, Content: content}
	}
	if err := maskUnselectedDirtyGoFiles(tree, selectedSet, removedSet, hunkContents, byRel); err != nil {
		return commitScopeOverlay{}, err
	}
	return commitScopeOverlayFromMap(byRel), nil
}

func commitScopeOverlayFromRemoved(removed []string) commitScopeOverlay {
	if len(removed) == 0 {
		return commitScopeOverlay{}
	}
	byRel := make(map[string]testoverlay.File, len(removed))
	for _, rel := range removed {
		byRel[rel] = testoverlay.File{Rel: rel, Absent: true}
	}
	return commitScopeOverlayFromMap(byRel)
}

func commitScopeOverlayFromMap(byRel map[string]testoverlay.File) commitScopeOverlay {
	keys := make([]string, 0, len(byRel))
	for rel := range byRel {
		keys = append(keys, rel)
	}
	slices.Sort(keys)
	files := make([]testoverlay.File, 0, len(keys))
	for _, rel := range keys {
		files = append(files, byRel[rel])
	}
	return commitScopeOverlay{files: files, byRel: byRel}
}

// validateUnitAndProducer ensures pending removals never hide the unit or
// producer whose discrimination proof is being recorded.
func (c commitScopeOverlay) validateUnitAndProducer(unitFile, producer string) error {
	producerFile := keyFile(producer)
	if entry, ok := c.byRel[unitFile]; ok && entry.Absent {
		var tb textbuf.Buffer
		return parseErr(tb.Str("remove path ").Quoted(unitFile).
			Str(" cannot hide the tagged unit or broken producer being recorded"))
	}
	if producerFile != "" {
		if entry, ok := c.byRel[producerFile]; ok && entry.Absent {
			var tb textbuf.Buffer
			return parseErr(tb.Str("remove path ").Quoted(producerFile).
				Str(" cannot hide the tagged unit or broken producer being recorded"))
		}
	}
	return nil
}

// sourceReader returns a sourceReader that serves overlay content/deletions
// ahead of disk files under tree.
func (c commitScopeOverlay) sourceReader(tree string) *sourceReader {
	if len(c.byRel) == 0 {
		return newSourceReader(tree)
	}
	disk := newSourceReader(tree)
	return newSideReader(func(rel string) *string {
		if entry, ok := c.byRel[rel]; ok {
			if entry.Absent {
				return nil
			}
			text := entry.Content
			return &text
		}
		return disk.read(rel)
	})
}

// filterTags omits tags collected from files masked as Absent by this overlay
// (such as pending removals or another session's untracked test files).
func (c commitScopeOverlay) filterTags(tags []Tag) []Tag {
	if len(c.byRel) == 0 {
		return tags
	}
	out := make([]Tag, 0, len(tags))
	for i := range tags {
		if entry, ok := c.byRel[tags[i].File]; ok && entry.Absent {
			continue
		}
		out = append(out, tags[i])
	}
	return out
}

// loadHunkOverlayContents parses `"<path> <patch-file>"` specs and materializes
// each path's HEAD blob with the patch applied via internal/le/commit/hunks.
func loadHunkOverlayContents(tree string, specs []string) (map[string]string, error) {
	out := make(map[string]string, len(specs))
	for _, spec := range specs {
		rawPath, rawPatch, found := strings.Cut(strings.TrimSpace(spec), " ")
		if !found {
			var tb textbuf.Buffer
			return nil, parseErr(tb.Str("hunks ").Quoted(spec).Str(" must name '<path> <patch-file>'"))
		}
		rel, err := normalizeOverlayRemovePath(tree, strings.TrimSpace(rawPath))
		if err != nil {
			return nil, err
		}
		patchPath := strings.TrimSpace(rawPatch)
		if !filepath.IsAbs(patchPath) {
			patchPath = filepath.Join(tree, filepath.FromSlash(patchPath))
		}
		content, err := hunks.Content(tree, rel, patchPath)
		if err != nil {
			var tb textbuf.Buffer
			return nil, parseErr(tb.Str("hunks ").Str(rel).Str(": ").Err(err))
		}
		out[rel] = string(content)
	}
	return out, nil
}

func statusHasRenameExtraPath(status string) bool {
	return status[0] == 'R' || status[0] == 'C' || status[1] == 'R' || status[1] == 'C'
}

// maskUnselectedDirtyGoFiles inspects `git status` and masks every dirty or
// untracked `.go` file outside selectedSet/removedSet/hunks back to its HEAD
// content (or Absent when untracked or absent in HEAD).
func maskUnselectedDirtyGoFiles(tree string, selectedSet, removedSet map[string]bool,
	hunkContents map[string]string, byRel map[string]testoverlay.File) error {
	cmd := exec.CommandContext(context.Background(), "git", "--no-optional-locks",
		"status", "--porcelain=v1", "-z", "--untracked-files=all") // #nosec G204 -- constant git argv
	cmd.Dir = tree
	raw, err := cmd.Output()
	if err != nil {
		var tb textbuf.Buffer
		return parseErr(tb.Str("git status failed while isolating overlay: ").Err(err))
	}
	var trackedNeedHead []string
	parts := bytes.Split(raw, []byte{0})
	for i := 0; i < len(parts); i++ {
		entry := parts[i]
		if len(entry) < 4 {
			continue
		}
		status := string(entry[:2])
		rel := filepath.ToSlash(string(entry[3:]))
		if statusHasRenameExtraPath(status) {
			i++
		}
		if !strings.HasSuffix(rel, ".go") {
			continue
		}
		if selectedSet[rel] {
			continue
		}
		if removedSet[rel] {
			continue
		}
		if _, inHunks := hunkContents[rel]; inHunks {
			continue
		}
		if status == "??" {
			byRel[rel] = testoverlay.File{Rel: rel, Absent: true}
			continue
		}
		trackedNeedHead = append(trackedNeedHead, rel)
	}
	if len(trackedNeedHead) == 0 {
		return nil
	}
	headBlobs, err := readHeadBlobsBatch(tree, trackedNeedHead)
	if err != nil {
		return err
	}
	for _, rel := range trackedNeedHead {
		if content, ok := headBlobs[rel]; ok {
			byRel[rel] = testoverlay.File{Rel: rel, Content: content}
		} else {
			byRel[rel] = testoverlay.File{Rel: rel, Absent: true}
		}
	}
	return nil
}

// readHeadBlobsBatch reads `HEAD:<rel>` for every path in rels with one
// `git cat-file --batch` invocation. Paths absent from HEAD are omitted.
func readHeadBlobsBatch(tree string, rels []string) (map[string]string, error) {
	var stdin bytes.Buffer
	for _, rel := range rels {
		stdin.WriteString("HEAD:")
		stdin.WriteString(rel)
		stdin.WriteByte('\n')
	}
	cmd := exec.CommandContext(context.Background(), "git", "cat-file", "--batch") // #nosec G204 -- constant git argv
	cmd.Dir = tree
	cmd.Stdin = &stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var tb textbuf.Buffer
		return nil, parseErr(tb.Str("git cat-file --batch failed: ").Str(strings.TrimSpace(stderr.String())).
			Str(" ").Err(err))
	}
	reader := bufio.NewReader(&stdout)
	out := make(map[string]string, len(rels))
	for _, rel := range rels {
		header, err := reader.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("git cat-file header for %s: %w", rel, err)
		}
		header = strings.TrimSuffix(header, "\n")
		if strings.HasSuffix(header, " missing") {
			continue
		}
		fields := strings.Fields(header)
		if len(fields) < 3 {
			return nil, fmt.Errorf("unexpected git cat-file header for %s: %q", rel, header)
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil {
			return nil, fmt.Errorf("git cat-file size for %s: %w", rel, err)
		}
		buf := make([]byte, size)
		if _, err := io.ReadFull(reader, buf); err != nil {
			return nil, fmt.Errorf("git cat-file body for %s: %w", rel, err)
		}
		if _, err := reader.ReadByte(); err != nil {
			return nil, fmt.Errorf("git cat-file trailing newline for %s: %w", rel, err)
		}
		out[rel] = string(buf)
	}
	return out, nil
}
