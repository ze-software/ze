// Design: docs/architecture/system-architecture.md -- ze core dispatch and commands
//
// Ze personality: YANG verbs, config file dispatch, global flags, root commands.
// Included only in ze_core builds (ze, ze-appliance).

//go:build ze_core

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/cmd/ze/hub"
	"github.com/ze-software/ze/cmd/ze/internal/cmdutil"
	"github.com/ze-software/ze/cmd/ze/internal/helpfmt"
	"github.com/ze-software/ze/cmd/ze/internal/suggest"
	cli "github.com/ze-software/ze/internal/component/cli/client"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/component/config"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	zeversion "github.com/ze-software/ze/internal/core/version"

	_ "github.com/ze-software/ze/internal/component/plugin/all"

	// Every package below is one the generated composition root CANNOT name, and
	// each states why. `./le plugin imports check` finds a command owner that no
	// blank import reaches, so a package added here without one of these reasons
	// belongs in all.go instead.
	//
	// Routing-protocol CLI registration is gated per protocol in this same
	// dispatch composition root; see dispatch_isis.go / dispatch_ospf.go
	// (//go:build ze_core && ze_<proto>). With a protocol's tag off, its CLI
	// imports drop from BOTH this root and the generated all.go, so the package
	// unlinks.

	// config/yang/cli blank-imports plugin/all itself (tree.go), to reach every
	// registered schema. The composition root naming it back is a cycle.
	_ "github.com/ze-software/ze/internal/component/config/yang/cli"

	// completion reaches plugin/all one hop away, through cli/client, and cycles
	// for the same reason.
	_ "github.com/ze-software/ze/internal/plugins/completion"

	// help (help command, help ai) reaches plugin/all through cli/client too.
	_ "github.com/ze-software/ze/internal/plugins/help"

	// traffic/cli and firewall/cli each own a ROOT whose name internal/test/cli
	// also registers, for the ze-test suite of that name. ze-test imports
	// plugin/all, so a generated import would put two roots of one name in that
	// binary and MustRegisterRootHandler panics on the duplicate at init.
	_ "github.com/ze-software/ze/internal/component/firewall/cli"
	_ "github.com/ze-software/ze/internal/component/traffic/cli"

	// aaa/all is a SECOND composition root, hand-maintained beside the generated
	// one. It registers AAA backends rather than a command, so no discovery kind
	// reaches it.
	_ "github.com/ze-software/ze/internal/component/aaa/all"
)

var (
	errAuthRejected           = errors.New("auth rejected")
	errHubReturnedEmptyConfig = errors.New("hub returned empty config")
)

// cmdHelp is the root "help" command name, used both when normalizing the
// -h/--help flags to the help verb and when registering the handler.
const (
	cmdHelp     = "help"
	flagColor   = "--color"
	flagNoColor = "--no-color"
)

var (
	_ = env.MustRegister(env.EnvEntry{Key: "ze.managed.server", Type: typeNameString, Description: "Override hub address (host:port) for managed mode"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.managed.name", Type: typeNameString, Description: "Override client name for managed mode"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.managed.token", Type: typeNameString, Description: "Override auth token for managed mode"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.managed.connect.timeout", Type: "duration", Default: "5s", Description: "Time allowed to reach the managed hub on each connection: the dial and the TLS handshake, and at first boot the authentication too. The configuration fetch has its own 30s bound"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.managed.tls.insecure", Type: "bool", Default: "false", Description: "Skip TLS certificate verification for hub connection (INSECURE)"})
)

// zeGlobalFlags holds values parsed from ze's global flags. Populated by
// zeSetup, read by zeDispatch and newZeRuntimeContext.
type zeGlobalFlags struct {
	plugins      []string
	chaosSeed    int64
	chaosRate    float64
	pprofAddr    string
	fileOverride string
	mcpAddr      string
	mcpToken     string
	webPort      string
	insecureWeb  bool
	webOnly      bool
}

var zeFlags zeGlobalFlags

func init() {
	binarySetup = zeSetup
	binaryDispatch = zeDispatch
	binaryUsage = zeUsage
}

