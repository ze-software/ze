// Design: docs/architecture/config/syntax.md — config edit command
// Overview: main.go — dispatch and exit codes

package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/cli"
	clilocal "github.com/ze-software/ze/internal/component/cli/localclient"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/archive"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/component/config/yang"
	resolvecli "github.com/ze-software/ze/internal/component/resolve/cli"
	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

// ephemeralPollInterval is the interval between SSH port readiness checks.
const ephemeralPollInterval = 100 * time.Millisecond

// ephemeralPollTimeout is the maximum time to wait for the ephemeral daemon to start.
const ephemeralPollTimeout = 10 * time.Second

// startEphemeralDaemon starts a background ze daemon for the given config.
// Waits for the SSH port to become reachable before returning.
// Returns the process (caller must stop and wait) or an error.
func startEphemeralDaemon(configPath, host, port string, extraArgs []string) (*os.Process, string, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, "", fmt.Errorf("find ze binary: %w", err)
	}

	devnull, err := os.Open(os.DevNull)
	if err != nil {
		return nil, "", fmt.Errorf("open devnull: %w", err)
	}

	// Ephemeral SSH address file: the daemon starts SSH on port 0 (OS-assigned)
	// and writes the actual address here so we can connect.
	sshAddrFile := filepath.Join("tmp", fmt.Sprintf("ephemeral-ssh-%d.addr", os.Getpid()))

	daemonEnv := ephemeralDaemonEnv(os.Environ(), sshAddrFile, resolve.StoreDir(configPath))

	var regularConfigPath string
	if info, err := os.Stat(configPath); err == nil && info.Mode().IsRegular() {
		regularConfigPath = configPath
	}
	argv := ephemeralDaemonArgv(exe, extraArgs, regularConfigPath)

	proc, err := os.StartProcess(exe, argv, &os.ProcAttr{
		Env:   daemonEnv,
		Files: []*os.File{devnull, devnull, os.Stderr},
	})
	devnull.Close() //nolint:errcheck // devnull close is non-fatal
	if err != nil {
		return nil, "", fmt.Errorf("start ephemeral daemon: %w", err)
	}

	// Poll for SSH: try configured port and ephemeral addr file.
	configuredAddr := net.JoinHostPort(host, port)
	deadline := time.Now().Add(ephemeralPollTimeout)
	for time.Now().Before(deadline) {
		if probeSSHWithTimeout(host, port, 200*time.Millisecond) {
			return proc, configuredAddr, nil
		}
		if data, readErr := os.ReadFile(sshAddrFile); readErr == nil && len(data) > 0 { //nolint:gosec // path is constructed by us, not user input
			addr := string(data)
			if probeAddr(addr, 200*time.Millisecond) {
				return proc, addr, nil
			}
		}
		time.Sleep(ephemeralPollInterval)
	}

	if killErr := proc.Kill(); killErr != nil {
		fmt.Fprintf(os.Stderr, "warning: kill ephemeral daemon: %v\n", killErr)
	}
	if _, waitErr := proc.Wait(); waitErr != nil {
		fmt.Fprintf(os.Stderr, "warning: wait ephemeral daemon: %v\n", waitErr)
	}
	os.Remove(sshAddrFile) //nolint:errcheck // best-effort cleanup of temp file
	return nil, "", fmt.Errorf("ephemeral daemon failed to start within %v", ephemeralPollTimeout)
}

// ephemeralDaemonEnv returns environ with the ephemeral daemon's store folder
// and SSH address file set to storeDir and sshAddrFile. Every spelling the
// operator's environment carries for either key is removed first: the daemon
// reads a dotted spelling (`ze.config.dir`) ahead of `ZE_CONFIG_DIR` whatever
// their order, so an appended entry alone loses to an exported dotted one, and
// the editor would then talk to a daemon serving another store, or poll an
// address file the daemon never writes.
func ephemeralDaemonEnv(environ []string, sshAddrFile, storeDir string) []string {
	daemonEnv := env.Without(environ, "ze.ssh.ephemeral", "ze.config.dir")
	return append(daemonEnv, "ze.ssh.ephemeral="+sshAddrFile, "ze.config.dir="+storeDir)
}

