// Design: docs/architecture/core-design.md — interactive CLI
// Related: ../../../../cmd/ze/internal/cmdutil/cmdutil.go — shared command utilities (uses BuildCommandTree)
//
// Package cli provides the ze cli subcommand.
package client

// plugin/all is GENERATED (internal/le/plugin/imports/pluginimports.go) and blank-
// imports every schema, RPC command, and plugin package -- including the
// verb/cmd packages this file used to enumerate by hand. Never re-add
// per-package blank imports here; regenerate with `make generate`.
import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/sys/unix"

	unicli "github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
	cmd "github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	pingcmd "github.com/ze-software/ze/internal/component/ping/cmd" // init() registers ping RPCs; NewPingSession used below
	"github.com/ze-software/ze/internal/component/plugin"
	_ "github.com/ze-software/ze/internal/component/plugin/all"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	resolvecli "github.com/ze-software/ze/internal/component/resolve/cli"
	traceroutecmd "github.com/ze-software/ze/internal/component/traceroute/cmd" // init() registers traceroute RPCs; NewTracerouteSession used below
	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Run executes the cli subcommand with the given arguments.
// Returns exit code.
func Run(args []string) int {
	// Check for help first
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		usage()
		return 0
	}

	// Check for subsystem prefix (e.g., "ze cli bgp ...")
	if len(args) > 0 && args[0] == "bgp" {
		return runBGP(args[1:])
	}

	// Default: BGP subsystem (only one for now)
	return runBGP(args)
}

func usage() {
	formatDescription := formatHelpDescription(
		"the daemon's environment cli format default",
	)
	pipeSections := pipeHelpSections()
	sections := make([]helpfmt.HelpSection, 0, 2+len(pipeSections))
	sections = append(
		sections,
		helpfmt.HelpSection{Title: "Subsystems", Entries: []helpfmt.HelpEntry{
			{Name: "bgp", Desc: "BGP daemon (default)"},
		}},
		helpfmt.HelpSection{Title: "Options", Entries: []helpfmt.HelpEntry{
			{Name: "-c <command>", Desc: "Execute single command and exit (like ssh -c)"},
			{Name: "--format <format>", Desc: formatDescription},
			{Name: "--ai-profile <name>", Desc: flagAIProfileDesc},
			{Name: flagNoAIName, Desc: flagNoAIDesc},
			{Name: "--ai-endpoint <url>", Desc: flagAIEndpointDesc},
			{Name: "--ai-model <model>", Desc: flagAIModelDesc},
		}},
	)
	sections = append(sections, pipeSections...)
	p := helpfmt.Page{
		Command:   "ze cli",
		ShortHelp: "Interactive CLI for Ze daemons",
		Usage:     []string{"ze cli [subsystem] [options]"},
		Sections:  sections,
		Examples: []string{
			"ze cli                           Interactive BGP CLI",
			"ze cli bgp                       Interactive BGP CLI (explicit)",
			`ze cli -c "show bgp peer"        Execute command and exit`,
			`ze cli -c "show version"         One-shot command`,
		},
	}
	p.WriteErr()
}

// formatOperatorNames returns the mutually exclusive rendering format operators
// in catalog order.
func formatOperatorNames() []string {
	var names []string
	for _, op := range cmd.PipeOperatorCatalog() {
		if !op.Renders() {
			continue
		}
		names = append(names, op.Name)
	}
	return names
}

func formatHelpDescription(defaultDescription string) string {
	var description textbuf.Buffer
	description.Str("Output format: ").Join(formatOperatorNames(), ", ").
		Str(" (default: ").Str(defaultDescription).Byte(')')
	return description.String()
}

func pipeHelpSections() []helpfmt.HelpSection {
	classes := []struct {
		class cmd.PipeClass
		title string
	}{
		{class: cmd.ClassGlobal, title: "Global pipe operators"},
		{class: cmd.ClassData, title: "Data pipe operators (when the answer has rows)"},
		{class: cmd.ClassStream, title: "Stream pipe operators (when the command keeps answering)"},
	}
	sections := make([]helpfmt.HelpSection, 0, len(classes))
	var label textbuf.Buffer
	for _, group := range classes {
		entries := make([]helpfmt.HelpEntry, 0)
		for _, op := range cmd.PipeOperatorCatalog() {
			if op.Class != group.class {
				continue
			}
			label.Reset(64)
			label.Str("<command> | ").Str(op.Name)
			if hint := op.ArgHint(); hint != "" {
				label.Byte(' ').Str(hint)
			}
			name := label.String()

			label.Reset(64)
			label.Str(op.Description)
			if op.LocalOnly {
				label.Str(" (local process only)")
			}
			entries = append(entries, helpfmt.HelpEntry{Name: name, Desc: label.String()})
		}
		sections = append(sections, helpfmt.HelpSection{Title: group.title, Entries: entries})
	}
	return sections
}

// CommandFunc dispatches a CLI command and carries completion to the UI writer.
type CommandFunc func(command string) (unicli.CommandOutput, error)

// RunAttached starts an interactive CLI session using a direct dispatch
// function (no SSH). Called by `ze start --cli` after the daemon is ready.
// The editor gives the console config mode, reached by typing `configure`.
// A nil editor leaves the command-only console, which refuses `configure`.
// The caller builds the editor, because this package is transport and has no
// config storage of its own.
func RunAttached(dispatch CommandFunc, ed *unicli.Editor, registered func(string) bool, refusal ...plugin.RefusedLineReporter) int {
	return runInteractiveWithDispatch(dispatch, ed, registered, refusal...)
}

// NewAttachedModel exports attached-console model construction with optional
// daemon refusal reporting for in-tree integration tests.
func NewAttachedModel(dispatch CommandFunc, executor unicli.CommandExecutor, ed *unicli.Editor, registered func(string) bool, refusal ...plugin.RefusedLineReporter) (unicli.Model, error) {
	return newAttachedModel(dispatch, executor, ed, registered, refusal...)
}

// newAttachedModel assembles the model the attached console runs. The executor
// is installed before the opening mode is selected, which is the order
// SetStartMode requires.
//
// The console opens operational whichever model it is, so an editor changes
// what `configure` reaches and nothing else about the first screen.
//
// The error is the YANG loader's refusal of the schema: with no command tree
// there is nothing to complete against, and the caller reports it.
func newAttachedModel(dispatch CommandFunc, executor unicli.CommandExecutor, ed *unicli.Editor, registered func(string) bool, refusal ...plugin.RefusedLineReporter) (unicli.Model, error) {
	cmdTree, err := BuildRuntimeTreeFromDispatch(dispatch)
	if err != nil {
		return unicli.Model{}, err
	}
	var m unicli.Model
	if ed == nil {
		m = unicli.NewCommandModel(unicli.FilesystemAuthorityOperatorLocal)
	} else {
		m, err = unicli.NewModel(ed, unicli.FilesystemAuthorityOperatorLocal)
		if err != nil {
			slogutil.Logger("cli.attach").Warn("config editor unavailable", "error", err)
			m = unicli.NewCommandModel(unicli.FilesystemAuthorityOperatorLocal)
		}
	}
	m.SetCommitOrigin(sourceaccess.LocalCommitOrigin())
	m.SetCommandExecutor(executor)
	m.SetRegisteredOperational(registered)
	if len(refusal) > 0 {
		if refusal[0] != nil {
			m.SetRefusalReporter(refusal[0])
		}
	}
	m.SetStartMode(unicli.ModeOperational)
	// A console that ended without committing left its pending changes behind:
	// the next one opens on the offer to resume them.
	m.OfferResume()
	m.SetCommandCompleter(unicli.NewCommandCompleter(cmdTree))
	injectViewFactories(&m, func() (func() (string, error), error) {
		return func() (string, error) {
			// The dashboard reads the speaker figures beside the "peers" rows
			// (parseDashboardSnapshot), which bare `show bgp` answers.
			output, err := dispatch("show bgp")
			if output.TransportComplete != nil {
				defer output.TransportComplete()
			}
			return output.Text, err
		}, nil
	})
	return m, nil
}

