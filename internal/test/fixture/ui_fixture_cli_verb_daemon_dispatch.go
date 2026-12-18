// Design: docs/architecture/cli/command-verbs.md -- CLI verb daemon dispatch functional fixture

package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

func init() {
	Register("ui/cli-verb-daemon-dispatch", uiDriver(runCLIVerbDaemonDispatch))
}

type uiCliVerbDaemonDispatchCommandResult struct {
	code int
	out  string
}

type uiCliVerbDaemonDispatchDaemonProcess struct {
	cmd     *exec.Cmd
	stdout  bytes.Buffer
	stderr  bytes.Buffer
	done    chan error
	waited  bool
	waitErr error
}

func runCLIVerbDaemonDispatch(ctx context.Context) (retErr error) {
	workDir, err := os.MkdirTemp("", "ze-cli-verb-daemon-dispatch-")
	if err != nil {
		return fmt.Errorf("create fixture directory: %w", err)
	}
	defer os.RemoveAll(workDir) //nolint:errcheck // fixture cleanup

	passwordHash, err := uiCliVerbDaemonDispatchMakePasswordHash(ctx, workDir)
	if err != nil {
		return err
	}

	config := `system {
    authentication {
        user ci {
            password "` + passwordHash + `"
            profile [ admin ]
        }
    }
    authorization {
        profile admin { run { default-action allow; } edit { default-action allow; } }
    }
}
`
	if err := os.WriteFile(filepath.Join(workDir, "verb.conf"), []byte(config), 0o600); err != nil {
		return fmt.Errorf("write verb.conf: %w", err)
	}

	sshAddrPath, err := filepath.Abs(filepath.Join(workDir, "ssh.addr"))
	if err != nil {
		return fmt.Errorf("resolve ssh.addr: %w", err)
	}
	readyPath, err := filepath.Abs(filepath.Join(workDir, "ready"))
	if err != nil {
		return fmt.Errorf("resolve ready file: %w", err)
	}
	configDir, err := filepath.Abs(workDir)
	if err != nil {
		return fmt.Errorf("resolve config directory: %w", err)
	}

	daemonEnv := uiCliVerbDaemonDispatchEnvironment(map[string]string{
		envSSHEphemeral: sshAddrPath,
		envReadyFile:    readyPath,
		envConfigDir:    configDir,
	})
	daemon, err := uiCliVerbDaemonDispatchStartDaemon(ctx, workDir, daemonEnv)
	if err != nil {
		return err
	}
	defer func() {
		if daemon == nil {
			return
		}
		if stopErr := daemon.stop(); retErr == nil && stopErr != nil {
			retErr = stopErr
		}
	}()

	// Both files are startup barriers. The daemon must also remain alive during
	// all 200 checks. The 100 ms interval keeps the original 20 second bound.
	if err := pollDaemonReady(ctx, daemon, sshAddrPath, readyPath); err != nil {
		return err
	}

	addrBytes, err := os.ReadFile(sshAddrPath) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return fmt.Errorf("read ssh.addr: %w", err)
	}
	addr := strings.TrimSpace(string(addrBytes))
	host, port, found := strings.CutLast(addr, ":")
	if !found {
		return fmt.Errorf("invalid ssh.addr %q", addr)
	}
	cliEnv := uiCliVerbDaemonDispatchEnvironment(map[string]string{
		envSSHHost:     host,
		envSSHPort:     port,
		envSSHUsername: "ci",
		envSSHPassword: valueSecret,
		envConfigDir:   configDir,
	})

	run := func(args ...string) (uiCliVerbDaemonDispatchCommandResult, error) {
		return uiCliVerbDaemonDispatchRunZE(ctx, workDir, cliEnv, args...)
	}

	// 1. A daemon-dispatched child beneath a grouping container must resolve
	// through the verb-relative tree and dispatch on its absolute daemon path.
	r, err := run("show", "log", "levels")
	if err != nil {
		return err
	}
	if r.code != 0 {
		return fmt.Errorf("ze show log levels exit=%d: %s", r.code, r.out)
	}
	if !strings.Contains(r.out, "levels") {
		return errors.New(r.out)
	}

	// 2. A complete path rooted beneath another verb must not acquire an extra
	// show prefix.
	r, err = run("show", "system", "subsystem", "list")
	if err != nil {
		return err
	}
	if r.code != 0 {
		return fmt.Errorf("ze show system subsystem list exit=%d: %s", r.code, r.out)
	}
	if !strings.Contains(r.out, "subsystems") {
		return errors.New(r.out)
	}

	// 3. The raw CLI resolver must reach the same daemon command.
	r, err = run("cli", "-c", "show log levels")
	if err != nil {
		return err
	}
	if r.code != 0 {
		return fmt.Errorf("ze cli -c \"show log levels\" exit=%d: %s", r.code, r.out)
	}

	// 4. An undeclared grouping container lists its children and fails.
	r, err = run("show", "policy")
	if err != nil {
		return err
	}
	if r.code != 1 {
		return fmt.Errorf("ze show policy exit=%d, want 1: %s", r.code, r.out)
	}
	if !strings.Contains(r.out, "subcommands") {
		return errors.New(r.out)
	}
	if !strings.Contains(r.out, "list") {
		return errors.New(r.out)
	}

	// 5. The bare host alias must return inventory while the daemon is up.
	r, err = run("show", "host")
	if err != nil {
		return err
	}
	if r.code != 0 {
		return fmt.Errorf("ze show host (daemon up) exit=%d, want 0: %s", r.code, r.out)
	}
	if strings.Contains(r.out, "unknown command") {
		return fmt.Errorf("ze show host (daemon up) answered unknown command: %s", r.out)
	}
	if strings.Contains(r.out, "subcommands") {
		return fmt.Errorf("ze show host (daemon up) printed a subcommand list: %s", r.out)
	}
	// This field is present on every supported Unix. Unlike the platform section
	// key, it remains visible when rendering unwraps a single surviving section.
	if !strings.Contains(r.out, "fd-limit-hard-max") {
		return fmt.Errorf("ze show host (daemon up) returned no inventory: %s", r.out)
	}

	// 6. `show host all`, a word show host does not take, gets the ordinary
	// leftover-word refusal (command.leftoverRefusal): the problem names the
	// word, and the fix is the command piped to its first view. Declaring a
	// bare parent command (`show host`, `show version`) must never shadow a
	// declared child command (`show host trend`, `show version list`).
	r, err = run("show", "host", "all")
	if err != nil {
		return err
	}
	if r.code == 0 {
		return fmt.Errorf("ze show host all (daemon up) exit=0, want non-zero refusal: %s", r.out)
	}
	if !strings.Contains(r.out, `"show host all" holds the word all, which show host does not take`) {
		return fmt.Errorf("ze show host all refusal does not name the word show host does not take: %s", r.out)
	}
	if !strings.Contains(r.out, "show host declares no argument or view that takes them") {
		return fmt.Errorf("ze show host all refusal does not say why: %s", r.out)
	}
	if !strings.Contains(r.out, "fix: show host | cpu") {
		return fmt.Errorf("ze show host all refusal missing the fix show host | cpu: %s", r.out)
	}
	r, err = run("show", "host", "trend")
	if err != nil {
		return err
	}
	if r.code != 0 {
		return fmt.Errorf("ze show host trend (daemon up) exit=%d, want 0: %s", r.code, r.out)
	}
	if strings.Contains(r.out, "unknown command") {
		return fmt.Errorf("ze show host trend answered unknown command: %s", r.out)
	}
	r, err = run("show", "version", "list")
	if err != nil {
		return err
	}
	if r.code != 0 {
		return fmt.Errorf("ze show version list (daemon up) exit=%d, want 0: %s", r.code, r.out)
	}

	// 7. A positional value tail must not be mistaken for path words.
	r, err = run("show", "system", "sockets", "port", "179")
	if err != nil {
		return err
	}
	if r.code != 0 {
		return fmt.Errorf("ze show system sockets port 179 exit=%d: %s", r.code, r.out)
	}
	if strings.Contains(r.out, "unknown command") {
		return fmt.Errorf("ze show system sockets port 179 answered unknown command: %s", r.out)
	}

	// 8. The named value must reach port's uint32 validator.
	r, err = run("show", "system", "sockets", "port", "not-a-number")
	if err != nil {
		return err
	}
	if r.code != 1 {
		return fmt.Errorf("ze show system sockets port not-a-number exit=%d, want 1: %s", r.code, r.out)
	}
	if !strings.Contains(r.out, `port: "not-a-number" is not an unsigned integer`) {
		return fmt.Errorf("the value never reached the port argument: %s", r.out)
	}
	if !strings.Contains(r.out, "not-a-number") {
		return fmt.Errorf("the daemon did not receive the typed value: %s", r.out)
	}

	// 10. A declared command's trailing value must reach the handler that reads
	// it. `show route lookup` states one `ip` leaf whose pattern admits this
	// token, so the daemon binds it and netip.ParseAddr is what refuses it. The
	// address is malformed on purpose, so nothing reaches the FIB.
	//
	// The token used to be `not-an-ip`, from before the leaf existed. The leaf
	// declares a pattern that token fails, so the daemon now refuses it ahead of
	// the handler and check 10b covers that half.
	verb, err := run("show", "route", "lookup", "1.2.3.4.5")
	if err != nil {
		return err
	}
	if verb.code != 1 {
		return fmt.Errorf("ze show route lookup 1.2.3.4.5 exit=%d, want 1: %s", verb.code, verb.out)
	}
	if strings.Contains(verb.out, "unknown command") {
		return fmt.Errorf("a declared value command answered unknown command: %s", verb.out)
	}
	if strings.Contains(verb.out, "usage:") {
		return fmt.Errorf("the value never reached the handler: %s", verb.out)
	}
	if !strings.Contains(verb.out, "invalid destination") {
		return fmt.Errorf("the value did not reach netip.ParseAddr: %s", verb.out)
	}
	if !strings.Contains(verb.out, "1.2.3.4.5") {
		return fmt.Errorf("the daemon did not receive the typed value: %s", verb.out)
	}

	// 10b. A value the declared type refuses is refused by the daemon, and the
	// message says why. The published form is `show route lookup <ip>`, a bare
	// value with no keyword, so a message offering `ip` as a valid keyword names
	// a spelling the grammar never asks for and drops the only fact the operator
	// needs (plan/journal/guard-addition-drops-what-it-refuses.md).
	typed, err := run("show", "route", "lookup", "not-an-ip")
	if err != nil {
		return err
	}
	if typed.code != 1 {
		return fmt.Errorf("ze show route lookup not-an-ip exit=%d, want 1: %s", typed.code, typed.out)
	}
	if strings.Contains(typed.out, "unknown command") {
		return fmt.Errorf("a value the type refuses answered unknown command: %s", typed.out)
	}
	if !strings.Contains(typed.out, "not-an-ip") {
		return fmt.Errorf("the refusal does not name the value: %s", typed.out)
	}
	if !strings.Contains(typed.out, `"not-an-ip" is not in the accepted format`) {
		return fmt.Errorf("the refusal does not say why the value was refused: %s", typed.out)
	}
	if strings.Contains(typed.out, "valid keywords") {
		return fmt.Errorf("a bare value slot was offered as a keyword: %s", typed.out)
	}

	// 11. The verb resolver and the daemon's raw-line resolver must agree. Reuse
	// the verb run from check 10 so this remains one verb launch, as before.
	dashC, err := run("cli", "-c", "show route lookup 1.2.3.4.5")
	if err != nil {
		return err
	}
	if verb.code != dashC.code {
		return fmt.Errorf("exit codes differ: verb=%d -c=%d", verb.code, dashC.code)
	}
	if verb.out != dashC.out {
		return fmt.Errorf("the verb form and `ze cli -c` disagree:\nverb:\n%s\n-c:\n%s", verb.out, dashC.out)
	}

	// 12. Widening value tails must retain unknown-command diagnosis.
	r, err = run("show", "nosuchthing")
	if err != nil {
		return err
	}
	if r.code != 1 {
		return fmt.Errorf("ze show nosuchthing exit=%d, want 1: %s", r.code, r.out)
	}
	if !strings.Contains(r.out, "unknown command") {
		return fmt.Errorf("an unknown command was accepted: %s", r.out)
	}

	// 13. A longer local registration beneath a declared daemon node must retain
	// its own longest-prefix dispatch, and pipe narrowing works via `ze cli -c`.
	r, err = run("show", "debug", "profile")
	if err != nil {
		return err
	}
	if r.code != 0 {
		return fmt.Errorf("ze show debug profile exit=%d, want 0: %s", r.code, r.out)
	}
	if strings.Contains(r.out, "no credentials") {
		return fmt.Errorf("the local command was sent to the daemon: %s", r.out)
	}
	r, err = run("cli", "-c", "show debug profile | limit name default")
	if err != nil {
		return err
	}
	if r.code != 0 {
		return fmt.Errorf("ze cli -c \"show debug profile | limit name default\" exit=%d, want 0: %s", r.code, r.out)
	}
	// The heading line names this handler and no other (drawDebugModules,
	// internal/plugins/debug/show.go).
	heading, _, _ := strings.Cut(r.out, "\n")
	if !slices.Equal(strings.Fields(heading), []string{"module", "level", "flags", "scopes"}) {
		return fmt.Errorf("the local debug-profile handler was not reached: %s", r.out)
	}
	if strings.Contains(r.out, "no credentials") {
		return fmt.Errorf("the local command was sent to the daemon: %s", r.out)
	}

	// 14. A short local registration must not swallow commands declared below
	// it, and a word typed after `show interface` (an interface name, a view)
	// must answer alike from the caller's process and from the daemon, whose
	// config here has no interface section. Expectations come from the daemon's
	// own answer. The two views hold live counters, so what they print is
	// compared with each number masked, as text and as JSON. The mistyped type
	// comes first, while no line has made this daemon load an interface backend.
	interfaceCases := []struct {
		argv  []string
		reads func(string) (string, error)
		want  string
	}{
		{argv: []string{argShow, argInterface, "|", pipeLimit, argType, "nosuchtype"}, want: "unknown interface type nosuchtype"},
		{argv: []string{argShow, argInterface, "scan"}},
		{argv: []string{argShow, argInterface, "rate"}},
		{argv: []string{argShow, argInterface, "pppoe-client"}},
		{argv: []string{argShow, argInterface, "delegated-prefix"}},
		{argv: []string{argShow, argInterface, "brief"}, want: `unknown interface "brief"`},
		{argv: []string{argShow, argInterface, fieldErrors}, reads: uiCliVerbDaemonDispatchMaskedText},
		{argv: []string{argShow, argInterface, "counters"}, reads: uiCliVerbDaemonDispatchMaskedText, want: "lo"},
		{argv: []string{argShow, argInterface, fieldErrors, "|", renderJSON}, reads: uiCliVerbDaemonDispatchMaskedJSON, want: `"interfaces":[`},
		{argv: []string{argShow, argInterface, "counters", "|", renderJSON}, reads: uiCliVerbDaemonDispatchMaskedJSON, want: `"name":"lo"`},
		{argv: []string{argShow, argInterface, "rate", nameNoSuchInterface}},
	}
	for _, test := range interfaceCases {
		out, compareErr := uiCliVerbDaemonDispatchSameAnswer(run, test.argv, test.reads)
		if compareErr != nil {
			return compareErr
		}
		line := strings.Join(test.argv, " ")
		if !strings.Contains(out, test.want) {
			return fmt.Errorf("ze %s does not answer %q: %s", line, test.want, out)
		}
		if strings.Contains(out, "ze interface show") {
			return fmt.Errorf("ze %s reached cmdShow and printed its usage: %s", line, out)
		}
	}

	if err := daemon.stop(); err != nil {
		return err
	}
	daemon = nil

	// 9. The same bare host argv must use its in-process fallback after the
	// daemon has stopped, rather than being treated as a grouping container.
	offlineEnv := uiCliVerbDaemonDispatchEnvironment(map[string]string{
		envSSHHost:     host,
		envSSHPort:     port,
		envSSHUsername: "ci",
		envSSHPassword: valueSecret,
		envConfigDir:   configDir,
	})
	r, err = uiCliVerbDaemonDispatchRunZE(ctx, workDir, offlineEnv, "show", "host")
	if err != nil {
		return err
	}
	if r.code != 0 {
		return fmt.Errorf("ze show host (daemon down) exit=%d, want 0: %s", r.code, r.out)
	}
	if strings.Contains(r.out, "subcommands") {
		return fmt.Errorf("ze show host printed a subcommand list instead of the inventory: %s", r.out)
	}
	if !strings.Contains(r.out, "fd-limit-hard-max") {
		return fmt.Errorf("ze show host (daemon down) returned no inventory: %s", r.out)
	}

	fmt.Println("OK")
	return nil
}

