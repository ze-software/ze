// Design: docs/architecture/api/commands.md -- pipe aliases and where they resolve
// Related: plugin_fixture_11_alias.go -- the daemon, the plugin and the config this reuses
// Related: ui_fixture_display_fill_completion.go -- the ANSI stripper this shares

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/creack/pty"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/core/env"
)

const (
	// pipeAliasReadTimeout bounds one wait for a word to appear on the screen.
	// The terminal delivers chunks and never ends, so a reader that will not
	// see its word has to stop on a clock.
	pipeAliasReadTimeout = 30 * time.Second
	// pipeAliasSettleTime is how long the screen is collected after Tab.
	// Nothing terminates a completion offer, so there is no marker to wait for.
	pipeAliasSettleTime = 3 * time.Second
)

func init() {
	registerFixture("ui/pipe-alias-completion", pipeAliasCompletion)
}

// pipeAliasCompletion drives the completion offer a plugin's declared pipe
// alias makes, in the session model the daemon hosts.
//
// The alias lives in the DAEMON's registry, and an interactive session's pipe
// chain is completed by whichever process runs the Bubble Tea model. An
// interactive `ze cli` and a plain ssh client with a pseudo-terminal both reach
// the model the DAEMON hosts (buildSessionModelFactory,
// cmd/ze/hub/session_factory.go), and that model's completer reads the registry
// Stage 1 wrote.
//
// The assertion is the whole of AC-10: after the pipe character the name the
// plugin declared is offered BESIDE the built-in operators, not in place of
// them.
func pipeAliasCompletion(ctx context.Context, args []string) error {
	daemon, cliEnv, err := startFixtureDaemon(ctx, args, aliasConfig(aliasCaseBasic))
	if err != nil {
		return err
	}
	defer daemon.stop() //nolint:errcheck // fixture teardown, so a close failure changes no assertion

	if !Poll(ctx, WaitAttempts(50, 100*time.Millisecond, 100), 100*time.Millisecond, func() bool {
		code, out, _, runErr := cli11(ctx, cliEnv, cmdShowPipealiasCounters+" | json")
		return runErr == nil && code == 0 && strings.Contains(out, fieldVRPCount)
	}) {
		return errors.New("plugin command never answered")
	}

	port, err := pipeAliasSetting(cliEnv, "ZE_SSH_PORT")
	if err != nil {
		return err
	}
	user, err := pipeAliasSetting(cliEnv, "ZE_SSH_USERNAME")
	if err != nil {
		return err
	}
	password, err := pipeAliasSetting(cliEnv, "ZE_SSH_PASSWORD")
	if err != nil {
		return err
	}
	screen, err := pipeAliasTabOffer(ctx, login{port: port, user: user, password: password},
		cmdShowPipealiasCounters+" | ", "|")
	if err != nil {
		return err
	}

	if !strings.Contains(screen, fieldTotals) {
		return fmt.Errorf("completion did not offer the declared alias %q:\n%s", fieldTotals, screen)
	}
	// A built-in operator has to survive beside it. An offer that REPLACED the
	// operators would satisfy the assertion above and break the surface.
	if !strings.Contains(screen, renderJSON) {
		return fmt.Errorf("completion dropped the built-in operators:\n%s", screen)
	}

	fmt.Println("OK")
	return nil
}

// login is what an ssh client needs to reach the daemon this fixture started.
// The daemon takes an ephemeral port and startFixtureDaemon invents the
// account, so nothing outside that call knows any of the three.
type login struct {
	port     string
	user     string
	password string
}

// pipeAliasSetting answers one variable startFixtureDaemon wrote into the
// client environment.
//
// It uses the child's key spelling and precedence rules. Each setting these
// callers need must be nonempty in the client environment the fixture returns.
func pipeAliasSetting(environment []string, name string) (string, error) {
	value := env.LookupIn(environment, name)
	if value == "" {
		return "", fmt.Errorf("the fixture environment carries no usable %s", name)
	}
	return value, nil
}

// pipeAliasTerminal is one ssh client under a pseudo-terminal, and the reader
// that drains it.
//
// The caller MUST call close after start, which stops the reader by closing the
// terminal and kills the client.
type pipeAliasTerminal struct {
	file       *os.File
	client     *exec.Cmd
	chunks     chan []byte
	transcript string
}