// ephemeralDaemonArgv builds the argv for the background ze daemon that
// startEphemeralDaemon spawns. The ephemeral daemon is a second process whose
// dispatcher records only what its argv carries (AC-18), so each recorded
// command-line plugin is forwarded as a global `--plugin <name>` pair in
// record order before `start`. With an empty record, the argv is identical to
// the plain `<exe> start [extraArgs...] [configPath]` form.
func ephemeralDaemonArgv(exe string, extraArgs []string, configPath string) []string {
	plugins := config.CommandLinePlugins()
	argv := make([]string, 0, 2+2*len(plugins)+len(extraArgs)+1)
	argv = append(argv, exe)
	for _, pluginName := range plugins {
		argv = append(argv, "--plugin", pluginName)
	}
	argv = append(argv, "start")
	argv = append(argv, extraArgs...)
	if configPath != "" {
		argv = append(argv, configPath)
	}
	return argv
}

// probeAddr dials a host:port address to check reachability.
func probeAddr(addr string, timeout time.Duration) bool {
	cleanupDNS, dnsErr := resolvecli.EnsureOfflineDNS(resolvecli.OfflineDNSOptions{
		OfflineCommand:        "config edit",
		OfflineAddressCommand: cmdConfigEdit,
	})
	// refuse-by-default: guards startEphemeralDaemon -- returning false when offline DNS setup fails keeps the poll loop from accepting an unreachable endpoint
	if dnsErr != nil {
		return false
	}
	defer cleanupDNS()

	d := &network.RealDialer{Timeout: timeout}
	conn, dialErr := d.DialContext(context.Background(), "tcp", addr)
	if dialErr != nil {
		return false
	}
	conn.Close() //nolint:errcheck // probe connection
	return true
}

// stopEphemeralDaemon sends a stop command via SSH and waits for the process to exit.
// If the process doesn't exit within 5 seconds, it is killed.
func stopEphemeralDaemon(proc *os.Process, creds sshclient.Credentials) {
	// Best-effort stop via SSH
	if _, err := sshclient.ExecCommand(creds, "stop"); err != nil {
		fmt.Fprintf(os.Stderr, "warning: stop ephemeral daemon: %v\n", err)
		// SSH failed (web-only daemon or unreachable) — send SIGINT so the
		// process shuts down via its signal handler instead of waiting for kill.
		_ = proc.Signal(os.Interrupt)
	}

	// Wait for process to exit with timeout.
	// Single goroutine owns proc.Wait to avoid race between Wait and Kill.
	done := make(chan struct{})
	go func() {
		defer close(done)
		// Wait blocks until the process exits (from SSH stop or kill below).
		if _, err := proc.Wait(); err != nil {
			fmt.Fprintf(os.Stderr, "warning: wait ephemeral daemon: %v\n", err)
		}
	}()

	select {
	case <-done:
		return
	case <-time.After(5 * time.Second):
		// Process didn't exit after SSH stop — force kill, then wait for goroutine.
		if err := proc.Kill(); err != nil {
			fmt.Fprintf(os.Stderr, "warning: kill ephemeral daemon: %v\n", err)
		}
		<-done // wait for goroutine to finish after kill
	}
}

// probeDaemonSSH checks if a daemon is reachable at host:port via TCP dial.
// Uses the provided timeout (0 means default 2s).
func probeDaemonSSH(host, port string) bool {
	return probeSSHWithTimeout(host, port, 2*time.Second)
}

func probeSSHWithTimeout(host, port string, timeout time.Duration) bool {
	cleanupDNS, dnsErr := resolvecli.EnsureOfflineDNS(resolvecli.OfflineDNSOptions{
		OfflineCommand:        "config edit",
		OfflineAddressCommand: cmdConfigEdit,
	})
	// refuse-by-default: guards startEphemeralDaemon -- returning false when offline DNS setup fails keeps the poll loop from accepting an unreachable SSH daemon
	if dnsErr != nil {
		return false
	}
	defer cleanupDNS()

	addr := net.JoinHostPort(host, port)
	d := &network.RealDialer{Timeout: timeout}
	conn, err := d.DialContext(context.Background(), "tcp", addr)
	if err != nil {
		return false
	}
	conn.Close() //nolint:errcheck // probe connection
	return true
}

