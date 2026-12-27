// Design: docs/architecture/fleet-config.md -- the divergence commands answer for the devices their caller may read
// Related: register_managed_fleet_divergence_scope.go -- registers the driver
// Related: misc_fixture_managed_fleet_divergence_adopt.go -- requireAdopted, fleetDivergenceAdoptCommand, holdWithCopy
// Related: misc_fixture_managed_fleet_divergence.go -- requireDivergenceRow, requireDivergenceDetail, fleetDivergenceList
// Related: misc_fixture_managed_fleet_hold.go -- fleetHoldRunWithHubConfig, fleetHoldScenario, the hub and the holding device

package fixture

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// The two accounts of the hub beside its administrator. Both may run the four
// divergence commands: fleetScopeCoreUser may read the devices named core-*
// alone, so the holding device edge-01 is hidden from it, and
// fleetScopeEdgeUser may read edge-*.
const (
	fleetScopeCoreUser = "core-op"
	fleetScopeEdgeUser = "edge-op"
	// fleetScopeAbsentDevice is a device fleetScopeCoreUser may read and no
	// configuration of the hub names.
	fleetScopeAbsentDevice = "core-99"
)

// fleetDivergenceScopeHubConfig is the hub's configuration with the two limited
// accounts. Every account has the password of the administrator.
func fleetDivergenceScopeHubConfig(sshPort, pluginPort, managedPort string) string {
	const password = "$2a$04$UlwuiuH82Unfsq.XEMPGJeDkXwbm3KW.nvVaVXOd/JeFK8VjMjrQO" // #nosec G101 -- the bcrypt hash of the fixture password, never accepted outside a test hub
	limited := func(name, devices string) string {
		return `        profile ` + name + ` {
            run {
                default-action deny;
                entry 10 { action allow; match "show fleet divergence"; }
                entry 20 { action allow; regex true; match "^show fleet device [|] limit name ` + devices + `-"; }
                entry 30 { action allow; match "show audit"; }
            }
            edit { default-action allow; }
        }
`
	}
	// The administrator is declared whole again: the later entry of a user
	// replaces the earlier one, password included.
	user := func(name string) string {
		return `        user ` + name + ` { password "` + password + `"; profile [ ` + name + ` ]; }
`
	}
	return restoreClientHubConfig(sshPort, pluginPort, managedPort) + `system {
    authentication {
` + user("admin") + user(fleetScopeCoreUser) + user(fleetScopeEdgeUser) + `    }
    authorization {
        profile admin { run { default-action allow; } edit { default-action allow; } }
` + limited(fleetScopeCoreUser, "core") + limited(fleetScopeEdgeUser, "edge") + `    }
}
`
}

// managedFleetDivergenceScopeDriver answers one question: do the divergence
// commands of a running hub answer an account for the devices it may read and
// for no other (spec-fleet-ui-6 AC-11)?
//
// Method: the hub and the device of fleetHoldRun, the hub with two limited
// accounts, each reached over the hub's SSH with its own login. The device
// holds and the hub lists its copy to the administrator. For the account that
// may read core-* alone the list MUST be empty, and the show, the adopt and
// the revert MUST be refused in the words an absent device gets, naming no
// device it may not see. The hub MUST then still keep the copy, with no revert
// decided and no adopt or revert audited. The account that may read edge-*
// MUST be listed and shown the copy, and its adopt MUST end the hold.
//
// Args: <hub-ssh-port> <hub-plugin-port> <hub-managed-port>.
func managedFleetDivergenceScopeDriver(ctx context.Context, args []string) error {
	return fleetHoldRunWithHubConfig(ctx, "managed/fleet-divergence-scope", args, true, fleetDivergenceScopeHubConfig,
		func(ctx context.Context, s *fleetHoldScenario) error {
			device, err := s.holdWithCopy(ctx)
			if err != nil {
				return err
			}
			hub := s.version(restoreClientServedRouterID)
			if err := s.withDevice(ctx, func(daemon *cachedBootDaemon) error {
				if _, err := s.requireDivergenceRow(ctx, daemon, device, hub, "on connecting"); err != nil {
					return err
				}
				if err := s.requireDivergenceHidden(ctx, device, hub); err != nil {
					return err
				}
				if _, err := s.requireDivergenceRow(ctx, daemon, device, hub, "after the refused decisions"); err != nil {
					return err
				}

				owner := *s
				owner.hubOperator = fleetScopeOperator(s.hubOperator, fleetScopeEdgeUser)
				if _, err := owner.requireDivergenceRow(ctx, daemon, device, hub, "for "+fleetScopeEdgeUser); err != nil {
					return err
				}
				if err := owner.requireDivergenceDetail(ctx, device, hub); err != nil {
					return fmt.Errorf("for %s: %w", fleetScopeEdgeUser, err)
				}
				return owner.requireAdopted(ctx, device)
			}); err != nil {
				return err
			}
			fmt.Fprintln(os.Stderr, "OK: the divergence commands of a hub hid a device from an account that may not read it, "+ //nolint:errcheck // fixture progress line
				"and answered the account that may, device:", device)
			return nil
		})
}

