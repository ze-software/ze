// Design: docs/architecture/api/commands.md — per-command canonical example declarations
// Related: failure.go — the sibling exact-path command-declaration channel
// Related: column_order.go — declarationRegistry holding per-command metadata
// Related: declared.go — offline join across the registry and compiled-in plugins

package command

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	pluginregistry "github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Bounds on declared canonical command example entries and their text fields.
// Shared across in-tree registration (RegisterExamples), Stage 1 plugin
// validation (validateExampleDecls), and compiled-tree tests.
const (
	MaxExamplesPerCommand = 16
	MaxExampleFieldBytes  = 512
)

// CommandExample declares one canonical example invocation of a command: the
// command line without a leading "ze " prefix and a single-line summary of
// what it shows or does.
type CommandExample struct {
	Command string `json:"command"`
	Summary string `json:"summary"`
}

// PluginExamples holds the canonical examples a plugin declares for one
// command path at Stage 1.
type PluginExamples struct {
	Command  string
	Examples []CommandExample
}

// exampleRegistry holds the canonical examples each command declares. Lookup
// uses exact normalized command paths via commandRegistry.get with no prefix
// inheritance: a command's examples belong to that command alone.
var exampleRegistry = newDeclarationRegistry("command examples",
	func(examples []CommandExample) bool { return len(examples) == 0 })

// ValidateCommandExamples checks that a command's canonical example
// declarations obey Ze's cardinality, byte-length, one-line control-character,
// required-field, prefix-match, and uniqueness bounds.
//
// An empty slice is valid because example declarations are optional. Every
// untrusted string echoed in a refusal is clamped through echoValue.
func ValidateCommandExamples(commandName string, examples []CommandExample) error {
	if len(examples) == 0 {
		return nil
	}
	normPath := normalizeCommand(commandName)
	if normPath == "" {
		return errors.New("command examples are declared for no command path")
	}
	if len(examples) > MaxExamplesPerCommand {
		return fmt.Errorf("command %q declares %d examples (max %d)",
			echoValue(commandName), len(examples), MaxExamplesPerCommand)
	}

	seen := make(map[string]struct{}, len(examples))
	for i, example := range examples {
		if err := validateExampleEntry(commandName, normPath, i, example); err != nil {
			return err
		}
		trimmed := strings.TrimSpace(example.Command)
		if _, duplicate := seen[trimmed]; duplicate {
			return fmt.Errorf("command %q declares duplicate example %d (%q)",
				echoValue(commandName), i, echoValue(example.Command))
		}
		seen[trimmed] = struct{}{}
	}
	return nil
}

// validateExampleEntry checks the command and summary fields of one CommandExample.
func validateExampleEntry(commandName, normPath string, index int, example CommandExample) error {
	if err := validateRequiredExampleField(commandName, index, "command", example.Command); err != nil {
		return err
	}
	if err := validateRequiredExampleField(commandName, index, "summary", example.Summary); err != nil {
		return err
	}
	trimmed := strings.TrimSpace(example.Command)
	if hasLeadingZePrefix(trimmed) {
		return fmt.Errorf("command %q example %d must not include a leading \"ze \" prefix (%q)",
			echoValue(commandName), index, echoValue(example.Command))
	}
	if !exampleMatchesCommandPath(trimmed, normPath) {
		return fmt.Errorf("command %q example %d (%q) must start with command path %q",
			echoValue(commandName), index, echoValue(example.Command), echoValue(normPath))
	}
	return nil
}

// validateRequiredExampleField checks that a required example text field is
// non-empty after trimming, within MaxExampleFieldBytes, and free of control
// characters.
func validateRequiredExampleField(commandName string, index int, field, value string) error {
	if value != "" {
		if err := validateExampleText(value, MaxExampleFieldBytes); err != nil {
			return fmt.Errorf("command %q example %d declares an invalid %s: %w",
				echoValue(commandName), index, field, err)
		}
	}
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("command %q example %d declares an empty %s",
			echoValue(commandName), index, field)
	}
	return nil
}

// validateExampleText checks the byte-length bound and one-line control-character
// ban matching validateDeclaredText(textOneLine) in plugin/server/startup.go.
func validateExampleText(text string, maxBytes int) error {
	if len(text) > maxBytes {
		return fmt.Errorf("%d bytes (max %d)", len(text), maxBytes)
	}
	for i := range len(text) {
		c := text[i]
		if isExampleTextControlChar(c) {
			return fmt.Errorf("control character %#02x at byte %d", c, i)
		}
	}
	return nil
}

// isExampleTextControlChar reports whether c is a forbidden control byte
// (below 0x20 or DEL 0x7f). UTF-8 bytes >= 0x80 are permitted.
func isExampleTextControlChar(c byte) bool {
	if c < 0x20 {
		return true
	}
	return c == 0x7f
}

// hasLeadingZePrefix reports whether trimmed starts with a leading "ze " prefix
// or is bare "ze". Canonical examples omit the binary name so every surface
// (CLI, SSH, catalog, website) prefixes or displays them consistently.
func hasLeadingZePrefix(trimmed string) bool {
	lower := strings.ToLower(trimmed)
	if lower == "ze" {
		return true
	}
	return strings.HasPrefix(lower, "ze ")
}

// exampleMatchesCommandPath reports whether trimmed begins with the owning
// normalized command path at a command-token or pipe boundary.
func exampleMatchesCommandPath(trimmed, normPath string) bool {
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, normPath) {
		return false
	}
	if len(lower) == len(normPath) {
		return true
	}
	next := lower[len(normPath)]
	if next == ' ' {
		return true
	}
	return next == '|'
}

