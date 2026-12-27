// Design: docs/guide/mcp/overview.md -- MCP tool auto-generation from command registry
// Design: docs/architecture/api/commands.md -- the ordered pipe list of a derived tool
// Related: streamable.go -- Streamable HTTP transport (the only HTTP entry point)
// Related: apps.go -- gates the _meta.ui object buildToolDef emits below

// Package mcp implements the MCP (Model Context Protocol) server surface:
// JSON-RPC tool dispatch wrapping Ze's command dispatcher, served over the
// Streamable HTTP transport (streamable.go). Tools are auto-generated from
// the command registry, plus a small handcrafted set (ze_execute,
// ze_reference); a ToolProvider (le chaos run) can replace the tool surface
// entirely via StreamableConfig.Provider.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/aihelp"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// TaskSupportLevel declares whether a tool supports task-augmented calls.
type TaskSupportLevel uint8

const (
	TaskSupportOptional  TaskSupportLevel = 0 // default: sync or task
	TaskSupportRequired  TaskSupportLevel = 1 // must be called as a task
	TaskSupportForbidden TaskSupportLevel = 2 // must not be called as a task
)

const (
	taskSupportWireOptional  = "optional"
	taskSupportWireRequired  = "required"
	taskSupportWireForbidden = "forbidden"
)

func (t TaskSupportLevel) String() string {
	switch t {
	case TaskSupportRequired:
		return taskSupportWireRequired
	case TaskSupportForbidden:
		return taskSupportWireForbidden
	case TaskSupportOptional:
		return taskSupportWireOptional
	default:
		panic("BUG: unknown MCP task support level")
	}
}

// UIResourceInfo holds MCP Apps UI resource metadata for a command group.
type UIResourceInfo struct {
	Path        string // relative path under ui/ FS (e.g. "bgp-peer/index.html")
	Permissions string // space-separated capabilities (e.g. "network")
	CSP         string // Content-Security-Policy directive
}

// CommandInfo describes a registered command for MCP tool generation.
type CommandInfo struct {
	Name string // Dispatch path, e.g. "show rib rpf", "show config dump"
	// ShortHelp is the one-line summary of the command, from its YANG
	// ze:help extension. It is what the action enum offers, one line for
	// each action a model can pick.
	ShortHelp string
	// Description is the explanation the command declares with the YANG
	// description statement. It is what
	// the tool's own description carries, and it holds the newlines its author
	// wrote. Empty means the command declares no explanation.
	Description string
	ReadOnly    bool             // True if read-only command
	Params      []ParamInfo      // Exact CLI leaves, or RPC-only input fallback
	TaskSupport TaskSupportLevel // From YANG ze:task-support extension
	UIResource  *UIResourceInfo  // From YANG ze:ui-resource extension (nil = no UI)
	// TakesSelector reports that the dispatcher consumes an INLINE peer
	// selector for this command -- the `request peer <selector> flush` shape.
	// Supplied by the hub from the dispatcher's own predicate
	// (pluginserver.Command.TakesInlineSelector); MCP must never infer it from
	// the command name.
	TakesSelector bool
}

// ParamInfo describes a parameter of the selected YANG command path, using
// that path's CLI leaves or the published RPC input when no CLI leaves exist.
// ShortHelp is the property's JSON Schema `title` and Description its
// `description`; neither is derived from the other, and an empty one writes
// no key.
type ParamInfo struct {
	Name        string // Parameter name (kebab-case from YANG)
	Type        string // YANG type: "string", "uint32", "boolean", etc.
	ShortHelp   string // One-line summary, from the ze:help extension
	Description string // Long explanation, from the YANG description
	Required    bool   // Mandatory in YANG
	// Anchor names the declared ancestor path keyword the value follows.
	// An empty anchor lets a nonflag own name bind after a matching path word;
	// other values follow the command as keywords. This is the dispatcher's placement
	// (command.ArgDef.Anchor, supplied by the hub from the registered
	// command), and generatedCommand writes the value where it says.
	Anchor         string
	Flag           bool // the keyword alone supplies this argument
	PositionalOnly bool
}

// CommandLister returns all registered commands, or the error that kept their
// metadata from being built (a YANG schema the loader refused). Called at
// tools/list time so the tool list always reflects current registrations. An
// error is never answered as an empty list.
type CommandLister func() ([]CommandInfo, error)

// toolGroup is a set of related commands sharing a prefix.
type toolGroup struct {
	prefix      string           // e.g. "show rib", "show config"
	actions     []action         // subcommands within the group
	taskSupport TaskSupportLevel // highest declared across actions
	uiResource  *UIResourceInfo  // from any action with a UI bundle
}

// action is a single subcommand within a group.
type action struct {
	name          string           // action name (suffix after prefix), e.g. "status", "dump"
	shortHelp     string           // one-line summary, offered in the action enum
	description   string           // long explanation, carried by the tool description
	full          string           // full command path for dispatch
	readOnly      bool             // true if read-only command
	params        []ParamInfo      // typed parameters from YANG (nil = generic arguments only)
	taskSupport   TaskSupportLevel // from YANG ze:task-support
	uiResource    *UIResourceInfo  // from YANG ze:ui-resource
	takesSelector bool             // dispatcher consumes an inline selector for `full`
}

// newAction builds the group action for one command under one prefix.
//
// It is the ONE place an action is built, and every arm of groupCommands goes
// through it, so a field added to `action` reaches every group instead of two
// of the three. takesSelector was added to two arms and missed in the third,
// and the tool built by that arm then advertised no `peer` argument for a
// command whose dispatcher reads an inline selector.
//
// A command that IS its own prefix leaves the action name empty, which
// buildToolDef reads as "this tool is that one command".
func newAction(cmd CommandInfo, prefix string) action {
	name := strings.TrimPrefix(cmd.Name, prefix+" ")
	if name == cmd.Name {
		name = ""
	}
	return action{
		name:          name,
		shortHelp:     cmd.ShortHelp,
		description:   cmd.Description,
		full:          cmd.Name,
		readOnly:      cmd.ReadOnly,
		params:        cmd.Params,
		taskSupport:   cmd.TaskSupport,
		uiResource:    cmd.UIResource,
		takesSelector: cmd.TakesSelector,
	}
}

