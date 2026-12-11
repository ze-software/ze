// Design: docs/architecture/cli/command-namespacing.md -- dispatch-key migration leaves dead callers
//
// Package clidispatch enforces the invariant the verb-first CLI migration broke
// without anything noticing: EVERY command string a test, script, or Go call
// site sends to the daemon must still resolve to a registered command.
//
// The dispatcher registers each built-in under its YANG PATH, so moving a
// container in the command tree deletes the old dispatch key outright. The
// declaration side is gated -- the CLI grammar gate proves every DECLARED
// command is verb-first -- but nothing checked the CALL SITES, so eleven
// emitters kept sending `peer <n> detail`, `summary`, `bgp health` and `daemon
// reload` long after those keys ceased to exist. Six `.ci` tests passed anyway,
// because an observer failure never reached the runner.
//
// Fail-closed on ambiguity: a command string this checker cannot evaluate
// statically (concatenation, an f-string interpolation, a variable) is reported
// as UNVERIFIABLE and fails the gate as loudly as a dead one. Staying silent on
// a string it could not read would be the same blind spot in a new place.
// Genuinely dynamic emitters carry an explicit marker stating a reason.
//
// The walk is FLOORED and every read error is answered. The script this
// replaces walked its six roots relative to the working directory, dropped
// every walk error, and skipped a file it could not read: run anywhere but a
// checkout it reported `Emitters checked: 0` and `ci-dispatch-check: OK`.

package clidispatch

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// dynamicMarker exempts a genuinely non-static emitter. It must state a reason,
// so an exemption is a decision on the record rather than a quiet skip.
const dynamicMarker = "le-ci-dispatch: dynamic"

// scanRoots are the trees that hold native command emitters.
var scanRoots = []string{"internal", "cmd", "pkg"}

// emitterFloor is the least emitters the walk must find before the check
// believes it saw the tree. It is deliberately below the current population
// and still rejects an empty or unrelated checkout.
const emitterFloor = 10

// goEmitters match Go call sites that send a command string to the dispatcher.
var goEmitters = []*regexp.Regexp{
	regexp.MustCompile(`\b(DispatchCommand)\s*\(\s*[^,]+,\s*(.+?)\s*[,)]`),
	regexp.MustCompile(`\bsshclient\.(ExecCommand)\s*\(\s*[^,]+,\s*(.+?)\s*\)`),
	regexp.MustCompile(`\b(SendCommand)\s*\(\s*(.+?)\s*\)`),
	regexp.MustCompile(`\b(commandExecutor)\s*\(\s*(.+?)\s*\)`),
}

// quotedLiteral matches a whole-argument single-quoted, double-quoted, or Go
// raw (backtick) string literal.
var quotedLiteral = regexp.MustCompile("^(?:'([^'\\\\]*)'|\"([^\"\\\\]*)\"|`([^`]*)`)$")