// printVersion writes zeversion.Answer through a RenderWriter and returns the
// exit code (non-zero on a broken pipe). Its lines are the ones show version
// draws from its answer: the release line, and under `| extensive` the build
// details, through the same formatter (zeversion.DrawExtended).
func printVersion(extended bool) int {
	rw := helpfmt.NewRenderWriter(os.Stdout)
	rw.Line(zeversion.Answer(extended))
	return rw.ExitCode()
}

func withPanicCapture(fn func() int) (exitCode int) {
	defer func() {
		if r := recover(); r != nil {
			crashlog.HandlePanic(r)
			exitCode = 2
		}
	}()
	return fn()
}

func zeSetup(args []string) ([]string, int) {
	if isShellInvocation(binaryName()) {
		return nil, loginMain()
	}

	pluginserver.SetVersion(version, buildDate)
	diagnostic.RegisterBuiltinCodes()
	registerLocalCommands()

	zeFlags.chaosRate = -1
	return zeParseGlobalFlags(args)
}

func zeParseGlobalFlags(args []string) ([]string, int) {
	for len(args) > 0 && (strings.HasPrefix(args[0], "--") || args[0] == "-d" || args[0] == "-V" || args[0] == "-f") {
		switch args[0] {
		case "-f":
			if len(args) < 2 {
				fmt.Fprintf(os.Stderr, "error: -f requires a file path\n")
				return nil, 1
			}
			zeFlags.fileOverride = args[1]
			args = args[2:]
		case "--server":
			if len(args) < 2 {
				fmt.Fprintf(os.Stderr, "error: --server requires host:port\n")
				return nil, 1
			}
			_ = env.Set("ze.managed.server", args[1])
			args = args[2:]
		case "--name":
			if len(args) < 2 {
				fmt.Fprintf(os.Stderr, "error: --name requires client name\n")
				return nil, 1
			}
			_ = env.Set("ze.managed.name", args[1])
			args = args[2:]
		case "--token":
			if len(args) < 2 {
				fmt.Fprintf(os.Stderr, "error: --token requires auth token\n")
				return nil, 1
			}
			_ = env.Set("ze.managed.token", args[1])
			args = args[2:]
		case "--connect-timeout":
			if len(args) < 2 {
				fmt.Fprintln(os.Stderr, opererr.New("--connect-timeout has no value",
					"the flag takes the time allowed to reach the hub", "ze --connect-timeout 5s start").Error())
				return nil, 1
			}
			if _, err := time.ParseDuration(args[1]); err != nil {
				fmt.Fprintln(os.Stderr, opererr.New("--connect-timeout "+strconv.Quote(args[1])+" is not a duration",
					"the value needs a number and a time unit", "ze --connect-timeout 5s start").Error())
				return nil, 1
			}
			_ = env.Set("ze.managed.connect.timeout", args[1])
			args = args[2:]
		case "-d", "--debug":
			_ = env.Set("ze.log", "debug")
			_ = env.Set("ze.log.relay", "debug")
			args = args[1:]
		case "--plugin":
			if len(args) < 2 {
				fmt.Fprintf(os.Stderr, "error: --plugin requires an argument\n")
				return nil, 1
			}
			zeFlags.plugins = append(zeFlags.plugins, args[1])
			args = args[2:]
		case "--pprof":
			if len(args) < 2 {
				fmt.Fprintf(os.Stderr, "error: --pprof requires an address (e.g. :6060)\n")
				return nil, 1
			}
			zeFlags.pprofAddr = args[1]
			args = args[2:]
		case "--chaos-seed":
			if len(args) < 2 {
				fmt.Fprintf(os.Stderr, "error: --chaos-seed requires an argument\n")
				return nil, 1
			}
			n, err := strconv.ParseInt(args[1], 10, 64)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: invalid --chaos-seed: %v\n", err)
				return nil, 1
			}
			zeFlags.chaosSeed = n
			args = args[2:]
		case "--chaos-rate":
			if len(args) < 2 {
				fmt.Fprintf(os.Stderr, "error: --chaos-rate requires an argument\n")
				return nil, 1
			}
			f, err := strconv.ParseFloat(args[1], 64)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: invalid --chaos-rate: %v\n", err)
				return nil, 1
			}
			if f < 0 || f > 1.0 {
				fmt.Fprintf(os.Stderr, "error: --chaos-rate must be 0.0-1.0, got %.2f\n", f)
				return nil, 1
			}
			zeFlags.chaosRate = f
			args = args[2:]
		case flagStartMCP:
			if len(args) < 2 {
				fmt.Fprintf(os.Stderr, "error: --mcp requires a port\n")
				return nil, 1
			}
			if !validPort(args[1]) {
				fmt.Fprintf(os.Stderr, "error: --mcp port must be 1-65535, got %q\n", args[1])
				return nil, 1
			}
			var tb textbuf.Buffer
			zeFlags.mcpAddr = tb.Str("127.0.0.1:").Str(args[1]).String()
			args = args[2:]
		case flagStartMCPToken:
			if len(args) < 2 {
				fmt.Fprintf(os.Stderr, "error: --mcp-token requires a value\n")
				return nil, 1
			}
			zeFlags.mcpToken = args[1]
			args = args[2:]
		case flagStartWeb:
			if len(args) < 2 {
				fmt.Fprintf(os.Stderr, "error: --web requires a port\n")
				return nil, 1
			}
			if !validPort(args[1]) {
				fmt.Fprintf(os.Stderr, "error: --web port must be 1-65535, got %q\n", args[1])
				return nil, 1
			}
			zeFlags.webPort = args[1]
			args = args[2:]
		case flagStartInsecureWeb:
			zeFlags.insecureWeb = true
			args = args[1:]
		case flagStartWebOnly:
			zeFlags.webOnly = true
			args = args[1:]
		case flagColor:
			_ = env.Set("ze.log.color", booleanTextTrue)
			args = args[1:]
		case flagNoColor:
			_ = env.Set("ze.log.color", "false")
			args = args[1:]
		case "--version", "-V":
			return nil, printVersion(false)
		case flagExtendedVersion:
			return nil, printVersion(true)
		case "--help", "-h": //nolint:goconst // consistent pattern across cmd files
			return args, 0
		default:
			return args, 0
		}
	}
	return args, 0
}

