// Design: docs/architecture/testing/interop.md -- an authenticated BFD session of a network instance against BIRD.
// Related: register_bfd_network_instance_auth.go -- the scenario's checker and its kernel capability.
// RFC: standards/rfc/short/rfc5880.md Sections 6.7.4 and 6.8.1
package bgp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	bfdInstanceAuthScenario = "bfd-network-instance-auth-bird"

	// bfdInstanceName is the network instance, and so the VRF device, of ze.conf.
	bfdInstanceName = "red"

	// birdHostNumber is the last byte of the BIRD container's lab address (prepare.go).
	birdHostNumber uint8 = 4

	bfdInstanceWait = 90 * time.Second

	// bfdInstanceQuietProbes readings one second apart are more than two
	// Detection Times (900 ms each), and more than the 9 packets of the window
	// (3 x Detect Mult) at one packet a second, the slowest that RFC 5880
	// Section 6.8.3 makes a session that is not Up send with these settings.
	bfdInstanceQuietProbes = 16

	// bfdInstanceNewPackets is how many packets the session receives on the
	// device that was made again.
	bfdInstanceNewPackets uint64 = 3
)

// bfdInstanceRow is the part of one `show bfd` entry this checker reads.
type bfdInstanceRow struct {
	Peer       string `json:"peer"`
	Instance   string `json:"network-instance"`
	State      string `json:"state"`
	LocalDiscr uint32 `json:"local-discriminator"`
	TxPackets  uint64 `json:"tx-packets"`
	RxPackets  uint64 `json:"rx-packets"`
}

// checkBFDNetworkInstanceAuth deletes the VRF device of an authenticated session and makes
// it again after BIRD has counted on for more than two Detection Times. The same session
// MUST come up at both ends, with no command to either daemon.
//
// RFC 5880 Section 6.8.1, bfd.AuthSeqKnown: "This variable MUST be set to zero after no
// packets have been received on this session for at least twice the Detection Time."
//
// BIRD is the judge of Ze's own Sequence Number: with Meticulous Keyed SHA1 a receiver
// refuses a packet whose number did not move on (RFC 5880 Section 6.7.4).
//
// MUTATION: Ze keeping bfd.AuthSeqKnown over the silence must fail assertion 5. Ze making a
// new session for the new device must fail it also, by the discriminator.
func checkBFDNetworkInstanceAuth(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, bfdInstanceAuthScenario, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("the scenario has no selected IPv4 network"))
	}
	bird := networkHostAddress(check.Network, birdHostNumber)
	ze := networkHostAddress(check.Network, zeHostNumber)

	// Assertion 1. The session of the instance is up at both ends.
	before, err := waitBFDInstanceRow(ctx, check.Lab, bird, "the session of Ze up", func(row bfdInstanceRow) error {
		return requireBFDInstanceState(row, bfdSharedUp)
	})
	if err != nil {
		return fail(1, err)
	}
	if err := waitBIRDBFDState(ctx, check.Lab, ze, true); err != nil {
		return fail(1, err)
	}

	// Assertion 2. The device goes, and the session of the client stays and is down.
	if err := runZeIP(ctx, check.Lab, "ip link del dev "+bfdInstanceName); err != nil {
		return fail(2, err)
	}
	down, err := waitBFDInstanceRow(ctx, check.Lab, bird, "the session of Ze down", func(row bfdInstanceRow) error {
		return requireBFDInstanceState(row, bfdSharedDown)
	})
	if err != nil {
		return fail(2, err)
	}

	// Assertion 3. Without a device the session sends nothing, for the whole silence.
	if err := holdBFDInstanceQuiet(ctx, check.Lab, bird, down); err != nil {
		return fail(3, err)
	}
	// Assertion 4. BIRD has lost the session, so assertion 6 reads a new Up.
	if err := waitBIRDBFDState(ctx, check.Lab, ze, false); err != nil {
		return fail(4, err)
	}

	// Assertion 5. The device is made again, and the same session comes up on it.
	for _, command := range []string{
		"ip link add " + bfdInstanceName + " type vrf table 1001",
		"ip link set dev " + bfdInstanceName + " up",
		"ip link set dev " + containerInterface + " master " + bfdInstanceName,
	} {
		if err := runZeIP(ctx, check.Lab, command); err != nil {
			return fail(5, err)
		}
	}
	if _, err := waitBFDInstanceRow(ctx, check.Lab, bird, "the same session up on the new device", func(row bfdInstanceRow) error {
		return requireBFDInstanceBack(before, down, row)
	}); err != nil {
		return fail(5, err)
	}
	// Assertion 6. BIRD takes the packets of Ze again.
	if err := waitBIRDBFDState(ctx, check.Lab, ze, true); err != nil {
		return fail(6, err)
	}
	return nil
}

// runZeIP runs one iproute2 command in Ze's container.
func runZeIP(ctx context.Context, lab interoplab.CheckerLab, command string) error {
	result, err := lab.Exec(ctx, "ze", strings.Fields(command), nil)
	if err != nil {
		return fmt.Errorf("%s: %w", command, err)
	}
	if result.ExitCode != 0 {
		return fmt.Errorf("%s: exit %d: %s%s", command, result.ExitCode, result.Stdout, result.Stderr)
	}
	return nil
}

