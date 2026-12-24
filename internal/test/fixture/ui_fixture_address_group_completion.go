// Design: docs/architecture/cli/command-completion.md -- dynamic tab completion of sourced policy address-group names.
// Design: docs/architecture/address-group-owner.md -- update/clear/show policy address-group name completion.
// Related: ui_fixture_pipe_alias_completion.go -- pipeAliasTabOffer interactive SSH PTY driver.
// Related: register_address_group_url.go -- registers ui/address-group-source-completion.

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	agCompAlpha  = "alpha-feed"
	agCompBeta   = "beta-dns"
	agCompGamma  = "gamma-feed"
	agCompDelta  = "delta-renamed"
	agCompStatic = "static-only"
)

// addressGroupSourceCompletion proves AC-18 over the interactive SSH session
// model: Tab after `update policy address-group `, `clear policy address-group `,
// and `show policy address-group | limit name ` offers configured URL and DNS
// sourced groups, omits static cidr-only groups, and tracks live config reload
// add, rename, and remove without restarting the daemon.
func addressGroupSourceCompletion(ctx context.Context, args []string) error {
	stage1Policy := agCompletionPolicyBlock([]agCompGroup{
		{name: agCompAlpha, sourceLine: `url "http://127.0.0.1:1/alpha.txt"; source-address auto;`},
		{name: agCompBeta, sourceLine: `dns [ web.example.test ];`},
		{name: agCompStatic, sourceLine: `cidr [ 192.0.2.0/24 ];`},
	})
	daemon, cliEnv, err := startFixtureDaemon(ctx, args, agCompletionConfig(stage1Policy))
	if err != nil {
		return err
	}
	defer daemon.stop() //nolint:errcheck // fixture teardown

	// Wait until the address-group owner plugin answers show policy address-group.
	var lastCode int
	var lastOut, lastErr string
	var lastRunErr error
	if !Poll(ctx, 50, 100*time.Millisecond, func() bool {
		code, out, stderr, runErr := cli11(ctx, cliEnv, agShowGroupCmd+addressGroupJSONPipe)
		lastCode, lastOut, lastErr, lastRunErr = code, out, stderr, runErr
		// refuse-by-default: guards Poll -- show must answer with both sourced groups before completion runs.
		if runErr != nil {
			return false
		}
		if code != 0 {
			return false
		}
		return strings.Contains(out, agCompAlpha) && strings.Contains(out, agCompBeta)
	}) {
		var tb textbuf.Buffer
		tb.Str("address-group plugin never answered show policy address-group (code=").Int(int64(lastCode)).
			Str(" err=").Err(lastRunErr).Str(" stdout=").Str(lastOut).Str(" stderr=").Str(lastErr).
			Str(" daemonStderr=").Str(daemon.stderr.String()).Byte(')')
		return errors.New(tb.String())
	}

	account, err := agCompletionLogin(cliEnv)
	if err != nil {
		return err
	}

	// Stage 1: verify system command complete args RPC directly, then interactive SSH Tab.
	_, compOut, compErr, _ := cli11(ctx, cliEnv, `system command complete args "update policy address-group" ""`)
	if !strings.Contains(compOut, agCompAlpha) {
		var tb textbuf.Buffer
		tb.Str("system command complete args missing ").Str(agCompAlpha).Str(": stdout=").Str(compOut).Str(" stderr=").Str(compErr)
		return errors.New(tb.String())
	}
	if !strings.Contains(compOut, agCompBeta) {
		var tb textbuf.Buffer
		tb.Str("system command complete args missing ").Str(agCompBeta).Str(": stdout=").Str(compOut).Str(" stderr=").Str(compErr)
		return errors.New(tb.String())
	}

	// Stage 1: alpha-feed and beta-dns offered; static-only omitted.
	if err := assertAddressGroupTabCompletion(ctx, account,
		[]string{agCompAlpha, agCompBeta},
		[]string{agCompStatic},
		"stage 1",
	); err != nil {
		return err
	}

	// Stage 2: live SIGHUP reload adds gamma-feed, renames alpha-feed -> delta-renamed,
	// removes beta-dns, and keeps static-only.
	beforeGen, err := agFixtureReloadGen(ctx, cliEnv)
	if err != nil {
		return err
	}
	currentConfBytes, err := os.ReadFile(filepath.Join(daemon.workdir, "ze.conf"))
	if err != nil {
		return err
	}
	stage2Policy := agCompletionPolicyBlock([]agCompGroup{
		{name: agCompDelta, sourceLine: `url "http://127.0.0.1:1/alpha.txt"; source-address auto;`},
		{name: agCompGamma, sourceLine: `url "http://127.0.0.1:1/gamma.txt"; source-address auto;`},
		{name: agCompStatic, sourceLine: `cidr [ 192.0.2.0/24 ];`},
	})
	updatedConf := replacePolicyBlock(string(currentConfBytes), stage2Policy)
	if err := os.WriteFile(filepath.Join(daemon.workdir, "ze.conf"), []byte(updatedConf), 0o600); err != nil {
		return err
	}
	if err := syscall.Kill(daemon.command.Process.Pid, syscall.SIGHUP); err != nil {
		return err
	}

	var outcome string
	if !Poll(ctx, WaitAttempts(60, 100*time.Millisecond, 100), 100*time.Millisecond, func() bool {
		gen, out, pollErr := agFixtureReloadState(ctx, cliEnv)
		// refuse-by-default: guards Poll -- unread reload state cannot prove stage 2 applied.
		if pollErr != nil {
			return false
		}
		outcome = out
		return gen > beforeGen
	}) {
		return errors.New("SIGHUP reload for stage 2 completion never completed")
	}
	if outcome != reloadOutcomeApplied {
		return errors.New("stage 2 SIGHUP reload did not apply, outcome=" + outcome)
	}

	// Stage 2: delta-renamed and gamma-feed offered; alpha-feed, beta-dns, static-only absent.
	if err := assertAddressGroupTabCompletion(ctx, account,
		[]string{agCompDelta, agCompGamma},
		[]string{agCompAlpha, agCompBeta, agCompStatic},
		"stage 2",
	); err != nil {
		return err
	}

	var out textbuf.Buffer
	out.Str("OK: address-group-source-completion verified update, clear, and show | limit name across live reload\n")
	return out.StdOut()
}

