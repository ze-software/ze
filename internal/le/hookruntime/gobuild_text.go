// Design: docs/architecture/core-design.md -- native Bash hook policy
// Related: gobuild.go -- parsed go build and go test judgment
// Related: bash.go -- bashRootBuild, the guard that renders this judgment
package hookruntime

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// goSubcommandCall matches a word-bounded `go build` or `go test` invocation
// in a line's text. Using zero-width word boundaries allows adjacent commands
// separated by `;` or `|` (`go build;go test -c ./x`) to both match.
var goSubcommandCall = regexp.MustCompile(`\bgo\s+(build|test)\b`)

// sessionBinPath matches a cleaned relative path under a session's bin/
// directory: tmp/session/YYYY-MM-DD-<id>/bin or a path beneath it.
var sessionBinPath = regexp.MustCompile(`^tmp/session/[0-9]{4}-[0-9]{2}-[0-9]{2}-[A-Za-z0-9._-]+/bin(?:/|$)`)

// goTestExtraValueFlags are the `go test` flags beyond goBuildValueFlags whose
// value is the next word when no `=` joins it to the flag.
var goTestExtraValueFlags = map[string]bool{
	"-bench": true, "-benchtime": true,
	"-blockprofile": true, "-blockprofilerate": true, "-count": true,
	"-coverprofile": true, "-cpu": true, "-cpuprofile": true,
	"-exec": true, "-fuzz": true, "-fuzzcachedir": true,
	"-fuzzminimizetime": true, "-fuzztime": true, "-list": true,
	"-memprofile": true, "-memprofilerate": true, "-mutexprofile": true,
	"-mutexprofilefraction": true, "-outputdir": true, "-parallel": true,
	"-run": true, "-shuffle": true, "-skip": true, "-timeout": true,
	"-trace": true, "-vet": true,
}

// goTestTakesValue reports whether a normalized single-dash flag to `go test`
// consumes the next argument when not joined with `=`.
func goTestTakesValue(name string) bool {
	if goBuildValueFlags[name] {
		return true
	}
	if goTestExtraValueFlags[name] {
		return true
	}
	if bare, prefixed := strings.CutPrefix(name, "-test."); prefixed {
		return goTestExtraValueFlags["-"+bare]
	}
	return false
}

// parseGoTest reads the arguments after `go test` up to `-args` or `--args`,
// returning the build-relevant arguments and whether `-c` is enabled. Arguments
// after `--` are collected as packages. A flag spelled with two dashes is the
// same flag, as the go command reads it.
func parseGoTest(arguments []string) (goBuildArgs, bool) {
	var args goBuildArgs
	compile := false
	for index := 0; index < len(arguments); index++ {
		argument := arguments[index]
		if argument == "--" {
			args.packages = append(args.packages, arguments[index+1:]...)
			break
		}
		if oneOf(argument, "-args", "--args") {
			break
		}
		if !strings.HasPrefix(argument, "-") {
			args.packages = append(args.packages, argument)
			continue
		}
		if argument == "-" {
			args.packages = append(args.packages, argument)
			continue
		}
		name, value, joined := strings.Cut(strings.TrimPrefix(argument, "-"), "=")
		name = "-" + strings.TrimPrefix(name, "-")
		if !joined && goTestTakesValue(name) && index+1 < len(arguments) {
			index++
			value = arguments[index]
		}
		switch name {
		case "-c":
			if !joined {
				compile = true
				continue
			}
			enabled, err := strconv.ParseBool(value)
			compile = err != nil || enabled
		case "-o":
			args.output, args.hasOutput = value, true
		case "-C":
			args.directory = value
		case goFlagTags:
			args.tags = strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' })
		case goFlagToolexec, goFlagOverlay, goFlagModfile:
			args.textJudged = true
		}
	}
	return args, compile
}