// groupCommands groups commands by their natural prefix.
// Commands like "show rib", "show rib rpf" group under "show rib".
// Commands like "show config dump", "show config diff" group under "show config".
//
// Grouping rule: find the longest shared prefix among at least 2 commands,
// where removing the prefix leaves a non-empty suffix (the action).
// Single commands with no siblings become their own group with no action param.
func groupCommands(commands []CommandInfo) []toolGroup {
	// Index commands by first-token and first-two-tokens. The index holds the
	// CommandInfo itself, so no second copy of its fields can drift from it.
	byOne := make(map[string][]CommandInfo)
	byTwo := make(map[string][]CommandInfo)

	for _, cmd := range commands {
		tokens := strings.Fields(cmd.Name)
		if len(tokens) == 0 {
			continue
		}
		one := tokens[0]
		byOne[one] = append(byOne[one], cmd)
		if len(tokens) >= 2 {
			var tb textbuf.Buffer
			two := tb.Str(tokens[0]).Byte(' ').Str(tokens[1]).String()
			byTwo[two] = append(byTwo[two], cmd)
		}
	}

	var groups []toolGroup
	used := make(map[string]bool)

	// First pass: depth-2 groups under prefixes that have multiple subgroups.
	// E.g. "show" has "show config", "show schema", "show env" -> depth-2 groups.
	// Iterate maps in sorted key order so group and action slices never depend
	// on Go map iteration order.
	oneKeys := slices.Sorted(maps.Keys(byOne))
	twoKeys := slices.Sorted(maps.Keys(byTwo))
	for _, one := range oneKeys {
		entries := byOne[one]
		subgroups := make(map[string]bool)
		for _, cmd := range entries {
			tokens := strings.Fields(cmd.Name)
			if len(tokens) >= 3 {
				subgroups[tokens[0]+" "+tokens[1]] = true
			}
		}
		if len(subgroups) < 2 {
			continue
		}
		// Generate depth-2 groups.
		for _, two := range twoKeys {
			if !strings.HasPrefix(two, one+" ") {
				continue
			}
			twoEntries := byTwo[two]
			g := toolGroup{prefix: two}
			for _, cmd := range twoEntries {
				g.actions = append(g.actions, newAction(cmd, two))
				used[cmd.Name] = true
			}
			sortActions(g.actions)
			g.taskSupport = groupTaskSupport(g.actions)
			g.uiResource = groupUIResource(g.actions)
			groups = append(groups, g)
		}
		// Depth-1 commands under this prefix not in any depth-2 group.
		for _, cmd := range entries {
			if used[cmd.Name] {
				continue
			}
			tokens := strings.Fields(cmd.Name)
			if len(tokens) == 2 {
				g := toolGroup{prefix: cmd.Name}
				g.actions = append(g.actions, newAction(cmd, cmd.Name))
				g.taskSupport = groupTaskSupport(g.actions)
				g.uiResource = groupUIResource(g.actions)
				used[cmd.Name] = true
				groups = append(groups, g)
			}
		}
	}

	// Second pass: depth-1 groups for remaining commands.
	for _, one := range oneKeys {
		entries := byOne[one]
		var remaining []CommandInfo
		for _, cmd := range entries {
			if !used[cmd.Name] {
				remaining = append(remaining, cmd)
			}
		}
		if len(remaining) == 0 {
			continue
		}

		g := toolGroup{prefix: one}
		for _, cmd := range remaining {
			g.actions = append(g.actions, newAction(cmd, one))
			used[cmd.Name] = true
		}
		sortActions(g.actions)
		g.taskSupport = groupTaskSupport(g.actions)
		g.uiResource = groupUIResource(g.actions)
		groups = append(groups, g)
	}

	slices.SortStableFunc(groups, func(a, b toolGroup) int {
		return strings.Compare(a.prefix, b.prefix)
	})

	return groups
}

func sortActions(actions []action) {
	slices.SortFunc(actions, func(a, b action) int {
		if c := strings.Compare(a.name, b.name); c != 0 {
			return c
		}
		return strings.Compare(a.full, b.full)
	})
}

// toolName converts a command prefix to an MCP tool name.
// "show rib" -> "ze_show_rib", "show config" -> "ze_show_config".
func toolName(prefix string) string {
	r := strings.NewReplacer(" ", "_", "-", "_")
	var tb textbuf.Buffer
	return tb.Str("ze_").Str(r.Replace(prefix)).String()
}

// generateTools builds MCP tool definitions from command groups.
// skipNames lists tool names already covered by handcrafted tools.
//
// It stops at the first group whose definition cannot be built and returns
// that error with no list. A list that left the tool out would read as
// complete, and a client could not tell a missing tool from one that does not
// exist (ai/rules/principles.md).
func generateTools(groups []toolGroup, skipNames map[string]bool) ([]map[string]any, error) {
	var result []map[string]any

	for _, g := range groups {
		if skipNames[toolName(g.prefix)] {
			continue
		}
		tool, err := buildToolDef(g)
		if err != nil {
			return nil, err
		}
		result = append(result, tool)
	}

	return result, nil
}

// commandText answers the whole help of one command: its one-line summary, then
// a blank line, then its long explanation. A command that declares one half
// answers that half alone. A command that declares neither answers the empty
// string, which the caller MUST test for rather than publish.
//
// An MCP client shows one description for each tool, so a tool that IS one
// command has this one place to carry both halves.
func commandText(a action) string {
	if a.description == "" {
		return a.shortHelp
	}
	if a.shortHelp == "" {
		return a.description
	}
	var tb textbuf.Buffer
	return tb.Str(a.shortHelp).Str("\n\n").Str(a.description).String()
}

// encodeToolSchema encodes a tool's input schema. It is json.Marshal, held in a
// variable so a test can make it fail: every value buildToolDef puts in a
// schema is a string, a []string or a map of those, which json.Marshal always
// encodes, so no command the registry carries reaches the error path today.
// The error path stays, because a field of another type added to the schema
// later could fail, and then the tool must be reported rather than dropped.
// Only a test assigns it, before any concurrent use.
var encodeToolSchema = json.Marshal

