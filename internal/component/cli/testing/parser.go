// Design: docs/architecture/config/yang-config-design.md — editor test infrastructure
//
// Package testing provides a replay-based testing framework for the Ze configuration cli.
package testing

import (
	"bufio"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errTmpfsRequiresAtLeastPathAnd            = errors.New("tmpfs requires at least path and terminator")
	errTmpfsRequiresTerminator                = errors.New("tmpfs requires terminator")
	errOptionRequiresType                     = errors.New("option requires type")
	errInputRequiresActionType                = errors.New("input requires action type")
	errExpectRequiresType                     = errors.New("expect requires type")
	errWaitRequiresType                       = errors.New("wait requires type")
	errSessionRequiresAName                   = errors.New("session requires a name")
	errSessionCreationRequiresUserParameter   = errors.New("session creation requires user parameter")
	errSessionCreationRequiresOriginParameter = errors.New("session creation requires origin parameter")
)

// StepType identifies the type of a test step.
type StepType int

const (
	StepInput StepType = iota
	StepExpect
	StepWait
	StepSession
	StepRestart
	StepFixture
)

// Step represents a single ordered action or assertion in the test.
type Step struct {
	Type         StepType
	InputIndex   int // Index into Inputs slice (if Type == StepInput)
	ExpectIndex  int // Index into Expects slice (if Type == StepExpect)
	WaitIndex    int // Index into Waits slice (if Type == StepWait)
	SessionIndex int // Index into Sessions slice (if Type == StepSession)
	RestartIndex int // Index into Restarts slice (if Type == StepRestart)
	FixtureIndex int // Index into Fixtures slice (if Type == StepFixture)
}

// testCase represents a parsed .et (Editor Test) file.
type testCase struct {
	Tmpfs    []TmpfsBlock    // Embedded files
	Options  []Option        // Test options
	Inputs   []InputAction   // User input actions (in order)
	Expects  []Expectation   // Expectations (in order)
	Waits    []WaitAction    // Wait actions
	Sessions []SessionAction // Session create/switch actions
	Restarts []struct{}      // Restart markers (no parameters)
	Fixtures []editorFixture // api-set candidates and out-of-band commits, in step order
	Steps    []Step          // Ordered sequence of steps (preserves interleaving)
}

// SessionAction represents a session creation or switch directive.
type SessionAction struct {
	Name   string    // Session name (for switching)
	User   string    // Username (empty for switch-only)
	Origin string    // Origin type (empty for switch-only)
	Start  time.Time // start=<RFC3339>: the session id's timestamp; zero takes the creation time
}

// initialSessionName names the editor a test starts with, so `session=initial`
// switches back to it after other sessions opened. A session= that creates a
// session under this name is refused: it would hide the initial editor.
const initialSessionName = "initial"

// TmpfsBlock represents an embedded file.
type TmpfsBlock struct {
	Path    string // Relative file path
	Mode    string // File mode (e.g., "755"), empty for default
	Content string // File content
}

// Option represents a test configuration option.
type Option struct {
	Declaration string            // Original option tail, retained for strict shared admission parsing.
	Type        string            // Option type: "file", "timeout", "width", "height"
	Values      map[string]string // Key-value pairs
}

// InputAction represents a user input action.
type InputAction struct {
	Action string            // Action type: "type", "key", "ctrl"
	Values map[string]string // Key-value pairs (e.g., "text", "name", "key")
}

// Expectation represents an assertion to verify.
type Expectation struct {
	Type   string            // Type: "context", "completion", "content", "errors", "dirty", etc.
	Values map[string]string // Key-value pairs
}

// WaitAction represents a wait/timing action.
type WaitAction struct {
	Values map[string]string // Key-value pairs (e.g., "ms", "validation", "timer")
}

// shorthandKeys maps single-word input shortcuts to key names.
var shorthandKeys = map[string]bool{
	"tab":        true,
	"enter":      true,
	"up":         true,
	"down":       true,
	"left":       true,
	"right":      true,
	"esc":        true,
	"backspace":  true,
	"delete":     true,
	"home":       true,
	"end":        true,
	"pgup":       true,
	"pgdn":       true,
	keyNameSpace: true,
}

