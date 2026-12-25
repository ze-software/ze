// Design: docs/features/ai-first.md -- explicit commit path and message contracts
package commit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const messageWidth = 72

// tagMaxLength bounds a commit tag, which becomes one path component of the
// message file and of the commit script. The pattern below is BUILT from it so
// the bound is declared once: a second copy inside the regexp literal is a
// disagreement with nothing to arbitrate it, and validateTag reports the two
// halves separately.
const tagMaxLength = 32

var tagPattern = regexp.MustCompile(
	`^[A-Za-z0-9][A-Za-z0-9._-]{0,` + strconv.Itoa(tagMaxLength-1) + `}$`)

var forbiddenGeneratedPaths = map[string]bool{
	"AGENTS.md": true,
	"CLAUDE.md": true,
}

// normalizePath validates one explicit repository path without changing its identity.
func normalizePath(root, raw string) (string, error) {
	if raw == "" {
		return "", errors.New("empty path is not allowed")
	}
	if strings.ContainsAny(raw, "\x00\t\r\n") || strings.Count(raw, "\n") != 0 {
		return "", fmt.Errorf("path contains a line break or control character and cannot be committed: %q", raw)
	}
	path := raw
	if filepath.IsAbs(path) {
		relative, err := filepath.Rel(root, filepath.Clean(path))
		if err != nil {
			return "", fmt.Errorf("path is outside repository: %s", raw)
		}
		path = relative
	}
	path = filepath.Clean(path)
	if path == "." {
		return "", errors.New("repository root is not an explicit file path")
	}
	if path == ".." || strings.HasPrefix(path, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path is outside repository: %s", raw)
	}
	path = filepath.ToSlash(path)
	if path == ".git" || strings.HasPrefix(path, ".git/") {
		return "", fmt.Errorf("git internals cannot be committed: %s", path)
	}
	return path, nil
}

func validateAddPath(root, path string) error {
	if forbiddenGeneratedPaths[path] {
		return fmt.Errorf("generated agent file must not be committed: %s", path)
	}
	// The index is consulted, which is check-ignore's default and the reason
	// --no-index is not passed. A TRACKED file matching an ignore pattern is not
	// ignored: git already carries it, so refusing its update commits nobody to
	// anything and only blocks the change. The published site tracks
	// assets/demos/ while ignoring new files under it, and every republish of a
	// cast was refused for a rule that no longer governs the file.
	ignored, err := gitExit(root, "check-ignore", "-q", "--", path)
	if err != nil {
		return fmt.Errorf("check ignored path %s: %w", path, err)
	}
	if ignored == 0 {
		return fmt.Errorf("ignored path must not be committed: %s", path)
	}
	// Git stores a symlink's target path even when the target does not exist.
	info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("path does not exist, use remove for tracked deletions: %s", path)
		}
		return fmt.Errorf("inspect path %s: %w", path, err)
	}
	if info.IsDir() {
		return fmt.Errorf("commit scripts require explicit files, not directories: %s", path)
	}
	return nil
}

// literalPathspecs makes git match each path it is given by its exact name.
const literalPathspecs = "--literal-pathspecs"

func validateRemovePath(root, path string) error {
	// The script removes the path with a literal `update-index --force-remove`,
	// which matches one index entry by its exact name. The check reads the
	// path the same way: --literal-pathspecs turns off glob matching, and the
	// answer must be exactly one entry equal to the argument. A pathspec read
	// would accept a directory or a glob that the script then matches nothing
	// with, and the commit would remove nothing, silently.
	listing, err := gitOutput(root, literalPathspecs, "ls-files", "-z", "--", path)
	if err != nil {
		return fmt.Errorf("check tracked removal %s: %w", path, err)
	}
	entries := strings.Split(strings.TrimSuffix(listing, "\x00"), "\x00")
	if listing == "" {
		if strings.ContainsAny(path, "*?[") {
			return fmt.Errorf("remove path is not tracked: %s (it is read literally, never as a glob; name each file)", path)
		}
		return fmt.Errorf("remove path is not tracked: %s", path)
	}
	if len(entries) == 1 && entries[0] == path {
		return nil
	}
	return fmt.Errorf("remove path %s is a directory holding %d tracked file(s); name each file, or list them with remove-list",
		path, len(entries))
}

