// Design: docs/architecture/cli/command-namespacing.md -- CLI command grammar gate
//
// Package cligrammar walks the compile-time YANG command tree (every built-in
// command, including plugin -cmd modules) and checks each command against the
// reverse-engineered grammar rules R1-R11
// (internal/component/command/grammar), plus the static R3 check that no
// `--flag` appears in any .yang file. Category-exempt commands (bridge /
// wire-protocol / editor) are skipped and counted.
//
// This is Feeder 1 of the grammar gate. The plugin registration check
// (validateCommandName) is Feeder 2; the in-process runtime guard
// (TestRuntimeBuiltinSurfaceGrammar / TestRegistrationRejectsBadGrammar in
// internal/component/plugin/server) is Feeder 3. Feeder 4 is the root
// namespace and Feeder 5 is the repository's own call sites in terminal-demo
// definitions. Feeder 6 is le's own command surface, which the first five
// never saw: le registers into neither the YANG tree nor the wire methods, so
// its roots drifted into hyphenating an object to its member exactly as ze's
// roots once did. Feeder 7 (flags.go) is the offline surface, where a --flag is
// LEGAL and the question is which token may wear one.
//
// Every population this gate reads is FLOORED and every read error is
// answered. The retired implementation discarded both: it walked `internal`,
// `cmd/ze` and `demos/terminal` relative to the working directory, skipped a
// file it could not open, ignored a scanner error, and ignored a Go file it
// could not parse. Run anywhere but a checkout, or over a tree holding one
// unreadable file, it printed `cli-grammar: OK` having checked less than it
// claimed.

package cligrammar

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	// Blank imports trigger init() registrations for every command surface, so
	// BuildCommandTree and ReadDeclarations see all modules and shape declarations.
	_ "github.com/ze-software/ze/internal/component/config/yang/cli"
	_ "github.com/ze-software/ze/internal/component/plugin/all"
	_ "github.com/ze-software/ze/internal/plugins/help"

	// clicatalog links the command owners plugin/all leaves out (the
	// ze_bgp-tagged internal/component/bgp/cli among them, whose init()
	// declares the shape of `show bgp decode` and `show bgp encode`). Without
	// it the gate's population depended on the binary: le linked them and the
	// package's own test binary did not, so the test drew M1 rows le never saw.
	_ "github.com/ze-software/ze/internal/le/cli/catalog"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/cache/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/commit/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/monitor/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/peer/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/raw/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/rib/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/update/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/route_refresh/yang"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/grammar"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// pendingNamespaceSplit holds shipped commands that violate R9 (sibling
// namespace collision) but whose rename to the two-token form is not yet done.
// It is EMPTY: the cli-hyphen-namespace-split migration (2026-07-13) split
// every one. Any NEW R9 finding therefore fails the gate outright, which is the
// point. To stage a future split migration, list the command path here (value
// true) so the gate reports it as debt (PendingSplit) without blocking, then
// delete the entry when the command is renamed.
//
// These are tracked debt, NOT a permanent category exemption (those are
// structural, keyed on wire method, in grammar.ExemptCategory).
var pendingNamespaceSplit = map[string]bool{}

// rootNamespaceExempt is the root feeder's relief valve: a root whose hyphen is
// a genuine indivisible name even though its left segment happens to match a
// YANG verb or container (the R9 "as-set with no as sibling" case, applied to
// roots). It mirrors pendingNamespaceSplit (YANG tree) and
// grammar.ExemptCategory (wire methods) so the root feeder is not the one
// enforcement path with no escape.
//
// EMPTY today: every hyphenated root was split. Add an entry (value true) ONLY
// for a demonstrably-indivisible compound, with a one-line reason, so a
// legitimate future root (route-refresh, prefix-list, next-hop, as-path, ...)
// is not a hard false positive that forces editing gate source.
var rootNamespaceExempt = map[string]bool{}

