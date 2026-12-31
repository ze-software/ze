// Design: docs/contributing/running-commands.md -- owner authorization requires a terminal
// Related: bash.go -- the Bash guards this pair sits beside
// Related: readerline.go -- judgeReaderWalk and readerAdmit, the reader-line judgment the Bash guard asks
// Related: worktreecopy.go -- worktreeLineStart, the directory a line starts in
package hookruntime

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// ownerRecordsDir is the directory of Thomas's design approvals, his away
// record and the judge's verdicts, written only by `./le spec design`, and of
// the receipts of his RFC scope records, written only by `./le rfc scope`.
const ownerRecordsDir = "tmp/spec-design"

// ownerRecordPath matches a slash path that lies in the records directory of
// any checkout: the directory itself, or a path below it.
var ownerRecordPath = regexp.MustCompile(`(^|/)` + regexp.QuoteMeta(ownerRecordsDir) + `(/|$)`)

// ownerRecordWord matches a command that names the records directory: the
// directory name, starting a word or after a slash, and not followed by a
// character a longer name would carry. `./le spec design` names no path
// under it, and a spec named spec-design-* never carries tmp/ before it.
var ownerRecordWord = regexp.MustCompile(`(^|[^A-Za-z0-9_.-])` + regexp.QuoteMeta(ownerRecordsDir) + `($|[^A-Za-z0-9_.-])`)

// ownerRecordTools are the tools that write the file their path names.
var ownerRecordTools = []string{toolWrite, toolEdit, toolMultiEdit, "NotebookEdit"}

// ze point: none -- the rule that only Thomas's terminal records an owner authorization lives in ai/META-DECISIONS.md, "Test changes", outside the rule corpus
// writeOwnerRecord refuses a Write, Edit, MultiEdit or NotebookEdit whose path
// lies under tmp/spec-design/, where only `./le spec design` and `./le rfc
// scope` write Thomas's decisions (spec-design-needs-owner-approval, AC-34). The path is judged in every checkout, a worktree's included,
// because each one's records admit its own claims.
func writeOwnerRecord(ctx context) *verdict {
	if !oneOf(ctx.tool, ownerRecordTools...) {
		return nil
	}
	if !ownerRecordPath.MatchString(filepath.ToSlash(absolutePath(ctx))) {
		return nil
	}
	rel := relativePath(ctx)
	return ownerRecordBlockVerdict("the "+ctx.tool+" of "+rel, "tool path "+ownerRecordSnippet(rel)+" matches tmp/spec-design/ (ownerRecordPath)")
}

// ze point: none -- the rule that only Thomas's terminal records an owner authorization lives in ai/META-DECISIONS.md, "Test changes", outside the rule corpus
// bashOwnerRecord refuses a Bash line that names tmp/spec-design/ and can
// write there (AC-34). A line that names the directory passes only when every
// command on it is one that cannot write there: the agent's own identity line
// (afterIdentityLine), a reader the reader-line walk admits, `./le commit
// create`, and a plain le call (ownerRecordAdmission). Its redirections may
// write a file, each to a target typed literally that lies outside the
// directory, and only on a line that runs no cd, since a cd carries a relative
// target anywhere (ownerRecordWrite).
//
// So `ls tmp/spec-design/judged/ 2>&1 | head` after an agent's identity line,
// `ls tmp/spec-design && ./le spec design pending`, and a here-document note
// that mentions the directory pass. Any other command on such a line is
// refused, whatever it is handed and wherever it stands: `rm -rf "$_"` after
// an `ls` of the directory, a `read` whose variable a writer later expands, a
// function or `hash -p` that gives a reader's name to another program, an
// assignment to PATH, `xargs`, `exec`, a shell, and an output process
// substitution are each outside the reader set or the walk. A command is never
// admitted for its name alone while the rest of the line is unread.
//
// The line names the directory (ownerRecordNamed) when its text spells it, or
// when a word's value, as bash passes it, is a path or a glob that reaches it
// from where the line starts or from a directory a literal cd on the line
// moves to: `tmp//spec-design`, `tmp/./spec-design`, `tmp/spec\-design`,
// `tmp/spec-desig[n]`, `tmp/*` and `cd tmp && echo x > spec-design/a` each
// name it. HEAD's reading is the base and every other reading only adds to
// it (ownerRecordNamed): every word of the tree is read, a here-document body
// as one word included, with each brace expanded whether quoted or not, and
// each body is also read token by token as globs (ownerRecordBodyNamed), with
// quoted braces both expanded and literal, from each quoting a token may start
// in, joined through quoted blanks, and with bash's bracket syntax (`[!x]`,
// `[[:alpha:]]`) beside path.Match's.
//
// One body is exempt from HEAD's one-word reading (ownerRecordExemptBodies):
// on a line whose every command is a reader, or a bare `cat`, `tee` or
// `mkdir` with no assignment in front and no expansion in its command word
// (ownerRecordDataLine), the body of `cat` with its standard output
// redirected to a file, or of `tee` with a file argument, whose output no pipe
// or substitution takes. Neither runs the text, so it is read token by token
// as data: a literal path, or a glob one of whose matched segments holds
// anything but `*`, so `./*/spec-desig?` names it and `./internal/*/*/rs`
// names nothing, and each whole text as one path. An interpreter's body is
// code and keeps HEAD's reading, with one correction: in any word, a quoted
// body included, a `{` that closes in neither reading, quote-blind or
// quote-aware, and that no expansion of the word follows, is a literal, as
// bash keeps it, so `'NR>2{print'` in a python3 body and `"${n}s/x {\$/y/"`
// in a sed call name nothing while the groups after it are still expanded
// (ownerRecordWordNamed).
//
// Three more corrections answer "names nothing" only where no reading of a
// word can name the directory, so a body of code is judged by what it holds
// and not by how many brace alternatives it has. A word with no `/`, read
// from starts outside `tmp/`, has no reading with one and is not expanded
// (ownerRecordSlashless), whatever its braces close on. A word with more
// alternatives than braceAlternativesMax, all of whose braces close, is walked
// for all of them at once (ownerRecordUnlistedNamed) where HEAD named the
// directory for the count alone; a path, a glob or a brace group among them
// still names it. And a segment path.Match cannot read, which HEAD read as
// matching any name, does not stand for `tmp` when it ends, before its slash,
// in a byte no reader turns into `p` (segmentEndsElsewhere): `x = []` before
// `"a/b"`, or `a\` in `"s/$x/a\/b\/c/"`. Nor does such a segment stand for
// `spec-design` when it opens with a byte that name does not hold
// (segmentStartsElsewhere): `*.ci'):` before code. The anchor of a Markdown
// link (`(#the-heading)`) is no zsh globbing flag (globFlagIsAnchor).
//
// A body in which nothing may stand for `spec-design` is left out of every
// reading (ownerRecordNamelessBodies), so a brace the hook cannot place names
// the directory only in a body that may hold that name.
//
// The words of a body's expansions and the
// delimiter are read like any other word. The word walks and the token
// readings of one line share a work budget, past which the line names the
// directory. A line the
// hook cannot read from its tree is read token by token as a script a shell
// runs (ownerRecordUnparsedNamed), and refused when it names the directory.
// A line that names it and holds zsh's forced overwrite (`>!`, `>>!`, `>&!`)
// is refused (zshForcedOverwrite): the Bash tool runs zsh, and the bash
// parse reads the file after the `!` as an argument rather than the target,
// or, with no blank after the `!`, as a target word that starts with `!`,
// which is also read with the `!` dropped (ownerRecordForcedTargetsNamed).
// A path built at run time hides from it: a variable, a
// substitution, ANSI-C quoting (`$'...'`), and a cd whose target the shell
// expands (a tilde or `$CLAUDE_PROJECT_DIR` included). Open, for the owner to
// decide: a script written in one call and run in another, through a
// file or a FIFO; the single-quoted line of `bash -c '...'`, whose braces are
// not expanded; and the escapes of a here-string. A
// write that reaches the directory through an ancestor or a link (`cp -r
// x/spec-design tmp/`, a symlink into it) names no path inside it and is not
// seen either: that is an open defect, not a wrapper, recorded in
// plan/journal/bash-guard-misses-a-command-shape.md.
func bashOwnerRecord(ctx context) *verdict {
	command := stringInput(ctx.input, "command")
	parse := ctx.commandParse()
	starts, placed := ownerRecordStarts(worktreeLineStart(ctx.root, ctx.payload.Cwd), parse)
	dataLine := ownerRecordDataLine(command, parse, commandIdentityPrefix(ctx))
	trigger := ownerRecordNamedReason(command, parse, starts, placed, dataLine)
	if trigger == "" {
		return nil
	}
	walk := readerWalk{source: command, admit: ownerRecordAdmission(starts), recordWrites: true}
	line, outside := judgeReaderWalk(command, parse, commandIdentityPrefix(ctx), walk)
	if outside != "" {
		return ownerRecordLineVerdict("a shell line that names it and holds "+outside, trigger)
	}
	if written := ownerRecordWrite(command, line, starts); written != "" {
		return ownerRecordLineVerdict(written, trigger)
	}
	if fed := leFedByLine(command, parse); fed != "" {
		return ownerRecordLineVerdict(fed+", on a line that names it, so a program the le action runs can be handed the path", trigger)
	}
	return nil
}

// ownerRecordStartsMax bounds the directories ownerRecordStarts answers. Each
// literal cd on a line can double them, and a line with more cds than any
// agent types is judged whole rather than walked further.
const ownerRecordStartsMax = 64

