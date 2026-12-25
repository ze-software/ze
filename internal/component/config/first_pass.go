// Design: docs/architecture/config/syntax.md — the first pass over a config
// Related: loader.go — the full load, whose extractors the first pass calls
// Related: parser.go — Parser.SkipUnknownRoots, the brace form's skip
// Related: setparser.go — SetParser.SkipUnknownRoots, the set form's skip
// Related: yang_schema.go — PluginOnlySchema, the schema of the first pass

package config

import (
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// FirstPassResult holds the inputs Ze can read before the full config can be
// parsed. FirstPass builds it.
type FirstPassResult struct {
	// External holds each declared endpoint that runs as another program: an
	// `external` block with a `run` string, or a command line named with
	// --plugin. A compiled-in plugin is absent: its module is already
	// registered. An inactive entry is absent too.
	External []plugin.PluginConfig
	// Hub is the listener a forked plugin connects back to, from `bus hub`.
	// The zero value means the config declares none.
	Hub plugin.HubConfig
	// Environment holds the values of the `environment` block, as
	// ExtractEnvironment answers them; nil when the config holds no block.
	// FirstPass applies none of them to the running process.
	Environment map[string]map[string]string
	// SystemLog holds the extracted `system { log { ... } }` settings from
	// the first-pass subtree so early forked plugins receive matching log env.
	SystemLog slogutil.SystemLogConfig
	// ConfigDir is the directory the plugins' work directory resolves
	// against, the one LoadConfigResult.ConfigDir answers for the same path.
	ConfigDir   string
	earlyConfig *Tree
}

// EarlyConfig returns the pruned first-pass tree. Callers MUST treat it as
// read-only and use it only for first-pass consumers. It can hold secrets and
// MUST NOT be serialized, saved, diffed or given to plugins as their config.
func (r *FirstPassResult) EarlyConfig() *Tree {
	return r.earlyConfig
}

// FirstPass reads the boot inputs of a config and the plugins cliPlugins name
// before any protocol starts. It is
// the first step of the load order, and the only one that can run while the
// modules of the external plugins are unknown.
//
// input is parsed by the same Parser or SetParser as the full load, over
// PluginOnlySchema, in SkipUnknownRoots mode. Roots and siblings outside the
// selected paths are skipped whole. Each selected subtree is parsed strictly,
// so a refusal there is the refusal the full load gives. It resolves no YANG
// module of its own, and a config that declares no external plugin answers an
// empty External.
//
// A daemon that boots MUST, before it parses the full config (LoadConfig,
// ReadConfig):
//
//   - obtain the Stage 1 declaration of every plugin in External by running
//     it, join the modules they declare to the compiled-in set and publish
//     the joined set. With an empty External there is nothing to run, join or
//     publish, and the caller MUST go straight to the full parse;
//   - keep the outcome of a plugin that did not declare, with its reason, so
//     the refusal of a root still unknown at the full parse can name it.
//
// A command with no daemon MUST run a plugin of External in declare mode only,
// never its run loop (docs/architecture/plugin/plugin-system.md, "Design
// decisions"), and parses against what each one declared.
//
// The caller MUST NOT take External for the plugins the daemon runs. The full
// load answers that list (LoadConfigResult.Plugins): it adds the compiled-in
// plugins, the plugins a section declares inline and their dependencies, none
// of which the first pass can see. A plugin declared inline under a root the
// first pass skips is not in External.
//
// The caller MUST NOT publish Environment as the config's environment: the
// validators have not judged this config, and LoadConfig publishes the block
// once they have. It is here for what a plugin needs to be forked.
//
// The daemon calls it first at boot (cmd/ze/hub runYANGConfig, then
// joinDeclaredPlugins for the run, the join and the publish), and the start
// path uses it where it needs the `plugin` block before boot (cmd/ze
// judgeConfigBeforeBoot, extractManagedClientConfig). The commands that parse
// a config with no daemon call it through SchemaWithDeclaredPlugins
// (declared_schemas.go), which runs each plugin of External in declare mode.
func FirstPass(input, configPath string, cliPlugins []string) (*FirstPassResult, error) {
	schema, err := PluginOnlySchema()
	if err != nil {
		return nil, fmt.Errorf("YANG schema: %w", err)
	}

	tree, err := parseFirstPass(schema, input)
	if err != nil {
		return nil, &parseConfigError{cause: err}
	}
	// As in the full load, an inactive declaration cannot take effect.
	PruneInactive(tree, schema)

	declared, err := ExtractPluginsFromTree(tree)
	if err != nil {
		return nil, err
	}
	declared, err = MergeCliPlugins(declared, cliPlugins)
	if err != nil {
		return nil, fmt.Errorf("resolve plugins: %w", err)
	}

	hub, err := ExtractHubConfig(tree)
	if err != nil {
		return nil, err
	}
	configDir, err := configDirOf(configPath)
	if err != nil {
		return nil, err
	}

	external := make([]plugin.PluginConfig, 0, len(declared))
	for _, candidate := range declared {
		if candidate.RunsExternalProgram() {
			external = append(external, candidate)
		}
	}

	return &FirstPassResult{
		External:    external,
		Hub:         hub,
		Environment: ExtractEnvironment(tree),
		SystemLog:   ExtractSystemLogConfig(tree),
		ConfigDir:   configDir,
		earlyConfig: tree,
	}, nil
}

// ReadFirstPassSubtree reads one compiled ze:first-pass path independently of
// other selected paths. Each part is one config keyword. It parses strictly
// inside the selected subtree and prunes inactive statements. Its partial tree
// retains the original root and ancestors and MUST be treated as read-only.
func ReadFirstPassSubtree(input string, path ...string) (*Tree, error) {
	resolved, err := yang.DefaultLoader()
	if err != nil {
		return nil, fmt.Errorf("resolve YANG modules: %w", err)
	}
	selected := JoinPath(path...)
	if !slices.Contains(resolved.FirstPassPaths(), selected) {
		return nil, fmt.Errorf("%q is not a compiled first-pass path", selected)
	}
	schema, err := firstPassSchemaOf(resolved, []string{selected})
	if err != nil {
		return nil, fmt.Errorf("YANG schema: %w", err)
	}
	if schema.LookupTokenPath(path) == nil {
		return nil, fmt.Errorf("first-pass path %q is unavailable in this build", selected)
	}
	tree, err := parseFirstPass(schema, input)
	if err != nil {
		return nil, &parseConfigError{cause: err}
	}
	PruneInactive(tree, schema)
	return tree, nil
}

// parseFirstPass parses input over schema in the form DetectFormat finds,
// each parser skipping statements outside the selected subtrees.
func parseFirstPass(schema *Schema, input string) (*Tree, error) {
	switch DetectFormat(input) {
	case FormatHierarchical:
		parser := NewParser(schema)
		parser.SkipUnknownRoots()
		return parser.Parse(input)
	case FormatSet:
		parser := NewSetParser(schema)
		parser.SkipUnknownRoots()
		return parser.Parse(input)
	case FormatSetMeta:
		parser := NewSetParser(schema)
		parser.SkipUnknownRoots()
		tree, _, err := parser.ParseWithMeta(input)
		return tree, err
	}
	panic("BUG: invalid detected config format")
}
