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
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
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
// -h/--help flags to the help verb and when registering the handler. cmdStartName
// is the root command that runs the daemon.
const (
	cmdHelp          = "help"
	cmdStartName     = "start"
	flagColor        = "--color"
	flagNoColor      = "--no-color"
	flagPlugin       = "--plugin"
	cliFlagNegPrefix = "--no-"
	booleanTextFalse = "false"
	envKeyMCPSecret  = "ze.mcp.secret" //nolint:gosec // G101 false positive: env var key name, not a credential
)

var (
	_ = env.MustRegister(env.EnvEntry{Key: "ze.managed.server", Type: typeNameString, Description: "Override hub address (host:port) for managed mode", CLIAliases: []string{"--server"}})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.managed.name", Type: typeNameString, Description: "Override client name for managed mode", CLIAliases: []string{"--name"}})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.managed.token", Type: typeNameString, Description: "Override auth token for managed mode", Secret: true, CLIAliases: []string{"--token"}})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.managed.connect.timeout", Type: "duration", Default: "5s", Description: "Time allowed to reach the managed hub on each connection: the dial and the TLS handshake, and at first boot the authentication too. The configuration fetch has its own 30s bound", CLIAliases: []string{"--connect-timeout"}})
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

	plugindispatch.SetVersion(version, buildDate)
	diagnostic.RegisterBuiltinCodes()
	registerLocalCommands()

	zeFlags.chaosRate = -1
	return zeParseGlobalFlags(args)
}

// cliEnvFlag describes one GNU long option automatically derived from an
// env.EnvEntry, dynamically from slogutil's subsystem catalog, or from a
// writable YANG configuration path (--<config-path>).
type cliEnvFlag struct {
	key        string
	typ        string
	secret     bool
	negate     bool
	configPath bool
	// refusal is set with config.CLIOptionRefused only.
	refusal *opererr.Error
}

// takesNextWord reports whether the word after the option is its value, given
// whether the option was typed with `=`. It answers for a refused option too,
// so that a value typed for one is never read as a command or a path.
func (f cliEnvFlag) takesNextWord(hasEq bool) bool {
	return f.typ != env.TypeBool && !hasEq
}

// printRefusal tells the operator why the option is refused. It is called with
// config.CLIOptionRefused only, the answer that sets refusal.
func (f cliEnvFlag) printRefusal() {
	fmt.Fprintln(os.Stderr, f.refusal.Error())
}

// lookupCLIEnvOrConfigFlag resolves a GNU long option from the registered env
// flag table first, then falls back to writable YANG configuration paths via
// config.LookupCLIConfigFlag (e.g. --system-dns-timeout). Each caller MUST
// handle config.CLIOptionRefused, an option that names a list only the
// configuration can hold.
func lookupCLIEnvOrConfigFlag(table map[string]cliEnvFlag, name string) (cliEnvFlag, config.CLIOptionAnswer) {
	if spec, ok := table[name]; ok {
		return spec, config.CLIOptionSettable
	}
	cfgFlag, answer := config.LookupCLIConfigFlag(name)
	if answer == config.CLIOptionUnknown {
		return cliEnvFlag{}, answer
	}
	typ := env.TypeString
	if cfgFlag.IsBool {
		typ = env.TypeBool
	}
	return cliEnvFlag{
		key:        cfgFlag.EnvKey,
		typ:        typ,
		secret:     cfgFlag.Secret,
		negate:     cfgFlag.Negate,
		configPath: true,
		refusal:    cfgFlag.Refusal,
	}, answer
}

