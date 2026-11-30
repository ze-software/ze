// Design: docs/architecture/config/yang-config-design.md -- YANG command tree extensions
// Related: validator_registry.go -- ze:validate extension (same pattern)

package yang

import (
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"

	gyang "github.com/openconfig/goyang/pkg/yang"

	"github.com/ze-software/ze/internal/core/textbuf"

	"github.com/ze-software/ze/internal/component/command"
)

// cmdModuleSuffix identifies YANG command tree modules by naming convention.
const cmdModuleSuffix = "-cmd"

// CommandMetadata holds a command tree and the dispatch and help maps derived
// from it. Each build owns its tree. The argument definitions are read-only.
type CommandMetadata struct {
	Tree         *command.Node
	WireToPaths  map[string][]string
	WireToPath   map[string]string
	Descriptions map[string]string
	Help         map[string]string
	ArgDefs      map[string][]command.ArgDef
}

// BuildCommandMetadata merges the command modules once for a caller that needs
// both the tree and its indexes.
func BuildCommandMetadata(schema *Resolved) CommandMetadata {
	m := CommandMetadata{
		Tree:         BuildCommandTree(schema),
		WireToPaths:  make(map[string][]string),
		Descriptions: make(map[string]string),
		Help:         make(map[string]string),
		ArgDefs:      make(map[string][]command.ArgDef),
	}
	collectPaths(m.Tree, "", m.WireToPaths)
	m.WireToPath = canonicalWirePaths(m.WireToPaths)
	collectNodeText(m.Tree, "", m.Descriptions, nodeDescription)
	collectNodeText(m.Tree, "", m.Help, nodeHelp)
	collectArgDefs(m.Tree, "", m.ArgDefs)
	return m
}

// WireMethodToPaths walks all -cmd YANG modules and builds a map from
// WireMethod (ze:command argument) to all CLI paths (space-joined tree paths).
// Multiple paths per wire method represent command aliases.
func WireMethodToPaths(schema *Resolved) map[string][]string {
	result := make(map[string][]string)
	tree := BuildCommandTree(schema)
	collectPaths(tree, "", result)
	return result
}

// WireMethodToPath returns the lexicographically smallest CLI path for each
// wire method so restarts produce consistent authz context.
// Callers that need all aliases should use WireMethodToPaths.
func WireMethodToPath(schema *Resolved) map[string]string {
	return canonicalWirePaths(WireMethodToPaths(schema))
}

func canonicalWirePaths(paths map[string][]string) map[string]string {
	result := make(map[string]string, len(paths))
	for method, ps := range paths {
		if len(ps) == 0 {
			continue
		}
		best := ps[0]
		for _, p := range ps[1:] {
			if p < best {
				best = p
			}
		}
		result[method] = best
	}
	return result
}

// collectPaths recursively walks the command tree and collects WireMethod -> path mappings.
func collectPaths(node *command.Node, prefix string, result map[string][]string) {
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
			result[child.WireMethod] = append(result[child.WireMethod], path)
		}
		collectPaths(child, path, result)
	}
}

// PathToDescription walks all -cmd YANG modules and builds a map from
// CLI path (space-joined) to the node's one-line SUMMARY, which the ze:help
// extension declares. Used to populate help text when registering commands in
// the dispatcher. The long explanation a node declares with the YANG
// description statement is a separate field and is not in this map.
func PathToDescription(schema *Resolved) map[string]string {
	result := make(map[string]string)
	collectNodeText(BuildCommandTree(schema), "", result, nodeDescription)
	return result
}

// PathToHelp walks all -cmd YANG modules and builds a map from CLI path
// (space-joined) to the node's LONG explanation, which the YANG description
// statement declares. Only the help page for that one command reads it.
//
// A node that declares no explanation is absent from the map. That is not a
// defect: the help page then prints the summary alone (PathToDescription).
func PathToHelp(schema *Resolved) map[string]string {
	result := make(map[string]string)
	collectNodeText(BuildCommandTree(schema), "", result, nodeHelp)
	return result
}

// nodeDescription and nodeHelp select which of a node's two help texts a walk
// collects. Each is named for the field it reads, so a call site says which
// half it is building a map of.
func nodeDescription(node *command.Node) string { return node.ShortHelp }

func nodeHelp(node *command.Node) string { return node.Description }

// collectNodeText recursively walks the command tree and collects path -> the
// text `pick` reads from each node. A node whose text is empty is absent from
// the map, whatever the node's other help field holds.
func collectNodeText(node *command.Node, prefix string, result map[string]string, pick func(*command.Node) string) {
	if node == nil {
		return
	}
	for name, child := range node.Children {
		path := name
		if prefix != "" {
			var tb textbuf.Buffer
			path = tb.Str(prefix).Byte(' ').Str(name).String()
		}
		if text := pick(child); text != "" {
			result[path] = text
		}
		collectNodeText(child, path, result, pick)
	}
}