// buildToolDef creates an MCP tool definition from a command group. It returns
// an error naming the tool when the input schema cannot be encoded, never a
// nil tool.
func buildToolDef(g toolGroup) (map[string]any, error) {
	name := toolName(g.prefix)

	var desc textbuf.Buffer
	desc.Str("Commands under '").Str(g.prefix).Str("'.")

	properties := map[string]any{}
	var required []string

	// Separate empty-name actions (command IS the prefix) from named ones.
	var namedActions []action
	for _, a := range g.actions {
		if a.name != "" {
			namedActions = append(namedActions, a)
		}
	}

	if len(namedActions) > 0 {
		actionEnums := make([]string, len(namedActions))
		actionDescs := make([]string, 0, len(namedActions))
		for i, a := range namedActions {
			actionEnums[i] = a.name
			// The enum description is one line for each action, so it carries
			// summaries only. The explanation goes to the tool description
			// below, which is the one place a client shows a paragraph.
			if a.shortHelp != "" {
				var tb textbuf.Buffer
				actionDescs = append(actionDescs, tb.Str(a.name).Str(": ").Str(a.shortHelp).String())
			}
		}

		actionProp := map[string]any{
			schemaKeyType: elicitTypeString,
			"enum":        actionEnums,
		}
		if len(actionDescs) > 0 {
			actionProp[schemaKeyDescription] = textbuf.Join(actionDescs, ". ")
		} else {
			actionProp[schemaKeyDescription] = "Action to perform"
		}
		properties["action"] = actionProp
		required = append(required, "action")

		desc.Reset()
		if len(namedActions) == 1 {
			// One action means the tool IS that command, so its description is
			// that command's own help page: the summary, then the explanation.
			if text := commandText(namedActions[0]); text == "" {
				desc.Str("Run '").Str(g.prefix).Byte(' ').Str(namedActions[0].name).Str("'.")
			} else {
				desc.Str(text)
			}
		} else {
			desc.Str("Actions: ").Join(actionEnums, ", ").Byte('.')
		}
	} else if len(g.actions) == 1 {
		if text := commandText(g.actions[0]); text != "" {
			desc.Reset()
			desc.Str(text)
		}
	}

	// Add typed parameters from YANG RPC metadata.
	// Parameters are collected across all actions; mandatory YANG inputs
	// are added to the required list so AI clients see them as required.
	addedParams, yangRequired := addYANGParams(g.actions, properties)
	required = append(required, yangRequired...)

	// Only add generic "arguments" if no typed params were found.
	if !addedParams {
		properties["arguments"] = map[string]any{
			schemaKeyType:        elicitTypeString,
			schemaKeyDescription: "Additional arguments to append to the command",
		}
	}

	// Advertise `peer` ONLY on groups that contain at least one command the
	// dispatcher actually reads a selector for. It used to be added to EVERY
	// generated tool, so a model was invited to set it on `show config dump`
	// and got `peer <sel> show config dump`, which resolves nowhere.
	if groupTakesSelector(g.actions) {
		properties["peer"] = map[string]any{
			schemaKeyType:        elicitTypeString,
			schemaKeyDescription: "Peer selector: address, name, as<N>, glob, or * for all. Only valid for actions that address a peer; the value is placed after the 'peer' keyword of the command.",
		}
	}

	// Every derived tool takes the ordered pipe list, described once in the
	// command package so the OpenAPI document publishes the same list. It is
	// written after the typed parameters, so no YANG leaf can take its place.
	properties[command.PipeListParameter] = command.PipeListSchema()

	schema := map[string]any{
		schemaKeyType:       elicitTypeObject,
		schemaKeyProperties: properties,
	}
	if len(required) > 0 {
		schema["required"] = required
	}

	schemaJSON, err := encodeToolSchema(schema)
	if err != nil {
		return nil, fmt.Errorf("tool %s cannot be listed: its input schema does not encode as JSON: %w", name, err)
	}

	tool := map[string]any{
		toolKeyName:          name,
		schemaKeyDescription: desc.String(),
		schemaKeyInputSchema: json.RawMessage(schemaJSON),
	}
	tool["execution"] = map[string]any{
		"taskSupport": g.taskSupport.String(),
	}
	// MCP Apps (the io.modelcontextprotocol/ui extension). The three keys are
	// the extension's own, verbatim: its overview names "_meta.ui.resourceUri
	// field pointing to a ui:// resource", says the "_meta.ui object can include
	// permissions to request additional capabilities (e.g., microphone,
	// camera)", and names "_meta.ui.csp" for "what external origins the app can
	// load resources from".
	//
	// Emitted unconditionally here and removed downstream by gateUIMeta when the
	// requesting client did not declare the extension (apps.go). The gate lives
	// there rather than here so that ONE site covers provider descriptors too.
	if g.uiResource != nil {
		uiMap := map[string]any{
			"resourceUri": uiScheme + g.uiResource.Path,
		}
		if g.uiResource.Permissions != "" {
			uiMap["permissions"] = strings.Fields(g.uiResource.Permissions)
		}
		if g.uiResource.CSP != "" {
			uiMap["csp"] = g.uiResource.CSP
		}
		tool[metaKey] = map[string]any{metaKeyUI: uiMap}
	}
	return tool, nil
}

// groupUIResource returns the first non-nil UIResourceInfo from the actions.
func groupUIResource(actions []action) *UIResourceInfo {
	for _, a := range actions {
		if a.uiResource != nil {
			return a.uiResource
		}
	}
	return nil
}

