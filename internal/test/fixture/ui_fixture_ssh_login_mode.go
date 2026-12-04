// Design: docs/guide/cli.md -- the mode a plain SSH login opens in
// Overview: register_ssh_login_mode.go -- the registration of this driver
// Related: ui_fixture_pipe_alias_completion.go -- sessionTerminalStart, sessionLogin, the PTY login this fixture drives
// Related: ui_fixture_external_yang_save.go -- externalYANGRunningHolds, the running-config wait

package fixture

import (
	"context"
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// sshLoginModeConfig is a daemon with one SSH account and no login mode set.
const sshLoginModeConfig = `system {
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

// The leaf this fixture commits, the last word the screen shows once the line
// was typed, and the value the running config holds once the commit is taken.
const (
	sshLoginModeSetLine     = "set environment ssh login-mode configuration"
	sshLoginModeSetEcho     = "configuration"
	sshLoginModeRunningLeaf = `"login-mode": "configuration"`
)

// sshLoginMode proves the mode a plain ssh login opens in follows
// environment ssh login-mode through the daemon's real login path.
//
// Three facts, in the order an operator meets them:
//   - a plain login (no mode request) to a daemon with no login mode set
//     opens on the operational prompt;
//   - `set environment ssh login-mode configuration` and `commit now`, typed
//     in the editor, reach the running config;
//   - the next plain login opens in the configuration editor, with no restart.
func sshLoginMode(ctx context.Context, args []string) error {
	daemon, cliEnv, err := startFixtureDaemon(ctx, args, sshLoginModeConfig)
	if err != nil {
		return err
	}
	defer daemon.stop() //nolint:errcheck // fixture teardown, so a close failure changes no assertion

	account, err := localCommandLogin(cliEnv)
	if err != nil {
		return err
	}

	before, err := plainLoginPrompt(ctx, account)
	if err != nil {
		return err
	}
	if before != sessionCommandPrompt {
		var problem textbuf.Buffer
		problem.Str("a plain ssh login with no login mode configured opened on ").Quoted(before).
			Str(", want the operational prompt ").Quoted(sessionCommandPrompt)
		return errors.New(problem.String())
	}

	if err := sshLoginModeCommit(ctx, account, cliEnv); err != nil {
		return err
	}

	after, err := plainLoginPrompt(ctx, account)
	if err != nil {
		return err
	}
	if after != sessionEditPrompt {
		var problem textbuf.Buffer
		problem.Str("after login-mode configuration was committed, the next plain ssh login opened on ").Quoted(after).
			Str(", want the editor prompt ").Quoted(sessionEditPrompt)
		return errors.New(problem.String())
	}

	var done textbuf.Buffer
	done.Str("OK: a plain ssh login opened operational by default, and in the editor after login-mode configuration was committed\n")
	return done.StdOut()
}

// sshLoginModeCommit sets login-mode configuration in an editor session,
// commits it, and waits until the running config holds it.
func sshLoginModeCommit(ctx context.Context, account login, cliEnv []string) error {
	terminal, err := sessionLogin(ctx, account, sshclient.CLIModeEdit, sessionEditPrompt)
	if err != nil {
		return err
	}
	defer terminal.close()
	afterSet, err := terminal.typeAndPress(ctx, sshLoginModeSetLine, sshLoginModeSetEcho, "\r")
	if err != nil {
		return err
	}
	afterCommit, err := terminal.typeAndPress(ctx, externalYANGCommitLine, externalYANGCommitEcho, "\r")
	if err != nil {
		return err
	}
	running, err := externalYANGRunningHolds(ctx, cliEnv, sshLoginModeRunningLeaf)
	if err != nil {
		var problem textbuf.Buffer
		problem.Str("after ").Str(sshLoginModeSetLine).Str(" and ").Str(externalYANGCommitLine).
			Str(", show config running never held ").Str(sshLoginModeRunningLeaf).Str(": ").Err(err).
			Str("\nafter the set the editor drew:\n").Str(afterSet).
			Str("\nafter the commit the editor drew:\n").Str(afterCommit).
			Str("\nshow config running answered:\n").Str(running)
		return errors.New(problem.String())
	}
	return nil
}

// plainLoginPrompt logs in with no mode request, as a plain ssh command does,
// and answers which prompt the session opened on: sessionCommandPrompt or
// sessionEditPrompt. A login that reaches neither is an error.
func plainLoginPrompt(ctx context.Context, account login) (string, error) {
	terminal, err := sessionTerminalStart(ctx, account, "")
	if err != nil {
		return "", err
	}
	defer terminal.close()
	if err := terminal.readUntil(ctx, func(seen string) bool {
		return strings.Contains(strings.ToLower(seen), "password:")
	}, "OpenSSH did not ask for a password"); err != nil {
		return "", err
	}
	if _, err := terminal.file.WriteString(account.password + "\r"); err != nil {
		var problem textbuf.Buffer
		return "", errors.New(problem.Str("send the password: ").Err(err).String())
	}
	if err := terminal.readUntil(ctx, func(seen string) bool {
		if strings.Contains(seen, sessionCommandPrompt) {
			return true
		}
		return strings.Contains(seen, sessionEditPrompt)
	}, "a plain ssh login reached neither the operational nor the editor prompt"); err != nil {
		return "", err
	}
	if strings.Contains(terminal.transcript, sessionEditPrompt) {
		return sessionEditPrompt, nil
	}
	return sessionCommandPrompt, nil
}
