// Design: docs/features/ai-first.md -- AI reference assembly (single source of truth)
//
// Package aihelp assembles the machine-readable "AI reference" for the running
// binary: CLI subcommands, daemon API RPCs (with dispatch keys), loaded plugins,
// address families, and config services. Every field is derived from the live
// registries and YANG schemas, so the reference always matches this binary.
//
// It is the single source of truth shared by two surfaces:
//   - the CLI: `ze help ai`, which answers this data (internal/plugins/help);
//     `ze help ai '|' json` prints it, and the Markdown page is its text drawing
//   - the MCP server: the `ze_reference` tool (internal/component/mcp)
//
// Every fact the Markdown page shows is a field here, so the page is drawn
// from the data alone and `| json` loses nothing the page shows.
package aihelp

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	cmdregistry "github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	_ "github.com/ze-software/ze/internal/component/hub/yang" // registers the owner of environment
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// CLICommand describes a top-level `ze <command>` subcommand. The json tags make
// it serve both the text renderer and Reference.Commands.
type CLICommand struct {
	Name      string `json:"name"`
	Mode      string `json:"mode"` // "offline"/"read-only", "daemon", or "setup"
	ShortHelp string `json:"short-help"`
	Subs      string `json:"subs,omitempty"`
}

// ServiceLeaf is one config leaf of a YANG environment service.
type ServiceLeaf struct {
	Name      string `json:"name"`
	Type      string `json:"type,omitempty"`
	Default   string `json:"default,omitempty"`
	ShortHelp string `json:"short-help,omitempty"`
}

// Service is a YANG "environment" container, e.g. web, mcp, looking-glass.
type Service struct {
	Name      string        `json:"name"`
	ShortHelp string        `json:"short-help,omitempty"`
	Leaves    []ServiceLeaf `json:"leaves,omitempty"`
	EnvVars   []string      `json:"env-vars,omitempty"` // registered ze.* env vars for this service
}

// Reference is the machine-readable AI reference: the answer of `ze help ai`
// and of the MCP ze_reference tool. Build fills every field, an empty list
// included, so the whole reference writes every key on every binary: a binary
// whose plugins handle no family answers `"families": []`, never a missing
// key a client reads as a different shape. `ze help ai <section>` answers a
// reference narrowed to the fields its sections draw and leaves the others
// nil, and omitzero writes no key for a nil field (narrowReference,
// internal/plugins/help).
type Reference struct {
	Commands      []CLICommand      `json:"commands,omitzero"`
	RPCs          []RPC             `json:"rpcs,omitzero"`
	Notifications []Notification    `json:"notifications,omitzero"`
	DispatchKeys  map[string]string `json:"dispatch-keys,omitzero"`
	Plugins       []Plugin          `json:"plugins,omitzero"`
	// Families are the address families the plugins handle.
	Families []string `json:"families,omitzero"`
	// BuiltinFamilies are the families the engine registers that no plugin
	// handles.
	BuiltinFamilies []string  `json:"builtin-families,omitzero"`
	Services        []Service `json:"services,omitzero"`
}

// RPC is one daemon API endpoint (wire method) with its two declared help
// texts: the one-line summary, and the long explanation where one was written.
// The keys match the pair `ze help command '|' json` carries for a command.
// Input and Output list the rpc's leaves, each with the same pair.
//
// Modeled says a YANG rpc declares the method, so its texts and leaves come
// from the schema; Builtin says the engine serves it with a builtin handler.
// An rpc can be both, and one that is only builtin carries no text. ReadOnly
// says its dispatch key is a path an operator holding read-only access runs.
type RPC struct {
	WireMethod  string `json:"wire-method"`
	ShortHelp   string `json:"short-help,omitempty"`
	Description string `json:"description,omitempty"`
	Input       []Leaf `json:"input,omitempty"`
	Output      []Leaf `json:"output,omitempty"`
	Modeled     bool   `json:"modeled,omitempty"`
	Builtin     bool   `json:"builtin,omitempty"`
	ReadOnly    bool   `json:"read-only,omitempty"`
}