type agCompGroup struct {
	name       string
	sourceLine string
}

func agCompletionPolicyBlock(groups []agCompGroup) string {
	var tb textbuf.Buffer
	tb.Str("policy {\n")
	for _, g := range groups {
		tb.Str("\taddress-group ").Str(g.name).Str(" { ").Str(g.sourceLine).Str(" }\n")
	}
	tb.Str("}\n")
	return tb.String()
}

func agCompletionConfig(policyBlock string) string {
	var tb textbuf.Buffer
	tb.Str("system {\n")
	tb.Str("\tdns { resolv-conf-path \"\"; }\n")
	tb.Str("\tauthentication {\n")
	tb.Str("\t\tuser ci {\n")
	tb.Str("\t\t\tpassword \"$PASSWORD_HASH\";\n")
	tb.Str("\t\t\tprofile [ admin ];\n")
	tb.Str("\t\t}\n")
	tb.Str("\t}\n")
	tb.Str("\tauthorization {\n")
	tb.Str("\t\tprofile admin { run { default-action allow; } edit { default-action allow; } }\n")
	tb.Str("\t}\n")
	tb.Str("}\n")
	tb.Str(policyBlock)
	return tb.String()
}

func replacePolicyBlock(existing, replacement string) string {
	before, _, found := strings.Cut(existing, "policy {")
	if !found {
		return existing + "\n" + replacement
	}
	return before + replacement
}

func agCompletionLogin(cliEnv []string) (login, error) {
	port, err := pipeAliasSetting(cliEnv, "ZE_SSH_PORT")
	if err != nil {
		return login{}, err
	}
	user, err := pipeAliasSetting(cliEnv, "ZE_SSH_USERNAME")
	if err != nil {
		return login{}, err
	}
	password, err := pipeAliasSetting(cliEnv, "ZE_SSH_PASSWORD")
	if err != nil {
		return login{}, err
	}
	return login{port: port, user: user, password: password}, nil
}

func assertAddressGroupTabCompletion(
	ctx context.Context,
	account login,
	wantPresent, wantAbsent []string,
	stage string,
) error {
	prompts := []struct {
		text string
		echo string
	}{
		{text: agUpdateGroupCmd, echo: "address-group"},
		{text: agClearGroupCmd, echo: "address-group"},
		{text: agShowGroupCmd + " | limit name ", echo: "name"},
	}
	for _, p := range prompts {
		screen, err := pipeAliasTabOffer(ctx, account, p.text, p.echo)
		if err != nil {
			var tb textbuf.Buffer
			tb.Str(stage).Str(" tab ").Quoted(p.text).Str(": ").Err(err)
			return errors.New(tb.String())
		}
		for _, want := range wantPresent {
			if !strings.Contains(screen, want) {
				var tb textbuf.Buffer
				tb.Str(stage).Str(" tab ").Quoted(p.text).Str(" missing candidate ").Quoted(want).
					Str(":\n").Str(screen)
				return errors.New(tb.String())
			}
		}
		for _, absent := range wantAbsent {
			if strings.Contains(screen, absent) {
				var tb textbuf.Buffer
				tb.Str(stage).Str(" tab ").Quoted(p.text).Str(" unexpectedly offered ").Quoted(absent).
					Str(":\n").Str(screen)
				return errors.New(tb.String())
			}
		}
	}
	return nil
}

func agFixtureReloadGen(ctx context.Context, cliEnv []string) (int64, error) {
	gen, _, err := agFixtureReloadState(ctx, cliEnv)
	return gen, err
}

func agFixtureReloadState(ctx context.Context, cliEnv []string) (int64, string, error) {
	code, stdout, stderr, err := cli11(ctx, cliEnv, agStatusReloadCmd)
	if err != nil {
		return 0, "", err
	}
	if code != 0 {
		return 0, "", errors.New("reload status failed: " + stderr + stdout)
	}
	var st agReloadStatus
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &st); err != nil {
		return 0, "", err
	}
	return st.Generation, st.LastOutcome, nil
}
