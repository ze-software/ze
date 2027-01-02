// Design: docs/architecture/config/syntax.md — config dump command
// Overview: main.go — dispatch and exit codes

package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/infra"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func cmdDump(args []string) int {
	fs := flag.NewFlagSet("config dump", flag.ExitOnError)
	stripPrivate := fs.Bool("strip-private", false, "replace sensitive values with /* SECRET-DATA */")
	user := fs.String("user", "", "account that asks the running ze about a config that declares an external plugin")
	fs.Usage = func() {
		p := helpfmt.Page{
			Command:   "ze config dump",
			ShortHelp: "Dump parsed configuration in human-readable form",
			Usage:     []string{"ze config dump [options] <config>"},
			Sections: []helpfmt.HelpSection{
				{Title: helpSectionOptions, Entries: []helpfmt.HelpEntry{
					{Name: "--strip-private", Desc: "Replace sensitive values with /* SECRET-DATA */"},
					accountOptionHelp(),
				}},
			},
		}
		p.WriteErr()
		fmt.Fprintf(os.Stderr, "\nSensitive values (passwords, keys) are displayed as $9$-encoded by default.\n")
		fmt.Fprintf(os.Stderr, "Use --strip-private to replace them with /* SECRET-DATA */ for sharing.\n")
		fmt.Fprintf(os.Stderr, "Use - to read from stdin.\n")
	}

	if err := fs.Parse(args); err != nil {
		return 1
	}

	if fs.NArg() < 1 {
		fmt.Fprintf(os.Stderr, "error: missing config file (use - for stdin)\n")
		fs.Usage()
		return 1
	}

	configPath := fs.Arg(0)

	var diag textbuf.Buffer
	res, code := dumpAsking(configPath, configPath, *stripPrivate, command.RouteLocal, *user, routeAsk, &diag)
	diag.StdErr() //nolint:errcheck // CLI diagnostic
	if code != 0 {
		return code
	}

	if err := printConfig(res.bgpTree, res.declaredPlugins(), res.sensitiveKeys, res.mode); err != nil {
		opErr, isOperErr := errors.AsType[*opererr.Error](err)
		if !isOperErr {
			opErr = opererr.Wrap(err,
				"failed to render configuration dump",
				"no configuration dump was produced",
				"ze config dump --strip-private")
		}
		fmt.Fprintln(os.Stderr, "error:", opErr.Error())
		return 1
	}
	return 0
}

// dumpEncodeSecret encodes a sensitive leaf with JunOS-compatible $9$ encoding.
// Tests replace it to inject encoding failures.
var dumpEncodeSecret = secret.Encode

// dumpPlugin is one external plugin declaration as printConfig prints it. A
// leaf the declaration does not hold is not printed.
type dumpPlugin struct {
	name       string
	run        string
	hasRun     bool
	encoder    string
	hasEncoder bool
}

// maskMapValues recursively replaces sensitive values in a map. A value already
// equal to SecretDataPlaceholder (e.g. a ze:bcrypt leaf masked by MaskBcrypt) is
// left as-is, never re-encoded as $9$.
func maskMapValues(m map[string]any, sensitiveKeys map[string]bool, mode config.DisplayMode) error {
	if mode == config.DisplayPlain {
		return nil
	}
	for k, v := range m {
		switch val := v.(type) {
		case map[string]any:
			if err := maskMapValues(val, sensitiveKeys, mode); err != nil {
				return err
			}
		case string:
			if sensitiveKeys[k] && val != config.SecretDataPlaceholder {
				masked, err := maskValue(val, mode)
				if err != nil {
					return err
				}
				m[k] = masked
			}
		}
	}
	return nil
}

// maskValue applies the display mode to a sensitive value.
func maskValue(v string, mode config.DisplayMode) (string, error) {
	switch mode {
	case config.DisplayStrip:
		return config.SecretDataPlaceholder, nil
	case config.DisplayEncode:
		encoded, err := dumpEncodeSecret(v)
		if err != nil {
			return config.SecretDataPlaceholder, opererr.Wrap(err,
				"failed to encode sensitive value in configuration dump",
				"no configuration dump was produced because a sensitive value could not be $9$-encoded",
				"ze config dump --strip-private")
		}
		return encoded, nil
	case config.DisplayPlain:
		return v, nil
	default:
		panic("BUG: unknown config dump display mode")
	}
}

