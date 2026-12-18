// Design: docs/architecture/core-design.md -- le's native development gates
// Related: anchors.go -- the file bullets an older spec names, read beside these directories

package speccitation

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/ze-software/ze/internal/le/gitenv"
)

// SubsystemsHeading is the section under which a spec declares the
// directories its change lies in: one bullet per directory, the narrowest
// package or subtree that holds the change, with what changes there. It
// replaces Files to Modify and Files to Create in a spec written from the
// current template. An older spec keeps its file sections, and they are read
// as before. Every reader finds the section through IsSubsystemsHeading.
const SubsystemsHeading = "## Subsystems changed"

// IsSubsystemsHeading reports whether line opens the Subsystems changed
// section. The heading is compared as a line prefix, the way the file
// sections' headings (isSpecFilesHeading) and the spec's other required
// sections are, so the derivation, the subsystems check, the design digest
// and the carry all find the same section.
func IsSubsystemsHeading(line string) bool {
	return strings.HasPrefix(line, SubsystemsHeading)
}

// DeclaresSubsystems reports whether text carries a Subsystems changed
// section (IsSubsystemsHeading), whatever it holds. A spec without one is a
// legacy spec, which names its files instead.
func DeclaresSubsystems(text string) bool {
	for line := range strings.SplitSeq(text, "\n") {
		if IsSubsystemsHeading(line) {
			return true
		}
	}
	return false
}

// trackedQueryTimeout bounds the one git query that lists the tracked files
// under a spec's declared directories.
const trackedQueryTimeout = 30 * time.Second

// SubsystemSources is one directory a spec declares, the tracked source files
// under it, and the tracked markdown pages under it.
type SubsystemSources struct {
	Directory string
	// Files is empty when the checkout tracks no source file under
	// Directory: a directory the change creates, or one that holds none yet.
	Files []string
	// Pages are the tracked `.md` files under Directory: pages the spec
	// changes, as a page its Files to Modify names is one.
	Pages []string
}

// SubsystemBullet is one bullet of a spec's Subsystems changed section that
// holds a back-quoted span.
type SubsystemBullet struct {
	// Span is the bullet's first back-quoted span that holds more than
	// slashes, as the spec writes it, its blanks trimmed.
	Span string
	// Directory is Span in its canonical spelling (canonicalDirectory), the
	// spelling git ls-files prints a path in.
	Directory string
	// Paths are Span, then every later span of the bullet's path list that
	// holds a slash (declaredPaths): a second one is a directory the reader of
	// Directory leaves out.
	Paths []string
}

// SpecSubsystemBullets answers each bullet of text's Subsystems changed
// section that holds a back-quoted span, in the spec's order, repetitions
// included. A subsection ends the section, as it ends a file section, so a
// checklist written under it declares nothing. It reads text alone, never the
// checkout.
func SpecSubsystemBullets(text string) []SubsystemBullet {
	var bullets []SubsystemBullet
	inSection := false
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "## ") {
			inSection = IsSubsystemsHeading(line)
			continue
		}
		if strings.HasPrefix(line, "### ") {
			inSection = false
			continue
		}
		if !inSection {
			continue
		}
		span, after, declared := declaredSpan(line)
		if !declared {
			continue
		}
		bullets = append(bullets, SubsystemBullet{
			Span: span, Directory: canonicalDirectory(span), Paths: append([]string{span}, declaredPaths(after)...),
		})
	}
	return bullets
}

// SpecSubsystemDirs answers the directory each bullet of text's Subsystems
// changed section declares: the canonical spelling of the bullet's first
// back-quoted span (SpecSubsystemBullets), in the spec's order without
// repetition. It reads text alone, never the checkout.
func SpecSubsystemDirs(text string) []string {
	var directories []string
	for _, bullet := range SpecSubsystemBullets(text) {
		if !slices.Contains(directories, bullet.Directory) {
			directories = append(directories, bullet.Directory)
		}
	}
	return directories
}