// judgeGoTest decides whether a compiling `go test` (`-c` or `-o`) writes its
// test binary inside bin/ or tmp/session/<id>/bin/. Unlike `go build`, `go
// test -c` writes a `<pkg>.test` binary for library packages and multiple
// packages alike, so it requires `-o` inside an allowed bin/ directory.
func judgeGoTest(checkout buildCheckout, args goBuildArgs) (goBuildOutcome, string) {
	for _, pattern := range args.packages {
		if wholeTreePattern(checkout, args, pattern) {
			return goBuildWholeTree, adviceLine("`"+pattern+"` compiles every package of the module, which is the release check's job, never a session's.") +
				adviceLine("Use: ./le repo changed scope print both, then compile only the packages it names")
		}
	}
	use := goTestOutputAdvice(checkout, args)
	if args.hasOutput {
		inBin, resolved := outputInBin(checkout, args)
		if inBin {
			return goBuildAllowed, ""
		}
		if !resolved {
			return goBuildTestBinary, adviceLine("-o "+args.output+" cannot be resolved: it holds a character the shell expands, a link the hook cannot resolve, or it is relative to a directory a cd moved to that the hook cannot follow.") +
				adviceLine("Use: run it from the checkout root, or name the directory with -C: go test -C <dir> -c -o <path to bin/> <packages>")
		}
		return goBuildTestBinary, adviceLine("-o "+args.output+" writes the test binary outside bin/ and tmp/session/<id>/bin/.") + use
	}
	return goBuildTestBinary, adviceLine("Without -o, `go test -c` writes <pkg>.test directly into the working directory.") + use
}

// goTestOutputAdvice formats the two allowed output paths for `go test -c`:
// bin/<name>.test and tmp/session/<id>/bin/<name>.test (or the directory form
// when compiling multiple packages).
func goTestOutputAdvice(checkout buildCheckout, args goBuildArgs) string {
	target := outputName(checkout, args)
	if oneOf(target, ".", "..", "/") {
		target = "<name>"
	}
	binPath := "bin/" + target + ".test"
	sessionPath := "tmp/session/<id>/bin/" + target + ".test"
	multi := len(args.packages) > 1
	if len(args.packages) == 1 && strings.HasSuffix(args.packages[0], "/...") {
		multi = true
	}
	if multi {
		binPath = "bin/"
		sessionPath = "tmp/session/<id>/bin/"
	}
	pkgs := strings.Join(args.packages, " ")
	if pkgs == "" {
		pkgs = "./<pkg>"
	}
	return adviceLine("Use: go test -c -o "+binPath+" "+pkgs) +
		adviceLine("Or:  go test -c -o "+sessionPath+" "+pkgs)
}

// goBuildText judges a line by its text: every `go build` and every compiling
// `go test` (`-c` or `-o`) in the command is inspected independently. A line
// naming -toolexec, -overlay or -modfile is refused whatever its output; a
// `go build` with a `...` pattern or a compiling `go test` over the whole tree
// is refused; and every build or compiling test must pass an explicit literal
// `-o` resolving inside bin/ or tmp/session/<id>/bin/ with no `..` traversal.
func goBuildText(command string) (goBuildOutcome, string) {
	matches := goSubcommandCall.FindAllStringSubmatchIndex(command, -1)
	if len(matches) == 0 {
		return goBuildAllowed, ""
	}
	for _, match := range matches {
		goStart, subStart, subEnd := match[0], match[2], match[3]
		subcommand := command[subStart:subEnd]
		flags := textGoFlags(command, goStart)
		tokens := goTextTailTokens(command, goStart, subEnd)
		arguments := slices.Concat(flags, tokens)
		if subcommand == "build" {
			outcome, advice := judgeGoBuildText(command, arguments)
			if outcome != goBuildAllowed {
				return outcome, advice
			}
			continue
		}
		outcome, advice := judgeGoTestText(command, arguments)
		if outcome != goBuildAllowed {
			return outcome, advice
		}
	}
	return goBuildAllowed, ""
}

// judgeGoBuildText judges one `go build` occurrence on the text fallback path.
func judgeGoBuildText(command string, arguments []string) (goBuildOutcome, string) {
	if match := goBuildToolchainFlag.FindStringSubmatch(command); match != nil {
		flag := "-" + match[1]
		return goBuildToolchain, strings.TrimSuffix(adviceLine("`"+flag+"` "+goBuildToolchainEffect[match[1]]+
			", so the hook cannot tell what the build runs or writes. Drop the flag and build into bin/.")+
			adviceLine("Use: go build -o bin/<name> ./cmd/<name>"), "\n")
	}
	if goBuildTextWholeTree.MatchString(command) {
		// The text cannot tell `./...` from `./internal/x/...`, so the advice
		// names a tree of packages and not the module's whole tree.
		return goBuildWholeTree, strings.TrimSuffix(adviceLine("A `...` pattern compiles every package under its directory. "+
			"A session builds only the packages its change reaches, and the module's whole tree is the release check's job.")+
			adviceLine("Use: ./le repo changed scope print both, then go build only the packages it names"), "\n")
	}
	args := parseGoBuild(arguments)
	if args.directory == "" && args.hasOutput && textBinOutput(args.output) {
		return goBuildAllowed, ""
	}
	return goBuildBinary, strings.TrimSuffix(adviceLine("Use: go build -o bin/<name> ./cmd/<name>"), "\n")
}

