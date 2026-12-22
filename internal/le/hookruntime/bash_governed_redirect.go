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
// holds a carriage return or NUL byte, does not parse, or parses into a tree
// that names fewer commands than bash runs (treeMisreadsLine): the parser
// drops `\r` before `\n` and every `\x00`, a comment that ends in a backslash
// starts a here-document body a line late, and a `$` before a
// backslash-newline hides a substitution, so a redirection bash runs has no
// node in the tree.
// The line as typed is judged first, so a line the `>` and `>>` routes
// refuse is refused whatever the other routes find. Every route judges the
// line also with the backslash-newlines bash joins removed
// (governedTextWrite), so an operator or a target split by one is read.
// Every route reads the line with awk's comparisons blanked
// (awkComparisonsMasked), so `cd plan/journal; awk 'NR>2{print $2}' f` is no
// write; identity is the caller's own identity line, "" for the main thread.
func governedLineWrite(root, command string, parse commandParse, identity string) bool {
	judged := awkComparisonsMasked(command, parse, identity)
	if governedTextWrite(root, judged, governedShellWrite) {
		return true
	}
	if strings.ContainsAny(command, "\r\x00") {
		return governedTextWrite(root, judged, governedUnparsedWrite)
	}
	if !parse.parsed() {
		return governedTextWrite(root, judged, governedUnparsedWrite)
	}
	if treeMisreadsLine(command, parse) != "" {
		return governedTextWrite(root, judged, governedUnparsedWrite)
	}
	plain, placed := governedPlainRedirects(judged, parse)
	if !placed {
		return governedTextWrite(root, judged, governedUnparsedWrite)
	}
	return governedTextWrite(root, plain, governedShellWrite)
}

// awkComparisonsMasked answers command with each `>` an awk program reads as
// a comparison written as a blank, so no text route reads it as a
// redirection: `NR>2` in `awk 'NR>2{print $2}' f` after a cd into plan/ read
// as a write of `2{print` there. Every other byte, and the whole line when any
// condition below fails, is left as typed, so the routes judge it as before.
//
// awk redirects output only inside an action, from a print or printf, so a
// `>` before the program's first `{` writes nothing: no action has begun.
// That text is blanked only when all of these hold, each read from the
// syntax tree alone; the reader set is never asked, so the guard never lifts
// on a reader line:
//   - the line holds no carriage return or NUL byte, parses into a tree the
//     hook trusts (treeMisreadsLine), and after the caller's identity line
//     (afterIdentityLine) nothing in it can give the name awk to another
//     program, set the PATH it is found on, or read the program back as text
//     (`"$_"`) for a shell to run (awkMaskDefeated);
//   - the call's command word is the literal `awk` with no assignment in
//     front (bareAwkCall);
//   - the word is the program argument (awkProgram), not an option's value,
//     so `-v 'c=echo x > y.md'` is still read;
//   - the word is exactly one single-quoted string, whose text the parser
//     placed at its offset;
//   - the text before its first `{` holds no `"`, no `@` (GNU awk's
//     strongly-typed regexp constants `@/.../` convert to strings), and
//     neither `system` nor `getline`, so no awk expression there hands a
//     command to a shell.
//
// A `>` inside an action (`{print > "x.md"}`) is never blanked. Each `>`
// becomes one blank, so every offset of the tree still indexes the line
// (governedPlainRedirects).
func awkComparisonsMasked(command string, parse commandParse, identity string) string {
	if strings.ContainsAny(command, "\r\x00") {
		return command
	}
	if !parse.parsed() {
		return command
	}
	if treeMisreadsLine(command, parse) != "" {
		return command
	}
	statements, outside := afterIdentityLine(command, parse.file.Stmts, identity)
	if outside != "" {
		return command
	}
	if awkMaskDefeated(statements) {
		return command
	}
	masked := []byte(command)
	for _, statement := range statements {
		syntax.Walk(statement, func(node syntax.Node) bool {
			call, isCall := node.(*syntax.CallExpr)
			if !isCall {
				return true
			}
			if !bareAwkCall(call) {
				return true
			}
			if program := awkProgram(call); program != nil {
				maskAwkPattern(masked, program)
			}
			return true
		})
	}
	return string(masked)
}

// awkNameBinders are the shell builtins and precommand modifiers, of bash and
// of zsh, that can bind a command name to other code (a function, an alias, a
// hashed path, a loaded module), set a variable such as PATH (including bash's
// `test -v 'a[PATH=0]'` and `[` array subscript evaluation, and zsh's
// `zformat` and `zregexparse`), wrap another binder (`noglob`, `nocorrect`,
// `repeat`), change an option that decides how a name is found, or run text
// or a file as code in the shell itself. Every other command runs in a
// process of its own, or is a builtin that binds no name and sets no
// variable, so it cannot change the program a later `awk` on the line runs.
// `.` is `source`; `r` is zsh's `fc -e -`.
var awkNameBinders = []string{
	".", "[", "alias", "autoload", "bind", "builtin", "command", "compgen",
	"complete", "declare", "disable", "emulate", "enable", evalCommand, execCommand,
	exportBuiltin, "fc", "float", "functions", "getln", "getopts", "hash",
	"integer", "let", "local", "mapfile", "nameref", "nocorrect", "noglob",
	"print", printfBuiltin, "private", "pushln", "r", "read", "readarray",
	"readonly", "repeat", "sched", setBuiltin, "setopt", "shopt", "source",
	testCommand, "trap", "typeset", "unalias", "unfunction", "unhash", "unset",
	"unsetopt", "vared", "wait", "zformat", "zmodload", "zparseopts",
	"zregexparse",
}

