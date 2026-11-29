// Design: docs/architecture/core-design.md -- le's native development gates
// Related: anchors.go -- the file bullets an older spec names, read beside these directories

package speccitation

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/gitenv"
)

// SubsystemsHeading is the section under which a spec declares the
// directories its change lies in: one bullet per directory, the narrowest
// package or subtree that holds the change, with what changes there. It
// replaces Files to Modify and Files to Create in a spec written from the
// current template. An older spec keeps its file sections, and they are read
// as before. The heading is compared as a line prefix, the way the file
// sections' headings are.
const SubsystemsHeading = "## Subsystems changed"

// trackedQueryTimeout bounds the one git query that lists the tracked files
// under a spec's declared directories.
const trackedQueryTimeout = 30 * time.Second

// SubsystemSources is one directory a spec declares and the tracked source
// files under it.
type SubsystemSources struct {
	Directory string
	// Files is empty when the checkout tracks no source file under
	// Directory: a directory the change creates, or one that holds none yet.
	Files []string
}

// SpecSubsystemDirs answers the directory each bullet of text's Subsystems
// changed section declares: the bullet's first back-quoted span, a path from
// the repository root with any trailing slash removed, in the spec's order
// without repetition. A subsection ends the section, as it ends a file
// section, so a checklist written under it declares nothing. It reads text
// alone, never the checkout.
func SpecSubsystemDirs(text string) []string {
	var directories []string
	inSection := false
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "## ") {
			inSection = strings.HasPrefix(line, SubsystemsHeading)
			continue
		}
		if strings.HasPrefix(line, "### ") {
			inSection = false
			continue
		}
		if !inSection {
			continue
		}
		directory, declared := declaredDirectory(line)
		if !declared {
			continue
		}
		if !slices.Contains(directories, directory) {
			directories = append(directories, directory)
		}
	}
	return directories
}

// declaredDirectory answers the directory a Subsystems changed bullet
// declares: its first back-quoted span that holds more than slashes, with the
// trailing slashes removed. A line that is no list item, or holds no such
// span, declares nothing. The loop consumes the line, so it ends.
func declaredDirectory(line string) (string, bool) {
	item := bulletStart.FindStringIndex(line)
	if item == nil {
		return "", false
	}
	rest := line[item[1]:]
	for {
		opened := strings.IndexByte(rest, '`')
		if opened < 0 {
			return "", false
		}
		closed := strings.IndexByte(rest[opened+1:], '`')
		if closed < 0 {
			return "", false
		}
		directory := strings.TrimRight(strings.TrimSpace(rest[opened+1:opened+1+closed]), "/")
		rest = rest[opened+1+closed+1:]
		if directory != "" {
			return directory, true
		}
	}
}

// SpecSubsystemSources answers each directory SpecSubsystemDirs reads from
// text with the source files git tracks under it in the checkout at root, in
// git's order. These are the files whose headers, anchors and doors the spec
// owes, the same files an older spec named one by one. A file another session
// has not added yet is not the spec's, so the index decides, never the
// working tree.
//
// A spec that declares no directory answers nothing and runs no git: a spec
// with file sections is derived from its text alone, as before. A query that
// fails is an error, never a directory with no file, because every caller owes
// a verdict on each page the answer would leave out.
func SpecSubsystemSources(root, text string) ([]SubsystemSources, error) {
	directories := SpecSubsystemDirs(text)
	if len(directories) == 0 {
		return nil, nil
	}
	tracked, err := trackedUnder(root, directories)
	if err != nil {
		return nil, err
	}
	sources := make([]SubsystemSources, 0, len(directories))
	for _, directory := range directories {
		entry := SubsystemSources{Directory: directory}
		for _, file := range tracked {
			if !underDirectory(file, directory) {
				continue
			}
			if isSourcePath(file) {
				entry.Files = append(entry.Files, file)
			}
		}
		sources = append(sources, entry)
	}
	return sources, nil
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
