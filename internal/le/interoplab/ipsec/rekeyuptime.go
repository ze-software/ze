// Design: docs/architecture/testing/interop.md -- complete typed assertions for every checked-in strongSwan scenario.
// Related: checkers.go -- the scenario table that names checkIPsecRekeyUptimeStrongSwan

package ipsec

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// ikeSATimes is what `show vpn ipsec sa` reports about when Ze's IKE SA with
// strongSwan began: the SA's SPI, its creation, its authentication and its
// uptime, with the instant the checker read them.
type ikeSATimes struct {
	initiatorSPI  string
	createdAt     time.Time
	establishedAt time.Time
	uptimeSeconds float64
	readAt        time.Time
}

// checkIPsecRekeyUptimeStrongSwan holds Ze to AC-9 of spec-lifecycle-invariants on a
// rekey Ze initiates against a real peer. strongSwan answers Ze's CREATE_CHILD_SA as
// the responder of its ike_rekey task (build_r, which calls establish_new and logs
// "IKE_SA ze[N] rekeyed between", strongSwan 6.1.0 ike_rekey.c). The checker reads
// Ze's IKE SA before the rekey and the replacement after it, and requires:
//   - established-at unchanged, and uptime-seconds counting on across the rekey:
//     RFC 7296 Section 2.8.3, a rekey "does not authenticate the parties again";
//   - created-at advanced past the old SA's: RFC 7296 Section 2.18, the result is
//     "the new IKE SA";
//   - no IKE_SA_INIT between, so the SA was rekeyed, not set up again, and traffic
//     still flowing.
//
// Before the fix applyIKERekeyResponse stamped time.Now() on EstablishedAt, so
// established-at moved to the rekey and uptime-seconds restarted near zero.
func checkIPsecRekeyUptimeStrongSwan(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	before, err := zeSwanIKESATimes(ctx, lab)
	if err != nil {
		return err
	}
	logs, err := lab.logs(ctx, swanPeer)
	if err != nil {
		return err
	}
	inits := strings.Count(logs, "parsed IKE_SA_INIT request")
	logs, _, err = interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: 90 * time.Second, Interval: 2 * time.Second, Description: "strongSwan answering Ze's IKE SA rekey",
	}, func(probe context.Context) (string, error) { return lab.logs(probe, swanPeer) }, func(current string) bool {
		return swanIKERekeyed.MatchString(current)
	})
	if err != nil {
		return fmt.Errorf("ze's IKE SA was never rekeyed with strongSwan, so the scenario proves nothing: %w", err)
	}
	if strings.Count(logs, "parsed IKE_SA_INIT request") != inits {
		return interoplab.WithSearchedOutput(errors.New("ze set up a new IKE SA instead of rekeying the current one"), logs)
	}
	after, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: 30 * time.Second, Interval: time.Second, Description: "Ze reporting the rekeyed IKE SA",
	}, func(probe context.Context) (ikeSATimes, error) { return zeSwanIKESATimes(probe, lab) }, func(current ikeSATimes) bool {
		return current.initiatorSPI != before.initiatorSPI
	})
	if err != nil {
		return fmt.Errorf("show vpn ipsec sa still reports the old IKE SA %s after strongSwan rekeyed it: %w",
			before.initiatorSPI, err)
	}
	if err := requireRekeyTimes(before, after); err != nil {
		return err
	}
	return lab.verifyTunnelTraffic(ctx, "no ESP traffic after the IKE SA rekey")
}

// requireRekeyTimes compares Ze's IKE SA before a rekey with its replacement.
func requireRekeyTimes(before, after ikeSATimes) error {
	if !after.establishedAt.Equal(before.establishedAt) {
		return fmt.Errorf("the rekeyed IKE SA reports established-at %s, the old SA %s: a rekey does not authenticate again, so it must carry forward",
			after.establishedAt.Format(time.RFC3339), before.establishedAt.Format(time.RFC3339))
	}
	if !after.createdAt.After(before.createdAt) {
		return fmt.Errorf("the rekeyed IKE SA reports created-at %s, not after the old SA's %s: a rekey makes a new SA",
			after.createdAt.Format(time.RFC3339), before.createdAt.Format(time.RFC3339))
	}
	// The uptime keeps counting: it grows by the time between the two reads, less
	// the second of rounding the established-at the uptime is measured from allows.
	elapsed := after.readAt.Sub(before.readAt).Seconds()
	if after.uptimeSeconds < before.uptimeSeconds+elapsed-2 {
		return fmt.Errorf("uptime-seconds went from %.0f to %.0f over %.0f s across the rekey: it must count on",
			before.uptimeSeconds, after.uptimeSeconds, elapsed)
	}
	return nil
}

// zeSwanIKESATimes reads the one IKE SA `show vpn ipsec sa` reports for strongSwan.
// No record, two records, or a record missing a field is an error naming the
// answer, never a zero time: a zero established-at on both sides would compare
// equal and pass.
func zeSwanIKESATimes(ctx context.Context, lab *scenarioLab) (ikeSATimes, error) {
	readAt := time.Now()
	records, answer, err := lab.zeIKESAs(ctx)
	if err != nil {
		return ikeSATimes{}, err
	}
	var found *ikeSATimes
	for _, record := range records {
		if record["peer-name"] != swanConfigPeer {
			continue
		}
		if found != nil {
			return ikeSATimes{}, fmt.Errorf("show vpn ipsec sa reports two IKE SAs for %s: %s", swanConfigPeer, answer)
		}
		times, err := decodeIKESATimes(record)
		if err != nil {
			return ikeSATimes{}, fmt.Errorf("%w; answer: %s", err, answer)
		}
		times.readAt = readAt
		found = &times
	}
	if found == nil {
		return ikeSATimes{}, fmt.Errorf("show vpn ipsec sa reports no IKE SA for %s: %s", swanConfigPeer, answer)
	}
	return *found, nil
}

// decodeIKESATimes reads the four fields of one `show vpn ipsec sa` record.
func decodeIKESATimes(record map[string]any) (ikeSATimes, error) {
	spi, ok := record["initiator-spi"].(string)
	if !ok {
		return ikeSATimes{}, errors.New("the IKE SA record carries no initiator-spi")
	}
	if spi == "" {
		return ikeSATimes{}, errors.New("the IKE SA record carries an empty initiator-spi")
	}
	created, err := recordTime(record, "created-at")
	if err != nil {
		return ikeSATimes{}, err
	}
	established, err := recordTime(record, "established-at")
	if err != nil {
		return ikeSATimes{}, err
	}
	uptime, ok := record["uptime-seconds"].(float64)
	if !ok {
		return ikeSATimes{}, errors.New("the IKE SA record carries no numeric uptime-seconds")
	}
	return ikeSATimes{initiatorSPI: spi, createdAt: created, establishedAt: established, uptimeSeconds: uptime}, nil
}

// recordTime parses one RFC 3339 field of a `show vpn ipsec sa` record, refusing
// the zero time, which the command renders for a timestamp never set.
func recordTime(record map[string]any, field string) (time.Time, error) {
	text, ok := record[field].(string)
	if !ok {
		return time.Time{}, fmt.Errorf("the IKE SA record carries no %s", field)
	}
	at, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return time.Time{}, fmt.Errorf("the IKE SA record's %s %q: %w", field, text, err)
	}
	if at.IsZero() {
		return time.Time{}, fmt.Errorf("the IKE SA record's %s is the zero time", field)
	}
	return at, nil
}