// buildCLIEnvFlagTable derives the GNU long-option table from env.AllEntries()
// (including declared CLIAliases and --no-<name> negations for TypeBool) plus
// dynamic --log-<subsystem> flags from slogutil's subsystem catalog.
func buildCLIEnvFlagTable() map[string]cliEnvFlag {
	entries := env.AllEntries()
	table := make(map[string]cliEnvFlag, len(entries)*2)
	for _, e := range entries {
		if !e.NoCLIFlag {
			if derived := env.CLIFlagName(e.Key); derived != "" {
				table[derived] = cliEnvFlag{key: e.Key, typ: e.Type, secret: e.Secret}
				if e.Type == env.TypeBool {
					table[cliFlagNegPrefix+strings.TrimPrefix(derived, "--")] = cliEnvFlag{
						key:    e.Key,
						typ:    e.Type,
						secret: e.Secret,
						negate: true,
					}
				}
			}
		}
		for _, alias := range e.CLIAliases {
			if alias == "" {
				continue
			}
			table[alias] = cliEnvFlag{key: e.Key, typ: e.Type, secret: e.Secret}
			if e.Type == env.TypeBool && !strings.HasPrefix(alias, cliFlagNegPrefix) {
				table[cliFlagNegPrefix+strings.TrimPrefix(alias, "--")] = cliEnvFlag{
					key:    e.Key,
					typ:    e.Type,
					secret: e.Secret,
					negate: true,
				}
			}
		}
	}

	// Choice C-4: derive --log-<subsystem> dynamically from registered subsystems.
	addLogSubsystemFlags(table, slogutil.RegisteredSubsystems())
	addLogSubsystemFlags(table, slogutil.Subsystems())
	return table
}

func addLogSubsystemFlags(table map[string]cliEnvFlag, subs []slogutil.SubsystemInfo) {
	for _, sub := range subs {
		if sub.Name == "" {
			continue
		}
		parts := strings.Split(sub.Name, ".")
		for i := 1; i <= len(parts); i++ {
			prefix := strings.Join(parts[:i], ".")
			key := "ze.log." + prefix
			flag := env.CLIFlagName(key)
			if flag == "" {
				continue
			}
			if _, exists := table[flag]; exists {
				continue
			}
			table[flag] = cliEnvFlag{key: key, typ: env.TypeString}
		}
	}
}

func warnSecretCLIFlag(flagName, envKey string) {
	shellKey := env.ShellName(envKey)
	var tb textbuf.Buffer
	tb.Str("warning: passing secret via CLI option ").Str(flagName).
		Str(" exposes it to other local users in process listings; set ").
		Str(shellKey).Str(" in the environment or configure it in the config file instead\n").
		StdErr() //nolint:errcheck // CLI security diagnostic
}

func parseCLIBool(s string) bool {
	switch strings.ToLower(s) {
	case "true", "1", "yes", "on", "enable", "enabled",
		"false", "0", "no", "off", "disable", "disabled":
		return true
	}
	return false
}

// shownOptionValue is how a refusal shows the value typed with an option.
func shownOptionValue(val string, secret bool) string {
	if secret {
		return "(value hidden, because it can hold a secret)"
	}
	return strconv.Quote(val)
}

// optionVerb answers the verb that a refusal of an option names in its fix. It is
// a function because finding the verb loads the command schema, and only a
// refusal needs it.
type optionVerb func() string

// fix is the command line that gives option before the verb.
func (v optionVerb) fix(option string) string { return "ze " + option + " " + v() }

// startVerb is the verb of an option typed after `ze start`, and of one that only
// a start reads.
func startVerb() string { return cmdStartName }

// typedVerb finds the verb that follows the options of args, for an option typed
// before it. It answers a word only when this binary dispatches it, because any
// other word can be a part of a secret value. With no such word the fix names
// start.
func typedVerb(args []string) optionVerb {
	return func() string {
		known, err := knownCommands()
		if err != nil {
			// The refused option is what the operator fixes first. The next run
			// reports the schema.
			return cmdStartName
		}
		if word := startConfigPath(args); slices.Contains(known, word) {
			return word
		}
		return cmdStartName
	}
}