// declaredSpan answers the first back-quoted span of a Subsystems changed
// bullet that holds more than slashes, its blanks trimmed, and the rest of the
// line after it. The span may follow prose (- The reactor: `internal/<x>`). A
// line that is no list item, or holds no such span, declares nothing. The
// loop consumes the line, so it ends.
func declaredSpan(line string) (span, after string, declared bool) {
	item := bulletStart.FindStringIndex(line)
	if item == nil {
		return "", "", false
	}
	rest := line[item[1]:]
	for {
		opened := strings.IndexByte(rest, '`')
		if opened < 0 {
			return "", "", false
		}
		closed := strings.IndexByte(rest[opened+1:], '`')
		if closed < 0 {
			return "", "", false
		}
		span := strings.TrimSpace(rest[opened+1 : opened+1+closed])
		rest = rest[opened+1+closed+1:]
		if strings.Trim(span, "/") != "" {
			return span, rest, true
		}
	}
}

// declaredPaths answers the spans of the path list that goes on after a
// bullet's declared span, in order, keeping only those that hold a slash and
// more than slashes: each is a second directory. The list ends where
// BulletPaths ends one, at a description separator or at a colon right after
// a span, and a span inside a parenthesis is skipped. A slashless span (- `x`,
// where `Peer` lives) names a symbol or a file, never a second directory. The
// loop consumes after, so it ends.
func declaredPaths(after string) []string {
	var paths []string
	depth := 0
	rest := after
	for {
		if depth == 0 && strings.HasPrefix(rest, descriptionColon) {
			return paths
		}
		opened := strings.IndexByte(rest, '`')
		if opened < 0 {
			return paths
		}
		var describing bool
		depth, describing = readProse(rest[:opened], depth)
		if describing {
			return paths
		}
		closed := strings.IndexByte(rest[opened+1:], '`')
		if closed < 0 {
			return paths
		}
		span := strings.TrimSpace(rest[opened+1 : opened+1+closed])
		rest = rest[opened+1+closed+1:]
		if depth != 0 {
			continue
		}
		if !strings.Contains(span, "/") {
			continue
		}
		if strings.Trim(span, "/") == "" {
			continue
		}
		paths = append(paths, span)
	}
}

// canonicalDirectory answers span as git ls-files prints a path: cleaned
// (path.Clean), so `./internal/<x>`, `internal/<x>/` and `internal/<y>/../<x>` all
// read `internal/<x>`. A spelling no cleaning makes a checkout path (absolute,
// climbing out, the root itself, holding a blank) is kept as cleaned, for
// SubsystemSpellingProblem to name.
func canonicalDirectory(span string) string {
	return path.Clean(span)
}

// SubsystemSpellingProblem answers why directory, a canonical declared
// directory, cannot name a directory of the checkout, or "": an absolute path,
// one that climbs out of the repository, the repository root itself, or one
// that holds a blank. Each would match no path git lists, so the derivation
// would owe nothing for it rather than fail.
func SubsystemSpellingProblem(directory string) string {
	if path.IsAbs(directory) {
		return "is an absolute path"
	}
	if directory == "." {
		return "names the repository root, which holds every subsystem"
	}
	if directory == ".." {
		return "climbs out of the repository"
	}
	if strings.HasPrefix(directory, "../") {
		return "climbs out of the repository"
	}
	if strings.ContainsFunc(directory, unicode.IsSpace) {
		return "holds a blank"
	}
	return ""
}

