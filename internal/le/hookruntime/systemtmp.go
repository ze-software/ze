// Design: docs/architecture/core-design.md -- native Bash hook policy
// Related: bash.go -- bashSystemTmp, the guard that renders this judgment
// Related: readerline.go -- ctxReaderLine, the line judged by its words
package hookruntime

import (
	"os"
	"path/filepath"
	"strings"
)

// namesSystemTmp reports whether the call's command reaches the system
// temporary directory, by its words on a reader line (ctxReaderLine) and by
// its text otherwise. On a reader line every word the walk judged counts:
// arguments, loop lists, case words, assignment values, `[[` operands and
// redirection targets, while a here-document body and a here-string are data
// (AC-17). A reader line whose only non-reader feature is a file write
// (`cat > tmp/session/.../report.md <<'EOF'`) blanks its non-expanding
// here-document body first (withoutReaderData), so prose citing `/tmp` passes
// while redirection targets (`> /tmp/x`) and non-reader lines (`bash <<'EOF'`)
// stay refused. A word the shell expands is judged by its value and by its
// source with the quotes removed, because the value drops each expansion
// (`foo$D/tmp/x` reads `foo/tmp/x`, a literal parent) while the shell may
// expand it to nothing. The text pattern (systemTmp) takes `}` as a boundary
// before /tmp, because a braced parameter the shell expands to nothing
// (`${v}/tmp`) leaves /tmp itself (spec-agent-economy-6-shell-parser AC-35).
func namesSystemTmp(ctx context) bool {
	command := stringInput(ctx.input, "command")
	line, outside := ctxReaderLine(ctx)
	if outside != "" {
		scanned := withoutReaderData(command, ctx.commandParse(), commandIdentityPrefix(ctx))
		return systemTmp.MatchString(scanned)
	}
	homeElsewhere := homeOutsideSystemTmp()
	for _, word := range line.words {
		inHome := homeElsewhere && !strings.ContainsAny(word.source, "$`{")
		if systemTmpWord(word.value.text, inHome) {
			return true
		}
		if word.value.expands && systemTmpWord(withoutQuotes(word.source), inHome) {
			return true
		}
	}
	return false
}

// homeOutsideSystemTmp reports whether the home directory a `~/` names is one
// the hook can read that is neither `/`, where `~/tmp` is /tmp itself, nor
// under /tmp. The line cannot change it: an assignment to HOME makes a line no
// reader line (plainLowerName, readerAdmit).
func homeOutsideSystemTmp() bool {
	home, err := os.UserHomeDir()
	// refuse-by-default: guards namesSystemTmp -- false keeps `~/tmp` refused when the home directory cannot be read
	if err != nil {
		return false
	}
	if !filepath.IsAbs(home) {
		return false
	}
	home = filepath.Clean(home)
	if home == "/" {
		return false
	}
	return !strings.HasPrefix(home+"/", "/tmp/")
}

// systemTmpWord reports whether a word, quotes removed, can name the system
// temporary directory: the word itself, or a value after `=`, `:` or `,`, as
// in `--dir=/tmp/x` or `PATH=/bin:/tmp`, that is /tmp or starts with /tmp/,
// or that holds a /tmp directory under a parent the shell expands (`$D/tmp`,
// `${v}/tmp`, `*/tmp`, `~user/tmp`), which can expand to nothing or to `/`. A
// /tmp under a literal parent (`foo/tmp/x`, `./a/tmp`) is another directory,
// and so is one under the home directory (`~/tmp`) when inHome allows it
// (tmpUnderExpandedParent).
func systemTmpWord(word string, inHome bool) bool {
	for part := range strings.FieldsFuncSeq(word, func(r rune) bool { return r == '=' || r == ':' || r == ',' }) {
		if part == "/tmp" {
			return true
		}
		if strings.HasPrefix(part, "/tmp/") {
			return true
		}
		if tmpUnderExpandedParent(part, inHome) {
			return true
		}
	}
	return false
}

// tmpUnderExpandedParent reports whether a path holds a /tmp directory whose
// parent text holds a character the shell expands. Each /tmp the path holds
// is judged, so the loop is bounded by the path's length.
//
// A leading `~/` is no such character when inHome is set, which says that the
// home directory is elsewhere (homeOutsideSystemTmp) and that the word holds
// no `$`, backtick or brace, whose text could hide a `..`. A parent with a
// `..` component keeps the refusal, because `~/../../tmp` can be /tmp. So do
// `~user`, `~+` and `~-`: an account's home, the working directory and the
// previous one can each be `/`.
func tmpUnderExpandedParent(path string, inHome bool) bool {
	for offset := 0; offset < len(path); {
		at := strings.Index(path[offset:], "/tmp")
		if at < 0 {
			return false
		}
		end := offset + at + len("/tmp")
		if end == len(path) || path[end] == '/' {
			parent := path[:offset+at]
			if inHome && !worktreeClimbs(parent) {
				// The slash is added so that the `~` of `~/tmp`, whose
				// parent text is `~` alone, reads as a home head too.
				parent = strings.TrimPrefix(parent+"/", "~/")
			}
			if strings.ContainsAny(parent, "$`*?[~{") {
				return true
			}
		}
		offset = end
	}
	return false
}