// ownerRecordStarts answers the directories a relative word of the line may
// be read from: start, where the line starts, and each directory a cd or
// pushd on the line moves to when its target is typed literally, resolved from
// every directory found before it. It answers false when the line holds more
// than ownerRecordStartsMax of them, so the caller cannot place every word.
// A cd whose target the shell expands, `cd -` and a bare cd are the residue
// bashOwnerRecord names.
func ownerRecordStarts(start string, parse commandParse) ([]string, bool) {
	starts := []string{filepath.ToSlash(start)}
	if !parse.parsed() {
		return starts, true
	}
	placed := true
	syntax.Walk(parse.file, func(node syntax.Node) bool {
		if !placed {
			return false
		}
		call, isCall := node.(*syntax.CallExpr)
		if !isCall {
			return true
		}
		target, moves := directoryChange(call)
		if !moves {
			return true
		}
		for _, from := range slices.Clone(starts) {
			moved := target
			if !path.IsAbs(moved) {
				moved = path.Join(from, moved)
			}
			if slices.Contains(starts, moved) {
				continue
			}
			if len(starts) == ownerRecordStartsMax {
				placed = false
				return false
			}
			starts = append(starts, moved)
		}
		return true
	})
	return starts, placed
}

// directoryChange answers the directory a cd or pushd moves to when the
// command word and the target are typed literally: the first word after the
// options `-L`, `-P`, `-e` and `-@`, or after `--`. A target the shell expands,
// `-` and a call with no target answer false.
func directoryChange(call *syntax.CallExpr) (string, bool) {
	words := make([]string, 0, len(call.Args))
	for _, argument := range call.Args {
		value, err := readWord(argument)
		if err != nil {
			return "", false
		}
		if value.expands {
			return "", false
		}
		words = append(words, value.text)
	}
	if len(words) < 2 {
		return "", false
	}
	if !oneOf(words[0], "cd", "pushd") {
		return "", false
	}
	for index, word := range words[1:] {
		if word == "--" {
			if index+2 < len(words) {
				return words[index+2], true
			}
			return "", false
		}
		if oneOf(word, "-L", "-P", "-e", "-@") {
			continue
		}
		if word == "-" {
			return "", false
		}
		return word, true
	}
	return "", false
}

// ownerRecordNamed reports whether a line names the records directory. HEAD's
// reading is the base and stays whole: the line's text spells it
// (ownerRecordWord), or a word of its tree names it (ownerRecordWordsNamed),
// a here-document body read as one word included. Every other reading only
// adds a refusal: a line with no tree is read token by token as a script a
// shell runs (ownerRecordUnparsedNamed), and each here-document body is also
// read token by token (ownerRecordBodiesNamed). A line whose starts are not
// all placed is read as naming it, so a line with more cds than the hook
// follows is judged whole. The one exemption from HEAD's reading is a body
// whose statement only writes it to a file, on a data line
// (ownerRecordExemptBodies): its text is read token by token as data instead
// of as one word, and the words of its expansions are still read. The one
// correction to HEAD's reading is a `{` that closes in neither the
// quote-blind nor the quote-aware reading of a word, with no expansion of the
// word after it, which is a literal there as it is to bash
// (ownerRecordWordNamed). Four more corrections answer "names nothing" only
// where no reading can name the directory: a word with no `/` read from starts
// that stand outside `tmp/` (ownerRecordSlashless), a word with more brace
// readings than braceAlternativesMax, whose readings are walked instead of
// listed (ownerRecordUnlistedNamed), an unreadable segment before a slash
// that cannot end the name it stands for (segmentEndsElsewhere) or a last one
// that cannot open it (segmentStartsElsewhere), and a here-document body in
// which nothing may stand for the directory's last name
// (ownerRecordNamelessBodies), which neither reading judges. The words are
// read before any body token, and the word walks and the token readings of
// the line share one budget (ownerRecordWork).
func ownerRecordNamed(command string, parse commandParse, starts []string, placed, dataLine bool) bool {
	return ownerRecordNamedReason(command, parse, starts, placed, dataLine) != ""
}

const ownerRecordSnippetMax = 72

// ownerRecordSnippet formats text as a single-line quoted snippet with
// substitutionMark removed, truncated cleanly at ownerRecordSnippetMax runes.
func ownerRecordSnippet(text string) string {
	clean := strings.ReplaceAll(text, substitutionMark, "")
	runes := []rune(clean)
	if len(runes) <= ownerRecordSnippetMax {
		return strconv.Quote(clean)
	}
	quoted := strconv.Quote(string(runes[:ownerRecordSnippetMax]))
	return quoted[:len(quoted)-1] + `..."`
}

// ownerRecordSegmentPairSnippet formats two matched path segments into one
// bounded quoted snippet so long prefixes before `/` keep their trailing bytes.
func ownerRecordSegmentPairSnippet(first, second string) string {
	cleanFirst := strings.ReplaceAll(first, substitutionMark, "")
	cleanSecond := strings.ReplaceAll(second, substitutionMark, "")
	r1 := []rune(cleanFirst)
	r2 := []rune(cleanSecond)
	half := ownerRecordSnippetMax / 2
	if len(r1) > half {
		cleanFirst = "..." + string(r1[len(r1)-half:])
	}
	if len(r2) > half {
		cleanSecond = string(r2[:half]) + "..."
	}
	return strconv.Quote(cleanFirst + "/" + cleanSecond)
}

// ownerRecordMatchToken extracts the whitespace-delimited token surrounding
// text[start:end] for diagnostic display.
func ownerRecordMatchToken(text string, start, end int) string {
	left := start
	for left > 0 && !isOwnerRecordSpace(text[left-1]) {
		left--
	}
	right := end
	for right < len(text) && !isOwnerRecordSpace(text[right]) {
		right++
	}
	return strings.TrimSpace(text[left:right])
}

func isOwnerRecordSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

// ownerRecordNamedReason reports why ownerRecordNamed treats a line as naming
// the records directory, naming both the rule that fired and the triggering
// word or token, or "" when the line does not name it.
func ownerRecordNamedReason(command string, parse commandParse, starts []string, placed, dataLine bool) string {
	if loc := ownerRecordWord.FindStringIndex(command); loc != nil {
		token := ownerRecordMatchToken(command, loc[0], loc[1])
		return "command text " + ownerRecordSnippet(token) + " matches tmp/spec-design/ pattern (ownerRecordWord)"
	}
	work := ownerRecordWork{left: ownerRecordWorkMax}
	if !parse.parsed() {
		return ownerRecordUnparsedNamed(command, starts, &work)
	}
	if !placed {
		return "more than " + strconv.Itoa(ownerRecordStartsMax) + " directory changes (cd/pushd), so relative paths cannot be placed (ownerRecordStarts)"
	}
	exempt := ownerRecordExemptBodies(parse.file, dataLine)
	nameless := ownerRecordNamelessBodies(parse.file, starts)
	if reason := ownerRecordWordsNamedReason(parse.file, starts, exempt, nameless, &work); reason != "" {
		return reason
	}
	if reason := ownerRecordForcedTargetsNamed(parse.file, starts, &work); reason != "" {
		return reason
	}
	return ownerRecordBodiesNamedReason(parse.file, starts, exempt, nameless, &work)
}

// ownerRecordForcedTargetsNamed reports the first forced-overwrite target
// under node whose `!`-stripped word names the records directory, or "".
func ownerRecordForcedTargetsNamed(node syntax.Node, starts []string, work *ownerRecordWork) string {
	reason := ""
	syntax.Walk(node, func(node syntax.Node) bool {
		if reason != "" {
			return false
		}
		redirect, isRedirect := node.(*syntax.Redirect)
		if !isRedirect {
			return true
		}
		if !zshForcedOverwrite(redirect) {
			return true
		}
		if inner := forcedTargetNamed(redirect.Word, starts, work); inner != "" {
			reason = "zsh forced-overwrite target: " + inner + " (ownerRecordForcedTargetsNamed)"
		}
		return reason == ""
	})
	return reason
}

// forcedTargetNamed judges a forced overwrite's target word with its
// leading `!` dropped, returning the trigger reason or "".
func forcedTargetNamed(target *syntax.Word, starts []string, work *ownerRecordWork) string {
	var leads []string
	switch first := target.Parts[0].(type) {
	case *syntax.Lit:
		leads = []string{strings.TrimPrefix(first.Value, "!")}
	case *syntax.ExtGlob:
		if first.Pattern != nil {
			leads = strings.Split(first.Pattern.Value, "|")
		}
	}
	for _, lead := range leads {
		parts := slices.Clone(target.Parts)
		parts[0] = &syntax.Lit{Value: lead}
		if reason := ownerRecordWordNamedReason(&syntax.Word{Parts: parts}, starts, work); reason != "" {
			return reason
		}
	}
	return ""
}

// ownerRecordWorkMax bounds the work the token readings and the word walks of
// one line do: the bytes of each reading, once per start it is resolved from,
// the worst case of each brace expansion before it runs, and each state a
// walk steps (braceWalk). A line that needs more is read as naming the records
// directory, so a line built to be slow is refused well inside the hook's time
// limit rather than passed by it.
const ownerRecordWorkMax = 1 << 25

// ownerRecordWork is the work budget of one line's token readings and word
// walks. It is not safe for concurrent use; each line owns its own.
type ownerRecordWork struct {
	left int
}

// spend charges octets bytes judged times times, and reports whether the
// budget still holds.
func (work *ownerRecordWork) spend(octets, times int) bool {
	work.left -= (octets + 1) * times
	return work.left >= 0
}