// invokeRootLocalHandler runs a handler the root fallback of zeDispatch
// matched (route R6). remaining is the tail command.LookupLocal left after the
// registered path, so the path is the words of args before it. InvokeLocal
// judges the tail against the leaves the model declares for that path, and the
// handler runs on the judged value only: a refused tail exits 1 and never
// reaches it.
func invokeRootLocalHandler(handler command.LocalHandler, args, remaining []string) int {
	return command.InvokeLocal(strings.Join(args[:len(args)-len(remaining)], " "), handler, remaining)
}

func zeDispatch(args []string) int {
	// Record the parsed global --plugin selectors once before any verb runs or
	// daemon starts so every door in this process judges with the same list.
	config.RecordCommandLinePlugins(zeFlags.plugins)

	pprofAddr := zeFlags.pprofAddr
	if pprofAddr == "" {
		pprofAddr = env.Get("ze.pprof")
	}
	if pprofAddr != "" {
		startPprof(pprofAddr)
	}

	if zeFlags.fileOverride != "" {
		return cmdStart([]string{zeFlags.fileOverride}, zeFlags.plugins, zeFlags.chaosSeed, zeFlags.chaosRate,
			zeFlags.mcpAddr, zeFlags.mcpToken, zeFlags.webPort, zeFlags.insecureWeb, zeFlags.webOnly)
	}

	if len(args) < 1 {
		if !stdinIsTerminal() {
			if err := zeUsage(); err != nil {
				return reportDispatchError(err)
			}
			return 1
		}

		chosen, err := runTUILauncher()
		if err != nil {
			return reportDispatchError(err)
		}
		if chosen == "" {
			return 0
		}
		args = strings.Fields(chosen)
	}

	arg := args[0]

	verb, err := isYANGVerb(arg)
	if err != nil {
		return reportDispatchError(err)
	}
	if verb {
		if helpPath := extractHelpPath(args); helpPath != nil {
			tree, err := cli.YANGCommandTree()
			if err != nil {
				return reportDispatchError(err)
			}
			page := commandHelpPage(helpPath, command.FindNode(tree, helpPath))
			page.WriteErr()
			return 0
		}
		// RunCommand answers -1 only for `ze <verb> <format-keyword>`, where
		// every word after the verb was yaml/json/table and no path is left to
		// resolve. A BARE verb never reaches here: extractHelpPath above returns
		// args unchanged when len(args) == 1, so `ze show` prints the verb help
		// page and exits 0. The tail below is therefore never empty.
		code := cmdutil.RunCommand(args, arg)
		if code == -1 {
			fmt.Fprintf(os.Stderr, "unknown %s command: %s\n", arg, textbuf.Join(args[1:], " "))
			fmt.Fprintf(os.Stderr, "hint: run 'ze %s help' for available commands\n", arg)
			return 1
		}
		return code
	}

	switch arg {
	case "-h", "--help": //nolint:goconst // consistent pattern across cmd files
		arg = cmdHelp
	}

	helpPath, node, err := declaredCommandHelp(args)
	if err != nil {
		return reportDispatchError(err)
	}
	if node != nil {
		page := commandHelpPage(helpPath, node)
		page.WriteErr()
		return 0
	}

	rctx := newZeRuntimeContext()
	if code, handled := dispatchRegisteredRoot(arg, rctx, args[1:]); handled {
		return code
	}

	webEnabled := zeFlags.webPort != ""
	webListenAddr := ""
	if webEnabled {
		var wb textbuf.Buffer
		webListenAddr = wb.Str("0.0.0.0:").Str(zeFlags.webPort).String()
		if zeFlags.insecureWeb {
			webListenAddr = wb.Reset().Str("127.0.0.1:").Str(zeFlags.webPort).String()
		}
	}
	if zeFlags.insecureWeb && !webEnabled && !zeFlags.webOnly {
		fmt.Fprintf(os.Stderr, "error: --insecure-web requires --web <port> or --web-only\n")
		return 1
	}
	if zeFlags.webOnly && arg == "-" {
		fmt.Fprintf(os.Stderr, "error: --web-only cannot be used with a config file (use 'ze start --web-only' instead)\n")
		return 1
	}

	// `-` is a closed position-1 sentinel: read the config from stdin (the
	// universal Unix convention). It cannot collide with any command name, so it
	// satisfies R1's keywords-before-values invariant (ai/rules/cli.md).
	// A free-form config PATH at position 1 was REMOVED by
	// spec-fixit-config-file-positional-grammar: use `ze start <config-file>`.
	if arg == "-" {
		return withPanicCapture(func() int {
			return hub.Run(nil, arg, zeFlags.plugins, zeFlags.chaosSeed, zeFlags.chaosRate, webEnabled, webListenAddr, zeFlags.insecureWeb, zeFlags.mcpAddr, zeFlags.mcpToken)
		})
	}

	// cli.IsDeclaredCommand keeps this root fallback under the same shadow rule
	// as the verb dispatch (command.LookupLocal): a handler registered at a
	// short path must not answer a ze:command declared below it.
	handler, remaining, err := command.LookupLocal(args, cli.IsDeclaredCommand)
	if err != nil {
		return reportDispatchError(err)
	}
	if handler != nil {
		return invokeRootLocalHandler(handler, args, remaining)
	}

	known, err := knownCommands()
	if err != nil {
		return reportDispatchError(err)
	}
	var text textbuf.Buffer
	text.Str("error: ").Err(unknownRootWord(arg, known)).Byte('\n').StdErr() //nolint:errcheck // one-shot diagnostic to stderr
	return 1
}

