// Design: docs/architecture/api/process-protocol.md — plugin debug shell
// Related: main.go — bgp subcommand dispatch
// Related: ../../cli/sshclient/client.go — SSH credentials and protocol sessions

package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// cmdPlugin dispatches plugin subcommands.
func cmdPlugin(args []string) int {
	if len(args) < 1 {
		pluginUsage()
		return 1
	}

	switch args[0] {
	case "cli":
		return cmdPluginCLI(args[1:])
	case bgpCmdHelp, "-h", longHelpFlag:
		pluginUsage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown plugin command: %s\n", args[0])
		pluginUsage()
		return 1
	}
}

func pluginUsage() {
	p := helpfmt.Page{
		Command:   "ze bgp plugin",
		ShortHelp: "Plugin debug shell",
		Usage:     []string{"ze bgp plugin <command> [options]"},
		Sections: []helpfmt.HelpSection{
			{Title: "Commands", Entries: []helpfmt.HelpEntry{
				{Name: "cli", Desc: "Interactive plugin debug shell (5-stage handshake + commands)"},
				{Name: bgpCmdHelp, Desc: "Show this help"},
			}},
		},
		Examples: []string{
			"ze bgp plugin cli                          Enter plugin debug shell (defaults)",
			"ze bgp plugin cli --name my-test           Enter with custom plugin name",
		},
	}
	p.WriteErr()
}

// cmdPluginCLI runs the plugin debug shell.
// Asks for the plugin name when --name gives none, connects via SSH, runs the
// 5-stage handshake over the SSH channel, then runs each line as a Ze command.
func cmdPluginCLI(args []string) int {
	fs := flag.NewFlagSet("plugin cli", flag.ExitOnError)
	name := fs.String("name", "", "Plugin name (default: the shell asks for it)")
	user := fs.String("user", "", "SSH login username (overrides zefs super-admin)")
	fs.StringVar(user, "u", "", "Short alias for --user")

	fs.Usage = func() {
		p := helpfmt.Page{
			Command:   "ze bgp plugin cli",
			ShortHelp: "Plugin debug shell. Connects to the daemon via SSH, runs the 5-stage plugin handshake, then enters interactive command mode",
			Usage:     []string{"ze bgp plugin cli [options]"},
			Sections: []helpfmt.HelpSection{
				{Title: "What the shell reads after the handshake", Entries: []helpfmt.HelpEntry{
					{Name: "<command>", Desc: "Run a Ze command that the user may run, such as: system command list"},
					{Name: "bye", Desc: "Disconnect"},
				}},
				{Title: helpSectionOptions, Entries: []helpfmt.HelpEntry{
					{Name: "--name <name>", Desc: "Plugin name (default: the shell asks for it)"},
					{Name: "--user, -u <user>", Desc: "SSH login username (default: the super-admin of the local store)"},
				}},
				{Title: "Events", Entries: []helpfmt.HelpEntry{
					{Name: "ze cli -c \"monitor event\"", Desc: "Watch the events of the router, which the shell does not receive"},
				}},
			},
		}
		p.WriteErr()
	}

	if err := fs.Parse(args); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	// Load SSH credentials.
	creds, err := sshclient.LoadCredentialsWithFlags(*user)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", sshclient.CredentialsUnavailable(err))
		return 1
	}

	// Shared scanner for all stdin reads (the name + interactive).
	// A single scanner avoids losing buffered input when multiple scanners
	// are created over the same reader.
	scanner := bufio.NewScanner(os.Stdin)

	pluginName := *name
	if pluginName == "" {
		answer, perr := promptPluginName(scanner)
		if perr != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", perr)
			return 1
		}
		pluginName = answer
	}

	fmt.Fprintln(os.Stderr, "Connecting to the daemon...")

	// Open persistent SSH session with "plugin protocol" command.
	ps, err := sshclient.OpenProtocolSession(creds, "plugin protocol")
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	defer ps.Close() //nolint:errcheck,gosec // best-effort cleanup

	// Create SDK plugin wrapping the SSH channel.
	// Stdout from SSH is what we read (engine -> plugin).
	// Stdin to SSH is what we write (plugin -> engine).
	p := sdk.NewWithIO(pluginName, io.NopCloser(ps.Stdout), ps.Stdin)
	defer p.Close() //nolint:errcheck,gosec // best-effort cleanup

	// The shell declares nothing. The daemon then limits its commands by the
	// rights of the user alone, where a declared send would narrow them.
	reg := sdk.Registration{}

	// Set up post-handshake callback: start interactive mode.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	interactiveDone := make(chan struct{})
	p.OnStarted(func(_ context.Context) error {
		fmt.Fprintf(os.Stderr, "Handshake complete. Interactive mode (type 'bye' to quit).\n\n")
		go func() {
			defer close(interactiveDone)
			runInteractive(ctx, p, scanner)
			cancel() // Signal SDK to shut down when user types 'bye'.
		}()
		return nil
	})

	// Run 5-stage handshake + event loop (blocks until shutdown).
	fmt.Fprintf(os.Stderr, "Running 5-stage handshake...\n")
	if err := p.Run(ctx, &reg); err != nil {
		// Context cancellation from interactive bye is expected.
		if ctx.Err() == nil {
			// The daemon says on stderr why it ended the session, for instance
			// that this user may not open one. The SDK sees only the closed
			// connection.
			if refusal := ps.Refusal(); refusal != "" {
				fmt.Fprintln(os.Stderr, "error: "+daemonRefusal("the daemon ended the plugin debug session", errors.New(refusal)).Error())
				return 1
			}
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
	}

	<-interactiveDone
	return 0
}

