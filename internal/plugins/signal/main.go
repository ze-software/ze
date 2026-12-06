// Design: docs/architecture/behavior/signals.md — signal handling CLI
//
// Package signal provides the `ze signal` and `ze status` CLI commands.
// Commands are sent to the daemon via SSH. Status is checked by dialing
// the SSH port (TCP connect).
//
// Both commands dial the address `ze cli` dials, which the SSH client
// resolves (sshclient.DaemonAddress): the ze.ssh.host / ze.ssh.port pair,
// then the address `ze init` stored with the login, then 127.0.0.1:2222.
// --host and --port each replace their own half of that address.
package signal

import (
	"flag"
	"fmt"
	"net"
	"os"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/suggest"
)

// Exit codes for signal command.
const (
	ExitSuccess       = 0
	ExitNotRunning    = 1
	ExitNoCredentials = 2
	ExitSignalFailed  = 4
)

// Help text for the address options, shared by both commands so their help
// states one precedence.
const (
	hostOptionHelp = "SSH host (default: ze.ssh.host, then the host stored by ze init, then 127.0.0.1)"
	portOptionHelp = "SSH port (default: ze.ssh.port, then the port stored by ze init, then 2222)"
	envPairHelp    = "setting either ze.ssh.host or ze.ssh.port replaces the stored address"
)

// execCommand and probeDaemon are the seams that let tests observe the address
// each command dials without a daemon. Only tests assign them, so a test that
// replaces one MUST NOT call t.Parallel.
var (
	execCommand = sshclient.ExecCommand
	probeDaemon = sshclient.ProbeDaemon
)

// Command describes a signal subcommand.
type Command struct {
	Name        string // CLI name (e.g., "reload")
	ExecCommand string // SSH exec command sent to daemon (e.g., "request reload")
	Description string // One-line help text
	Signal      string // Equivalent OS signal (for documentation; empty if none)
}

// commands is the registered list of signal subcommands.
// Help text, dispatch, suggestions, and shell completions are all derived from this list.
//
// ExecCommand values land on ONE of two daemon surfaces, and the difference is
// load-bearing when editing this table:
//
//   - "stop", "restart" and "reboot" are intercepted by the SSH exec middleware
//     BEFORE the command dispatcher (`execMiddleware`,
//     internal/component/ssh/ssh.go). They are lifecycle verbs the dispatcher
//     deliberately does not register, so they must stay spelled exactly like
//     that -- rewriting them verb-first would route them to the dispatcher,
//     which has no such key.
//   - Everything else is a real dispatcher command and MUST use the verb-first
//     YANG path (`request reload`, `show status`, `request halt`). The former
//     "daemon reload" / "daemon status" / "daemon quit" spellings were removed
//     from the command tree by the verb-first migration and now resolve
//     nowhere: the dispatcher answers ErrUnknownCommand.
var commands = []Command{
	{"reload", "request reload", "Reload configuration", "SIGHUP"},
	{"stop", "stop", "Graceful shutdown (no GR marker)", "SIGTERM"},
	{"restart", "restart", "Graceful restart (writes GR marker, then shuts down)", ""},
	{"reboot", "reboot", "Graceful shutdown then system reboot (requires root on Linux)", ""},
	{"status", "show status", "Dump daemon status", "SIGUSR1"},
	{"quit", "request halt", "Goroutine dump, then graceful shutdown", "SIGQUIT"},
}

// Commands returns a copy of the registered signal subcommands.
func Commands() []Command {
	out := make([]Command, len(commands))
	copy(out, commands)
	return out
}

// Names returns the CLI names of all registered commands.
func Names() []string {
	names := make([]string, len(commands))
	for i, c := range commands {
		names[i] = c.Name
	}
	return names
}

// lookup returns the Command for the given CLI name, or nil.
func lookup(name string) *Command {
	for i := range commands {
		if commands[i].Name == name {
			return &commands[i]
		}
	}
	return nil
}

