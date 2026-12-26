// Design: docs/architecture/cli/root-namespace-grammar.md -- Gates 1-3 (M1/M2, P1/P2, N1/N2) and debt ledgers
// Related: cligrammar.go -- calls checkDisplayPipeGates during Check
// Related: flagdebt.go -- Feeder 7 debt-ledger pattern mirrored here

package cligrammar

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/grammar"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginregistry "github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// displayDebtKey uniquely identifies one tracked violation in Gates 1-3 so a
// debt-listed command that introduces a NEW violation on another rule or item
// still fails the gate.
type displayDebtKey struct {
	Rule    string
	Command string
	Item    string
}

// formatDisplayDebtKey renders a debt key in the single-line form printed in
// reports ("<rule> <command> (<item>)").
func formatDisplayDebtKey(key displayDebtKey) string {
	var tb textbuf.Buffer
	tb.Str(key.Rule).Byte(' ').Str(key.Command)
	if key.Item != "" {
		tb.Str(" (").Str(key.Item).Byte(')')
	}
	return tb.String()
}

// Command and item names positions.go shares with the reports.
const (
	cmdShowCapture = "show capture"
	cmdShowRoute   = "show route"
	itemLimit      = "limit"
	itemPrefix     = "prefix"
)

// displayMetadataDebt is this checkout's tracked Gate 1 debt (M1 missing
// answer-shape, M2 missing column-orders for tab/map). Every entry is counted
// and printed; an unlisted violation fails the gate, and a resolved entry
// prints `FIXED, delete this entry` without reddening concurrent sessions.
// spec-cli-command-rationalization-families burned it to zero: a new
// violation is fixed at the command's registration, never listed here.
var displayMetadataDebt = map[displayDebtKey]string{}

// displayPathDebt is this checkout's tracked Gate 2 debt (P1 path-baked view
// words at token index >= 2, P2 path-baked filter/selector/paging leaves).
// It is empty for the same reason as displayMetadataDebt.
var displayPathDebt = map[displayDebtKey]string{}

// pipeNamingDebt is this checkout's tracked Gate 3 debt (N1 ad-hoc ArgText
// pipes without Keys and retired view synonyms; N2 pipe alias projected fields
// missing from declared column-orders). It is empty for the same reason as
// displayMetadataDebt.
var pipeNamingDebt = map[displayDebtKey]string{}

// visibleCommand is one command collected from the YANG command tree, compiled-in
// plugin registrations, or local command registry for Gates 1-3.
type visibleCommand struct {
	path             string
	node             *command.Node
	pipeLayerReached bool
}