// groupTaskSupport derives the group-level taskSupport from its actions.
//
// Precedence is FORBIDDEN-WINS, and that is the whole point of this function.
//
// # Why the precedence had to be inverted (D-1b)
//
// The eligibility decision is made per TOOL, not per command. lookupTaskSupport
// (streamable_tools.go) resolves a tool name to a command group, and a group
// folds several actions into one level. Under the old client-directed model the
// client still had to ask for a task, and a per-action check ran on the way in.
// A `required` win here was therefore harmless.
//
// Under the server-directed model this value IS the promotion rule. `required`
// means the server returns a task handle unasked. Required-wins would therefore
// auto-task an action its YANG explicitly annotated `forbidden`. The four
// mutating rib commands (`clear bgp rib in/out`, `request bgp rib
// inject/withdraw`) are exactly the set that annotation exists to protect.
//
// So a single `forbidden` action poisons the whole group. The cost of an error
// in this direction is one genuinely long action that runs synchronously. The
// cost in the other direction is an auto-tasked route injection
// (ai/rules/evidence.md).
//
// No group mixes levels today. The forbidden rib actions sit under the `clear`
// and `request` roots, and the required one sits under `show`, so they land in
// different tools. The fix is free now and expensive later. If a mixed group is
// ever authored, the right repair is to split the tool, not to relax this
// guard.
func groupTaskSupport(actions []action) TaskSupportLevel {
	hasRequired := false
	for _, a := range actions {
		if a.taskSupport == TaskSupportForbidden {
			return TaskSupportForbidden
		}
		if a.taskSupport == TaskSupportRequired {
			hasRequired = true
		}
	}
	if hasRequired {
		return TaskSupportRequired
	}
	return TaskSupportOptional
}

// addYANGParams collects typed parameters from YANG RPC metadata across all
// actions and adds them as named JSON Schema properties. Returns whether any
// params were added and the names of mandatory params.
func addYANGParams(actions []action, properties map[string]any) (bool, []string) {
	seen := make(map[string]bool)
	var added bool
	var requiredParams []string
	for _, a := range actions {
		for _, p := range a.params {
			if seen[p.Name] {
				continue
			}
			seen[p.Name] = true
			prop := map[string]any{
				schemaKeyType: yangTypeToJSON(p.Type),
			}
			if p.Flag {
				prop[schemaKeyType] = jsonSchemaTypeBoolean
			}
			// JSON Schema names the short text `title` and the long one
			// `description`. Each is written only when the leaf declares it.
			if p.ShortHelp != "" {
				prop[schemaKeyTitle] = p.ShortHelp
			}
			if p.Description != "" {
				prop[schemaKeyDescription] = p.Description
			}
			properties[p.Name] = prop
			added = true
			if p.Required {
				requiredParams = append(requiredParams, p.Name)
			}
		}
	}
	slices.Sort(requiredParams)
	return added, requiredParams
}

// yangTypeToJSON maps YANG type names to JSON Schema types.
// Unknown types map to "string" which is the safest JSON Schema fallback.
var yangTypeToJSONMap = map[string]string{
	"uint8":   elicitTypeInteger,
	"uint16":  elicitTypeInteger,
	"uint32":  elicitTypeInteger,
	"uint64":  elicitTypeInteger,
	"int8":    elicitTypeInteger,
	"int16":   elicitTypeInteger,
	"int32":   elicitTypeInteger,
	"int64":   elicitTypeInteger,
	"boolean": jsonSchemaTypeBoolean,
}

func yangTypeToJSON(yangType string) string {
	if jsonType, ok := yangTypeToJSONMap[yangType]; ok {
		return jsonType
	}
	return elicitTypeString
}

// reservedParams are the built-in dispatch parameters, not forwarded as typed args.
var reservedParams = map[string]bool{"action": true, "arguments": true, "peer": true, command.PipeListParameter: true}

// peerKeyword is the command token a peer selector value attaches to. The
// grammar's peer exception spells the selector immediately after it
// (`request peer <selector> flush`) --
// ai/rules/cli.md, "Peer Commands".
const peerKeyword = "peer"

// actionAcceptsPeer reports whether a `peer` argument is BOTH read by the
// dispatcher for this command and placeable in it. Both halves are required:
//
//   - a `peer` token is what anchors the value's position (spliceSelector);
//   - the dispatcher reads the value there, as the command's inline selector
//     (takesSelector) or as a leaf the `peer` token names (`request bgp rib
//     withdraw peer <peer>`), which command.MatchInvocationPath binds by that
//     keyword. `peer` is reserved (reservedParams), so such a leaf is given by
//     this argument and by no other.
//
// Advertising the argument on exactly the set that can use it keeps the tool
// schema honest: every tool that offers `peer` accepts one, and no tool offers
// an argument whose only possible outcome is an error.
func actionAcceptsPeer(a action) bool {
	hasKeyword := false
	for tok := range strings.FieldsSeq(a.full) {
		if strings.EqualFold(tok, peerKeyword) {
			hasKeyword = true
		}
	}
	if !hasKeyword {
		return false
	}
	if a.takesSelector {
		return true
	}
	for i := range a.params {
		if strings.EqualFold(a.params[i].Name, peerKeyword) {
			return true
		}
	}
	return false
}

// groupTakesSelector reports whether any command in the group accepts a peer
// selector, i.e. whether the `peer` tool argument is meaningful for this tool
// at all. Derived from the dispatcher-supplied flag and the declared leaves.
func groupTakesSelector(actions []action) bool {
	return slices.ContainsFunc(actions, actionAcceptsPeer)
}

// spliceSelector inserts sel into full at the grammar's selector position:
// immediately after the command's own `peer` keyword. It returns ok=false when
// full has no `peer` token, so the caller can fail closed rather than guess a
// position.
//
// The position matters, not just the presence: the dispatcher extracts an
// inline selector at the FIRST token where the input diverges from the
// registered key (matchCommandTokens/implicitSelectorDef in
// internal/component/plugin/server/command.go). Right after `peer` is both that
// divergence point and the spelling the YANG descriptions document. When `peer`
// is the final token (`delete bgp peer`) the value lands trailing, which the
// same dispatcher resolves through positional ArgDef matching.
func spliceSelector(full, sel string) (string, bool) {
	tokens := strings.Fields(full)
	for i, tok := range tokens {
		if !strings.EqualFold(tok, peerKeyword) {
			continue
		}
		var tb textbuf.Buffer
		tb.Join(tokens[:i+1], " ").Byte(' ').Str(sel)
		if i+1 < len(tokens) {
			tb.Byte(' ').Join(tokens[i+1:], " ")
		}
		return tb.String(), true
	}
	return "", false
}