// execEditorCommand indirects over the SSH client so a test can read the command
// string the editor's executor put on the channel, `| raw` included, without
// opening a connection. The same pattern is in reload_notify.go, for the same
// reason.
var execEditorCommand = sshclient.ExecCommandStream

// sshCommandExecutor is the operational-command executor the editor's Model runs.
//
// The Model hands it the typed line and renders the residual chain itself
// (internal/component/cli/model_mode.go, executeOperationalCommand), so this
// executor asks for the dispatcher's JSON. An answer the daemon already
// rendered in the configured format cannot be rendered a second time. The
// editor runs in another process than the daemon, so it sends the command
// part with only the operations the command declares
// (command.DispatchLine.DeclaredLine): the daemon runs those in the handler,
// and the residual chain is applied once, here.
//
// The answer frame carries the warnings of the command apart from its answer.
// The model shows them above the answer, or above the error of a command that
// failed.
func sshCommandExecutor(creds sshclient.Credentials) cli.CommandExecutor {
	return func(input string) (cli.CommandOutput, error) {
		line, err := command.ReadDispatchLine(input)
		if err != nil {
			return cli.CommandOutput{}, err
		}
		var body strings.Builder
		answer, err := execEditorCommand(creds, sshclient.RawCommand(line.DeclaredLine()), &body)
		return cli.CommandOutput{
			Text:    strings.TrimSpace(body.String()),
			Warning: answer.Warnings,
		}, err
	}
}

// wireSSHCommandExecutor installs the SSH executor and transfers any transcript
// to the model. The caller MUST close the model before releasing the editor.
func wireSSHCommandExecutor(m *cli.Model, creds sshclient.Credentials, username, remoteHost string) {
	m.SetCommandExecutor(sshCommandExecutor(creds))
	if tf := cli.OpenTranscriptFile(strconv.Itoa(os.Getpid())); tf != nil {
		m.SetTranscript(cli.NewTranscriptWriter(tf, username, remoteHost))
	}
}

const createPromptTimeout = 10 * time.Second

// buildEditorCommandTree builds a command.Node tree from YANG command modules.
// A loader failure, such as a misspelled extension, is returned with its cause.
func buildEditorCommandTree() (*command.Node, error) {
	schema, err := yang.DefaultLoader()
	if err != nil {
		return nil, fmt.Errorf("YANG schema: %w", err)
	}
	return yang.BuildCommandTree(schema), nil
}

// promptCreateConfig asks the user whether to create a missing config file.
// Returns true if the file was created, false otherwise.
func promptCreateConfig(path string) bool {
	return doPromptCreateConfig(path, os.Stdin, os.Stderr, createPromptTimeout)
}

// doPromptCreateConfig is the testable core of promptCreateConfig.
func doPromptCreateConfig(path string, in io.Reader, errw io.Writer, timeout time.Duration) bool { //nolint:cyclop // linear flow with early returns
	fmt.Fprintf(errw, "config file not found: %s\n", path) //nolint:errcheck // terminal output
	fmt.Fprintf(errw, "create it? [y/N] ")                 //nolint:errcheck // terminal output

	ch := make(chan string, 1)
	go func() {
		reader := bufio.NewReader(in)
		line, _ := reader.ReadString('\n') //nolint:errcheck // EOF returns empty string, handled below
		ch <- strings.ToLower(strings.TrimSpace(line))
	}()

	var answer string
	select {
	case answer = <-ch:
	case <-time.After(timeout):
		fmt.Fprintln(errw)                                 //nolint:errcheck // terminal output
		fmt.Fprintf(errw, "error: no response, exiting\n") //nolint:errcheck // terminal output
		return false
	}

	if answer != "y" && answer != "yes" {
		return false
	}

	if dir := filepath.Dir(path); dir != "." {
		// refuse-by-default: guards promptCreateConfig -- returning false after printing the error stops the editor from opening an uncreated config file
		if err := os.MkdirAll(dir, 0o750); err != nil {
			fmt.Fprintf(errw, "error: cannot create directory: %v\n", err) //nolint:errcheck // terminal output
			return false
		}
	}

	// Use O_CREATE|O_EXCL for atomic create — prevents TOCTOU symlink attacks
	// between the Stat check and file creation. `-` is rejected upstream in
	// cmdEditWithStorage, so path is always a real file (never stdin), and cliio
	// cannot express O_EXCL; keep the raw create.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // cliio:allow config path is a real file; edit rejects "-" upstream, and O_EXCL atomic-create has no cliio form
	// refuse-by-default: guards promptCreateConfig -- returning false after printing the error stops the editor from opening an uncreated config file
	if err != nil {
		fmt.Fprintf(errw, "error: cannot create file: %v\n", err) //nolint:errcheck // terminal output
		return false
	}
	f.Close() //nolint:errcheck,gosec // empty file, close error is non-fatal

	return true
}