// zeHelpFix is the fix of the refusal of a first word no verb or command of
// this binary takes: `ze help` lists every verb and command it takes.
const zeHelpFix = "ze help"

// unknownRootWord answers the refusal of arg, a first word no verb or command
// of this binary takes, among known, the verbs and root commands it does take
// (knownCommands). The why names the nearest of them when suggest.Command
// finds one, as evidence of what may have been meant; the fix is `ze help`
// alone, because a near spelling is a guess and the help lists them all.
func unknownRootWord(arg string, known []string) *opererr.Error {
	var problem, why textbuf.Buffer
	problem.Str("unknown command: ").Str(arg)
	why.Str("no verb or command of this binary is named ").Quoted(arg)
	if suggestion := suggest.Command(arg, known); suggestion != "" {
		why.Str("; the nearest one is ").Quoted(suggestion)
	}
	return opererr.New(problem.String(), why.String(), zeHelpFix)
}

// reportDispatchError writes an error that stops dispatch to stderr and returns
// the exit code. Most are a refused YANG command schema, which every surface
// reading the command tree stops on: an answer built from no schema would read
// as the binary's real surface.
func reportDispatchError(err error) int {
	var tb textbuf.Buffer
	tb.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // one-shot error to stderr
	return 1
}

// pipeOperatorSubs answers the one-line operator summary shown in root help
// and published by `ze help ai '|' json`, derived from the operator catalog. It
// was a hand-typed list of ten, missing raw, no-more, log, display, fill and
// origin.
func pipeOperatorSubs() string {
	var tb textbuf.Buffer
	for i, op := range command.PipeOperatorCatalog() {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(op.Name)
		if hint := op.ArgHint(); hint != "" {
			tb.Str(" ").Str(hint)
		}
	}
	return tb.String()
}