// awkMaskDefeated reports whether a line's statements hold anything that may
// make the name awk run another program, or hand the masked program to a
// shell as text, read from the tree. Only the node kinds awkNodeDefeatsMask
// lists as plain pass, so a loop variable, arithmetic, `[[`, a coprocess, a
// function, a declaration and any assignment (`PATH=x`, zsh's `path+=(x)`)
// each defeat the mask, as does a parameter that reads the line's own text
// back (`"$_"`, awkTextParams), a command word the shell expands, which may
// be any builtin, and a builtin of awkNameBinders.
func awkMaskDefeated(statements []*syntax.Stmt) bool {
	defeated := false
	for _, statement := range statements {
		syntax.Walk(statement, func(node syntax.Node) bool {
			if defeated {
				return false
			}
			defeated = awkNodeDefeatsMask(node)
			return !defeated
		})
	}
	return defeated
}

// awkNodeDefeatsMask judges one node of the tree for awkMaskDefeated: a node
// of a plain kind defeats nothing by itself, and every other kind defeats the
// mask.
func awkNodeDefeatsMask(node syntax.Node) bool {
	switch node := node.(type) {
	case *syntax.ParamExp:
		return awkParamDefeatsMask(node)
	case *syntax.CallExpr:
		if len(node.Args) == 0 {
			return false
		}
		value, err := readWord(node.Args[0])
		// refuse-by-default: guards awkComparisonsMasked -- true masks nothing, the refusing side: a command word the hook cannot read may be any builtin
		if err != nil {
			return true
		}
		if value.expands {
			return true
		}
		return slices.Contains(awkNameBinders, value.text)
	case *syntax.Redirect:
		return awkNamedDescriptor(node)
	case nil:
		// syntax.Walk calls its function with nil after each node's children.
		return false
	case *syntax.Stmt, *syntax.BinaryCmd, *syntax.Block, *syntax.Subshell, *syntax.CmdSubst,
		*syntax.Word, *syntax.Lit, *syntax.SglQuoted, *syntax.DblQuoted, *syntax.Comment:
		return false
	}
	// refuse-by-default: guards awkComparisonsMasked -- true masks nothing, the refusing side: every other kind of node (a loop, which binds its variable, `[[`, a case, a coprocess, a process substitution, and any kind the parser adds) is not read
	return true
}

// awkParamDefeatsMask reports whether a parameter expansion may assign, or
// read back text the line typed, so the masked program could reach a shell
// as text. Only a plain name (`$x`, `${x}`, `${#x}`) outside awkTextParams
// passes: an expansion with an operator, a slice, an index or a replacement,
// which can assign (`${PATH:=x}`, `${x:PATH=0}`, `${a[PATH=0]}`), an
// indirect one (`${!x}`), which reads whatever name the line holds, and every
// form of zsh or mksh the bash parser never builds (flags, a nested
// parameter, modifiers) each defeat the mask.
func awkParamDefeatsMask(expansion *syntax.ParamExp) bool {
	if expansion.Excl {
		return true
	}
	if expansion.Names != 0 {
		return true
	}
	if expansion.Exp != nil {
		return true
	}
	if expansion.Slice != nil {
		return true
	}
	if expansion.Index != nil {
		return true
	}
	if expansion.Repl != nil {
		return true
	}
	if awkParamOfZsh(expansion) {
		return true
	}
	if expansion.Param == nil {
		return true
	}
	return slices.Contains(awkTextParams, expansion.Param.Value)
}

// awkParamOfZsh reports whether an expansion carries a form of zsh or mksh:
// flags (`${(P)x}` is indirect), a nested parameter, modifiers, `${+x}`,
// mksh's `${%x}`, or an option override (`${=x}`, `${~x}`, `${^x}`).
func awkParamOfZsh(expansion *syntax.ParamExp) bool {
	if expansion.Flags != nil {
		return true
	}
	if expansion.NestedParam != nil {
		return true
	}
	if len(expansion.Modifiers) != 0 {
		return true
	}
	if expansion.IsSet {
		return true
	}
	if expansion.Width {
		return true
	}
	if expansion.Split != syntax.OptUnset {
		return true
	}
	if expansion.GlobSubst != syntax.OptUnset {
		return true
	}
	return expansion.RcExpand != syntax.OptUnset
}