// RegisterExamples declares canonical example invocations for one or more
// built-in command paths from init().
//
// Passing no examples registers an empty floor for those paths, matching
// RegisterFailures. Invalid declarations or conflicting non-empty declarations
// for the same path panic with "BUG:". Restating an identical declaration is a
// no-op.
func RegisterExamples(commands []string, examples ...CommandExample) {
	stored := slices.Clone(examples)
	if len(stored) > 0 {
		if len(commands) == 0 {
			panic("BUG: command examples are declared for no command path")
		}
		for _, cmd := range commands {
			if err := ValidateCommandExamples(cmd, stored); err != nil {
				panic("BUG: " + err.Error())
			}
		}
	}
	exampleRegistry.declare(commands, stored)
}

// ExamplesForCommand returns the canonical examples declared for the exact
// command path, or nil when none are declared. Example declarations never
// inherit from ancestor paths. The returned slice is a defensive clone.
func ExamplesForCommand(name string) []CommandExample {
	examples, ok := exampleRegistry.get(name)
	// refuse-by-default: guards DeclaredForCommand -- example declarations are optional, so an absent entry means no declared examples
	if !ok {
		return nil
	}
	if len(examples) == 0 {
		return nil
	}
	return slices.Clone(examples)
}

// registeredExamplePaths answers the sorted normalized command paths currently
// holding non-empty example declarations in exampleRegistry.
func registeredExamplePaths() []string {
	exampleRegistry.mu.RLock()
	defer exampleRegistry.mu.RUnlock()

	paths := make([]string, 0, len(exampleRegistry.byCommand))
	for path, entry := range exampleRegistry.byCommand {
		if len(entry.value) > 0 {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	return paths
}

// ResetExamplesForTest clears every declared command example.
func ResetExamplesForTest() {
	exampleRegistry.reset()
}

// suppressedPluginExamples holds the plugin names already registered when
// EmptyExamplesForTest ran, so tests are isolated from compiled-in plugin
// Registration.Commands examples while still seeing synthetic plugins they
// register after calling EmptyExamplesForTest.
var (
	suppressedPluginExamplesMu sync.RWMutex
	suppressedPluginExamples   map[string]struct{}
)

func filterPluginsForExamples(plugins []*pluginregistry.Registration) []*pluginregistry.Registration {
	suppressedPluginExamplesMu.RLock()
	suppressed := suppressedPluginExamples
	suppressedPluginExamplesMu.RUnlock()
	if len(suppressed) == 0 {
		return plugins
	}
	filtered := make([]*pluginregistry.Registration, 0, len(plugins))
	for _, reg := range plugins {
		if _, skip := suppressed[reg.Name]; skip {
			continue
		}
		filtered = append(filtered, reg)
	}
	return filtered
}

// EmptyExamplesForTest empties the example registry for one test and returns a
// restore function that puts back everything it held, preserving init()
// declarations for other tests in the binary.
func EmptyExamplesForTest() func() {
	restore := exampleRegistry.emptyForTest()
	existing := pluginregistry.AllWithoutYANG()
	snapshot := make(map[string]struct{}, len(existing))
	for _, reg := range existing {
		snapshot[reg.Name] = struct{}{}
	}
	suppressedPluginExamplesMu.Lock()
	prev := suppressedPluginExamples
	suppressedPluginExamples = snapshot
	suppressedPluginExamplesMu.Unlock()
	return func() {
		suppressedPluginExamplesMu.Lock()
		suppressedPluginExamples = prev
		suppressedPluginExamplesMu.Unlock()
		restore()
	}
}

// commandExamplesFromDecls converts wire CommandExampleDecl slices into
// internal CommandExample slices.
func commandExamplesFromDecls(decls []rpc.CommandExampleDecl) []CommandExample {
	examples := make([]CommandExample, len(decls))
	for i, d := range decls {
		examples[i] = CommandExample{
			Command: d.Command,
			Summary: d.Summary,
		}
	}
	return examples
}

// PluginExamplesFromDecls converts Stage 1 CommandDecl example lists into
// validated PluginExamples entries, skipping commands that declare none.
// Returns an error without panicking when any command's examples are invalid.
func PluginExamplesFromDecls(commands []rpc.CommandDecl) ([]PluginExamples, error) {
	declared := make([]PluginExamples, 0, len(commands))
	for i := range commands {
		c := &commands[i]
		if len(c.Examples) == 0 {
			continue
		}
		examples := commandExamplesFromDecls(c.Examples)
		if err := ValidateCommandExamples(c.Name, examples); err != nil {
			return nil, err
		}
		declared = append(declared, PluginExamples{
			Command:  c.Name,
			Examples: examples,
		})
	}
	return declared, nil
}

// RegisterPluginExamples records the example declarations of a plugin under
// owner. A validation error or a conflict with an existing non-empty
// declaration on any path rolls back every entry written by this call and
// returns an error without panicking.
//
// Safe for concurrent use.
func RegisterPluginExamples(owner string, declared []PluginExamples) error {
	for _, entry := range declared {
		if len(entry.Examples) == 0 {
			continue
		}
		if err := ValidateCommandExamples(entry.Command, entry.Examples); err != nil {
			UnregisterPluginExamples(owner)
			return err
		}
		if err := exampleRegistry.declareFor(owner, entry.Command, slices.Clone(entry.Examples)); err != nil {
			UnregisterPluginExamples(owner)
			return err
		}
	}
	return nil
}

// UnregisterPluginExamples removes every example declaration recorded under
// owner, and nothing another owner declared (declarationRegistry.withdraw).
//
// Safe for concurrent use.
func UnregisterPluginExamples(owner string) {
	exampleRegistry.withdraw(owner)
}