// registerLocalCommands registers the root commands of the ze personality.
// `show version` is not one of them: its local route lives with its daemon
// RPC in internal/component/cmd/show (version.go), and answers the same
// payload, with its build details as the `| extensive` view.
func registerLocalCommands() {
	registry.MustRegisterRootHandler("start", func(rctx *registry.RuntimeContext, args []string) int {
		if len(args) > 0 && isHelpArg(args[0]) {
			startUsage()
			return 0
		}
		return cmdStart(args, rctx.Plugins, rctx.ChaosSeed, rctx.ChaosRate, rctx.MCPAddr, rctx.MCPToken, rctx.WebPort, rctx.InsecureWeb, rctx.WebOnly)
	}, registry.Meta{
		ShortHelp: "Start the Ze daemon from blob storage config",
		Mode:      "setup",
		Section:   registry.SectionSystem,
		Subs:      "--web <port>, --web-only, --insecure-web, --mcp <port>",
	})
	registry.MustRegisterRootHandler("version", func(rctx *registry.RuntimeContext, args []string) int {
		return dispatchVersionRoot(rctx, args, os.Stdout, os.Stderr)
	}, registry.Meta{
		ShortHelp: "Show the running Ze version and build date",
		Mode:      commandModeOffline,
		Section:   registry.SectionSystem,
		Subs:      "--extended",
	})
	registry.MustRegisterRootHandler("help", func(_ *registry.RuntimeContext, args []string) int {
		return dispatchHelp(args)
	}, registry.Meta{
		ShortHelp: "Show available commands and how to use them",
		Mode:      commandModeOffline,
		Section:   registry.SectionSystem,
		Subs:      "command [<filter>] [--verbose], ai [cli|api|mcp|dispatch|all]",
	})
	registry.MustRegisterRootHandler("pipe", func(_ *registry.RuntimeContext, args []string) int {
		return runPipe(args)
	}, registry.Meta{
		ShortHelp: "Apply pipe operators to stdin",
		Mode:      commandModeOffline,
		Section:   registry.SectionSystem,
		Subs:      pipeOperatorSubs(),
	})
}

func newZeRuntimeContext() *registry.RuntimeContext {
	return &registry.RuntimeContext{
		Plugins:        zeFlags.plugins,
		ConfigOverride: zeFlags.fileOverride,
		PrintVersion:   versionPrinter,
		WebPort:        zeFlags.webPort,
		WebOnly:        zeFlags.webOnly,
		InsecureWeb:    zeFlags.insecureWeb,
		MCPAddr:        zeFlags.mcpAddr,
		MCPToken:       zeFlags.mcpToken,
		ChaosSeed:      zeFlags.chaosSeed,
		ChaosRate:      zeFlags.chaosRate,
	}
}