func runInteractiveWithDispatch(dispatch CommandFunc, ed *unicli.Editor, registered func(string) bool, refusal ...plugin.RefusedLineReporter) int {
	return runInteractiveWithProgram(dispatch, ed, registered, runAttachedProgram, refusal...)
}

// runInteractiveWithProgram owns every successfully constructed attached model.
// The terminal runner borrows it; this owner MUST close it before returning to
// the caller that releases the editor/store, including terminal startup refusal.
func runInteractiveWithProgram(dispatch CommandFunc, ed *unicli.Editor, registered func(string) bool, run func(*unicli.Model) error, refusal ...plugin.RefusedLineReporter) int {
	executor := unicli.CommandExecutor(dispatch)

	m, err := newAttachedModel(dispatch, executor, ed, registered, refusal...)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // one-shot error to stderr
		return 1
	}
	defer func() {
		m.Close() //nolint:errcheck // Best-effort terminal cleanup of the latest model.
	}()
	m.SetHistory(unicli.NewHistory(statestore.Store(), os.Getenv("USER")))
	if tf := unicli.OpenTranscriptFile(strconv.Itoa(os.Getpid())); tf != nil {
		m.SetTranscript(unicli.NewTranscriptWriter(tf, os.Getenv("USER"), "local"))
	}

	if err := run(&m); err != nil {
		if errors.Is(err, tea.ErrProgramPanic) {
			crashlog.HandleCaughtPanic(err)
		}
		var tb textbuf.Buffer
		tb.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // Terminal error report.
		return 1
	}
	return 0
}

// runAttachedProgram borrows the owner's model for the terminal program.
func runAttachedProgram(m *unicli.Model) error {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("open /dev/tty: %w", err)
	}
	defer tty.Close() //nolint:errcheck // best-effort cleanup

	// Redirect daemon stdout/stderr to /dev/null while the TUI runs.
	// Without this, slog and fmt.Println writes hit the same terminal
	// as Bubble Tea, injecting bytes mid-frame and corrupting the display.
	restoreOutput := silenceDaemonOutput()
	defer restoreOutput()

	_, runErr := tea.NewProgram(*m, tea.WithInput(tty), tea.WithOutput(tty)).Run()
	return runErr
}

// silenceDaemonOutput redirects fd 1 (stdout) and fd 2 (stderr) to /dev/null.
// Returns a function that restores the original fds.
// Bubble Tea writes through its own /dev/tty handle, so it is unaffected.
func silenceDaemonOutput() func() {
	savedOut, outErr := syscall.Dup(1)
	savedErr, errErr := syscall.Dup(2)
	if outErr != nil || errErr != nil {
		return func() {}
	}

	devNull, nullErr := syscall.Open(os.DevNull, os.O_WRONLY, 0)
	if nullErr != nil {
		syscall.Close(savedOut) //nolint:errcheck // cleanup
		syscall.Close(savedErr) //nolint:errcheck // cleanup
		return func() {}
	}

	unix.Dup2(devNull, 1)  //nolint:errcheck // best-effort redirect
	unix.Dup2(devNull, 2)  //nolint:errcheck // best-effort redirect
	syscall.Close(devNull) //nolint:errcheck // fd already duped

	return func() {
		unix.Dup2(savedOut, 1)  //nolint:errcheck // restore
		unix.Dup2(savedErr, 2)  //nolint:errcheck // restore
		syscall.Close(savedOut) //nolint:errcheck // cleanup
		syscall.Close(savedErr) //nolint:errcheck // cleanup
	}
}

func runSSHInteractiveSession(creds sshclient.Credentials, remote string, aiCfg *sshclient.AIForwardConfig) int {
	if err := sshclient.RunInteractiveWithAI(creds, "", true, aiCfg); err != nil {
		if dialErr, ok := errors.AsType[*sshclient.InteractiveDialError](err); ok && remote != "" {
			if code, ended := endFailedAsk("", remote, creds, dialErr.Unwrap()); ended {
				return code
			}
		}
		fmt.Fprintf(os.Stderr, "error: interactive session: %v\n", err)
		return 1
	}
	return 0
}

func runLocalInteractiveSession(creds sshclient.Credentials, remote string, aiCfg *sshclient.AIForwardConfig) int {
	err := RunLocalInteractiveSession(context.Background(), creds, LocalSessionOptions{
		AIConfig: aiCfg,
	})
	if err == nil {
		return 0
	}
	if errors.Is(err, sshclient.ErrCLISubsystemUnsupported) {
		if _, ok := errors.AsType[*opererr.Error](err); !ok {
			fix := "ze ssh"
			if remote != "" {
				var fixBuf textbuf.Buffer
				fix = fixBuf.Str("ze ssh --remote ").Str(remote).String()
			}
			err = opererr.Wrap(
				err,
				"the remote daemon does not support the ze-cli SSH subsystem",
				"the router rejected the ze-cli subsystem request; it is running an older Ze release that renders the CLI on the server",
				fix,
			)
		}
		var tb textbuf.Buffer
		tb.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return 1
	}
	if dialErr, ok := errors.AsType[*sshclient.InteractiveDialError](err); ok {
		if code, ended := endFailedAsk("", remote, creds, dialErr.Unwrap()); ended {
			return code
		}
	}
	var tb textbuf.Buffer
	tb.Str("error: interactive session: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
	return 1
}

// runOfflineFallback serves a read-only command in-process after the local
// daemon did not answer it, if an offline fallback was registered for that
// command path (via cmd.RegisterOfflineDataFallback). Returns the command's exit
// code and true when it handled the command; false lets the caller print its
// own refusal. The fallback registry is separate from the local command
// registry, so a fallback is reached only through this route and never shadows
// the daemon command while the daemon answers.
//
// The whole line, pipe chain included, goes to cmd.ServeOfflineDataWithOptions
// (route R7): it judges the arguments against the model as the daemon would,
// hands the fallback the pipe operations its command declares, and renders the
// answer through the rest of the chain.
//
// unanswered answers why the daemon did not answer. It is a function because
// learning the cause probes the daemon's listener, which a command with no
// fallback has no use for; the fallback is handed its answer, so its refusal
// or the note after its answer names the real cause (daemon_unanswered.go).
//
// remote is the --remote address, empty for the local daemon. A fallback
// answers from this host's own files, so it never stands in for a daemon on
// another host: its answer would be this host's, read as the other's.
func runOfflineFallback(command, remote string, unanswered func() cmd.DaemonUnanswered) (int, bool) {
	if command == "" {
		return 0, false
	}
	if remote != "" {
		return 0, false
	}
	answer, code, served := cmd.ServeOfflineDataWithOptions(command, "", localRenderOptions(), unanswered)
	if !served {
		return 0, false
	}
	return emitLocalResult(command, answer, code, nil), true
}

type sshAIFlagValues struct {
	user       string
	remote     string
	aiProfile  string
	noAI       bool
	aiEndpoint string
	aiModel    string
}

func (v sshAIFlagValues) interactiveOpts(commandPrefix string) interactiveCLIOpts {
	return interactiveCLIOpts{
		CommandPrefix: commandPrefix,
		User:          v.user,
		Remote:        v.remote,
		AI: aiCLIOptions{
			Profile:  v.aiProfile,
			NoAI:     v.noAI,
			Endpoint: v.aiEndpoint,
			Model:    v.aiModel,
		},
	}
}

// runSSH executes the `ze ssh` root command, opening the server-hosted
// interactive SSH PTY terminal with the same connection and AI flags as `ze cli`
// (without -c single-command execution).
func runSSH(args []string) int {
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		sshUsage()
		return 0
	}

	fs := flag.NewFlagSet("ssh", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var flags sshAIFlagValues
	fs.StringVar(&flags.user, "user", "", flagUserDesc)
	fs.StringVar(&flags.user, "u", "", flagUserShortDesc)
	fs.StringVar(&flags.remote, "remote", "", flagRemoteDesc)
	fs.StringVar(&flags.remote, "host", "", flagHostDesc)
	fs.StringVar(&flags.aiProfile, "ai-profile", "", flagAIProfileDesc)
	fs.BoolVar(&flags.noAI, "no-ai", false, flagNoAIDesc)
	fs.StringVar(&flags.aiEndpoint, "ai-endpoint", "", flagAIEndpointDesc)
	fs.StringVar(&flags.aiModel, "ai-model", "", flagAIModelDesc)

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			sshUsage()
			return 0
		}
		if isUndefinedFlag(err, "-c") {
			refusal := opererr.New(
				"ze ssh does not support single-command execution with -c",
				"ze ssh opens a server-hosted interactive SSH PTY terminal; single-command execution runs through ze cli -c",
				`ze cli -c "<command>"`,
			)
			var tb textbuf.Buffer
			tb.Str("error: ").Err(refusal).Byte('\n').StdErr() //nolint:errcheck // CLI error
			return 1
		}
		refusal := opererr.New(
			"invalid option for ze ssh",
			err.Error(),
			"ze ssh --help",
		)
		var tb textbuf.Buffer
		tb.Str("error: ").Err(refusal).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return 1
	}
	if fs.NArg() > 0 {
		refusal := opererr.New(
			"ze ssh takes no positional arguments",
			"specify the target daemon with --remote <host[:port]> or omit it for the local daemon",
			"ze ssh --remote <host[:port]>",
		)
		var tb textbuf.Buffer
		tb.Str("error: ").Err(refusal).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return 1
	}

	return runInteractiveCLI(flags.interactiveOpts("ssh"))
}

