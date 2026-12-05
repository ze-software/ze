// Design: docs/contributing/running-commands.md -- the Bash guard over plan/ and ai/rules/
// Related: bash.go -- governedShellWrite, the routes a rewritten redirection reaches
// Related: bash_governed_taint.go -- the cd and variable routes, and the unparsed-line sinks
package hookruntime

import (
	"cmp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// governedLineWrite reports whether a Bash line writes into a governed tree.
//
// governedShellWrite reads the line as typed, with `>` and `>>` as its only
// redirect operators. The other output operators (the clobber `>|`, `>>|`,
// `&>|`, `&>>|`, and `>&` onto a file) are read from the line's syntax tree
// when the hook trusts it (governedPlainRedirects), so a quoted pattern that
// holds one (`grep -rnE '=>|plan/' docs`, `cd plan && grep -E 'a>|b' .`) is
// no redirection; and from its text (governedUnparsedWrite) when the line
// does not parse, or parses into a tree that names fewer commands than bash
// runs (treeMisreadsLine): a comment that ends in a backslash starts a
// here-document body a line late, and a `$` before a backslash-newline hides
// a substitution, so a redirection bash runs has no node in the tree.
// The line as typed is judged first, so a line the `>` and `>>` routes
// refuse is refused whatever the other routes find. Every route judges the
// line also with the backslash-newlines bash joins removed
// (governedTextWrite), so an operator or a target split by one is read.
func governedLineWrite(root, command string, parse commandParse) bool {
	if governedTextWrite(root, command, governedShellWrite) {
		return true
	}
	if !parse.parsed() {
		return governedTextWrite(root, command, governedUnparsedWrite)
	}
	if treeMisreadsLine(command, parse) != "" {
		return governedTextWrite(root, command, governedUnparsedWrite)
	}
	plain, placed := governedPlainRedirects(command, parse)
	if !placed {
		return governedTextWrite(root, command, governedUnparsedWrite)
	}
	return governedTextWrite(root, plain, governedShellWrite)
}

// governedTextWrite reports whether judge refuses a line read two ways: as
// typed (governedText), HEAD's reading, and with every backslash-newline bash
// joins removed (withoutLineContinuations), so `>|\` then a newline then
// ` plan/a.md` reads as `>| plan/a.md`. The joined text is read after the
// tree's offsets were used (governedPlainRedirects rewrites the raw line), so
// they are unaffected. Either reading refusing refuses the line, so the join
// only adds refusals: a newline it removes can no longer end a statement in
// the text, but the typed text is still judged.
func governedTextWrite(root, command string, judge func(string) bool) bool {
	if judge(governedText(root, command)) {
		return true
	}
	joined := withoutLineContinuations(command)
	if joined == command {
		return false
	}
	return judge(governedText(root, joined))
}

// governedText is the command as the text routes read it: the checkout root
// dropped from absolute paths (rootRelative) and the tree names inside a
// nested path hidden (withoutNestedTreeNames).
func governedText(root, command string) string {
	return withoutNestedTreeNames(rootRelative(root, command))
}

// withoutLineContinuations answers text with every backslash-newline bash
// removes before it reads the line: a newline after an odd run of
// backslashes, whose last backslash escapes it. After an even run the
// backslashes escape each other and the newline ends the line, so it stays.
// Quoting is not read: inside single quotes or a quoted here-document body
// bash keeps the pair, and joining it there only gives the routes more text
// to match, the refusing side.
func withoutLineContinuations(text string) string {
	if !strings.Contains(text, "\\\n") {
		return text
	}
	joined := make([]byte, 0, len(text))
	backslashes := 0
	for index := range len(text) {
		character := text[index]
		if character == '\n' {
			if backslashes%2 == 1 {
				// Drop the escaping backslash already copied, and the newline.
				joined = joined[:len(joined)-1]
				backslashes = 0
				continue
			}
		}
		if character == '\\' {
			backslashes++
		} else {
			backslashes = 0
		}
		joined = append(joined, character)
	}
	return string(joined)
}

// governedUnparsedWrite reports a clobber or duplicate redirect into a
// governed tree read from the text of a line the hook holds no trusted tree
// for (it does not parse, or treeMisreadsLine names it), so no tree says
// where its redirections stand: a literal target (governedClobber,
// governedDuplicate), and a target reached through a cd or a variable
// (governedUnparsedTaintWrite). A quoted pattern that holds such an operator
// matches here too, and the line is refused; `ZE_ADMIT_GOVERNED_WRITE` lands
// it.
func governedUnparsedWrite(command string) bool {
	if governedClobber.MatchString(command) {
		return true
	}
	if governedDuplicate.MatchString(command) {
		return true
	}
	return governedUnparsedTaintWrite(command)
}

// governedPlainRedirects answers the line with the operator of every output
// redirection of its tree written as `>`, so governedShellWrite judges each
// target word as it judges a `>` target: a literal governed path
// (governedRedirect), a relative path after a cd into a governed tree
// (governedCdWrite), and a variable bound to a governed path (variableWrite).
// Every operator that is not an input counts as a write, one the parser adds
// later included, as zshForcedOverwrite counts them. A `>&` whose target is a
// descriptor or a close (duplicatesDescriptor) writes no file and keeps its
// operator. A redirection inside a substitution or an unquoted here-document
// body is in the tree and rewritten too; a string another shell runs
// (`bash -c '...'`, a quoted here-document body) is one word, judged by the
// `>` and `>>` routes alone.
//
// It answers false when an operator does not stand at its offset in the line,
// so the caller reads the line's text instead (governedUnparsedWrite).
func governedPlainRedirects(command string, parse commandParse) (string, bool) {
	inputs := []syntax.RedirOperator{syntax.RdrIn, syntax.DplIn, syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc}
	var writes []*syntax.Redirect
	syntax.Walk(parse.file, func(node syntax.Node) bool {
		redirect, isRedirect := node.(*syntax.Redirect)
		if !isRedirect {
			return true
		}
		if slices.Contains(inputs, redirect.Op) {
			return true
		}
		if redirect.Op == syntax.DplOut && duplicatesDescriptor(redirect.Word) {
			return true
		}
		writes = append(writes, redirect)
		return true
	})
	// Rewrite from the last operator back, so each offset still holds.
	slices.SortFunc(writes, func(a, b *syntax.Redirect) int {
		return cmp.Compare(b.OpPos.Offset(), a.OpPos.Offset())
	})
	plain := command
	for _, redirect := range writes {
		operator := redirect.Op.String()
		start := redirect.OpPos.Offset()
		end := start + uint(len(operator))
		if end > uint(len(plain)) {
			return "", false
		}
		if plain[start:end] != operator {
			return "", false
		}
		plain = plain[:start] + ">" + plain[end:]
	}
	return plain, true
}

// duplicatesDescriptor reports whether the target word of a `>&` is a
// descriptor or a close: text that expands nothing and reads as digits alone
// (`2>&1`, `2>&"1"`) or as `-` alone (`>&-`). Any other word, one that
// expands included, is a file the shell may write (`>& x.md`, `>&1x.md`,
// `>& "$d"/x.md`), so the answer for a word it cannot read is false.
func duplicatesDescriptor(word *syntax.Word) bool {
	if word == nil {
		return false
	}
	var target strings.Builder
	for _, part := range word.Parts {
		switch part := part.(type) {
		case *syntax.Lit:
			target.WriteString(part.Value)
		case *syntax.SglQuoted:
			if part.Dollar {
				return false
			}
			target.WriteString(part.Value)
		case *syntax.DblQuoted:
			if part.Dollar {
				return false
			}
			for _, inner := range part.Parts {
				literal, isLiteral := inner.(*syntax.Lit)
				if !isLiteral {
					return false
				}
				target.WriteString(literal.Value)
			}
		default:
			return false
		}
	}
	value := target.String()
	if value == "-" {
		return true
	}
	if value == "" {
		return false
	}
	return strings.Trim(value, "0123456789") == ""
}
