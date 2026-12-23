// Design: docs/contributing/running-commands.md -- "When another session cleans the cache under you"
// Related: rawheavy.go -- treeRawHeavy, the other guard that reads every parsed command
package hookruntime

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/le/heavytool"
)

// ze point: commands/directives/never-empty-the-shared-build-cache
// bashCacheEmpty refuses `go clean -cache`. Every session's builds share one Go
// build cache, so emptying it makes each of them compile the tree again, and
// fails the builds that are running. It reads the parsed line, so the words
// inside a quoted argument or a search pattern pass, and a line that does not
// parse is left to the shell, which refuses it too.
func bashCacheEmpty(ctx context) *verdict {
	if !lineEmptiesGoCache(stringInput(ctx.input, "command"), ctx.commandParse()) {
		return nil
	}
	return &verdict{2, red + bold + "✘ BLOCKED: go clean -cache empties the build cache every session shares" + reset + "\n" +
		"  -- Every other session then compiles the whole tree again, and a build running now fails.\n" +
		"  -- To free space: ./le scratch trim, then ./le scratch clean (removes only entries no running build may still open)\n" +
		"  -- To rerun a test Go answered from its cache: add -count=1 to that go test"}
}

// lineEmptiesGoCache reports whether a command of the line empties the cache:
// one typed directly, one le starts (leStarts), or one in the line a shell is
// handed (`bash -c '...'`). That line is one word of its command, so it is
// shorter, which bounds the recursion.
func lineEmptiesGoCache(command string, parse commandParse) bool {
	if !parse.parsed() {
		return false
	}
	for _, parsed := range everyCommand(command, parse.file.Stmts) {
		program := heavytool.Program(parsed.tokens)
		if emptiesGoCache(program) {
			return true
		}
		if started, ok := leStarts(program); ok && emptiesGoCache(heavytool.Program(started)) {
			return true
		}
		line, handed := heavytool.ShellCommand(parsed.tokens)
		if handed && lineEmptiesGoCache(line, parseCommandLine(line)) {
			return true
		}
	}
	return false
}

// leStarts answers the command that `le job run ... command <argv>` or
// `le exec <argv>` starts, and false for every other program.
func leStarts(program []string) ([]string, bool) {
	words, isLe := heavytool.LeWords(program)
	if !isLe {
		return nil, false
	}
	if len(words) < 2 {
		return nil, false
	}
	if words[0] == execCommand {
		return words[1:], true
	}
	if words[0] != "job" {
		return nil, false
	}
	at := slices.Index(words, "command")
	if at < 0 {
		return nil, false
	}
	return words[at+1:], true
}

// emptiesGoCache reports whether a command's words, from its program on, are a
// `go clean` that removes the build cache. A -C flag, which the go command
// takes only in front of the subcommand, is read past.
func emptiesGoCache(words []string) bool {
	if len(words) == 0 {
		return false
	}
	if filepath.Base(words[0]) != "go" {
		return false
	}
	words = words[1:]
	if len(words) > 2 && words[0] == "-C" {
		words = words[2:]
	}
	if len(words) != 0 && strings.HasPrefix(words[0], "-C=") {
		words = words[1:]
	}
	if len(words) == 0 {
		return false
	}
	if words[0] != "clean" {
		return false
	}
	for _, word := range words[1:] {
		if oneOf(strings.Replace(word, "--", "-", 1), "-cache", "-cache=true", "-cache=1") {
			return true
		}
	}
	return false
}