func isUndefinedFlag(err error, flagName string) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "flag provided but not defined: "+flagName)
}

func sshUsage() {
	p := helpfmt.Page{
		Command:   "ze ssh",
		ShortHelp: "Server-hosted interactive SSH terminal for Ze daemons",
		Usage:     []string{"ze ssh [options]"},
		Sections: []helpfmt.HelpSection{
			{Title: "Options", Entries: []helpfmt.HelpEntry{
				{Name: "--user, -u <name>", Desc: flagUserDesc},
				{Name: "--remote, --host <host[:port]>", Desc: flagRemoteDesc},
				{Name: "--ai-profile <name>", Desc: flagAIProfileDesc},
				{Name: flagNoAIName, Desc: flagNoAIDesc},
				{Name: "--ai-endpoint <url>", Desc: flagAIEndpointDesc},
				{Name: "--ai-model <model>", Desc: flagAIModelDesc},
			}},
		},
		Examples: []string{
			"ze ssh                           Interactive SSH terminal to local daemon",
			"ze ssh --remote router --user admin",
		},
	}
	p.WriteErr()
}

type interactiveCLIOpts struct {
	CommandPrefix string
	User          string
	Remote        string
	AI            aiCLIOptions
}

func ensureRemoteOfflineDNS(commandPrefix, remote string) (func(), bool) {
	if remote == "" {
		return func() {}, true
	}
	var subCmd textbuf.Buffer
	subCmd.Str(commandPrefix).Str(" --host ").Str(remote)
	var addrCmd textbuf.Buffer
	addrCmd.Str("ze ").Str(commandPrefix).Str(" --host 192.0.2.1")
	cleanupDNS, dnsErr := resolvecli.EnsureOfflineDNS(resolvecli.OfflineDNSOptions{
		OfflineCommand:        subCmd.String(),
		OfflineAddressCommand: addrCmd.String(),
	})
	if dnsErr != nil {
		var tb textbuf.Buffer
		tb.Str("error: ").Err(dnsErr).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return nil, false
	}
	return cleanupDNS, true
}

func loadTargetCredentials(user, remote string) (sshclient.Credentials, error) {
	if remote == "" {
		return sshclient.LoadCredentialsWithFlags(user)
	}
	host, port := parseRemote(remote)
	return sshclient.LoadCredentialsForRemote(user, host, port)
}

func lookupRemoteHostError(remote string) error {
	if remote == "" {
		return nil
	}
	remoteHost, _ := parseRemote(remote)
	if !network.HostRequiresDNS(remoteHost) {
		return nil
	}
	if network.CurrentDNSClient() != nil {
		return nil
	}
	_, lookupErr := network.LookupHost(context.Background(), remoteHost)
	return lookupErr
}

func runInteractiveCLI(opts interactiveCLIOpts) int {
	aiCfg, aiEnabled, aiErr := loadAndResolveAI(opts.AI)
	if aiErr != nil {
		var tb textbuf.Buffer
		tb.Str("error: ").Err(aiErr).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return 1
	}
	if !aiEnabled {
		aiCfg = nil
	}

	cleanupDNS, ok := ensureRemoteOfflineDNS(opts.CommandPrefix, opts.Remote)
	if !ok {
		return 1
	}
	defer cleanupDNS()

	creds, err := loadTargetCredentials(opts.User, opts.Remote)
	if err != nil {
		if lookupErr := lookupRemoteHostError(opts.Remote); lookupErr != nil {
			var tb textbuf.Buffer
			tb.Str("error: ").Err(lookupErr).Byte('\n').StdErr() //nolint:errcheck // CLI error
			return 1
		}
		var tb textbuf.Buffer
		tb.Str("error: ").Err(sshclient.CredentialsUnavailable(err)).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return 1
	}

	if opts.CommandPrefix == "ssh" {
		// A remote PTY authenticates its own connection. Probing with an exec
		// channel on a second connection would make the router verify the same
		// password twice before the operator can use the terminal.
		if opts.Remote != "" {
			return runSSHInteractiveSession(creds, opts.Remote, aiCfg)
		}

		client := newCLIClient(creds)
		if _, err := client.SendCommand("show version"); err != nil {
			if code, ended := endFailedAsk("", "", creds, err); ended {
				return code
			}
		}
		return runSSHInteractiveSession(creds, "", aiCfg)
	}

	return runLocalInteractiveSession(creds, opts.Remote, aiCfg)
}

// runBGP runs the BGP CLI using the unified cli.Model.
func runBGP(args []string) int {
	fs := flag.NewFlagSet("cli", flag.ExitOnError)
	runCmd := fs.String("c", "", flagCDesc)
	// Empty means "no override": the daemon renders in its configured default
	// (environment cli format default). The client cannot resolve that default
	// itself, because nothing on this startup path loads the configuration.
	format := fs.String(
		"format",
		"",
		formatHelpDescription("the daemon's configured format"),
	)
	var flags sshAIFlagValues
	fs.StringVar(&flags.user, "user", "", flagUserDesc)
	fs.StringVar(&flags.user, "u", "", flagUserShortDesc)
	fs.StringVar(&flags.remote, "remote", "", flagRemoteDesc)
	fs.StringVar(&flags.remote, "host", "", flagHostDesc)
	fs.StringVar(&flags.aiProfile, "ai-profile", "", flagAIProfileDesc)
	fs.BoolVar(&flags.noAI, "no-ai", false, flagNoAIDesc)
	fs.StringVar(&flags.aiEndpoint, "ai-endpoint", "", flagAIEndpointDesc)
	fs.StringVar(&flags.aiModel, "ai-model", "", flagAIModelDesc)

	if err := fs.Parse(args); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	if *runCmd == "" {
		return runInteractiveCLI(flags.interactiveOpts("cli"))
	}

	// A command served in THIS process needs no daemon and no credentials, so
	// it is answered before either is asked for. It used to reach the pipe
	// layer on no surface: `ze cli -c "show env list | json"` answered
	// `unknown command`, because YANG declares a wire method for it that no
	// daemon handler implements.
	input := commandWithFormat(*runCmd, *format)
	if answer, code, served := cmd.ServeLocalWithOptions(input, "", localRenderOptions()); served {
		tw := openOneShotTranscript("local")
		defer tw.Close() //nolint:errcheck // best-effort transcript; nil is a no-op
		return emitLocalResult(input, answer, code, tw)
	}

	cleanupDNS, ok := ensureRemoteOfflineDNS("cli", flags.remote)
	if !ok {
		return 1
	}
	defer cleanupDNS()

	// Load SSH credentials to connect to daemon
	creds, err := loadTargetCredentials(flags.user, flags.remote)
	if err != nil {
		if lookupErr := lookupRemoteHostError(flags.remote); lookupErr != nil {
			var tb textbuf.Buffer
			tb.Str("error: ").Err(lookupErr).Byte('\n').StdErr() //nolint:errcheck // CLI error
			return 1
		}
		// No usable credentials means this process cannot ask the daemon; it
		// does not say whether a daemon runs. A read-only command that
		// registered an in-process fallback is served locally, so host-local
		// data stays readable, and the fallback is handed where the walk to
		// the daemon stops: nothing listens, or a daemon listens and this
		// account holds no credentials for it.
		if code, served := runOfflineFallback(commandWithFormat(*runCmd, *format), flags.remote, func() cmd.DaemonUnanswered {
			return unansweredWithoutCredentials(*runCmd, err)
		}); served {
			return code
		}
		fmt.Fprintf(os.Stderr, "error: %v\n", sshclient.CredentialsUnavailable(err))
		return 1
	}

	client := newCLIClient(creds)

	// Verify daemon is reachable before entering interactive mode.
	// An authorization refusal proves the daemon is running -- only treat
	// connection-level failures as unreachable. A profile that denies `show
	// version` must not send the operator to the offline fallback with
	// "cannot reach the daemon".
	if _, err := client.SendCommand("show version"); err != nil {
		if code, ended := endFailedAsk(commandWithFormat(*runCmd, *format), flags.remote, creds, err); ended {
			return code
		}
	}

	return client.runOne(*runCmd, *format)
}

