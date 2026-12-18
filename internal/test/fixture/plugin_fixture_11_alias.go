package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("plugin/pipe-alias", aliasDriver(aliasCaseBasic))
	Register("plugin/pipe-alias/provider", aliasProvider(aliasCaseBasic))
	Register("plugin/pipe-alias-help", aliasDriver(aliasCaseHelp))
	Register("plugin/pipe-alias-help/provider", aliasProvider(aliasCaseHelp))
	Register("plugin/pipe-alias-namespaced", aliasDriver(aliasCaseNamespaced))
	Register("plugin/pipe-alias-namespaced/provider", aliasProvider(aliasCaseNamespaced))
	Register("plugin/pipe-alias-collision", aliasDriver(aliasCaseCollision))
	Register("plugin/pipe-alias-collision/provider", aliasProvider(aliasCaseCollision))
	Register("plugin/shape-declaration-refused", aliasDriver(aliasCaseShape))
	Register("plugin/shape-declaration-refused/provider", aliasProvider(aliasCaseShape))
}

type aliasCase int

const (
	aliasRestartMode       = "refuse-on-restart"
	aliasRestartMarker     = "alias-restart.armed"
	aliasGenerationCommand = "show alias generation"
)

const (
	aliasCaseBasic aliasCase = iota
	aliasCaseHelp
	aliasCaseNamespaced
	aliasCaseCollision
	aliasCaseShape
)

func aliasProvider(which aliasCase) Driver {
	return func(ctx context.Context, args []string) error {
		name := aliasProviderName(which)
		var registration sdk.Registration
		switch which {
		case aliasCaseBasic:
			registration = sdk.Registration{
				Commands: []sdk.CommandDecl{{Name: cmdShowPipealiasCounters}},
				Pipes: []sdk.PipeDecl{{
					Command:     cmdShowPipealiasCounters,
					Name:        fieldTotals,
					Expansion:   expansionVRPCount,
					Description: descriptionCountersAlone,
				}},
			}
		case aliasCaseHelp:
			registration = sdk.Registration{
				Commands: []sdk.CommandDecl{{Name: cmdShowPipehelpCounters}},
				Pipes: []sdk.PipeDecl{{
					Command:     cmdShowPipehelpCounters,
					Name:        fieldTotals,
					Expansion:   expansionVRPCount,
					Description: descriptionCountersAlone,
				}},
			}
		case aliasCaseNamespaced:
			registration = sdk.Registration{
				Commands: []sdk.CommandDecl{
					{Name: cmdShowNsaliasCounters},
					{Name: "show nsalias counters rows"},
				},
				Pipes: []sdk.PipeDecl{{
					Command:     cmdShowNsaliasCounters,
					Name:        fieldTotals,
					Expansion:   expansionVRPCount,
					Description: descriptionCountersAlone,
				}},
			}
		case aliasCaseCollision:
			registration = sdk.Registration{
				Commands: []sdk.CommandDecl{{Name: cmdShowHost}},
				Pipes:    []sdk.PipeDecl{{Command: cmdShowHost, Name: aliasCPU, Expansion: "select vrp-count", Description: "The name show host already answers to"}},
			}
		case aliasCaseShape:
			registration = sdk.Registration{Commands: []sdk.CommandDecl{{Name: cmdShowShapeTypo, Shape: renderTable, Columns: []string{columnAddress, columnState}}}}
		default:
			panic("BUG: unknown alias provider fixture")
		}
		if len(args) != 0 {
			if len(args) != 1 {
				return fmt.Errorf("unexpected alias provider arguments: %q", args)
			}
			if args[0] != aliasRestartMode {
				return fmt.Errorf("unexpected alias provider arguments: %q", args)
			}
			// Only the driver arms the replacement, after the first process
			// answers. A declaration probe must never advance a generation.
			_, markerErr := os.Stat(aliasRestartMarker)
			if errors.Is(markerErr, os.ErrNotExist) {
				registration = sdk.Registration{}
			} else if markerErr != nil {
				return markerErr
			}
			// This valid sibling is served by the first process and offered
			// again by the malformed replacement; neither may leak afterward.
			registration.Commands = append(registration.Commands, sdk.CommandDecl{Name: aliasGenerationCommand})
		}
		// Each command the provider declares is the path of a ze:command node.
		// show host is one of ze's own, and the join refuses a module that
		// declares a command ze holds, so the module carries the provider's
		// other commands. The collision provider then brings the same module
		// on both starts, so its replacement reaches the pipe-alias refusal it
		// exists for; the shape provider's replacement brings another one, and
		// the answer-shapes check, which runs before schema-unchanged, still
		// refuses it first.
		owned := slices.DeleteFunc(slices.Clone(registration.Commands), func(decl sdk.CommandDecl) bool {
			return decl.Name == cmdShowHost
		})
		registration.Schemas = fixtureCommandSchemas(name, owned)
		if declared, err := answerQuery(&registration); declared {
			return err
		}
		plugin, err := newObserver(name)
		if err != nil {
			return err
		}
		defer plugin.Close() //nolint:errcheck // fixture teardown, so a close failure changes no assertion
		plugin.OnExecuteCommand(func(_, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
			switch command {
			case aliasGenerationCommand:
				return statusDone, map[string]any{"provider": name}, nil
			case cmdShowPipealiasCounters:
				return statusDone, pipeAnswer("pipe-alias-probe", "servers"), nil
			case cmdShowPipehelpCounters:
				return statusDone, map[string]any{
					fieldKind:     "pipe-help-probe",
					fieldVRPCount: 7,
					"servers": []map[string]any{
						{fieldAddress: "192.0.2.101", fieldState: stateEstablished},
					},
				}, nil
			case cmdShowNsaliasCounters:
				return statusDone, pipeAnswer("pipe-alias-scope-probe", "rows"), nil
			case "show nsalias counters rows":
				return statusDone, map[string]any{fieldRows: pipeRows()}, nil
			default:
				return statusError, map[string]any{fieldError: "unknown: " + command}, nil
			}
		})
		return plugin.Run(ctx, &registration)
	}
}