// consumeOptionValue answers the value of the option at args[0] and how many
// words it took. secret keeps the value out of each refusal, and verb is the one
// that the fix names.
func consumeOptionValue(args []string, name, eqVal string, hasEq, secret bool, verb optionVerb) (val string, consumed int, ok bool) {
	if hasEq {
		if eqVal == "" {
			fmt.Fprintln(os.Stderr, opererr.New(name+" has an empty value",
				"the option requires a non-empty value after '='", verb.fix(name+"=<value>")).Error())
			return "", 0, false
		}
		if strings.HasPrefix(eqVal, "-") {
			fmt.Fprintln(os.Stderr, opererr.New(name+" value "+shownOptionValue(eqVal, secret)+" must not start with '-'",
				"GNU option values cannot begin with a leading dash", verb.fix(name+" <value>")).Error())
			return "", 0, false
		}
		return eqVal, 1, true
	}
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, opererr.New(name+" has no value",
			"the option requires a value argument", verb.fix(name+" <value>")).Error())
		return "", 0, false
	}
	if strings.HasPrefix(args[1], "-") {
		fmt.Fprintln(os.Stderr, opererr.New(name+" value "+shownOptionValue(args[1], secret)+" must not start with '-'",
			"GNU option parsing rejects dash-leading tokens as option values", verb.fix(name+" <value>")).Error())
		return "", 0, false
	}
	return args[1], 2, true
}

func validateEnvFlagValue(name, key, typ, val string, secret bool, verb optionVerb) bool {
	shown := shownOptionValue(val, secret)
	switch typ {
	case env.TypeDuration:
		if _, err := time.ParseDuration(val); err != nil {
			fmt.Fprintln(os.Stderr, opererr.New(name+" "+shown+" is not a duration",
				"the value needs a number and a time unit", verb.fix(name+" 5s")).Error())
			return false
		}
	case env.TypeInt:
		if _, err := strconv.Atoi(val); err != nil {
			fmt.Fprintln(os.Stderr, opererr.New(name+" "+shown+" is not an integer",
				"the option expects a whole number", verb.fix(name+" 10")).Error())
			return false
		}
	case env.TypeInt64:
		if _, err := strconv.ParseInt(val, 10, 64); err != nil {
			fmt.Fprintln(os.Stderr, opererr.New(name+" "+shown+" is not a 64-bit integer",
				"the option expects a whole number", verb.fix(name+" 42")).Error())
			return false
		}
	}
	if key == "ze.bgp.chaos.rate" {
		if !validChaosRate(val) {
			fmt.Fprintln(os.Stderr, opererr.New(name+" "+shown+" must be a number between 0.0 and 1.0",
				"chaos fault probability must lie within 0.0 to 1.0", verb.fix(name+" 0.1")).Error())
			return false
		}
	}
	return true
}

func validChaosRate(val string) bool {
	f, err := strconv.ParseFloat(val, 64)
	if err != nil {
		return false
	}
	if f < 0 {
		return false
	}
	return f <= 1.0
}

func syncEnvCLIOptionsToFlags() {
	if zeFlags.chaosSeed == 0 && env.HasCLI("ze.bgp.chaos.seed") {
		zeFlags.chaosSeed = env.GetInt64("ze.bgp.chaos.seed", 0)
	}
	if zeFlags.chaosRate < 0 && env.HasCLI("ze.bgp.chaos.rate") {
		if f, err := strconv.ParseFloat(env.Get("ze.bgp.chaos.rate"), 64); err == nil {
			zeFlags.chaosRate = f
		}
	}
	if zeFlags.mcpToken == "" && env.HasCLI(envKeyMCPSecret) {
		zeFlags.mcpToken = env.Get(envKeyMCPSecret)
	}
}