// selectConfig prompts the user to select a config from the live store.
// Returns the selected config path, or empty string if canceled/error.
func selectConfig(store storage.Storage, defaultPath string) string {
	return doSelectConfig(store, defaultPath, os.Stdin, os.Stderr, createPromptTimeout)
}

// doSelectConfig is the testable core of selectConfig.
// Selects an existing default from the active configuration census, including
// pointer-only configs. Otherwise lists .conf names; if none exist (AC-7),
// creates defaultPath.
// If multiple exist (AC-6), presents numbered list and accepts selection.
func doSelectConfig(store storage.Storage, defaultPath string, in io.Reader, errw io.Writer, timeout time.Duration) string { //nolint:cyclop // linear flow with early returns
	files, err := storage.ArtifactConfigNames(store)
	if err != nil {
		fmt.Fprintf(errw, "cannot list configurations: %v\n", err) //nolint:errcheck // terminal output
		return ""
	}

	// Filter to .conf files (excludes .draft, .lock, ssh_host_*, etc.)
	var configs []string
	for _, f := range files {
		if f == defaultPath {
			return defaultPath
		}
		if strings.HasSuffix(f, ".conf") {
			configs = append(configs, f)
		}
	}

	// AC-7: no configs exist, create default config
	if len(configs) == 0 {
		fmt.Fprintf(errw, "no configs found, creating %s\n", filepath.Base(defaultPath)) //nolint:errcheck // terminal output
		if writeErr := store.WriteFile(defaultPath, []byte{}, 0o600); writeErr != nil {
			fmt.Fprintf(errw, "error: cannot create %s: %v\n", filepath.Base(defaultPath), writeErr) //nolint:errcheck // terminal output
			return ""
		}
		return defaultPath
	}

	// AC-6: list available configs and prompt for selection
	fmt.Fprintf(errw, "%s not found in store. Available configs:\n", filepath.Base(defaultPath)) //nolint:errcheck // terminal output
	for i, c := range configs {
		fmt.Fprintf(errw, "  %d) %s\n", i+1, filepath.Base(c)) //nolint:errcheck // terminal output
	}
	fmt.Fprintf(errw, "select [1-%d]: ", len(configs)) //nolint:errcheck // terminal output

	ch := make(chan string, 1)
	go func() {
		reader := bufio.NewReader(in)
		line, _ := reader.ReadString('\n') //nolint:errcheck // EOF returns empty string, handled below
		ch <- strings.TrimSpace(line)
	}()

	var answer string
	select {
	case answer = <-ch:
	case <-time.After(timeout):
		fmt.Fprintln(errw)                                 //nolint:errcheck // terminal output
		fmt.Fprintf(errw, "error: no response, exiting\n") //nolint:errcheck // terminal output
		return ""
	}

	if answer == "" {
		return ""
	}

	n, parseErr := strconv.Atoi(answer)
	if parseErr != nil || n < 1 || n > len(configs) {
		fmt.Fprintf(errw, "error: invalid selection\n") //nolint:errcheck // terminal output
		return ""
	}

	return configs[n-1]
}