// sessionTerminalStart logs a pseudo-terminal into the daemon's own session model.
// The sequence is the one a person performs: OpenSSH asks for the password and
// the hub greets. A pipe alias session asks for command mode the way `ze cli -c` does
// (sshclient.EnvCLIMode, read by internal/component/ssh parseSessionRequest),
// which lands on the operational prompt where a pipe character means anything
// at all; a login that names no mode opens in the mode environment ssh
// login-mode names, operational unless configured.
//
// mode is the session mode asked for, sshclient.CLIModeCommand or
// sshclient.CLIModeEdit: the model opens on the operational prompt or in the
// configuration editor. An empty mode sends no mode request at all, as a plain
// ssh login does.
func sessionTerminalStart(ctx context.Context, account login, mode string) (*pipeAliasTerminal, error) {
	arguments := []string{"-tt", "-p", account.port,
		"-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null"}
	if mode != "" {
		arguments = append(arguments, "-o", "SetEnv="+sshclient.EnvCLIMode+"="+mode)
	}
	arguments = append(arguments,
		"-o", "PreferredAuthentications=password", "-o", "PubkeyAuthentication=no",
		"-o", "NumberOfPasswordPrompts=1", "-o", "ConnectTimeout=5", account.user+"@127.0.0.1")
	client := exec.CommandContext(ctx, "ssh", arguments...) //nolint:gosec // the fixture chooses the program and its arguments
	client.Env = append(os.Environ(), "TERM=xterm-256color")

	file, err := pty.StartWithSize(client, &pty.Winsize{Rows: 40, Cols: 160})
	if err != nil {
		return nil, fmt.Errorf("start the ssh client under a pseudo-terminal: %w", err)
	}
	terminal := &pipeAliasTerminal{file: file, client: client, chunks: make(chan []byte, 16)}
	go terminal.drain()
	return terminal, nil
}

// drain moves what the terminal writes onto the channel until the terminal is
// closed. It is the goroutine close stops.
func (t *pipeAliasTerminal) drain() {
	defer close(t.chunks)
	buffer := make([]byte, 65536)
	for {
		count, err := t.file.Read(buffer)
		if count != 0 {
			t.chunks <- append([]byte(nil), buffer[:count]...)
		}
		if err != nil {
			return
		}
	}
}

// close stops the reader and the client. It MUST be called after
// sessionTerminalStart.
//
// The channel is drained after the terminal is closed. drain can be parked on a
// send that nobody is reading once the caller has its answer, and a closed
// terminal alone does not release it.
func (t *pipeAliasTerminal) close() {
	_ = t.file.Close()
	if t.client.Process != nil {
		_ = t.client.Process.Kill()
	}
	for range t.chunks { //nolint:revive // the loop exists for its side effect, which is releasing drain
	}
}