func pipeRows() []map[string]any {
	return []map[string]any{
		{fieldAddress: "192.0.2.101", fieldState: stateEstablished},
		{fieldAddress: "192.0.2.102", fieldState: "connecting"},
	}
}

func pipeAnswer(kind, rowsKey string) map[string]any {
	return map[string]any{fieldKind: kind, fieldVRPCount: 7, rowsKey: pipeRows()}
}

// daemonReadyDelay is the cadence of the wait for a fixture daemon's ready file.
// The COUNT comes from WaitAttempts, so the wait is 75% of the budget the .ci
// declared, and the fallback 450 is the 45 seconds this constant held when it
// was written by hand.
//
// It was a bare 450, and before that 300 (30 seconds), which is generous on an
// idle machine and not enough on a loaded one: `./le test stress-repro run suite
// "plugin --draft" test command-catalog-plugin-shape any-failure iterations
// 80` reproduced "daemon did not become ready" on invocation 49 at 64 burners
// and 16 parallel, with an empty daemon stderr, so the daemon was still starting
// when the wait gave up. 45 seconds was then chosen to stay inside the 60-second
// budget those .ci files declare. That reasoning is the derivation this helper
// now performs: it kept the two numbers in step by hand, and either one could
// move without the other.
const (
	daemonReadyDelay    = 100 * time.Millisecond
	daemonReadyFallback = 450
)

type fixtureDaemon struct {
	command *exec.Cmd
	stdout  bytes.Buffer
	stderr  bytes.Buffer
	done    chan struct{}
	workdir string
}

// fixtureDaemonBootExit is a joined process which exited before its ready
// file was published. A readiness timeout or a launch error is a different outcome.
type fixtureDaemonBootExit struct {
	code   int
	output string
}