// awkTextParams are the parameters whose value holds text the line typed, or
// names the shell whose command line holds it: `$_`, the last argument of
// the previous command, which is awk's program when it comes last
// (`awk 'echo hi>a.md' </dev/null; sh -c "$_"`); the string bash or zsh was
// started with, and the command bash runs; and the shell's own process id
// and its parent's, through which `ps -p $$` or `/proc/$$/cmdline` reads the
// line back.
var awkTextParams = []string{"_", "BASH_EXECUTION_STRING", "ZSH_EXECUTION_STRING", "BASH_COMMAND", "$", "PPID"}

// awkNamedDescriptor reports whether a redirection's descriptor is a name
// (`{PATH}>/dev/null`), which assigns the variable it names; a digit
// descriptor, or none, assigns nothing.
func awkNamedDescriptor(redirect *syntax.Redirect) bool {
	if redirect.N == nil {
		return false
	}
	return strings.Trim(redirect.N.Value, "0123456789") != ""
}

// bareAwkCall reports whether a call runs awk typed as its own name: a
// command word whose value is `awk` with nothing the shell expands in it, and
// no assignment in front.
func bareAwkCall(call *syntax.CallExpr) bool {
	if len(call.Assigns) != 0 {
		return false
	}
	if len(call.Args) == 0 {
		return false
	}
	value, err := readWord(call.Args[0])
	// refuse-by-default: guards awkComparisonsMasked -- false masks nothing, the refusing side: a command word the hook cannot read may name any program
	if err != nil {
		return false
	}
	if value.expands {
		return false
	}
	return value.text == awkCommand
}

// awkProgram answers the program argument of an awk call when it is exactly
// one single-quoted string, and nil otherwise. The program is the first
// argument after the options `-F` and `-v`, each with its value attached or as
// the next argument, and an optional `--`. Any other option (`-f`, which reads
// the program from a file, gawk's `-e` and `--source`, and every option the
// hook does not know) answers nil.
func awkProgram(call *syntax.CallExpr) *syntax.SglQuoted {
	arguments := call.Args[1:]
	for index := 0; index < len(arguments); index++ {
		value, err := readWord(arguments[index])
		// refuse-by-default: guards awkComparisonsMasked -- nil masks nothing, the refusing side: a word the hook cannot read may be any option, so the program is not placed
		if err != nil {
			return nil
		}
		// refuse-by-default: guards awkComparisonsMasked -- nil masks nothing, the refusing side: a word the shell expands may become any option
		if value.expands {
			return nil
		}
		option := value.text
		if option == "--" {
			return singleQuotedWord(arguments, index+1)
		}
		if !strings.HasPrefix(option, "-") {
			return singleQuotedWord(arguments, index)
		}
		if !awkValueOption(option) {
			return nil
		}
		if len(option) == len("-F") {
			// The value is the next argument, read as no program.
			index++
		}
	}
	return nil
}

// awkValueOption reports whether an argument is awk's `-F` or `-v`, with its
// value attached (`-F'|'`) or not.
func awkValueOption(option string) bool {
	if strings.HasPrefix(option, "-F") {
		return true
	}
	return strings.HasPrefix(option, "-v")
}

// singleQuotedWord answers the word at index of arguments when it is exactly
// one single-quoted string, not ANSI-C quoted, and nil otherwise.
func singleQuotedWord(arguments []*syntax.Word, index int) *syntax.SglQuoted {
	if index >= len(arguments) {
		return nil
	}
	parts := arguments[index].Parts
	if len(parts) != 1 {
		return nil
	}
	quoted, isQuoted := parts[0].(*syntax.SglQuoted)
	// refuse-by-default: guards awkComparisonsMasked -- nil masks nothing, the refusing side: a program that is not one single-quoted string may hold an expansion
	if !isQuoted {
		return nil
	}
	if quoted.Dollar {
		return nil
	}
	return quoted
}

// maskAwkPattern writes a blank over each `>` of an awk program's text before
// its first `{`, in masked, the line's bytes, when that text holds no `"`, no
// `@` (GNU awk strongly-typed regexp constants `@/.../` convert to strings in
// `system(@/.../)` or `@/.../ | getline`), and neither `system` nor `getline`,
// and the program's text stands at the offset the parser gave it.
func maskAwkPattern(masked []byte, program *syntax.SglQuoted) {
	pattern, _, _ := strings.Cut(program.Value, "{")
	if strings.ContainsAny(pattern, `"@`) {
		return
	}
	if strings.Contains(pattern, "system") {
		return
	}
	if strings.Contains(pattern, "getline") {
		return
	}
	start := int(program.Left.Offset()) + len("'")
	end := start + len(program.Value)
	if end > len(masked) {
		return
	}
	if string(masked[start:end]) != program.Value {
		return
	}
	for index := range len(pattern) {
		if pattern[index] == '>' {
			masked[start+index] = ' '
		}
	}
}

// governedTextWrite reports whether judge refuses a line read two ways: as
// typed (governedText), HEAD's reading, and with every backslash-newline bash
// joins removed (withoutLineContinuations), so a `>|` that such a newline
// splits from its target reads as `>| plan/a.md`. The joined text is read after
// the tree's offsets were used (governedPlainRedirects rewrites the raw line), so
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