// PathToTaskSupport walks all -cmd YANG modules and builds a map from
// CLI path to ze:task-support value. Paths without the extension are absent.
func PathToTaskSupport(schema *Resolved) map[string]string {
	result := make(map[string]string)
	tree := BuildCommandTree(schema)
	collectTaskSupport(tree, "", result)
	return result
}

func collectTaskSupport(node *command.Node, prefix string, result map[string]string) {
	if node == nil {
		return
	}
	for name, child := range node.Children {
		path := name
		if prefix != "" {
			var tb textbuf.Buffer
			path = tb.Str(prefix).Byte(' ').Str(name).String()
		}
		if child.TaskSupport != "" {
			result[path] = child.TaskSupport
		}
		collectTaskSupport(child, path, result)
	}
}

// PathToArgDefs walks all -cmd YANG modules and builds a map from CLI path
// to ArgDef slices. Only paths with at least one ArgDef are included.
func PathToArgDefs(schema *Resolved) map[string][]command.ArgDef {
	result := make(map[string][]command.ArgDef)
	tree := BuildCommandTree(schema)
	collectArgDefs(tree, "", result)
	return result
}

func collectArgDefs(node *command.Node, prefix string, result map[string][]command.ArgDef) {
	if node == nil {
		return
	}
	for name, child := range node.Children {
		path := name
		if prefix != "" {
			var tb textbuf.Buffer
			path = tb.Str(prefix).Byte(' ').Str(name).String()
		}
		if len(child.ArgDefs) > 0 {
			result[path] = child.ArgDefs
		}
		collectArgDefs(child, path, result)
	}
}

// BuildCommandTree walks all -cmd YANG modules of schema and builds
// a merged command.Node tree. Multiple modules contributing to the same
// container path (e.g., 4 modules defining peer > ...) are merged.
// Every node takes its summary from the ze:help extension and its long
// explanation from the YANG description statement, whether or not it carries
// ze:command.
// Grouping containers (no ze:command) become navigation-only branches.
func BuildCommandTree(schema *Resolved) *command.Node {
	root := &command.Node{Children: make(map[string]*command.Node)}

	// Collect and sort -cmd module names for deterministic merge order.
	var cmdModules []string
	for _, name := range schema.ModuleNames() {
		if strings.HasSuffix(name, cmdModuleSuffix) {
			cmdModules = append(cmdModules, name)
		}
	}
	slices.Sort(cmdModules)

	for _, name := range cmdModules {
		entry := schema.GetEntry(name)
		if entry == nil || entry.Dir == nil {
			continue
		}
		schema.patterns.mergeYANGEntry(root, entry)
	}

	inheritArgDefs(root, nil)
	inheritCommandHidden(root)

	validateTreeOf(schema, root)

	return root
}

// inheritCommandHidden runs after all module branches are merged, so a hidden
// grouping also hides commands contributed beneath it by another module.
// Recursion follows the resolved command schema, as inheritArgDefs does.
func inheritCommandHidden(node *command.Node) {
	for _, child := range node.Children {
		if node.Hidden {
			child.Hidden = true
		}
		inheritCommandHidden(child)
	}
}

// inheritArgDefs carries the leaves a non-command container declares down to
// every command beneath it, anchored to that container's keyword.
//
// A container that names an object declares the value the operator types after
// its keyword ONCE, and each command under it acts on that object: `request
// interface <name> up`, `<name> down`, `<name> mtu <bytes>`. Declaring the leaf
// on each command instead put the value after the LAST keyword, which is a line
// no operator types (spec-generated-command-usage, Known Limitations).
//
// It runs after every module is merged, never during the merge, because the
// container and the commands under it can come from different modules:
// `request peer` declares the selector in ze-peer-cmd.yang while `request peer
// refresh` is declared in ze-refresh-cmd.yang. A walk that carried the leaf
// down during the merge would give it to whichever module happened to be
// merged after the one that declared it.
//
// Three nodes contribute nothing. A command's OWN leaves stay its own, because
// a command that is also a path node states its arguments for itself. A
// modifier group's leaves belong to the group. And a command declaring
// ze:inherit "none" acts on no single member of the set, so nothing reaches it.
//
// The recursion is over a tree this process built from its own embedded
// modules. No peer chooses its depth (docs/contributing/ze-go-style.md).
func inheritArgDefs(node *command.Node, inherited []command.ArgDef) (taken bool) {
	for _, child := range node.Children {
		if child == nil {
			continue
		}
		below := inherited
		declares := false
		switch {
		case child.WireMethod != "":
			if child.Inherit == command.ArgInheritAncestors {
				child.ArgDefs = withInheritedArgDefs(inherited, child.ArgDefs)
				taken = true
			}
		case child.Modifier == command.ModifierNone && len(child.ArgDefs) > 0:
			below = appendAnchored(inherited, child.Name, child.ArgDefs)
			child.ArgDefs = nil
			declares = true
		}
		reached := inheritArgDefs(child, below)
		taken = taken || reached
		if declares && !reached {
			// The container states a value no command can be given, so the
			// model carries a leaf nothing renders and nothing binds. Saying so
			// is the whole repair (ai/rules/evidence.md).
			slog.Warn("YANG grouping container declares a value no command below it takes", "node", child.Name)
		}
	}
	return taken
}