// SpecSubsystemSources answers each directory SpecSubsystemDirs reads from
// text with the source files and the pages git tracks under it in the
// checkout at root, in git's order. The files are those whose headers,
// anchors and doors the spec owes, the same files an older spec named one by
// one, and the pages are the pages it changes. A file another session has not
// added yet is not the spec's, so the index decides, never the working tree.
//
// A spec that declares no directory answers nothing and runs no git: a spec
// with file sections is derived from its text alone, as before. A query that
// fails is an error, never a directory with no file, because every caller owes
// a verdict on each page the answer would leave out. So is a directory no
// checkout path can be (SubsystemSpellingProblem), and one under which git
// tracks nothing and whose parent does not exist: a misspelling, which would
// owe no page. A directory the change creates under an existing one is no
// misspelling, and owes its doors.
func SpecSubsystemSources(root, text string) ([]SubsystemSources, error) {
	directories := SpecSubsystemDirs(text)
	if len(directories) == 0 {
		return nil, nil
	}
	for _, directory := range directories {
		if problem := SubsystemSpellingProblem(directory); problem != "" {
			return nil, fmt.Errorf("the declared subsystem `%s` %s, so it names no directory of the checkout; "+
				"fix: write it under %s as a path from the repository root, such as `internal/component/bgp/reactor`",
				directory, problem, SubsystemsHeading)
		}
	}
	tracked, err := trackedUnder(root, directories)
	if err != nil {
		return nil, err
	}
	sources := make([]SubsystemSources, 0, len(directories))
	for _, directory := range directories {
		entry := SubsystemSources{Directory: directory}
		holdsTracked := false
		for _, file := range tracked {
			if !underDirectory(file, directory) {
				continue
			}
			holdsTracked = true
			if isSourcePath(file) {
				entry.Files = append(entry.Files, file)
			}
			if strings.HasSuffix(file, ".md") {
				entry.Pages = append(entry.Pages, file)
			}
		}
		if !holdsTracked {
			if err := plannedDirectoryProblem(root, directory); err != nil {
				return nil, err
			}
		}
		sources = append(sources, entry)
	}
	return sources, nil
}

// plannedDirectoryProblem judges a declared directory under which git tracks
// nothing: a directory the change creates is allowed when its parent exists,
// and anything else is the misspelling of one that does, refused before it
// owes no page. A parent that cannot be looked at is an error too.
func plannedDirectoryProblem(root, directory string) error {
	parent := path.Dir(directory)
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(parent)))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("the declared subsystem `%s` holds no tracked file and its parent `%s` does not exist, "+
			"so it reads as a misspelling and would owe no page; "+
			"fix: correct its spelling under %s, or, for a new package, name it under a directory that exists",
			directory, parent, SubsystemsHeading)
	}
	if err != nil {
		return fmt.Errorf("look at the parent `%s` of the declared subsystem `%s`: %w", parent, directory, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("the declared subsystem `%s` holds no tracked file and its parent `%s` is a file, "+
			"so it names no directory of the checkout; fix: correct its spelling under %s",
			directory, parent, SubsystemsHeading)
	}
	return nil
}

// underDirectory reports whether file, a checkout-relative path, lies under
// directory, or is it.
func underDirectory(file, directory string) bool {
	if file == directory {
		return true
	}
	return strings.HasPrefix(file, directory+"/")
}

// trackedUnder answers every file the index of the checkout at root holds
// under directories, from one `git ls-files`. The paths are literal, so a
// glob character in a declared directory matches only itself.
func trackedUnder(root string, directories []string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), trackedQueryTimeout)
	defer cancel()
	args := append([]string{"--literal-pathspecs", "ls-files", "-z", "--"}, directories...)
	command := exec.CommandContext(ctx, "git", args...) //nolint:gosec // fixed binary; the directories are literal pathspecs after --
	command.Dir = root
	command.WaitDelay = time.Second
	command.Env = gitenv.ReadOnlyQuery(os.Environ())
	var stderr bytes.Buffer
	command.Stderr = &stderr
	out, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("list the tracked files under the declared subsystems %s: git ls-files failed: %w: %s; "+
			"fix: run the command from the git checkout that holds the spec",
			strings.Join(directories, ", "), err, strings.TrimSpace(stderr.String()))
	}
	var files []string
	for name := range strings.SplitSeq(string(out), "\x00") {
		if name != "" {
			files = append(files, name)
		}
	}
	return files, nil
}