// waitBFDInstanceRow waits until verdict accepts Ze's session to neighbor, and answers it.
func waitBFDInstanceRow(ctx context.Context, lab interoplab.CheckerLab, neighbor, description string, verdict func(bfdInstanceRow) error) (bfdInstanceRow, error) {
	var row bfdInstanceRow
	err := waitPeerVerdict(ctx, lab, "ze", zeCommand(zeShowBFDSessions), bfdInstanceWait, time.Second, description,
		func(output string) error {
			read, err := parseBFDInstanceRow(output, neighbor)
			if err != nil {
				return err
			}
			row = read
			return verdict(row)
		})
	return row, err
}

// holdBFDInstanceQuiet reads Ze's session bfdInstanceQuietProbes times, one second apart, and
// refuses the first reading that is not down or that shows a packet sent since down.
func holdBFDInstanceQuiet(ctx context.Context, lab interoplab.CheckerLab, neighbor string, down bfdInstanceRow) error {
	var refusal error
	probes := 0
	command := zeCommand(zeShowBFDSessions)
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: bfdInstanceWait, Interval: time.Second, Description: "the session of Ze quiet without a device",
	}, func(probe context.Context) (bfdInstanceRow, error) {
		output, err := lab.Query(probe, "ze", command, queryEnvironment("ze", command))
		if err != nil {
			return bfdInstanceRow{}, fmt.Errorf("read the BFD sessions of Ze: %w", err)
		}
		return parseBFDInstanceRow(output, neighbor)
	}, func(row bfdInstanceRow) bool {
		probes++
		refusal = requireBFDInstanceQuiet(down, row)
		return refusal != nil || probes >= bfdInstanceQuietProbes
	})
	return errors.Join(err, refusal)
}

// waitBIRDBFDState waits until BIRD shows its session to neighbor Up, or shows it not Up.
func waitBIRDBFDState(ctx context.Context, lab interoplab.CheckerLab, neighbor string, up bool) error {
	description := "the session of BIRD not Up"
	if up {
		description = "the session of BIRD Up"
	}
	return waitPeerVerdict(ctx, lab, peerBIRD, []string{cmdBirdc, birdShowBFDSessions}, bfdInstanceWait, time.Second, description,
		func(output string) error { return requireBIRDBFDState(output, neighbor, up) })
}

// parseBFDInstanceRow answers Ze's one session, to neighbor and in the network instance. None,
// a second one, or one of another instance is an error.
func parseBFDInstanceRow(output, neighbor string) (bfdInstanceRow, error) {
	var rows []bfdInstanceRow
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return bfdInstanceRow{}, fmt.Errorf("decode the BFD sessions of Ze: %w; output: %s", err, strings.TrimSpace(output))
	}
	if len(rows) != 1 {
		return bfdInstanceRow{}, fmt.Errorf("the daemon holds %d BFD sessions, want 1: %s", len(rows), strings.TrimSpace(output))
	}
	if rows[0].Peer != neighbor {
		return bfdInstanceRow{}, fmt.Errorf("the session of Ze is to %s, want %s", rows[0].Peer, neighbor)
	}
	if rows[0].Instance != bfdInstanceName {
		return bfdInstanceRow{}, fmt.Errorf("the session of Ze is in network instance %q, want %q", rows[0].Instance, bfdInstanceName)
	}
	return rows[0], nil
}

func requireBFDInstanceState(row bfdInstanceRow, state string) error {
	if row.State != state {
		return fmt.Errorf("the session of Ze is %s, want %s", row.State, state)
	}
	return nil
}

// requireBFDInstanceQuiet refuses a session that is not down, or that sent a packet since down.
func requireBFDInstanceQuiet(down, now bfdInstanceRow) error {
	if err := requireBFDInstanceState(now, bfdSharedDown); err != nil {
		return err
	}
	if now.TxPackets != down.TxPackets {
		return fmt.Errorf("the session of Ze counts %d packets sent, want %d: it has no device to send on", now.TxPackets, down.TxPackets)
	}
	return nil
}

// requireBFDInstanceBack refuses a session that is not up, that is not the session of before,
// or that did not receive on the new device.
func requireBFDInstanceBack(before, down, now bfdInstanceRow) error {
	if err := requireBFDInstanceState(now, bfdSharedUp); err != nil {
		return err
	}
	if now.LocalDiscr != before.LocalDiscr {
		return fmt.Errorf("the session of Ze has local discriminator %d, want %d as before", now.LocalDiscr, before.LocalDiscr)
	}
	if now.RxPackets < down.RxPackets+bfdInstanceNewPackets {
		return fmt.Errorf("the session of Ze received %d packets, want at least %d", now.RxPackets, down.RxPackets+bfdInstanceNewPackets)
	}
	return nil
}

// requireBIRDBFDState judges the line of neighbor in BIRD's `show bfd sessions`. An answer
// without that line is an error for both states.
func requireBIRDBFDState(output, neighbor string, up bool) error {
	for line := range strings.Lines(output) {
		fields := strings.Fields(line)
		if !slices.Contains(fields, neighbor) {
			continue
		}
		if slices.Contains(fields, birdBFDStateUp) != up {
			return fmt.Errorf("the session of BIRD has the wrong state, want Up=%t: %s", up, strings.TrimSpace(line))
		}
		return nil
	}
	return fmt.Errorf("the answer of BIRD has no BFD session to %s: %s", neighbor, strings.TrimSpace(output))
}