// cmdEditWithStorage handles the edit command with a given storage backend.
// The -f flag edits a loose file. Otherwise the editor connects to its owning daemon.
func cmdEditWithStorage(store storage.Storage, args []string) int {
	fs := flag.NewFlagSet("config edit", flag.ExitOnError)
	fileOverride := fs.Bool("f", false, "Edit a loose file without the live store")
	backupPath := fs.String(flagBackup, "", "Edit a config inside a backup artifact, with no daemon")
	user := fs.String("user", "", "SSH login username (overrides zefs super-admin)")
	fs.StringVar(user, "u", "", "Short alias for --user")
	webPort := fs.String("web", "", "Start web UI on given port (passed to ephemeral daemon)")
	insecureWeb := fs.Bool("insecure-web", false, "Disable web auth (implies localhost bind)")

	fs.Usage = func() {
		p := helpfmt.Page{
			Command:   cmdConfigEdit,
			ShortHelp: "Interactive configuration editor with VyOS-like set commands",
			Usage:     []string{"ze config edit [options] [config-file]", "ze config edit --backup <file> [config-name]"},
			Sections: []helpfmt.HelpSection{
				{Title: helpSectionOptions, Entries: []helpfmt.HelpEntry{
					{Name: "-f", Desc: "Edit a loose file without the live store"},
					{Name: helpFlagBackup, Desc: "Edit a config inside a backup artifact; no daemon"},
					{Name: "--web <port>", Desc: "Start web UI on given port (ephemeral daemon)"},
					{Name: "--insecure-web", Desc: "Disable web auth (binds localhost)"},
				}},
				// The editor's own command table, the one its completion and
				// help overlay read, so this page never drifts from the editor.
				{Title: "Commands", Entries: cli.EditorHelpEntries()},
				{Title: "Mode switching", Entries: []helpfmt.HelpEntry{
					{Name: "command", Desc: "Switch to operational command mode"},
					{Name: "edit", Desc: "Switch back to config edit mode (in command mode)"},
				}},
				{Title: "Tab completion", Entries: []helpfmt.HelpEntry{
					{Name: "Tab", Desc: "Type partial text + Tab for completion"},
					{Name: "Multiple matches", Desc: "Show dropdown, Tab cycles through"},
					{Name: "Ghost text", Desc: "Shows best match in gray"},
				}},
			},
			Examples: []string{
				"ze config edit                         Edit default config (<identity>.conf)",
				"ze config edit router.conf             Edit specific config",
				"ze config edit -f /etc/ze/config.conf  Edit from filesystem",
				"ze config edit --backup router.zefs    Edit a backup before restoring it",
			},
		}
		p.WriteErr()
		fmt.Fprintf(os.Stderr, "\nConfig file defaults to <name>.conf (from meta/instance/name) or ze.conf.\n")
	}

	if err := fs.Parse(args); err != nil {
		return 1
	}
	if fs.NArg() > 1 {
		fmt.Fprintln(os.Stderr, "error: config edit takes at most one config file")
		return exitError
	}
	if *fileOverride && (*webPort != "" || *insecureWeb) {
		fmt.Fprintln(os.Stderr, "error: -f is an offline file editor; use config edit --web without -f for a daemon web session")
		return exitError
	}

	if *backupPath != "" {
		if *fileOverride {
			fmt.Fprintln(os.Stderr, "error: --backup and -f cannot be combined: -f edits a loose file, --backup edits a config inside a backup artifact")
			return exitError
		}
		if *webPort != "" {
			fmt.Fprintln(os.Stderr, "error: --backup edits offline with no daemon; --web and --insecure-web need one")
			return exitError
		}
		if *insecureWeb {
			fmt.Fprintln(os.Stderr, "error: --backup edits offline with no daemon; --web and --insecure-web need one")
			return exitError
		}
	}

	// The interactive editor needs a real file identity (draft/backup/lock) and a
	// TTY; a config on stdin ("-") has neither, and stdin is consumed by the pipe.
	// Reject early, independent of the storage backend.
	if fs.NArg() >= 1 && cliio.IsStdin(fs.Arg(0)) {
		fmt.Fprintf(os.Stderr, "error: interactive edit cannot read a config from stdin (\"-\"); use `ze config set - ...` for a pipeline, or edit a file\n")
		return 1
	}

	if *backupPath != "" {
		return cmdEditBackup(*backupPath, fs.Arg(0), *user)
	}

	configPath := ""
	userProvided := fs.NArg() >= 1
	if userProvided {
		configPath = config.ResolveConfigPath(fs.Arg(0))
	}
	if *fileOverride {
		if configPath == "" {
			configPath = resolve.DefaultConfigName
		}
		if err := refuseFileModeStoredConfig(configPath); err != nil {
			var tb textbuf.Buffer
			tb.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // Terminal error report.
			return exitError
		}
		if _, err := os.Stat(configPath); os.IsNotExist(err) {
			if !promptCreateConfig(configPath) {
				return exitError
			}
		}
		ed, err := openEditableConfig(nil, configPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return exitError
		}
		return runEditor(ed, configPath, *user)
	}
	openedStore := false
	if store == nil {
		var err error
		store, err = storage.Open(resolve.StoreDir(configPath))
		if errors.Is(err, storage.ErrBusy) {
			store, err = storage.OpenReadOnly(resolve.StoreDir(configPath), resolve.StoreDir(configPath))
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: config edit: %v\n", err)
			return exitError
		}
		openedStore = true
		defer func() {
			if store != nil {
				store.Close() //nolint:errcheck // Earlier command error takes precedence.
			}
		}()
	}
	if configPath == "" {
		name, err := resolve.DefaultConfig(store)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return exitError
		}
		configPath = selectConfig(store, name)
		if configPath == "" {
			return exitError
		}
		configPath = filepath.Join(resolve.StoreDir(""), configPath)
	}
	// Selection may create the first config in an otherwise empty offline store.
	// Release that owner before an ephemeral daemon opens the same store.
	if openedStore {
		err := store.Close()
		store = nil
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: release editor discovery store: %v\n", err)
			return exitError
		}
	}

	var daemonArgs []string
	if *webPort != "" {
		daemonArgs = append(daemonArgs, "--web", *webPort)
	}
	if *insecureWeb {
		daemonArgs = append(daemonArgs, "--insecure-web")
	}

	return runStoredEditor(configPath, *user, daemonArgs)
}