// judgeGoTestText judges one `go test` occurrence on the text fallback path.
func judgeGoTestText(command string, arguments []string) (goBuildOutcome, string) {
	args, compile := parseGoTest(arguments)
	if !compile && !args.hasOutput {
		return goBuildAllowed, ""
	}
	if match := goBuildToolchainFlag.FindStringSubmatch(command); match != nil {
		flag := "-" + match[1]
		return goBuildToolchain, strings.TrimSuffix(adviceLine("`"+flag+"` "+goBuildToolchainEffect[match[1]]+
			", so the hook cannot tell what the build runs or writes. Drop the flag and write into bin/.")+
			adviceLine("Use: go test -c -o bin/<name>.test ./<pkg>"), "\n")
	}
	for _, pattern := range args.packages {
		if textWholeTreePattern(pattern) {
			return goBuildWholeTree, strings.TrimSuffix(adviceLine("`"+pattern+"` compiles every package of the module, which is the release check's job, never a session's.")+
				adviceLine("Use: ./le repo changed scope print both, then compile only the packages it names"), "\n")
		}
	}
	if args.directory == "" && args.hasOutput && textBinOutput(args.output) {
		return goBuildAllowed, ""
	}
	return goBuildTestBinary, strings.TrimSuffix(goTestTextAdvice(args), "\n")
}

// textWholeTreePattern reports whether a package pattern on the text fallback
// path names the whole module tree, including normalized `./...` spellings
// such as `./cmd/../...` and `.//...`.
func textWholeTreePattern(pattern string) bool {
	if oneOf(pattern, "./...", "...", "all") {
		return true
	}
	base, recursive := strings.CutSuffix(pattern, "/...")
	if !recursive {
		return false
	}
	return oneOf(path.Clean(base), ".", "/")
}

// goTestTextAdvice builds the refusal text for a compiling `go test` judged on
// the text fallback path.
func goTestTextAdvice(args goBuildArgs) string {
	reason := "Without -o, `go test -c` writes <pkg>.test directly into the working directory."
	if args.hasOutput {
		reason = "-o " + args.output + " writes the test binary outside bin/ and tmp/session/<id>/bin/."
	}
	if args.directory != "" {
		reason = "-C " + args.directory + " changes the directory `-o` resolves from, so the hook cannot place the test binary under the checkout's bin/."
	}
	return adviceLine(reason) + goTestOutputAdvice(buildCheckout{}, args)
}

// textBinOutput reports whether a `-o` path parsed from command text is a
// literal relative path under bin/ or tmp/session/<id>/bin/, with no shell
// expansion characters, no backslashes, and no `..` traversal components.
func textBinOutput(output string) bool {
	if output == "" {
		return false
	}
	if strings.ContainsAny(output, expandedPathCharacters) {
		return false
	}
	if strings.ContainsRune(output, '\\') {
		return false
	}
	if filepath.IsAbs(output) {
		return false
	}
	if slices.Contains(strings.Split(filepath.ToSlash(output), "/"), "..") {
		return false
	}
	return binOutput(output)
}

// outerQuoteAt reports the active single or double quote enclosing offset in
// command, or 0 when offset sits outside quotes.
func outerQuoteAt(command string, offset int) byte {
	var quote byte
	for i := 0; i < offset && i < len(command); i++ {
		c := command[i]
		if quote == '\'' {
			if c == '\'' {
				quote = 0
			}
			continue
		}
		if c == '\\' {
			if shellEscapes(command, i, quote) {
				i++
			}
			continue
		}
		if quote == 0 && (c == '\'' || c == '"') {
			quote = c
			continue
		}
		if quote == c {
			quote = 0
		}
	}
	return quote
}

// isRedirectAmpersand reports whether the `&` at text[index] is part of a
// shell redirection (`>&`, `<&`, `&>`, `&>>`) rather than a command separator.
func isRedirectAmpersand(text string, index int) bool {
	if index > 0 {
		prev := text[index-1]
		if prev == '>' {
			return true
		}
		if prev == '<' {
			return true
		}
	}
	return byteAt(text, index+1) == '>'
}