// appendAnchored copies inherited and adds each of a container's own leaves to
// it, anchored to that container's keyword. The copy is what keeps one
// container's leaf out of a sibling's subtree: the slice the caller holds is
// shared by every branch below it.
func appendAnchored(inherited []command.ArgDef, container string, defs []command.ArgDef) []command.ArgDef {
	next := make([]command.ArgDef, 0, len(inherited)+len(defs))
	next = append(next, inherited...)
	for i := range defs {
		next = append(next, defs[i].WithAnchor(container))
	}
	return next
}

// withInheritedArgDefs puts the inherited values in front of the command's own,
// so the published list reads in the order an operator types it.
//
// A command that declares a leaf of its own by the same name keeps its own: the
// nearer declaration is the more specific one, and two definitions of one name
// would make which type applies depend on a slice position.
func withInheritedArgDefs(inherited, own []command.ArgDef) []command.ArgDef {
	if len(inherited) == 0 {
		return own
	}
	defs := make([]command.ArgDef, 0, len(inherited)+len(own))
	for i := range inherited {
		if argDefNamed(own, inherited[i].Name()) {
			continue
		}
		defs = append(defs, inherited[i])
	}
	return append(defs, own...)
}

// argDefNamed reports whether defs holds a definition called name.
func argDefNamed(defs []command.ArgDef, name string) bool {
	for i := range defs {
		if defs[i].Name() == name {
			return true
		}
	}
	return false
}

// validatedTree is the module set whose command tree validateTreeOf judged
// last. A process judges its compiled-in set, then, when it publishes the
// modules of external plugins, the joined set, so a command an external
// plugin brings is judged as a compiled-in one is. nil until the first build.
var validatedTree struct {
	mu  sync.Mutex
	set *Resolved
}

// validateTreeOf runs validateNode over root, the tree of schema, unless the
// tree of that same set was the last one judged. Safe for concurrent use.
func validateTreeOf(schema *Resolved, root *command.Node) {
	validatedTree.mu.Lock()
	defer validatedTree.mu.Unlock()
	if validatedTree.set == schema {
		return
	}
	validatedTree.set = schema
	validateNode(root, "")
}

// validateCommandTree walks the merged command tree and warns about nodes
// that have no summary after all modules have been merged. A node is expected
// to take a ze:help summary from at least one contributing module.
// BuildCommandTree calls it through validateTreeOf, once for each module set.
func validateCommandTree(root *command.Node) {
	validateNode(root, "")
}

// validateNode judges a command node's two help fields separately. They answer
// different questions, so an empty one does not mean the same thing in each.
//
// A node with no summary shows a blank cell in every list and every completion
// candidate that names it. It is named here.
//
// A node with no long explanation is a node nobody has written detail for. Its
// help page prints the summary alone, which is a complete answer, so nothing
// is logged. A line for each of those would fill the log and tell an operator
// nothing they can act on.
func validateNode(node *command.Node, prefix string) {
	if node == nil {
		return
	}
	for name, child := range node.Children {
		path := name
		if prefix != "" {
			var tb textbuf.Buffer
			path = tb.Str(prefix).Byte(' ').Str(name).String()
		}
		if child.ShortHelp == "" {
			slog.Warn("YANG command node missing ze:help summary", "path", path)
		}
		validateNode(child, path)
	}
}