// uiCliVerbDaemonDispatchHostReads bounds how often one line is asked again
// because the host's interfaces changed under it.
const uiCliVerbDaemonDispatchHostReads = 5

// uiCliVerbDaemonDispatchSameAnswer runs argv as `ze <argv>` and as
// `ze cli -c "<argv>"` and answers what the two agree on, read through reads
// when it is set. A container started on the host between the two runs changes
// what either may list, so a difference is a failure only when the daemon
// answers the same again afterwards.
func uiCliVerbDaemonDispatchSameAnswer(
	run func(...string) (uiCliVerbDaemonDispatchCommandResult, error),
	argv []string, reads func(string) (string, error),
) (string, error) {
	line := strings.Join(argv, " ")
	ask := func(args ...string) (uiCliVerbDaemonDispatchCommandResult, error) {
		result, err := run(args...)
		if err != nil {
			return result, err
		}
		if reads == nil {
			return result, nil
		}
		if result.code != 0 {
			return result, fmt.Errorf("ze %s exit=%d, want 0: %s", strings.Join(args, " "), result.code, result.out)
		}
		result.out, err = reads(result.out)
		return result, err
	}
	daemon, err := ask("cli", "-c", line)
	if err != nil {
		return "", err
	}
	for range uiCliVerbDaemonDispatchHostReads {
		verb, verbErr := ask(argv...)
		if verbErr != nil {
			return "", verbErr
		}
		if verb == daemon {
			return verb.out, nil
		}
		again, againErr := ask("cli", "-c", line)
		if againErr != nil {
			return "", againErr
		}
		if again == daemon {
			return "", fmt.Errorf("ze %s and `ze cli -c \"%s\"` disagree: verb exit=%d -c exit=%d\nverb:\n%s\n-c:\n%s",
				line, line, verb.code, daemon.code, verb.out, daemon.out)
		}
		daemon = again
	}
	return "", fmt.Errorf("the answer of `ze cli -c \"%s\"` changed on each of %d runs, so the two forms were never compared",
		line, uiCliVerbDaemonDispatchHostReads)
}