// Leaf is one rpc input, rpc output or notification leaf with its two
// declared texts. Neither is derived from the other, and an undeclared text
// writes no key.
type Leaf struct {
	Name        string `json:"name"`
	Type        string `json:"type,omitempty"`
	Mandatory   bool   `json:"mandatory,omitempty"`
	ShortHelp   string `json:"short-help,omitempty"`
	Description string `json:"description,omitempty"`
}

// Notification is one daemon event (wire method) with its summary and the
// leaves its body carries.
type Notification struct {
	WireMethod string `json:"wire-method"`
	ShortHelp  string `json:"short-help,omitempty"`
	Leaves     []Leaf `json:"leaves,omitempty"`
}

// leavesOf converts the schema registry's leaf metadata to the published
// shape, keeping both texts.
func leavesOf(metas []yang.LeafMeta) []Leaf {
	if len(metas) == 0 {
		return nil
	}
	leaves := make([]Leaf, 0, len(metas))
	for _, meta := range metas {
		leaves = append(leaves, Leaf{
			Name:        meta.Name,
			Type:        meta.Type,
			Mandatory:   meta.Mandatory,
			ShortHelp:   meta.ShortHelp,
			Description: meta.Description,
		})
	}
	return leaves
}

// Plugin is one loaded plugin with the RFCs it implements and the address
// families it handles.
type Plugin struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	RFCs        []string `json:"rfcs,omitempty"`
	Families    []string `json:"families,omitempty"`
}

// CLISubcommands returns the CLI subcommand tree.
//
// Two dynamic sources, no static list:
//  1. YANG verb tree (show, set, del, update, route-refresh, ...).
//     These are the daemon-side dispatch verbs.
//  2. cmdregistry.ListRoot(): top-level `ze <name>` subcommands registered at
//     startup from cmd/ze/main.go.
//
// Verb commands that also appear as root commands (duplicates) are
// de-duplicated: the root-command metadata wins because it carries a richer
// description and sub-path hint.
//
// A YANG loader failure, such as a misspelled extension, is returned: without
// the verb tree the list would silently lose every YANG verb.
func CLISubcommands() ([]CLICommand, error) {
	seen := map[string]bool{}
	var cmds []CLICommand

	schema, err := yang.DefaultLoader()
	if err != nil {
		return nil, fmt.Errorf("YANG schema: %w", err)
	}
	if yangTree := yang.BuildCommandTree(schema); yangTree != nil {
		for _, name := range sortedChildren(yangTree) {
			child := yangTree.Children[name]
			desc := child.ShortHelp
			if desc == "" {
				var tb textbuf.Buffer
				desc = tb.Str(name).Str(" commands").String()
			}
			// The same predicate authorization uses, so the mode this
			// reference publishes and the section a command lands in cannot
			// disagree. Reading the verb registry alone answered "daemon" for
			// the resolve, help, system, plugin and rib roots, which an
			// operator holding read-only access can run.
			mode := "daemon"
			if plugindispatch.IsReadOnlyPath(name) {
				mode = "read-only"
			}
			var tb textbuf.Buffer
			cmds = append(cmds, CLICommand{
				Name:      name,
				Mode:      mode,
				ShortHelp: desc,
				Subs:      tb.Str("ze ").Str(name).Str(" help").String(),
			})
			seen[name] = true
		}
	}

	for _, rc := range cmdregistry.ListRoot() {
		if seen[rc.Name] {
			continue // YANG verb already covered the slot
		}
		cmds = append(cmds, CLICommand{
			Name:      rc.Name,
			Mode:      rc.Meta.Mode,
			ShortHelp: rc.Meta.ShortHelp,
			Subs:      rc.Meta.ResolveSubs(),
		})
	}

	return cmds, nil
}

