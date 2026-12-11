// Design: docs/architecture/config/yang-config-design.md -- YANG command tree extensions
// Related: validator_registry.go -- ze:validate extension (same pattern)

package yang

import (
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/textbuf"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// cmdModuleSuffix identifies YANG command tree modules by naming convention.
const cmdModuleSuffix = "-cmd"

// CommandMetadata holds a command tree and the dispatch and help maps derived
// from it. Each build owns its tree. The argument definitions, the modifier
// claims and the declared paths are what every dispatch route judges a line
// against (SeedCommandModel), and are read-only.
type CommandMetadata struct {
	Tree           *command.Node
	WireToPaths    map[string][]string
	WireToPath     map[string]string
	Descriptions   map[string]string
	Help           map[string]string
	ArgDefs        map[string][]command.ArgDef
	ModifierClaims map[string]command.ModifierClaims
	Declared       map[string]bool
}

// BuildCommandMetadata merges the command modules once for a caller that needs
// both the tree and its indexes.
func BuildCommandMetadata(schema *Resolved) CommandMetadata {
	m := CommandMetadata{
		Tree:           BuildCommandTree(schema),
		WireToPaths:    make(map[string][]string),
		Descriptions:   make(map[string]string),
		Help:           make(map[string]string),
		ArgDefs:        make(map[string][]command.ArgDef),
		ModifierClaims: make(map[string]command.ModifierClaims),
		Declared:       make(map[string]bool),
	}
	collectPaths(m.Tree, "", m.WireToPaths)
	m.WireToPath = canonicalWirePaths(m.WireToPaths)
	collectNodeText(m.Tree, "", m.Descriptions, nodeDescription)
	collectNodeText(m.Tree, "", m.Help, nodeHelp)
	collectArgDefs(m.Tree, "", m.ArgDefs)
	collectModifierClaims(m.Tree, "", m.ModifierClaims)
	collectDeclaredCommands(m.Tree, "", m.Declared)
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
		schema.mergeYANGEntry(root, schema.ModuleRoot(name))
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
// The ze:help summary and YANG description remain separate.
func (schema *Resolved) mergeYANGEntry(node *command.Node, entry Cursor) {
	for cursor := range entry.Children() {
		child := cursor.Node()
		name := child.Name
		// Only walk config false containers (command tree nodes).
		// Each command container explicitly declares config false.
		if child.Config != model.False {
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
		for _, ext := range child.Extensions {
			if ext.Name.Local == "hidden" {
				if ext.Argument == yangBooleanTrue {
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
		mergeHelpText(&target.ShortHelp, GetHelpExtension(child.Extensions), declaresCommand, name, "help")
		mergeHelpText(&target.Description, child.Description, declaresCommand, name, "description")

		if be := GetBackendExtension(child); be != nil && target.Backend == nil {
			target.Backend = be
		}

		if ee := getEnsureExistsExtension(child); ee != "" && target.EnsureExists == "" {
			target.EnsureExists = ee
		}

		// Extract typed argument definitions from leaf children of ze:command nodes.
		if wm != "" && len(target.ArgDefs) == 0 {
			target.ArgDefs = schema.extractArgDefs(child)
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
				target.ArgDefs = schema.extractArgDefs(child)
			}
		}

		// A plain grouping container still declares the value an operator types
		// after its keyword, once, for every command beneath it: `request
		// interface <name> up` and `<name> down` share one `name`. The leaves
		// are read here and inheritArgDefs carries them down after every module
		// is merged, which is why the branch above cannot do it.
		if wm == "" && target.Modifier == command.ModifierNone && len(target.ArgDefs) == 0 {
			target.ArgDefs = schema.extractArgDefs(child)
		}

		// Recurse into children (merge overlapping branches from multiple modules).
		schema.mergeYANGEntry(target, cursor)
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
// Required positional-only definitions use this order at dispatch. Other
// definitions use the existing constraint-based choice (positionalDef).
func (schema *Resolved) extractArgDefs(entry *model.Node) []command.ArgDef {
	if entry == nil {
		return nil
	}
	var defs []command.ArgDef
	var contributed []*model.Node
	for _, child := range entry.Children {
		if child.Type == nil {
			continue
		}
		if !isDirectCommandChild(entry, child) {
			contributed = append(contributed, child)
			continue
		}
		if def, ok := schema.argDefFor(child, child.Name); ok {
			defs = append(defs, def)
		}
	}
	slices.SortFunc(contributed, func(left, right *model.Node) int {
		return strings.Compare(left.Name, right.Name)
	})
	for _, child := range contributed {
		if def, ok := schema.argDefFor(child, child.Name); ok {
			defs = append(defs, def)
		}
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
func getModifierExtension(entry *model.Node) (command.Modifier, bool) {
	if entry == nil {
		return command.ModifierNone, false
	}
	for _, ext := range entry.Extensions {
		if ext.Name.Local != "modifier" {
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
func getInheritExtension(entry *model.Node) (command.ArgInherit, bool) {
	if entry == nil {
		return command.ArgInheritAncestors, false
	}
	for _, ext := range entry.Extensions {
		if ext.Name.Local != "inherit" {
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
func declaredContainerOrder(parent Cursor, name string) int {
	position := 0
	for child := range parent.Children() {
		entry := child.Node()
		if entry.Kind != model.NodeContainer {
			continue
		}
		if parent.Node() == nil {
			key := entry.Order
			switch {
			case key.Module != parent.Module().Name, key.Source != parent.Module().Name, len(key.Position) != 1:
				continue
			}
		} else if !isDirectCommandChild(parent.Node(), entry) {
			continue
		}
		position++
		if entry.Name == name {
			return position
		}
	}
	return 0
}

// isDirectCommandChild distinguishes the block's own statement from children
// coming from groupings and augments. The emitter has already preserved the
// lexical position of each statement.
func isDirectCommandChild(parent, child *model.Node) bool {
	key, position := parent.Order, child.Order
	switch {
	case key.Module != position.Module, key.Source != position.Source:
		return false
	}
	if len(position.Position) != len(key.Position)+1 {
		return false
	}
	return slices.Equal(position.Position[:len(key.Position)], key.Position)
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
func (schema *Resolved) argDefFor(leaf *model.Node, name string) (command.ArgDef, bool) {
	if leaf == nil || leaf.Type == nil {
		return command.ArgDef{}, false
	}
	opts := command.ArgOptions{
		Mandatory:      leaf.Mandatory == model.True,
		ShortHelp:      GetHelpExtension(leaf.Extensions), // the ze:help summary
		Description:    leaf.Description,                  // the YANG description explanation
		TypeName:       leaf.Type.Name,
		Rest:           hasRestOfLineExtension(leaf),
		KeywordOnly:    hasKeywordOnlyExtension(leaf),
		PositionalOnly: hasPositionalOnlyExtension(leaf),
	}
	return schema.yangTypeToArgDef(name, leaf, leaf.Type, opts)
}

// hasRestOfLineExtension reports whether leaf carries ze:rest-of-line: it
// takes every word left on the command line (command.ArgOptions.Rest).
func hasRestOfLineExtension(leaf *model.Node) bool {
	for _, ext := range leaf.Extensions {
		if ext.Name.Local == "rest-of-line" {
			return true
		}
	}
	return false
}

// hasKeywordOnlyExtension reports whether leaf carries ze:keyword-only: its
// value is read after its own keyword and never from a positional word
// (command.ArgOptions.KeywordOnly).
func hasKeywordOnlyExtension(leaf *model.Node) bool {
	for _, ext := range leaf.Extensions {
		if ext.Name.Local == "keyword-only" {
			return true
		}
	}
	return false
}

func hasPositionalOnlyExtension(leaf *model.Node) bool {
	for _, ext := range leaf.Extensions {
		if ext.Name.Local == "positional-only" {
			return true
		}
	}
	return false
}

// yangTypeToArgDef lowers a checked compiled type to the runtime command
// argument. A union retains the supported members in their declared order.
// Each member keeps its own length, range, pattern, enum help and message.
func (schema *Resolved) yangTypeToArgDef(name string, leaf *model.Node, typ *model.Type, opts command.ArgOptions) (command.ArgDef, bool) {
	var def command.ArgDef
	var err error
	//exhaustive:ignore
	switch typ.Kind {
	case model.TypeEnumeration:
		values, enumErr := EnumNamesDeclaredOf(leaf, typ)
		if enumErr != nil {
			return command.ArgDef{}, false
		}
		if leaf != nil {
			opts.EnumHelp = EnumValueSummaries(leaf)
		}
		def, err = command.NewEnumArg(name, values, opts)
	case model.TypeEmpty:
		def, err = command.NewFlagArg(name, opts)
	case model.TypeBoolean:
		// A boolean holds an explicit true or false, unlike a flag.
		def, err = command.NewEnumArg(name, []string{"false", "true"}, opts)
	case model.TypeUint8:
		opts.RangeMessage = typ.RangeMessage
		def, err = command.NewUintArg(name, 8, uintRanges(typ.Ranges), opts)
	case model.TypeUint16:
		opts.RangeMessage = typ.RangeMessage
		def, err = command.NewUintArg(name, 16, uintRanges(typ.Ranges), opts)
	case model.TypeUint32:
		opts.RangeMessage = typ.RangeMessage
		def, err = command.NewUintArg(name, 32, uintRanges(typ.Ranges), opts)
	case model.TypeUint64:
		opts.RangeMessage = typ.RangeMessage
		def, err = command.NewUintArg(name, 64, uintRanges(typ.Ranges), opts)
	case model.TypeString:
		opts.LengthMessage = typ.LengthMessage
		patterns := make([]*regexp.Regexp, len(typ.Patterns))
		opts.PatternMessages = make([]string, len(typ.Patterns))
		opts.PatternInverts = make([]bool, len(typ.Patterns))
		for i, pattern := range typ.Patterns {
			re, checked := schema.Pattern(pattern.Module, pattern.Index)
			if !checked {
				panic("BUG: command argument " + name + " refers to an unlinked pattern")
			}
			patterns[i] = re
			opts.PatternMessages[i] = pattern.ErrorMessage
			opts.PatternInverts[i] = pattern.Invert
		}
		if leaf != nil {
			format := LeafValueFormat(leaf, typ)
			opts.FormatText, opts.FormatType = format.Text(), format.TypeName()
		}
		def, err = command.NewStringArg(name, uintRanges(typ.Lengths), patterns, opts)
	case model.TypeUnion:
		members := make([]command.ArgDef, 0, len(typ.Union))
		for _, member := range typ.Union {
			sub, ok := schema.yangTypeToArgDef(name, leaf, member, command.ArgOptions{})
			if ok {
				members = append(members, sub)
			}
		}
		def, err = command.NewUnionArg(name, members, opts)
	default:
		return command.ArgDef{}, false
	}
	if err != nil {
		panic("BUG: a command argument YANG resolution admits was refused by its constructor: " + err.Error())
	}
	return def, true
}

// uintRanges converts inclusive numeric and length bounds to command ranges.
func uintRanges(intervals []model.Interval) []command.UintRange {
	if len(intervals) == 0 {
		return nil
	}
	ranges := make([]command.UintRange, len(intervals))
	for i, interval := range intervals {
		ranges[i] = command.UintRange{Min: interval.Min.Magnitude, Max: interval.Max.Magnitude}
	}
	return ranges
}

// GetCommandExtension reads the ze:command extension from a YANG entry.
// Returns the WireMethod handler string (e.g., "ze-bgp:peer-list"), or empty
// string if the entry has no ze:command extension.
func GetCommandExtension(entry *model.Node) string {
	if entry == nil {
		return ""
	}
	for _, ext := range entry.Extensions {
		if ext.Name.Local == "command" {
			return ext.Argument
		}
	}
	return ""
}

// hasCommandExtension returns true if the YANG entry has the ze:command extension.
// This marks a config false container as an executable command.
func hasCommandExtension(entry *model.Node) bool {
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
func getTaskSupportExtension(entry *model.Node) string {
	if entry == nil {
		return ""
	}
	for _, ext := range entry.Extensions {
		if ext.Name.Local == "task-support" {
			if validTaskSupportValues[ext.Argument] {
				return ext.Argument
			}
			return ""
		}
	}
	return ""
}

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
		collectUIResource(schema.ModuleRoot(name), "", result)
	}
	return result
}

func collectUIResource(entry Cursor, prefix string, result map[string]UIResourceEntry) {
	for cursor := range entry.Children() {
		child := cursor.Node()
		name := child.Name
		if child.Config != model.False {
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
		collectUIResource(cursor, path, result)
	}
}

func getUIResourceExtensions(entry *model.Node) UIResourceEntry {
	var info UIResourceEntry
	for _, ext := range entry.Extensions {
		switch ext.Name.Local {
		case "ui-resource":
			p := ext.Argument
			if p == "" || strings.Contains(p, "..") || strings.HasPrefix(p, "/") {
				continue
			}
			info.Path = p
		case "ui-permissions":
			info.Permissions = ext.Argument
		case "ui-csp":
			info.CSP = ext.Argument
		}
	}
	return info
}

// getEnsureExistsExtension reads the ze:ensure-exists extension from a YANG entry.
// Returns the rollback WireMethod string (e.g., "ze-iface:interface-delete"),
// or empty string if the entry has no ze:ensure-exists extension.
func getEnsureExistsExtension(entry *model.Node) string {
	if entry == nil {
		return ""
	}
	for _, ext := range entry.Extensions {
		if ext.Name.Local == "ensure-exists" {
			return ext.Argument
		}
	}
	return ""
}

// hasEditShortcutExtension returns true if the YANG entry has the ze:edit-shortcut extension.
// This marks a command as available in edit mode as a shortcut (e.g., commit, save).
func hasEditShortcutExtension(entry *model.Node) bool {
	if entry == nil {
		return false
	}
	for _, ext := range entry.Extensions {
		if ext.Name.Local == "edit-shortcut" {
			return true
		}
	}
	return false
}
