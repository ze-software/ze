// Design: docs/guide/authorization.md -- the built-in admin and read-only profiles
// Related: register_authz_builtin.go -- registers plugin/authz-builtin-profiles
// Related: plugin_shell_extra_1_authz.go -- extra1AuthzBase, the daemon config these scenarios share

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// authzBuiltinMutation is a command the dispatcher judges in a profile's edit
// section (IsReadOnlyPath answers false for the clear verb), so the read-only
// profile refuses it and the admin profile allows it.
const authzBuiltinMutation = "clear interface counters all"

// authzBuiltinUsers assigns the built-in profiles: noc read-only, chief admin.
func authzBuiltinUsers() string {
	var tb textbuf.Buffer
	tb.Str("user noc { password ").Quoted(extra1OperatorHash).Str("; profile [ read-only ]; }\n")
	tb.Str("user chief { password ").Quoted(extra1AdminHash).Str("; profile [ admin ]; }\n")
	return tb.String()
}

// authzBuiltinProfiles runs two daemons over SSH exec. The first config names
// read-only and admin and defines no profile: noc is allowed a show and refused
// a mutating command, and chief is allowed both. The second defines its own
// read-only, which allows only `show version` and every edit: noc is then
// refused `show bgp` and allowed the mutating command, the reverse of the
// built-in one, while chief keeps the built-in admin.
func authzBuiltinProfiles(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("authz-builtin-profiles takes no arguments: %q", args)
	}
	if err := extra1TouchReady(); err != nil {
		return err
	}
	if err := authzBuiltinRun(ctx, "authz-builtin.conf", "", authzBuiltinCheckShipped); err != nil {
		return fmt.Errorf("built-in profiles: %w", err)
	}
	override := `profile read-only {
		run { default-action deny; entry 10 { action allow; match "show version"; } }
		edit { default-action allow; }
	}`
	if err := authzBuiltinRun(ctx, "authz-builtin-override.conf", override, authzBuiltinCheckOverride); err != nil {
		return fmt.Errorf("operator read-only: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK: all built-in profile tests passed")
	return nil
}

// authzBuiltinRun starts a daemon whose authorization block holds profiles,
// waits until noc's `show version` is answered, runs check against its SSH
// port, and stops it.
func authzBuiltinRun(ctx context.Context, name, profiles string, check func(port string) error) error {
	daemon, port, err := extra1RunDaemon(ctx, name, extra1AuthzBase(authzBuiltinUsers(), profiles), nil)
	if err != nil {
		return err
	}
	defer daemon.stop()
	fmt.Fprintln(os.Stderr, "SSH port: "+port)
	if !Poll(ctx, 50, 100*time.Millisecond, func() bool {
		_, err := extra1Command(port, "noc", "oppass", cmdShowVersion)
		// refuse-by-default: guards Poll -- a failed show means not ready yet, and the last error is reported when Poll gives up
		return err == nil
	}) {
		_, err := extra1Command(port, "noc", "oppass", cmdShowVersion)
		return fmt.Errorf("noc was never allowed %s: %w\n%s", cmdShowVersion, err, daemon.contents())
	}
	fmt.Fprintln(os.Stderr, "OK: noc allowed "+cmdShowVersion)
	return check(port)
}

// authzBuiltinCheckShipped asserts the built-in profiles: read-only refuses
// the mutating command by access control, admin allows it and the show.
func authzBuiltinCheckShipped(port string) error {
	output, err := extra1Command(port, "noc", "oppass", authzBuiltinMutation)
	if err := authzBuiltinRefused("noc", authzBuiltinMutation, output, err); err != nil {
		return err
	}
	if err := extra1RequireCommand(port, "chief", "testpass", cmdShowVersion); err != nil {
		return fmt.Errorf("chief (admin) should be allowed: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK: chief allowed "+cmdShowVersion)
	output, err = extra1Command(port, "chief", "testpass", authzBuiltinMutation)
	return authzBuiltinNotRefused("chief", authzBuiltinMutation, output, err)
}

// authzBuiltinCheckOverride asserts that the operator's read-only replaced the
// built-in one: `show bgp`, which the built-in allows, is refused, and the
// mutating command, which the built-in refuses, passes authorization.
func authzBuiltinCheckOverride(port string) error {
	output, err := extra1Command(port, "noc", "oppass", cmdShowBGP)
	if err := authzBuiltinRefused("noc", cmdShowBGP, output, err); err != nil {
		return err
	}
	output, err = extra1Command(port, "noc", "oppass", authzBuiltinMutation)
	if err := authzBuiltinNotRefused("noc", authzBuiltinMutation, output, err); err != nil {
		return err
	}
	output, err = extra1Command(port, "chief", "testpass", authzBuiltinMutation)
	return authzBuiltinNotRefused("chief", authzBuiltinMutation, output, err)
}

// authzBuiltinRefused answers nil when user's command failed with the
// access-control refusal, and an error naming what happened otherwise.
func authzBuiltinRefused(user, command, output string, err error) error {
	if err == nil {
		return fmt.Errorf("%s should be refused %s, and it ran: %s", user, command, output)
	}
	if !strings.Contains(err.Error()+output, plugin.UnauthorizedMessage) {
		return fmt.Errorf("%s was refused %s, but not by access control: %w: %s", user, command, err, output)
	}
	fmt.Fprintln(os.Stderr, "OK: "+user+" refused "+command+" by access control")
	return nil
}

// authzBuiltinNotRefused answers nil when authorization let user's command
// through. The command may still fail for a reason of its own (the fixture
// daemon may have no interface to clear), so only the access-control refusal
// is a failure here.
func authzBuiltinNotRefused(user, command, output string, err error) error {
	// refuse-by-default: guards authzBuiltinCheckShipped -- a command that fails for a reason of its own still passed authorization; only the access-control refusal is a failure, and it is returned.
	if err != nil {
		if strings.Contains(err.Error()+output, plugin.UnauthorizedMessage) {
			return fmt.Errorf("%s should pass authorization for %s: %w: %s", user, command, err, output)
		}
		fmt.Fprintln(os.Stderr, "OK: "+user+" passed authorization for "+command+" (the command answered: "+err.Error()+")")
		return nil
	}
	if strings.Contains(output, plugin.UnauthorizedMessage) {
		return errors.New(user + " got the access-control refusal for " + command + " with a zero exit: " + output)
	}
	fmt.Fprintln(os.Stderr, "OK: "+user+" ran "+command)
	return nil
}
