// Design: docs/architecture/testing/ci-format.md -- the compiled fixture API
// Related: constants.go -- the command paths of several words (checkConfigClaims, areaQEMU)

package fixture

import "strings"

// leArgv answers the argv an le run receives for a line whose first element
// holds a command path of several words, such as checkConfigClaims ("config
// claims"), split into one argv word per path word: the argv a shell hands le
// for `le config claims`. le resolves a command from whole argv words and
// never splits one (command.LookupLocalData,
// TestLookupLocalDataRequiresExactPathSegments), so the element unsplit names
// no command and le refuses it as unknown.
//
// Only the first element is split. Every later element is a word the command
// itself reads, and may hold a space on purpose, as the value "printf
// ui-proof" does in le-qemu-run-answers.
func leArgv(args []string) []string {
	if len(args) == 0 {
		return args
	}
	path := strings.Fields(args[0])
	if len(path) < 2 {
		return args
	}
	argv := make([]string, 0, len(path)+len(args)-1)
	argv = append(argv, path...)
	return append(argv, args[1:]...)
}