// ownerRecordWordsNamedReason is HEAD's reading of a line's tree: it returns
// the trigger reason for the first word under node that names the records
// directory, or "".
func ownerRecordWordsNamedReason(node syntax.Node, starts []string, exempt, nameless map[*syntax.Word]bool, work *ownerRecordWork) string {
	reason := ""
	syntax.Walk(node, func(node syntax.Node) bool {
		if reason != "" {
			return false
		}
		word, isWord := node.(*syntax.Word)
		if !isWord {
			return true
		}
		if exempt[word] {
			return true
		}
		if nameless[word] {
			return true
		}
		reason = ownerRecordWordNamedReason(word, starts, work)
		return reason == ""
	})
	return reason
}

// ownerRecordBodiesNamedReason reports the trigger reason when the text of a
// here-document body under node names the records directory, read token by token,
// or "".
func ownerRecordBodiesNamedReason(node syntax.Node, starts []string, exempt, nameless map[*syntax.Word]bool, work *ownerRecordWork) string {
	reason := ""
	syntax.Walk(node, func(node syntax.Node) bool {
		if reason != "" {
			return false
		}
		redirect, isRedirect := node.(*syntax.Redirect)
		if !isRedirect {
			return true
		}
		body := hereDocumentBody(redirect)
		if body == nil {
			return true
		}
		if nameless[body] {
			return true
		}
		reason = ownerRecordBodyNamed(body, starts, exempt[body], work)
		return reason == ""
	})
	return reason
}

// hereDocumentBody answers the body of a here-document, `<<` or `<<-`, and
// nil for every other redirection, a here-string included.
func hereDocumentBody(redirect *syntax.Redirect) *syntax.Word {
	if redirect.Op == syntax.Hdoc {
		return redirect.Hdoc
	}
	if redirect.Op == syntax.DashHdoc {
		return redirect.Hdoc
	}
	return nil
}

// ownerRecordExemptBodies answers the here-document bodies exempt from HEAD's
// reading of a body as one word. A body is exempt when the line is a data line
// (ownerRecordDataLine) and its statement only writes it to a file
// (ownerRecordWritesOnly) with its output taken by no pipe or substitution
// (ownerRecordOutputTaken). Neither cat nor tee runs the text it writes. An
// interpreter, a shell and every other program may run it, so their bodies
// keep HEAD's reading.
func ownerRecordExemptBodies(file *syntax.File, dataLine bool) map[*syntax.Word]bool {
	exempt := map[*syntax.Word]bool{}
	if !dataLine {
		return exempt
	}
	taken := ownerRecordOutputTaken(file)
	syntax.Walk(file, func(node syntax.Node) bool {
		statement, isStatement := node.(*syntax.Stmt)
		if !isStatement {
			return true
		}
		if taken[statement] {
			return true
		}
		if !ownerRecordWritesOnly(statement) {
			return true
		}
		for _, redirect := range statement.Redirs {
			body := hereDocumentBody(redirect)
			if body != nil {
				exempt[body] = true
			}
		}
		return true
	})
	return exempt
}

// ownerRecordOutputTaken answers each statement of file whose output another
// command takes: one on the left of a pipe, or inside a command or process
// substitution.
func ownerRecordOutputTaken(file *syntax.File) map[*syntax.Stmt]bool {
	taken := map[*syntax.Stmt]bool{}
	mark := func(node syntax.Node) {
		syntax.Walk(node, func(inner syntax.Node) bool {
			if statement, isStatement := inner.(*syntax.Stmt); isStatement {
				taken[statement] = true
			}
			return true
		})
	}
	syntax.Walk(file, func(node syntax.Node) bool {
		switch node := node.(type) {
		case *syntax.BinaryCmd:
			if pipeOperator(node.Op) {
				mark(node.X)
			}
		case *syntax.CmdSubst:
			mark(node)
		case *syntax.ProcSubst:
			mark(node)
		}
		return true
	})
	return taken
}

// ownerRecordWritesOnly reports whether a statement only writes its input to a
// file: `cat` with its standard output redirected to a file
// (stdoutRedirected), or `tee` with an argument that is not an option, as its
// bare command word with no assignment in front.
func ownerRecordWritesOnly(statement *syntax.Stmt) bool {
	call, isCall := statement.Cmd.(*syntax.CallExpr)
	if !isCall {
		return false
	}
	if len(call.Assigns) != 0 {
		return false
	}
	if len(call.Args) == 0 {
		return false
	}
	command, err := readWord(call.Args[0])
	// refuse-by-default: guards ownerRecordExemptBodies -- false is the strict side: a command word the hook cannot read exempts no body, which keeps HEAD's reading
	if err != nil {
		return false
	}
	if command.expands {
		return false
	}
	if command.text == "cat" {
		return stdoutRedirected(statement.Redirs)
	}
	if command.text == "tee" {
		return teeNamesFile(call.Args[1:])
	}
	return false
}

// stdoutRedirected reports whether one of redirects sends standard output to
// a file: `>`, `>>`, `>|`, `&>` or `&>>`, with no descriptor in front or
// descriptor 1.
func stdoutRedirected(redirects []*syntax.Redirect) bool {
	operators := []syntax.RedirOperator{syntax.RdrOut, syntax.AppOut, syntax.RdrClob, syntax.RdrAll, syntax.AppAll}
	for _, redirect := range redirects {
		if !slices.Contains(operators, redirect.Op) {
			continue
		}
		if redirect.N == nil {
			return true
		}
		if redirect.N.Value == "1" {
			return true
		}
	}
	return false
}

// teeNamesFile reports whether one of tee's arguments is not an option, so
// tee writes its input to that file.
func teeNamesFile(arguments []*syntax.Word) bool {
	for _, argument := range arguments {
		value, err := readWord(argument)
		if err != nil {
			continue
		}
		if !strings.HasPrefix(value.text, "-") {
			return true
		}
	}
	return false
}

// ownerRecordDataLine reports whether every command of a line is one the
// reader walk admits (readerAdmit), or a bare `cat`, `tee` or `mkdir`: its
// command word typed as one of those three names with nothing the shell
// expands, and no assignment in front. The walk refuses functions, process
// substitutions and every construct it does not read; it leaves an
// assignment in front and a command word the shell expands to the
// admission, so this admission refuses both itself, through readerAdmit.
// `$(echo sh /tmp/s)cat` and `${x}cat` run whatever the expansion builds
// (`sh /tmp/scat`), and `x=1 cat` is no plain cat either. Any other command
// (an interpreter, a shell, `find -exec`, `awk`, `make`, a program found on
// PATH) could run what cat or tee wrote, so on such a line no body is exempt
// and every body keeps HEAD's reading.
func ownerRecordDataLine(command string, parse commandParse, identity string) bool {
	admit := func(each lineCommand) string {
		if len(each.call.Assigns) != 0 {
			return readerAdmit(each)
		}
		if each.expands[0] {
			return readerAdmit(each)
		}
		if oneOf(each.words[0], "cat", "tee", "mkdir") {
			return ""
		}
		return readerAdmit(each)
	}
	_, outside := judgeReaderWalk(command, parse, identity, readerWalk{source: command, admit: admit, recordWrites: true})
	return outside == ""
}

// ownerRecordBodyNamed reports whether the text of a here-document body names
// the records directory, read token by token. For a body a shell may run
// (data false) this reading only adds to HEAD's reading of the body as one
// word (ownerRecordWordsNamed), and judges each token reading as a path or a
// glob any of whose segments may be wildcards. For a body exempt from HEAD's
// reading (data true, ownerRecordExemptBodies) it is the only reading of the
// text: each token reading names the directory as a literal path, or as a
// glob one of whose matched segments is typed (ownerRecordGuardedGlob), and
// each whole text is also read as one literal path and as such a glob, so a
// `..` that cancels a segment holding a blank is seen.
//
// The token readings are ownerRecordTokenReadings, and a token whose `{`
// closes past it through blanks bash reads quoted is also read joined
// (ownerRecordTokensNamed). Tokens split at a space, a tab and a newline. They
// are read from the body with each part bash expands taken as a split and as
// nothing, and with each backslash-newline joined. It answers true once work
// is spent.
func ownerRecordBodyNamed(body *syntax.Word, starts []string, data bool, work *ownerRecordWork) string {
	var split, joined strings.Builder
	for _, part := range body.Parts {
		literal, isLiteral := part.(*syntax.Lit)
		if !isLiteral {
			split.WriteByte(' ')
			continue
		}
		split.WriteString(literal.Value)
		joined.WriteString(literal.Value)
	}
	texts := []string{split.String(), joined.String(), strings.ReplaceAll(joined.String(), "\\\n", "")}
	for _, text := range texts {
		if data {
			if !work.spend(len(text), len(starts)) {
				return "here-document data body exceeded work budget (ownerRecordBodyNamed)"
			}
			if reason := ownerRecordValueNamedReason(text, false, starts); reason != "" {
				return "here-document data body: " + reason + " (ownerRecordBodyNamed)"
			}
			if reason := ownerRecordGuardedGlob(text, starts); reason != "" {
				return "here-document data body: " + reason + " (ownerRecordGuardedGlob)"
			}
		}
		if reason := ownerRecordTokensNamedReason(text, starts, data, work); reason != "" {
			return reason
		}
	}
	return ""
}

