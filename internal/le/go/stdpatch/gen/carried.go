// Design: docs/contributing/patching-the-standard-library.md -- a GOROOT that already carries every patch
// Overview: stdpatch.go -- the generator and the activation
// Related: tree.go -- the build this check comes before
// Related: stamp.go -- the readers of a patch's stamp and file names

package gen

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// hunk is one change of a patch, as the two runs of whole lines `git apply`
// works with.
type hunk struct {
	// path is the GOROOT-relative file the hunk changes or creates.
	path string
	// before is the context and removed lines: what an unpatched file holds.
	// It is empty when the hunk creates the file.
	before []byte
	// after is the context and added lines: what the patched file holds.
	after []byte
}

// carriesPatches answers whether the toolchain's GOROOT already holds what
// every patch produces, so that no tree is needed. targets is what targetFiles
// read; the only other files read are the ones the patches add, because this
// runs at every le start, over a slow share in a QEMU guest.
//
// It judges the text itself and starts no git: Ze's guest image has none.
// true is answered only when every hunk of every patch is found. A patch
// patchHunks cannot judge answers false, and the build then puts it to
// `git apply`. A file that is there and cannot be read is an error.
//
// It sees the lines the hunks name, context included, and nothing else of a
// patched file, as `git apply` does: which upstream text surrounds them is
// what the review stamp vouches for.
func (b builder) carriesPatches(targets map[string][]byte) (bool, error) {
	files := maps.Clone(targets)
	for _, patch := range b.patches {
		for _, path := range AddedFiles(patch) {
			body, err := os.ReadFile(filepath.Join(b.toolchain.GOROOT, filepath.FromSlash(path)))
			if errors.Is(err, fs.ErrNotExist) {
				return false, nil
			}
			if err != nil {
				return false, fmt.Errorf("stdpatch: %s adds %s, and the file the %s GOROOT %s holds there cannot be read, so whether that GOROOT is already patched is unknown: %w\n"+
					"make the file readable, or remove it, then run: %s",
					patch.Path, path, b.toolchain.Version, b.toolchain.GOROOT, err, repairCommand)
			}
			files[path] = body
		}
	}
	for _, patch := range b.patches {
		hunks, judged := patchHunks(patch.Body)
		if !judged {
			return false, nil
		}
		for _, change := range hunks {
			if !change.appliedTo(files[change.path]) {
				return false, nil
			}
		}
	}
	return true, nil
}

// appliedTo answers whether body shows the hunk applied. The line numbers of
// the hunk are not compared, because `git apply` places a hunk wherever its
// context is, and the shipped crypto/tls hunk lands some lines away from the
// ones it names.
func (h hunk) appliedTo(body []byte) bool {
	if len(h.before) == 0 {
		return bytes.Equal(body, h.after)
	}
	if bytes.Contains(h.before, h.after) {
		// The hunk only removes lines, and an unpatched file holds the result
		// too, so finding it proves nothing.
		return false
	}
	if !bytes.Contains(h.after, h.before) && holdsLines(body, h.before) {
		// The unpatched text is still there: the patched text found elsewhere
		// would be a twin of the place the patch changes.
		return false
	}
	return holdsLines(body, h.after)
}

// holdsLines answers whether body holds lines, a run of whole lines, starting
// at the beginning of a line.
func holdsLines(body, lines []byte) bool {
	return bytes.HasPrefix(body, lines) || bytes.Contains(body, append([]byte("\n"), lines...))
}

// patchHunks answers every hunk of a patch. judged is false when the patch
// holds anything its hunks do not show in full: a file mode, a rename, a
// deletion, an empty or binary file, a last line with no newline, a hunk whose
// line counts are wrong, or no hunk at all.
func patchHunks(body []byte) (hunks []hunk, judged bool) {
	lines := bytes.SplitAfter(body, []byte("\n"))
	path := ""
	inDiff := false   // past the leading text
	hunkOwed := false // the current file has shown no hunk yet
	for next := 0; next < len(lines); {
		header := strings.TrimRight(string(lines[next]), "\r\n")
		next++
		added, namesResult := strings.CutPrefix(header, "+++ b/")
		switch {
		case strings.HasPrefix(header, "diff --git "):
			if hunkOwed {
				return nil, false
			}
			inDiff, hunkOwed, path = true, true, ""
		case strings.HasPrefix(header, "--- a/"), header == "--- /dev/null":
			inDiff, path = true, ""
		case !inDiff:
			// Leading text, which `git apply` skips.
		case namesResult:
			path = added
		case strings.HasPrefix(header, "@@ ") && path != "":
			change, used, whole := readHunk(header, lines[next:])
			if !whole {
				return nil, false
			}
			change.path = path
			hunks = append(hunks, change)
			next += used
			hunkOwed = false
		case header == "", header == "new file mode 100644", strings.HasPrefix(header, "index "):
			// Nothing here that the hunks do not show.
		default:
			return nil, false
		}
	}
	return hunks, len(hunks) > 0 && !hunkOwed
}

// readHunk reads the hunk header announces from the lines after it, and
// answers how many of them it used. whole is false when the lines do not add
// up to the header's counts. The counts bound the hunk, because a removed line
// can look like the header of the next file.
func readHunk(header string, lines [][]byte) (change hunk, used int, whole bool) {
	fields := strings.Fields(header)
	if len(fields) < 4 {
		return hunk{}, 0, false
	}
	before, beforeRead := lineCount(fields[1], "-")
	if !beforeRead {
		return hunk{}, 0, false
	}
	after, afterRead := lineCount(fields[2], "+")
	if !afterRead {
		return hunk{}, 0, false
	}
	for before > 0 || after > 0 {
		if used == len(lines) {
			return hunk{}, 0, false
		}
		line := lines[used]
		used++
		switch {
		case bytes.HasPrefix(line, []byte("+")):
			change.after = append(change.after, line[1:]...)
			after--
		case bytes.HasPrefix(line, []byte("-")):
			change.before = append(change.before, line[1:]...)
			before--
		case bytes.HasPrefix(line, []byte(" ")), bytes.Equal(line, []byte("\n")):
			// An empty context line may have lost its leading space.
			text := bytes.TrimPrefix(line, []byte(" "))
			change.before = append(change.before, text...)
			change.after = append(change.after, text...)
			before--
			after--
		default:
			return hunk{}, 0, false
		}
	}
	return change, used, before == 0 && after == 0
}

// lineCount reads the count of one side of a hunk header: 6 in "-600,6", and 1
// in "-600", which leaves it out.
func lineCount(span, sign string) (count int, read bool) {
	numbers, signed := strings.CutPrefix(span, sign)
	if !signed {
		return 0, false
	}
	count = 1 // the format leaves out a count of one
	if _, text, given := strings.Cut(numbers, ","); given {
		value, err := strconv.Atoi(text)
		if err != nil {
			return 0, false
		}
		count = value
	}
	return count, true
}