// leNamespaceExempt is feeder 6's relief valve, the counterpart of
// rootNamespaceExempt for le's own surface. An entry says a hyphenated le
// command is one indivisible name even though its left segment looks like an
// object.
//
// Add an entry (value true) ONLY for a demonstrably indivisible compound, with
// a one-line reason, as rootNamespaceExempt asks.
var leNamespaceExempt = map[string]bool{
	// Both are standalone architecture gates under `arch` (parallel to
	// `arch operator-error` and `arch doctor-coverage`); there is no `arch error`
	// domain, and each gate owns its own `check`/`report` verb surface.
	"arch error-inventory": true,
	"arch error-wrap":      true,
	// `test container` is a GroupSuite that forwards trailing tokens to the CI
	// runner over test/container/*.ci; `test container-seed` is a separate
	// GroupTool helper that seeds the pinned Redis OCI image into the cache.
	"test container-seed": true,
	// `test deployment vpp` is an action verb on `test deployment` (not a
	// namespace) and le bounds roots at CommandWordsMax = 3, so splitting
	// these two standalone 3-word GroupSuite roots into 4-word roots is
	// structurally impossible; each owns its own verb surface.
	"test deployment vpp-lifecycle": true,
	"test deployment vpp-pppoe":     true,
}

// leNamespaces answers the words that name an object on le's surface, so the
// root check can tell `verify-lint` (an object and its member) from
// `dash-stdio` (one name that happens to hold a hyphen).
//
// A word is an object when it is a registered command in its own right, as
// `verify`, `site` and `repository` are, or when two or more commands share it
// as their first hyphen segment, as `config` and `plugin` are. Deriving both
// from the live registry is what keeps the gate honest: a hand-kept list of
// namespaces would be the thing that goes stale.
func leNamespaces(roots []string) map[string]bool {
	registered := make(map[string]bool, len(roots))
	shared := make(map[string]int, len(roots))
	for _, name := range roots {
		registered[name] = true
		if left, _, found := strings.Cut(name, "-"); found {
			shared[left]++
		}
	}

	namespaces := make(map[string]bool, len(shared))
	for left, count := range shared {
		if count > 1 || registered[left] {
			namespaces[left] = true
		}
	}
	return namespaces
}

// treeNamespaceExempt is the YANG-tree feeder's relief valve, the exact
// counterpart of rootNamespaceExempt: a tree token whose hyphen is a genuine
// indivisible name even though its left segment happens to also exist as a
// sibling at that level (R9 test 2, "keep the hyphen for a protocol / LSA /
// object name", beating R9 test 3, "a shared prefix is not proof of a
// namespace"). Without it the tree feeder is the one enforcement path with no
// escape for a real compound: pendingNamespaceSplit means "scheduled for
// rename", which is the wrong claim to record about a name that is staying, and
// grammar.ExemptCategory is keyed on wire-method namespace
// (bridge/wire-protocol/editor), which a plain `ze-show:` command never
// matches.
//
// Add an entry ONLY for a demonstrably-indivisible compound, with a one-line
// reason. Entries are counted into TreeExempt and printed, so an exemption is
// reported, never silent. A NEW R9 collision that is not listed here still
// fails the gate.
//
// Note CheckSiblings tests only the LEFT hyphen segment, so which side the
// shared word falls on decides whether a name is flagged at all: `x` /
// `x-y` is flagged while `y` / `x-y` is silently fine. That positional
// asymmetry is why this valve exists. An entry whose left segment is no longer
// a sibling draws no finding and is dead: delete it. `show ospf database
// router-information` needs none, because `router` is a `| limit type` value
// of `show ospf database`, not a sibling node.
var treeNamespaceExempt = map[string]bool{
	// `clear bgp rib out` accepts a positional peer selector `<selector> [<family>]`,
	// so nesting `excluding-owner` under `out` would collide with literal peer
	// selectors; `out-excluding-owner` is deliberately a distinct sibling.
	"clear bgp rib out-excluding-owner": true,
}

// heredocOpen matches a heredoc redirect (`<<EOF`, `<<-'EOF'`, `<< "EOF"`) so
// the demo scan can skip the prose body that follows.
var heredocOpen = regexp.MustCompile(`<<-?\s*(["']?[A-Za-z_][A-Za-z0-9_]*["']?)`)

