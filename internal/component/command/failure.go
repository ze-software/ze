// Design: docs/architecture/api/commands.md — per-command failure declarations
// Related: column_order.go — declarationRegistry holding per-command metadata
// Related: answer_shape.go — the sibling Stage 1 command-declaration channel
// Related: declared.go — offline join across the registry and compiled-in plugins

package command

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Bounds on declared command failure entries and their text fields. Shared
// across in-tree registration (RegisterFailures), Stage 1 plugin validation
// (validateFailureDecls), and compiled-tree tests.
const (
	MaxFailuresPerCommand  = 64
	MaxFailureMessageBytes = 512
	MaxFailureWhyBytes     = 512
	MaxFailureFixBytes     = 512
)

// CommandFailure declares one operational failure mode of a command: what the
// operator sees, an optional explanation of why it happens or matters, and the
// exact command or corrective action that fixes it without a leading "fix: "
// prefix.
type CommandFailure struct {
	Message string `json:"message"`
	Why     string `json:"why,omitempty"`
	Fix     string `json:"fix"`
}

// PluginFailures holds the failure modes a plugin declares for one command path
// at Stage 1.
type PluginFailures struct {
	Command  string
	Failures []CommandFailure
}

// failureRegistry holds the failure modes each command declares. Lookup uses
// exact normalized command paths via commandRegistry.get with no prefix
// inheritance: a handler's failures belong to that command alone.
var failureRegistry = newDeclarationRegistry("command failures",
	func(failures []CommandFailure) bool { return len(failures) == 0 })

// ValidateCommandFailures checks that a command's failure declarations obey
// Ze's cardinality, byte-length, one-line control-character, required-field,
// and uniqueness bounds.
//
// An empty slice is valid because failure declarations are optional. Every
// untrusted string echoed in a refusal is clamped through echoValue.
func ValidateCommandFailures(commandName string, failures []CommandFailure) error {
	if len(failures) == 0 {
		return nil
	}
	if normalizeCommand(commandName) == "" {
		return errors.New("command failures are declared for no command path")
	}
	if len(failures) > MaxFailuresPerCommand {
		return fmt.Errorf("command %q declares %d failures (max %d)",
			echoValue(commandName), len(failures), MaxFailuresPerCommand)
	}

	seen := make(map[CommandFailure]struct{}, len(failures))
	for i, failure := range failures {
		if err := validateFailureEntry(commandName, i, failure); err != nil {
			return err
		}
		if _, duplicate := seen[failure]; duplicate {
			return fmt.Errorf("command %q declares duplicate failure %d (%q)",
				echoValue(commandName), i, echoValue(failure.Message))
		}
		seen[failure] = struct{}{}
	}
	return nil
}

// validateFailureEntry checks the three text fields of one CommandFailure.
func validateFailureEntry(commandName string, index int, failure CommandFailure) error {
	if err := validateRequiredFailureField(commandName, index, "message", failure.Message, MaxFailureMessageBytes); err != nil {
		return err
	}
	if failure.Why != "" {
		if err := validateFailureText(failure.Why, MaxFailureWhyBytes); err != nil {
			return fmt.Errorf("command %q failure %d declares an invalid why: %w",
				echoValue(commandName), index, err)
		}
		if strings.TrimSpace(failure.Why) == "" {
			return fmt.Errorf("command %q failure %d declares a whitespace-only why",
				echoValue(commandName), index)
		}
	}
	return validateRequiredFailureField(commandName, index, "fix", failure.Fix, MaxFailureFixBytes)
}

// validateRequiredFailureField checks that a required failure text field is
// non-empty after trimming, within maxBytes, and free of control characters.
func validateRequiredFailureField(commandName string, index int, field, value string, maxBytes int) error {
	if value != "" {
		if err := validateFailureText(value, maxBytes); err != nil {
			return fmt.Errorf("command %q failure %d declares an invalid %s: %w",
				echoValue(commandName), index, field, err)
		}
	}
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("command %q failure %d declares an empty %s",
			echoValue(commandName), index, field)
	}
	return nil
}

// validateFailureText checks the byte-length bound and one-line control-character
// ban matching validateDeclaredText(textOneLine) in plugin/server/startup.go.
func validateFailureText(text string, maxBytes int) error {
	if len(text) > maxBytes {
		return fmt.Errorf("%d bytes (max %d)", len(text), maxBytes)
	}
	for i := range len(text) {
		c := text[i]
		if isFailureTextControlChar(c) {
			return fmt.Errorf("control character %#02x at byte %d", c, i)
		}
	}
	return nil
}