// cmdEditBackup edits one config inside a backup artifact with no daemon.
//
// The artifact opens through storage.OpenBlob, which holds its exclusive
// <artifact>.lock sidecar until the editor closes it, so a second editor on
// the same file is refused for the whole session. The sidecar survives the
// commits: each one rewrites the artifact through a rename that installs a
// new inode, and a lock on the artifact's own descriptor would die with the
// first.
//
// No daemon is probed or started and no SSH credentials are read: the
// artifact is not a store any daemon serves, and a commit publishes into it
// directly (cli.NewOfflineSessionEditor).
func cmdEditBackup(backupPath, configName, user string) int {
	store, err := openBackup(backupPath, true)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: config edit: %v\n", err)
		return exitError
	}
	if configName == "" {
		name, err := resolve.DefaultConfig(store)
		if err != nil {
			store.Close() //nolint:errcheck // The read failure is the error reported.
			fmt.Fprintln(os.Stderr, "error:", err)
			return exitError
		}
		configName = selectConfig(store, name)
	}
	if configName == "" {
		store.Close() //nolint:errcheck // The selection refusal is already reported.
		return exitError
	}
	ed, err := cli.NewOfflineSessionEditor(store, filepath.Base(configName), backupEditorUser(user))
	if err != nil {
		closeErr := store.Close()
		var fix textbuf.Buffer
		fix.Str("ze config edit --backup ")
		command.WriteInvocationValue(&fix, backupPath)
		fix.Str(" --user <valid-user> ")
		command.WriteInvocationValue(&fix, configName)
		fmt.Fprintln(os.Stderr, "error:", opererr.Wrap(errors.Join(err, closeErr),
			"config edit: the backup editor could not be opened",
			"No editor session was started. Check the configuration name, editor user and saved draft before retrying.",
			fix.String()))
		return exitError
	}
	ed.OwnStore()
	ed.SetLineCorrection(backupLineCorrection(backupPath, filepath.Base(configName)))
	return runBackupSession(ed)
}