func (exit *fixtureDaemonBootExit) Error() string { return exit.output }

func startFixtureDaemon(ctx context.Context, args []string, config string) (*fixtureDaemon, []string, error) {
	bgpPort, err := parsePort(args, 0)
	if err != nil {
		return nil, nil, err
	}
	code, hash, passwordErr, err := runCaptured(ctx, os.Environ(), "secret\n", "ze", "passwd")
	if err != nil {
		return nil, nil, fmt.Errorf("ze passwd did not run: %w\n%s", err, passwordErr)
	}
	if code != 0 {
		return nil, nil, fmt.Errorf("ze passwd exited %d, want 0\n%s", code, passwordErr)
	}
	config = strings.ReplaceAll(config, "$PASSWORD_HASH", strings.TrimSpace(hash))
	workdir, err := os.MkdirTemp("", "ze-plugin-alias-")
	if err != nil {
		return nil, nil, err
	}
	keepWorkdir := false
	defer func() {
		if !keepWorkdir {
			_ = os.RemoveAll(workdir)
		}
	}()
	configPath := filepath.Join(workdir, "ze.conf")
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		return nil, nil, err
	}
	daemon, cliEnv, err := launchFixtureDaemon(ctx, workdir, bgpPort)
	if err != nil {
		return nil, nil, err
	}
	keepWorkdir = true
	return daemon, cliEnv, nil
}

// launchFixtureDaemon starts ze on the ze.conf of workdir, with workdir as its
// config directory, waits for it to be ready, and answers the daemon and the
// environment a `ze` client reaches it with. It is the launch half of
// startFixtureDaemon, apart so a fixture that proves a restart starts a second
// daemon on the directory the first one left (fixtureDaemon.halt). A daemon
// that fails to start is stopped, and its directory removed.
func launchFixtureDaemon(ctx context.Context, workdir string, bgpPort int) (*fixtureDaemon, []string, error) {
	configPath := filepath.Join(workdir, "ze.conf")
	sshAddr := filepath.Join(workdir, "ssh.addr")
	ready := filepath.Join(workdir, "ready")
	// A second start in one directory must not read the address and the
	// ready mark the first one left.
	for _, stale := range []string{sshAddr, ready} {
		if err := os.Remove(stale); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, nil, err
		}
	}
	env := append(daemonRootEnvironment(os.Environ(), workdir),
		"ZE_SSH_EPHEMERAL="+sshAddr,
		"ZE_READY_FILE="+ready,
		envTestBGPPort+"="+strconv.Itoa(bgpPort),
	)
	daemon := &fixtureDaemon{
		command: exec.CommandContext(ctx, "ze", "-f", configPath), //nolint:gosec // the fixture chooses the program and its arguments
		done:    make(chan struct{}),
		workdir: workdir,
	}
	daemon.command.Env = env
	daemon.command.Stdout = &daemon.stdout
	daemon.command.Stderr = &daemon.stderr
	if err := daemon.command.Start(); err != nil {
		return nil, nil, err
	}
	go func() {
		_ = daemon.command.Wait()
		close(daemon.done)
	}()
	readyOK := false
	for range WaitAttempts(75, daemonReadyDelay, daemonReadyFallback) {
		_, addressErr := os.Stat(sshAddr)
		_, readyErr := os.Stat(ready)
		if addressErr == nil && readyErr == nil {
			readyOK = true
			break
		}
		select {
		case <-daemon.done:
			var output textbuf.Buffer
			output.Str("daemon exited early\nstdout:\n").Str(daemon.stdout.String()).Str("\nstderr:\n").Str(daemon.stderr.String())
			if _, err := os.Stat(ready); errors.Is(err, os.ErrNotExist) {
				return nil, nil, &fixtureDaemonBootExit{code: daemon.command.ProcessState.ExitCode(), output: output.String()}
			}
			return nil, nil, errors.New(output.String())
		case <-ctx.Done():
			_ = daemon.stop()
			return nil, nil, ctx.Err()
		case <-time.After(daemonReadyDelay):
		}
	}
	if !readyOK {
		_ = daemon.stop()
		return nil, nil, fmt.Errorf("daemon did not become ready\nstdout:\n%s\nstderr:\n%s", daemon.stdout.String(), daemon.stderr.String())
	}
	address, err := os.ReadFile(sshAddr) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		_ = daemon.stop()
		return nil, nil, err
	}
	host, port, err := net.SplitHostPort(strings.TrimSpace(string(address)))
	if err != nil {
		_ = daemon.stop()
		return nil, nil, fmt.Errorf("bad SSH address %q: %w", address, err)
	}
	cliEnv := append(daemonRootEnvironment(os.Environ(), workdir), "ZE_SSH_HOST="+host, "ZE_SSH_PORT="+port, "ZE_SSH_USERNAME=ci", "ZE_SSH_PASSWORD=secret")
	return daemon, cliEnv, nil
}