// server runs one tool dispatch.
//
// Lifetime: one *server per HTTP request. `Streamable.callTool` creates it
// per tools/call; the task worker builds one per task run. ctx carries
// request-scoped state; storing it on the struct keeps the `toolHandlers` map
// signature compact. DO NOT hoist the construction out of the request scope --
// sharing a *server across concurrent requests would race on the ctx field.
type server struct {
	dispatch CommandDispatcher
	commands CommandLister
	// ctx is the active HTTP request's context, or a task worker's
	// deadline-bearing context. Every dispatch MUST run under it, so that a
	// client disconnect and the task execution deadline both reach the
	// dispatcher. Read it through the context accessor below rather than
	// directly. The accessor is what gives the nil case (a bare *server in a
	// unit test) one defined answer.
	ctx context.Context //nolint:containedctx // per-request state; see godoc above
	// username is the authenticated principal the dispatched command runs as.
	// It comes from the per-request authenticator, never from a request body.
	username   string
	remoteAddr string
	// caps is what THIS request's client declared. A handler that wants to ask
	// the user for something reads caps.ElicitForm before it emits an
	// inputRequests entry. MCP 2026-07-28 basic/patterns/mrtr Section "Server
	// Requirements": "7. Servers MUST NOT send an inputRequests that the client
	// has not declared support for in its capabilities." The zero value denies,
	// so a runner built without capabilities never prompts.
	caps clientCapabilities
	// inputResponses is params.inputResponses from a Multi Round-Trip retry. It
	// holds the answers to the inputRequests a previous InputRequiredResult
	// asked for, and it is nil on a first attempt. It is the ONLY thing that
	// crosses between the two requests. Nothing is held server-side between
	// them.
	inputResponses map[string]any
	completion     *plugin.RenderedResponse
}

// invocationArgs answers what command.WriteInvocation reads of the arguments
// the lister registered for the command named: its name, explicit anchor and
// flag fact. The lister carries no validation definition, so no argument definition
// is built: one with no restrictions would lie about what the argument
// accepts. It answers nil when the server holds no
// lister or the lister does not know the name, and every value then follows
// the command in keyword form, which is where an unanchored value goes. It
// returns the lister's error, because answering nil would place an anchored
// value in the wrong slot.
func (s *server) invocationArgs(commandName string) ([]command.InvocationArg, error) {
	if s.commands == nil {
		return nil, nil
	}
	infos, err := s.commands()
	if err != nil {
		return nil, err
	}
	for _, info := range infos {
		if info.Name != commandName {
			continue
		}
		args := make([]command.InvocationArg, len(info.Params))
		for i, p := range info.Params {
			args[i] = command.InvocationArg{Name: p.Name, Anchor: p.Anchor, Flag: p.Flag, PositionalOnly: p.PositionalOnly}
		}
		return args, nil
	}
	return nil, nil
}

// context returns the context every dispatch this runner makes MUST run under.
//
// It is the ONE reader of the ctx field, so one place exists where the
// request's deadline and its cancellation enter the command dispatcher.
//
// Both call sites used to hard-code context.Background(). That silently severed
// two mechanisms documented elsewhere as working: a task worker's execution
// deadline (tasks.go, Create), and a client disconnect that unblocks a handler
// (streamable_tools.go, runMethod). A canceled context that nothing observes
// cancels nothing.
//
// The nil fallback is for unit tests that build a bare *server. Falling back to
// Background is safe in exactly that case and nowhere else: every production
// path (callTool, createTask) sets the field.
func (s *server) context() context.Context {
	if s.ctx == nil {
		return context.Background()
	}
	return s.ctx
}

// dispatchGenerated builds the command line of an auto-generated tool call with
// generatedCommand and runs it. It holds no scope decision: a tools/call over
// HTTP reaches the dispatcher through resolveToolCall (streamable_tools.go),
// which authorizes the line generatedCommand answers and runs that same line.
func (s *server) dispatchGenerated(prefix string, actionSelector map[string]bool, args json.RawMessage) map[string]any {
	line, refusal := s.generatedCommand(prefix, actionSelector, args)
	if refusal != nil {
		return ErrResult(refusal.Error())
	}
	return s.run(line)
}