// endFailedAsk answers what runBGP does when its first request to the daemon
// creds name failed with err. ended is false for the one failure that proves
// the daemon answers and leaves the session usable, an authorization refusal
// of `show version`: the caller then goes on. Every other failure ends the
// run with the exit code answered, after one of three things was printed.
//
// A refused login proves the daemon runs: it answered and refused these
// credentials. The offline fallback stands in only for a daemon that gave no
// answer, so it is not consulted, and the refusal names the login, never a
// start. Any other failure is a daemon that did not answer: a command with an
// offline fallback is served by it, handed why (nothing listens, or something
// listens and the connection to it failed); a command with none gets
// daemonUnreachable. command and remote are the -c and --remote values.
func endFailedAsk(command, remote string, creds sshclient.Credentials, err error) (code int, ended bool) {
	if refused, ok := errors.AsType[*sshclient.LoginRefused](err); ok {
		var tb textbuf.Buffer
		tb.Str("error: ").Str(sshclient.LoginRefusal(refused).Error()).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return 1, true
	}
	if strings.Contains(err.Error(), plugin.UnauthorizedMessage) {
		return 0, false
	}
	// The fallback registry is consulted ONLY after a failed ask, so it never
	// shadows the daemon command when the daemon answers.
	if code, served := runOfflineFallback(command, remote, func() cmd.DaemonUnanswered {
		return unansweredAfterConnect(command, creds.Host, creds.Port, err)
	}); served {
		return code, true
	}
	var tb textbuf.Buffer
	tb.Str("error: ").Err(daemonUnreachable(creds.Host, creds.Port, err)).Byte('\n').StdErr() //nolint:errcheck // CLI error
	return 1, true
}

// RunReached runs one command on the daemon creds log in to, as `ze cli -c`
// runs it once the daemon is known to listen: the same streaming, transcript,
// rendering and exit code. It is the route of `ze <verb> <path>` for a path
// this binary's command tree does not hold (an external plugin's command),
// whose caller already walked to the daemon (sshclient.ReachDaemon).
//
// notUnderstood answers when the daemon says the command text names no
// command it holds either, with the daemon's own text, before anything is
// printed: the caller then gives the refusal the path earns with no daemon.
func RunReached(creds sshclient.Credentials, command, format string, notUnderstood func(message string) int) int {
	client := newCLIClient(creds)
	client.notUnderstood = notUnderstood
	return client.runOne(command, format)
}

// cliClient handles communication with the daemon via SSH exec.
type cliClient struct {
	creds sshclient.Credentials
	// send is the SSH exec transport. It is a field rather than a direct call
	// for one reason: a test reads the exact command string a caller put on
	// the channel, `| raw` included, and opens no connection to do it.
	// Every production client comes from newCLIClient. The zero value carries
	// no transport, so a caller MUST NOT build this struct by hand outside a
	// test.
	send func(sshclient.Credentials, string) (string, error)
	// stream is the SSH exec transport for an answer written to the operator
	// as it arrives. It is a separate field from send because it answers a
	// different question: send returns the whole answer to a caller that
	// parses it, and stream writes the answer to a terminal and returns what
	// the answer turned out to be. A test substitutes either one.
	stream func(sshclient.Credentials, string, io.Writer) (sshclient.Answer, error)
	// monitorStream owns a monitor's callback lifecycle. A test substitutes it
	// to drive event and transport failures without a daemon. Ending the
	// context ends the stream, and the function then answers context.Canceled.
	monitorStream func(context.Context, sshclient.Credentials, string, func(string) error) error
	// notUnderstood, when set, answers a one-shot command the daemon says
	// names no command it holds (sshclient.Answer.NotUnderstood), in place of
	// printing the daemon's text. Only RunReached sets it; nil keeps the
	// daemon's text as the answer.
	notUnderstood func(message string) int
}

func newCLIClient(creds sshclient.Credentials) *cliClient {
	return &cliClient{
		creds: creds, send: sshclient.ExecCommand, stream: sshclient.ExecCommandStream,
		monitorStream: sshclient.StreamPresentedCommand,
	}
}

// runOne runs one command and exits: a monitor streams line by line, and
// every other command is executed once, recorded in the transcript when one
// is open.
func (c *cliClient) runOne(command, format string) int {
	// Streaming commands (bgp monitor) use StreamCommand for line-by-line output.
	if isMonitorCommand(command) {
		return c.StreamMonitor(command)
	}
	// Interactive commands without a pipe chain or --format override open a live
	// session over SSH (with PTY when stdin is a terminal, or piped without).
	// Piped or formatted invocations stay on one-shot dispatch for the bounded
	// record (AC-4).
	if format == "" && !hasPipeChain(command) && isInteractiveCommand(command) {
		return c.runInteractiveCommand(command)
	}
	tw := openOneShotTranscript(c.creds.Host + ":" + c.creds.Port)
	defer tw.Close() //nolint:errcheck // best-effort transcript; nil is a no-op
	return c.executeWithTranscript(command, format, tw)
}

// openOneShotTranscript gives local and daemon-answered commands the same file
// ownership. The caller MUST close the writer; disabled recording returns nil,
// whose Record and Close methods are no-ops.
func openOneShotTranscript(host string) *unicli.TranscriptWriter {
	file := unicli.OpenTranscriptFile(strconv.Itoa(os.Getpid()))
	return unicli.NewTranscriptWriter(file, os.Getenv("USER"), host)
}

// Execute sends a command to the daemon and prints the answer.
//
// The client does not format. The daemon holds the configuration. It is
// therefore the only process of the pair that can honor
// `environment cli format default`. It runs the whole pipe chain for the same
// reason, so one implementation renders every surface. This client sends the
// command with its pipes intact. It prints what comes back.
func (c *cliClient) Execute(command, format string) int {
	return c.execute(command, format, nil)
}

// executeWithTranscript is like Execute but also records the command and response
// to the given transcript writer. Records the original command (with pipe
// operators) for transcript fidelity, and the daemon's rendering as the answer,
// which is what the operator saw.
func (c *cliClient) executeWithTranscript(command, format string, tw *unicli.TranscriptWriter) int {
	return c.execute(command, format, tw)
}