// stop ends the daemon and removes its directory.
func (daemon *fixtureDaemon) stop() error {
	defer os.RemoveAll(daemon.workdir) //nolint:errcheck // isolated fixture state is best-effort cleanup
	return daemon.halt()
}

// halt ends the daemon and keeps its directory, so its store and its saved
// config are there for a second start (launchFixtureDaemon). Once it returns
// the process has ended, and its stdout and stderr are complete. The caller
// MUST still call stop, on this daemon or on the one started next in the same
// directory, to remove the directory.
func (daemon *fixtureDaemon) halt() error {
	if daemon.command.Process == nil {
		return nil
	}
	_ = daemon.command.Process.Signal(syscall.SIGTERM)
	select {
	case <-daemon.done:
		return nil
	case <-time.After(5 * time.Second):
		_ = daemon.command.Process.Kill()
		<-daemon.done
		return nil
	}
}

func cli11(ctx context.Context, env []string, command string) (int, string, string, error) {
	return runCaptured(ctx, env, "", "ze", "cli", "-c", command)
}

func aliasDriver(which aliasCase) Driver {
	return func(ctx context.Context, args []string) error {
		config := aliasConfig(which)
		var refusal []string
		switch which {
		case aliasCaseBasic, aliasCaseHelp, aliasCaseNamespaced:
			// These valid declarations start on the first boot.
		case aliasCaseCollision:
			refusal = []string{"pipe alias refused", caseNamePipeAliasThief, aliasCPU, cmdShowHost, "already registered"}
		case aliasCaseShape:
			refusal = []string{"answer shape", caseNameShapeTypo, cmdShowShapeTypo, renderTable}
		}
		if refusal != nil {
			unexpected, _, bootErr := startFixtureDaemon(ctx, args, config)
			if bootErr == nil {
				_ = unexpected.stop()
				return errors.New("ze became ready with the malformed configured declaration")
			}
			exit, ok := errors.AsType[*fixtureDaemonBootExit](bootErr)
			if !ok {
				return fmt.Errorf("expected ze to refuse the configured declaration at boot with exit 1: %w", bootErr)
			}
			if exit.code != 1 {
				return fmt.Errorf("expected ze to refuse the configured declaration with exit 1, got %d: %w", exit.code, bootErr)
			}
			if err := aliasRefusalInLog(exit.output, refusal); err != nil {
				return fmt.Errorf("configured boot: %w", err)
			}
			config = aliasConfig(which, aliasRestartMode)
		}
		daemon, cliEnv, err := startFixtureDaemon(ctx, args, config)
		if err != nil {
			return err
		}
		defer daemon.stop() //nolint:errcheck // fixture teardown, so a close failure changes no assertion

		run := func(command string) (int, string, string, error) { return cli11(ctx, cliEnv, command) }
		cli := func(command string) (string, error) {
			code, out, stderr, runErr := run(command)
			if runErr != nil || code != 0 {
				return "", fmt.Errorf("%s exit=%d: %w %s%s", command, code, runErr, out, stderr)
			}
			return out, nil
		}

		switch which {
		case aliasCaseBasic:
			return runBasicAlias(ctx, cli, run)
		case aliasCaseHelp:
			return runAliasHelp(ctx, cli)
		case aliasCaseNamespaced:
			return runNamespacedAlias(ctx, cli, run)
		case aliasCaseCollision, aliasCaseShape:
			if err := runRefusedAliasRestart(ctx, which, daemon, cli, run, refusal); err != nil {
				return err
			}
			fmt.Println("OK")
			return nil
		default:
			panic("BUG: unknown alias driver fixture")
		}
	}
}