// checkDisplayPipeGates runs Gates 1-3 (M1/M2, P1/P2, N1/N2) over the live
// visible command surface, enforces non-zero population floors, and partitions
// findings against the three Feeder 7-style debt ledgers.
func checkDisplayPipeGates(commandTree *command.Node, tree string, result *Result) error {
	visible := collectVisibleCommands(commandTree)
	declarations := command.ReadDeclarations()

	var (
		metaEntries  []grammar.DisplayMetadataEntry
		pathEntries  []grammar.DisplayPathEntry
		pipeEntries  []grammar.PipeNamingEntry
		aliasEntries []grammar.PipeAliasEntry
	)

	for _, cmd := range visible {
		declared := declarations.ForCommand(cmd.path)
		if isDisplayPath(cmd.path) {
			pathEntries = append(pathEntries, grammar.DisplayPathEntry{
				Command: cmd.path,
				Node:    cmd.node,
			})
			if cmd.pipeLayerReached {
				metaEntries = append(metaEntries, grammar.DisplayMetadataEntry{
					Command:          cmd.path,
					PipeLayerReached: true,
					ShapeDeclared:    declared.ShapeDeclared,
					Shape:            declared.Shape,
					ColumnOrders:     len(declared.Columns),
				})
			}
		}
		if len(declared.Operations) > 0 || len(declared.Aliases) > 0 {
			result.PipeDeclarationsChecked++
			if len(declared.Operations) > 0 {
				pipeEntries = append(pipeEntries, grammar.PipeNamingEntry{
					Command:    cmd.path,
					Operations: declared.Operations,
				})
			}
			if len(declared.Aliases) > 0 {
				aliasEntries = append(aliasEntries, grammar.PipeAliasEntry{
					Command:      cmd.path,
					Aliases:      declared.Aliases,
					ColumnOrders: declared.Columns,
				})
			}
		}
	}

	result.DisplayMetadataChecked = len(metaEntries)
	result.DisplayPathPurityChecked = len(pathEntries)

	if result.DisplayMetadataChecked == 0 {
		return fmt.Errorf("gate 1 checked 0 piped display commands under %s: the command surface was not read", tree)
	}
	if result.DisplayPathPurityChecked == 0 {
		return fmt.Errorf("gate 2 checked 0 display commands under %s: the command surface was not read", tree)
	}
	if result.PipeDeclarationsChecked == 0 {
		return fmt.Errorf("gate 3 checked 0 commands with declared pipe operations or aliases under %s: the declaration registries were not read", tree)
	}

	metaOpen, metaDebt := partitionDisplayDebt(grammar.CheckDisplayMetadata(metaEntries), displayMetadataDebt)
	pathOpen, pathDebt := partitionDisplayDebt(grammar.CheckDisplayPathPurity(pathEntries), displayPathDebt)

	pipeFindings := grammar.CheckPipeNaming(pipeEntries)
	pipeFindings = append(pipeFindings, grammar.CheckPipeAliasFields(aliasEntries)...)
	pipeOpen, pipeDebt := partitionDisplayDebt(pipeFindings, pipeNamingDebt)

	result.DisplayMetadataDebt = metaDebt
	result.DisplayPathDebt = pathDebt
	result.PipeNamingDebt = pipeDebt

	open := make([]grammar.DisplayGateFinding, 0, len(metaOpen)+len(pathOpen)+len(pipeOpen))
	open = append(open, metaOpen...)
	open = append(open, pathOpen...)
	open = append(open, pipeOpen...)
	sort.Slice(open, func(i, j int) bool {
		if open[i].Rule != open[j].Rule {
			return open[i].Rule < open[j].Rule
		}
		if open[i].Command != open[j].Command {
			return open[i].Command < open[j].Command
		}
		return open[i].Item < open[j].Item
	})
	result.DisplayFindings = open
	return nil
}

// collectVisibleCommands joins visible commands from the YANG command tree,
// compiled-in plugin registrations, and non-le local commands into a single
// deterministic sorted slice, matching clicatalog.Collect's discovery scope.
func collectVisibleCommands(commandTree *command.Node) []visibleCommand {
	handledWire := make(map[string]bool)
	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		if reg.Handler != nil {
			handledWire[reg.WireMethod] = true
		}
	}

	daemonServed := make(map[string]bool)
	byPath := make(map[string]visibleCommand)

	var walkTree func(node *command.Node, prefix string)
	walkTree = func(node *command.Node, prefix string) {
		if node == nil {
			return
		}
		for name, child := range node.Children {
			path := name
			if prefix != "" {
				var tb textbuf.Buffer
				path = tb.Str(prefix).Byte(' ').Str(name).String()
			}
			if child.WireMethod != "" {
				collectYANGCommand(commandTree, path, child, handledWire, daemonServed, byPath)
			}
			walkTree(child, path)
		}
	}
	walkTree(commandTree, "")

	for _, registration := range pluginregistry.AllWithoutYANG() {
		for i := range registration.Commands {
			decl := &registration.Commands[i]
			// HiddenAtPath below is the only hidden source: the node of the
			// command's path decides (spec cli-command-rationalization-families
			// AC-100).
			path := normalizeGrammarPath(decl.Name)
			if path == "" {
				continue
			}
			fields := strings.Fields(path)
			if command.HiddenAtPath(commandTree, fields) {
				continue
			}
			daemonServed[path] = true
			if _, exists := byPath[path]; exists {
				continue
			}
			byPath[path] = visibleCommand{
				path: path,
				node: command.FindNode(commandTree, fields),
			}
		}
	}

	for _, local := range command.ListLocal() {
		path := normalizeGrammarPath(local.Path)
		if path == "" {
			continue
		}
		if strings.HasPrefix(path, "le ") {
			continue
		}
		fields := strings.Fields(path)
		if command.HiddenAtPath(commandTree, fields) {
			continue
		}
		if _, exists := byPath[path]; exists {
			continue
		}
		byPath[path] = visibleCommand{
			path: path,
			node: command.FindNode(commandTree, fields),
		}
	}

	paths := make([]string, 0, len(byPath))
	for path := range byPath {
		paths = append(paths, path)
	}
	slices.Sort(paths)

	daemonLookup := func(candidate string) bool { return daemonServed[candidate] }
	out := make([]visibleCommand, 0, len(paths))
	for _, path := range paths {
		entry := byPath[path]
		entry.pipeLayerReached = command.PipeLayerReached(path, daemonLookup)
		out = append(out, entry)
	}
	return out
}