// dispatchVersionRoot handles `ze version [--extended]`. Any unknown word
// (such as `ze version list`) is refused with exit 1 and an operator error
// naming `ze show version list` (spec-release-build AC-50).
func dispatchVersionRoot(rctx *registry.RuntimeContext, args []string, stdout, stderr io.Writer) int {
	extended := false
	for _, arg := range args {
		switch arg {
		case "--extended", flagExtendedVersion:
			extended = true
		case "-h", "--help":
			_, _ = fmt.Fprintln(stdout, "usage: ze version [--extended]")
			return 0
		default:
			var problem textbuf.Buffer
			problem.Str("unknown 'ze version' argument '").Str(arg).Byte('\'')
			err := opererr.New(
				problem.String(),
				"'ze version' prints the running release and only accepts --extended; installed releases are listed under 'show version list'",
				"ze show version list",
			)
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
	}
	rctx.PrintVersion(extended)
	return 0
}

// versionPrinter adapts printVersion (which returns an exit code) to the void
// RuntimeContext.PrintVersion field. The `ze version` root command returns 0
// regardless; the non-zero-exit-on-write-error contract is honored on the
// primary `ze --version` / `ze -V` path.
func versionPrinter(extended bool) { printVersion(extended) }

func dispatchRegisteredRoot(arg string, rctx *registry.RuntimeContext, rest []string) (code int, handled bool) {
	handler := registry.LookupRoot(arg)
	if handler == nil {
		return 0, false
	}
	return handler(rctx, rest), true
}

// knownCommands answers every top-level name `ze` dispatches, for the "did you
// mean" hint. The error is the YANG loader's refusal of the schema.
func knownCommands() ([]string, error) {
	verbs, err := yangVerbs()
	if err != nil {
		return nil, err
	}
	roots := registry.ListRoot()
	names := make([]string, 0, len(verbs)+len(roots))
	for verb := range verbs {
		names = append(names, verb)
	}
	for _, rc := range roots {
		names = append(names, rc.Name)
	}
	return names, nil
}

// yangVerbs answers the top-level words cmdutil.RunCommand can resolve a
// command under: every verb the YANG command tree declares, plus every verb a
// local handler is registered below, less every name a root command claims.
//
// It is DERIVED from the registries, never listed. A hardcoded set of eight
// left announce, create, debug, peer, system and withdraw declared in YANG and
// published in the catalog while `ze create ...` answered "unknown command":
// registration declares a command, so the core discovers it rather than
// carrying a per-feature copy (ai/rules/plugins.md).
//
// A root command wins the name, which is what keeps `ze plugin` and
// `ze resolve` on their root handlers although the tree declares both. The
// registries are read at dispatch time, after zeSetup has registered every root
// and local command, so the answer is never a stale snapshot.
//
// The loops are bounded by the model this binary was built with. No operator
// input reaches them. The error is the YANG loader's refusal of the schema.
func yangVerbs() (map[string]bool, error) {
	tree, err := cli.YANGCommandTree()
	if err != nil {
		return nil, err
	}
	verbs := make(map[string]bool, len(tree.Children)+len(command.ListLocal()))
	for name := range tree.Children {
		verbs[name] = true
	}
	for _, entry := range command.ListLocal() {
		verb, _, _ := strings.Cut(entry.Path, " ")
		verbs[verb] = true
	}

	delete(verbs, "")
	for _, rc := range registry.ListRoot() {
		delete(verbs, rc.Name)
	}
	return verbs, nil
}

// isYANGVerb reports whether arg is one of yangVerbs. The error is the YANG
// loader's refusal of the schema.
func isYANGVerb(arg string) (bool, error) {
	// yangVerbs removes every registered root. An owner-backed root can
	// therefore be routed without building the command tree. A remote CLI
	// only transports a terminal, and start validates its own config schema.
	// Nested command help still resolves its declared node in declaredCommandHelp.
	if registry.LookupRoot(arg) != nil {
		return false, nil
	}
	verbs, err := yangVerbs()
	if err != nil {
		return false, err
	}
	return verbs[arg], nil
}

func extractHelpPath(args []string) []string {
	if len(args) < 1 {
		return nil
	}
	if len(args) == 1 {
		return args
	}
	last := args[len(args)-1]
	if isHelpArg(last) {
		return args[:len(args)-1]
	}
	return nil
}

// declaredCommandHelp answers the command path a help request names, and the
// tree node that declares it, when that node sits BELOW a top-level word the
// YANG dispatch above never reaches. It answers a nil node otherwise.
//
// yangVerbs subtracts every name a root command claims, so a root-handled verb
// keeps its own handler and its subcommands never reach the help branch above:
// `ze resolve dns aaaa help` ran a DNS query for the hostname "help" and
// `ze plugin session ping help` answered "unknown plugin subcommand". The
// subtraction is what makes a root command win its own name and it stays. This
// gives the help word a second route, narrowed by three conditions so the
// route reaches only what the handler has no answer for:
//
//   - a path of two words or more, so the verb itself, and `ze resolve help`
//     with it, stays with the root handler that owns the name;
//   - a node the command tree holds at that exact path;
//   - a node carrying a ze:command, because a grouping node declares no
//     command, has no generated invocation form, and is where a handler's own
//     page states the flags and operations the model never carried.
//
// The population is DERIVED from the command tree and the root registry, never
// listed: a plugin that registers a root handler over a YANG subtree is
// covered the day it lands (ai/rules/plugins.md).
//
// The error is the YANG loader's refusal of the schema.
func declaredCommandHelp(args []string) (path []string, node *command.Node, err error) {
	helpPath := extractHelpPath(args)
	if len(helpPath) < 2 {
		return nil, nil, nil
	}
	tree, err := cli.YANGCommandTree()
	if err != nil {
		return nil, nil, err
	}
	found := command.FindNode(tree, helpPath)
	if found == nil {
		return nil, nil, nil
	}
	if found.WireMethod == "" {
		return nil, nil, nil
	}
	return helpPath, found, nil
}

// invokeHelp runs the handler the help plugin registered at path
// (internal/plugins/help) on args, judged against the model by InvokeLocal.
func invokeHelp(path string, args []string) int {
	handler, _, err := command.LookupLocal(strings.Fields(path), cli.IsDeclaredCommand)
	if err != nil {
		return reportDispatchError(err)
	}
	if handler == nil {
		var tb textbuf.Buffer
		tb.Str("error: ze ").Str(path).Str(" is not registered in this binary: it is built without the help plugin\n")
		tb.StdErr() //nolint:errcheck // CLI diagnostic
		return 1
	}
	return command.InvokeLocal(path, handler, args)
}

// refuseHelpFlag refuses word, a flag typed where `ze help` reads its
// subject, and answers exit code 1, the code invokeHelp's refusals answer.
func refuseHelpFlag(word string) int {
	var problem textbuf.Buffer
	problem.Str("unexpected flag ").Quoted(word)
	refusal := opererr.New(problem.String(),
		"ze help takes its subject as a word (ze help command, ze help ai), never as a flag",
		"ze help --help")
	var tb textbuf.Buffer
	tb.Str(command.LocalErrorLine(refusal)).StdErr() //nolint:errcheck // CLI diagnostic
	return 1
}

func dispatchHelp(args []string) int {
	switch {
	case len(args) > 0 && args[0] == "command":
		// `ze help command --help` never reaches here: declaredCommandHelp
		// answers it from the model, as for every declared command.
		return invokeHelp("help command", args[1:])
	case len(args) > 0 && args[0] == "ai":
		// ze help ai [cli|api|mcp|dispatch|all] ['|' json].
		return invokeHelp("help ai", args[1:])
	case slices.Contains(args, "--help") || slices.Contains(args, "-h"):
		helpUsage()
		return 0
	case len(args) > 0 && command.FlagShaped(args[0]):
		// `ze help` takes its subject as a word, so a flag in its place asks
		// a question no subject answers.
		return refuseHelpFlag(args[0])
	default:
		if err := zeUsage(); err != nil {
			return reportDispatchError(err)
		}
		return 0
	}
}