func zeParseGlobalFlags(args []string) ([]string, int) {
	table := buildCLIEnvFlagTable()
	for len(args) > 0 {
		arg := args[0]
		if arg == "--" {
			syncEnvCLIOptionsToFlags()
			return args[1:], 0
		}
		if arg == "-" {
			break
		}
		if !strings.HasPrefix(arg, "-") {
			break
		}

		// Non-env dispatch and universal options.
		switch arg {
		case "-f":
			if len(args) < 2 {
				fmt.Fprintf(os.Stderr, "error: -f requires a file path\n")
				return nil, 1
			}
			if args[1] != "-" && strings.HasPrefix(args[1], "-") {
				fmt.Fprintln(os.Stderr, opererr.New("invalid -f value "+strconv.Quote(args[1]), "the -f file path must not start with '-'", "ze -f /etc/ze/ze.conf start").Error())
				return nil, 1
			}
			zeFlags.fileOverride = args[1]
			args = args[2:]
			continue
		case "-d", "--debug":
			env.SetCLI("ze.log", "debug")
			env.SetCLI("ze.log.relay", "debug")
			args = args[1:]
			continue
		case flagStartInsecureWeb:
			zeFlags.insecureWeb = true
			args = args[1:]
			continue
		case flagStartWebOnly:
			zeFlags.webOnly = true
			args = args[1:]
			continue
		case "--version", "-V":
			return nil, printVersion(false)
		case flagExtendedVersion:
			return nil, printVersion(true)
		case "--help", "-h": //nolint:goconst // consistent pattern across cmd files
			syncEnvCLIOptionsToFlags()
			return args, 0
		}

		// GNU long options only (--<name> or --<name>=<value>); never treat
		// single-dash words (-help, -config-file) as long options.
		if !strings.HasPrefix(arg, "--") {
			break
		}

		name, eqVal, hasEq := strings.Cut(arg, "=")
		switch name {
		case flagPlugin:
			val, consumed, ok := consumeOptionValue(args, name, eqVal, hasEq, false, startVerb)
			if !ok {
				return nil, 1
			}
			zeFlags.plugins = append(zeFlags.plugins, val)
			args = args[consumed:]
			continue
		case flagStartMCP:
			val, consumed, ok := consumeOptionValue(args, name, eqVal, hasEq, false, startVerb)
			if !ok {
				return nil, 1
			}
			if !validPort(val) {
				fmt.Fprintln(os.Stderr, opererr.New("--mcp port "+strconv.Quote(val)+" is invalid", "--mcp port must be 1-65535", "ze --mcp 8090 start").Error())
				return nil, 1
			}
			var tb textbuf.Buffer
			zeFlags.mcpAddr = tb.Str("127.0.0.1:").Str(val).String()
			args = args[consumed:]
			continue
		case flagStartWeb:
			val, consumed, ok := consumeOptionValue(args, name, eqVal, hasEq, false, startVerb)
			if !ok {
				return nil, 1
			}
			if !validPort(val) {
				fmt.Fprintln(os.Stderr, opererr.New("--web port "+strconv.Quote(val)+" is invalid", "--web port must be 1-65535", "ze --web 8080 start").Error())
				return nil, 1
			}
			zeFlags.webPort = val
			args = args[consumed:]
			continue
		}

		consumed, outcome := applyDerivedCLIArg(table, args, name, eqVal, hasEq, typedVerb(args))
		switch outcome {
		case derivedCLIArgUnspecified:
			panic("BUG: applyDerivedCLIArg returned unspecified outcome")
		case derivedCLIArgUnmatched:
			// First non-derived option ends global flag scanning.
			syncEnvCLIOptionsToFlags()
			return args, 0
		case derivedCLIArgInvalid:
			return nil, 1
		case derivedCLIArgApplied:
			args = args[consumed:]
		}
	}
	syncEnvCLIOptionsToFlags()
	return args, 0
}

// derivedCLIArgOutcome classifies the result of parsing one candidate derived
// CLI option in zeParseGlobalFlags or cmdStart.
type derivedCLIArgOutcome uint8

const (
	derivedCLIArgUnspecified derivedCLIArgOutcome = iota
	derivedCLIArgUnmatched
	derivedCLIArgApplied
	derivedCLIArgInvalid
)