// runInteractive reads commands from the shared scanner and dispatches them via the SDK.
func runInteractive(ctx context.Context, p *sdk.Plugin, scanner *bufio.Scanner) {
	fmt.Fprint(os.Stderr, "> ")

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			fmt.Fprint(os.Stderr, "> ")
			continue
		}

		if line == "bye" {
			fmt.Fprintln(os.Stderr, "goodbye")
			return
		}

		// Dispatch command via SDK.
		status, data, err := p.DispatchCommand(ctx, line)
		switch {
		case err != nil:
			fmt.Fprintln(os.Stderr, "error: "+daemonRefusal("the daemon did not run the command", err).Error())
		case len(data) > 0:
			fmt.Fprintf(os.Stdout, "%s: %s\n", status, string(data)) //nolint:errcheck // CLI output
		default:
			fmt.Fprintln(os.Stdout, status) //nolint:errcheck // CLI output
		}
		fmt.Fprint(os.Stderr, "> ")
	}

	// The loop also ends on a broken pipe and on a command line above
	// bufio.MaxScanTokenSize. Neither is the operator typing bye.
	if refusal := scanErr(scanner); refusal != nil {
		fmt.Fprintln(os.Stderr, "error: "+refusal.Error())
	}
}

// daemonRefusal answers cause, whose text the daemon wrote, as the operator error
// it was rendered from. A text of another form becomes the evidence of problem.
func daemonRefusal(problem string, cause error) *opererr.Error {
	refusal, err := opererr.FromRendered(cause.Error())
	if err != nil {
		return opererr.Wrap(cause, problem, "the daemon answered", "ze show health")
	}
	return refusal
}

// defaultPluginName is the name of the shell when the user gives none.
const defaultPluginName = "cli-debug"

// promptPluginName asks for the name of the shell. It returns the default on
// empty input and on EOF. Uses the shared scanner to avoid losing buffered input
// when piped.
//
// A read failure is an error, never the default: substituting the default for
// an answer the operator did give registers the plugin under settings nobody
// chose. See scanErr for why Err is read back after a successful Scan.
func promptPluginName(scanner *bufio.Scanner) (string, error) {
	fmt.Fprint(os.Stderr, "Plugin name (default: cli-debug): ") // defaultPluginName

	ok := scanner.Scan()
	if err := scanErr(scanner); err != nil {
		return "", err
	}
	if ok {
		line := strings.TrimSpace(scanner.Text())
		if line != "" {
			return line, nil
		}
	}
	return defaultPluginName, nil
}

// scanErr returns the scanner's error, wrapped for an operator.
//
// It is read back even when Scan SUCCEEDED. Scan returns false on EOF, on a
// read error, and on a line above bufio.MaxScanTokenSize alike, and a read that
// fails part way through a line still returns the buffered prefix as a final
// token. So a truncated answer otherwise reads as a whole one.
func scanErr(scanner *bufio.Scanner) *opererr.Error {
	if err := scanner.Err(); err != nil {
		return opererr.Wrap(err, "the plugin debug shell cannot read standard input",
			"the last line did not arrive whole, so the shell did not use it", "ze bgp plugin cli")
	}
	return nil
}