// The .et vocabulary: the words an editor test file uses for its actions, its
// options, its expectations and its key names. One spelling each, because the
// parser, the runner and the expectation table must all agree on them.
const (
	etExpect     = "expect"
	etFile       = "file"
	etFixture    = "fixture"
	etInput      = "input"
	etMode       = "mode"
	etRestart    = "restart"
	etSession    = "session"
	etStatus     = "status"
	etTimeout    = "timeout"
	etTimer      = "timer"
	etWait       = "wait"
	keyNameSpace = "space"
)

// validActions lists the recognized action types for .et files.
// multiKeyExpect lists expectation types that use multiple colon-separated key=value pairs.
// Other types join remaining segments to preserve colons in values.
var multiKeyExpect = map[string]bool{
	etFile:       true,
	inputKindKey: true,
}

var validActions = map[string]bool{
	"tmpfs":   true,
	"option":  true,
	etInput:   true,
	etExpect:  true,
	etWait:    true,
	etSession: true,
	etRestart: true,
	etFixture: true,
}

// parseETFile parses an .et (Editor Test) file content.
func parseETFile(content string) (*testCase, error) {
	tc := &testCase{
		Tmpfs:    make([]TmpfsBlock, 0),
		Options:  make([]Option, 0),
		Inputs:   make([]InputAction, 0),
		Expects:  make([]Expectation, 0),
		Waits:    make([]WaitAction, 0),
		Sessions: make([]SessionAction, 0),
		Steps:    make([]Step, 0),
	}

	scanner := bufio.NewScanner(strings.NewReader(content))
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		line := scanner.Text()

		// Skip blank lines and comments
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		// Parse line
		if err := tc.parseLine(trimmed, scanner, &lineNum); err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNum, err)
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("reading input: %w", err)
	}

	return tc, nil
}

// parseLine parses a single line, handling multi-line blocks like tmpfs.
func (tc *testCase) parseLine(line string, scanner *bufio.Scanner, lineNum *int) error {
	// Split on first = to get action type
	parts := strings.SplitN(line, "=", 2)
	if len(parts) != 2 {
		return fmt.Errorf("invalid line format, expected action=...: %s", line)
	}

	action := parts[0]
	rest := parts[1]

	// Validate action type - reject unknown actions
	if !validActions[action] {
		return fmt.Errorf("unknown action type: %s", action)
	}

	// Dispatch to handler
	if action == "tmpfs" {
		return tc.parseTmpfs(rest, scanner, lineNum)
	}
	if action == "option" {
		return tc.parseOption(rest)
	}
	if action == "input" {
		return tc.parseInput(rest)
	}
	if action == "expect" {
		return tc.parseExpect(rest)
	}
	if action == "wait" {
		return tc.parseWait(rest)
	}
	if action == etSession {
		return tc.parseSession(rest)
	}
	if action == "restart" {
		return tc.parseRestart(rest)
	}
	if action == etFixture {
		return tc.parseFixture(rest)
	}

	// Should never reach here due to validActions check above
	return fmt.Errorf("unhandled action type: %s", action)
}

// parseTmpfs parses a tmpfs block with multi-line content.
func (tc *testCase) parseTmpfs(rest string, scanner *bufio.Scanner, lineNum *int) error {
	// Parse header: path[:mode=xxx]:terminator=TERM
	block := TmpfsBlock{}

	// First segment is the path
	segments := strings.Split(rest, ":")
	if len(segments) < 2 {
		return errTmpfsRequiresAtLeastPathAnd
	}

	block.Path = segments[0]
	var terminator string

	// Parse remaining segments
	for _, seg := range segments[1:] {
		kv := strings.SplitN(seg, "=", 2)
		if len(kv) == 2 {
			switch kv[0] {
			case etMode:
				block.Mode = kv[1]
			case "terminator":
				terminator = kv[1]
			}
		}
	}

	if terminator == "" {
		return errTmpfsRequiresTerminator
	}

	// Read content until terminator
	var content textbuf.Buffer
	content.Reset()
	found := false

	for scanner.Scan() {
		*lineNum++
		line := scanner.Text()

		if line == terminator {
			found = true
			break
		}

		if content.Len() > 0 {
			content.Byte('\n')
		}
		content.Str(line)
	}

	if !found {
		return fmt.Errorf("missing terminator %q", terminator)
	}

	block.Content = content.String()
	tc.Tmpfs = append(tc.Tmpfs, block)
	return nil
}

