// Design: docs/guide/radius.md -- Profile mapping: a Filter-Id names the session's profiles
// Related: register_authz_builtin.go -- registers plugin/authz-radius-filter-id
// Related: authz_builtin_fixture.go -- authzBuiltinRefused and authzBuiltinNotRefused, shared here
// Related: plugin_shell_extra_1.go -- extra1StartRadiusMock, the `le mock radius` this scenario drives

package fixture

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// authzRadiusUnknownProfile is the Filter-Id the mock sends for ghost: a name
// no store defines and no built-in profile carries.
const authzRadiusUnknownProfile = "nonsense"

// authzRadiusConfig is a daemon config that authenticates by the RADIUS server
// at host and port and holds no system authorization block: no profile is
// defined or named, so the daemon builds no authorization store.
func authzRadiusConfig(host, port string) string {
	var tb textbuf.Buffer
	tb.Str("bgp {\n\trouter-id 203.0.113.253;\n\tpeer peer1 {\n")
	tb.Str("\t\tconnection { remote { ip 127.0.0.1; } local { ip 127.0.0.1; accept false; } }\n")
	tb.Str("\t\tsession { asn { local 65533; remote 65533; } }\n\t}\n}\n")
	tb.Str("system {\n\tauthentication {\n\t\tradius {\n")
	tb.Str("\t\t\tserver ").Str(host).Str(" { port ").Str(port).Str("; key \"ze-mock-key\"; }\n")
	tb.Str("\t\t\ttimeout 2;\n\t\t}\n\t}\n}\n")
	tb.Str("environment { ssh { enabled true; server main { ip 127.0.0.1; port 0; } } }\n")
	return tb.String()
}

// authzRadiusFilterID runs one daemon from authzRadiusConfig. The mock answers
// viewer with Filter-Id read-only, admin with Filter-Id admin and ghost with
// an unknown Filter-Id. viewer is allowed a show and refused the mutating
// command by access control, admin passes authorization for it, and ghost is
// refused a show, with the unknown profile logged under its doctor code.
func authzRadiusFilterID(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("authz-radius-filter-id takes no arguments: %q", args)
	}
	if err := extra1TouchReady(); err != nil {
		return err
	}
	mock, address, err := extra1StartRadiusMock(ctx,
		"--user", "viewer:testpass:read-only",
		"--user", "ghost:testpass:"+authzRadiusUnknownProfile)
	if err != nil {
		return err
	}
	defer extra1StopRadiusMock(mock)
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	daemon, sshPort, err := extra1RunDaemon(ctx, "authz-radius-filter-id.conf", authzRadiusConfig(host, port), nil)
	if err != nil {
		return err
	}
	defer daemon.stop()
	fmt.Fprintln(os.Stderr, "SSH port: "+sshPort)
	var readyOutput string
	var readyErr error
	if !Poll(ctx, 50, 100*time.Millisecond, func() bool {
		readyOutput, readyErr = extra1Command(sshPort, "viewer", "testpass", cmdShowVersion)
		// refuse-by-default: guards Poll -- a failed show means not ready yet, and the last error is reported when Poll gives up
		return readyErr == nil
	}) {
		return fmt.Errorf("viewer (Filter-Id read-only) was never allowed %s: %w: %s\n%s\n%s",
			cmdShowVersion, readyErr, readyOutput, daemon.contents(), mock.contents())
	}
	fmt.Fprintln(os.Stderr, "OK: viewer (Filter-Id read-only) allowed "+cmdShowVersion)

	output, err := extra1Command(sshPort, "viewer", "testpass", authzBuiltinMutation)
	if err := authzBuiltinRefused("viewer (Filter-Id read-only)", authzBuiltinMutation, output, err); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	output, err = extra1Command(sshPort, "admin", "testpass", authzBuiltinMutation)
	if err := authzBuiltinNotRefused("admin (Filter-Id admin)", authzBuiltinMutation, output, err); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	output, err = extra1Command(sshPort, "ghost", "testpass", cmdShowVersion)
	if err := authzBuiltinRefused("ghost (Filter-Id "+authzRadiusUnknownProfile+")", cmdShowVersion, output, err); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	if !Poll(ctx, 20, 100*time.Millisecond, func() bool {
		contents := daemon.contents()
		return strings.Contains(contents, "doctor-authz-profile-unknown") &&
			strings.Contains(contents, "profile="+authzRadiusUnknownProfile)
	}) {
		return fmt.Errorf("the daemon logged no doctor-authz-profile-unknown line naming profile %s:\n%s",
			authzRadiusUnknownProfile, daemon.contents())
	}
	fmt.Fprintln(os.Stderr, "OK: the unknown Filter-Id was logged under doctor-authz-profile-unknown")
	return nil
}