// uiCliVerbDaemonDispatchMaskedNumber stands for every number of a masked
// answer.
const uiCliVerbDaemonDispatchMaskedNumber = "#"

// uiCliVerbDaemonDispatchMaskedText answers a text rendering with each word
// that is a whole number masked and each run of spaces folded, because a
// counter that gains a digit widens its column. A digit inside a word stays, so
// an interface name is compared as printed.
func uiCliVerbDaemonDispatchMaskedText(answer string) (string, error) {
	if strings.TrimSpace(answer) == "" {
		return "", errors.New("the command printed nothing")
	}
	lines := strings.Split(strings.TrimRight(answer, "\n"), "\n")
	for i, line := range lines {
		words := strings.Fields(line)
		for at, word := range words {
			if strings.Trim(word, "0123456789") == "" {
				words[at] = uiCliVerbDaemonDispatchMaskedNumber
			}
		}
		lines[i] = strings.Join(words, " ")
	}
	return strings.Join(lines, "\n"), nil
}

// uiCliVerbDaemonDispatchMaskedJSON answers a JSON rendering with every number
// masked, so two answers are equal when they hold the same interfaces, in the
// same order, with the same fields.
func uiCliVerbDaemonDispatchMaskedJSON(answer string) (string, error) {
	var document any
	if err := json.Unmarshal([]byte(answer), &document); err != nil {
		return "", fmt.Errorf("decode the answer: %w: %s", err, answer)
	}
	masked, err := json.Marshal(uiCliVerbDaemonDispatchMaskNumbers(document))
	if err != nil {
		return "", fmt.Errorf("encode the masked answer: %w", err)
	}
	return string(masked), nil
}