// Run executes the ze signal command with the given arguments.
// Returns an exit code.
func Run(args []string) int {
	fs := flag.NewFlagSet("signal", flag.ContinueOnError)
	host := fs.String("host", "", hostOptionHelp)
	port := fs.String("port", "", portOptionHelp)
	user := fs.String("user", "", "SSH login username (overrides zefs super-admin)")
	fs.StringVar(user, "u", "", "Short alias for --user")

	fs.Usage = func() {
		cmdEntries := make([]helpfmt.HelpEntry, len(commands))
		for i, cmd := range commands {
			cmdEntries[i] = helpfmt.HelpEntry{Name: cmd.Name, Desc: cmd.Description}
		}
		p := helpfmt.Page{
			Command:   "ze signal",
			ShortHelp: "Send commands to a running Ze daemon via SSH",
			Usage:     []string{"ze signal <command> [options]"},
			Sections: []helpfmt.HelpSection{
				{Title: "Commands", Entries: cmdEntries},
				{Title: "Options (before or after the command)", Entries: []helpfmt.HelpEntry{
					{Name: "--host", Desc: hostOptionHelp},
					{Name: "--port", Desc: portOptionHelp},
					{Name: "--user, -u", Desc: "SSH login username (overrides zefs super-admin)"},
				}},
				{Title: "Environment", Entries: []helpfmt.HelpEntry{
					{Name: "ze_ssh_host / ze.ssh.host", Desc: "Override connection host; " + envPairHelp},
					{Name: "ze_ssh_port / ze.ssh.port", Desc: "Override connection port; " + envPairHelp},
				}},
			},
			Examples: []string{
				"ze signal reload",
				"ze signal stop",
				"ze signal stop --host 10.0.0.1 --port 2222",
			},
		}
		p.WriteErr()
	}

	if err := fs.Parse(args); err != nil {
		return ExitNotRunning
	}

	remaining := fs.Args()
	if len(remaining) < 1 {
		fmt.Fprintf(os.Stderr, "error: requires <command>\n")
		fs.Usage()
		return ExitNotRunning
	}

	name := remaining[0]

	cmd := lookup(name)
	if cmd == nil {
		fmt.Fprintf(os.Stderr, "unknown signal command: %s\n", name)
		if s := suggest.Command(name, Names()); s != "" {
			fmt.Fprintf(os.Stderr, "hint: did you mean '%s'?\n", s)
		}
		fs.Usage()
		return ExitNotRunning
	}

	// The flag package stops at the first word that is not an option, so the
	// options after the command (`ze signal stop --port 7022`) are parsed by a
	// second pass over the same set. Without it they were dropped in silence.
	if err := fs.Parse(remaining[1:]); err != nil {
		return ExitNotRunning
	}
	if fs.NArg() > 0 {
		refuseExtraArgument("ze signal "+name, fs.Arg(0), "ze signal --help")
		return ExitNotRunning
	}
	return cmdSSHExec(cmd.ExecCommand, *user, *host, *port)
}

// refuseExtraArgument reports a word left over after the command line was
// parsed. command is what the operator ran, word the first word left over.
func refuseExtraArgument(command, word, fix string) {
	writeError(opererr.New(
		command+" does not take the argument \""+word+"\"",
		"every word after the command must be an option such as --host or --port, and nothing was sent",
		fix,
	))
}

// writeError prints an operator error on stderr behind the "error: " label
// the other messages of these commands carry. It takes the operator error type,
// not a plain error, so every message it prints carries its fix.
func writeError(err *opererr.Error) {
	fmt.Fprintln(os.Stderr, "error:", err) //nolint:errcheck // CLI diagnostic
}