// mergeYANGEntry recursively walks a YANG entry's children and merges them
// into the command.Node tree. config false containers become tree nodes.
// Every node takes its ze:help summary as the node Description and its YANG
// description statement as the node Description.
func (patterns compiledPatterns) mergeYANGEntry(node *command.Node, entry *gyang.Entry) {
	if entry == nil || entry.Dir == nil {
		return
	}
	for name, child := range entry.Dir {
		// Only walk config false containers (command tree nodes).
		// Note: -cmd.yang files must explicitly mark every container as config false.
		// goyang may not propagate inherited config false to all descendants.
		if child.Config != gyang.TSFalse {
			continue
		}

		if node.Children == nil {
			node.Children = make(map[string]*command.Node)
		}

		target, exists := node.Children[name]
		if !exists {
			target = &command.Node{Name: name}
			node.Children[name] = target
		}
		for _, ext := range child.Exts {
			if strings.HasSuffix(ext.Keyword, ":hidden") {
				if ext.Argument == "true" {
					target.Hidden = true
				}
			}
		}

		// ze:command nodes get their WireMethod and their help text (executable
		// commands). Grouping containers get their help text alone.
		wm := GetCommandExtension(child)
		declaresCommand := wm != "" && target.WireMethod == ""
		if declaresCommand {
			target.WireMethod = wm
			if ts := getTaskSupportExtension(child); ts != "" {
				target.TaskSupport = ts
			}
		}
		// The summary is the ze:help extension; the explanation is the YANG
		// description statement.
		mergeHelpText(&target.ShortHelp, GetHelpExtension(child.Exts), declaresCommand, name, "help")
		mergeHelpText(&target.Description, child.Description, declaresCommand, name, "description")

		if be := GetBackendExtension(child); be != nil && target.Backend == nil {
			target.Backend = be
		}

		if ee := getEnsureExistsExtension(child); ee != "" && target.EnsureExists == "" {
			target.EnsureExists = ee
		}

		// Extract typed argument definitions from leaf children of ze:command nodes.
		if wm != "" && len(target.ArgDefs) == 0 {
			target.ArgDefs = patterns.extractArgDefs(child)
		}

		if mode, ok := getInheritExtension(child); ok && target.Inherit == command.ArgInheritAncestors {
			target.Inherit = mode
		}

		// A modifier group is not a command, so its leaves are extracted here
		// rather than by the branch above. A container carrying ze:command is a
		// subcommand whatever else it says, which is why the extension is read
		// only when there is no wire method.
		if wm == "" && target.Modifier == command.ModifierNone {
			if modifier, ok := getModifierExtension(child); ok {
				target.Modifier = modifier
				target.ModifierOrder = declaredContainerOrder(entry, name)
				target.ArgDefs = patterns.extractArgDefs(child)
			}
		}

		// A plain grouping container still declares the value an operator types
		// after its keyword, once, for every command beneath it: `request
		// interface <name> up` and `<name> down` share one `name`. The leaves
		// are read here and inheritArgDefs carries them down after every module
		// is merged, which is why the branch above cannot do it.
		if wm == "" && target.Modifier == command.ModifierNone && len(target.ArgDefs) == 0 {
			target.ArgDefs = patterns.extractArgDefs(child)
		}

		// Recurse into children (merge overlapping branches from multiple modules).
		patterns.mergeYANGEntry(target, child)
	}
}

// mergeHelpText decides ONE help field of a command node that several modules
// contribute to. A command node carries two of them: the summary and the long
// explanation. Each is declared by its own statement, so each is decided here
// on its own.
//
// Three cases, in order:
//
//   - This module marks the node executable, so what it states is the field.
//   - The field is empty. It takes what arrives.
//   - The field holds different text. The first value survives.
//
// The first case is the command's own module, so a half it does not state
// stays empty. It is not inherited from a grouping container of the same name.
//
// The third case is a disagreement between two modules. The merge reports it,
// and it names the FIELD, because both halves merge through here. A reader who
// is not told which one collided must open both modules.
func mergeHelpText(existing *string, incoming string, declaresCommand bool, node, field string) {
	switch {
	case declaresCommand:
		*existing = incoming
	case *existing == "":
		*existing = incoming
	case incoming != "" && *existing != incoming:
		slog.Warn("YANG command help text mismatch", "node", node, "field", field, "existing", *existing, "incoming", incoming)
	}
}

// extractArgDefs reads leaf children of a ze:command YANG entry and converts
// their type metadata into ArgDef entries. Leaves have Config == TSUnset
// (inherited, not explicit), so the main mergeYANGEntry filter skips them.
//
// The order is the one the MODULE declares, because it is the order an operator
// reads in a usage line and a machine reads in the published grammar. goyang
// keeps each entry's parsed statement, and the parser appends substatements in
// lexer order, so the declaration order survives the parse.
//
// A leaf that reaches this entry from a grouping or an augment is named by no
// substatement of this container. Those follow, in name order, so the result is
// deterministic whatever order the entry directory's map yields.
//
// Nothing binds a value BY POSITION in this slice: a positional token goes to
// the definition whose type constrains it most (internal/component/plugin/server,
// positionalDef). That is what makes the order safe to change.
func (patterns compiledPatterns) extractArgDefs(entry *gyang.Entry) []command.ArgDef {
	if entry == nil || entry.Dir == nil {
		return nil
	}

	defs := make([]command.ArgDef, 0, len(entry.Dir))
	taken := make(map[string]bool, len(entry.Dir))

	for _, name := range declaredLeafNames(entry) {
		if taken[name] {
			continue
		}
		def, ok := patterns.argDefFor(entry.Dir[name], name)
		if !ok {
			continue
		}
		taken[name] = true
		defs = append(defs, def)
	}

	undeclared := make([]string, 0, len(entry.Dir))
	for name := range entry.Dir {
		if !taken[name] {
			undeclared = append(undeclared, name)
		}
	}
	slices.Sort(undeclared)

	for _, name := range undeclared {
		if def, ok := patterns.argDefFor(entry.Dir[name], name); ok {
			defs = append(defs, def)
		}
	}

	if len(defs) == 0 {
		return nil
	}
	return defs
}