// generatedCommand answers the one command line an auto-generated tool call
// runs: the tool group prefix, the action, the typed params, the free-text
// arguments and the pipe list. It is the only reader of a generated tool's
// arguments. The scope check classifies the line it answers and the dispatcher
// runs that line, so the two cannot disagree on what the call does.
//
// Every member is found by its exact key. A struct field would also take
// `Action` or `PIPE`, the last such key would win, and the typed parameters
// below would forward the other one as an unknown parameter, so one call would
// name two actions.
//
// actionSelector maps each server-defined action name to whether that command
// takes a peer selector; membership in the map is what validates the action, so
// an arbitrary token can never be injected as one. An empty action names the
// prefix itself, followed by the free-text arguments.
//
// Typed YANG params (any JSON field not in reservedParams) are written where
// the dispatcher binds them, by command.WriteInvocation, the one declaration
// the web admin form shares: a value anchored to a path keyword goes bare after
// that keyword, and every other one follows the action as "key value". This
// lets handlers receive structured params through the standard text command
// interface.
//
// Every refusal is an operator error naming the corrected call, and no command
// runs after one.
func (s *server) generatedCommand(prefix string, actionSelector map[string]bool, args json.RawMessage) (string, *opererr.Error) {
	// Unmarshal into a generic map to capture typed params alongside standard ones.
	var all map[string]any
	if err := json.Unmarshal(args, &all); err != nil {
		return "", opererr.Wrap(err, "invalid arguments: the tool arguments are not one JSON object",
			"No command ran. A generated tool reads its arguments from one JSON object",
			`send the arguments as one JSON object, such as {"action": "<an action the tool lists>"}`)
	}

	action, _ := all["action"].(string)
	arguments, _ := all["arguments"].(string)
	peer, _ := all["peer"].(string)
	// The pipe list is read strictly, from its own bytes: a misspelled element
	// key is refused rather than dropped (command.DecodePipeList).
	var members map[string]json.RawMessage
	if err := json.Unmarshal(args, &members); err != nil {
		var problem textbuf.Buffer
		problem.Str("The tool arguments cannot be read for their ").Quoted(command.PipeListParameter).Str(" list")
		return "", opererr.Wrap(err, problem.String(),
			"No command ran. The arguments are one JSON object, and its \"pipe\" member is an array of pipe operations",
			`send the arguments as one JSON object, such as {"pipe": [{"name": "count"}]}`)
	}
	chain, err := command.DecodePipeList(members[command.PipeListParameter])
	if err != nil {
		// DecodePipeList refuses with an operator error; it is handed on as
		// it is, and anything else is wrapped into one.
		if refusal, built := errors.AsType[*opererr.Error](err); built {
			return "", refusal
		}
		return "", opererr.Wrap(err, "The \"pipe\" list cannot be read",
			"No command ran. The list is an array of objects, each with a name and an optional args array of strings",
			`send "pipe": [{"name": "count"}]`)
	}

	if peer != "" {
		if err := noSpaces("peer", peer); err != nil {
			return "", opererr.Wrap(err, "the \"peer\" argument holds whitespace",
				"No command ran. The dispatcher splits a command on spaces, so the selector would become several words",
				`send "peer" as one word, such as {"peer": "192.0.2.1"}`)
		}
	}
	if _, known := actionSelector[action]; action != "" && !known {
		var problem textbuf.Buffer
		problem.Str("invalid action ").Quoted(action)
		return "", opererr.New(problem.String(),
			"No command ran. The action names one command of this tool, and the tool has no command by that name",
			`send "action" as one of the values the tool lists in tools/list`)
	}
	if strings.ContainsAny(action, "\n\r") {
		return "", opererr.New("action must not contain newlines",
			"No command ran. A newline would end the command line inside the action",
			`send "action" as one of the values the tool lists in tools/list`)
	}
	if strings.ContainsAny(arguments, "\n\r\t") {
		return "", opererr.New("arguments must not contain newlines or tabs",
			"No command ran. The arguments are added to one command line of words separated by spaces",
			`send "arguments" on one line, with its words separated by spaces`)
	}

	// Resolve the full dispatch path, then place the peer selector where the
	// grammar puts it: after the command's own `peer` keyword
	// (`request peer <selector> flush`), NOT in front of the whole command.
	// Prefixing once produced `peer <selector> show bgp peer detail`, which
	// resolved nowhere -- every peer-scoped MCP tool call failed.
	commandName := prefix
	if action != "" {
		var tb textbuf.Buffer
		commandName = tb.Str(prefix).Byte(' ').Str(action).String()
	}
	full := commandName
	if peer != "" {
		if !actionSelector[action] {
			// Note for the reader: a few commands declare a YANG input leaf
			// that is literally named "peer" but is NOT a peer selector -- the
			// veth peer interface name of `create interface veth name`
			// (internal/component/iface/yang/ze-iface-api.yang, rpc
			// interface-create-veth). Because "peer" is a reservedParams key it
			// is consumed here rather than forwarded as a typed parameter, so
			// that value cannot be supplied over MCP at all. That name
			// collision predates this guard and is not fixed by it; the guard
			// only makes the refusal explicit instead of emitting a command
			// string the dispatcher cannot resolve.
			var problem textbuf.Buffer
			problem.Str("command ").Quoted(full).Str(" does not take a peer selector; the \"peer\" argument is not accepted here")
			return "", opererr.New(problem.String(),
				"No command ran. Only a command with its own \"peer\" keyword reads a peer selector",
				`send the call again without the "peer" argument`)
		}
		spliced, ok := spliceSelector(full, peer)
		if !ok {
			// Fail closed: the command was declared selector-taking but has no
			// `peer` keyword to anchor the value to, so any placement would be a
			// guess. Say so instead of emitting a command the daemon rejects.
			var problem textbuf.Buffer
			problem.Str("cannot place a peer selector in ").Quoted(full).Str(": the command has no \"peer\" keyword")
			return "", opererr.New(problem.String(),
				"No command ran. A selector goes after the command's own \"peer\" keyword, and any other place would be a guess",
				`send the call again without the "peer" argument`)
		}
		full = spliced
	}

	values := make(map[string]string, len(all))
	for key, val := range all {
		if reservedParams[key] || val == nil {
			continue
		}
		sval := fmt.Sprint(val)
		if strings.ContainsAny(sval, "\n\r\t") {
			var problem, fix textbuf.Buffer
			problem.Str("parameter ").Quoted(key).Str(" must not contain newlines or tabs")
			fix.Str("send ").Quoted(key).Str(" on one line, with no tab")
			return "", opererr.New(problem.String(),
				"No command ran. Each parameter value becomes words of one command line",
				fix.String())
		}
		values[key] = sval
	}

	// The command the client named, before the peer selector was spliced in:
	// that is the name the lister registered its parameters under.
	defs, err := s.invocationArgs(commandName)
	if err != nil {
		return "", opererr.Wrap(err, "command metadata unavailable",
			"MCP could not read the registered command catalog to place the parameters",
			"ze doctor")
	}
	values, err = command.NormalizeInvocationFlags(defs, values)
	if err != nil {
		return "", command.InvocationFlagError(commandName, err)
	}
	if peer != "" {
		// The peer selector already sits after the `peer` keyword. A typed
		// parameter anchored to that same keyword names the same slot, so a
		// call carrying both would put two values there and the dispatcher
		// would read the second as the action. Refuse it by name rather than
		// pick one.
		for i := range defs {
			if values[defs[i].Name] == "" || !strings.EqualFold(defs[i].Anchor, peerKeyword) {
				continue
			}
			var problem, fix textbuf.Buffer
			problem.Str("parameter ").Quoted(defs[i].Name).Str(" and \"peer\" both name the peer; supply one of them")
			fix.Str("send the call again with only \"peer\", or only ").Quoted(defs[i].Name)
			return "", opererr.New(problem.String(),
				"No command ran. Both values would land in the one selector slot after the \"peer\" keyword",
				fix.String())
		}
	}

	var cmd textbuf.Buffer
	command.WriteInvocation(&cmd, strings.Fields(full), defs, values)

	if arguments != "" {
		cmd.Byte(' ').Str(arguments)
	}
	// The pipe list goes last, judged against the operations of the command
	// the client named: that is the path its operations are registered under.
	if err := command.WritePipeList(&cmd, commandName, chain); err != nil {
		// WritePipeList refuses with an operator error naming the valid
		// operations; it is handed on as it is, and anything else is wrapped.
		if refusal, built := errors.AsType[*opererr.Error](err); built {
			return "", refusal
		}
		var fix textbuf.Buffer
		fix.Str("ze help command ").Str(commandName)
		return "", opererr.Wrap(err, "the \"pipe\" list cannot be written after the command",
			"No command ran. Each element must name a pipe operation of the command",
			fix.String())
	}
	return cmd.String(), nil
}