func aliasRefusalInLog(output string, words []string) error {
	for line := range strings.SplitSeq(output, "\n") {
		matches := true
		for _, word := range words {
			if !strings.Contains(line, word) {
				matches = false
				break
			}
		}
		if matches {
			return nil
		}
	}
	return fmt.Errorf("no refusal names %q together in the daemon output:\n%s", words, output)
}

func runRefusedAliasRestart(ctx context.Context, which aliasCase, daemon *fixtureDaemon, cli func(string) (string, error), run func(string) (int, string, string, error), refusal []string) error {
	name := aliasProviderName(which)
	reply, err := cli(aliasGenerationCommand + " | raw")
	if err != nil {
		return err
	}
	var first struct {
		Provider string `json:"provider"`
	}
	if err := json.Unmarshal([]byte(reply), &first); err != nil {
		return err
	}
	if first.Provider != name {
		return fmt.Errorf("first generation must serve %s: %s", name, reply)
	}
	if err := os.WriteFile(filepath.Join(daemon.workdir, aliasRestartMarker), []byte(name), 0o600); err != nil {
		return err
	}
	code, out, stderr, err := run("request plugin restart " + name)
	if err != nil {
		return err
	}
	if code != 1 {
		return fmt.Errorf("restart must refuse %s, got exit %d: %s%s", name, code, out, stderr)
	}
	if !strings.Contains(out+stderr, "plugin "+name+" did not start again") {
		return fmt.Errorf("restart did not report the failed replacement of %s: %s%s", name, out, stderr)
	}
	if err := runCollisionAlias(ctx, cli); err != nil {
		return err
	}
	catalog, err := cli("system command list | raw")
	if err != nil {
		return err
	}
	if err := checkRefusedAliasCatalog(catalog, which); err != nil {
		return err
	}
	if which == aliasCaseShape {
		code, out, stderr, err = run("show shape typo")
		if err != nil {
			return err
		}
		if code == 0 {
			return fmt.Errorf("refused plugin still serves command: %s%s", out, stderr)
		}
	}
	if err := daemon.halt(); err != nil {
		return err
	}
	return aliasRefusalInLog(daemon.stderr.String(), refusal)
}

func checkRefusedAliasCatalog(raw string, which aliasCase) error {
	var catalog struct {
		Commands []struct {
			Value string `json:"value"`
		} `json:"commands"`
	}
	if err := json.Unmarshal([]byte(raw), &catalog); err != nil {
		return err
	}
	// The collision provider claims ze's own `show host`, and a refused
	// restart must leave that command in the catalog.
	var hasOriginal bool
	for _, row := range catalog.Commands {
		switch row.Value {
		case cmdShowHost:
			hasOriginal = true
		case aliasGenerationCommand:
			return fmt.Errorf("the command catalog retained the refused plugin's %q", row.Value)
		case cmdShowShapeTypo:
			if which == aliasCaseShape {
				return errors.New("the command catalog published the refused shape")
			}
		}
	}
	if !hasOriginal {
		return fmt.Errorf("the command catalog lost %q", cmdShowHost)
	}
	return nil
}