// parseOption parses an option line.
func (tc *testCase) parseOption(rest string) error {
	opt := Option{
		Declaration: rest,
		Values:      make(map[string]string),
	}

	// First segment is the type
	segments := strings.Split(rest, ":")
	if len(segments) < 1 {
		return errOptionRequiresType
	}

	opt.Type = segments[0]

	// Parse key=value pairs
	for _, seg := range segments[1:] {
		kv := strings.SplitN(seg, "=", 2)
		if len(kv) == 2 {
			opt.Values[kv[0]] = kv[1]
		} else {
			// Flag without value
			opt.Values[kv[0]] = ""
		}
	}

	switch opt.Type {
	case "width", "height":
		value := opt.Values["value"]
		dimension, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("option=%s:value=%s: set value to a positive integer: %w", opt.Type, value, err)
		}
		if dimension <= 0 {
			return fmt.Errorf("option=%s:value=%s: set value to a positive integer", opt.Type, value)
		}
	}
	tc.Options = append(tc.Options, opt)
	return nil
}

// parseInput parses an input action line.
func (tc *testCase) parseInput(rest string) error {
	inp := InputAction{
		Values: make(map[string]string),
	}

	// Check for shorthand keys (e.g., input=tab, input=enter)
	if shorthandKeys[rest] {
		inp.Action = inputKindKey
		inp.Values["name"] = rest
		tc.Inputs = append(tc.Inputs, inp)
		tc.Steps = append(tc.Steps, Step{Type: StepInput, InputIndex: len(tc.Inputs) - 1})
		return nil
	}

	// Parse type:key=value:key=value...
	segments := strings.Split(rest, ":")
	if len(segments) < 1 {
		return errInputRequiresActionType
	}

	inp.Action = segments[0]

	// Parse key=value pairs
	// For "type" action, the text may contain colons, so handle specially
	if inp.Action == "type" && len(segments) >= 2 {
		// Rejoin everything after type: as the text value might contain colons
		textPart := textbuf.Join(segments[1:], ":")
		kv := strings.SplitN(textPart, "=", 2)
		if len(kv) == 2 && kv[0] == "text" {
			inp.Values["text"] = kv[1]
		}
	} else {
		for _, seg := range segments[1:] {
			kv := strings.SplitN(seg, "=", 2)
			if len(kv) == 2 {
				inp.Values[kv[0]] = kv[1]
			} else {
				// Flag without value
				inp.Values[kv[0]] = ""
			}
		}
	}

	tc.Inputs = append(tc.Inputs, inp)
	tc.Steps = append(tc.Steps, Step{Type: StepInput, InputIndex: len(tc.Inputs) - 1})
	return nil
}

// parseExpect parses an expectation line.
func (tc *testCase) parseExpect(rest string) error {
	exp := Expectation{
		Values: make(map[string]string),
	}

	// Parse type:key=value:key=value...
	segments := strings.Split(rest, ":")
	if len(segments) < 1 {
		return errExpectRequiresType
	}

	exp.Type = segments[0]

	// Parse key=value pairs.
	// File and key expectations parse each colon-separated pair individually.
	// Other types join remaining segments to preserve colons in values (e.g., contains=http://...).
	if len(segments) >= 2 {
		if multiKeyExpect[exp.Type] {
			for _, seg := range segments[1:] {
				kv := strings.SplitN(seg, "=", 2)
				if len(kv) == 2 {
					exp.Values[kv[0]] = kv[1]
				} else {
					exp.Values[kv[0]] = ""
				}
			}
		} else {
			restPart := textbuf.Join(segments[1:], ":")
			kv := strings.SplitN(restPart, "=", 2)
			if len(kv) == 2 {
				exp.Values[kv[0]] = kv[1]
			} else {
				// Flag without value (e.g., "root", "empty", "none", "true", "false")
				exp.Values[kv[0]] = ""
			}
		}
	}

	tc.Expects = append(tc.Expects, exp)
	tc.Steps = append(tc.Steps, Step{Type: StepExpect, ExpectIndex: len(tc.Expects) - 1})
	return nil
}