// passThrough matches an argument that is a bare variable or field: the command
// was decided elsewhere and this call only forwards it (`SendCommand(input)` in
// the CLI client forwards whatever the operator typed). Such a site emits no
// fixed command, so there is nothing for this check to resolve. It is counted
// and reported, never failed. An argument that BUILDS a command from literals
// (concatenation or a textbuf chain) is failed as unverifiable because that is
// the shape every defect this check exists for took.
var passThrough = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*$`)

// firstLiteral finds the first quoted run in a computed command argument,
// including Go raw (backtick) string literals.
var firstLiteral = regexp.MustCompile("'([^'\\\\]*)'|\"([^\"\\\\]*)\"|`([^`]*)`")

// Check walks tree's native emitters and answers every one that does not
// resolve.
//
// floor is a parameter because a fixture tree holds fewer emitters than the
// checkout.
// testdataDir is the directory name the Go tool treats as invisible. Every
// tree walk in this package skips it, so the name is declared once rather
// than repeated at each walk.
const testdataDir = "testdata"

func Check(tree string, floor int) (Report, error) {
	surface, err := newSurface(tree)
	if err != nil {
		return Report{}, err
	}
	return CheckWith(surface, tree, floor)
}

// CheckWith is Check against a surface the caller already built, which is what
// the selftest and package tests use.
func CheckWith(surface Surface, tree string, floor int) (Report, error) {
	report := Report{SchemaVersion: 1, CommandsKnown: len(surface.keys)}

	for _, root := range scanRoots {
		err := filepath.WalkDir(filepath.Join(tree, root), func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			relPath, relErr := filepath.Rel(tree, path)
			if relErr != nil {
				return relErr
			}
			rel := filepath.ToSlash(relPath)

			if entry.IsDir() {
				if entry.Name() == testdataDir {
					return filepath.SkipDir
				}
				return nil
			}

			// This package's selftest stores emitter source as data. It never
			// sends those commands to a daemon.
			if rel == "internal/le/cli/dispatch/selftest.go" {
				return nil
			}
			emitters, skip := emittersFor(rel)
			if skip {
				return nil
			}
			src, readErr := os.ReadFile(path) //nolint:gosec // repository path
			if readErr != nil {
				return readErr
			}

			found, scanned, passthroughs := ScanFile(surface, rel, string(src), emitters)
			report.Findings = append(report.Findings, found...)
			report.EmittersChecked += scanned
			report.PassThrough += passthroughs
			return nil
		})
		if err != nil {
			return Report{}, err
		}
	}

	if report.EmittersChecked < floor {
		return Report{}, fmt.Errorf("the walk found %d emitters under %s, below the floor of %d: this tree was not read",
			report.EmittersChecked, tree, floor)
	}

	examplesChecked, exampleFindings := CheckDeclaredExamples(surface, command.ReadDeclarations())
	report.ExamplesChecked = examplesChecked
	report.Findings = append(report.Findings, exampleFindings...)
	if floor > 0 {
		if report.ExamplesChecked == 0 {
			return Report{}, fmt.Errorf("the check found 0 declared command examples under %s: example declarations were not read", tree)
		}
	}

	sort.Slice(report.Findings, func(i, j int) bool {
		if report.Findings[i].File != report.Findings[j].File {
			return report.Findings[i].File < report.Findings[j].File
		}
		if report.Findings[i].Line != report.Findings[j].Line {
			return report.Findings[i].Line < report.Findings[j].Line
		}
		return report.Findings[i].Command < report.Findings[j].Command
	})
	return report, nil
}

// exampleFindingsSource labels findings reported from declared canonical
// command examples rather than a Go source file.
const exampleFindingsSource = "command-examples"

// CheckDeclaredExamples validates every declared canonical CommandExample in
// declarations against the live command surface (plus registered product local
// commands) and the pipe chain validator.
func CheckDeclaredExamples(surface Surface, declarations command.Declarations) (checked int, findings []Finding) {
	for _, entry := range declarations.AllExamples() {
		for _, example := range entry.Examples {
			checked++
			if finding, ok := checkDeclaredExample(surface, declarations, entry.Command, example); ok {
				findings = append(findings, finding)
			}
		}
	}
	return checked, findings
}

func checkDeclaredExample(
	surface Surface,
	declarations command.Declarations,
	ownerPath string,
	example command.CommandExample,
) (Finding, bool) {
	if _, _, err := command.ScanExecution(example.Command); err != nil {
		return Finding{
			File:    exampleFindingsSource,
			Kind:    KindDead,
			Emitter: ownerPath,
			Command: example.Command,
			Detail: opererr.New(
				"canonical example has invalid syntax: "+err.Error(),
				"declared examples must parse through the command scanner before they can be published",
				"fix the Example.Command string declared for "+ownerPath+" and re-run ./le cli dispatch check",
			).Error(),
		}, true
	}
	cmdPart, piped := command.ReadCommandPart(example.Command)
	if !surface.Resolves(cmdPart) {
		if !isProductLocalCommand(ownerPath) {
			return Finding{
				File:    exampleFindingsSource,
				Kind:    KindDead,
				Emitter: ownerPath,
				Command: example.Command,
				Detail: opererr.New(
					"canonical example command path resolves to no registered daemon or local command",
					"declared examples must target a live registered command path",
					"update the Example.Command path declared for "+ownerPath+" and re-run ./le cli dispatch check",
				).Error(),
			}, true
		}
	}
	if !piped {
		return Finding{}, false
	}
	if pipeErr := validateExamplePipeChain(ownerPath, cmdPart, example.Command, declarations); pipeErr != "" {
		return Finding{
			File:    exampleFindingsSource,
			Kind:    KindDead,
			Emitter: ownerPath,
			Command: example.Command,
			Detail: opererr.New(
				"canonical example has invalid pipe chain: "+pipeErr,
				"every pipe stage in a declared example must resolve to a valid operator and key",
				"fix the pipe stages in Example.Command for "+ownerPath+" and re-run ./le cli dispatch check",
			).Error(),
		}, true
	}
	return Finding{}, false
}

func isProductLocalCommand(path string) bool {
	if path == "" {
		return false
	}
	if path == "le" {
		return false
	}
	if strings.HasPrefix(path, "le ") {
		return false
	}
	return command.HasLocal(path)
}

const offlineExamplePipeOwner = "le-cli-dispatch-example-check"

func validateExamplePipeChain(
	ownerPath, cmdPart, exampleCmd string,
	declarations command.Declarations,
) string {
	pipeErr := validateExamplePipesOnce(cmdPart, exampleCmd)
	if pipeErr == "" {
		return ""
	}
	// A compiled-in plugin's Registration.Pipes operations and aliases are not
	// installed into the command registries until Stage 1 starts; load the
	// command's declared operations and expand declared aliases offline before
	// refusing the chain.
	declared := declarations.ForCommand(ownerPath)
	registered := false
	if len(declared.Operations) > 0 {
		filters := make([]command.PluginPipeFilter, 0, len(declared.Operations))
		for _, op := range declared.Operations {
			filters = append(filters, command.PluginPipeFilter{
				Command: ownerPath,
				Filter:  op,
			})
		}
		if err := command.RegisterPluginPipeFilters(offlineExamplePipeOwner, []string{ownerPath}, filters); err == nil {
			registered = true
			defer command.UnregisterPluginPipeFilters(offlineExamplePipeOwner)
		}
	}
	expanded, changed := expandPluginDeclaredAliases(ownerPath, exampleCmd, declarations)
	if !registered && !changed {
		return pipeErr
	}
	return validateExamplePipesOnce(cmdPart, expanded)
}

func validateExamplePipesOnce(cmdPart, exampleCmd string) string {
	if strings.HasPrefix(strings.ToLower(cmdPart), "monitor ") {
		_, _, _, pipeErr := command.ProcessRemoteStreamPipes(exampleCmd, "")
		return pipeErr
	}
	_, _, pipeErr := command.ProcessPipesDefaultFormatLocal(exampleCmd, "")
	return pipeErr
}

func expandPluginDeclaredAliases(
	ownerPath, exampleCmd string,
	declarations command.Declarations,
) (string, bool) {
	declared := declarations.ForCommand(ownerPath)
	if len(declared.Aliases) == 0 {
		return exampleCmd, false
	}
	_, pipeAt, _, err := command.ScanInvocation(exampleCmd)
	if err != nil {
		return exampleCmd, false
	}
	if pipeAt < 0 {
		return exampleCmd, false
	}
	aliasByName := make(map[string]string, len(declared.Aliases))
	for _, alias := range declared.Aliases {
		aliasByName[strings.ToLower(alias.Name)] = alias.Expansion
	}
	stages := splitExamplePipeStages(exampleCmd[pipeAt+1:])
	changed := false
	for index, stage := range stages {
		trimmed := strings.TrimSpace(stage)
		if expansion, found := aliasByName[strings.ToLower(trimmed)]; found {
			stages[index] = " " + expansion + " "
			changed = true
		}
	}
	if !changed {
		return exampleCmd, false
	}
	var tb textbuf.Buffer
	tb.Str(exampleCmd[:pipeAt+1]).Str(strings.Join(stages, "|"))
	return tb.String(), true
}

func splitExamplePipeStages(chain string) []string {
	var stages []string
	start := 0
	var quote byte
	for i := 0; i < len(chain); i++ {
		ch := chain[i]
		if quote != 0 {
			if quote == '"' && ch == '\\' && i+1 < len(chain) {
				i++
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'':
			quote = ch
		case '|':
			stages = append(stages, chain[start:i])
			start = i + 1
		}
	}
	stages = append(stages, chain[start:])
	return stages
}

// ScanFile answers every non-resolving emitter in one file, the number of
// emitters it read, and the number that only forward a command decided
// elsewhere.
func ScanFile(surface Surface, path, src string, emitters []*regexp.Regexp) (findings []Finding, scanned, passthroughs int) {
	lines := strings.Split(src, "\n")

	// The syntax tree is read at the first candidate line and not before, so a
	// source holding no emitter at all is never parsed. Most of the tree holds
	// none.
	var declarations map[int]bool
	parsed := false

	for i, line := range lines {
		if isComment(line) {
			continue
		}
		if strings.Contains(line, dynamicMarker) {
			continue
		}
		if i > 0 && strings.Contains(lines[i-1], dynamicMarker) {
			continue
		}
		matches := emitterMatches(line, emitters)
		if len(matches) == 0 {
			continue
		}
		if !parsed {
			declarations, parsed = declarationLines(src), true
		}
		if declarations[i+1] {
			continue
		}
		for _, match := range matches {
			emitter, arg := match[1], match[2]
			scanned++

			finding, kind := judge(surface, path, i+1, emitter, arg)
			switch kind {
			case verdictPassThrough:
				passthroughs++
			case verdictFinding:
				findings = append(findings, finding)
			case verdictResolved:
			default:
				panic("BUG: command emitter judge returned an unknown verdict")
			}
		}
	}
	return findings, scanned, passthroughs
}

// emitterMatches answers every emitter match on one line, in pattern order.
func emitterMatches(line string, emitters []*regexp.Regexp) [][]string {
	matches := make([][]string, 0, len(emitters))
	for _, pattern := range emitters {
		matches = append(matches, pattern.FindAllStringSubmatch(line, -1)...)
	}
	return matches
}

// verdict is what one emitter turned out to be.
type verdict int

const (
	verdictResolved verdict = iota
	verdictPassThrough
	verdictFinding
)

// judge decides one emitter: it resolves, it forwards a command decided
// elsewhere, or it is a finding.
func judge(surface Surface, path string, line int, emitter, arg string) (Finding, verdict) {
	cmd, isLiteral := literal(arg)
	if isLiteral {
		if skipCommand(cmd) || surface.Resolves(cmd) {
			return Finding{}, verdictResolved
		}
		return Finding{
			File: path, Line: line, Kind: KindDead,
			Emitter: emitter, Command: cmd,
			Detail: "resolves to no whole registered command; the dispatcher refuses it as an unknown command or as a prefix with no target",
		}, verdictFinding
	}

	if passThrough.MatchString(strings.TrimSpace(arg)) {
		return Finding{}, verdictPassThrough
	}

	// Computed command: check the static prefix, which is the part a
	// command-tree migration invalidates.
	prefix := leadingLiteral(arg)
	if prefix != "" && (skipCommand(prefix) || surface.prefixKnown(prefix)) {
		return Finding{}, verdictResolved
	}

	kind, detail := KindUnverifiable, "no static prefix to check; make the command path literal or mark the line `"
	if prefix != "" {
		kind, detail = KindDead, "static command prefix matches no registered command; the dispatcher answers ErrUnknownCommand. Mark the line `"
	}
	var tb textbuf.Buffer
	return Finding{
		File: path, Line: line, Kind: kind,
		Emitter: emitter, Command: strings.TrimSpace(arg),
		Detail: tb.Str(detail).Str(dynamicMarker).Str(" -- <reason>` only if it is genuinely uncheckable").String(),
	}, verdictFinding
}

// emittersFor decides whether one source file contains native command
// emitters. Package tests are not runtime emitters and are skipped.
func emittersFor(path string) (emitters []*regexp.Regexp, skip bool) {
	if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
		return nil, true
	}
	return goEmitters, false
}

// literal extracts a string literal from an argument expression. The bool is
// false when the value is not statically knowable at this call site.
func literal(arg string) (string, bool) {
	match := quotedLiteral.FindStringSubmatch(strings.TrimSpace(arg))
	if match == nil {
		return "", false
	}
	if match[1] != "" {
		return match[1], true
	}
	if match[2] != "" {
		return match[2], true
	}
	return match[3], true
}

// leadingLiteral answers the static text at the start of a computed command
// argument. A textbuf chain such as
// `tb.Str("show l2tp session ").Str(id)` yields "show l2tp session".
//
// The static prefix is the part a command-tree migration breaks. Checking it
// catches command-tree migrations while permitting computed suffixes. A
// computed command with no static prefix is unverifiable and fails.
func leadingLiteral(arg string) string {
	match := firstLiteral.FindStringSubmatch(arg)
	if match == nil {
		return ""
	}
	lit := match[1]
	if lit == "" {
		lit = match[2]
	}
	if lit == "" {
		lit = match[3]
	}
	lit = strings.TrimSpace(lit)
	// A raw-string prefix that opens a quoted argument value (such as
	// `` `system command help name "`+name+`"` ``) leaves a single trailing quote
	// when truncated at the concatenation; strip that opening quote so the
	// dispatcher judges the command prefix rather than rejecting an unclosed
	// quote.
	if trimmed, ok := strings.CutSuffix(lit, "\""); ok {
		if strings.Count(lit, "\"")%2 == 1 {
			lit = strings.TrimSpace(trimmed)
		}
	}
	if trimmed, ok := strings.CutSuffix(lit, "'"); ok {
		if strings.Count(lit, "'")%2 == 1 {
			lit = strings.TrimSpace(trimmed)
		}
	}
	return lit
}

// skipCommand reports strings that are not dispatcher command paths: the
// plugin-session wire directives and route-injection text bridge.
func skipCommand(cmd string) bool {
	if cmd == "" {
		return true
	}
	for _, prefix := range []string{"plugin ", "subscribe ", "announce ", "withdraw "} {
		if strings.HasPrefix(cmd, prefix) {
			return true
		}
	}
	return false
}

// isComment reports a Go comment. Prose in a comment is not an emitter.
func isComment(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, "//")
}