// zeGlobalFlagWithValue lists the global flags that consume the following
// token, so the scan does not mistake a flag VALUE for the command word.
// Mirrors the value-consuming cases of zeFlags parsing in
// cmd/ze/ze_core_dispatch.go.
var zeGlobalFlagWithValue = map[string]bool{
	"--plugin":             true,
	"--web":                true,
	"--mcp":                true,
	"--mcp-secret":         true,
	"--pprof":              true,
	"--config-file":        true,
	"--config-dir":         true,
	"--log-destination":    true,
	"--log-source-address": true,
	"-f":                   true,
}

// flagRE matches a CLI flag spelling (`--foo`) in a YANG file.
var flagRE = regexp.MustCompile(`--[a-z]`)

// containerRE matches a top-of-line YANG `container <name> {` declaration.
var containerRE = regexp.MustCompile(`^\s*container\s+([a-z][a-z0-9-]*)\s*\{`)

// Floor is the least each population may hold before the gate refuses to
// believe it read the tree.
//
// A gate that walks a directory tree can go green two ways: it found no
// violation, or it found no FILE. The script this replaces could not tell those
// apart, so a run from the wrong directory, or over a checkout missing a
// directory, printed OK. Each floor is set well under the count this checkout
// carries, so it fires on a tree that was never read rather than on a tree that
// shrank.
type Floor struct {
	// YANGFiles is the least .yang files the R3 scan must see under internal/.
	YANGFiles int
	// Roots is the least registered root handlers the AST scan must resolve.
	Roots int
	// DemoScripts is the least checked-in demo definitions the call-site scan
	// must read.
	DemoScripts int
	// LeRoots is the least registered le commands the registry scan must hold.
	LeRoots int
	// GoFiles is the least Go sources the flag scan must parse under cmd/ze
	// and internal.
	GoFiles int
	// FlagSets is the least flag.NewFlagSet call sites it must resolve.
	FlagSets int
}

// DefaultFloor is what le passes. The counts on 2026-08-30 were 217 .yang
// files, 39 roots, 19 terminal-demo definitions, 86 le commands, 4,590 Go
// sources and 94 resolved flag sets. Roots lost three on 2026-09-25, when
// spec-le-subject-first-command-tree Phase 3 retired the ze roots
// `analyze`, `chaos` and `perf` into le, so its floor fell by the same three.
var DefaultFloor = Floor{
	YANGFiles: 100, Roots: 17, DemoScripts: 10, LeRoots: 60,
	GoFiles: 1000, FlagSets: 40,
}