// ownerRecordTokensNamedReason judges each token of a here-document body's text
// and returns the first trigger reason, or "".
func ownerRecordTokensNamedReason(text string, starts []string, data bool, work *ownerRecordWork) string {
	for _, span := range hereTokenSpans(text) {
		start, end := span[0], span[1]
		if reason := ownerRecordTokenNamedReason("here-document token", "ownerRecordBodyNamed", text[start:end], starts, data, work); reason != "" {
			return reason
		}
		joined, scanned := braceJoinedEnd(text, start, end)
		if !work.spend(scanned, 1) {
			return "here-document token " + ownerRecordSnippet(text[start:end]) + " exceeded work budget (ownerRecordTokensNamed)"
		}
		if joined == end {
			continue
		}
		if reason := ownerRecordTokenNamedReason("here-document token", "ownerRecordBodyNamed", text[start:joined], starts, data, work); reason != "" {
			return reason
		}
	}
	return ""
}

// hereTokenSpans answers the start and end of each token of a here-document
// body's text, split at hereTokenSeparator.
func hereTokenSpans(text string) [][2]int {
	spans := [][2]int{}
	start := -1
	for index := range len(text) {
		if !hereTokenSeparator(rune(text[index])) {
			if start < 0 {
				start = index
			}
			continue
		}
		if start >= 0 {
			spans = append(spans, [2]int{start, index})
			start = -1
		}
	}
	if start >= 0 {
		spans = append(spans, [2]int{start, len(text)})
	}
	return spans
}

// ownerRecordTokenNamedReason judges one token of a here-document body or
// unparsed line, returning the trigger reason or "".
func ownerRecordTokenNamedReason(label, caller, token string, starts []string, data bool, work *ownerRecordWork) string {
	readings, read := ownerRecordTokenReadings(token, work)
	// refuse-by-default: guards bashOwnerRecord -- true is the refusing side: a token past braceReadingsMax readings or past the line's work budget is read as naming the directory
	if !read {
		return label + " " + ownerRecordSnippet(token) + " exceeded brace or work budget (" + caller + ")"
	}
	for _, reading := range readings {
		if !work.spend(len(reading), len(starts)) {
			return label + " " + ownerRecordSnippet(token) + " exceeded work budget (" + caller + ")"
		}
		if !data {
			if reason := ownerRecordTextNamedReason(reading, true, starts); reason != "" {
				return label + " " + ownerRecordSnippet(token) + ": " + reason + " (" + caller + ")"
			}
			continue
		}
		if reason := ownerRecordTextNamedReason(reading, false, starts); reason != "" {
			return label + " " + ownerRecordSnippet(token) + ": " + reason + " (" + caller + ")"
		}
		if reason := ownerRecordGuardedGlob(reading, starts); reason != "" {
			return label + " " + ownerRecordSnippet(token) + ": " + reason + " (ownerRecordGuardedGlob)"
		}
	}
	return ""
}

// ownerRecordTokenReadings answers the readings of one token: the token as
// written and with its backslashes and quotes removed (shellUnquoted), each
// with its brace expansions (braceExpansions); and for a token that holds a
// `{`, the token read from outside quotes, from inside a single quote and
// from inside a double quote, each brace-expanded and then quote-removed
// (shellQuoteRemoved). The token is cut from text whose quoting is not known,
// so every reading is kept: a quoted brace is expanded in one and literal in
// another. It answers false past braceReadingsMax readings of one base or
// once work is spent.
func ownerRecordTokenReadings(token string, work *ownerRecordWork) ([]string, bool) {
	readings := []string{}
	for _, base := range []string{token, shellUnquoted(token)} {
		expanded, read := braceExpansions(base, work)
		if !read {
			return nil, false
		}
		readings = append(readings, expanded...)
	}
	if strings.IndexByte(token, '{') < 0 {
		return readings, true
	}
	for _, quote := range []string{"", "'", `"`} {
		expanded, read := braceExpansions(quote+token, work)
		if !read {
			return nil, false
		}
		for _, each := range expanded {
			readings = append(readings, shellQuoteRemoved(each))
		}
	}
	return readings, true
}

// braceExpansions answers text as written and each word brace expansion makes
// of it, read once with every brace a brace and once with a quoted or escaped
// brace or comma literal (braceAlternatives), or, when its braces cannot all
// be expanded, its braceReadings. Each expansion is charged to work at its
// worst case before it runs. It answers false past braceReadingsMax readings
// or once work is spent.
func braceExpansions(text string, work *ownerRecordWork) ([]string, bool) {
	readings := []string{text}
	if strings.IndexByte(text, '{') < 0 {
		return readings, true
	}
	for _, quoted := range []bool{false, true} {
		if !work.spend(len(text), braceAlternativesMax) {
			return nil, false
		}
		alternatives, placed := braceAlternatives(text, quoted, false)
		if placed {
			readings = append(readings, alternatives...)
			continue
		}
		if !work.spend(len(text), braceReadingsMax) {
			return nil, false
		}
		more, read := braceReadings(text, quoted)
		if !read {
			return nil, false
		}
		readings = append(readings, more...)
	}
	return readings, true
}

// braceReadingsMax bounds the readings braceReadings answers for one token; a
// token with more is read as naming the directory rather than read further.
const braceReadingsMax = 1024

// braceSpan is one top-level brace group of a text: the indexes of its
// opening and closing braces, and of the commas at its own level.
type braceSpan struct {
	open, closing int
	commas        []int
}

// braceReadings answers the readings of a token whose braces braceAlternatives
// cannot expand, past braceAlternativesMax or beside a `{` that never closes,
// which stays a literal as bash keeps it. The token is read with every
// top-level group as `*` that also takes the rest of its segment, since a
// token of code carries its syntax after the path (`tmp/spec-{…}"])` reads as
// `tmp/spec-*`). And for each alternative of each group, the token is read
// with that alternative in place and every other group as `*`, once as
// written and once with the other groups taking the rest of their segments; an
// alternative that holds a group is read the same way in turn, so the readings
// grow with the alternatives rather than with their product. quoted reads a
// quoted or escaped brace or comma as a literal (braceCloses). It answers false
// past braceReadingsMax readings.
func braceReadings(token string, quoted bool) ([]string, bool) {
	readings := []string{}
	pending := []string{token}
	for len(pending) > 0 {
		item := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		spans := braceSpans(item, quoted)
		if len(readings)+len(pending) >= braceReadingsMax {
			return nil, false
		}
		if len(spans) == 0 {
			readings = append(readings, item)
			continue
		}
		readings = append(readings, braceReading(item, spans, -1, "", true))
		for chosen, span := range spans {
			for _, alternative := range braceSpanAlternatives(item, span) {
				if len(readings)+len(pending)+2 > braceReadingsMax {
					return nil, false
				}
				// Each alternative drops the group's own braces and the other groups
				// become `*`, so every pending item holds fewer braces than its parent.
				pending = append(pending, braceReading(item, spans, chosen, alternative, false))
				readings = append(readings, braceReading(item, spans, chosen, alternative, true))
			}
		}
	}
	return readings, true
}

// braceReading answers text with the group spans[chosen] replaced by
// alternative and every other group by `*`; no group is chosen when chosen is
// -1. With absorb, each `*` also takes the rest of its segment, up to the next
// slash or the chosen alternative.
func braceReading(text string, spans []braceSpan, chosen int, alternative string, absorb bool) string {
	var reading strings.Builder
	from := 0
	dropping := false
	for index, span := range spans {
		braceLiteral(&reading, text[from:span.open], dropping)
		from = span.closing + 1
		if index == chosen {
			reading.WriteString(alternative)
			dropping = false
			continue
		}
		reading.WriteByte('*')
		dropping = absorb
	}
	braceLiteral(&reading, text[from:], dropping)
	return reading.String()
}

// braceLiteral writes literal to reading, and while dropping only from its
// first slash on.
func braceLiteral(reading *strings.Builder, literal string, dropping bool) {
	if !dropping {
		reading.WriteString(literal)
		return
	}
	slash := strings.IndexByte(literal, '/')
	if slash < 0 {
		return
	}
	reading.WriteString(literal[slash:])
}

// braceSpans answers the top-level brace groups of text that close, in order.
// A `{` that never closes is a literal, as bash keeps it, and the groups after
// it are still found. With quoted, a quoted or escaped brace or comma is
// literal too (braceCloses, braceGroup).
func braceSpans(text string, quoted bool) []braceSpan {
	closes := braceCloses(text, quoted)
	spans := []braceSpan{}
	for index := 0; index < len(text); index++ {
		if closes[index] < 0 {
			continue
		}
		closing, commas := braceGroup(text, index, quoted)
		spans = append(spans, braceSpan{open: index, closing: closing, commas: commas})
		index = closing
	}
	return spans
}

// braceCloses answers, for each byte of text, the index of the brace that
// closes it when it is a `{` that closes, and -1 for every other byte, in one
// pass: the same brace braceGroup finds, without a scan per `{`. With quoted,
// a brace inside quotes or after a backslash is a literal (shellQuoting).
func braceCloses(text string, quoted bool) []int {
	if quoted {
		return braceClosesFrom(text, 0, &shellQuoting{})
	}
	return braceClosesFrom(text, 0, nil)
}

// braceShellDesyncs are the shell tokens inside an unclosed brace span that
// shellQuoting does not model, or that a nested shell unescapes into quotes
// or braces: ANSI-C and locale quoting, command, parameter, arithmetic and
// process substitutions, backticks, and escaped quotes, braces or backslashes.
var braceShellDesyncs = []string{
	"$'", `$"`, "$(", "${", "$[", "`", "<(", ">(", "=(",
	`\"`, `\'`, `\{`, `\}`, `\\`,
}

