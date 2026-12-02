// Design: ai/rules/plugins.md -- always-on command metadata
//
// Neutral, always-on command metadata shared by the API and MCP command
// listers. Both surfaces need the same dispatcher traversal + YANG-derived
// metadata (params, task-support, ui-resource); only the OUTPUT type differs
// (api.CommandMeta vs zemcp.CommandInfo). Keeping the traversal here, in a
// neutral hub type, lets MCP be compiled out (//go:build ze_mcp) without
// dropping the API command lister: API adapts commandMeta directly, while the
// gated service_mcp.go wraps the same source as a zemcp.CommandLister.
//
// Before the feature gate this lived in main_servers.go as serverCommandLister
// (returning zemcp.CommandLister), which transitively pinned internal/component/mcp
// into every binary through API's reuse of it.

package hub

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	yangloader "github.com/ze-software/ze/internal/component/config/yang"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// commandMeta is the neutral, always-on description of one registered command.
// It carries every field BOTH the API and MCP command listers need so neither
// surface has to traverse the dispatcher or load YANG itself. Surface-specific
// adapters convert it to api.CommandMeta / zemcp.CommandInfo.
type commandMeta struct {
	Name string // dispatch path, e.g. "show bgp rib status"
	// ShortHelp is the command's one-line summary, from its YANG ze:help
	// extension or from the plugin's own declaration. Every surface that shows
	// the command on one line reads it.
	ShortHelp string
	// Description is the explanation the command declares with the YANG
	// description statement, or that a
	// plugin sends as CommandDecl.Description. Only a per-command help page reads
	// it: the OpenAPI operation description, and the MCP tool description. It
	// is NEVER read as a summary. Empty means none was declared.
	Description string
	ReadOnly    bool               // true if a read-only command
	Params      []commandParam     // exact CLI leaves, or RPC input when no CLI definitions exist
	TaskSupport string             // raw YANG ze:task-support value ("" = optional)
	UIResource  *commandUIResource // YANG ze:ui-resource extension (nil = no UI)
	// TakesSelector is true when Dispatch consumes an inline selector token for
	// this command (`show bgp peer <selector> detail`). Surfaces that BUILD a
	// command string rather than parse one -- MCP -- need it to know whether a
	// selector argument is meaningful at all, and where its value belongs.
	// Derived from the dispatcher's own predicate, never from a name pattern.
	TakesSelector bool
	// ArgDefs are the original immutable typed declarations used by the
	// dispatcher. A metadata generation owns its slice, not the registry's.
	ArgDefs []command.ArgDef
}

// commandParam is one input parameter, neutral counterpart of zemcp.ParamInfo
// and api.ParamMeta.
type commandParam struct {
	Name        string
	Type        string
	ShortHelp   string // the ze:help summary
	Description string // the YANG description explanation
	Required    bool
	// Anchor is the path keyword the value follows, read from the registered
	// command's ArgDef of the same name (anchoredParams). Without an anchor,
	// a nonflag own name that occurs in the selected path is an inline slot;
	// other values follow the command as keywords.
	Anchor         string
	Flag           bool // the keyword alone is the argument
	PositionalOnly bool
}

// commandUIResource is the neutral counterpart of zemcp.UIResourceInfo.
type commandUIResource struct {
	Path        string
	Permissions string
	CSP         string
}

