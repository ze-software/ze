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
	"strings"

	"mvdan.cc/sh/v3/syntax"

	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// ownerRecordsDir is the directory of Thomas's design approvals, his away
// record and the judge's verdicts, written only by `./le spec design`.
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
// lies under tmp/spec-design/, where only `./le spec design` writes Thomas's
// approvals (spec-design-needs-owner-approval,
// AC-34). The path is judged in every checkout, a worktree's included,
// because each one's records admit its own claims.
func writeOwnerRecord(ctx context) *verdict {
	if !oneOf(ctx.tool, ownerRecordTools...) {
		return nil
	}
	if !ownerRecordPath.MatchString(filepath.ToSlash(absolutePath(ctx))) {
		return nil
	}
	return ownerRecordBlockVerdict("the " + ctx.tool + " of " + relativePath(ctx))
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
// name it. A line the hook cannot read from its tree is refused when it names
// the directory. A path built at run time hides from it: a variable, a
// substitution, ANSI-C quoting (`$'...'`), a cd whose target the shell expands
// (a tilde or `$CLAUDE_PROJECT_DIR` included), and a script whose own text
// names it. That residue is the wrapper ai/META-DECISIONS.md already bans. A
// write that reaches the directory through an ancestor or a link (`cp -r
// x/spec-design tmp/`, a symlink into it) names no path inside it and is not
// seen either: that is an open defect, not a wrapper, recorded in
// plan/journal/bash-guard-misses-a-command-shape.md.
func bashOwnerRecord(ctx context) *verdict {
	command := stringInput(ctx.input, "command")
	parse := ctx.commandParse()
	starts, placed := ownerRecordStarts(worktreeLineStart(ctx.root, ctx.payload.Cwd), parse)
	if !ownerRecordNamed(command, parse, starts, placed) {
		return nil
	}
	walk := readerWalk{source: command, admit: ownerRecordAdmission(starts), recordWrites: true}
	line, outside := judgeReaderWalk(command, parse, commandIdentityPrefix(ctx), walk)
	if outside != "" {
		return ownerRecordBlockVerdict("a shell line that names it and holds " + outside)
	}
	if written := ownerRecordWrite(command, line, starts); written != "" {
		return ownerRecordBlockVerdict(written)
	}
	if fed := leFedByLine(command, parse); fed != "" {
		return ownerRecordBlockVerdict(fed + ", on a line that names it, so a program the le action runs can be handed the path")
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

// ownerRecordNamed reports whether a line names the records directory: its
// text spells it (ownerRecordWord), or a word of its tree names it
// (ownerRecordWordNamed) read from one of starts. A line whose starts are not
// all placed is read as naming it, so a line with more cds than the hook
// follows is judged whole.
func ownerRecordNamed(command string, parse commandParse, starts []string, placed bool) bool {
	if ownerRecordWord.MatchString(command) {
		return true
	}
	if !parse.parsed() {
		// refuse-by-default: guards bashOwnerRecord -- a line with no tree is read by its text alone, and that text did not spell the directory
		return false
	}
	if !placed {
		return true
	}
	named := false
	syntax.Walk(parse.file, func(node syntax.Node) bool {
		if named {
			return false
		}
		if word, isWord := node.(*syntax.Word); isWord {
			named = ownerRecordWordNamed(word, starts)
		}
		return !named
	})
	return named
}

// ownerRecordWordNamed reports whether one word, as bash passes it, names the
// records directory: its value, or the value after an option's `=`, spells
// it or is a path or a pattern that reaches it from one of starts. A word bash
// expands in any way is read as a pattern made of its literal parts, so a glob
// that also carries a quote or a backslash (`"tmp"/*`, `tmp/spec\-desig?`)
// is matched, and each brace alternative is read (braceAlternatives).
func ownerRecordWordNamed(word *syntax.Word, starts []string) bool {
	value, err := readWord(word)
	// refuse-by-default: guards bashOwnerRecord -- a word readWord cannot read is ANSI-C or locale quoting, which bash decodes at run time, the residue bashOwnerRecord names; the line's text is still matched
	if err != nil {
		return false
	}
	texts := []string{value.text}
	if value.expands {
		alternatives, placed := braceAlternatives(value.text)
		// refuse-by-default: guards bashOwnerRecord -- true is the refusing side: a brace word the hook cannot expand is read as naming the directory, so its line is judged whole
		if !placed {
			return true
		}
		texts = alternatives
	}
	for _, text := range texts {
		if ownerRecordTextNamed(text, value.expands, starts) {
			return true
		}
	}
	return false
}

// ownerRecordTextNamed judges one reading of a word: the whole text, and the
// value after an option's `=`.
func ownerRecordTextNamed(text string, pattern bool, starts []string) bool {
	if ownerRecordValueNamed(text, pattern, starts) {
		return true
	}
	if !strings.HasPrefix(text, "-") {
		return false
	}
	_, optionValue, isOption := strings.Cut(text, "=")
	if !isOption {
		return false
	}
	return ownerRecordValueNamed(optionValue, pattern, starts)
}

// braceAlternativesMax bounds the readings braceAlternatives answers; a word
// with more is read as naming the directory rather than expanded further.
const braceAlternativesMax = 64

// braceAlternatives answers each word bash's brace expansion makes of text:
// `tmp/spec-{design,old}` is `tmp/spec-design` and `tmp/spec-old`. A group
// with no comma at its top level (`{n..n}`, a sequence) becomes `*`, which
// matches whatever the sequence makes. It answers false past
// braceAlternativesMax readings or an unbalanced brace it cannot place. The
// quoting is gone from text, so a quoted brace is expanded too, which can only
// add a reading.
func braceAlternatives(text string) ([]string, bool) {
	done := []string{}
	pending := []string{text}
	for len(pending) > 0 {
		if len(done)+len(pending) > braceAlternativesMax {
			return nil, false
		}
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		open := strings.IndexByte(current, '{')
		if open < 0 {
			done = append(done, current)
			continue
		}
		closing, commas := braceGroup(current, open)
		if closing < 0 {
			return nil, false
		}
		prefix, suffix := current[:open], current[closing+1:]
		if len(commas) == 0 {
			pending = append(pending, prefix+"*"+suffix)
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

// braceGroup answers the index of the brace that closes the group opening at
// open, and the commas at the group's own level; -1 when it never closes.
func braceGroup(text string, open int) (int, []int) {
	depth := 0
	var commas []int
	for index := open; index < len(text); index++ {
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
// checkout.
func ownerRecordValueNamed(text string, pattern bool, starts []string) bool {
	if ownerRecordWord.MatchString(text) {
		return true
	}
	for _, start := range starts {
		resolved := text
		if !path.IsAbs(resolved) {
			resolved = start + "/" + resolved
		}
		if ownerRecordSegments(strings.Split(path.Clean(resolved), "/"), pattern) {
			return true
		}
	}
	return false
}

// ownerRecordSegments reports whether the segments of a cleaned path hold
// those of ownerRecordsDir in a row. A glob's segment holds one when
// path.Match matches it, so `tmp/*` and `tmp/spec-desig[n]` reach the
// directory, and a segment path.Match cannot read is read as matching.
func ownerRecordSegments(segments []string, pattern bool) bool {
	directory := strings.Split(ownerRecordsDir, "/")
	for at := 0; at+len(directory) <= len(segments); at++ {
		if segmentsMatch(segments[at:at+len(directory)], directory, pattern) {
			return true
		}
	}
	return false
}

// segmentsMatch reports whether each segment matches the name beside it:
// equal, or for a glob, matched by path.Match.
func segmentsMatch(segments, names []string, pattern bool) bool {
	for index, segment := range segments {
		if !pattern {
			if segment != names[index] {
				return false
			}
			continue
		}
		matched, err := path.Match(segment, names[index])
		if err != nil {
			// A glob path.Match cannot read is judged rather than passed.
			continue
		}
		if !matched {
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
		if ownerRecordValueNamed(value.text, false, starts) {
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
		if ownerRecordValueNamed(followed, false, []string{"/"}) {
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
		if ownerRecordValueNamed(word, false, starts) {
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
			if ownerRecordValueNamed(command.words[index+offset], false, starts) {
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
	return slices.Equal(command.words[1:3], []string{"commit", "create"})
}

// ownerRecordBlockVerdict is the refusal both guards print: what, why, and the
// command to hand Thomas.
func ownerRecordBlockVerdict(what string) *verdict {
	return &verdict{2, strings.Join([]string{
		red + bold + "BLOCKED: tmp/spec-design/ holds Thomas's approvals, written only by ./le spec design" + reset,
		"  refused: " + what,
		"  why: an approval record admits a spec's claim, so only Thomas's terminal or the judge action may write one",
		"  fix: hand Thomas the command to run from his own terminal:",
		"    ./le spec design approve spec <spec-path> words \"<what he said>\"",
		"  or, for a judge verdict, run ./le spec design judge from the judge agent",
	}, "\n")}
}