func runBasicAlias(ctx context.Context, cli func(string) (string, error), run func(string) (int, string, string, error)) error {
	var whole string
	if !Poll(ctx, 100, 100*time.Millisecond, func() bool {
		var err error
		whole, err = cli("show pipealias counters | json")
		return err == nil && strings.Contains(whole, "vrp-count")
	}) {
		return errors.New("plugin command never answered")
	}
	if !strings.Contains(whole, "192.0.2.101") {
		return fmt.Errorf("rows missing from whole answer: %q", whole)
	}
	only, err := cli("show pipealias counters | totals | json")
	if err != nil {
		return err
	}
	if !strings.Contains(only, "vrp-count") || !strings.Contains(only, "pipe-alias-probe") || strings.Contains(only, "192.0.2.101") || strings.Contains(only, "192.0.2.102") {
		return fmt.Errorf("bad totals answer: %q", only)
	}
	_, out, stderr, _ := run("system command list | totals | json")
	if !strings.Contains(out+stderr, "unknown pipe operator: totals") {
		return fmt.Errorf("totals reached unrelated command: %q %q", out, stderr)
	}
	fmt.Println("OK")
	return nil
}

func runAliasHelp(ctx context.Context, cli func(string) (string, error)) error {
	if !Poll(ctx, 100, 100*time.Millisecond, func() bool {
		out, err := cli("show pipehelp counters | json")
		return err == nil && strings.Contains(out, "vrp-count")
	}) {
		return errors.New("plugin command never answered")
	}
	helpFor := func(name string) (map[string]any, error) {
		out, err := cli("show command help \"" + name + "\" | json")
		if err != nil {
			return nil, err
		}
		var doc map[string]any
		err = json.Unmarshal([]byte(out), &doc)
		return doc, err
	}
	declared, err := helpFor("show pipehelp counters")
	if err != nil {
		return err
	}
	if declared[fieldCommand] != cmdShowPipehelpCounters {
		return fmt.Errorf("help does not name plugin command: %v", declared)
	}
	aliases := aliasMap(declared)
	totals := aliases["totals"]
	if totals == nil || totals["description"] != descriptionCountersAlone || totals["expansion"] != expansionVRPCount {
		return fmt.Errorf("bad declared alias help: %v", declared)
	}
	// The in-tree pipe aliases sit on `show host`, which registers them in
	// init(). `show bgp peer` registers no `| peers` alias since that view went
	// (docs/architecture/api/commands.md, the 2026-12-14 rows), and no
	// `| summary` of BGP's own: bare `show bgp` carries `| summary` as a
	// declared override (the third 2026-12-14 row).
	host, err := helpFor(cmdShowHost)
	if err != nil {
		return err
	}
	carried := aliasMap(host)
	if carried[aliasCPU] == nil {
		return fmt.Errorf("bad built-in alias help (missing cpu): %v", host)
	}
	if carried[aliasCPU]["expansion"] == "" {
		return fmt.Errorf("bad built-in alias help (empty cpu expansion): %v", host)
	}
	builtin, err := helpFor(cmdShowBGP)
	if err != nil {
		return err
	}
	if peerAliases := aliasMap(builtin); peerAliases[aliasPeers] != nil {
		return fmt.Errorf("built-in alias help still carries the peers alias show bgp peer dropped: %v", builtin)
	}
	if peerOverrides := overrideMap(builtin); peerOverrides[aliasSummary] != nil {
		return fmt.Errorf("show bgp peer declares a summary of BGP's own, which bare show bgp carries: %v", builtin)
	}
	speaker, err := helpFor("show bgp")
	if err != nil {
		return err
	}
	overrides := overrideMap(speaker)
	if overrides[aliasSummary] == nil {
		return fmt.Errorf("bad built-in override help (missing summary on show bgp): %v", speaker)
	}
	if overrides[aliasSummary]["description"] == "" {
		return fmt.Errorf("bad built-in override help (empty summary description on show bgp): %v", speaker)
	}
	bare, err := helpFor("system command list")
	if err != nil {
		return err
	}
	if aliases := aliasMap(bare); len(aliases) != 0 {
		return fmt.Errorf("bare command reports aliases: %v", bare)
	}
	fmt.Println("OK")
	return nil
}