// commandMetaSource returns a closure that builds the current command metadata
// from the plugin server's dispatcher. YANG-derived metadata (params,
// task-support, ui-resource) is loaded lazily once and cached together with
// the loader's error; the dispatcher command list is re-read on every call so
// the result always reflects current registrations. When yang.DefaultLoader
// refuses the schema, every call returns that error: metadata built from no
// schema would publish each command with no parameters and no task support.
//
// The YANG-derived metadata is built once and never again. It is built from a
// plugin server, and pluginserver.NewServer records itself as a keeper of the
// module set (yang.KeepsModuleSet), so the modules of external plugins can only
// have been published before the server, and so before this metadata, exists:
// a publish after NewServer is refused.
func commandMetaSource(s *pluginserver.Server) func() ([]commandMeta, error) {
	loadMeta := sync.OnceValues(func() (*yangCommandMeta, error) {
		schema, err := yangloader.DefaultLoader()
		if err != nil {
			return nil, fmt.Errorf("command metadata: %w", err)
		}
		paramsByPath, err := buildParamMeta(schema)
		if err != nil {
			return nil, fmt.Errorf("command metadata: %w", err)
		}
		return &yangCommandMeta{
			paramsByPath:      paramsByPath,
			taskSupportByPath: buildTaskSupportMap(schema),
			uiResourceByPath:  yangloader.PathToUIResource(schema),
		}, nil
	})

	return func() ([]commandMeta, error) {
		d := s.Dispatcher()
		if d == nil {
			return nil, nil
		}

		meta, err := loadMeta()
		if err != nil {
			return nil, err
		}

		return buildCommandMeta(d.Commands(), d.Registry().All(),
			meta.paramsByPath, meta.taskSupportByPath, meta.uiResourceByPath), nil
	}
}

// yangCommandMeta is the YANG-derived half of the command metadata, built once
// per source from the default loader.
type yangCommandMeta struct {
	paramsByPath      map[string][]commandParam
	taskSupportByPath map[string]string
	uiResourceByPath  map[string]yangloader.UIResourceEntry
}