func printConfig(bgpTree map[string]any, plugins []dumpPlugin, sensitiveKeys map[string]bool, mode config.DisplayMode) error {
	// Global BGP settings.
	if v, ok := bgpTree["router-id"]; ok {
		fmt.Printf("router-id: %s\n", v)
	}
	if localMap, ok := bgpTree["local"].(map[string]any); ok {
		if v, ok := localMap["as"]; ok {
			fmt.Printf("local-as: %s\n", v)
		}
	}
	if v, ok := bgpTree["listen"]; ok {
		fmt.Printf("listen: %s\n", v)
	}
	fmt.Println()

	// Peers from resolved tree.
	peers, _ := bgpTree["peer"].(map[string]any)
	for addr, v := range peers {
		peer, ok := v.(map[string]any)
		if !ok {
			continue
		}
		fmt.Printf("peer %s:\n", addr)
		if err := printTreeMap(peer, "  ", sensitiveKeys, mode); err != nil {
			return err
		}
		fmt.Println()
	}

	// The external plugin declarations (dumpResult.declaredPlugins).
	if len(plugins) == 0 {
		return nil
	}
	var list textbuf.Buffer
	list.Str("plugins:\n")
	for _, plugin := range plugins {
		list.Str("  - name: ").Str(plugin.name).Byte('\n')
		if plugin.hasRun {
			list.Str("    run: ").Str(plugin.run).Byte('\n')
		}
		if plugin.hasEncoder {
			list.Str("    encoder: ").Str(plugin.encoder).Byte('\n')
		}
	}
	list.StdOut() //nolint:errcheck // CLI output, nothing to report a stdout failure to
	return nil
}

// printTreeMap prints a map[string]any tree in a readable key-value format.
func printTreeMap(m map[string]any, indent string, sensitiveKeys map[string]bool, mode config.DisplayMode) error {
	for k, v := range m {
		switch val := v.(type) {
		case map[string]any:
			fmt.Printf("%s%s:\n", indent, k)
			if err := printTreeMap(val, indent+"  ", sensitiveKeys, mode); err != nil {
				return err
			}
		default:
			display := fmt.Sprintf("%v", val)
			if sensitiveKeys[k] {
				var err error
				display, err = maskValue(display, mode)
				if err != nil {
					return err
				}
			}
			fmt.Printf("%s%s: %s\n", indent, k, display)
		}
	}
	return nil
}

// dumpResult is everything the two callers of dumpAsking need from one dump:
// the resolved map `show config dump` answers with, and the pieces printConfig
// renders for a reader.
//
// tree is the parsed config of a dump made in this process. A dump the running
// ze made holds none, and holds the plugin declarations of its document in
// plugins instead (dumpResult.declaredPlugins reads whichever is there).
type dumpResult struct {
	dumpMap       map[string]any
	bgpTree       map[string]any
	tree          *config.Tree
	plugins       []dumpPlugin
	sensitiveKeys map[string]bool
	mode          config.DisplayMode
}

// declaredPlugins answers the external plugin declarations of a dump: from
// the parsed tree of a dump made in this process, in the order the config
// declares them, and the ones dumpAsking read from the daemon's document
// otherwise.
func (r dumpResult) declaredPlugins() []dumpPlugin {
	if r.tree == nil {
		return r.plugins
	}
	container := r.tree.GetContainer(keyBusRoot)
	if container == nil {
		return nil
	}
	entries := container.GetListOrdered(keyBusEndpoint)
	plugins := make([]dumpPlugin, 0, len(entries))
	for _, entry := range entries {
		ext := entry.Value.GetContainer(keyPluginExternal)
		if ext == nil {
			continue
		}
		plugin := dumpPlugin{name: entry.Key}
		plugin.run, plugin.hasRun = ext.Get(keyPluginRun)
		plugin.encoder, plugin.hasEncoder = entry.Value.Get(keyPluginEncoding)
		plugins = append(plugins, plugin)
	}
	return plugins
}