// fleetScopeOperator is the environment base logged in as user.
func fleetScopeOperator(base []string, user string) []string {
	return overrideEnv04(base, "ZE_SSH_USERNAME="+user)
}

// requireDivergenceHidden runs the four commands as fleetScopeCoreUser against
// the holding device, whose copy has the hash device and which the hub serves
// the hash hub. Every one MUST answer as if the device did not exist, and the
// hub MUST have stored and audited no decision.
func (s *fleetHoldScenario) requireDivergenceHidden(ctx context.Context, device, hub string) error {
	hidden := fleetScopeOperator(s.hubOperator, fleetScopeCoreUser)
	answer, err := storageLiveRequest(ctx, hidden, fleetDivergenceListCommand)
	if err != nil {
		return fmt.Errorf("%q as %s failed: %w\n%s", fleetDivergenceListCommand, fleetScopeCoreUser, err, answer)
	}
	var list fleetDivergenceList
	if err := fleetDivergenceDecode(answer, &list); err != nil {
		return fmt.Errorf("%q as %s: %w\n%s", fleetDivergenceListCommand, fleetScopeCoreUser, err, answer)
	}
	if len(list.Clients) != 0 {
		return fmt.Errorf("%q lists devices %s may not read:\n%s", fleetDivergenceListCommand, fleetScopeCoreUser, answer)
	}

	for _, line := range []string{
		"show fleet divergence | limit name " + caTrustClientName,
		fleetDivergenceAdoptCommand(device),
		"request fleet divergence name " + caTrustClientName + " revert version " + device + " hub-version " + hub,
	} {
		absentLine := strings.ReplaceAll(line, caTrustClientName, fleetScopeAbsentDevice)
		refused, err := storageLiveRequest(ctx, hidden, line)
		if err == nil {
			return fmt.Errorf("%q was answered to %s, which may not read the device:\n%s", line, fleetScopeCoreUser, refused)
		}
		absent, err := storageLiveRequest(ctx, hidden, absentLine)
		if err == nil {
			return fmt.Errorf("%q was answered although no such device exists:\n%s", absentLine, absent)
		}
		if strings.Contains(absent, caTrustClientName) {
			return fmt.Errorf("the refusal of %q names a device %s may not read:\n%s", absentLine, fleetScopeCoreUser, absent)
		}
		if !strings.Contains(refused, caTrustClientName) {
			return fmt.Errorf("the refusal of %q does not come from the command:\n%s", line, refused)
		}
		if strings.ReplaceAll(refused, caTrustClientName, fleetScopeAbsentDevice) != absent {
			return fmt.Errorf("a hidden device is refused in other words than an absent one, so the refusal tells it exists:\n%s\n%s",
				refused, absent)
		}
	}

	for _, action := range []string{"fleet-divergence-adopt", "fleet-divergence-revert"} {
		audit := "show audit | limit action " + action
		answer, err := storageLiveRequest(ctx, s.hubOperator, audit)
		if err != nil {
			return fmt.Errorf("%q on the hub failed: %w\n%s", audit, err, answer)
		}
		if strings.Contains(answer, caTrustClientName) {
			return fmt.Errorf("%q names a decision the hub refused:\n%s", audit, answer)
		}
	}
	shown, err := storageLiveRequest(ctx, s.hubOperator, fleetDivergenceShowCommand)
	if err != nil {
		return fmt.Errorf("%q on the hub failed: %w\n%s", fleetDivergenceShowCommand, err, shown)
	}
	if !strings.Contains(shown, `"revert":"none"`) {
		return fmt.Errorf("the hub stored a revert it refused:\n%s", shown)
	}
	return nil
}
