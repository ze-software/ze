// Design: docs/architecture/plugin/plugin-system.md -- one plugin, two ways to reach the bus.
// Related: stage1_checks.go -- the Stage 1 table, whose command-nodes-served entry calls RefuseUnservedCommandNodes.
// Related: stage1_schema.go -- RefuseChangedSchema, which runs before it, so the published modules are the declared ones.
// Related: stage1_validators.go -- CommandNameRefusal, the name rule Register and this check share.
// Related: ../server/command.go -- matchPluginCommand uses LongestReach.
// Related: ../../config/yang/join_command.go -- ModuleCommands, the ze:command nodes of a plugin's modules.
// Related: ../../../le/doc/yangcontract/contract.go -- Validate, the same rule for the compiled-in modules.

package stage1

import (
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// unservedCommandWhy says why a ze:command node no declared command reaches is
// refused, and that a compiled-in module is held to the same rule.
const unservedCommandWhy = "ze sends a command of a plugin's module to the plugin through a command the plugin declares " +
	"at Stage 1, the longest registered command the command starts with, so a command of the module that no declared " +
	"command reaches would answer that it is not registered, or reach another plugin. A module compiled into ze is held " +
	"to the same rule when ze is built: every ze:command node has a handler"

// nodelessCommandWhy says why a declared command that is the path of no
// ze:command node is refused, and that a compiled-in plugin is held to the
// same rule.
const nodelessCommandWhy = "ze judges each word typed after a command against the leaves of the command's ze:command " +
	"node, so a command with no node has no grammar: every word typed after it is refused, and help, completion and " +
	"the command catalog have no node to read. A plugin compiled into ze is held to the same rule when ze is built"

// LongestReach answers the index of the longest of count command keys that
// reaches lowerInput (CommandReaches), or -1 when none does; of two keys of
// one length the first is answered. key answers the lower-case key at an
// index.
//
// It is the one rule a plugin command is routed by: the dispatcher sends a
// line to the plugin it answers (matchPluginCommand), and the Stage 1 check
// command-nodes-served calls a command node served when it answers a name of
// the plugin that brought the node (commandServed), so the two cannot
// disagree.
func LongestReach(lowerInput string, count int, key func(int) string) int {
	matched := -1
	matchedLen := 0
	for i := range count {
		candidate := key(i)
		if !CommandReaches(candidate, lowerInput) {
			continue
		}
		if len(candidate) > matchedLen {
			matched = i
			matchedLen = len(candidate)
		}
	}
	return matched
}

// CommandReaches reports whether the command key reaches lowerInput on a word
// boundary: the line is key, or starts with key followed by a space. An empty
// key reaches nothing, as no registered command has one.
func CommandReaches(key, lowerInput string) bool {
	if key == "" {
		return false
	}
	if !strings.HasPrefix(lowerInput, key) {
		return false
	}
	return len(lowerInput) == len(key) || lowerInput[len(key)] == ' '
}

// RefuseUnservedCommandNodes refuses the Stage 1 declaration of the plugin
// named name when a ze:command node of a module it brought is not routed to it
// by the commands it declares. A line equal to the node's path goes where the
// dispatcher sends it: to the longest registered command it starts with on a
// word boundary (LongestReach), among the names Register accepts
// (CommandNameRefusal). site.Routing holds the commands of the other plugins
// that decision also reads; a checker holds none, so it judges the plugin's
// own declaration alone.
//
// A plugin compiled into ze, and a plugin that brought no module, are not
// judged here. A module set the join refuses answers the join's own refusal,
// and no node is judged.
func RefuseUnservedCommandNodes(name string, input *rpc.DeclareRegistrationInput, site Site) error {
	if site.CompiledIn {
		// A compiled-in plugin's modules are judged when ze is built.
		return nil
	}
	schema, modules, err := commandModules(name, input.Schemas)
	if err != nil {
		return err
	}
	if len(modules) == 0 {
		// The plugin brought no module, so no node of its own is to be served.
		return nil
	}
	for _, node := range yang.ModuleCommands(schema, modules) {
		if commandServed(node.Path, input.Commands, site.Routing) {
			continue
		}
		return unservedCommandRefusal(name, node)
	}
	return nil
}

// commandModules answers the module set that holds the YANG modules the plugin
// named name brought, and the names of those modules. When the process
// published its external layer, that is the published set, which the daemon
// reads for every config and command: schema-unchanged runs first and refuses
// a declaration whose modules differ from it. When it published none, as in a
// checker that runs one program, it is the compiled-in set joined to the
// modules the declaration carries (config.JoinExternalModules), and a join
// refusal is answered as the join states it. No module answers no set.
func commandModules(name string, schemas []rpc.SchemaDecl) (*yang.Resolved, []string, error) {
	if published, fixed := yang.PublishedExternalModules(); fixed {
		return publishedCommandModules(name, published)
	}
	declared := DeclaredModules(name, schemas)
	if len(declared) == 0 {
		return nil, nil, nil
	}
	schema, err := config.JoinExternalModules(declared)
	if err != nil {
		return nil, nil, err
	}
	modules := make([]string, 0, len(declared))
	for _, module := range declared {
		modules = append(modules, module.Module)
	}
	return schema, modules, nil
}

// publishedCommandModules answers the set the process published and the names
// of the modules it published for the plugin named name: commandModules for a
// process that published its external layer.
func publishedCommandModules(name string, published []yang.ExternalModule) (*yang.Resolved, []string, error) {
	var modules []string
	for _, module := range published {
		if module.Plugin == name {
			modules = append(modules, module.Module)
		}
	}
	if len(modules) == 0 {
		return nil, nil, nil
	}
	schema, err := yang.DefaultLoader()
	if err != nil {
		return nil, nil, opererr.Wrap(err, "ze could not read the YANG modules it published for plugin "+quotedName(name),
			"ze checks the commands of the plugin's modules against the commands it declares, and cannot without them",
			restartDaemonFix)
	}
	return schema, modules, nil
}

// commandServed reports whether the dispatcher routes a line equal to path to
// the plugin that declares commands. The candidates are the names of commands
// Register accepts from the plugin (CommandNameRefusal, against routing) and
// the commands routing holds for other plugins; the line goes to the longest
// one that reaches it (LongestReach), and the node is served when that one is
// the plugin's. The line is compared in lower case, as the dispatcher
// compares a typed command.
func commandServed(path string, commands []rpc.CommandDecl, routing CommandRouting) bool {
	type candidate struct {
		key string
		own bool
	}
	ownerOf := func(lowerKey string) (string, bool) {
		holder, ok := routing.Commands[lowerKey]
		return holder, ok
	}
	candidates := make([]candidate, 0, len(commands)+len(routing.Commands))
	for i := range commands {
		if _, _, refused := CommandNameRefusal(commands[i].Name, routing.Builtins, ownerOf); refused {
			continue
		}
		candidates = append(candidates, candidate{key: strings.ToLower(commands[i].Name), own: true})
	}
	for key := range routing.Commands {
		candidates = append(candidates, candidate{key: key})
	}
	matched := LongestReach(strings.ToLower(path), len(candidates), func(i int) string { return candidates[i].key })
	if matched < 0 {
		return false
	}
	return candidates[matched].own
}

// unservedCommandRefusal is the refusal of node, a ze:command node of a module
// the plugin named name brought that none of its declared commands reaches.
func unservedCommandRefusal(name string, node yang.ModuleCommand) error {
	var problem textbuf.Buffer
	problem.Str("plugin ").Quoted(name).Str(" brings command ").Quoted(node.Path).Str(" in module ").
		Quoted(node.Module).Str(", and declares no command at Stage 1 that reaches it")
	var fix textbuf.Buffer
	fix.Str("add ").Quoted(node.Path).Str(" to the commands that plugin ").Quoted(name).
		Str(" declares at Stage 1, or remove its ze:command from module ").Quoted(node.Module).Str(", then restart ze")
	return opererr.New(problem.String(), unservedCommandWhy, fix.String())
}

// RefuseNodelessCommands refuses the Stage 1 declaration of the plugin named
// name when a command it declares is not the path of a ze:command node: one of
// a module the plugin brought, or one of a module compiled into ze. A node of
// a module another external plugin brought is not one, since that plugin
// serves it. The path is compared in lower case, as the dispatcher compares a
// typed command; the command-names entry refuses a name that is not.
func RefuseNodelessCommands(name string, input *rpc.DeclareRegistrationInput, site Site) error {
	if site.CompiledIn {
		// A compiled-in plugin's commands are judged when ze is built.
		return nil
	}
	if len(input.Commands) == 0 {
		return nil
	}
	nodes, err := commandNodePaths(name, input.Schemas)
	if err != nil {
		return err
	}
	for i := range input.Commands {
		if nodes[strings.ToLower(input.Commands[i].Name)] {
			continue
		}
		return nodelessCommandRefusal(name, input.Commands[i].Name)
	}
	return nil
}

// commandNodePaths answers, in lower case, the path of each ze:command node a
// command of the plugin named name may stand on: every node of the module set
// the plugin's commands are judged in, except the nodes of modules other
// external plugins brought.
func commandNodePaths(name string, schemas []rpc.SchemaDecl) (map[string]bool, error) {
	schema, others, err := commandNodeSchema(name, schemas)
	if err != nil {
		return nil, err
	}
	foreign := make(map[string]bool)
	for _, node := range yang.ModuleCommands(schema, others) {
		foreign[node.Path] = true
	}
	paths := make(map[string]bool)
	for _, wirePaths := range yang.WireMethodToPaths(schema) {
		for _, path := range wirePaths {
			if foreign[path] {
				continue
			}
			paths[strings.ToLower(path)] = true
		}
	}
	return paths, nil
}

// commandNodeSchema answers the module set commandNodePaths reads, and the
// names of the modules in it that other external plugins brought.
func commandNodeSchema(name string, schemas []rpc.SchemaDecl) (*yang.Resolved, []string, error) {
	published, fixed := yang.PublishedExternalModules()
	if !fixed {
		schema, err := config.JoinExternalModules(DeclaredModules(name, schemas))
		return schema, nil, err
	}
	var others []string
	for _, module := range published {
		if module.Plugin != name {
			others = append(others, module.Module)
		}
	}
	schema, err := yang.DefaultLoader()
	if err != nil {
		return nil, nil, opererr.Wrap(err, "ze could not read the YANG modules it published",
			"ze checks each command plugin "+quotedName(name)+" declares against the command nodes of those modules, "+
				"and cannot without them",
			restartDaemonFix)
	}
	return schema, others, nil
}

// nodelessCommandRefusal is the refusal of cmd, a command the plugin named
// name declares at Stage 1 that is the path of no ze:command node.
func nodelessCommandRefusal(name, cmd string) error {
	var problem textbuf.Buffer
	problem.Str("plugin ").Quoted(name).Str(" declares command ").Quoted(cmd).
		Str(" at Stage 1, and no ze:command node has that path, in the modules it brings or in ze's own")
	var fix textbuf.Buffer
	fix.Str("declare the node ").Quoted(cmd).Str(" in the command module plugin ").Quoted(name).
		Str(" sends at Stage 1 (a module whose name ends in -cmd), with ze:command on it and a leaf for each word ").
		Str("its handler reads, then restart ze")
	return opererr.New(problem.String(), nodelessCommandWhy, fix.String())
}

// quotedName answers name in double quotes, as a refusal names a plugin.
func quotedName(name string) string {
	var text textbuf.Buffer
	text.Quoted(name)
	return text.String()
}

// DeclaresConfig reports whether a Stage 1 declaration of the plugin named name
// brings a module that adds config (compiler.DefinesConfig): a plugin whose
// modules add only commands and rpcs defines no config section. The error is a
// module text that does not parse alone, which the join refuses before any
// caller asks this.
func DeclaresConfig(name string, schemas []rpc.SchemaDecl) (bool, error) {
	for _, module := range DeclaredModules(name, schemas) {
		definesConfig, err := compiler.DefinesConfig(module)
		if err != nil {
			return false, err
		}
		if definesConfig {
			return true, nil
		}
	}
	return false, nil
}