// isFailureTextControlChar reports whether c is a forbidden control byte
// (below 0x20 or DEL 0x7f). UTF-8 bytes >= 0x80 are permitted.
func isFailureTextControlChar(c byte) bool {
	if c < 0x20 {
		return true
	}
	return c == 0x7f
}

// RegisterFailures declares the operational failure modes of one or more
// built-in command paths from init().
//
// Passing no failures registers an empty floor for those paths, matching
// RegisterShape and RegisterColumns. Invalid declarations or conflicting
// non-empty declarations for the same path panic with "BUG:". Restating an
// identical declaration is a no-op.
func RegisterFailures(commands []string, failures ...CommandFailure) {
	stored := slices.Clone(failures)
	if len(stored) > 0 {
		if len(commands) == 0 {
			panic("BUG: command failures are declared for no command path")
		}
		for _, cmd := range commands {
			if err := ValidateCommandFailures(cmd, stored); err != nil {
				panic("BUG: " + err.Error())
			}
		}
	}
	failureRegistry.declare(commands, stored)
}

// FailuresForCommand returns the failure modes declared for the exact command
// path, or nil when none are declared. Failure declarations never inherit from
// ancestor paths. The returned slice is a defensive clone.
func FailuresForCommand(name string) []CommandFailure {
	failures, ok := failureRegistry.get(name)
	// refuse-by-default: guards DeclaredForCommand -- failure declarations are optional, so an absent entry means no declared failures
	if !ok {
		return nil
	}
	if len(failures) == 0 {
		return nil
	}
	return slices.Clone(failures)
}

// ResetFailuresForTest clears every declared command failure.
func ResetFailuresForTest() {
	failureRegistry.reset()
}

// EmptyFailuresForTest empties the failure registry for one test and returns a
// restore function that puts back everything it held, preserving init()
// declarations for other tests in the binary.
func EmptyFailuresForTest() func() {
	return failureRegistry.emptyForTest()
}

// commandFailuresFromDecls converts wire CommandFailureDecl slices into
// internal CommandFailure slices.
func commandFailuresFromDecls(decls []rpc.CommandFailureDecl) []CommandFailure {
	failures := make([]CommandFailure, len(decls))
	for i, d := range decls {
		failures[i] = CommandFailure{
			Message: d.Message,
			Why:     d.Why,
			Fix:     d.Fix,
		}
	}
	return failures
}

// PluginFailuresFromDecls converts Stage 1 CommandDecl failure lists into
// validated PluginFailures entries, skipping commands that declare none.
// Returns an error without panicking when any command's failures are invalid.
func PluginFailuresFromDecls(commands []rpc.CommandDecl) ([]PluginFailures, error) {
	declared := make([]PluginFailures, 0, len(commands))
	for i := range commands {
		c := &commands[i]
		if len(c.Failures) == 0 {
			continue
		}
		failures := commandFailuresFromDecls(c.Failures)
		if err := ValidateCommandFailures(c.Name, failures); err != nil {
			return nil, err
		}
		declared = append(declared, PluginFailures{
			Command:  c.Name,
			Failures: failures,
		})
	}
	return declared, nil
}

// RegisterPluginFailures records the failure declarations of a plugin under
// owner. A validation error or a conflict with an existing non-empty
// declaration on any path rolls back every entry written by this call and
// returns an error without panicking.
//
// Safe for concurrent use.
func RegisterPluginFailures(owner string, declared []PluginFailures) error {
	for _, entry := range declared {
		if len(entry.Failures) == 0 {
			continue
		}
		if err := ValidateCommandFailures(entry.Command, entry.Failures); err != nil {
			UnregisterPluginFailures(owner)
			return err
		}
		if err := failureRegistry.declareFor(owner, entry.Command, slices.Clone(entry.Failures)); err != nil {
			UnregisterPluginFailures(owner)
			return err
		}
	}
	return nil
}

// UnregisterPluginFailures removes every failure declaration recorded under
// owner, and nothing another owner declared (declarationRegistry.withdraw).
//
// Safe for concurrent use.
func UnregisterPluginFailures(owner string) {
	failureRegistry.withdraw(owner)
}