// backupLineCorrection says how to replace configName in the artifact with a
// corrected copy. The open editor holds the lock of the artifact, so it has to go
// first. The import names the configuration after the file, so the copy has its
// name, in a folder of its own: in the current one it could overwrite the
// configuration of the router.
func backupLineCorrection(backupPath, configName string) string {
	quoted := func(value string) string {
		var word textbuf.Buffer
		command.WriteInvocationValue(&word, value)
		return word.String()
	}
	backup, key := quoted(backupPath), quoted(zefs.KeyFileActive.Key(configName))
	copied := quoted(filepath.Join("corrected", configName))
	var steps textbuf.Buffer
	return steps.Str("leave the editor, run `mkdir corrected && ze data --path ").Str(backup).Str(" cat ").Str(key).
		Str(" > ").Str(copied).Str("`, correct or delete each line in that file, run `ze data --path ").
		Str(backup).Str(" import ").Str(copied).
		Str("`, then open the backup again. Delete the folder after that, because the file holds the passwords").String()
}

// backupEditorUser names the operator a backup session records as the author
// of its changes: the --user flag, else the operating system user, the way
// the daemon's attached console names its operator. "unknown" is the fallback
// because ValidateUser refuses an empty name, and a name nobody read MUST NOT
// claim an identity.
func backupEditorUser(user string) string {
	if user != "" {
		return user
	}
	if login := os.Getenv("USER"); login != "" {
		return login
	}
	return "unknown"
}

// runBackupSession runs the interactive session of a backup editor. A test
// replaces it to drive the editor without a terminal.
var runBackupSession = runBackupModel

// runBackupModel runs the terminal editor over ed and closes it, which
// releases the artifact and its lock. Operational commands (`run ...`) have
// no daemon to reach, so no command executor is wired.
func runBackupModel(ed *cli.Editor) int {
	defer ed.Close() //nolint:errcheck // Best effort cleanup.
	cmdTree, err := buildEditorCommandTree()
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // terminal output, the editor is not starting
		return exitError
	}
	m, err := cli.NewModel(ed, cli.FilesystemAuthorityOperatorLocal)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // Terminal error report.
		return exitError
	}
	m.SetCommitOrigin(sourceaccess.LocalCommitOrigin())
	m.SetCommandCompleter(cli.NewCommandCompleter(cmdTree))
	return runEditorProgram(&m)
}

// runEditorProgram owns the terminal model and MUST close it before returning,
// including failed startup, so the caller can then release the editor/store.
func runEditorProgram(m *cli.Model) int {
	return runEditorProgramWith(m, func(model *cli.Model) error {
		_, err := tea.NewProgram(*model).Run()
		return err
	})
}

// runEditorProgramWith owns the model across normal completion and terminal
// refusal. Its runner borrows the model; this owner MUST close it before the
// caller releases the editor/store, even if no Update/result is delivered.
func runEditorProgramWith(m *cli.Model, run func(*cli.Model) error) int {
	defer func() {
		m.Close() //nolint:errcheck // Best-effort terminal cleanup of the latest model.
	}()
	if err := run(m); err != nil {
		if errors.Is(err, tea.ErrProgramPanic) {
			crashlog.HandleCaughtPanic(err)
		}
		var tb textbuf.Buffer
		tb.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // Terminal error report.
		return exitError
	}
	return exitOK
}

// runStoredLocalSession runs a live stored configuration editor session over
// the ze-cli SSH subsystem. Tests replace it to verify mode/config wiring.
var runStoredLocalSession = clilocal.RunLocalInteractiveSession