// getModifierExtension reads the ze:modifier extension from a YANG entry and
// answers the occurrence it names.
//
// It answers false for an absent extension and for an argument the vocabulary
// does not hold, so a typo leaves a plain grouping node rather than a group
// nobody declared (ai/rules/evidence.md). The warning names the container,
// because a silent no is what makes a typo cost a reader an afternoon.
func getModifierExtension(entry *gyang.Entry) (command.Modifier, bool) {
	if entry == nil {
		return command.ModifierNone, false
	}
	for _, ext := range entry.Exts {
		if ext.Keyword != "ze:modifier" && !strings.HasSuffix(ext.Keyword, ":modifier") {
			continue
		}
		modifier, ok := command.ParseModifier(ext.Argument)
		if !ok {
			slog.Warn("YANG ze:modifier argument is not a declared occurrence", "node", entry.Name, "argument", ext.Argument)
		}
		return modifier, ok
	}
	return command.ModifierNone, false
}

// getInheritExtension reads the ze:inherit extension from a YANG entry and
// answers the mode it names.
//
// It answers false for an absent extension and for an argument the vocabulary
// does not hold, so a typo leaves a command taking the values its containers
// declare rather than silently taking none (ai/rules/evidence.md). The warning
// names the container, because a silent no is what makes a typo cost a reader
// an afternoon.
func getInheritExtension(entry *gyang.Entry) (command.ArgInherit, bool) {
	if entry == nil {
		return command.ArgInheritAncestors, false
	}
	for _, ext := range entry.Exts {
		if ext.Keyword != "ze:inherit" && !strings.HasSuffix(ext.Keyword, ":inherit") {
			continue
		}
		mode, ok := command.ParseArgInherit(ext.Argument)
		if !ok {
			slog.Warn("YANG ze:inherit argument is not a declared mode", "node", entry.Name, "argument", ext.Argument)
		}
		return mode, ok
	}
	return command.ArgInheritAncestors, false
}

// declaredContainerOrder answers the position the module declares the named
// container in, counting from 1 among its parent's substatements, and 0 for a
// container the parent's statement does not name.
//
// Node.Children is a map, so a modifier group's declared order is carried on
// the node or it is lost, and two groups would then render in whichever order
// the map yielded.
//
// The loop is bounded by the substatement count of one container in a module
// this binary carries.
func declaredContainerOrder(parent *gyang.Entry, name string) int {
	if parent == nil || parent.Node == nil {
		return 0
	}
	statement := parent.Node.Statement()
	if statement == nil {
		return 0
	}
	position := 0
	for _, sub := range statement.SubStatements() {
		if sub.Keyword != "container" {
			continue
		}
		position++
		if sub.Argument == name {
			return position
		}
	}
	return 0
}

// declaredLeafNames lists the leaf names this container's own statement holds,
// in the order the module declares them. It answers nil for an entry that
// carries no parsed statement, and the caller then falls back to name order.
//
// The loop is bounded by the substatement count of one container in a module
// this binary carries.
func declaredLeafNames(entry *gyang.Entry) []string {
	if entry.Node == nil {
		return nil
	}
	statement := entry.Node.Statement()
	if statement == nil {
		return nil
	}
	subs := statement.SubStatements()
	names := make([]string, 0, len(subs))
	for _, sub := range subs {
		if sub.Keyword != "leaf" && sub.Keyword != "leaf-list" {
			continue
		}
		names = append(names, sub.Argument)
	}
	return names
}

// argDefFor converts one leaf entry into an argument definition. It answers
// false for a leaf that declares no type, for a type no command argument can
// carry, and for a name the statement holds while the directory does not.
//
// The two texts come from the same two readers every carrier uses: the
// summary from GetHelpExtension over the leaf's ze:help statement, and the
// explanation from the entry's Description. A merged command node keeps the
// definitions of the first module that declared them (mergeYANGEntry fills
// ArgDefs only while they are empty), so its texts follow the first-wins case
// of mergeHelpText.
func (patterns compiledPatterns) argDefFor(leaf *gyang.Entry, name string) (command.ArgDef, bool) {
	if leaf == nil || leaf.Type == nil {
		return command.ArgDef{}, false
	}
	opts := command.ArgOptions{
		Mandatory:   leaf.Mandatory == gyang.TSTrue,
		ShortHelp:   GetHelpExtension(leaf.Exts), // the ze:help summary
		Description: leaf.Description,            // the YANG description explanation
		TypeName:    leaf.Type.Name,
		Rest:        hasRestOfLineExtension(leaf),
		KeywordOnly: hasKeywordOnlyExtension(leaf),
	}
	return patterns.yangTypeToArgDef(name, leaf, leaf.Type, entryTypeStatement(leaf), opts)
}

// hasRestOfLineExtension reports whether leaf carries ze:rest-of-line: it
// takes every word left on the command line (command.ArgOptions.Rest).
func hasRestOfLineExtension(leaf *gyang.Entry) bool {
	for _, ext := range leaf.Exts {
		if ext.Keyword == "ze:rest-of-line" || strings.HasSuffix(ext.Keyword, ":rest-of-line") {
			return true
		}
	}
	return false
}