// uiCliVerbDaemonDispatchMaskNumbers masks the numbers of a decoded JSON
// value in place and answers it. Its depth is that of an answer ze printed,
// which json.Unmarshal bounds.
func uiCliVerbDaemonDispatchMaskNumbers(value any) any {
	switch typed := value.(type) {
	case float64:
		return uiCliVerbDaemonDispatchMaskedNumber
	case []any:
		for i := range typed {
			typed[i] = uiCliVerbDaemonDispatchMaskNumbers(typed[i])
		}
	case map[string]any:
		for key := range typed {
			typed[key] = uiCliVerbDaemonDispatchMaskNumbers(typed[key])
		}
	}
	return value
}

func uiCliVerbDaemonDispatchMakePasswordHash(ctx context.Context, workDir string) (string, error) {
	cmd := exec.CommandContext(ctx, "ze", "passwd")
	cmd.Dir = workDir
	cmd.Env = os.Environ()
	cmd.Stdin = strings.NewReader("secret\n")
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("ze passwd: %w: %s", err, stderr.String())
	}
	return strings.TrimSpace(stdout.String()), nil
}

func uiCliVerbDaemonDispatchStartDaemon(ctx context.Context, workDir string, env []string) (*uiCliVerbDaemonDispatchDaemonProcess, error) {
	d := &uiCliVerbDaemonDispatchDaemonProcess{done: make(chan error, 1)}
	d.cmd = exec.CommandContext(ctx, "ze", "-f", "verb.conf")
	d.cmd.Dir = workDir
	d.cmd.Env = env
	d.cmd.Stdout = &d.stdout
	d.cmd.Stderr = &d.stderr
	if err := d.cmd.Start(); err != nil {
		return nil, fmt.Errorf("start daemon: %w", err)
	}
	go func() {
		d.done <- d.cmd.Wait()
	}()
	return d, nil
}