// buildCommandMeta merges the dispatcher's builtin commands with the plugin
// command registry into one deduplicated, name-ordered list.
//
// A plugin-proxied command is registered in BOTH sources on purpose:
// Dispatcher.RegisterWithOptions skips AddBuiltin when opts.PluginProxy is set,
// precisely so the plugin can register the same name in the CommandRegistry for
// ForwardToPlugin routing. The two entries describe one command, so a plain
// union shows it twice to every consumer.
//
// Pure so the merge can be tested without standing up a plugin server; the
// caller supplies the YANG-derived maps, any of which may be nil.
func buildCommandMeta(
	dispatcherCmds []*pluginserver.Command,
	pluginCmds []*pluginserver.RegisteredCommand,
	paramsByPath map[string][]commandParam,
	taskSupportByPath map[string]string,
	uiResourceByPath map[string]yangloader.UIResourceEntry,
) []commandMeta {
	// byName indexes into infos by the same lowercase key both sources store
	// their commands under (Dispatcher.commands and CommandRegistry.commands).
	infos := make([]commandMeta, 0, len(dispatcherCmds)+len(pluginCmds))
	byName := make(map[string]int, len(dispatcherCmds)+len(pluginCmds))

	// MCP tools/list and the REST and gRPC command lists are one-shot
	// surfaces, so a streaming command declared streaming-only is left out,
	// as the surface predicate answers.
	streamingOff := make(map[string]bool)
	for _, path := range streamingPathsOff(command.SurfaceMCP) {
		streamingOff[strings.ToLower(path)] = true
	}
	for _, cmd := range dispatcherCmds {
		listed, err := command.ListedOnDaemonSurfaces(command.CommandRegistration{
			Path: cmd.Name, Kind: command.KindBuiltin, Hidden: cmd.Hidden,
		})
		if err != nil {
			panic("BUG: buildCommandMeta: " + err.Error())
		}
		if !listed {
			continue
		}
		if streamingOff[strings.ToLower(cmd.Name)] {
			continue
		}
		info := commandMeta{
			Name:          cmd.Name,
			ShortHelp:     cmd.ShortHelp,
			Description:   cmd.Description,
			ReadOnly:      cmd.ReadOnly,
			Params:        anchoredParams(paramsByPath[cmd.Name], cmd.ArgDefs),
			TaskSupport:   taskSupportByPath[cmd.Name],
			TakesSelector: cmd.TakesInlineSelector(),
			ArgDefs:       slices.Clone(cmd.ArgDefs),
		}
		if ui, ok := lookupUIResource(cmd.Name, uiResourceByPath); ok {
			info.UIResource = &commandUIResource{
				Path:        ui.Path,
				Permissions: ui.Permissions,
				CSP:         ui.CSP,
			}
		}
		byName[strings.ToLower(cmd.Name)] = len(infos)
		infos = append(infos, info)
	}

	// A plugin-registered command carries a name, a summary and an explanation.
	// The dispatcher entry wins on every field it has, because it is a strict
	// superset: YANG help, read-only, params, task-support, ui-resource and
	// selector handling. What the plugin supplies that the dispatcher can lack
	// is either half of the help, when the YANG node declares neither. The
	// dispatcher reads both halves from pathToDesc and pathToHelp in
	// LoadBuiltins. Each half is filled on its own, so a command with a YANG
	// summary and a plugin explanation keeps both.
	for _, cmd := range pluginCmds {
		// A plugin sets Hidden to remove a command from the operator-facing
		// surfaces. This list is the only source for three of them, the MCP
		// tools/list result and the REST and gRPC command lists, so it asks the
		// surface predicate, as VisibleCommandEntries does for the trees, and a
		// hidden command reaches none of them.
		//
		// The skip is at the top of the loop, because the duplicate branch below
		// fills help text on a dispatcher entry. That entry keeps the command
		// visible.
		listed, err := command.ListedOnDaemonSurfaces(command.CommandRegistration{
			Path: cmd.Name, Kind: command.KindPlugin, Hidden: cmd.Hidden,
		})
		if err != nil {
			// A plugin registration always has a kind and every daemon surface
			// answers it alike, so only a defect in the predicate lands here.
			panic("BUG: buildCommandMeta: " + err.Error())
		}
		if !listed {
			continue
		}
		if i, dup := byName[strings.ToLower(cmd.Name)]; dup {
			if infos[i].ShortHelp == "" {
				infos[i].ShortHelp = cmd.ShortHelp
			}
			if infos[i].Description == "" {
				infos[i].Description = cmd.Description
			}
			continue
		}
		// A command only a plugin serves, an external plugin's own, takes from
		// the YANG what a builtin takes: the parameters of the rpc its node
		// points at with ze:rpc, its task support and its UI resource, and the
		// read-only answer the dispatcher's authorization gives its path. The
		// only difference is how it reaches the bus (owner ruling, spec
		// plugin-external-yang-at-startup AC-41). A path the YANG does not
		// declare finds nothing in the maps, so it is listed as before.
		info := commandMeta{
			Name:        cmd.Name,
			ShortHelp:   cmd.ShortHelp,
			Description: cmd.Description,
			ReadOnly:    pluginserver.IsReadOnlyPath(cmd.Name),
			Params:      anchoredParams(paramsByPath[cmd.Name], nil),
			TaskSupport: taskSupportByPath[cmd.Name],
		}
		if ui, ok := lookupUIResource(cmd.Name, uiResourceByPath); ok {
			info.UIResource = &commandUIResource{
				Path:        ui.Path,
				Permissions: ui.Permissions,
				CSP:         ui.CSP,
			}
		}
		byName[strings.ToLower(cmd.Name)] = len(infos)
		infos = append(infos, info)
	}

	// Both sources range over Go maps, so without this the order differs
	// between two calls describing identical state. Consumers cache and diff
	// this list (MCP tools/list is cacheable and wants a stable tool order),
	// and names are unique after the dedupe above, so name is a total order.
	slices.SortFunc(infos, func(a, b commandMeta) int {
		return strings.Compare(a.Name, b.Name)
	})

	return infos
}

// anchoredParams copies params with the Anchor each one carries in the
// dispatcher's own definitions, matched by name. The RPC input names the
// parameter and its type; where the dispatcher reads its value is a fact the
// command tree holds (command.ArgDef.Anchor), and a surface that BUILDS a
// command string, MCP, writes the value where the dispatcher binds it. A copy
// is made because paramsByPath is shared by every call.
func anchoredParams(params []commandParam, defs []command.ArgDef) []commandParam {
	if len(params) == 0 {
		return nil
	}
	anchored := make([]commandParam, len(params))
	copy(anchored, params)
	invocation := command.InvocationArgs(defs)
	for i := range anchored {
		for j := range defs {
			if defs[j].Name() != anchored[i].Name {
				continue
			}
			anchored[i].Anchor = invocation[j].Anchor
			anchored[i].Flag = invocation[j].Flag
			anchored[i].PositionalOnly = invocation[j].PositionalOnly
			break
		}
	}
	return anchored
}