// Check walks every feeder of the grammar gate over tree and answers what it
// found.
//
// The error is a population it could not read or one that fell under its floor,
// which is a different fact from a grammar violation and never renders as a
// clean page.
// Check runs every feeder over one checkout.
//
// leRoots is the le command surface, passed in rather than read from the
// registry here. This package cannot import le's composition root, which
// blank-imports it, so a registry read from inside this package sees only
// whatever the calling binary happens to have linked: one command in its own
// test binary, and eighty-six in le. Taking the population as an argument is
// what makes the floor mean the same thing in both.
func Check(tree string, floor Floor, leRoots []string) (Result, error) {
	schema, err := yang.DefaultLoader()
	if err != nil {
		return Result{}, fmt.Errorf("load YANG: %w", err)
	}
	commandTree := yang.BuildCommandTree(schema)

	result := Result{Exempt: map[string]int{}}
	walk(commandTree, "", &result)
	if result.DisplayCommandsChecked == 0 {
		return Result{}, fmt.Errorf("the R10 scan checked 0 display commands under %s: the YANG command tree was not read", tree)
	}
	checkPositionConflicts(commandTree, &result)

	flags, yangFiles, err := flagInYANG(tree)
	if err != nil {
		return Result{}, err
	}
	if yangFiles < floor.YANGFiles {
		return Result{}, fmt.Errorf("the R3 scan read %d .yang files under %s, below the floor of %d: this tree was not read", yangFiles, tree, floor.YANGFiles)
	}
	result.FlagInYANG = flags

	// Feeder 4: the root namespace. Root handlers are registered outside the
	// YANG command tree, so the walk above never sees them; a hyphenated root
	// whose left segment names a namespace on another surface (a YANG verb or
	// object container) would sit undetected -- exactly how traffic-control /
	// isis-decode / ospf-decode / update-serve stayed green for a whole
	// migration. Enumerate the registered roots from source and check them
	// against the cross-surface namespace set (verbs + containers).
	namespaces := map[string]bool{}
	for verb := range commandTree.Children {
		namespaces[verb] = true
	}
	containers, err := yangContainerNames(tree)
	if err != nil {
		return Result{}, err
	}
	for name := range containers {
		namespaces[name] = true
	}

	surface, err := scanGoSurface(tree)
	if err != nil {
		return Result{}, err
	}
	if surface.FilesRead < floor.GoFiles {
		return Result{}, fmt.Errorf("the Go scan parsed %d sources under %s, below the floor of %d: this tree was not read", surface.FilesRead, tree, floor.GoFiles)
	}
	roots := surface.Roots
	if len(roots) < floor.Roots {
		return Result{}, fmt.Errorf("the root scan resolved %d registered roots under %s, below the floor of %d: this tree was not read", len(roots), tree, floor.Roots)
	}
	if len(surface.FlagSets) < floor.FlagSets {
		return Result{}, fmt.Errorf("the flag scan resolved %d flag sets under %s, below the floor of %d: this tree was not read", len(surface.FlagSets), tree, floor.FlagSets)
	}
	result.RootsChecked = len(roots)
	for _, finding := range grammar.CheckRootNamespace(roots, namespaces) {
		if rootNamespaceExempt[finding.Command] {
			result.RootExempt++
			continue
		}
		result.Findings = append(result.Findings, finding)
	}

	// Feeder 5: the repository's own call sites. `-` is the stdin sentinel that
	// survives in zeDispatch beside the verbs and roots.
	accepted := map[string]bool{"-": true}
	for verb := range commandTree.Children {
		accepted[verb] = true
	}
	for _, name := range roots {
		accepted[name] = true
	}
	launches, scripts, err := demoLaunchHits(tree, accepted)
	if err != nil {
		return Result{}, err
	}
	if scripts < floor.DemoScripts {
		return Result{}, fmt.Errorf("the call-site scan read %d demo scripts under %s, below the floor of %d: this tree was not read", scripts, tree, floor.DemoScripts)
	}
	result.DemoLaunch, result.DemoScripts = launches, scripts

	// Feeder 6: le's own root surface. The four feeders above read ze's YANG
	// command tree, and le registers into neither the tree nor the wire
	// methods, so nothing had ever checked it. That is the same hole
	// root-namespace-grammar.md records for ze's roots, one surface along.
	if len(leRoots) < floor.LeRoots {
		return Result{}, fmt.Errorf("the le scan resolved %d registered commands, below the floor of %d: this registry was not read", len(leRoots), floor.LeRoots)
	}
	result.LeRootsChecked = len(leRoots)
	for _, finding := range grammar.CheckRootNamespace(leRoots, leNamespaces(leRoots)) {
		if leNamespaceExempt[finding.Command] {
			result.LeExempt++
			continue
		}
		result.Findings = append(result.Findings, finding)
	}

	// Feeder 7: which register a token belongs to. The six feeders above judge
	// the command MODEL, where a flag is banned outright. This one judges the
	// offline surface, where a flag is legal and the question is which token
	// may wear one (internal/le/cli/grammar/flags.go).
	daemonPaths := map[string]bool{}
	commandPaths(commandTree, "", daemonPaths)
	checkFlagRegister(surface, daemonPaths, roots, &result)

	// Gates 1-3: display metadata (M1/M2), display path purity (P1/P2), and
	// pipe naming and alias field parity (N1/N2), each with a floored
	// population and a Feeder 7-style keyed debt ledger (displaydebt.go).
	if err := checkDisplayPipeGates(commandTree, tree, &result); err != nil {
		return Result{}, err
	}

	sort.Slice(result.Findings, func(i, j int) bool {
		if result.Findings[i].Command != result.Findings[j].Command {
			return result.Findings[i].Command < result.Findings[j].Command
		}
		return result.Findings[i].Rule < result.Findings[j].Rule
	})
	result.Valid = len(result.Findings) == 0 && len(result.FlagInYANG) == 0 &&
		len(result.DemoLaunch) == 0 && len(result.FlagFindings) == 0 &&
		len(result.DisplayFindings) == 0
	return result, nil
}