// parseWait parses a wait action line.
func (tc *testCase) parseWait(rest string) error {
	w := WaitAction{
		Values: make(map[string]string),
	}

	// Parse type:value or just type
	segments := strings.Split(rest, ":")
	if len(segments) < 1 {
		return errWaitRequiresType
	}

	if len(segments) > 2 {
		return fmt.Errorf("invalid wait action %q", rest)
	}

	// First segment might be key=value or just key
	kv := strings.SplitN(segments[0], "=", 2)
	if len(kv) == 2 {
		if len(segments) != 1 {
			return fmt.Errorf("invalid wait action %q", rest)
		}
		w.Values[kv[0]] = kv[1]
	} else {
		// Check if there's a value in next segment
		if len(segments) >= 2 {
			w.Values[segments[0]] = segments[1]
		} else {
			// Flag without value (e.g., "validation")
			w.Values[segments[0]] = ""
		}
	}

	if _, _, err := w.parameters(); err != nil {
		return err
	}
	tc.Waits = append(tc.Waits, w)
	tc.Steps = append(tc.Steps, Step{Type: StepWait, WaitIndex: len(tc.Waits) - 1})
	return nil
}

// parseSession parses a session creation or switch directive.
// Format: session=name:user=X,origin=Y[,start=<RFC3339>] (create) or
// session=name (switch). start fixes the session id, user@origin%start, so a
// later input can type it; `session=initial` switches back to the editor the
// test started with.
func (tc *testCase) parseSession(rest string) error {
	// Split name from params: "alice:user=alice,origin=ssh" or just "alice"
	parts := strings.SplitN(rest, ":", 2)
	name := parts[0]
	if name == "" {
		return errSessionRequiresAName
	}

	sa := SessionAction{Name: name}

	if len(parts) == 2 {
		// Parse key=value pairs separated by commas.
		for pair := range strings.SplitSeq(parts[1], ",") {
			if pair == "" {
				continue
			}
			kv := strings.SplitN(pair, "=", 2)
			if len(kv) != 2 {
				return fmt.Errorf("session parameter must be key=value: %s", pair)
			}
			switch kv[0] {
			case "user":
				sa.User = kv[1]
			case "origin":
				sa.Origin = kv[1]
			case "start":
				start, err := time.Parse(time.RFC3339, kv[1])
				if err != nil {
					return fmt.Errorf("session parameter start=%s: write an RFC 3339 time such as 2026-01-01T00:00:00Z: %w", kv[1], err)
				}
				sa.Start = start
			default:
				return fmt.Errorf("unknown session parameter: %s", kv[0])
			}
		}
		if sa.User == "" {
			return errSessionCreationRequiresUserParameter
		}
		if sa.Origin == "" {
			return errSessionCreationRequiresOriginParameter
		}
		if name == initialSessionName {
			return fmt.Errorf("session=%s names the editor the test starts with: give the new session another name", name)
		}
	}

	tc.Sessions = append(tc.Sessions, sa)
	tc.Steps = append(tc.Steps, Step{Type: StepSession, SessionIndex: len(tc.Sessions) - 1})
	return nil
}

// parseRestart adds a restart marker to the step sequence.
// Restart recreates the headless model from the same config, simulating exit + relaunch.
// History backed by the shared tree store survives restarts.
func (tc *testCase) parseRestart(rest string) error {
	if rest != "" && rest != "editor" {
		return fmt.Errorf("restart accepts no value or 'editor', got %q", rest)
	}
	tc.Restarts = append(tc.Restarts, struct{}{})
	tc.Steps = append(tc.Steps, Step{Type: StepRestart, RestartIndex: len(tc.Restarts) - 1})
	return nil
}