// hasKeywordOnlyExtension reports whether leaf carries ze:keyword-only: its
// value is read after its own keyword and never from a positional word
// (command.ArgOptions.KeywordOnly).
func hasKeywordOnlyExtension(leaf *gyang.Entry) bool {
	for _, ext := range leaf.Exts {
		if ext.Keyword == "ze:keyword-only" || strings.HasSuffix(ext.Keyword, ":keyword-only") {
			return true
		}
	}
	return false
}

// yangTypeToArgDef converts a goyang YangType into an ArgDef. leaf is the leaf
// entry yt belongs to (its own type, or one of its union members), or nil when
// no entry is at hand. declared is the type statement goyang resolved yt from
// (declared.YangType is yt), or nil when no statement is at hand. A range,
// length or pattern refusal of the definition carries the error-message
// declared reads (typeConstraintMessages). A value refusal lists each enum
// value with the ze:help leaf declares for it (EnumValueSummaries), and a
// pattern refusal says the format in words (LeafValueFormat), as the config
// value refusal does.
//
// An enumeration's names are read from declared, in the order of the values
// RFC 7950 assigns them (parseEnumAssignment): goyang's own EnumType numbers
// a restriction's enum statements afresh. An enumeration with no statement to
// read, or whose values the RFC forbids, has no argument: a loaded module
// holds neither (checkStructure), and offering names in an order no module
// chose is the defect value order exists to prevent: an operator reads the
// order in a generated usage line, and handleShowPolicyChain
// (internal/component/bgp/plugins/cmd/policy/handler.go) documents
// `[import|export]` in it.
//
// Every definition comes from a command constructor. A constructor refusal
// here is a BUG, not an operating error: goyang's type resolution, which runs
// for every loaded module before a tree is built, sorts and coalesces range
// and length parts and keeps them inside the base type
// (YangRange.parseChildRanges), and on a bad restriction keeps the parent's,
// so no part reaching here overlaps, descends or exceeds its width; an
// enumeration lists at least one enum or parseEnumAssignment refuses it; and
// every name is a leaf name.
func (patterns compiledPatterns) yangTypeToArgDef(name string, leaf *gyang.Entry, yt *gyang.YangType, declared *gyang.Type, opts command.ArgOptions) (command.ArgDef, bool) {
	var (
		def command.ArgDef
		err error
	)
	switch yt.Kind {
	case gyang.Yenum:
		if declared == nil {
			return command.ArgDef{}, false
		}
		assigned, assignErr := parseEnumAssignment(declared)
		if assignErr != nil {
			return command.ArgDef{}, false
		}
		if leaf != nil {
			opts.EnumHelp = EnumValueSummaries(leaf)
		}
		def, err = command.NewEnumArg(name, assigned.namesByValue(), opts)

	case gyang.Yempty:
		def, err = command.NewFlagArg(name, opts)

	case gyang.Ybool:
		// A boolean carries its explicit true/false value. Only Yempty is
		// presence-only: treating false as flag presence changes its meaning.
		def, err = command.NewEnumArg(name, []string{"false", "true"}, opts)

	case gyang.Yuint8:
		opts.RangeMessage = typeConstraintMessages(declared).Range()
		def, err = command.NewUintArg(name, 8, uintRanges(yt.Range), opts)
	case gyang.Yuint16:
		opts.RangeMessage = typeConstraintMessages(declared).Range()
		def, err = command.NewUintArg(name, 16, uintRanges(yt.Range), opts)
	case gyang.Yuint32:
		opts.RangeMessage = typeConstraintMessages(declared).Range()
		def, err = command.NewUintArg(name, 32, uintRanges(yt.Range), opts)
	case gyang.Yuint64:
		opts.RangeMessage = typeConstraintMessages(declared).Range()
		def, err = command.NewUintArg(name, 64, uintRanges(yt.Range), opts)

	case gyang.Ystring:
		// goyang resolves the typedef chain: Length is the most restricted
		// length along it, and Pattern holds every pattern of every type in it.
		// The error-message of each restriction rides with it
		// (typeConstraintMessages), one message per pattern in the same order.
		messages := typeConstraintMessages(declared)
		opts.LengthMessage = messages.Length()
		opts.PatternMessages = make([]string, len(yt.Pattern))
		for i, pattern := range yt.Pattern {
			opts.PatternMessages[i] = messages.Pattern(pattern)
		}
		if leaf != nil {
			format := LeafValueFormat(leaf, yt)
			opts.FormatText, opts.FormatType = format.Text(), format.TypeName()
		}
		def, err = command.NewStringArg(name, uintRanges(yt.Length), patterns.compiled(name, yt.Pattern), opts)

	case gyang.Yunion:
		members := make([]command.ArgDef, 0, len(yt.Type))
		for _, member := range yt.Type {
			sub, ok := patterns.yangTypeToArgDef(name, leaf, member, unionMemberStatement(declared, member), command.ArgOptions{})
			if ok {
				members = append(members, sub)
			}
		}
		def, err = command.NewUnionArg(name, members, opts)

	case gyang.Ynone, gyang.Yint8, gyang.Yint16, gyang.Yint32, gyang.Yint64,
		gyang.Ybinary, gyang.Ybits, gyang.Ydecimal64,
		gyang.Yidentityref, gyang.YinstanceIdentifier, gyang.Yleafref:
		return command.ArgDef{}, false
	default:
		// Schema kinds are dependency-owned and open; unsupported kinds have no argument.
		return command.ArgDef{}, false
	}
	if err != nil {
		panic("BUG: a command argument YANG resolution admits was refused by its constructor: " + err.Error())
	}
	return def, true
}