// resolveDumpBytes is the file and supplied-content routes' shared producer.
// It parses and masks bytes without reading or publishing configuration.
//
// It is the payload half of cmdDump, so `show config dump` answers with DATA
// and the two spellings cannot drift (dumpAsking reads the file and calls it).
// It writes nothing itself. The parse warnings of a config it still resolved
// go into diag, whole lines, and each caller prints diag where its route puts
// diagnostics: a data handler runs on routes that are not the operator's
// terminal.
//
// path is the file data was read from, as the caller named it, and "" for
// supplied content. With no daemon, the program of an external plugin the
// config declares runs in the directory of that file.
func resolveDumpBytes(path string, data []byte, stripPrivate bool, diag *textbuf.Buffer) (dumpResult, *opererr.Error) {
	schema, declared, err := config.SchemaWithDeclaredPlugins(config.ConfigSource{Text: string(data), Path: path})
	if err != nil {
		if op, isOperErr := errors.AsType[*opererr.Error](err); isOperErr {
			return dumpResult{}, op
		}
		return dumpResult{}, opererr.Wrap(err, "The configuration schema could not be loaded.",
			"The configuration could not be interpreted; no dump was produced.",
			"ze show doctor")
	}
	p := config.NewParser(schema)
	tree, err := p.Parse(string(data))
	if err != nil {
		if refusal := declaredParseExplanation(declared, err); refusal != nil {
			return dumpResult{}, refusal
		}
		return dumpResult{}, opererr.Wrap(err, "Error parsing config",
			"The supplied configuration could not be parsed; no configuration dump was produced.",
			"ze config validate -")
	}

	if warnings := p.Warnings(); len(warnings) > 0 {
		diag.Str("Warnings:\n")
		for _, w := range warnings {
			diag.Str("  ").Str(w).Byte('\n')
		}
		diag.Byte('\n')
	}

	// Resolve the bgp{} section through the always-on seam. A config with no
	// bgp{} block resolves to an empty tree on every build, and the dump
	// proceeds from the parsed tree alone. On a binary built without the BGP
	// engine (//go:build ze_bgp) one WITH a bgp{} block is an error rather than
	// a silently BGP-less dump (the seam fails closed).
	bgpTree, err := infra.ResolveBGPTree(tree)
	if err != nil {
		return dumpResult{}, opererr.Wrap(err, "Error resolving config",
			"The supplied configuration could not be resolved; no configuration dump was produced.",
			"ze config validate -")
	}

	mode := config.DisplayEncode
	if stripPrivate {
		mode = config.DisplayStrip
	}
	sensitiveKeys := config.SensitiveKeys(schema)

	// Mask ze:bcrypt leaves with the placeholder BEFORE dumping. Bcrypt is
	// one-way, so it is always the strip placeholder, never $9$ (reversible; the
	// parser also refuses $9$ on a bcrypt leaf). MaskBcrypt clones, so the on-disk
	// config is untouched. The sensitive/$9$ masking below skips a value that is
	// already the placeholder, so a bcrypt leaf whose name also happens to be
	// ze:sensitive in another module is not re-encoded as $9$. The secrets inside
	// a template follow mode in this same step: the masking below reads names of
	// leaves, and a template holds text.
	tree = config.MaskBcrypt(tree, schema, mode)

	dumpMap := tree.ToMap()
	// A dump states what the config holds, so a config with no bgp{} block
	// shows none.
	if tree.GetContainer(keyBGP) != nil {
		dumpMap[keyBGP] = bgpTree
	}
	if err := maskMapValues(dumpMap, sensitiveKeys, mode); err != nil {
		if refusal, ok := errors.AsType[*opererr.Error](err); ok {
			return dumpResult{}, refusal
		}
		return dumpResult{}, opererr.Wrap(err, "The configuration secrets could not be masked.",
			"No dump was produced because it could expose credentials.", "ze show doctor")
	}
	return dumpResult{
		dumpMap:       dumpMap,
		bgpTree:       bgpTree,
		tree:          tree,
		sensitiveKeys: sensitiveKeys,
		mode:          mode,
	}, nil
}