// expandLists answers the paths named directly beside the paths every list file
// names, in that order.
func expandLists(named, lists []string) ([]string, error) {
	paths := append([]string{}, named...)
	for _, list := range lists {
		fromFile, err := readPathList(list)
		if err != nil {
			return nil, err
		}
		paths = append(paths, fromFile...)
	}
	return paths, nil
}

// readPathList reads one repository path per line, so a population too large to
// type stays explicit.
//
// A site republish names about 1400 files, and `file <path>` 1400 times is not
// an invocation anybody writes. This broadens nothing: every line is validated
// as its own explicit path, the generated script still spells each one, and the
// concurrency guard still names them all. What it does NOT do is name a
// directory, or read the population from git at run time, which would let a
// file appear between preparation and staging.
//
// The list is a filesystem path like any other shell argument, read from the
// working directory. A blank line and a `#` comment are skipped, so a generated
// list can carry a header.
func readPathList(name string) ([]string, error) {
	content, err := os.ReadFile(name) //nolint:gosec // the list is a path the caller named on the command line
	if err != nil {
		return nil, fmt.Errorf("read path list %s: %w", name, err)
	}
	paths := make([]string, 0)
	for line := range strings.SplitSeq(string(content), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		paths = append(paths, line)
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("path list names no file: %s", name)
	}
	return paths, nil
}

// bodyOf answers the body chunks a create line gives: the body keyword's
// chunks, or the text of the one body-file when given is set.
//
// A body typed inline is a shell word of the Bash call, so prose that names an
// environment-changing word (export, env, unset) or quotes a heavy command
// (go build ./...) is judged by the Bash hook as if it ran, and the commit
// cannot be prepared. Written to a file with the Write tool, the same prose is
// data. The file's text is one chunk: wrapBody wraps each of its lines and
// reads a blank line as a paragraph break, and the trailer refusal reads the
// lines it emits, exactly as for a body chunk. The file is read from the
// working directory, as a path list is.
func bodyOf(chunks []string, file string, given bool) ([]string, error) {
	if given {
		return bodyFromFile(chunks, file)
	}
	return chunks, nil
}

// bodyFromFile reads the body-file. A line that also gives body has no single
// body, and a file holding no text would commit an empty one the author meant
// to fill, so both are refused.
func bodyFromFile(chunks []string, file string) ([]string, error) {
	if len(chunks) != 0 {
		return nil, fmt.Errorf("%s and %s both give the commit body, so neither can be taken as the one meant: "+
			"put the whole body in %s and drop every %s keyword, or drop %s", keywordBody, keywordBodyFile,
			file, keywordBody, keywordBodyFile)
	}
	content, err := os.ReadFile(file) //nolint:gosec // the body file is a path the caller named on the command line
	if err != nil {
		return nil, fmt.Errorf("read body file %s: %w; write the body to that path with the Write tool, or drop %s",
			file, err, keywordBodyFile)
	}
	if strings.TrimSpace(string(content)) == "" {
		return nil, fmt.Errorf("body file %s holds no text: write the body into it, or drop %s for a commit with no body",
			file, keywordBodyFile)
	}
	return []string{string(content)}, nil
}

func gitExit(root string, args ...string) (int, error) {
	command := exec.CommandContext(context.Background(), "git", args...) // #nosec G204 -- executable and verbs are closed; paths are argv.
	command.Dir = root
	var complaint bytes.Buffer
	command.Stdout = &complaint
	command.Stderr = &complaint
	err := command.Run()
	if err == nil {
		return 0, nil
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return exit.ExitCode(), nil
	}
	return -1, err
}