// braceMayCloseUnquoted reports whether the `{` at span[0] may close in a
// shell that parses span as code: it closes when read from outside quotes
// (braceClosesAt), or, when reparsed, span[1:] holds a construct shellQuoting
// does not model or an escape a nested shell removes (spanHasShellDesync).
// Starting unquoted at span[0] covers every prefix desync (a leading `#`
// comment with an unmatched quote, an expansion before the `{` that opens a
// quote, or a here-document before it), because a `{` only opens a brace
// group when the shell is unquoted at that byte.
func braceMayCloseUnquoted(span string, reparsed bool) bool {
	if braceClosesAt(span) {
		return true
	}
	if !reparsed {
		return false
	}
	rest := span[1:]
	if spanHasShellDesync(rest) {
		return true
	}
	joined := withoutLineContinuations(rest)
	if joined == rest {
		return false
	}
	return spanHasShellDesync(joined)
}

// braceClosesAt reports whether the `{` at span[0] closes when read from
// outside quotes (shellQuoting).
func braceClosesAt(span string) bool {
	depth := 0
	var quoting shellQuoting
	for index := range len(span) {
		if !quoting.next(span[index]) {
			continue
		}
		switch span[index] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return true
			}
		}
	}
	return false
}

// spanHasShellDesync reports whether text holds any token of
// braceShellDesyncs or a zsh bare parameter subscript (`$name[`).
func spanHasShellDesync(text string) bool {
	for _, token := range braceShellDesyncs {
		if strings.Contains(text, token) {
			return true
		}
	}
	return hasZshSubscript(text)
}

// hasZshSubscript reports whether text holds a zsh bare parameter subscript
// (`$a[`, `$@[`), whose arithmetic subscript can hold an unquoted quote
// (`$a[#"]`).
func hasZshSubscript(text string) bool {
	for index := range len(text) {
		if text[index] != '$' {
			continue
		}
		cursor := index + 1
		for cursor < len(text) && zshParamByte(text[cursor]) {
			cursor++
		}
		if cursor >= len(text) {
			continue
		}
		if text[cursor] == '[' {
			return true
		}
	}
	return false
}

// zshParamByte reports whether character can appear in a zsh parameter name
// before `[`.
func zshParamByte(character byte) bool {
	if character >= 'a' && character <= 'z' {
		return true
	}
	if character >= 'A' && character <= 'Z' {
		return true
	}
	if character >= '0' && character <= '9' {
		return true
	}
	return strings.IndexByte("_@#?*-", character) >= 0
}

// braceClosesFrom is braceCloses over text from index from, every byte
// before it answering -1. With quoting nil every brace is a brace; otherwise
// the reading starts in the state quoting holds and steps it.
func braceClosesFrom(text string, from int, quoting *shellQuoting) []int {
	closes := make([]int, len(text))
	for index := range from {
		closes[index] = -1
	}
	opens := []int{}
	for index := from; index < len(text); index++ {
		closes[index] = -1
		if quoting != nil {
			if !quoting.next(text[index]) {
				continue
			}
		}
		switch text[index] {
		case '{':
			opens = append(opens, index)
		case '}':
			if len(opens) > 0 {
				closes[opens[len(opens)-1]] = index
				opens = opens[:len(opens)-1]
			}
		}
	}
	return closes
}

// braceSpanAlternatives answers the alternatives of one group of text: the
// text between its commas, or `*` for a group with no comma at its own level
// (`{n..n}`, a sequence), as braceAlternatives reads it.
func braceSpanAlternatives(text string, span braceSpan) []string {
	if len(span.commas) == 0 {
		writes := braceRangeWrites(text[span.open : span.closing+1])
		alternatives := make([]string, 0, len(writes)+1)
		alternatives = append(alternatives, "*")
		for _, written := range writes {
			alternatives = append(alternatives, string(written))
		}
		return alternatives
	}
	alternatives := make([]string, 0, len(span.commas)+1)
	from := span.open + 1
	for _, comma := range append(span.commas, span.closing) {
		alternatives = append(alternatives, text[from:comma])
		from = comma + 1
	}
	return alternatives
}

// shellUnquoted answers a token with bash's quote removal applied as a shell
// running it would: a backslash drops and keeps the next byte, and single and
// double quotes drop.
func shellUnquoted(token string) string {
	var text strings.Builder
	for index := 0; index < len(token); index++ {
		character := token[index]
		if character == '\\' && index+1 < len(token) {
			index++
			text.WriteByte(token[index])
			continue
		}
		if character == '\'' {
			continue
		}
		if character == '"' {
			continue
		}
		text.WriteByte(character)
	}
	return text.String()
}

// ownerRecordGuardedGlob reports whether a text read as a glob from one of
// starts reaches the records directory through segments of which at least one
// is typed: one that holds anything but `*` (globTyped). `./tmp/spec-desig?`,
// `./*/spec-design`, `./*/spec-desig?`, `./t*/s*` and `./[t][m][p]/[s]...`
// do, and `./internal/*/*/rs` does not, since a run of bare stars matches any
// two directories. Each segment is matched as path.Match and as bash match it
// (segmentMatches).
func ownerRecordGuardedGlob(text string, starts []string) string {
	if !strings.ContainsAny(text, "*?[") {
		return ""
	}
	directory := strings.Split(ownerRecordsDir, "/")
	for _, start := range starts {
		resolved := text
		if !path.IsAbs(resolved) {
			resolved = start + "/" + resolved
		}
		segments := strings.Split(path.Clean(resolved), "/")
		for at := 0; at+len(directory) <= len(segments); at++ {
			if guardedSegmentsMatch(segments[at:at+len(directory)], directory) {
				return "guarded glob segments " + ownerRecordSegmentPairSnippet(segments[at], segments[at+1]) + " match tmp/spec-design"
			}
		}
	}
	return ""
}

// guardedSegmentsMatch reports whether each segment matches the name beside
// it (segmentMatches) and the last segment (the directory itself) is typed
// (globTyped), so bare stars for the last name (`tmp/*`, `tmp/*/`, `./*/*/x`)
// pass inside an exempt data body while `./*/spec-desig?`, `./t?p/spec-desig?`,
// `./tmp/spec-d*` and `./tmp/[s]...` stay refused.
func guardedSegmentsMatch(segments, names []string) bool {
	if len(segments) == 0 {
		return false
	}
	if !globTyped(segments[len(segments)-1]) {
		return false
	}
	for index, segment := range segments {
		if !segmentMatches(segment, names[index], index+1 < len(names)) {
			return false
		}
	}
	return true
}

// hereTokenSeparator reports the bytes a here-document body's tokens split
// at: a space, a tab and a newline, as bash splits a line.
func hereTokenSeparator(character rune) bool {
	return character == ' ' || character == '\t' || character == '\n'
}

// ownerRecordWordNamed reports whether one word, as bash passes it, names the
// records directory: its value, or the value after an option's `=`, spells
// it or is a path or a pattern that reaches it from one of starts. A word bash
// expands in any way is read as a pattern made of its literal parts, so a glob
// that also carries a quote or a backslash (`"tmp"/*`, `tmp/spec\-desig?`)
// is matched, and each brace alternative is read: HEAD's reading, which
// expands every brace of the quote-removed text, a quoted one included, since
// a later shell may parse the word again (`bash -c "…{design,x}$X"`); and
// beside it the word's shell text with its quoting kept (wordShellText),
// where a quoted or escaped brace is literal, each alternative then
// quote-removed (shellQuoteRemoved). Both readings carry substitutionMark
// where an expansion stands, dropped before a reading is matched. A `{` that
// closes in neither the quote-blind nor the quote-aware reading, with no
// expansion after it in the word, is a literal, as bash keeps it, and the
// groups after it are still expanded (braceGroupOpening); one closed in one
// reading only, or followed by an expansion, which may supply the `}` that
// closes it in a shell that parses the word again, is a brace the hook
// cannot place.
//
// A word with no `/`, read from starts that stand outside `tmp/`, names
// nothing and is not expanded at all (ownerRecordSlashless). A reading with
// more alternatives than braceAlternativesMax is walked instead of listed
// (ownerRecordUnlistedNamed), which answers for every alternative at once and
// reads a brace it cannot place as naming the directory, as before.
func ownerRecordWordNamedReason(word *syntax.Word, starts []string, work *ownerRecordWork) string {
	value, err := readWordMarking(word, substitutionMark)
	// refuse-by-default: guards bashOwnerRecord -- a word readWord cannot read is ANSI-C or locale quoting, which bash decodes at run time, the residue bashOwnerRecord names; the line's text is still matched
	if err != nil {
		return ""
	}
	if !value.expands {
		if reason := ownerRecordTextNamedReason(value.text, false, starts); reason != "" {
			return "literal word " + ownerRecordSnippet(value.text) + ": " + reason + " (ownerRecordWordNamed)"
		}
		return ""
	}
	shellText := wordShellText(word, substitutionMark)
	if wordHoldsGlobFlag(word) {
		if reason := ownerRecordFlaggedNamedReason(globFlagText+strings.ReplaceAll(value.text, substitutionMark, ""), starts); reason != "" {
			return "word " + ownerRecordSnippet(value.text) + " holds zsh globbing flag '(#' (" + reason + ", wordHoldsGlobFlag)"
		}
	}
	standing := ownerRecordStandingOf(starts)
	if ownerRecordSlashless(standing, value.text, shellText) {
		return ""
	}
	texts := []string{}
	for _, quoted := range []bool{false, true} {
		reading := value.text
		if quoted {
			reading = shellText
		}
		alternatives, placed := braceAlternatives(reading, quoted, true)
		if !placed {
			if reason := ownerRecordUnlistedNamedReason(reading, quoted, standing, work); reason != "" {
				return reason
			}
			continue
		}
		for _, alternative := range alternatives {
			if quoted {
				alternative = shellQuoteRemoved(alternative)
			}
			texts = append(texts, alternative)
		}
	}
	for _, text := range texts {
		if reason := ownerRecordTextNamedReason(text, true, starts); reason != "" {
			return "word " + ownerRecordSnippet(value.text) + ": " + reason + " (ownerRecordWordNamed)"
		}
	}
	return ""
}