// RunStatus executes the ze status command with the given arguments.
// Checks daemon liveness by dialing the SSH port.
// Returns an exit code.
func RunStatus(args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	host := fs.String("host", "", hostOptionHelp)
	port := fs.String("port", "", portOptionHelp)

	fs.Usage = func() {
		p := helpfmt.Page{
			Command:   "ze status",
			ShortHelp: "Check if a Ze daemon is running by dialing the SSH port",
			Usage:     []string{"ze status [options]"},
			Sections: []helpfmt.HelpSection{
				{Title: "Exit codes", Entries: []helpfmt.HelpEntry{
					{Name: "0", Desc: "Daemon is running (SSH port reachable)"},
					{Name: "1", Desc: "Daemon is not running, or the command line was refused"},
					{Name: "2", Desc: "The stored daemon address could not be read (pass --host and --port)"},
				}},
				{Title: "Options", Entries: []helpfmt.HelpEntry{
					{Name: "--host", Desc: hostOptionHelp},
					{Name: "--port", Desc: portOptionHelp},
				}},
				{Title: "Environment", Entries: []helpfmt.HelpEntry{
					{Name: "ze_ssh_host / ze.ssh.host", Desc: "Override connection host; " + envPairHelp},
					{Name: "ze_ssh_port / ze.ssh.port", Desc: "Override connection port; " + envPairHelp},
				}},
			},
			Examples: []string{
				"ze status",
				"ze status --host 10.0.0.1 --port 2222",
			},
		}
		p.WriteErr()
	}

	if err := fs.Parse(args); err != nil {
		return ExitNotRunning
	}
	if fs.NArg() > 0 {
		refuseExtraArgument("ze status", fs.Arg(0), "ze status --help")
		return ExitNotRunning
	}

	h, p, err := daemonTarget(*host, *port)
	if err != nil {
		writeError(opererr.Wrap(err,
			"ze status could not read the daemon address stored with the SSH login",
			"without it there is no address to dial; --host and --port together skip the store",
			"ze status --host 127.0.0.1 --port 2222",
		))
		return ExitNoCredentials
	}
	addr := net.JoinHostPort(h, p)

	if err := probeDaemon(addr); err != nil {
		fmt.Fprintf(os.Stderr, "daemon is not running (%s)\n", addr)
		return ExitNotRunning
	}

	fmt.Printf("daemon is running (%s)\n", addr)
	return ExitSuccess
}

// daemonTarget answers the host and port `ze status` dials. With both flags
// given it reads nothing, so an operator whose store cannot be read still has
// a way to ask. Otherwise it starts from the address `ze cli` dials
// (sshclient.DaemonAddress: the env pair, the stored address, the default),
// where a missing store is not an error, and applies the flags over it.
func daemonTarget(flagHost, flagPort string) (host, port string, err error) {
	if flagHost != "" {
		if flagPort != "" {
			return flagHost, flagPort, nil
		}
	}
	host, port, err = sshclient.DaemonAddress()
	if err != nil {
		return "", "", err
	}
	host, port = overlayFlags(host, port, flagHost, flagPort)
	return host, port, nil
}

// overlayFlags applies --host and --port over a resolved address. Each flag,
// when given, replaces its own half, so the two apply independently: an empty
// flag means the operator did not type it.
func overlayFlags(host, port, flagHost, flagPort string) (string, string) {
	if flagHost != "" {
		host = flagHost
	}
	if flagPort != "" {
		port = flagPort
	}
	return host, port
}

// cmdSSHExec sends a command to the daemon via SSH exec. The login and the
// address come from the SSH client's resolution, the same one `ze cli` uses,
// and --host / --port then replace their half of the address.
func cmdSSHExec(command, user, flagHost, flagPort string) int {
	creds, err := sshclient.LoadCredentialsWithFlags(user)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		fmt.Fprintf(os.Stderr, "hint: run 'ze init' to set up credentials\n")
		return ExitNoCredentials
	}
	creds.Host, creds.Port = overlayFlags(creds.Host, creds.Port, flagHost, flagPort)

	result, err := execCommand(creds, command)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return ExitSignalFailed
	}
	if result != "" {
		fmt.Println(result)
	}
	return ExitSuccess
}