// runStoredEditor leaves drafts, commits, and history inside the owning daemon.
func runStoredEditor(configPath, user string, daemonArgs []string) int {
	creds, credsErr := sshclient.ReadCredentialsWithFlags(sshclient.ResolveStoreDir(configPath), user)
	if credsErr != nil {
		fmt.Fprintf(os.Stderr, "error: editor connection: %v\n", credsErr)
		return exitError
	}
	if !probeDaemonSSH(creds.Host, creds.Port) {
		proc, address, err := startEphemeralDaemon(configPath, creds.Host, creds.Port, daemonArgs)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: ephemeral daemon: %v\n", err)
			return exitError
		}
		if host, port, err := net.SplitHostPort(address); err == nil {
			creds.Host, creds.Port = host, port
		}
		defer stopEphemeralDaemon(proc, creds)
	}
	err := runStoredLocalSession(context.Background(), creds, clilocal.LocalSessionOptions{
		Mode:       sshclient.CLIModeEdit,
		ConfigName: filepath.Base(configPath),
	})
	if err != nil {
		if errors.Is(err, sshclient.ErrCLISubsystemUnsupported) {
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				fix := "ze ssh"
				if creds.Host != "" {
					var fixBuf textbuf.Buffer
					fix = fixBuf.Str("ze ssh --remote ").Str(net.JoinHostPort(creds.Host, creds.Port)).String()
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
			return exitError
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			if dialErr, isDial := errors.AsType[*sshclient.InteractiveDialError](err); isDial {
				err = dialErr.Unwrap()
			}
			opErr = opererr.Wrap(
				err,
				"could not start stored configuration editor session",
				"the ze-cli SSH session to the owning daemon failed before or during editing",
				"ze doctor",
			)
		}
		var tb textbuf.Buffer
		tb.Str("error: editor session: ").Err(opErr).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}
	return exitOK
}

// runEditor keeps explicit loose-file editing local.
func runEditor(ed *cli.Editor, configPath, user string) int {
	defer ed.Close() //nolint:errcheck // Best effort cleanup.
	creds, credsErr := sshclient.ReadCredentialsWithFlags(sshclient.ResolveStoreDir(configPath), user)
	if ed.HasPendingEdit() {
		switch ed.PromptPendingEdit() {
		case cli.PendingEditContinue:
			if err := ed.LoadPendingEdit(); err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				return exitError
			}
		case cli.PendingEditDiscard:
			if err := ed.Discard(); err != nil {
				return exitError
			}
		case cli.PendingEditQuit:
			return exitOK
		default:
			panic("BUG: unknown pending edit action")
		}
	}
	configureEditorArchiveNotifier(ed, configPath, os.Stderr)
	cmdTree, err := buildEditorCommandTree()
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // terminal output, the editor is not starting
		return exitError
	}
	m, err := cli.NewModel(ed, cli.FilesystemAuthorityOperatorLocal)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // Terminal error report.
		return exitError
	}
	m.SetCommitOrigin(sourceaccess.LocalCommitOrigin())
	m.SetCommandCompleter(cli.NewCommandCompleter(cmdTree))
	if credsErr == nil {
		wireSSHCommandExecutor(&m, creds, os.Getenv("USER"), net.JoinHostPort(creds.Host, creds.Port))
	}
	return runEditorProgram(&m)
}

// configureEditorArchiveNotifier wires the commit-triggered archive notifier
// onto ed for every valid archive entry with trigger commit, reporting each
// invalid archive entry individually to errOut without disabling healthy
// siblings. Returns the installed notifier, or nil when no valid commit
// archive entries are configured.
func configureEditorArchiveNotifier(ed *cli.Editor, configPath string, errOut io.Writer) archive.Notifier {
	if ed == nil {
		return nil
	}
	tree := ed.Tree()
	if tree == nil {
		return nil
	}
	sys := system.ExtractSystemConfig(tree)
	entries := archive.ExtractArchiveEntries(tree)
	for _, inv := range entries.Invalid {
		var tb textbuf.Buffer
		tb.Str("warning: archive ").Str(inv.Name).Str(" is skipped for this session: ").Err(inv.Cause).Str("; correct the entry and restart the editor\n")
		if errOut != nil {
			io.WriteString(errOut, tb.String()) //nolint:errcheck // terminal output, the editor still starts
		}
	}
	configs := archive.FilterByTrigger(entries.Valid, archive.TriggerCommit)
	if len(configs) == 0 {
		return nil
	}
	notifier := archive.NewNotifier(configPath, configs, &sys, nil)
	ed.SetArchiveNotifier(notifier)
	return notifier
}