// aliasMap answers the alias entries of a `show command help` answer by name:
// its `pipe-operations` entries whose source is `alias`.
func aliasMap(doc map[string]any) map[string]map[string]any {
	return pipeOpsBySource(doc, "alias")
}

// overrideMap answers the override entries of a `show command help` answer by
// name: its `pipe-operations` entries whose source is `override`.
func overrideMap(doc map[string]any) map[string]map[string]any {
	return pipeOpsBySource(doc, "override")
}

func pipeOpsBySource(doc map[string]any, wantSource string) map[string]map[string]any {
	result := make(map[string]map[string]any)
	rows, _ := doc["pipe-operations"].([]any)
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		if source, _ := row["source"].(string); source != wantSource {
			continue
		}
		name, _ := row[fieldName].(string)
		result[name] = row
	}
	return result
}

func runNamespacedAlias(ctx context.Context, cli func(string) (string, error), run func(string) (int, string, string, error)) error {
	if !Poll(ctx, 100, 100*time.Millisecond, func() bool {
		out, err := cli("show nsalias counters | json")
		return err == nil && strings.Contains(out, "vrp-count")
	}) {
		return errors.New("plugin parent command never answered")
	}
	leaf, err := cli("show nsalias counters rows | json")
	if err != nil {
		return fmt.Errorf("show nsalias counters rows did not answer: %q: %w", leaf, err)
	}
	if !strings.Contains(leaf, "192.0.2.101") {
		return fmt.Errorf("leaf command answers no rows: %q", leaf)
	}
	only, err := cli("show nsalias counters | totals | json")
	if err != nil {
		return fmt.Errorf("show nsalias counters | totals did not answer: %q: %w", only, err)
	}
	if !strings.Contains(only, "vrp-count") {
		return fmt.Errorf("the totals view answers no vrp-count: %q", only)
	}
	if strings.Contains(only, "192.0.2.101") {
		return fmt.Errorf("the totals view answers the rows it replaces: %q", only)
	}
	for _, command := range []string{"show nsalias counters rows | totals | json", "system command list | totals | json"} {
		_, out, stderr, _ := run(command)
		if !strings.Contains(out+stderr, "unknown pipe operator: totals") {
			return fmt.Errorf("totals reached %q: %q %q", command, out, stderr)
		}
	}
	fmt.Println("OK")
	return nil
}