// unionMemberStatement answers the type statement, among the members of the
// union declared resolves to, that goyang resolved member from, or nil when
// none did. goyang drops a member equal to an earlier one (types.go,
// Type.resolve), so YangType.Type and the statements do not pair by index;
// they pair by the YangType each member statement holds. The union's members
// sit on declared itself, or, for a typedef of a union, on the statement at
// the end of the YangType.Base chain, which typeDepthMax bounds.
func unionMemberStatement(declared *gyang.Type, member *gyang.YangType) *gyang.Type {
	node := declared
	for depth := 0; node != nil && depth <= typeDepthMax; depth++ {
		for _, statement := range node.Type {
			if statement.YangType == member {
				return statement
			}
		}
		node = resolvedBase(node)
	}
	return nil
}

// uintRanges converts YANG range or length segments to UintRanges, nil for
// none. Supports disjoint segments (e.g., "1..100 | 200..300").
func uintRanges(r gyang.YangRange) []command.UintRange {
	if len(r) == 0 {
		return nil
	}
	ranges := make([]command.UintRange, len(r))
	for i, seg := range r {
		ranges[i] = command.UintRange{Min: seg.Min.Value, Max: seg.Max.Value}
	}
	return ranges
}

// compiled answers the regexp checkPatterns compiled for each of a command
// argument's patterns, through compilePattern, the XSD translation the config
// validator uses, so a command argument and a config leaf of one type accept
// the same strings.
//
// Resolve refuses a module holding a pattern compilePattern cannot compile, so
// patterns holds every pattern a Resolved module declares. goyang's YangType
// carries the text of the pattern statements along the typedef chain, each of
// which checkPatterns read. A miss here is therefore a lowering reading a
// pattern the check never saw, a Ze defect, and dropping the pattern would
// leave the argument accepting any string.
func (patterns compiledPatterns) compiled(name string, texts []string) []*regexp.Regexp {
	if len(texts) == 0 {
		return nil
	}
	compiled := make([]*regexp.Regexp, len(texts))
	for i, text := range texts {
		re, checked := patterns[text]
		if !checked {
			panic("BUG: command argument " + name + " holds a pattern Loader.Resolve did not check: " + text)
		}
		compiled[i] = re
	}
	return compiled
}

// GetCommandExtension reads the ze:command extension from a YANG entry.
// Returns the WireMethod handler string (e.g., "ze-bgp:peer-list"), or empty
// string if the entry has no ze:command extension.
func GetCommandExtension(entry *gyang.Entry) string {
	if entry == nil {
		return ""
	}
	for _, ext := range entry.Exts {
		if ext.Keyword == "ze:command" || strings.HasSuffix(ext.Keyword, ":command") {
			return ext.Argument
		}
	}
	return ""
}

// hasCommandExtension returns true if the YANG entry has the ze:command extension.
// This marks a config false container as an executable command.
func hasCommandExtension(entry *gyang.Entry) bool {
	return GetCommandExtension(entry) != ""
}

// validTaskSupportValues are the accepted ze:task-support arguments.
var validTaskSupportValues = map[string]bool{
	"optional":  true,
	"required":  true,
	"forbidden": true,
}

// getTaskSupportExtension reads the ze:task-support extension from a YANG entry.
// Returns the level string ("required", "optional", "forbidden"), or empty
// string if absent or if the value is not one of the three valid levels.
func getTaskSupportExtension(entry *gyang.Entry) string {
	if entry == nil {
		return ""
	}
	for _, ext := range entry.Exts {
		if ext.Keyword == "ze:task-support" || strings.HasSuffix(ext.Keyword, ":task-support") {
			if validTaskSupportValues[ext.Argument] {
				return ext.Argument
			}
			return ""
		}
	}
	return ""
}

// GetHelpExtension reads the ze:help extension from a list of YANG extension
// statements. Returns the one-line SUMMARY, or empty string when the statement
// list declares none. The argument is returned whole: it is what every list,
// completion candidate and help page heading prints, and nothing shortens it.
// The long explanation is the YANG description statement, which a caller
// reads from Entry.Description beside this call.
//
// The parameter is the statement list rather than an entry, because three
// carriers declare the same extension and each exposes it in this form: a
// command container reaches it through Entry.Exts, an RPC through
// gyang.RPC.Exts() (rpc.go, ExtractRPCs), and a config node through Entry.Exts
// again (the CLI completer, which puts it beside the name in the ? box). One
// reader answers all three.
func GetHelpExtension(exts []*gyang.Statement) string {
	for _, ext := range exts {
		if IsHelpExtension(ext) {
			return ext.Argument
		}
	}
	return ""
}