// walk checks one level of the command tree and descends.
func walk(node *command.Node, prefix string, result *Result) {
	if node == nil {
		return
	}
	// R9: sibling namespace collision, checked once per level over this node's
	// children.
	names := make([]string, 0, len(node.Children))
	for name := range node.Children {
		names = append(names, name)
	}
	for _, finding := range grammar.CheckSiblings(prefix, names) {
		if pendingNamespaceSplit[finding.Command] {
			result.PendingSplit++
			continue
		}
		if treeNamespaceExempt[finding.Command] {
			result.TreeExempt++
			continue
		}
		result.Findings = append(result.Findings, finding)
	}
	for name, child := range node.Children {
		path := name
		if prefix != "" {
			var tb textbuf.Buffer
			path = tb.Str(prefix).Byte(' ').Str(name).String()
		}
		if child.WireMethod != "" {
			if category, ok := grammar.ExemptCategory(child.WireMethod); ok {
				result.Exempt[category]++
			} else {
				result.Checked++
				if grammar.IsCheckedDisplayNode(path, child) {
					result.DisplayCommandsChecked++
				}
				result.Findings = append(result.Findings, grammar.CheckName(path)...)
				result.Findings = append(result.Findings, grammar.CheckNode(path, child)...)
			}
		}
		walk(child, path, result)
	}
}

// flagInYANG scans every .yang file under tree's internal/ for `--flag`
// spellings, which must never appear in the command model (R3). urn:/http/xml
// lines are namespace noise, not command grammar. It answers the hits and the
// number of files it read, which is what the floor is measured against.
func flagInYANG(tree string) ([]FlagHit, int, error) {
	var hits []FlagHit
	read := 0
	err := walkYANG(tree, func(rel string, scanner *bufio.Scanner) error {
		read++
		for line := 1; scanner.Scan(); line++ {
			text := scanner.Text()
			if !flagRE.MatchString(text) {
				continue
			}
			if strings.Contains(text, "urn:") || strings.Contains(text, "http") || strings.Contains(text, "xml") {
				continue
			}
			hits = append(hits, FlagHit{File: rel, Line: line, Text: strings.TrimSpace(text)})
		}
		return scanner.Err()
	})
	if err != nil {
		return nil, 0, err
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].File != hits[j].File {
			return hits[i].File < hits[j].File
		}
		return hits[i].Line < hits[j].Line
	})
	return hits, read, nil
}

// yangContainerNames answers every YANG container token name under tree's
// internal/. These are the object namespaces (traffic, isis, ospf, bgp, ...)
// that a root command's left hyphen-segment must not silently shadow. Scanning
// source rather than the built command tree keeps this independent of which
// feature build tags are on when the gate runs (isis/ospf command modules are
// feature-gated).
func yangContainerNames(tree string) (map[string]bool, error) {
	names := map[string]bool{}
	err := walkYANG(tree, func(_ string, scanner *bufio.Scanner) error {
		for scanner.Scan() {
			if match := containerRE.FindStringSubmatch(scanner.Text()); match != nil {
				names[match[1]] = true
			}
		}
		return scanner.Err()
	})
	if err != nil {
		return nil, err
	}
	return names, nil
}

// walkYANG calls read for every .yang file under tree's internal/, handing it
// the repository-relative path and an open scanner.
//
// Every error reaches the caller. A file that cannot be opened, a walk that
// cannot descend and a line too long to scan each mean the gate read less than
// its population, and the script this replaces answered all three by carrying
// on with fewer hits.
func walkYANG(tree string, read func(rel string, scanner *bufio.Scanner) error) error {
	base := filepath.Join(tree, "internal")
	return filepath.WalkDir(base, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && entry.Name() == "testdata" {
			return filepath.SkipDir
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".yang") {
			return nil
		}
		rel, relErr := filepath.Rel(tree, path)
		if relErr != nil {
			return relErr
		}
		file, openErr := os.Open(path) //nolint:gosec // repository path
		if openErr != nil {
			return openErr
		}
		defer file.Close() //nolint:errcheck // read-only scan
		return read(filepath.ToSlash(rel), bufio.NewScanner(file))
	})
}