// applyDerivedCLIArg parses and records one auto-derived env or YANG config-path
// GNU option (--<kebab> or --no-<kebab>) from args[0:]. Both zeParseGlobalFlags
// (before the verb) and cmdStart (after `ze start`) call it so options such as
// --web-listen and --environment-web-server work in either position. verb is the
// one that the fix of a refusal names.
func applyDerivedCLIArg(table map[string]cliEnvFlag, args []string, name, eqVal string, hasEq bool, verb optionVerb) (int, derivedCLIArgOutcome) {
	spec, answer := lookupCLIEnvOrConfigFlag(table, name)
	switch answer {
	case config.CLIOptionUnspecified:
		panic("BUG: lookupCLIEnvOrConfigFlag returned an unspecified answer")
	case config.CLIOptionUnknown:
		return 0, derivedCLIArgUnmatched
	case config.CLIOptionRefused:
		spec.printRefusal()
		return 0, derivedCLIArgInvalid
	case config.CLIOptionSettable:
		// Parsed and recorded below.
	}
	setCLI := env.SetCLI
	if spec.secret {
		setCLI = env.SetCLISecret
	}

	if spec.typ == env.TypeBool {
		if spec.negate {
			if hasEq {
				fmt.Fprintln(os.Stderr, opererr.New(name+" does not take a value",
					"negated boolean options disable the setting without a value", verb.fix(name)).Error())
				return 0, derivedCLIArgInvalid
			}
			setCLI(spec.key, booleanTextFalse)
			return 1, derivedCLIArgApplied
		}
		val := booleanTextTrue
		if hasEq {
			if !parseCLIBool(eqVal) {
				fmt.Fprintln(os.Stderr, opererr.New(name+" "+shownOptionValue(eqVal, spec.secret)+" is not a boolean",
					"expected true/false, yes/no, on/off, enable/disable, or 1/0", verb.fix(name+"=true")).Error())
				return 0, derivedCLIArgInvalid
			}
			val = eqVal
		}
		// The boolean of a container that holds a secret is no secret itself.
		if spec.secret && !spec.configPath {
			warnSecretCLIFlag(name, spec.key)
		}
		setCLI(spec.key, val)
		return 1, derivedCLIArgApplied
	}

	val, n, valid := consumeOptionValue(args, name, eqVal, hasEq, spec.secret, verb)
	if !valid {
		return 0, derivedCLIArgInvalid
	}
	if spec.configPath {
		if err := config.ValidateCLIConfigFlagValue(spec.key, val); err != nil {
			ex := config.CLIConfigFlagExample(spec.key)
			if ex == "" {
				ex = "<valid-value>"
			} else if strings.ContainsAny(ex, " \t") {
				ex = strconv.Quote(ex)
			}
			problem := name + " " + shownOptionValue(val, spec.secret) + " is invalid"
			if spec.secret {
				// The reason can quote a part of the value, so it stays out too.
				problem += ", and the reason is hidden with it"
			} else {
				problem += ": " + err.Error()
			}
			fmt.Fprintln(os.Stderr, opererr.New(problem,
				"the value does not satisfy the YANG configuration constraint for "+spec.key,
				verb.fix(name+" "+ex)).Error())
			return 0, derivedCLIArgInvalid
		}
	} else if !validateEnvFlagValue(name, spec.key, spec.typ, val, spec.secret, verb) {
		return 0, derivedCLIArgInvalid
	}
	if spec.secret {
		warnSecretCLIFlag(name, spec.key)
	}
	setCLI(spec.key, val)
	return n, derivedCLIArgApplied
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
//
// An option is named without the value typed after its `=`: a misspelled option
// is known to no schema, so nothing says whether its value is a secret.
func unknownRootWord(arg string, known []string) *opererr.Error {
	if strings.HasPrefix(arg, "-") {
		arg, _, _ = strings.Cut(arg, "=")
	}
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