// declarationLines answers the lines of src that DECLARE a signature rather
// than send a command: a function declaration's signature, and a method inside
// an interface. Without this, a named parameter list reads as an emitted
// command, because `DispatchCommand(ctx context.Context, command string)`
// matches an emitter pattern exactly as a two-argument call does.
//
// The answer comes from the syntax tree. No line pattern separates the two
// shapes, because an interface method carries neither the `func` keyword nor
// any other token a call site lacks.
//
// A source that does not parse answers no line at all. Every one of its lines
// is then read as a possible emitter, which is the loud half of the failure.
// This package chooses that half everywhere else it cannot be sure.
func declarationLines(src string) map[int]bool {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "src.go", src, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}

	lines := map[int]bool{}
	mark := func(from, to token.Pos) {
		first, last := fset.Position(from).Line, fset.Position(to).Line
		for line := first; line <= last; line++ {
			lines[line] = true
		}
	}
	ast.Inspect(file, func(node ast.Node) bool {
		switch declaration := node.(type) {
		case *ast.FuncDecl:
			// The signature only. A call inside the body is an emitter.
			mark(declaration.Pos(), declaration.Type.End())
		case *ast.InterfaceType:
			for _, method := range declaration.Methods.List {
				mark(method.Pos(), method.End())
			}
		}
		return true
	})
	return lines
}