// demoLaunchHits reports every `ze <token>` invocation in the checked-in
// terminal-demo definitions whose token is not in accepted, and the number of
// definitions it read.
//
// Feeder 5 of the grammar gate. The other feeders check how commands are
// declared; this one checks the repository's own call sites. Terminal demos
// need Docker and run from `./le site terminal-demo`, so the pre-commit gate does not
// execute them. When `ze <config-file>` was removed in favor of
// `ze start <config-file>`, thirteen demos kept the dead form and the deploy
// workflow stayed red for four days.
func demoLaunchHits(tree string, accepted map[string]bool) ([]DemoLaunchHit, int, error) {
	var files []string
	for _, pattern := range []string{
		filepath.Join(tree, "demos", "terminal", "*", "*.tape"),
		filepath.Join(tree, "demos", "terminal", "*", "*.cjs"),
		filepath.Join(tree, "demos", "terminal", "*.tape"),
	} {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			return nil, 0, err
		}
		files = append(files, matches...)
	}
	slices.Sort(files)

	var hits []DemoLaunchHit
	for _, path := range files {
		rel, relErr := filepath.Rel(tree, path)
		if relErr != nil {
			return nil, 0, relErr
		}
		found, scanErr := scanDemoScript(path, filepath.ToSlash(rel), accepted)
		if scanErr != nil {
			// An unread definition is an unchecked call site, which is the
			// reason this feeder exists.
			return nil, 0, scanErr
		}
		hits = append(hits, found...)
	}
	return hits, len(files), nil
}

// scanDemoScript reports every dead launch form in one demo definition.
func scanDemoScript(path, rel string, accepted map[string]bool) ([]DemoLaunchHit, error) {
	file, err := os.Open(path) //nolint:gosec // repository path
	if err != nil {
		return nil, err
	}
	defer file.Close() //nolint:errcheck // read-only scan

	var hits []DemoLaunchHit
	scanner := bufio.NewScanner(file)
	heredoc := "" // terminator while inside a heredoc body, "" otherwise
	for line := 1; scanner.Scan(); line++ {
		text := scanner.Text()
		trimmed := strings.TrimSpace(text)
		// Heredoc bodies are prose, not commands: cards.sh narrates "a fresh
		// ZeFS database with ze init, list and validate ...". Tokenising that
		// yields `init,` and a false positive.
		if heredoc != "" {
			if trimmed == heredoc {
				heredoc = ""
			}
			continue
		}
		if match := heredocOpen.FindStringSubmatch(text); match != nil {
			heredoc = strings.Trim(match[1], `"'`)
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		command := text
		if rest, ok := strings.CutPrefix(trimmed, "Type "); ok {
			quoted := strings.TrimSpace(rest)
			unquoted, unquoteErr := strconv.Unquote(quoted)
			if unquoteErr != nil {
				return nil, fmt.Errorf("read %s:%d: invalid Type command: %w", rel, line, unquoteErr)
			}
			command = unquoted
		}
		for _, token := range launchTokens(strings.Fields(command)) {
			if accepted[token] {
				continue
			}
			hits = append(hits, DemoLaunchHit{File: rel, Line: line, Token: token})
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", rel, err)
	}
	return hits, nil
}

// launchTokens answers the command word of every `ze ...` invocation on one
// line. A bare `ze`, a shell redirect, and a variable the static scan cannot
// resolve are each no launch-form claim and answer nothing.
func launchTokens(fields []string) []string {
	var tokens []string
	for i, field := range fields {
		if field != "ze" {
			continue
		}
		token := ""
		for j := i + 1; j < len(fields); j++ {
			word := fields[j]
			if zeGlobalFlagWithValue[word] {
				j++ // this flag's value, never the command word
				continue
			}
			if strings.HasPrefix(word, "-") && word != "-" {
				continue // value-less global flag
			}
			token = word
			break
		}
		if token == "" || strings.HasPrefix(token, ">") || strings.HasPrefix(token, "$") ||
			token == "|" || token == "||" || token == "&&" || token == ";" {
			continue
		}
		tokens = append(tokens, token)
	}
	return tokens
}