// --- Shared tool-dispatch primitives (moved from the deleted legacy
// handler.go; spec-followup-subsystem AC-9). The Streamable transport and the
// le chaos run ToolProvider both build on these. ---

// maxRequestBody limits the size of MCP HTTP request bodies (1 MB).
const maxRequestBody = 1 << 20

// ToolProvider supplies tool definitions and handles tool calls for an MCP
// server. le chaos run implements this with its own tools (chaos_status, ...);
// set StreamableConfig.Provider to serve a provider's tools instead of the
// command-registry surface.
// ToolResult carries a provider result and its response completion to the MCP
// HTTP writer.
type ToolResult struct {
	Value      map[string]any
	Completion *plugin.RenderedResponse
}

type ToolProvider interface {
	ServerName() string
	Tools() []map[string]any
	CallTool(name string, args json.RawMessage) map[string]any
}

type completingToolProvider interface {
	CallToolResult(name string, args json.RawMessage) *ToolResult
}

// CommandDispatcher executes a Ze command and returns the typed response. It
// is an alias for the unified plugin.CommandDispatcher every surface shares;
// the MCP handlers render the JSON string at their edge via
// CommandDispatcher.JSON, threading the authenticated caller's identity so
// authorization and accounting apply to MCP surfaces, not only SSH.
type CommandDispatcher = plugin.CommandDispatcher

// JSON-RPC 2.0 types. All field names are lowercase (no kebab-case conflict).

type request struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Method  string           `json:"method"`
	Params  json.RawMessage  `json:"params,omitempty"`
}

type response struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id"`
	Result  any              `json:"result,omitempty"`
	Error   *rpcError        `json:"error,omitempty"`

	completion *plugin.RenderedResponse
	authErr    *authError
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	// Data carries the structured payload a few MCP-defined error codes
	// require: `supported`/`requested` on -32022, `requiredCapabilities` on
	// -32021. Omitted when absent -- notably on -32020, whose schema defines
	// no data object at all and whose detail rides in Message.
	Data any `json:"data,omitempty"`
}

// callParams is the `params` object of a tools/call request.
//
// There is deliberately no `task` member. MCP 2026-07-28 changelog Major change
// 6 moved tasks onto the io.modelcontextprotocol/tasks extension, which "allows
// servers to return task handles unsolicited without per-request opt-in".
//
// The SERVER decides a call runs as a task, from the command's
// `ze:task-support` annotation. No client-supplied field is therefore left to
// read (D-1).
type callParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// toolNameExecute is the handcrafted raw-dispatch tool. It is named once
// because three places must agree on it: the handler map below, the descriptor
// in handcraftedTools, and gateExecuteCommandRequired (mrtr.go). That last one
// reshapes the descriptor for a client this server cannot prompt. A literal in
// each would let the descriptor and the handler drift, which is exactly the
// defect that made the elicitation path unreachable.
const toolNameExecute = "ze_execute"

// toolHandlers maps handcrafted MCP tool names to their implementations.
// ze_execute is a raw command dispatch escape hatch (equivalent to ze_system dispatch).
var toolHandlers = map[string]func(s *server, args json.RawMessage) map[string]any{
	toolNameExecute: func(s *server, args json.RawMessage) map[string]any {
		var input struct {
			Command string `json:"command"`
		}
		var tb textbuf.Buffer
		if err := json.Unmarshal(args, &input); err != nil {
			return ErrResult(tb.Str("invalid arguments: ").Err(err).String())
		}
		if s.dispatch == nil {
			return ErrResult("dispatcher not available")
		}
		command, outcome := s.resolveExecuteCommand(input.Command)
		switch outcome {
		case inputAccepted:
			// fall through to dispatch
		case inputMissing:
			return s.askForCommand()
		case inputDeclined:
			return ErrResult(tb.Reset().Str("no command was supplied: ").Err(ErrElicitDeclined).String())
		case inputCanceled:
			return ErrResult(tb.Reset().Str("no command was supplied: ").Err(ErrElicitCanceled).String())
		case inputMalformed:
			return ErrResult(tb.Reset().Str("could not read the supplied command: ").Err(ErrElicitMalformed).String())
		default:
			panic("BUG: unknown execute input outcome")
		}
		rendered, err := s.dispatch.JSON(s.context(), plugin.CallerIdentity{Username: s.username, RemoteAddr: s.remoteAddr}, command)
		s.completion = rendered
		if err != nil {
			if warning := rendered.Response.WarningText(); warning != "" {
				return failedAnswerResult(rendered.Output, warning, err)
			}
			if rendered.Output != "" {
				return failedAnswerResult(rendered.Output, rendered.Response.WarningText(), err)
			}
			return ErrResult(err.Error())
		}
		return answerResult(rendered.Output, rendered.Response)
	},
	// ze_reference returns the full machine-readable AI reference, assembled
	// by the same function that answers `ze help ai` (internal/component/aihelp),
	// so an MCP client can discover this instance's capabilities on connect.
	toolNameReference: func(_ *server, _ json.RawMessage) map[string]any {
		ref, err := aihelp.Build()
		if err != nil {
			return ErrResult(err.Error())
		}
		data, err := json.MarshalIndent(ref, "", "  ")
		if err != nil {
			return ErrResult("could not marshal AI reference")
		}
		return TextResult(string(data))
	},
}

// handcraftedNames returns the set of tool names from handcrafted tools.
// Used to filter auto-generated tools and prevent duplicate names.
func handcraftedNames() map[string]bool {
	names := make(map[string]bool, len(toolHandlers))
	for name := range toolHandlers {
		names[name] = true
	}
	return names
}

// noSpaces rejects values containing whitespace or newlines.
// The dispatcher tokenizes by spaces, so embedded spaces would
// split a single value into multiple tokens and corrupt the command.
// Semantic validation (valid IP, valid prefix, etc.) is done by the dispatcher.
func noSpaces(field, value string) error {
	if strings.ContainsAny(value, " \t\n\r") {
		return fmt.Errorf("%s must not contain whitespace: %q", field, value)
	}
	return nil
}