// buildParamMeta reads every command path and alias from the YANG loader.
// Each path prefers its exact typed CLI leaves; an RPC-only path without CLI
// definitions retains its published RPC input. A schema whose rpc
// pointers cannot be published is an error: answering nil published every
// command with no input parameters, the resolvable ones included.
func buildParamMeta(schema *yangloader.Resolved) (map[string][]commandParam, error) {
	if schema == nil {
		return nil, errors.New("no YANG schema to read command parameters from")
	}

	// Build reverse map: CLI path -> wire method.
	wireToPaths := yangloader.WireMethodToPaths(schema)
	pathToWire := make(map[string]string)
	for wire, paths := range wireToPaths {
		for _, path := range paths {
			pathToWire[path] = wire
		}
	}

	// Each rpc a command node points at carries that node's wire method
	// (yangloader.PublishedRPCs), so the join is by method, and no module name
	// is rebuilt from it.
	pub, err := yangloader.PublishedRPCs(schema)
	if err != nil {
		return nil, fmt.Errorf("command parameters: %w; `ze schema` names the module to correct", err)
	}
	inputs := make(map[string][]yangloader.LeafMeta, len(pub.Commands))
	for _, rpc := range pub.Commands {
		inputs[rpc.WireMethod] = rpc.Input
	}

	// Where the dispatcher binds each value is a fact of the command tree
	// (command.ArgDef.Anchor and own-name path slots). Each alias gets its
	// own CLI definitions rather than the shortest alias's or RPC's names.
	// A builtin reattaches its original registration's placement in
	// buildCommandMeta; a plugin-only path retains the same tree's facts.
	defsByPath := yangloader.PathToArgDefs(schema)
	result := make(map[string][]commandParam)
	for path, wire := range pathToWire {
		if defs := defsByPath[path]; len(defs) > 0 {
			params := make([]commandParam, len(defs))
			for i := range defs {
				params[i] = commandParam{
					Name: defs[i].Name(), Type: defs[i].TypeName(),
					ShortHelp: defs[i].ShortHelp(), Description: defs[i].Description(),
					Required: defs[i].Mandatory(),
				}
			}
			result[path] = anchoredParams(params, defs)
			continue
		}
		input := inputs[wire]
		if len(input) == 0 {
			continue
		}
		params := make([]commandParam, len(input))
		for i, leaf := range input {
			params[i] = commandParam{
				Name:        leaf.Name,
				Type:        leaf.Type,
				ShortHelp:   leaf.ShortHelp,
				Description: leaf.Description,
				Required:    leaf.Mandatory,
			}
		}
		result[path] = anchoredParams(params, defsByPath[path])
	}

	return result, nil
}

// buildTaskSupportMap extracts ze:task-support values from the YANG loader.
func buildTaskSupportMap(schema *yangloader.Resolved) map[string]string {
	if schema == nil {
		return nil
	}
	return yangloader.PathToTaskSupport(schema)
}

// lookupUIResource checks if a command path or any of its parent paths has a
// ze:ui-resource annotation. Commands like "show bgp peer list" inherit the UI
// resource from the "peer" grouping container.
func lookupUIResource(cmdPath string, m map[string]yangloader.UIResourceEntry) (yangloader.UIResourceEntry, bool) {
	if m == nil {
		return yangloader.UIResourceEntry{}, false
	}
	if info, ok := m[cmdPath]; ok {
		return info, true
	}
	for {
		idx := strings.LastIndex(cmdPath, " ")
		if idx < 0 {
			break
		}
		cmdPath = cmdPath[:idx]
		if info, ok := m[cmdPath]; ok {
			return info, true
		}
	}
	return yangloader.UIResourceEntry{}, false
}