// collectYANGCommand adds one visible, non-exempt, non-modifier YANG command
// node into byPath and records whether a builtin RPC handler serves it.
func collectYANGCommand(
	commandTree *command.Node,
	path string,
	child *command.Node,
	handledWire, daemonServed map[string]bool,
	byPath map[string]visibleCommand,
) {
	if child.Modifier != command.ModifierNone {
		return
	}
	if _, exempt := grammar.ExemptCategory(child.WireMethod); exempt {
		return
	}
	fields := strings.Fields(path)
	if command.HiddenAtPath(commandTree, fields) {
		return
	}
	if handledWire[child.WireMethod] {
		daemonServed[path] = true
	}
	byPath[path] = visibleCommand{path: path, node: child}
}

// isDisplayPath reports whether path starts with a display verb (`show` or
// `monitor`).
func isDisplayPath(path string) bool {
	if strings.HasPrefix(path, command.VerbShow+" ") {
		return true
	}
	return strings.HasPrefix(path, command.VerbMonitor+" ")
}

// normalizeGrammarPath trims, collapses spaces, and lowercases a command path.
func normalizeGrammarPath(path string) string {
	fields := strings.Fields(path)
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(textbuf.Join(fields, " "))
}

// partitionDisplayDebt splits findings into open (failing) violations and
// tracked debt entries, mirroring Feeder 7's partitionDebt: an unlisted
// violation fails the gate, while a resolved debt entry reports Present == 0
// (`FIXED, delete this entry`) without failing the gate.
func partitionDisplayDebt(
	findings []grammar.DisplayGateFinding,
	ledger map[displayDebtKey]string,
) ([]grammar.DisplayGateFinding, []DisplayDebt) {
	var open []grammar.DisplayGateFinding
	present := make(map[displayDebtKey]int, len(ledger))
	for _, finding := range findings {
		key := displayDebtKey{
			Rule:    finding.Rule,
			Command: finding.Command,
			Item:    finding.Item,
		}
		if _, tracked := ledger[key]; tracked {
			present[key]++
			continue
		}
		open = append(open, finding)
	}

	keys := make([]displayDebtKey, 0, len(ledger))
	for key := range ledger {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Rule != keys[j].Rule {
			return keys[i].Rule < keys[j].Rule
		}
		if keys[i].Command != keys[j].Command {
			return keys[i].Command < keys[j].Command
		}
		return keys[i].Item < keys[j].Item
	})

	debt := make([]DisplayDebt, 0, len(keys))
	for _, key := range keys {
		debt = append(debt, DisplayDebt{
			Entry:   formatDisplayDebtKey(key),
			Reason:  ledger[key],
			Tracked: 1,
			Present: present[key],
		})
	}

	sort.Slice(open, func(i, j int) bool {
		if open[i].Rule != open[j].Rule {
			return open[i].Rule < open[j].Rule
		}
		if open[i].Command != open[j].Command {
			return open[i].Command < open[j].Command
		}
		return open[i].Item < open[j].Item
	})
	return open, debt
}