// run dispatches a command and returns the result as MCP content.
//
// This is the path EVERY auto-generated tool takes, and therefore the path
// every task takes. The request-scoped context (s.context) is what makes the
// task execution deadline and a client disconnect reach the dispatcher at
// all.
func (s *server) run(command string) map[string]any {
	rendered, err := s.dispatch.JSON(s.context(), plugin.CallerIdentity{Username: s.username, RemoteAddr: s.remoteAddr}, command)
	s.completion = rendered
	if err != nil {
		if warning := rendered.Response.WarningText(); warning != "" {
			return failedAnswerResult(rendered.Output, warning, err)
		}
		if rendered.Output != "" {
			return failedAnswerResult(rendered.Output, rendered.Response.WarningText(), err)
		}
		// A refusal a command wrote whole reads as `ze <command>` prints it,
		// with no "Error: " of MCP's own in front.
		if line, refused := plugin.RefusalLine(err); refused {
			return refusalResult(line)
		}
		return ErrResult(err.Error())
	}
	return answerResult(rendered.Output, rendered.Response)
}

// failedAnswerResult keeps completed command data when present, followed by
// warnings and the failure. Warnings do not require a document. The error flag
// remains true: useful progress does not mean successful completion.
func failedAnswerResult(answer, warning string, failure error) map[string]any {
	var content []map[string]any
	if answer != "" {
		content = append(content, map[string]any{schemaKeyType: contentTypeText, contentTypeText: answer})
	}
	if warning != "" {
		content = append(content, map[string]any{schemaKeyType: contentTypeText, contentTypeText: "Warning: " + warning})
	}
	message := failure.Error()
	if line, refused := plugin.RefusalLine(failure); refused {
		message = line
	} else {
		message = "Error: " + message
	}
	content = append(content, map[string]any{schemaKeyType: contentTypeText, contentTypeText: message})
	return map[string]any{toolResultKeyContent: content, toolResultKeyIsError: true}
}

// Tool result keys name the content items and failure marker in an envelope.
const (
	toolResultKeyContent = "content"
	toolResultKeyIsError = "isError"
)

// answerResult is the tool result of a command that answered: the answer as
// the first text item and, when the command warned about it, the warning as a
// second, while the first item stays the bare answer it parses. A warning
// verdict without diagnostic lines keeps its label without inventing a cause.
// A command that warned of nothing answers one item, as TextResult does.
func answerResult(answer string, response *plugin.Response) map[string]any {
	warning := response.WarningText()
	if warning == "" {
		if response == nil {
			return TextResult(answer)
		}
		if response.Status != plugin.StatusWarning {
			return TextResult(answer)
		}
		warning = "Warning"
	} else {
		warning = "Warning: " + warning
	}
	return map[string]any{
		toolResultKeyContent: []map[string]any{
			{schemaKeyType: contentTypeText, contentTypeText: answer},
			{schemaKeyType: contentTypeText, contentTypeText: warning},
		},
	}
}

// TextResult returns an MCP text content result.
func TextResult(s string) map[string]any {
	return map[string]any{
		toolResultKeyContent: []map[string]any{{schemaKeyType: contentTypeText, contentTypeText: s}},
	}
}

// refusalResult is the error result of a refusal a command wrote whole: the
// text as `ze <command>` prints it on stderr.
func refusalResult(line string) map[string]any {
	return map[string]any{
		toolResultKeyContent: []map[string]any{{schemaKeyType: contentTypeText, contentTypeText: line}},
		toolResultKeyIsError: true,
	}
}

// ErrResult returns an MCP error content result.
func ErrResult(msg string) map[string]any {
	var tb textbuf.Buffer
	return map[string]any{
		toolResultKeyContent: []map[string]any{{schemaKeyType: contentTypeText, contentTypeText: tb.Str("Error: ").Str(msg).String()}},
		toolResultKeyIsError: true,
	}
}

// handcraftedTools defines tool schemas for handcrafted tools.
//
// The ze_execute descriptor carries NO `required` array here. That is the
// capability-dependent half of the contract, and not an omission.
// gateExecuteCommandRequired (mrtr.go) adds the array back for a client that
// did not declare form-mode elicitation, because that client must supply the
// argument.
//
// A client that DID declare it can omit `command` and receive the Multi
// Round-Trip input request instead. An unconditional `required` here would
// therefore tell a schema-validating host that the one call which reaches Ze's
// only elicitation is malformed. And the host would never make that call.
var handcraftedTools = []map[string]any{
	{
		toolKeyName: toolNameExecute,
		schemaKeyDescription: "Execute a ze CLI command and return the result. Supply 'command'. " +
			"A client that declared form-mode elicitation may omit it: the call then returns " +
			"resultType \"input_required\" asking for the command, which the client answers by " +
			"retrying the call with 'inputResponses'. A client that did not declare form-mode " +
			"elicitation must supply it; omitting it returns an error naming the missing argument.",
		schemaKeyInputSchema: map[string]any{
			schemaKeyType: elicitTypeObject,
			schemaKeyProperties: map[string]any{
				elicitFieldCommand: map[string]any{
					schemaKeyType:        elicitTypeString,
					schemaKeyDescription: "The ze command to execute (e.g., 'show bgp', 'show rib bgp').",
				},
			},
		},
	},
	{
		toolKeyName:          toolNameReference,
		schemaKeyDescription: "Full machine-readable reference for this ze daemon: CLI commands, daemon API endpoints (ze-bgp:*, ze-iface:*, ...) with dispatch keys, loaded plugins, address families, and config services. Call this first to discover what this instance can do. Returns the reference 'ze help ai | json' prints.",
		schemaKeyInputSchema: map[string]any{
			schemaKeyType:       elicitTypeObject,
			schemaKeyProperties: map[string]any{},
		},
	},
}

// toolNameReference is the MCP tool that answers the machine-readable AI reference.
const toolNameReference = "ze_reference"

// jsonSchemaTypeBoolean is the JSON Schema type of a boolean property.
const jsonSchemaTypeBoolean = "boolean"