func unique(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

// Message returns a commit message with a one-line 72-column subject, a body
// wrapped without breaking words (a single word longer than the line, such as
// a URL or a path, takes a line of its own), and the trailer lines after a
// blank line. Fixture approval records remain whole physical body lines so
// the approval reader can count them.
// A trailer is a record a script reads back, so it is never wrapped, and a
// subject or body line that starts with a declared trailer key is refused:
// the record is written by the one route declaredTrailers names, never by
// the author's prose.
func Message(subject string, body, trailers []string) (string, error) {
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return "", errors.New("subject is required")
	}
	if strings.ContainsAny(subject, "\r\n") {
		return "", errors.New("subject must be a single line")
	}
	if err := refuseHandWrittenTrailer(subject); err != nil {
		return "", err
	}
	if utf8.RuneCountInString(subject) > messageWidth {
		length := utf8.RuneCountInString(subject)
		over := length - messageWidth
		return "", fmt.Errorf("subject is %d characters, %d over the %d limit. Cut %d characters from: %s", length, over, messageWidth, over, subject)
	}
	wrapped, err := wrapBody(body)
	if err != nil {
		return "", err
	}
	message := subject + "\n"
	if wrapped != "" {
		message += "\n" + wrapped + "\n"
	}
	if len(trailers) != 0 {
		message += "\n" + strings.Join(trailers, "\n") + "\n"
	}
	return message, nil
}

// wrapBody wraps each body line at messageWidth, keeping the line's indent on
// every line it emits and never breaking a word. A word that cannot fit even
// alone with its indent (a URL, a path, a hash) is accepted, not refused: it
// starts its own emitted line, and the next word starts the line after it.
// Fixture approval records remain whole for their reader. Otherwise only a
// single word is exempt, so an ordinary line of several words still wraps.
func wrapBody(chunks []string) (string, error) {
	lines := make([]string, 0)
	for _, chunk := range chunks {
		if chunk == "" {
			lines = append(lines, "")
			continue
		}
		for raw := range strings.SplitSeq(chunk, "\n") {
			line := strings.TrimRight(raw, " \t")
			if strings.TrimSpace(line) == "" {
				lines = append(lines, "")
				continue
			}
			if strings.HasPrefix(line, testJudgeLine) {
				lines = append(lines, line)
				continue
			}
			indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			current := indent
			for word := range strings.FieldsSeq(line) {
				// The first word of an emitted line is taken whatever its
				// width, so an over-long word never flushes an indent-only
				// line above itself.
				if current == indent {
					current += word
					continue
				}
				if utf8.RuneCountInString(current+" "+word) <= messageWidth {
					current += " " + word
					continue
				}
				lines = append(lines, current)
				current = indent + word
			}
			lines = append(lines, current)
		}
	}
	for len(lines) != 0 && lines[0] == "" {
		lines = lines[1:]
	}
	for len(lines) != 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	// The refusal reads the lines the commit will carry, after the wrap: a
	// key that sits past the wrap column of an input line lands at the start
	// of the emitted line, where rfc.TrailerLanded would read it as the record.
	for _, line := range lines {
		if err := refuseHandWrittenTrailer(line); err != nil {
			return "", err
		}
	}
	return strings.Join(lines, "\n"), nil
}

// refuseHandWrittenTrailer refuses one message line that starts with a
// declared trailer key (declaredTrailers). The key inside a line is prose; at
// its start it is a record the derivation reads back, which only the route
// the table names puts in a commit.
func refuseHandWrittenTrailer(line string) error {
	trimmed := strings.TrimSpace(line)
	for _, declared := range declaredTrailers {
		key := strings.TrimSpace(declared.Key)
		if !strings.HasPrefix(trimmed, key) {
			continue
		}
		return fmt.Errorf("the line %q starts with %s: that trailer is written by %s alone, never by hand",
			trimmed, key, declared.WrittenBy)
	}
	return nil
}