// IsHelpExtension reports whether one statement declares a node's summary. A
// caller that REPLACES the summary on a merged entry needs the same reading
// GetHelpExtension does, and one reading means the two cannot disagree about
// which prefix spells it.
func IsHelpExtension(ext *gyang.Statement) bool {
	if ext == nil {
		return false
	}
	return ext.Keyword == HelpExtensionKeyword || strings.HasSuffix(ext.Keyword, ":help")
}

// HelpExtensionKeyword is the keyword a ze:help statement carries once the
// loader has resolved the ze-extensions prefix. The statement declares a node's
// one-line summary. A caller that builds a help statement rather than reading
// one writes this keyword, so the builder and GetHelpExtension cannot disagree
// about the spelling.
const HelpExtensionKeyword = "ze:help"

// UIResourceEntry holds the MCP Apps ui-resource metadata from YANG extensions.
type UIResourceEntry struct {
	Path        string
	Permissions string
	CSP         string
}

// PathToUIResource walks all -cmd YANG modules and builds a map from
// CLI path to UIResourceEntry. The ze:ui-resource extension can appear on
// grouping containers (not just ze:command nodes).
func PathToUIResource(schema *Resolved) map[string]UIResourceEntry {
	result := make(map[string]UIResourceEntry)

	var cmdModules []string
	for _, name := range schema.ModuleNames() {
		if strings.HasSuffix(name, cmdModuleSuffix) {
			cmdModules = append(cmdModules, name)
		}
	}
	slices.Sort(cmdModules)

	for _, name := range cmdModules {
		entry := schema.GetEntry(name)
		if entry == nil || entry.Dir == nil {
			continue
		}
		collectUIResource(entry, "", result)
	}
	return result
}

func collectUIResource(entry *gyang.Entry, prefix string, result map[string]UIResourceEntry) {
	if entry == nil || entry.Dir == nil {
		return
	}
	for name, child := range entry.Dir {
		if child.Config != gyang.TSFalse {
			continue
		}
		path := name
		if prefix != "" {
			var tb textbuf.Buffer
			path = tb.Str(prefix).Byte(' ').Str(name).String()
		}
		if info := getUIResourceExtensions(child); info.Path != "" {
			result[path] = info
		}
		collectUIResource(child, path, result)
	}
}

func getUIResourceExtensions(entry *gyang.Entry) UIResourceEntry {
	var info UIResourceEntry
	for _, ext := range entry.Exts {
		switch {
		case ext.Keyword == "ze:ui-resource" || strings.HasSuffix(ext.Keyword, ":ui-resource"):
			p := ext.Argument
			if p == "" || strings.Contains(p, "..") || strings.HasPrefix(p, "/") {
				continue
			}
			info.Path = p
		case ext.Keyword == "ze:ui-permissions" || strings.HasSuffix(ext.Keyword, ":ui-permissions"):
			info.Permissions = ext.Argument
		case ext.Keyword == "ze:ui-csp" || strings.HasSuffix(ext.Keyword, ":ui-csp"):
			info.CSP = ext.Argument
		}
	}
	return info
}

// GetBackendExtension reads ze:backend extensions from a YANG entry.
// Returns a deduplicated slice of backend names, or nil if unrestricted.
func GetBackendExtension(entry *gyang.Entry) []string {
	if entry == nil {
		return nil
	}
	var (
		out  []string
		seen map[string]bool
	)
	for _, ext := range entry.Exts {
		if ext.Keyword != "ze:backend" && !strings.HasSuffix(ext.Keyword, ":backend") {
			continue
		}
		for f := range strings.FieldsSeq(ext.Argument) {
			if seen == nil {
				seen = make(map[string]bool)
			}
			if seen[f] {
				continue
			}
			seen[f] = true
			out = append(out, f)
		}
	}
	return out
}

// getEnsureExistsExtension reads the ze:ensure-exists extension from a YANG entry.
// Returns the rollback WireMethod string (e.g., "ze-iface:interface-delete"),
// or empty string if the entry has no ze:ensure-exists extension.
func getEnsureExistsExtension(entry *gyang.Entry) string {
	if entry == nil {
		return ""
	}
	for _, ext := range entry.Exts {
		if ext.Keyword == "ze:ensure-exists" || strings.HasSuffix(ext.Keyword, ":ensure-exists") {
			return ext.Argument
		}
	}
	return ""
}

// hasEditShortcutExtension returns true if the YANG entry has the ze:edit-shortcut extension.
// This marks a command as available in edit mode as a shortcut (e.g., commit, save).
func hasEditShortcutExtension(entry *gyang.Entry) bool {
	if entry == nil {
		return false
	}
	for _, ext := range entry.Exts {
		if ext.Keyword == "ze:edit-shortcut" || strings.HasSuffix(ext.Keyword, ":edit-shortcut") {
			return true
		}
	}
	return false
}