// ownerRecordTextNamed judges one reading of a word: the whole text, and the
// value after an option's `=`. text may hold substitutionMark where an
// expansion stands (ownerRecordValueNamed).
func ownerRecordTextNamed(text string, pattern bool, starts []string) bool {
	return ownerRecordTextNamedReason(text, pattern, starts) != ""
}

func ownerRecordTextNamedReason(text string, pattern bool, starts []string) string {
	if reason := ownerRecordValueNamedReason(text, pattern, starts); reason != "" {
		return reason
	}
	if !strings.HasPrefix(strings.TrimLeft(text, substitutionMark), "-") {
		return ""
	}
	_, optionValue, isOption := strings.Cut(text, "=")
	if isOption {
		if reason := ownerRecordValueNamedReason(optionValue, pattern, starts); reason != "" {
			return "option value " + ownerRecordSnippet(optionValue) + ": " + reason
		}
	}
	return ""
}

// braceAlternativesMax bounds the readings braceAlternatives answers. A word
// with more is walked instead of listed (ownerRecordUnlistedNamed), and a
// token with more is read by its braceReadings.
const braceAlternativesMax = 64

// substitutionMark stands where an expansion stands in the text of a word
// ownerRecordWordNamed reads (readWordMarking, wordShellText): a NUL, which no
// argument bash passes can hold, so it is never a byte the word typed.
const substitutionMark = "\x00"

// braceAlternatives answers each word brace expansion makes of text:
// `tmp/spec-{design,old}` is `tmp/spec-design` and `tmp/spec-old`. A group
// with no comma at its top level (`{n..n}`, a sequence) becomes `*`, which
// matches whatever the sequence makes. It answers false past
// braceAlternativesMax readings. A `{` that never closes answers false too,
// unless unclosedLiteral and no substitutionMark follows it: then it stays a
// literal, as bash leaves it, and the groups after it are expanded
// (`x{/../tmp/spec-{design,o}` is `x{/../tmp/spec-design` and
// `x{/../tmp/spec-o`, braceGroupOpening).
// Without quoted, every brace is a brace, as HEAD read the quote-removed text
// of a word. With quoted, text holds its quoting, as bash's brace expansion
// reads a word before quote removal: a brace or comma inside quotes or after a
// backslash is a literal (`tmp/spec-{'}',design}` is `tmp/spec-'}'` and
// `tmp/spec-design`), and each answer still holds its quoting, which the
// caller removes.
func braceAlternatives(text string, quoted, unclosedLiteral bool) ([]string, bool) {
	done := []string{}
	pending := []string{text}
	for len(pending) > 0 {
		if len(done)+len(pending) > braceAlternativesMax {
			return nil, false
		}
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		open, placed := braceGroupOpening(current, quoted, unclosedLiteral)
		if !placed {
			return nil, false
		}
		if open < 0 {
			done = append(done, current)
			continue
		}
		closing, commas := braceGroup(current, open, quoted)
		if closing < 0 {
			return nil, false
		}
		prefix, suffix := current[:open], current[closing+1:]
		if len(commas) == 0 {
			replacement := "*"
			if strings.Contains(current[open:closing+1], substitutionMark) {
				replacement = "*" + substitutionMark
			}
			pending = append(pending, prefix+replacement+suffix)
			// A character range also writes bytes `*` does not stand for.
			for _, written := range braceRangeWrites(current[open : closing+1]) {
				pending = append(pending, prefix+string(written)+suffix)
			}
			continue
		}
		from := open + 1
		for _, comma := range append(commas, closing) {
			pending = append(pending, prefix+current[from:comma]+suffix)
			from = comma + 1
		}
	}
	return done, true
}

// braceGroupOpening answers the index of the `{` that opens the first brace
// group of text, -1 when there is none, and false when the hook cannot place
// it: its first `{`, or with quoted its first `{` bash reads unquoted
// (braceOpening). With unclosedLiteral it skips a `{` that never closes, which
// bash's brace expansion leaves as a literal while it expands the groups
// after it, so `'NR>2{print'` in a python3 body is text, not a group the hook
// cannot place. A `{` is skipped only when it closes in neither reading of
// text, the one that ignores quotes and the one that reads them (braceCloses):
// a shell that parses the text again applies its own quoting, so in
// `tmp/spec-{design,"{"}{,}` the quoted inner `{` lets the first group close
// (`tmp/spec-design tmp/spec-{`). A `{` this pass's reading leaves open that
// the other reading closes answers false, and so does one closed in neither
// reading with a substitutionMark after it: the expansion may hold the `}`
// that closes it in a shell that parses the word again
// (`bash -c "rm -rf tmp/spec-{design,x$X"` with X set to `}`). When a `}`
// follows the `{`, braceMayCloseUnquoted checks whether a later shell reading
// from that `{` unquoted can close it (catching prefix desyncs such as a
// leading `# "` comment or an expansion opening a quote before the `{`, and
// on quote-removed text also constructs inside the span that shellQuoting
// does not model such as `$'...'`, `$(...)`, backticks, process/parameter
// substitutions, zsh subscripts, or escapes a nested shell removes).
func braceGroupOpening(text string, quoted, unclosedLiteral bool) (int, bool) {
	if !unclosedLiteral {
		if quoted {
			return braceOpening(text), true
		}
		return strings.IndexByte(text, '{'), true
	}
	blind := braceCloses(text, false)
	aware := braceCloses(text, true)
	own := blind
	if quoted {
		own = aware
	}
	lastMark := strings.LastIndex(text, substitutionMark)
	lastClose := strings.LastIndexByte(text, '}')
	var quoting shellQuoting
	for index := range len(text) {
		unquoted := quoting.next(text[index])
		if text[index] != '{' {
			continue
		}
		if quoted && !unquoted {
			continue
		}
		if own[index] >= 0 {
			return index, true
		}
		// refuse-by-default: guards ownerRecordWordNamed -- false is the refusing side: a `{` one reading closes is no literal the hook may skip
		if blind[index] >= 0 {
			return -1, false
		}
		if aware[index] >= 0 {
			return -1, false
		}
		// refuse-by-default: guards ownerRecordWordNamed -- false is the refusing side: an expansion after the `{` may supply the `}` that closes it
		if index < lastMark {
			return -1, false
		}
		if index >= lastClose {
			continue
		}
		// refuse-by-default: guards ownerRecordWordNamed -- false is the refusing side: a later shell reading from `{` unquoted, or encountering a construct shellQuoting does not model before `}`, may close it
		if braceMayCloseUnquoted(text[index:lastClose+1], !quoted) {
			return -1, false
		}
	}
	return -1, true
}

// braceGroup answers the index of the brace that closes the group opening at
// open, and the commas at the group's own level; -1 when it never closes.
// With quoted, open MUST be a `{` bash reads unquoted, and the quoting is read
// from there: a brace or comma inside quotes or after a backslash is a
// literal.
func braceGroup(text string, open int, quoted bool) (int, []int) {
	depth := 0
	var commas []int
	var quoting shellQuoting
	for index := open; index < len(text); index++ {
		if quoted {
			if !quoting.next(text[index]) {
				continue
			}
		}
		switch text[index] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return index, commas
			}
		case ',':
			if depth == 1 {
				commas = append(commas, index)
			}
		}
	}
	return -1, nil
}

// ownerRecordValueNamed reports whether a word's value names the records
// directory: it spells it, or, read as a path from one of starts and cleaned,
// it holds the directory's segments in a row (ownerRecordSegments), in any
// checkout. substitutionMark, where an expansion stands in text, is dropped
// before the text is matched or cleaned, and kept only inside the segments it
// cannot turn into `.`, `..` or nothing (markedSegments), where it tells
// segmentMatches that an expansion stands in that segment.
func ownerRecordValueNamedReason(text string, pattern bool, starts []string) string {
	plain := strings.ReplaceAll(text, substitutionMark, "")
	if loc := ownerRecordWord.FindStringIndex(plain); loc != nil {
		return "spells tmp/spec-design in " + ownerRecordSnippet(ownerRecordMatchToken(plain, loc[0], loc[1]))
	}
	// A literal path, and the text of a body read as data, is no glob.
	if pattern {
		if reason := ownerRecordFlaggedNamedReason(text, starts); reason != "" {
			return reason
		}
	}
	text = markedSegments(text)
	for _, start := range starts {
		resolved := text
		if !path.IsAbs(resolved) {
			resolved = start + "/" + resolved
		}
		if first, second, matched := ownerRecordSegmentsMatched(strings.Split(path.Clean(resolved), "/"), pattern); matched {
			kind := "literal"
			if pattern {
				kind = "glob"
			}
			return kind + " segments " + ownerRecordSegmentPairSnippet(first, second) + " match tmp/spec-design"
		}
	}
	return ""
}

