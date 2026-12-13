// Design: docs/architecture/core-design.md -- durable design references in Go headers
// Overview: checks.go -- the unconditional checks this gate runs
//
// designrefs.go ports the `--design-only` half of check_doc_links.py. Git owns
// the tracked-file population; all reference parsing and judging stays in Go.

package docwiring

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/textbuf"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

const (
	designRefTimeout   = 10 * time.Minute
	designHeaderPrefix = "// Design:"
)

type brokenDesignRef struct {
	where  string
	target string
}

type designTarget struct {
	line   int
	target string
}

// designReferenceFindings answers the broken durable-document references in
// producer order. An unreadable tracked file or an unusable Git population is
// an error because either would make the scan incomplete.
func designReferenceFindings(root string) ([]string, error) {
	files, err := trackedGoFiles(root)
	if err != nil {
		return nil, err
	}

	broken := make([]brokenDesignRef, 0)
	var tb textbuf.Buffer
	for _, rel := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		targets, err := readDesignTargets(path)
		if err != nil {
			if os.IsNotExist(err) {
				_, stateErr := os.Lstat(path) //nolint:gosec // tracked path under the named checkout
				if os.IsNotExist(stateErr) {
					continue
				}
				if stateErr != nil {
					return nil, fmt.Errorf("inspecting %s after a read failure: %w", rel, stateErr)
				}
			}
			return nil, fmt.Errorf("reading %s: %w", rel, err)
		}
		for _, item := range targets {
			where := tb.Reset().Str(rel).Byte(':').Int(int64(item.line)).String()
			if item.target == "" {
				broken = append(broken, brokenDesignRef{
					where: tb.Reset().Str(where).Str(": empty Design reference").String(),
				})
				continue
			}
			target := item.target
			resolved := target
			if !strings.Contains(target, "/") {
				exists, err := designPathResolves(root, target)
				if err != nil {
					return nil, fmt.Errorf("resolving %s from %s: %w", target, rel, err)
				}
				if !exists {
					resolved = filepath.ToSlash(filepath.Join(filepath.Dir(rel), target))
				}
			}

			if isTestSpecTarget(rel, resolved) {
				broken = append(broken, brokenDesignRef{
					where: tb.Reset().Str(where).
						Str(": a test must cite a durable document, never a spec deleted at closure ").
						Str("(ai/rules/planning.md)").String(),
					target: resolved,
				})
				continue
			}
			exists, err := designPathResolves(root, resolved)
			if err != nil {
				return nil, fmt.Errorf("resolving %s from %s: %w", resolved, rel, err)
			}
			if !exists {
				broken = append(broken, brokenDesignRef{
					where:  tb.Reset().Str(where).Str(": broken Design reference").String(),
					target: resolved,
				})
			}
		}
	}

	ignored, err := ignoredDesignTargets(root, broken)
	if err != nil {
		return nil, err
	}
	findings := make([]string, 0, len(broken))
	for _, one := range broken {
		if one.target == "" {
			findings = append(findings, one.where)
			continue
		}
		if ignored[strings.TrimSuffix(one.target, "/")] {
			continue
		}
		if ignored[one.target] {
			continue
		}
		findings = append(findings, tb.Reset().Str(one.where).Str(": ").Str(one.target).String())
	}
	return findings, nil
}

func isTestSpecTarget(rel, resolved string) bool {
	if !strings.HasSuffix(rel, "_test.go") {
		return false
	}
	if specpath.IsSpec(resolved) {
		return true
	}
	if strings.HasSuffix(resolved, ".md") {
		return false
	}
	return specpath.IsSpec(resolved + ".md")
}

// trackedGoFiles asks Git for the same source population as the producer. Git
// is the operation's subject here, not a repository-owned implementation.
func trackedGoFiles(root string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), designRefTimeout)
	defer cancel()

	// #nosec G204 -- Git and its tracked-Go-files query are fixed; root only selects the checkout.
	cmd := exec.CommandContext(ctx, "git", "-C", root, "ls-files", "-z", "--",
		"internal/", "cmd/", "pkg/", "*.go")
	out, err := cmd.CombinedOutput()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("listing tracked Go files: %w", ctx.Err())
		}
		return nil, fmt.Errorf("listing tracked Go files: %w: %s", err, strings.TrimSpace(string(out)))
	}

	files := make([]string, 0, bytes.Count(out, []byte{0}))
	for token := range bytes.SplitSeq(out, []byte{0}) {
		if len(token) == 0 {
			continue
		}
		if !bytes.HasSuffix(token, []byte(".go")) {
			continue
		}
		files = append(files, filepath.ToSlash(string(token)))
	}
	slices.Sort(files)
	return files, nil
}

