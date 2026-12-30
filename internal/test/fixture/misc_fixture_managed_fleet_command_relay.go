// Design: docs/architecture/fleet-config.md -- end-to-end hub-to-device command relay verification
// Related: register_managed_fleet_command_relay.go -- registers managed/fleet-command-relay
// Related: misc_fixture_managed_fleet_hold.go -- fleetHoldRunWithHubConfig, fleetHoldScenario
// Related: misc_fixture_managed_fleet_divergence_scope.go -- fleetScopeOperator

package fixture

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
)

const fleetRelayDeniedUser = "relay-denied-op"

func fleetRelayHubConfig(sshPort, pluginPort, managedPort string) string {
	const password = "$2a$04$UlwuiuH82Unfsq.XEMPGJeDkXwbm3KW.nvVaVXOd/JeFK8VjMjrQO" // #nosec G101 -- test fixture bcrypt hash for shared "testpass"
	return restoreClientHubConfig(sshPort, pluginPort, managedPort) + `system {
    authentication {
        user admin { password "` + password + `"; profile [ admin ]; }
        user ` + fleetRelayDeniedUser + ` { password "` + password + `"; profile [ read-only ]; }
    }
    authorization {
        profile admin { run { default-action allow; } edit { default-action allow; } }
    }
}
`
}

type fleetRelayDeviceRow struct {
	Name         string `json:"name"`
	Connected    bool   `json:"connected"`
	RelayGrant   string `json:"relay-grant"`
	RelayProfile string `json:"relay-profile"`
}

// managedFleetCommandRelayDriver exercises single-device command relay over
// real hub and device daemons over SSH and managed TLS connections: no-grant
// refusal (AC-3), live grant push (AC-5), read parity and outer pipes (AC-1),
// built-in read-only profile without system authorization (AC-2, AC-18), hub
// RBAC denial before reaching the device (AC-4), and command.relay audit
// recording without inner command text (AC-8).
func managedFleetCommandRelayDriver(ctx context.Context, args []string) error {
	return fleetHoldRunWithHubConfig(ctx, "managed/fleet-command-relay", args, true, fleetRelayHubConfig,
		func(ctx context.Context, s *fleetHoldScenario) error {
			err := s.withDevice(ctx, func(_ *cachedBootDaemon) error {
				return s.verifyFiniteCommandRelay(ctx)
			})
			if err != nil {
				return err
			}
			fmt.Fprintln(os.Stderr, "OK: fleet command relay verified finite read, device and hub denials, built-in read-only profile, audit, and live config push") //nolint:errcheck // fixture progress line
			return nil
		})
}