func ownerRecordFlaggedNamedReason(text string, starts []string) string {
	if !globFlagSpelled(text) {
		return ""
	}
	if strings.Contains(text, "/") {
		return "zsh globbing flag '(#' with '/' in " + ownerRecordSnippet(text) + " (ownerRecordFlaggedNamed)"
	}
	standing := ownerRecordStandingOf(starts)
	if standing.inside {
		return "zsh globbing flag '(#' from tmp/ start in " + ownerRecordSnippet(text) + " (ownerRecordFlaggedNamed)"
	}
	if standing.below {
		return "zsh globbing flag '(#' from tmp/ start in " + ownerRecordSnippet(text) + " (ownerRecordFlaggedNamed)"
	}
	return ""
}

// globFlagOpening matches what may open a zsh globbing flag: `(#` and a letter.
var globFlagOpening = regexp.MustCompile(`\(#[A-Za-z]`)

// globFlagCharacters are the characters a list of zsh globbing flags holds
// before its `)` (zshexpn(1), "Globbing Flags": `(#ia2)`, `(#c2,3)`), less
// `q`, after which zsh ignores the rest of the list. A `-` may stand before the
// number after `a`: zsh reads `(#ia-0)TMP` as `tmp` in either case.
const globFlagCharacters = "ilIbBmMseuUac0123456789,-"

// globFlagOpened reports whether text opens a zsh globbing flag as written: a
// globFlagOpening that is no link anchor (globFlagIsAnchor).
func globFlagOpened(text string) bool {
	for _, opening := range globFlagOpening.FindAllStringIndex(text, -1) {
		if !globFlagIsAnchor(text[opening[0]+len("(#"):]) {
			return true
		}
	}
	return false
}

// globFlagIsAnchor reports whether rest, the text after a `(#`, is the anchor
// of a Markdown link (`](#the-startup-hold)`) and no list of flags: letters,
// digits, `_` and `-` alone up to a `)`, one of which no flag list holds, with
// no `q` before it. zsh refuses such a list as a bad pattern under
// extendedglob, and without it the group is the text it spells. Anything else
// is taken for a flag, the refusing side: no `)`, and a quote, a backslash, a
// `|`, a blank or an expansion before it.
func globFlagIsAnchor(rest string) bool {
	anchor, _, closed := strings.Cut(rest, ")")
	if !closed {
		return false
	}
	for _, character := range anchor {
		if !anchorCharacter(character) {
			return false
		}
	}
	other := strings.TrimLeft(anchor, globFlagCharacters)
	if other == "" {
		return false
	}
	return other[0] != 'q'
}

// anchorCharacter reports a character of a link anchor globFlagIsAnchor reads:
// a character of a name (nameCharacter) that is no `.` and no wildcard.
func anchorCharacter(character rune) bool {
	if strings.ContainsRune(".*?", character) {
		return false
	}
	return nameCharacter(character)
}

// globFlagSpelled reports whether text opens a zsh globbing flag as zsh reads
// it: as written, or once its line continuations are joined, alone or with
// its quotes and backslashes dropped too, so a quoted body's
// `(#\<newline>a1)` and `(#""a1)` open one. In a text that holds
// substitutionMark every globFlagOpening counts, since an expansion may write
// the flag beside what reads as an anchor.
func globFlagSpelled(text string) bool {
	opened := globFlagOpened
	if strings.Contains(text, substitutionMark) {
		text = strings.ReplaceAll(text, substitutionMark, "")
		opened = globFlagOpening.MatchString
	}
	if opened(text) {
		return true
	}
	joined := withoutLineContinuations(text)
	if opened(joined) {
		return true
	}
	return opened(shellUnquoted(joined))
}

// globFlagText is the opening of a flag, written in front of a text whose
// flag the hook read elsewhere, for ownerRecordFlaggedNamed to judge it.
const globFlagText = "(#a)"

// wordHoldsGlobFlag reports whether a part of word is a zsh globbing flag the
// bash parser read as an extended glob: `*(#a1)tmx` parses as the extended
// glob `*(...)` with the pattern `#a1`, which readWordMarking replaces with
// substitutionMark, so the word's text never holds the `(#`. Any extended
// glob whose pattern starts with `#` counts, the refusing side.
func wordHoldsGlobFlag(word *syntax.Word) bool {
	for _, part := range word.Parts {
		glob, isGlob := part.(*syntax.ExtGlob)
		if !isGlob {
			continue
		}
		if glob.Pattern == nil {
			continue
		}
		// zsh reads `*(""#a1)` and a continued `*(\<newline>#a1)` as the flag,
		// so the prefix is judged after continuations and quotes drop; a
		// `\#` it also reads as one is the refusing side.
		if strings.HasPrefix(shellUnquoted(withoutLineContinuations(glob.Pattern.Value)), "#") {
			return true
		}
	}
	return false
}

// ownerRecordSegments reports whether the segments of a cleaned path hold
// those of ownerRecordsDir in a row. A glob's segment holds one when it
// matches as path.Match or as bash matches it (segmentMatches), so `tmp/*`,
// `tmp/spec-desig[n]`, `tmp/spec-desig[!x]` and `tmp/spec-desig[[:alpha:]]`
// reach the directory, and a segment neither can read is read as matching,
// unless it stands before a slash and cannot end the name beside it
// (segmentEndsElsewhere), or is the last and cannot open it
// (segmentStartsElsewhere).
func ownerRecordSegments(segments []string, pattern bool) bool {
	_, _, matched := ownerRecordSegmentsMatched(segments, pattern)
	return matched
}

func ownerRecordSegmentsMatched(segments []string, pattern bool) (string, string, bool) {
	directory := strings.Split(ownerRecordsDir, "/")
	for at := 0; at+len(directory) <= len(segments); at++ {
		if segmentsMatch(segments[at:at+len(directory)], directory, pattern) {
			return segments[at], segments[at+1], true
		}
	}
	return "", "", false
}

// segmentsMatch reports whether each segment matches the name beside it:
// equal, or for a glob, matched (segmentMatches). Every segment but the last
// stands before a slash, since the next one follows it in the path.
func segmentsMatch(segments, names []string, pattern bool) bool {
	for index, segment := range segments {
		if !pattern {
			if segment != names[index] {
				return false
			}
			continue
		}
		if !segmentMatches(segment, names[index], index+1 < len(names)) {
			return false
		}
	}
	return true
}

// ownerRecordWrite answers the first redirection of an admitted line that can
// write under the records directory, in words a refusal carries, and "" when
// none can: any write on a line that runs a cd, whose relative target may then
// lie there, a target the shell builds at run time, and a target that names
// the directory.
func ownerRecordWrite(command string, line readerLine, starts []string) string {
	moves := slices.ContainsFunc(line.commands, func(each lineCommand) bool { return each.words[0] == "cd" })
	reader := readerWalk{source: command}
	for _, redirect := range line.writes {
		written := "`" + reader.text(redirect) + "`"
		if moves {
			return written + ", a write on a line that changes directory, so a relative target may lie there"
		}
		value, err := readWord(redirect.Word)
		if err != nil {
			return written + ", a write whose target the hook cannot read"
		}
		if value.expands {
			return written + ", a write whose target the shell builds at run time"
		}
		if ownerRecordValueNamedReason(value.text, false, starts) != "" {
			return written + ", which writes there"
		}
		if linkedTarget(value.text, starts) {
			return written + ", a write through a link that leads into it or to a descriptor path"
		}
		if aliasTarget(value.text, starts) {
			return written + ", a write through a descriptor or process path, which reopens whatever file it points at"
		}
	}
	return ""
}

// linkMax bounds the links linkedTarget follows, as the kernel bounds a
// path lookup (40 links).
const linkMax = 40

// linkedTarget reports whether a write target, read from any of starts,
// passes through a symlink that leads into the records directory or to a
// path aliasTarget refuses: `ln -s /proc/self/fd/0 /tmp/s` made earlier turns
// `> /tmp/s` into a write of whatever the line opened as its input.
func linkedTarget(text string, starts []string) bool {
	for _, start := range starts {
		resolved := text
		if !path.IsAbs(resolved) {
			resolved = start + "/" + resolved
		}
		followed, linked := followLinks(resolved)
		if !linked {
			continue
		}
		// The followed path is absolute, so the start it is read from is moot.
		if ownerRecordValueNamedReason(followed, false, []string{"/"}) != "" {
			return true
		}
		if aliasTarget(followed, []string{"/"}) {
			return true
		}
	}
	return false
}

// followLinks resolves an absolute path as the kernel does, one component
// at a time: a symlink is replaced by its target, and `..` climbs from the
// directory reached so far, so `/tmp/l/../away.md` with `/tmp/l` a link to
// `judged/` in the records reaches the records. It reports whether it met a
// link. It stops at the first component that does not exist, appending the
// rest as typed, at a target under /dev/ or /proc/, which aliasTarget judges
// by its spelling, and past linkMax links, where it reports a link so the
// caller judges the path rather than passing it.
func followLinks(absolute string) (string, bool) {
	pending := strings.Split(absolute, "/")
	reached := "/"
	linked := false
	hops := 0
	for len(pending) > 0 {
		segment := pending[0]
		pending = pending[1:]
		if segment == "" {
			continue
		}
		if segment == "." {
			continue
		}
		if segment == ".." {
			reached = path.Dir(reached)
			continue
		}
		candidate := path.Join(reached, segment)
		info, err := os.Lstat(candidate)
		// refuse-by-default: guards linkedTarget -- a component that does not exist holds no link, and the rest is judged by its spelling
		if err != nil {
			return path.Join(append([]string{candidate}, pending...)...), linked
		}
		if info.Mode()&os.ModeSymlink == 0 {
			reached = candidate
			continue
		}
		hops++
		if hops > linkMax {
			return candidate, true
		}
		target, err := os.Readlink(candidate)
		// refuse-by-default: guards linkedTarget -- a link that cannot be read is judged by its spelling, which aliasTarget and ownerRecordValueNamed still read
		if err != nil {
			return path.Join(append([]string{candidate}, pending...)...), linked
		}
		linked = true
		if path.IsAbs(target) {
			reached = "/"
		}
		pending = append(strings.Split(target, "/"), pending...)
		joined := path.Join(append([]string{reached}, pending...)...)
		if strings.HasPrefix(joined, "/dev/") {
			return joined, true
		}
		if strings.HasPrefix(joined, "/proc/") {
			return joined, true
		}
	}
	return reached, linked
}