// readDesignTargets reads every `// Design:` line in the leading comment block
// before `package` (or the first non-comment, non-blank line), skipping
// generated files whose first line carries "Code generated".
func readDesignTargets(path string) ([]designTarget, error) {
	file, err := os.Open(path) //nolint:gosec // tracked path under the named checkout
	if err != nil {
		return nil, err
	}
	defer file.Close() //nolint:errcheck // read-only; header read below reports any read failure

	buffered := bufio.NewReader(file)
	var out []designTarget
	lineNo := 0
	for {
		line, readErr := buffered.ReadString('\n')
		if line != "" {
			lineNo++
			if lineNo == 1 && strings.Contains(line, "Code generated") {
				return nil, nil
			}
			stripped := strings.TrimRight(line, "\r\n")
			if !isLeadingHeaderLine(stripped) {
				break
			}
			if rest, ok := strings.CutPrefix(stripped, designHeaderPrefix); ok {
				out = append(out, parseDesignLineTargets(lineNo, rest)...)
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
	}
	return out, nil
}

func isLeadingHeaderLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return true
	}
	return strings.HasPrefix(trimmed, "//")
}

// parseDesignLineTargets extracts every target named on one `// Design:` line.
// Explicit `(none...)` exemptions yield no targets; bare/empty lines yield one
// empty-target entry so the caller reports `<rel>:<line>: empty Design reference`.
func parseDesignLineTargets(lineNo int, rest string) []designTarget {
	trimmed := strings.TrimSpace(rest)
	if trimmed == "" {
		return []designTarget{{line: lineNo}}
	}
	if strings.HasPrefix(trimmed, "(") {
		return nil
	}
	head := cutBeforeDesignSeparator(trimmed)
	if head == "" {
		return []designTarget{{line: lineNo}}
	}
	var out []designTarget
	idx := 0
	for segment := range strings.SplitSeq(head, ",") {
		fields := strings.Fields(strings.TrimSpace(segment))
		if len(fields) == 0 {
			idx++
			continue
		}
		token := strings.Trim(fields[0], "`(),.;:")
		if idx == 0 {
			if token != "" {
				out = append(out, designTarget{line: lineNo, target: token})
			}
			idx++
			continue
		}
		if isCommaDesignTarget(fields, token) {
			out = append(out, designTarget{line: lineNo, target: token})
		}
		idx++
	}
	if len(out) == 0 {
		return []designTarget{{line: lineNo}}
	}
	return out
}

// cutBeforeDesignSeparator returns the substring of text preceding the first
// standalone separator word (`--`, `—`, or `-`).
func cutBeforeDesignSeparator(text string) string {
	i := 0
	for i < len(text) {
		for i < len(text) {
			r, size := utf8.DecodeRuneInString(text[i:])
			if !unicode.IsSpace(r) {
				break
			}
			i += size
		}
		start := i
		for i < len(text) {
			r, size := utf8.DecodeRuneInString(text[i:])
			if unicode.IsSpace(r) {
				break
			}
			i += size
		}
		word := text[start:i]
		switch word {
		case "--", "—", "-":
			return strings.TrimSpace(text[:start])
		}
	}
	return strings.TrimSpace(text)
}

func isCommaDesignTarget(fields []string, token string) bool {
	if token == "" {
		return false
	}
	if len(fields) == 1 {
		return true
	}
	if strings.HasSuffix(token, ".md") {
		return true
	}
	return strings.Contains(token, "/")
}

func designPathResolves(root, rel string) (bool, error) {
	path := filepath.Join(root, filepath.FromSlash(strings.TrimSuffix(rel, "/")))
	if strings.ContainsAny(rel, "*?[") {
		matches, err := filepath.Glob(path)
		if err != nil {
			return false, err
		}
		return len(matches) > 0, nil
	}
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func ignoredDesignTargets(root string, broken []brokenDesignRef) (map[string]bool, error) {
	ignored := make(map[string]bool)
	if len(broken) == 0 {
		return ignored, nil
	}

	var input textbuf.Buffer
	for _, one := range broken {
		if one.target == "" {
			continue
		}
		input.Str(one.target).Byte('\n')
	}
	if input.Len() == 0 {
		return ignored, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", root, "check-ignore", "--stdin") //nolint:gosec // fixed Git query over judged paths
	cmd.Stdin = strings.NewReader(input.Slice())
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, fmt.Errorf("checking ignored design targets: %w", ctx.Err())
			}
			return nil, fmt.Errorf("checking ignored design targets: %w", err)
		}
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		if line != "" {
			ignored[line] = true
		}
	}
	return ignored, nil
}
