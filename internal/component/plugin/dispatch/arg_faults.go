// Design: docs/architecture/api/commands.md -- every route validates
// Related: command.go -- Dispatch, which restates a list of faults before the selector guard
// Related: incomplete.go -- writeSelectorRefusal and writeSelectedPath, the selector forms used here
//
// arg_faults.go restates command.ValidateArgs's list of faults with what the
// dispatcher knows and the definitions do not: where the command's selector is
// typed, and the line that supplies a missing one. The fix line itself is
// command.ArgumentFaults.RestatedForLine's, the same on every route.

package dispatch

import (
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// selectorMissing stands in a list of faults for the missing selector of a
// command that requires one. In a list it reads as the selector guard's line
// (writeSelectorRefusal), so the list names the line that supplies the
// selector. Alone, the refusal is its Problem, the command that requires a
// selector, then the missing argument's own Why, which says what a selector
// can be. It unwraps to the *command.MissingArgumentError it replaces, so
// errors.As still finds that. Immutable, safe for concurrent use.
type selectorMissing struct {
	missing *command.MissingArgumentError
	problem string
	refusal string
}

// Error answers the guard's refusal text, the line a list of faults names.
func (e *selectorMissing) Error() string {
	return e.refusal
}

// Problem answers the first line of a refusal that names this fault alone.
func (e *selectorMissing) Problem() string {
	return e.problem
}

// Why answers the missing selector's declared purpose, as the missing
// argument states it.
func (e *selectorMissing) Why() string {
	return e.missing.Why()
}

// Unwrap answers the missing argument this line names.
func (e *selectorMissing) Unwrap() error {
	return e.missing
}

// restateArgumentFaults answers faults, the list command.ValidateArgs refused
// matchedCmd's line with (several faults, one value its leaf refuses, or one
// missing mandatory argument), as
// the operator should read it. A value fault names matchedCmd's path before its
// argument, and the fix writes the value that replaces it.
//
// The missing selector of a command that requires one is named by the guard's
// refusal, which gives the line that supplies it. The fix line is chosen by
// command.ArgumentFaults.RestatedForLine, the one function every route calls,
// so a list of only missing arguments reads the same here as on every model
// route: the whole command to type. What the dispatcher adds is the head of
// that line, the path with the selector where Dispatch reads it
// (writeSelectedPath), `<selector>` when it is one of the missing; the adopted
// token is written there, so it is not written a second time among the typed
// tokens.
//
// args are the tokens after the command path, bindings the inline values
// the path matcher consumed, and adopted the token of args Dispatch took as
// that selector ("" when it took none).
func restateArgumentFaults(matchedCmd *Command, faults *command.ArgumentFaults, args []string, bindings map[string]string, adopted string) *command.ArgumentFaults {
	selectorLine := ""
	if matchedCmd.RequiresSelector {
		var tb textbuf.Buffer
		writeSelectorRefusal(&tb, matchedCmd)
		selectorLine = tb.String()
	}

	selectorAbsent := false
	for _, fault := range faults.Faults() {
		missing, ok := errors.AsType[*command.MissingArgumentError](fault)
		if ok && missing.Leaf == SelectorLeaf {
			selectorAbsent = true
		}
	}

	var head textbuf.Buffer
	placedToken, placedLeaf := "", ""
	selector := bindings[SelectorLeaf]
	switch {
	case selectorAbsent:
		writeMissingSelectorHead(&head, matchedCmd, bindings)
		placedLeaf = SelectorLeaf
	case selector != "":
		writeSelectedPath(&head, matchedCmd, selector)
		placedToken = adopted
	default:
		// No selector is held or missing: the command declares none, or the
		// operator typed it by keyword with a value its leaf refuses, which
		// stays among the tokens written after the path (placeSelector).
		head.Str(matchedCmd.Name)
	}
	return faults.RestatedForLine(func(fault error) error {
		missing, ok := errors.AsType[*command.MissingArgumentError](fault)
		if ok && missing.Leaf == SelectorLeaf && selectorLine != "" {
			return &selectorMissing{missing: missing, problem: selectorProblem(matchedCmd), refusal: selectorLine}
		}
		// A fault restated as nil keeps its own line (ArgumentFaults.Restated).
		return nil
	}, matchedCmd.Name, head.String(), args, placedToken, placedLeaf)
}

// writeMissingSelectorHead retains other values already consumed by the matcher:
// "send bgp withdraw id 7" leaves no trailing argument for the fix to copy.
// WriteInvocation places and quotes them according to the model. Only the
// diagnostic gets the credential placeholders; dispatch owns the original map.
func writeMissingSelectorHead(head *textbuf.Buffer, cmd *Command, bindings map[string]string) {
	writeSelectedPath(head, cmd, "<selector>")
	if len(bindings) == 0 {
		return
	}
	defs := command.InvocationArgs(cmd.ArgDefs)
	shown := make(map[string]string, len(bindings))
	for _, def := range defs {
		value, bound := bindings[def.Name]
		if !bound {
			continue
		}
		if redact.IsCredentialKeyword(def.Name) || redact.IsCredentialKeyword(def.Anchor) {
			value = redact.Placeholder
		}
		shown[def.Name] = value
	}
	path := strings.Fields(head.String())
	command.WriteInvocation(head, path, defs, shown)
}