// aliasTarget reports whether a write target, read from any of starts, lies
// under /dev/ other than /dev/null, or under /proc/: `/dev/stdin`,
// `/dev/fd/3` and `/proc/self/cwd/x` reopen the file a descriptor or the
// working directory points at, which the line may have opened in the records.
func aliasTarget(text string, starts []string) bool {
	for _, start := range starts {
		resolved := text
		if !path.IsAbs(resolved) {
			resolved = start + "/" + resolved
		}
		resolved = path.Clean(resolved)
		if resolved == "/dev/null" {
			continue
		}
		if strings.HasPrefix(resolved, "/dev/") {
			return true
		}
		if strings.HasPrefix(resolved, "/proc/") {
			return true
		}
	}
	return false
}

// leCommandNames are the spellings of the le launcher a line runs it by.
var leCommandNames = []string{"./le", "le", "bin/le", "./bin/le"}

// ownerRecordAdmission is the admission of a line that names the records
// directory, read from starts: a `./le commit create` call, which writes its
// message and script under tmp/commit-*, never here, so a subject or body that
// names the directory is data; a plain le call (plainLeCall); and what
// readerAdmit admits. Every other command is refused, since on such a line it
// could be handed the path.
func ownerRecordAdmission(starts []string) commandAdmission {
	return func(command lineCommand) string {
		if leCommitCreate(command) {
			return commitCreatePaths(command, starts)
		}
		if !oneOf(command.words[0], leCommandNames...) {
			return readerAdmit(command)
		}
		return plainLeCall(command, starts)
	}
}

// plainLeCall admits an le call with no assignment in front, no word the shell
// expands, no word that names the records directory, and no program it carries
// (leroot.CarriedArgv: `./le job run ... command <program>`, `./le exec`). A
// carried program is handed the line's data through its input, a file the
// line wrote, or a here-document, none of which its words spell, so a carrier
// is refused on a line that names the directory; any other le action runs as
// itself, and only Thomas's terminal or the judge action writes a record. The
// launcher is matched by its spelling: after a literal cd, `./le` is whatever
// program stands there, the residue of a script whose own text names the path.
func plainLeCall(command lineCommand, starts []string) string {
	written := "`" + strings.Join(command.sources, " ") + "`"
	if len(command.call.Assigns) != 0 {
		return written + ", an le call behind an assignment that changes what it runs"
	}
	if slices.Contains(command.expands, true) {
		return written + ", an le call with a word the shell expands, which can carry the path to a command it runs"
	}
	if _, _, carried := leroot.CarriedArgv(command.words[1:]); carried {
		return written + ", an le action that runs a program it is handed, which the line's input or files can hand the path"
	}
	if leroot.ForwardingLine(command.words[1:]) {
		return written + ", an le area that forwards its words to another program, which the line's input or files can hand the path"
	}
	for _, word := range command.words[1:] {
		if ownerRecordValueNamedReason(word, false, starts) != "" {
			return written + ", an le call that names a path there, which an action such as `./le job run` hands to a command"
		}
	}
	return ""
}

// leFedByLine answers the first statement of a parsed line where an le call
// receives the line's own data, in words a refusal carries, and "" when none
// does: an le call on the right of a pipe, or under a statement whose input
// redirection, here-document or here-string feeds it. An le action that runs
// a program hands that program its input, so on a line that names the records
// directory the data a reader printed is a path a writer can be handed.
func leFedByLine(command string, parse commandParse) string {
	reader := readerWalk{source: command}
	fed := ""
	syntax.Walk(parse.file, func(node syntax.Node) bool {
		if fed != "" {
			return false
		}
		switch node := node.(type) {
		case *syntax.BinaryCmd:
			if pipeOperator(node.Op) && holdsLeCall(node.Y) {
				fed = "`" + reader.text(node) + "`, an le call fed by a pipe"
			}
		case *syntax.Stmt:
			if inputRedirected(node) && holdsLeCall(node.Cmd) {
				fed = "`" + reader.text(node) + "`, an le call fed by an input redirection"
			}
		}
		return fed == ""
	})
	return fed
}

// pipeOperator reports whether a binary command is a pipe, `|` or `|&`.
func pipeOperator(operator syntax.BinCmdOperator) bool {
	// A predicate over the two pipe operators; `&&` and `||` are not pipes.
	//exhaustive:ignore
	switch operator {
	case syntax.Pipe, syntax.PipeAll:
		return true
	}
	return false
}

// inputRedirected reports whether a statement reads its input from a
// redirection: a file, a descriptor, a here-document or a here-string.
func inputRedirected(statement *syntax.Stmt) bool {
	for _, redirect := range statement.Redirs {
		//exhaustive:ignore
		switch redirect.Op {
		// A projection onto the operators that open an input; the others
		// only write.
		case syntax.RdrIn, syntax.RdrInOut, syntax.DplIn, syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc:
			return true
		}
	}
	return false
}

// holdsLeCall reports whether a node holds a simple command whose command
// word is one of leCommandNames.
func holdsLeCall(node syntax.Node) bool {
	if node == nil {
		return false
	}
	holds := false
	syntax.Walk(node, func(inner syntax.Node) bool {
		if holds {
			return false
		}
		call, isCall := inner.(*syntax.CallExpr)
		if !isCall {
			return true
		}
		if len(call.Args) == 0 {
			return true
		}
		value, err := readWord(call.Args[0])
		// refuse-by-default: guards leFedByLine -- a command word readWord cannot read is outside the reader set, and the reader walk has already refused its line
		if err != nil {
			return true
		}
		holds = oneOf(value.text, leCommandNames...)
		return !holds
	})
	return holds
}

// commitCreatePathKeywords are the `./le commit create` keywords whose value
// is a path the action reads or writes, with how many words each takes.
var commitCreatePathKeywords = map[string]int{"script": 1, "body-file": 1, "file-list": 1, "remove-list": 1, "hunks": 2}

// commitCreatePaths admits a `./le commit create` call whose path values
// (commitCreatePathKeywords) name no path in the records directory. Its other
// words are message text and file names, which may name the directory as data.
func commitCreatePaths(command lineCommand, starts []string) string {
	for index := 3; index < len(command.words); index++ {
		count := commitCreatePathKeywords[command.words[index]]
		for offset := 1; offset <= count; offset++ {
			if index+offset >= len(command.words) {
				break
			}
			if ownerRecordValueNamedReason(command.words[index+offset], false, starts) != "" {
				return "`" + strings.Join(command.sources, " ") + "`, a commit whose path value lies in the records directory"
			}
		}
	}
	return ""
}

// leCommitCreate reports whether command is `./le commit create`, its three
// words typed literally.
func leCommitCreate(command lineCommand) bool {
	if len(command.words) < 3 {
		return false
	}
	if slices.Contains(command.expands[:3], true) {
		return false
	}
	if !oneOf(command.words[0], leCommandNames...) {
		return false
	}
	if command.words[1] != "commit" {
		return false
	}
	return command.words[2] == "create"
}

// ownerRecordLineVerdict is the refusal of a shell line: ownerRecordBlockVerdict,
// and the way out for a line that reaches no record, whose code the hook read as
// a path there.
func ownerRecordLineVerdict(what, trigger string) *verdict {
	refusal := ownerRecordBlockVerdict(what, trigger)
	refusal.message += "\n  false alarm (nothing on the line reaches that directory): change the file with the Write or Edit tool," +
		" or write the script to a file with `cat` in one call and run it in the next"
	return refusal
}

// ownerRecordBlockVerdict is the refusal both guards print: what, why, and the
// command to hand Thomas.
func ownerRecordBlockVerdict(what, trigger string) *verdict {
	lines := []string{
		red + bold + "BLOCKED: tmp/spec-design/ holds Thomas's approvals, written only by ./le spec design and ./le rfc scope" + reset,
		"  refused: " + what,
	}
	if trigger != "" {
		lines = append(lines, "  trigger: "+trigger)
	}
	lines = append(lines,
		"  why: an approval record admits a spec's claim and a scope receipt admits an RFC, so only Thomas's terminal or the judge action may write one",
		"  fix: hand Thomas the command to run from his own terminal, for a design:",
		"    ./le spec design approve spec <spec-path> words \"<what he said>\"",
		"  or for the scope of an RFC:",
		"    ./le rfc scope stem <stem> profile <name or none> use \"<what Ze's code does under the RFC>\" words \"<his decision>\"",
		"  or, for a judge verdict, run ./le spec design judge from the judge agent",
	)
	return &verdict{2, strings.Join(lines, "\n")}
}