// readUntil collects the screen until wanted answers true, and reports what was
// read when it does not.
func (t *pipeAliasTerminal) readUntil(ctx context.Context, wanted func(string) bool, what string) error {
	timer := time.NewTimer(pipeAliasReadTimeout)
	defer timer.Stop()

	for !wanted(t.transcript) {
		select {
		case chunk, open := <-t.chunks:
			if !open {
				return fmt.Errorf("%s; transcript=%q", what, t.transcript)
			}
			t.transcript += string(chunk)
		case <-timer.C:
			return fmt.Errorf("%s; transcript=%q", what, t.transcript)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// settle collects whatever arrives over the settling window, and answers what
// the screen gained, with its escape sequences removed.
func (t *pipeAliasTerminal) settle(ctx context.Context, from int) (string, error) {
	timer := time.NewTimer(pipeAliasSettleTime)
	defer timer.Stop()

	for {
		select {
		case chunk, open := <-t.chunks:
			if !open {
				return displayFillANSI.ReplaceAllString(t.transcript[from:], ""), nil
			}
			t.transcript += string(chunk)
		case <-timer.C:
			return displayFillANSI.ReplaceAllString(t.transcript[from:], ""), nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

// pipeAliasTabOffer types text at the operational prompt, presses Tab, and
// answers the offer the session model drew. echo is the last word of text the
// screen must show before Tab is pressed, chosen so it cannot match the prompt
// or the box the hub draws.
func pipeAliasTabOffer(ctx context.Context, account login, text, echo string) (string, error) {
	return sessionScreenAfterKeys(ctx, account, sshclient.CLIModeCommand, sessionCommandPrompt, text, echo, "\t")
}

// sessionScreenAfterKeys logs into the daemon's session model in mode, waits
// for prompt, types text, waits for echo (the last word of text, as
// pipeAliasTabOffer describes), presses keys in order, and answers what the model drew
// afterwards. Tab asks for the completion offer, `?` after it for the long
// explanation of the candidate the offer singles out, and "\r" runs the line.
// The model handles one key at a time in the order written, so keys sent in
// one write need no wait between them.
func sessionScreenAfterKeys(ctx context.Context, account login, mode, prompt, text, echo, keys string) (string, error) {
	terminal, err := sessionLogin(ctx, account, mode, prompt)
	if err != nil {
		return "", err
	}
	defer terminal.close()
	return terminal.typeAndPress(ctx, text, echo, keys)
}

// sessionLogin logs a pseudo-terminal into the daemon's session model in mode
// and waits for prompt. The caller MUST call close on the terminal it answers;
// a login that fails closes its own.
func sessionLogin(ctx context.Context, account login, mode, prompt string) (*pipeAliasTerminal, error) {
	terminal, err := sessionTerminalStart(ctx, account, mode)
	if err != nil {
		return nil, err
	}

	if err := terminal.readUntil(ctx, func(seen string) bool {
		return strings.Contains(strings.ToLower(seen), "password:")
	}, "OpenSSH did not ask for a password"); err != nil {
		terminal.close()
		return nil, err
	}
	if _, err := terminal.file.WriteString(account.password + "\r"); err != nil {
		terminal.close()
		return nil, fmt.Errorf("send the password: %w", err)
	}
	// The hub renders its greeting and the operational prompt in one frame, so
	// there is nothing to leave and nothing else to wait for. Sending `exit`
	// here would close the session rather than change mode.
	if err := terminal.readUntil(ctx, func(seen string) bool {
		return strings.Contains(seen, prompt)
	}, "the session model did not reach its prompt "+prompt); err != nil {
		terminal.close()
		return nil, err
	}
	return terminal, nil
}

// typeAndPress types text into a session that sits at its prompt, waits for
// echo (the last word of text), presses keys in order, and answers what the
// model drew afterwards, over the settling window. text is one line and holds
// no "\r": the key that runs the line goes in keys, after the echo was seen.
// A caller that runs several lines in one session calls it once per line.
func (t *pipeAliasTerminal) typeAndPress(ctx context.Context, text, echo, keys string) (string, error) {
	typed := len(t.transcript)
	if _, err := t.file.WriteString(text); err != nil {
		return "", fmt.Errorf("type the command: %w", err)
	}
	// The last word typed is what has to arrive, and its characters are looked
	// for in order, not side by side: the model draws a word in as many pieces as
	// the terminal delivered it in, and the inline suggestion puts ghost
	// characters between them. `table-id` can arrive as `tab`, the ghost `le`, a
	// cursor move and `le-id`. For the pipe alias the word is the ASCII pipe: the
	// box the hub draws uses U+2502, so it cannot match.
	if err := t.readUntil(ctx, func(seen string) bool {
		return holdsInOrder(displayFillANSI.ReplaceAllString(seen[typed:], ""), echo)
	}, "the last typed word never reached the session model"); err != nil {
		return "", err
	}

	offered := len(t.transcript)
	if _, err := t.file.WriteString(keys); err != nil {
		return "", fmt.Errorf("press the keys after the typed text: %w", err)
	}
	return t.settle(ctx, offered)
}

// holdsInOrder reports whether screen holds every character of word in order,
// with anything between them.
func holdsInOrder(screen, word string) bool {
	for _, r := range word {
		_, rest, found := strings.Cut(screen, string(r))
		if !found {
			return false
		}
		screen = rest
	}
	return true
}
