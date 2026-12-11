// Design: docs/architecture/fleet-config.md -- the registry of managed devices
// Related: misc_fixture_managed_fleet_registry.go -- the two-device hub this scenario reuses
// Related: daemon_same_answer_fixture.go -- the bracket that judges two spellings
// Related: register_managed_fleet_shorthand.go -- the registration of this scenario

package fixture

import (
	"context"
	"fmt"
	"strings"
)

// fleetShorthandOther is the declared device of registryHubConfig, beside the
// connected caTrustClientName.
const fleetShorthandOther = "edge-par"

// managedFleetDeviceShorthandDriver proves, on a hub holding a connected
// device (edge-01) and a declared one (edge-par), that the one word typed
// after `show fleet device` (its default key `name`) answers byte for byte as
// `show fleet device | limit name <name>`, and that two words are refused
// with the `| limit` fix. The shorthand runs between two runs of the pipe
// form and is judged only when the pipe form held still with the device's
// own row, so a last-fetch time that moves never decides it.
func managedFleetDeviceShorthandDriver(ctx context.Context, args []string) error {
	return fleetHoldRunWithHubConfig(ctx, "managed/fleet-device-shorthand", args, false, registryHubConfig,
		func(ctx context.Context, s *fleetHoldScenario) error {
			return s.withDevice(ctx, func(daemon *cachedBootDaemon) error {
				for _, name := range []string{caTrustClientName, fleetShorthandOther} {
					if err := fleetShorthandSameAnswer(ctx, daemon, s.hubOperator, name); err != nil {
						return err
					}
				}
				if err := storageLiveRefused(ctx, s.hubOperator,
					"show fleet device "+caTrustClientName+" "+fleetShorthandOther,
					"show fleet device | limit name <name>"); err != nil {
					return err
				}
				return storageLiveOK("fleet device shorthand answered as its pipe form")
			})
		})
}

// fleetShorthandSameAnswer brackets `show fleet device <name>` between two runs
// of its pipe form and requires the same bytes once the pipe form holds still
// with name's row, then requires that row to name no other device.
func fleetShorthandSameAnswer(ctx context.Context, daemon *cachedBootDaemon, env []string, name string) error {
	pipeForm := "show fleet device | limit name " + name + " | json compact"
	shorthand := "show fleet device " + name + " | json compact"
	needle := `"name":"` + name + `"`
	run := func(command string) awaitAnswerRun {
		output, err := storageLiveRequest(ctx, env, command)
		if err != nil {
			return awaitAnswerRun{code: 1, stdout: output}
		}
		return awaitAnswerRun{stdout: output}
	}
	verdict := sameAnswerUnspecified
	var before, short awaitAnswerRun
	cachedBootWait(ctx, daemon, fleetHoldDoctorAttempts, func() bool {
		first, middle, last := run(pipeForm), run(shorthand), run(pipeForm)
		before, short = first, middle
		verdict = judgeSameAnswer(needle, &first, &middle, &last)
		return verdict != sameAnswerNotYet
	})
	switch verdict {
	case sameAnswerEqual:
		return fleetShorthandNarrowed(pipeForm, before.stdout, name)
	case sameAnswerDiffers:
		return sameAnswerMismatch(pipeForm, shorthand, &before, &short)
	case sameAnswerNotYet, sameAnswerUnspecified:
		return fmt.Errorf("%s never held still with %s: last answer %q", pipeForm, needle, awaitAnswerTail(before.stdout))
	}
	return fmt.Errorf("%s never held still with %s: last answer %q", pipeForm, needle, awaitAnswerTail(before.stdout))
}

// fleetShorthandNarrowed refuses a pipe-form answer whose row is not name's or
// that also names the other device, so the comparison is never between two
// unnarrowed answers.
func fleetShorthandNarrowed(pipeForm, answer, name string) error {
	other := fleetShorthandOther
	if name == fleetShorthandOther {
		other = caTrustClientName
	}
	var row struct {
		Name string `json:"name"`
	}
	if err := fleetDivergenceDecode(answer, &row); err != nil {
		return fmt.Errorf("%s answered no device row: %w: %s", pipeForm, err, answer)
	}
	if row.Name != name {
		return fmt.Errorf("%s answered device %q, not %q: %s", pipeForm, row.Name, name, answer)
	}
	if strings.Contains(answer, `"`+other+`"`) {
		return fmt.Errorf("%s also named device %s: %s", pipeForm, other, answer)
	}
	return nil
}