// execute runs one command and prints its answer as the daemon writes it.
//
// Nothing is collected on the way through. The daemon streams a long answer
// record by record, and holding it here to print it in one call would spend the
// memory again at the last hop. A transcript is the one caller that needs the
// whole text, so it is the one caller that pays for a copy.
//
// A failure is reported after whatever reached the terminal, because a stream
// cannot be taken back: the operator has already read the rows that arrived,
// and the message says why the rest did not.
func (c *cliClient) execute(command, format string, tw *unicli.TranscriptWriter) int {
	// A command served in THIS process never reaches the daemon, and used to
	// reach no pipe layer either: `ze cli -c "show env list | json"` answered
	// `unknown command`, because YANG declares a wire method that no daemon
	// handler implements. Serving it here runs the operator's chain over its
	// answer, through the same pipe layer that renders a daemon answer.
	if answer, code, served := cmd.ServeLocalWithOptions(command, format, localRenderOptions()); served {
		return emitLocalResult(command, answer, code, tw)
	}

	var transcript *textbuf.Buffer
	if tw != nil {
		transcript = &textbuf.Buffer{}
	}
	out := newDaemonOutput(os.Stdout, os.Stderr, command, transcript)

	// This emitter has no command of its own: the daemon resolves the operator's
	// text against the registry and answers an unknown one.
	// le-ci-dispatch: dynamic -- command is the operator's own typed input
	answer, err := c.stream(c.creds, commandWithFormat(command, format), out)
	if err != nil {
		// A not-understood answer is the whole answer and writes nothing on
		// stdout, so nothing has reached the operator yet.
		if answer.NotUnderstood && c.notUnderstood != nil {
			return c.notUnderstood(answer.Message)
		}
		if tw != nil {
			tw.Record(command, out.Transcript())
		}
		closeErr := out.CloseFailure()
		writeLocalDiagnostic(answer.Warnings)
		var failure textbuf.Buffer
		if closeErr != nil {
			// A destination failure is evidence beside the command's failure,
			// not a new remedy. Keep the producer's exact error and fix last.
			failure.Str("command output could not be completed: ").Err(closeErr).Byte('\n')
		}
		failure.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // one-shot error to stderr
		return 1
	}
	// A warning about the answer goes to stderr, where `ze <command>` prints
	// the same lines, so the payload on stdout stays what a pipe reads.
	writeLocalDiagnostic(answer.Warnings)
	// A warning verdict need not carry diagnostic text. Show its label without
	// inventing a producer warning or changing the completed command's result.
	if answer.Warnings == "" {
		if answer.Verdict == rpc.VerdictWarning {
			writeLocalDiagnostic("Warning")
		}
	}
	// The transcript is taken before Close, so it holds the rendering and not
	// the newline that ends the terminal line, nor the OK that stands in for an
	// answer of nothing. That is what a transcript has always recorded.
	if tw != nil {
		tw.Record(command, out.Transcript())
	}
	if closeErr := out.Close(); closeErr != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", closeErr)
		return 1
	}
	// The daemon runs the operator's pipe chain, and a chain the answer's shape
	// cannot support is refused AFTER the command has run: the refusal then
	// arrives as the answer itself. daemonOutput has already sent it to stderr,
	// and the status is what a script reads, so it says refused here. This is
	// the reading emitLocalResult does for a locally served answer.
	if out.Refused() {
		return 1
	}
	return 0
}

// emitLocalResult prints a locally served ANSWER on stdout and answers the exit
// code the handler chose. Transcripts keep the same command and result.
//
// The ANSWER and the CODE are independent (command.LocalDataHandler): the code
// carries the verdict and the payload carries the evidence, so `show config validation`
// answers the diagnostics of a config it rejects AND exits 1. Routing on the
// code sent that payload to stderr, where no pipe operator can reach it, and
// `| json`, `| yaml` and `| table` are three renderings of one payload
// (ai/rules/cli.md). A handler with nothing to say returned a nil payload, which
// arrives here as the empty string: command.ServeLocal already printed the
// reason the handler returned (LocalAnswer.Diagnostic) on stderr, and
// WriteAnswer prints nothing for it. A failed write of the answer exits 1
// whatever the handler's code, as the `ze <verb>` route does: the answer did
// not reach the operator whole, and WriteAnswer has said so on stderr in the
// phrase runOne uses when the daemon route's output could not be completed.
func emitLocalResult(input, answer string, code int, tw *unicli.TranscriptWriter) int {
	if tw != nil {
		tw.Record(input, answer)
	}
	// A pipe failure is a diagnostic about the operator's own chain, not an
	// answer to their question, so it is the one local result stdout never sees.
	if cmd.IsPipeError(answer) {
		writeLocalDiagnostic(answer)
		return 1
	}
	if err := cmd.WriteAnswer(answer); err != nil {
		return 1
	}
	return code
}

// stdoutTerminalWidth returns the width in columns of the screen stdout
// reaches, a pager's included (cliio.ScreenWidth), or 0 when there is none.
func stdoutTerminalWidth() int {
	width, known := cliio.ScreenWidth()
	// refuse-by-default: guards localRenderOptions -- output with no screen keeps unbounded horizontal width (0).
	if !known {
		return 0
	}
	return width
}

func localRenderOptions() cmd.RenderOptions {
	return cmd.RenderOptions{Width: stdoutTerminalWidth()}
}

func writeLocalDiagnostic(answer string) {
	if answer == "" {
		return
	}
	os.Stderr.WriteString(answer) //nolint:errcheck // CLI diagnostic
	if strings.HasSuffix(answer, "\n") {
		return
	}
	os.Stderr.WriteString("\n") //nolint:errcheck // CLI diagnostic
}

// commandWithFormat appends the --format flag to the command as a format pipe,
// so the daemon applies it. The flag needs no field on the wire. The pipe
// grammar already names every format. Routing the flag through it keeps one
// implementation deciding the format of every surface.
//
// A format operator the command already names is the operator's own choice,
// and it outranks the flag. `show bgp peer | json compact` is that shape.
// The flag says what to do when the command asks for nothing, and nothing more.
// Without that precedence a `--format yaml` re-renders the JSON the pipe just
// produced. Every consumer that asked for JSON on the command line then got
// YAML with exit code 0 (plan/journal/silent-fall-through.md, 2026-08-14).
//
// An unknown format reaches the daemon as an unknown pipe operator, which
// ValidatePipes refuses with a message naming it.
func commandWithFormat(command, format string) string {
	if format == "" || cmd.HasFormatPipe(command) {
		return command
	}
	var tb textbuf.Buffer
	return tb.Str(command).Str(" | ").Str(format).String()
}

// SendCommand sends a command to the daemon via SSH exec. It returns the
// answer as an operator would see it. The daemon has already applied the pipe
// chain and the configured default format.
func (c *cliClient) SendCommand(command string) (string, error) {
	return c.send(c.creds, command)
}

// sendCommandRaw sends a command and returns the dispatcher's JSON, whatever
// format the operator configured. Every caller in this package that PARSES the
// answer uses this. See sshclient.ExecCommandRaw for why.
func (c *cliClient) sendCommandRaw(command string) (string, error) {
	return c.send(c.creds, sshclient.RawCommand(command))
}

// isMonitorCommand returns true if the command is a streaming monitor command.
func isMonitorCommand(command string) bool {
	return plugindispatch.IsStreamingCommand(command)
}

func isInteractiveCommand(command string) bool {
	return plugindispatch.IsInteractiveCommand(command)
}

func hasPipeChain(input string) bool {
	_, pipeAt, err := cmd.ScanExecution(input)
	// refuse-by-default: guards cliClient.runOne -- malformed command lines fall through to one-shot dispatch so the daemon reports the syntax error.
	if err != nil {
		return false
	}
	return pipeAt >= 0
}

func (c *cliClient) runInteractiveCommand(command string) int {
	ctx, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stopSignals()
	code, err := sshclient.ExecInteractiveCommand(ctx, c.creds, command, os.Stdin, os.Stdout, os.Stderr)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI diagnostic
		return 1
	}
	return code
}