func runCollisionAlias(_ context.Context, cli func(string) (string, error)) error {
	// Bare `show bgp` answers the whole BGP data: the router-level object with
	// every configured peer's row under "peers" (docs/architecture/api/commands.md,
	// Design decisions, the second 2026-12-14 row).
	whole, err := cli("show bgp | json")
	if err != nil {
		return err
	}
	if !strings.Contains(whole, "192.0.2.1") || !strings.Contains(whole, "10.255.255.254") {
		return fmt.Errorf("bad whole BGP answer: %q", whole)
	}
	// The router-id is a field of the router-level object the whole answer
	// opens with, the object the peer list `show bgp peer` answers without.
	var router map[string]any
	if err := json.Unmarshal([]byte(whole), &router); err != nil {
		return fmt.Errorf("bad whole BGP answer, want the router-level object: %q: %w", whole, err)
	}
	if router[fieldRouterID] != "10.255.255.254" {
		return fmt.Errorf("bad whole BGP answer, want router-id 10.255.255.254 at its top: %q", whole)
	}
	// Two counters the summary's compact session table leaves out, present in
	// the whole answer so their absence below is the alias's selection.
	counters := []string{columnConnectionsDropped, columnKeepalivesReceived}
	for _, key := range counters {
		if !strings.Contains(whole, key) {
			return fmt.Errorf("the whole BGP answer does not carry %s: %q", key, whole)
		}
	}
	// `show bgp | summary` is the speaker header above the compact peer table
	// (the third 2026-12-14 row).
	only, err := cli("show bgp | summary | json")
	if err != nil {
		return fmt.Errorf("show bgp | summary: %w", err)
	}
	if !strings.Contains(only, "10.255.255.254") {
		return fmt.Errorf("bad summary answer, want the router-id: %q", only)
	}
	if !strings.Contains(only, "192.0.2.1") {
		return fmt.Errorf("bad summary answer, want the session rows: %q", only)
	}
	for _, key := range counters {
		if strings.Contains(only, key) {
			return fmt.Errorf("bad summary answer, it kept the counter %s: %q", key, only)
		}
	}
	rows, err := cli("show bgp peer | json")
	if err != nil {
		return fmt.Errorf("show bgp peer: %w", err)
	}
	if !strings.Contains(rows, "192.0.2.1") {
		return fmt.Errorf("bad show bgp peer answer, want the peer rows: %q", rows)
	}
	// `show bgp peer` answers the peer rows alone: the router-level object,
	// and the router-id at its top, are gone (the second 2026-12-14 row). Each
	// row carries the router-id of its own session, so finding the address in
	// the text tests nothing about the shape: the shape of the answer does.
	var peerRows []map[string]any
	if err := json.Unmarshal([]byte(rows), &peerRows); err != nil {
		return fmt.Errorf("bad show bgp peer answer, it kept the router-level object, want the peer rows alone: %q: %w", rows, err)
	}
	if !slices.ContainsFunc(peerRows, func(row map[string]any) bool { return row[fieldAddress] == addrTestNet1First }) {
		return fmt.Errorf("bad show bgp peer answer, no row for peer 192.0.2.1: %q", rows)
	}
	return nil
}

func aliasProviderName(which aliasCase) string {
	return map[aliasCase]string{
		aliasCaseBasic:      "pipe-alias-provider",
		aliasCaseHelp:       "pipe-help-provider",
		aliasCaseNamespaced: "pipe-alias-scope-provider",
		aliasCaseCollision:  caseNamePipeAliasThief,
		aliasCaseShape:      caseNameShapeTypo,
	}[which]
}

func aliasConfig(which aliasCase, providerArgs ...string) string {
	provider := map[aliasCase]string{
		aliasCaseBasic:      "plugin/pipe-alias/provider",
		aliasCaseHelp:       "plugin/pipe-alias-help/provider",
		aliasCaseNamespaced: "plugin/pipe-alias-namespaced/provider",
		aliasCaseCollision:  "plugin/pipe-alias-collision/provider",
		aliasCaseShape:      "plugin/shape-declaration-refused/provider",
	}[which]
	if len(providerArgs) != 0 {
		provider += " " + strings.Join(providerArgs, " ")
	}
	pluginName := aliasProviderName(which)
	bgp := ""
	if which == aliasCaseHelp {
		bgp = "bgp { router-id 192.0.2.254; session { asn { local 65000; } } }\n"
	}
	if which == aliasCaseCollision || which == aliasCaseShape {
		bgp = `bgp {
    router-id 10.255.255.254
    session { asn { local 65000 } }
    group transit {
        peer peer1 {
            connection { remote { ip 192.0.2.1 } local { ip 127.0.0.1 } }
            session { asn { remote 65001 } }
        }
    }
}
`
	}
	return bgp + `bus {
    endpoint ` + pluginName + ` {
        external {
            run "le test fixture ` + provider + `"
        }
        encoding json
    }
}
system {
    authentication {
        user ci {
            password "$PASSWORD_HASH"
            profile [ admin ]
        }
    }
    authorization {
        profile admin { run { default-action allow; } edit { default-action allow; } }
    }
}
`
}