// escapedByBackslashes reports whether text[index] is preceded by an odd
// number of backslashes.
func escapedByBackslashes(text string, index int) bool {
	backslashes := 0
	for i := index - 1; i >= 0 && text[i] == '\\'; i-- {
		backslashes++
	}
	return backslashes%2 == 1
}

// unescapeDoubleQuote reverses one layer of bash double-quote escaping on a
// slice extracted from inside an outer double-quoted string.
func unescapeDoubleQuote(text string) string {
	if !strings.ContainsRune(text, '\\') {
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	for i := 0; i < len(text); i++ {
		if text[i] == '\\' && shellEscapes(text, i, '"') {
			if text[i+1] != '\n' {
				out.WriteByte(text[i+1])
			}
			i++
			continue
		}
		out.WriteByte(text[i])
	}
	return out.String()
}

// doubleQuotedBody extracts the portion of tail before the closing unescaped
// double quote and reverses one layer of bash double-quote escaping.
func doubleQuotedBody(tail string) string {
	for i := 0; i < len(tail); i++ {
		if tail[i] == '\\' && shellEscapes(tail, i, '"') {
			i++
			continue
		}
		if tail[i] == '"' {
			return unescapeDoubleQuote(tail[:i])
		}
	}
	return unescapeDoubleQuote(tail)
}

// textGoFlags extracts GOFLAGS flag tokens for the text fallback path: the
// hook's own environment first, then any GOFLAGS assignment appearing in the
// same statement before goStart.
func textGoFlags(command string, goStart int) []string {
	outer := outerQuoteAt(command, goStart)
	start := goStart
	for start > 0 {
		c := command[start-1]
		if outer != 0 && c == outer {
			if outer == '"' && escapedByBackslashes(command, start-1) {
				start--
				continue
			}
			break
		}
		if c == '&' && !isRedirectAmpersand(command, start-1) {
			break
		}
		if strings.IndexByte(";|(\n`", c) >= 0 {
			break
		}
		start--
	}
	segment := command[start:goStart]
	if outer == '"' {
		segment = unescapeDoubleQuote(segment)
	}
	flags := strings.Fields(os.Getenv("GOFLAGS"))
	for _, word := range shellWords(segment) {
		if value, found := strings.CutPrefix(word, "GOFLAGS="); found {
			flags = append(flags, strings.Fields(value)...)
		}
	}
	return flags
}

// goTextTailTokens splits the arguments after `go build` or `go test` up to
// the end of that command (an unquoted shell separator or the closing quote
// that opened before `go`). Each completed token has matched quotes stripped
// using bash's quoting rules; an unterminated quoted token at the end of the
// tail is omitted so it can never satisfy `-o`.
func goTextTailTokens(command string, goStart, tailStart int) []string {
	outer := outerQuoteAt(command, goStart)
	tail := command[tailStart:]
	switch outer {
	case '\'':
		if end := strings.IndexByte(tail, '\''); end >= 0 {
			tail = tail[:end]
		}
	case '"':
		tail = doubleQuotedBody(tail)
	}
	tokens := make([]string, 0, 8)
	var word strings.Builder
	hasWord := false
	var inner byte
	flush := func() {
		if hasWord {
			tokens = append(tokens, word.String())
			word.Reset()
			hasWord = false
		}
	}
	for i := 0; i < len(tail); i++ {
		c := tail[i]
		if inner != 0 {
			if inner == '\'' {
				if c == '\'' {
					inner = 0
					continue
				}
				word.WriteByte(c)
				continue
			}
			if c == '\\' {
				if shellEscapes(tail, i, inner) {
					word.WriteByte(tail[i+1])
					i++
					continue
				}
				word.WriteByte(c)
				continue
			}
			if c == '"' {
				inner = 0
				continue
			}
			word.WriteByte(c)
			continue
		}
		if c == '&' && !isRedirectAmpersand(tail, i) {
			flush()
			return tokens
		}
		if strings.IndexByte(";|)\n`", c) >= 0 {
			flush()
			return tokens
		}
		if strings.IndexByte(" \t\r", c) >= 0 {
			flush()
			continue
		}
		if c == '\\' {
			next := byteAt(tail, i+1)
			if next != 0 {
				word.WriteByte(next)
				hasWord = true
				i++
				continue
			}
			word.WriteByte(c)
			hasWord = true
			continue
		}
		if strings.IndexByte("'\"", c) >= 0 {
			inner = c
			hasWord = true
			continue
		}
		word.WriteByte(c)
		hasWord = true
	}
	if inner == 0 {
		flush()
	}
	return tokens
}