// StreamMonitor runs a streaming monitor command and prints each event.
//
// The line goes to the daemon as typed, with the rendering key set
// (sshclient.StreamPresentedCommand): the daemon accounts and authorizes the
// typed line, hands the monitor its declared operations and applies every
// operation before the presentation suffix, a `| match` included. This client
// applies only that suffix (cmd.PresentStreamSuffix): the format typed, or
// the monitor event formatter, and `| save`, which writes the operator's own
// file. It reads the catalog alone, so it never refuses an operation name it
// does not know: the daemon classifies.
//
// A monitor never ends on its own, so an interrupt or a terminate signal is
// the operator ending it, as Stop is in the interactive model: the events
// already shown are committed to every `| save` file and the exit is 0. A
// stream the daemon or the transport broke aborts the saves instead, because
// an atomic save holds a whole answer or nothing. Before this, the signal
// killed the process: no save file was ever written, and the temporary one
// stayed behind.
func (c *cliClient) StreamMonitor(command string) int {
	defaultFmt := plugindispatch.MonitorEventFormatter()
	if defaultFmt == nil {
		defaultFmt = func(s string) string { return s }
	}
	formatFn, saves, pipeErr := cmd.PresentStreamSuffix(command, defaultFmt)
	if pipeErr != "" {
		var tb textbuf.Buffer
		tb.Str("error: ").Str(pipeErr).Byte('\n').StdErr() //nolint:errcheck // CLI diagnostic
		return 1
	}

	ended, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	err := c.monitorStream(ended, c.creds, command, func(line string) error {
		formatted := formatFn(line)
		if formatted == "" {
			return nil
		}
		if _, err := fmt.Fprintln(os.Stdout, formatted); err != nil {
			return err
		}
		if err := saves.WriteString(formatted); err != nil {
			return err
		}
		return saves.WriteString("\n")
	})
	if errors.Is(err, context.Canceled) {
		// The operator ended the stream: what was shown is the answer.
		err = nil
	}
	if err != nil {
		cleanupErr := saves.Abort()
		if cleanupErr != nil {
			fmt.Fprintf(os.Stderr, "error: %v (and save cleanup failed: %v)\n", err, cleanupErr)
		} else {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
		}
		return 1
	}
	if err := saves.Commit(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func allCLIRPCs() []plugindispatch.RPCRegistration {
	return plugindispatch.AllBuiltinRPCs()
}

// yangState is everything this package derives from the YANG command schema.
// It is built on first use, once for each module set, by loadYANGState.
type yangState struct {
	// wireToPath maps a WireMethod to its shortest CLI dispatch path.
	wireToPath map[string]string
	// wireToPaths maps a WireMethod to every CLI path, aliases included.
	wireToPaths map[string][]string
	// cmdTree is the YANG command tree, with the verb containers (show, set,
	// del, ...) at the top level and their descriptions from YANG modules.
	cmdTree *Command
	// descriptions maps a CLI path to its YANG description.
	descriptions map[string]string
	// argDefs maps a CLI path to its YANG argument definitions.
	argDefs map[string][]cmd.ArgDef
	// declared is the set of ABSOLUTE CLI paths some registered built-in
	// declares: the population AbsoluteVerbPath scans, keyed for a direct
	// question rather than an inverse one, so the two cannot disagree.
	declared map[string]struct{}
}

// loadYANGState answers the YANG state of the module set yang.DefaultLoader
// answers, building it the first time that set is asked for. Safe for
// concurrent use.
//
// It is built on first use, never at package init, for two reasons. A schema
// yang.DefaultLoader refuses (an extension typo) answers a nil loader plus an
// error, and building at init handed that nil loader to BuildCommandTree, whose
// panic took down every binary importing this package, ze included. And every
// ze:command registration happens in an init() of the owning package, whose
// order across the binary is undefined, while no dispatch runs before init()
// completes, so first use is always after the last registration.
//
// A refused schema is an error on every call: yang.DefaultLoader keeps its
// refusal for the module set it refused, and every accessor returns it, so a
// caller reports the refused schema rather than answering from an empty one.
//
// The state is kept for the module set it was built from (yangStateMemo), not
// for the life of the process. `ze` builds it to route its own command line
// (yangVerbs, cmd/ze), which in the daemon is before the modules of external
// plugins are published (yang.PublishExternalModules). A state built once
// would then answer without those modules for as long as the daemon runs.
func loadYANGState() (*yangState, error) {
	resolved, err := yang.DefaultLoader()
	if err != nil {
		return nil, fmt.Errorf("cli: YANG command schema: %w", err)
	}
	yangStateMemo.mu.Lock()
	defer yangStateMemo.mu.Unlock()
	if yangStateMemo.set != resolved {
		yangStateMemo.state = buildYANGState(resolved)
		yangStateMemo.set = resolved
	}
	return yangStateMemo.state, nil
}

// yangStateMemo holds the YANG state of one module set: the one
// yang.DefaultLoader answered when the state was built. set is nil until the
// first build, and DefaultLoader never answers a nil set with no error, so the
// first call always builds. It holds one entry, as DefaultLoader does. The key
// keeps the Resolved it names reachable, so a later set never reuses its
// address.
var yangStateMemo struct {
	mu    sync.Mutex
	set   *yang.Resolved
	state *yangState
}

// buildYANGState derives from one resolved module set every map and tree this
// package serves.
func buildYANGState(resolved *yang.Resolved) *yangState {
	metadata := yang.BuildCommandMetadata(resolved)
	state := &yangState{
		wireToPath:   metadata.WireToPath,
		wireToPaths:  metadata.WireToPaths,
		cmdTree:      metadata.Tree,
		descriptions: metadata.Descriptions,
		argDefs:      metadata.ArgDefs,
		declared:     make(map[string]struct{}),
	}
	for _, reg := range allCLIRPCs() {
		for _, cliPath := range state.wireToPaths[reg.WireMethod] {
			state.declared[cliPath] = struct{}{}
		}
	}
	return state
}

// WireToPath returns the YANG-derived WireMethod to CLI dispatch path mapping.
// Used by help generation to show dispatch keys alongside RPC names.
// Returns the shortest path when multiple aliases exist for a wire method.
// The error is the YANG loader's refusal of the schema. The map is shared:
// the caller MUST NOT modify it.
func WireToPath() (map[string]string, error) {
	state, err := loadYANGState()
	if err != nil {
		return nil, err
	}
	return state.wireToPath, nil
}

// WireToPaths returns all CLI paths for each wire method (including aliases).
// The error is the YANG loader's refusal of the schema. The map is shared:
// the caller MUST NOT modify it.
func WireToPaths() (map[string][]string, error) {
	state, err := loadYANGState()
	if err != nil {
		return nil, err
	}
	return state.wireToPaths, nil
}

// YANGCommandTree returns the YANG-derived command tree with descriptions.
// The returned tree has verb containers (show, set, del, etc.) at the top level
// with descriptions from YANG modules. Used for help text generation (verb
// descriptions come from YANG, not RPC registrations). The error is the YANG
// loader's refusal of the schema. The tree is shared: the caller MUST NOT
// modify it.
func YANGCommandTree() (*Command, error) {
	state, err := loadYANGState()
	if err != nil {
		return nil, err
	}
	return state.cmdTree, nil
}

// BuildCommandTree builds the command tree from registered RPCs.
// If readOnly is true, only includes RPCs whose CLI path starts with a read-only verb (for "ze show").
// Descriptions come from the YANG command tree, not from the RPC registration.
// The error is the YANG loader's refusal of the schema.
func BuildCommandTree(readOnly bool) (*Command, error) {
	state, err := loadYANGState()
	if err != nil {
		return nil, err
	}
	rpcs := allCLIRPCs()
	infos := make([]cmd.RPCInfo, 0, len(rpcs))
	for _, reg := range rpcs {
		paths := state.wireToPaths[reg.WireMethod]
		if len(paths) == 0 {
			continue
		}
		for _, cliPath := range paths {
			isRO := plugindispatch.IsReadOnlyPath(cliPath)
			if readOnly && !isRO {
				continue
			}
			infos = append(infos, cmd.RPCInfo{
				CLICommand: cliPath,
				ReadOnly:   isRO,
			})
		}
	}
	tree := cmd.BuildTree(infos, false) // readOnly already filtered above
	// Merge both help texts from the YANG command tree into the RPC-built tree.
	// BuildTree creates nodes with neither. YANG modules declare them.
	mergeHelpText(tree, state.cmdTree)
	mergeArgDefs(tree, state.cmdTree)
	cmd.MergeYANGNodes(tree, state.cmdTree)
	wireValueHints(tree)
	return tree, nil
}

func applyArgDefs(root *Command, defsByPath map[string][]cmd.ArgDef) {
	if root == nil || len(defsByPath) == 0 {
		return
	}
	for path, defs := range defsByPath {
		parts := strings.Fields(path)
		node := root
		for _, part := range parts {
			if node.Children == nil {
				node = nil
				break
			}
			child, ok := node.Children[part]
			if !ok {
				node = nil
				break
			}
			node = child
		}
		if node != nil && len(node.ArgDefs) == 0 {
			node.ArgDefs = defs
		}
	}
}

// mergeHelpText copies both declared help texts from the YANG tree into dst.
// It walks the nodes that exist in both trees. Each field is decided on its
// own, because each is declared on its own. A node that already states a
// summary still takes the explanation it has none of.
func mergeHelpText(dst, src *Command) {
	if dst == nil || src == nil {
		return
	}
	for name, dstChild := range dst.Children {
		srcChild, ok := src.Children[name]
		if !ok {
			continue
		}
		if dstChild.ShortHelp == "" && srcChild.ShortHelp != "" {
			dstChild.ShortHelp = srcChild.ShortHelp
		}
		if dstChild.Description == "" && srcChild.Description != "" {
			dstChild.Description = srcChild.Description
		}
		mergeHelpText(dstChild, srcChild)
	}
}

// mergeArgDefs copies ArgDefs from the YANG tree into dst for nodes that
// exist in both trees but have no ArgDefs in dst.
func mergeArgDefs(dst, src *Command) {
	if dst == nil || src == nil {
		return
	}
	for name, dstChild := range dst.Children {
		srcChild, ok := src.Children[name]
		if !ok {
			continue
		}
		if len(dstChild.ArgDefs) == 0 && len(srcChild.ArgDefs) > 0 {
			dstChild.ArgDefs = srcChild.ArgDefs
		}
		mergeArgDefs(dstChild, srcChild)
	}
}

// nodeAtPath returns the node the space-separated command path names, and nil
// when the tree holds no such path. It is the ONE descent in this package. The
// caller that writes a summary and the caller that writes an explanation can
// never find two different nodes for one path.
func nodeAtPath(root *Command, path string) *Command {
	if root == nil {
		return nil
	}
	parts := strings.Fields(path)
	if len(parts) == 0 {
		return nil // A path that names no command names the root.
	}
	node := root
	for _, part := range parts {
		if node.Children == nil {
			return nil
		}
		child, ok := node.Children[part]
		// refuse-by-default: guards applyCommandText -- returns nil when a path is absent so text/description walks skip paths created separately by injectPluginCommands.
		if !ok {
			return nil
		}
		node = child
	}
	return node
}

// applyDescriptions sets Description on each node whose full command path
// matches a key in the descriptions map. A node that already states a summary
// keeps it.
func applyDescriptions(root *Command, descriptions map[string]string) {
	for path, description := range descriptions {
		node := nodeAtPath(root, path)
		if node != nil && node.ShortHelp == "" {
			node.ShortHelp = description
		}
	}
}

// applyCommandText retains visibility and both texts from the daemon's
// "system command list" answer on the node each entry names. A hidden row
// hides discovery while retaining the typed path and existing schema visibility.
// The summary lands on ShortHelp, which every one-line surface reads, and the
// explanation on Description, which the command's help page and the `?` key read.
// It applies to a builtin and to a plugin command alike.
//
// One walk carries visibility and both texts. A text field already written is
// left alone. A path the tree does not hold is skipped: injectPluginCommands
// creates such a node.
func applyCommandText(root *Command, entries []commandEntry) {
	for _, entry := range entries {
		node := nodeAtPath(root, entry.Value)
		if node == nil {
			continue
		}
		if entry.Hidden {
			node.Hidden = true
		}
		if node.ShortHelp == "" {
			node.ShortHelp = entry.ShortHelp
		}
		if node.Description == "" {
			node.Description = entry.Description
		}
	}
}

// wireValueHints attaches ValueHints callbacks to known nodes in the command tree.
// Both CLI interactive and shell completion get them via shared TreeCompleter.
// wireValueHints delegates to command.WireValueHints (shared with SSH sessions).
func wireValueHints(tree *Command) {
	cmd.WireValueHints(tree)
}

// Command is an alias for command.Node. Use command.Node directly in new code.
type Command = cmd.Node

// buildRuntimeTree queries the daemon for available commands and returns a
// command tree filtered to exclude proxy commands whose plugin is not running.
// Falls back to the static BuildCommandTree(false) when the daemon does not
// answer the list. The error is the YANG loader's refusal of the schema, which
// leaves no tree to fall back to.
func buildRuntimeTree(client *cliClient) (*Command, error) {
	wireToPaths, err := WireToPaths()
	if err != nil {
		return nil, err
	}

	// Query daemon for runtime command list
	output, err := client.sendCommandRaw("system command list")
	if err != nil {
		return BuildCommandTree(false)
	}

	// Parse response to get available command names and descriptions
	commands, err := decodeCommandList([]byte(output))
	if err != nil {
		slogutil.Logger("cli.tree").Warn("system command list refused", "error", err)
		return BuildCommandTree(false)
	}

	available := make(map[string]bool, len(commands))
	hidden := make(map[string]bool)
	for _, c := range commands {
		available[strings.ToLower(c.Value)] = true
		if c.Hidden {
			hidden[strings.ToLower(c.Value)] = true
		}
	}

	// Filter: include RPCs that are either not proxy commands,
	// or whose underlying plugin command is available at runtime
	var filtered []cmd.RPCInfo
	for _, reg := range allCLIRPCs() {
		if reg.PluginCommand != "" && !available[strings.ToLower(reg.PluginCommand)] {
			continue // Plugin not running -- skip this proxy command
		}
		paths := wireToPaths[reg.WireMethod]
		if len(paths) == 0 {
			continue
		}
		for _, cliPath := range paths {
			filtered = append(filtered, cmd.RPCInfo{
				CLICommand: cliPath,
				ReadOnly:   plugindispatch.IsReadOnlyPath(cliPath),
			})
		}
	}

	tree := cmd.BuildTree(filtered, false)
	applyCommandText(tree, commands)
	wireValueHints(tree)

	// Inject non-hidden plugin commands into the completion tree.
	// Plugin commands not backed by YANG proxy RPCs are missing from the tree
	// unless we add them here.
	injectPluginCommands(tree, commands, hidden)
	wireDaemonArgCompletion(tree, commands, client.sendCommandRaw)

	// Attach dynamic peer selector completion to the "peer" node.
	// This allows "peer <TAB>" to suggest peer names and IPs.
	if tree.Children != nil {
		if peerNode, ok := tree.Children["peer"]; ok {
			peerNode.DynamicChildren = func() []cmd.Suggestion {
				return fetchPeerSelectors(client)
			}
		}
	}

	return tree, nil
}

// BuildRuntimeTreeFromDispatch is the completion tree of the attached console
// of `ze start --cli` (RunAttached, newAttachedModel): the daemon's commands as
// runtimeTreeFromDispatch reads them, plus the local-data commands the daemon
// serves (mergeLocalDataCommands). A line typed in that console goes to
// dispatch, which is the daemon's dispatcher: it serves a local-data command
// only under a path a YANG node declares (plugin/server loadLocalData), so
// offline-root registrations (DaemonPath != "") are offered at their declared
// daemon path rather than at the offline root. Only `ze cli -c` answers a
// local-data command in its own process (command.ServeLocal, in run and
// cliClient.execute); an interactive `ze cli` session is an SSH shell
// dispatched on the daemon, and builds no tree here. The surface parity check
// (cmd/ze/hub TestEveryCommandOnEverySurface) asks this producer for the
// surface command.SurfaceCLI names.
func BuildRuntimeTreeFromDispatch(dispatch CommandFunc) (*Command, error) {
	tree, err := runtimeTreeFromDispatch(dispatch)
	if err != nil {
		return nil, err
	}
	mergeLocalDataCommands(tree)
	return tree, nil
}

// mergeLocalDataCommands adds each local-data registration to tree as a
// completion node, with its summary, following command.OffersCommand for
// SurfaceCLI. A registration at an offline root (DaemonPath != "") is not
// offered on SurfaceCLI because the attached console dispatches through the
// daemon, which refuses the offline root; its declared DaemonPath is merged
// instead. A path the tree already holds keeps its own node
// (command.MergeCommandPaths is non-destructive).
func mergeLocalDataCommands(tree *Command) {
	var entries []cmd.CommandEntry
	for _, e := range cmd.ListLocal() {
		if !cmd.HasLocalData(e.Path) {
			continue
		}
		listed, err := cmd.OffersCommand(cmd.CommandRegistration{
			Path:       e.Path,
			Kind:       cmd.KindLocalData,
			DaemonPath: e.Meta.DaemonPath,
		}, cmd.SurfaceCLI)
		if err != nil {
			continue
		}
		if listed {
			entries = append(entries, cmd.CommandEntry{Name: e.Path, ShortHelp: e.Meta.ShortHelp})
			continue
		}
		if e.Meta.DaemonPath != "" {
			entries = append(entries, cmd.CommandEntry{Name: e.Meta.DaemonPath, ShortHelp: e.Meta.ShortHelp})
		}
	}
	cmd.MergeCommandPaths(tree, entries)
}

// runtimeTreeFromDispatch is like buildRuntimeTree but uses a direct
// dispatch function instead of an SSH client.
func runtimeTreeFromDispatch(dispatch CommandFunc) (*Command, error) {
	wireToPath, err := WireToPath()
	if err != nil {
		return nil, err
	}

	output, err := dispatch("system command list")
	if err != nil {
		return BuildCommandTree(false)
	}
	if output.TransportComplete != nil {
		defer output.TransportComplete()
	}

	commands, err := decodeCommandList([]byte(output.Text))
	if err != nil {
		slogutil.Logger("cli.tree").Warn("system command list refused", "error", err)
		return BuildCommandTree(false)
	}

	available := make(map[string]bool, len(commands))
	hidden := make(map[string]bool)
	for _, c := range commands {
		available[strings.ToLower(c.Value)] = true
		if c.Hidden {
			hidden[strings.ToLower(c.Value)] = true
		}
	}

	var filtered []cmd.RPCInfo
	for _, reg := range allCLIRPCs() {
		if reg.PluginCommand != "" && !available[strings.ToLower(reg.PluginCommand)] {
			continue
		}
		cliPath := wireToPath[reg.WireMethod]
		if cliPath == "" {
			continue
		}
		filtered = append(filtered, cmd.RPCInfo{
			CLICommand: cliPath,
			ReadOnly:   plugindispatch.IsReadOnlyPath(cliPath),
		})
	}

	tree := cmd.BuildTree(filtered, false)
	applyCommandText(tree, commands)
	wireValueHints(tree)

	// Inject non-hidden plugin commands into the completion tree.
	injectPluginCommands(tree, commands, hidden)
	wireDaemonArgCompletion(tree, commands, dispatchQuery(dispatch))

	if tree.Children != nil {
		if peerNode, ok := tree.Children["peer"]; ok {
			peerNode.DynamicChildren = func() []cmd.Suggestion {
				return fetchPeerSelectorsFromDispatch(dispatch)
			}
		}
	}

	return tree, nil
}

func fetchPeerSelectorsFromDispatch(dispatch CommandFunc) []cmd.Suggestion {
	if time.Since(peerCache.fetchedAt) < peerSelectorCacheTTL {
		return peerCache.suggestions
	}

	// `show bgp peer` answers the peer rows as a list, each with its address
	// and, when it has one, its configured name under "name".
	output, err := dispatch("show bgp peer")
	if err != nil {
		return nil
	}
	if output.TransportComplete != nil {
		defer output.TransportComplete()
	}

	var rows []peerSelectorRow
	if json.Unmarshal([]byte(output.Text), &rows) != nil {
		return nil
	}

	var suggestions []cmd.Suggestion
	for _, info := range rows {
		if info.Address != "" {
			suggestions = append(suggestions, cmd.Suggestion{
				Text:        info.Address,
				Description: "peer",
				Type:        cmd.SuggestionSelector,
			})
		}
		if info.Name != "" {
			suggestions = append(suggestions, cmd.Suggestion{
				Text:        info.Name,
				Description: func() string { var tb textbuf.Buffer; return tb.Str("peer (").Str(info.Address).Byte(')').String() }(),
				Type:        cmd.SuggestionSelector,
			})
		}
	}

	peerCache = peerSelectorCache{
		suggestions: suggestions,
		fetchedAt:   time.Now(),
	}

	return suggestions
}

// peerSelectorRow is the part of a `show bgp peer` row that peer completion
// reads: the peer's IP address and its configured name, empty for a peer
// configured with none.
type peerSelectorRow struct {
	Address string `json:"address"`
	Name    string `json:"name"`
}

// peerSelectorCache holds cached peer selector suggestions with a TTL.
type peerSelectorCache struct {
	suggestions []cmd.Suggestion
	fetchedAt   time.Time
}

// peerSelectorCacheTTL is how long peer selector suggestions are cached.
// Avoids querying the daemon on every tab press.
const peerSelectorCacheTTL = 3 * time.Second

var peerCache peerSelectorCache

// fetchPeerSelectors queries the daemon for peer names and IPs.
// Results are cached for peerSelectorCacheTTL to avoid per-keystroke queries.
func fetchPeerSelectors(client *cliClient) []cmd.Suggestion {
	if time.Since(peerCache.fetchedAt) < peerSelectorCacheTTL {
		return peerCache.suggestions
	}

	// See fetchPeerSelectorsFromDispatch: the `show bgp peer` row list.
	output, err := client.sendCommandRaw("show bgp peer")
	// refuse-by-default: guards buildRuntimeTree -- DynamicChildren omits peer completion hints when the daemon cannot answer, leaving the operator's typed text unchanged.
	if err != nil {
		return nil
	}

	var rows []peerSelectorRow
	if json.Unmarshal([]byte(output), &rows) != nil {
		return nil
	}

	var suggestions []cmd.Suggestion
	for _, info := range rows {
		if info.Address != "" {
			suggestions = append(suggestions, cmd.Suggestion{
				Text:        info.Address,
				Description: "peer",
				Type:        cmd.SuggestionSelector,
			})
		}
		if info.Name != "" {
			suggestions = append(suggestions, cmd.Suggestion{
				Text:        info.Name,
				Description: func() string { var tb textbuf.Buffer; return tb.Str("peer (").Str(info.Address).Byte(')').String() }(),
				Type:        cmd.SuggestionSelector,
			})
		}
	}

	peerCache = peerSelectorCache{
		suggestions: suggestions,
		fetchedAt:   time.Now(),
	}

	return suggestions
}

// injectViewFactories injects each registered live view's concrete factory into
// the model by iterating unicli.RegisteredViews() instead of calling per-view
// typed setters. dashboard is passed in because its poller differs per entry
// point (SSH client vs in-process dispatch); ping/traceroute are package funcs.
func injectViewFactories(m *unicli.Model, dashboard unicli.DashboardFactory) {
	for _, v := range unicli.RegisteredViews() {
		switch v.Key {
		case unicli.ViewKeyDashboard:
			m.SetViewFactory(v.Key, dashboard)
		case unicli.ViewKeyTraceroute:
			m.SetViewFactory(v.Key, unicli.TracerouteFactory(traceroutecmd.NewTracerouteSession))
		case unicli.ViewKeyPing:
			m.SetViewFactory(v.Key, unicli.PingFactory(pingcmd.NewPingSession))
		}
	}
}

func parseRemote(s string) (string, string) {
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		return s, "2222"
	}
	return host, port
}