func pollDaemonReady(ctx context.Context, daemon *uiCliVerbDaemonDispatchDaemonProcess, sshAddrPath, readyPath string) error {
	attempts := WaitAttempts(50, 100*time.Millisecond, 200)
	for attempt := range attempts {
		if exited, _ := daemon.pollExit(); exited {
			return fmt.Errorf("daemon exited early\nstdout:\n%s\nstderr:\n%s", daemon.stdout.String(), daemon.stderr.String())
		}
		if uiCliVerbDaemonDispatchPathExists(sshAddrPath) && uiCliVerbDaemonDispatchPathExists(readyPath) {
			return nil
		}
		if attempt == attempts-1 {
			break
		}

		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return ctx.Err()
		case <-timer.C:
		}
	}
	return errors.New("daemon did not become ready")
}

func uiCliVerbDaemonDispatchPathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (d *uiCliVerbDaemonDispatchDaemonProcess) pollExit() (bool, error) {
	if d.waited {
		return true, d.waitErr
	}
	select {
	case err := <-d.done:
		d.waited = true
		d.waitErr = err
		return true, err
	default:
		return false, nil
	}
}

func (d *uiCliVerbDaemonDispatchDaemonProcess) stop() error {
	if d.waited {
		return nil
	}
	if exited, _ := d.pollExit(); exited {
		return nil
	}

	signalErr := d.cmd.Process.Signal(syscall.SIGTERM)
	if d.wait(5 * time.Second) {
		return nil
	}
	if signalErr != nil {
		return fmt.Errorf("terminate daemon: %w", signalErr)
	}
	if err := d.cmd.Process.Kill(); err != nil {
		if exited, _ := d.pollExit(); !exited {
			return fmt.Errorf("kill daemon: %w", err)
		}
		return nil
	}
	if !d.wait(5 * time.Second) {
		return errors.New("daemon did not exit after kill")
	}
	return nil
}

func (d *uiCliVerbDaemonDispatchDaemonProcess) wait(timeout time.Duration) bool {
	if d.waited {
		return true
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-d.done:
		d.waited = true
		d.waitErr = err
		return true
	case <-timer.C:
		return false
	}
}

func uiCliVerbDaemonDispatchRunZE(ctx context.Context, workDir string, env []string, args ...string) (uiCliVerbDaemonDispatchCommandResult, error) {
	cmd := exec.CommandContext(ctx, "ze", args...) //nolint:gosec // the fixture chooses the program and its arguments
	cmd.Dir = workDir
	cmd.Env = env
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	out := stdout.String() + stderr.String()
	if err == nil {
		return uiCliVerbDaemonDispatchCommandResult{code: 0, out: out}, nil
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return uiCliVerbDaemonDispatchCommandResult{code: exitErr.ExitCode(), out: out}, nil
	}
	return uiCliVerbDaemonDispatchCommandResult{}, fmt.Errorf("run ze %s: %w", strings.Join(args, " "), err)
}

func uiCliVerbDaemonDispatchEnvironment(updates map[string]string) []string {
	return childEnvironment(os.Environ(), updates)
}