// sortedChildren returns sorted child names of a command node.
func sortedChildren(node *command.Node) []string {
	names := make([]string, 0, len(node.Children))
	for name := range node.Children {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// SchemaRegistry builds a schema registry with YANG RPC metadata.
//
// A loader error or a ze:rpc pointer the schema cannot honor is returned:
// the registry would otherwise publish no documented RPC, and `ze help ai`
// and the MCP ze_reference tool would answer with a shorter list and no
// reason.
func SchemaRegistry() (*stage1.SchemaRegistry, error) {
	loader, err := loadSchema()
	if err != nil {
		return nil, err
	}
	return schemaRegistryFrom(loader)
}

// schemaRegistryFrom registers the rpcs the loader publishes. Each rpc is
// published under the method of the command node that points at it; the
// plugin IPC protocol is not an operator method and stays out.
func schemaRegistryFrom(resolved *yang.Resolved) (*stage1.SchemaRegistry, error) {
	pub, err := yang.PublishedRPCs(resolved)
	if err != nil {
		return nil, fmt.Errorf("YANG rpc publication: %w", err)
	}
	schemaReg := stage1.NewSchemaRegistry()
	if err := schemaReg.RegisterRPCs(pub.Commands); err != nil {
		return nil, fmt.Errorf("YANG rpc registration: %w", err)
	}
	return schemaReg, nil
}

// loadSchema uses the process's checked module set.
func loadSchema() (*yang.Resolved, error) {
	schema, err := yang.DefaultLoader()
	if err != nil {
		return nil, fmt.Errorf("YANG schema: %w", err)
	}
	return schema, nil
}

// Services lists the environment containers in the resolved hub schema,
// including services and API transports added by other modules.
func Services() ([]Service, error) {
	schema, err := loadSchema()
	if err != nil {
		return nil, err
	}

	hub := schema.ModuleRoot("ze-hub-conf")
	if !hub.Valid() {
		return nil, errors.New("YANG reference: ze-hub-conf is missing")
	}
	environment := hub.Child("environment").Node()
	if environment == nil {
		return nil, errors.New("YANG reference: ze-hub-conf is missing its environment container")
	}

	envKeys := make([]string, 0, len(env.Entries()))
	for _, e := range env.Entries() {
		envKeys = append(envKeys, e.Key)
	}

	var services []Service
	for _, node := range schemaChildrenByName(environment) {
		if node.Kind != model.NodeContainer && node.Kind != model.NodeList {
			continue
		}
		svc := Service{
			Name:      node.Name,
			ShortHelp: yang.GetHelpExtension(node.Extensions),
			EnvVars:   serviceEnvVars(node.Name, envKeys),
		}

		for _, child := range schemaChildrenByName(node) {
			leaf := ServiceLeaf{
				Name:      child.Name,
				ShortHelp: yang.GetHelpExtension(child.Extensions),
			}
			if child.Type != nil {
				leaf.Type = child.Type.Name
			}
			if len(child.Defaults) > 0 {
				leaf.Default = child.Defaults[0]
			}
			svc.Leaves = append(svc.Leaves, leaf)
		}

		services = append(services, svc)
	}

	return services, nil
}

func schemaChildrenByName(node *model.Node) []*model.Node {
	children := slices.Clone(node.Children)
	slices.SortFunc(children, func(left, right *model.Node) int {
		return strings.Compare(left.Name, right.Name)
	})
	return children
}

// serviceEnvVars returns, sorted, the env var keys in one service's own group:
// "ze.web.listen" is in group "web", and "ze.log" in group "log". A service
// with no group of its own has none. Matching by leaf name instead (enabled,
// interval) attributed another group's keys to it: bmp listed gnmi's and ntp
// listed ze.metrics.interval, and a tie between groups fell to map order.
func serviceEnvVars(service string, keys []string) []string {
	var vars []string
	for _, key := range keys {
		parts := strings.SplitN(key, ".", 3) //nolint:mnd // ze.<group>.<leaf>
		if len(parts) < 2 {                  //nolint:mnd // ze.<group>
			continue
		}
		if parts[1] == service {
			vars = append(vars, key)
		}
	}
	slices.Sort(vars)
	return vars
}

// Build assembles the full machine-readable reference from the live registries
// and YANG schemas: the answer of `ze help ai` and of the MCP ze_reference tool.
// A YANG loader failure or a broken ze:rpc pointer is returned with its
// cause: the reference would otherwise publish no YANG verb, no documented
// RPC, no service, and an empty dispatch-key map.
func Build() (Reference, error) {
	commands, err := CLISubcommands()
	if err != nil {
		return Reference{}, err
	}
	ref := Reference{Commands: commands}

	schema, err := yang.DefaultLoader()
	if err != nil {
		return Reference{}, fmt.Errorf("YANG schema: %w", err)
	}
	// The dispatch keys come first: an rpc's read-only mark is its key's.
	ref.DispatchKeys = yang.WireMethodToPath(schema)
	if ref.DispatchKeys == nil {
		ref.DispatchKeys = map[string]string{}
	}

	schemaReg, err := SchemaRegistry()
	if err != nil {
		return Reference{}, err
	}
	builtins := plugindispatch.AllBuiltinRPCs()
	served := make(map[string]bool, len(builtins))
	for _, brpc := range builtins {
		served[brpc.WireMethod] = true
	}
	for _, rpc := range schemaReg.ListRPCs("") {
		ref.RPCs = append(ref.RPCs, RPC{
			WireMethod:  rpc.WireMethod,
			ShortHelp:   rpc.ShortHelp,
			Description: rpc.Description,
			Input:       leavesOf(rpc.Input),
			Output:      leavesOf(rpc.Output),
			Modeled:     true,
			Builtin:     served[rpc.WireMethod],
			ReadOnly:    readOnlyKey(ref.DispatchKeys[rpc.WireMethod]),
		})
	}
	for _, notif := range schemaReg.ListNotifications("") {
		ref.Notifications = append(ref.Notifications, Notification{
			WireMethod: notif.WireMethod,
			ShortHelp:  notif.ShortHelp,
			Leaves:     leavesOf(notif.Leaves),
		})
	}
	// A builtin RPC that YANG documents is already published with its help
	// text; only an undocumented builtin earns a bare row, which the Markdown
	// page lists after the documented ones (drawAPICommands, internal/plugins/help).
	documented := make(map[string]bool, len(ref.RPCs))
	for _, rpc := range ref.RPCs {
		documented[rpc.WireMethod] = true
	}
	for _, brpc := range builtins {
		if documented[brpc.WireMethod] {
			continue
		}
		ref.RPCs = append(ref.RPCs, RPC{
			WireMethod: brpc.WireMethod,
			Builtin:    true,
			ReadOnly:   readOnlyKey(ref.DispatchKeys[brpc.WireMethod]),
		})
	}
	// The schema registry holds RPCs and notifications in maps, so both are
	// ordered here: two runs of the same binary print the same reference.
	slices.SortFunc(ref.RPCs, func(a, b RPC) int { return strings.Compare(a.WireMethod, b.WireMethod) })
	slices.SortFunc(ref.Notifications, func(a, b Notification) int {
		return strings.Compare(a.WireMethod, b.WireMethod)
	})

	seen := make(map[string]bool)
	for _, r := range registry.All() {
		ref.Plugins = append(ref.Plugins, Plugin{
			Name: r.Name, Description: r.Description, RFCs: r.RFCs, Families: r.Families,
		})
		for _, f := range r.Families {
			if !seen[f] {
				seen[f] = true
				ref.Families = append(ref.Families, f)
			}
		}
	}
	slices.Sort(ref.Families)
	for _, name := range family.RegisteredFamilyNames() {
		if !seen[name] {
			ref.BuiltinFamilies = append(ref.BuiltinFamilies, name)
		}
	}
	slices.Sort(ref.BuiltinFamilies)

	services, err := Services()
	if err != nil {
		return Reference{}, err
	}
	ref.Services = services

	// Every key is written, an empty list included (Reference): a field this
	// binary found nothing for is an empty list, never nil.
	ref.Commands = orEmpty(ref.Commands)
	ref.RPCs = orEmpty(ref.RPCs)
	ref.Notifications = orEmpty(ref.Notifications)
	ref.Plugins = orEmpty(ref.Plugins)
	ref.Families = orEmpty(ref.Families)
	ref.BuiltinFamilies = orEmpty(ref.BuiltinFamilies)
	ref.Services = orEmpty(ref.Services)
	return ref, nil
}

// orEmpty answers list, or an empty list when list is nil, so omitzero writes
// its key as `[]`.
func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// readOnlyKey reports whether an operator holding read-only access runs the
// command at dispatch key path. A method with no key has no path to run, so
// it is not read-only. The predicate is the one authorization uses
// (pluginserver.IsReadOnlyPath), as CLISubcommands' mode is.
func readOnlyKey(path string) bool {
	if path == "" {
		return false
	}
	return plugindispatch.IsReadOnlyPath(path)
}