func (s *fleetHoldScenario) verifyFiniteCommandRelay(ctx context.Context) error {
	if err := s.waitRelayDeviceGrant(ctx, "not-granted", "none"); err != nil {
		return err
	}

	// AC-3: device connected with no relay-profile refuses with the grant line.
	noGrantOut, noGrantErr := storageLiveRequest(ctx, s.hubOperator, `request fleet command device `+caTrustClientName+` run "show fleet"`)
	if noGrantErr == nil {
		return fmt.Errorf("expected refusal when device has no relay-profile, got:\n%s", noGrantOut)
	}
	if !strings.Contains(noGrantOut, "relay-profile") {
		return fmt.Errorf("no-grant refusal missing relay-profile fix:\n%s", noGrantOut)
	}

	// Push configuration adding built-in read-only relay-profile (with no system authorization block: AC-18).
	grantedCfg := strings.Replace(s.config(restoreClientServedRouterID), "source-address auto;", "source-address auto; relay-profile read-only;", 1)
	if err := s.hubImportBytes(ctx, []byte(grantedCfg)); err != nil {
		return fmt.Errorf("push granted relay-profile config: %w", err)
	}
	if err := s.waitRelayDeviceGrant(ctx, "granted", "read-only"); err != nil {
		return err
	}

	// AC-1 & AC-18: hub relayed read answers identical device state, and hub pipe runs on outer answer.
	relayedRaw, err := storageLiveRequest(ctx, s.hubOperator, `request fleet command device `+caTrustClientName+` run "show fleet" | json compact`)
	if err != nil {
		return fmt.Errorf("relayed read failed: %w\n%s", err, relayedRaw)
	}
	localRaw, err := storageLiveRequest(ctx, s.deviceOperator.env, "show fleet | json compact")
	if err != nil {
		return fmt.Errorf("local device read failed: %w\n%s", err, localRaw)
	}
	var relayedStatus, localStatus map[string]any
	if decErr := fleetDivergenceDecode(relayedRaw, &relayedStatus); decErr != nil {
		return fmt.Errorf("decode relayed show fleet: %w\n%s", decErr, relayedRaw)
	}
	if decErr := fleetDivergenceDecode(localRaw, &localStatus); decErr != nil {
		return fmt.Errorf("decode local show fleet: %w\n%s", decErr, localRaw)
	}
	for _, field := range []string{"managed", "client", "hub-name", "relay-grant", "relay-profile", "active-hash"} {
		if fmt.Sprint(relayedStatus[field]) != fmt.Sprint(localStatus[field]) {
			return fmt.Errorf("relayed %s=%v does not match device %v", field, relayedStatus[field], localStatus[field])
		}
	}

	// AC-2 & AC-18: built-in read-only profile denies operate changes on device.
	opOut, opErr := storageLiveRequest(ctx, s.hubOperator, `request fleet command device `+caTrustClientName+` operate "request reload"`)
	if opErr == nil {
		return fmt.Errorf("expected built-in read-only profile refusal for operate, got:\n%s", opOut)
	}
	if !strings.Contains(opOut, plugin.UnauthorizedMessage) {
		return fmt.Errorf("unexpected operate refusal under read-only profile:\n%s", opOut)
	}

	// AC-4: hub caller without relay permission is denied before reaching device.
	deniedEnv := fleetScopeOperator(s.hubOperator, fleetRelayDeniedUser)
	hubDeniedOut, hubDeniedErr := storageLiveRequest(ctx, deniedEnv, `request fleet command device `+caTrustClientName+` run "show fleet"`)
	if hubDeniedErr == nil {
		return fmt.Errorf("expected hub authorization denial for %s, got:\n%s", fleetRelayDeniedUser, hubDeniedOut)
	}

	// AC-8: hub audit log records command.relay entries without inner command text,
	// including the pre-dispatch authorization refusal for fleetRelayDeniedUser.
	rows, rawAudit, err := s.waitAuditRows(ctx, " | limit type "+managedhub.FleetAuditCommandRelay, func(got []fleetAuditFixtureRow) bool {
		for i := range got {
			r := &got[i]
			if r.Actor == fleetRelayDeniedUser && r.Outcome == managedhub.FleetAuditOutcomeDenied &&
				r.Device == caTrustClientName && r.Metadata["refusal-kind"] == "authorization" {
				return len(got) >= 3
			}
		}
		return false
	}, "command.relay audit entries including pre-dispatch denial")
	if err != nil {
		return err
	}
	if strings.Contains(rawAudit, "request reload") {
		return fmt.Errorf("hub audit leaked inner command text:\n%s", rawAudit)
	}
	if strings.Contains(rawAudit, "show fleet") {
		return fmt.Errorf("hub audit leaked inner command text:\n%s", rawAudit)
	}
	if rows[0].Metadata["op-id"] == "" {
		return fmt.Errorf("command.relay audit entry missing op-id metadata:\n%s", rawAudit)
	}

	// AC-5: live configuration push still applies while command relay is active.
	pushedCfg := strings.Replace(s.config(fleetHoldChangedRouterID), "source-address auto;", "source-address auto; relay-profile read-only;", 1)
	if err := s.hubImportBytes(ctx, []byte(pushedCfg)); err != nil {
		return fmt.Errorf("push updated config while relay enabled: %w", err)
	}
	wantHash := managedVersionHash([]byte(pushedCfg))
	return s.waitRelayedActiveHash(ctx, wantHash)
}

func (s *fleetHoldScenario) waitRelayedActiveHash(ctx context.Context, wantHash string) error {
	var last string
	ok := Poll(ctx, fleetHoldFollowAttempts, fleetStatusPollDelay, func() bool {
		raw, err := storageLiveRequest(ctx, s.hubOperator, `request fleet command device `+caTrustClientName+` run "show fleet" | json compact`)
		if err != nil {
			last = err.Error() + ": " + raw
			return false
		}
		var doc map[string]any
		if jsonErr := json.Unmarshal([]byte(raw[max(0, strings.IndexByte(raw, '{')):]), &doc); jsonErr != nil {
			last = raw
			return false
		}
		last = raw
		return fmt.Sprint(doc["active-hash"]) == wantHash
	})
	if !ok {
		return fmt.Errorf("device did not apply config push with active-hash %s: %s", wantHash, last)
	}
	return nil
}

func (s *fleetHoldScenario) waitRelayDeviceGrant(ctx context.Context, wantGrant, wantProfile string) error {
	var last string
	ok := Poll(ctx, fleetHoldFollowAttempts, fleetStatusPollDelay, func() bool {
		raw, err := storageLiveRequest(ctx, s.hubOperator, "show fleet devices | json compact")
		if err != nil {
			last = err.Error() + ": " + raw
			return false
		}
		var rows []fleetRelayDeviceRow
		if err := fleetDivergenceDecode(raw, &rows); err != nil {
			last = raw
			return false
		}
		last = raw
		if len(rows) != 1 {
			return false
		}
		return rows[0].Name == caTrustClientName && rows[0].Connected &&
			rows[0].RelayGrant == wantGrant && rows[0].RelayProfile == wantProfile
	})
	if !ok {
		return fmt.Errorf("hub did not report %s connected relay-grant=%s relay-profile=%s: %s",
			caTrustClientName, wantGrant, wantProfile, last)
	}
	return nil
}
