// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: register_session_editor.go -- registers this fixture
// Related: plugin_fixture_13_rest.go -- restLifecycle13, the REST config session client
// Related: login_identity_fixtures.go -- the gNMI client this fixture sets and reads with
// Related: plugin_fixture_session_editor.go -- the SSH editor that opens the window this fixture writes into

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// confirmWindowWritersAccepted is the accepted mode of confirmWindowWriters;
// outcomeRefused names its refused mode.
const confirmWindowWritersAccepted = "accepted"

// The router-ids the refused mode tries to write. Neither is the value the
// window holds, so a write that got through is visible in the running config.
const (
	confirmWindowWritersRESTValue = "7.7.7.7"
	confirmWindowWritersGNMIValue = "8.8.8.8"
)

// confirmWindowWriters is the config writers outside the editors, run against
// a daemon whose commit-confirm window an SSH editor left open or closed.
// Arguments: <refused|accepted> <rest-port> <gnmi-port> <owner> <router-id>.
// Both clients log in as <owner> with the fixtures' test password.
//
// refused: a REST config session commit and a gNMI Set of bgp router-id MUST
// each be refused with the window's refusal naming <owner>, and gNMI Get MUST
// still answer <router-id>, the value the window holds.
//
// accepted: a REST config session that sets bgp router-id to <router-id> MUST
// commit, and gNMI Get MUST then answer <router-id>.
func confirmWindowWriters(ctx context.Context, args []string) error {
	const usage = "usage: confirm-window-writers <refused|accepted> <rest-port> <gnmi-port> <owner> <router-id>"
	if len(args) != 5 {
		return errors.New(usage)
	}
	owner, routerID := args[3], args[4]
	// The daemon's config holds a user, so its REST API is in per-user mode and
	// refuses the shared token: the client logs in as owner, as gNMI does.
	rest := restLifecycle13{
		base: "http://127.0.0.1:" + args[1] + "/api/v1",
		headers: map[string]string{
			headerAuthorization: lsBearerPrefix + owner + ":" + valueTestPassword,
			headerContentType:   mediaTypeJSON,
		},
	}
	conn, gnmi, err := liNewGNMIClient(args[2])
	if err != nil {
		return fmt.Errorf("gNMI client: %w", err)
	}
	defer conn.Close() //nolint:errcheck // fixture teardown
	readRouterID := func() (string, error) {
		return liGNMIGetRouterID(ctx, gnmi, owner, valueTestPassword)
	}

	if args[0] == confirmWindowWritersAccepted {
		if err := confirmWindowRESTCommit(ctx, rest, routerID); err != nil {
			return fmt.Errorf("REST config session commit after the window closed: %w", err)
		}
		fmt.Fprintln(os.Stderr, "OK: REST config session commit applied after the window closed") //nolint:errcheck // fixture progress line
		return confirmWindowRunning(readRouterID, routerID)
	}
	if args[0] != outcomeRefused {
		return errors.New(usage)
	}

	refusal := "a confirmed commit by " + owner + " is pending"
	restErr := confirmWindowRESTCommit(ctx, rest, confirmWindowWritersRESTValue)
	if err := confirmWindowRefused("REST config session commit", restErr, refusal); err != nil {
		return err
	}
	gnmiErr := liGNMISetRouterID(ctx, gnmi, owner, valueTestPassword, confirmWindowWritersGNMIValue)
	if err := confirmWindowRefused("gNMI Set", gnmiErr, refusal); err != nil {
		return err
	}
	return confirmWindowRunning(readRouterID, routerID)
}

// confirmWindowRESTCommit opens a REST config session, sets bgp router-id to
// value in it, and commits.
func confirmWindowRESTCommit(ctx context.Context, rest restLifecycle13, value string) error {
	sid, err := rest.createSession(ctx)
	if err != nil {
		return err
	}
	if err := rest.set(ctx, sid, []string{namespaceBGP, fieldRouterID}, value); err != nil {
		return err
	}
	return rest.commit(ctx, sid, "router-id "+value)
}

// confirmWindowRefused answers nil when err is the window's refusal, and why
// it is not otherwise: a write that succeeded, or one refused for another
// reason, which would prove nothing about the window.
func confirmWindowRefused(writer string, err error, refusal string) error {
	if err == nil {
		return fmt.Errorf("%s was applied inside the open confirm window, want it refused with %q", writer, refusal)
	}
	if !strings.Contains(strings.ToLower(err.Error()), refusal) {
		return fmt.Errorf("%s was refused, but not with %q: %w", writer, refusal, err)
	}
	fmt.Fprintln(os.Stderr, "OK: "+writer+" refused inside the window: "+err.Error()) //nolint:errcheck // fixture progress line
	return nil
}

// confirmWindowRunning answers nil when the running bgp router-id is want.
func confirmWindowRunning(read func() (string, error), want string) error {
	got, err := read()
	if err != nil {
		return fmt.Errorf("gNMI Get bgp router-id: %w", err)
	}
	if got != want {
		return fmt.Errorf("running bgp router-id is %s, want %s", got, want)
	}
	fmt.Fprintln(os.Stderr, "OK: running bgp router-id is "+got) //nolint:errcheck // fixture progress line
	return nil
}
