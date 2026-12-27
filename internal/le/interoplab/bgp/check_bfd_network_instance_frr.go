// Design: docs/architecture/testing/interop.md -- static next-hop BFD in a named network instance against FRR.
// Related: register_bfd_network_instance_frr.go -- the scenario's checker and its kernel capability.
// Related: check_bfd_network_instance_auth.go -- runZeIP, shared VRF device lifecycle helper.
// Related: check_rpki_reload.go -- applyZeReload, the SIGHUP reload used for the control step.
// RFC: standards/rfc/short/rfc5882.md Section 5
package bgp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	bfdInstanceFRRScenario = "bfd-network-instance-frr"

	// bfdInstanceFRRPrefix is the static route configured in `red` (table 1001).
	bfdInstanceFRRPrefix = "10.99.0.0/24"

	// bfdInstanceFRRTable is the kernel routing table of network instance `red`.
	bfdInstanceFRRTable = "1001"
)

// bfdInstanceFRRRow is the part of one `show bfd` entry this checker reads.
type bfdInstanceFRRRow struct {
	Peer       string `json:"peer"`
	Instance   string `json:"network-instance"`
	State      string `json:"state"`
	LocalDiscr uint32 `json:"local-discriminator"`
	Refcount   int    `json:"refcount"`
	RxPackets  uint64 `json:"rx-packets"`
}

// frrInstanceBFDPeer is one entry from FRR's `show bfd peers json`.
type frrInstanceBFDPeer struct {
	Peer   string `json:"peer"`
	Status string `json:"status"`
}

// checkBFDNetworkInstanceFRR proves that a static route in named network
// instance `red` opens a BFD session in `red` with FRR (with no pinned session),
// withdraws its kernel route when VRF device `red` is deleted, restores the
// SAME discriminator and kernel route when `red` is recreated without a commit,
// and releases the session (taking FRR Down) when `bfd` is removed from the
// static route via reload.
//
// MUTATION: clear `VRF: rs.route.NetworkInstance` in static setupBFDLocked and
// Ze opens the session in `default` instead of `red` (assertion 1 fails). Drop
// socket replacement on VRF recreation and assertion 3 fails on LocalDiscr.
func checkBFDNetworkInstanceFRR(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, bfdInstanceFRRScenario, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("the scenario has no selected IPv4 network"))
	}
	zeAddr := networkHostAddress(check.Network, zeHostNumber)
	frrAddr := networkHostAddress(check.Network, frrHostNumber)

	// Assertion 1. FRR sees 1 BFD session Up to Ze, Ze sees 1 session in `red`
	// Up with refcount 1, and Ze's kernel table 1001 holds 10.99.0.0/24.
	before, err := waitBFDInstanceFRRRow(ctx, check.Lab, frrAddr, "Ze static BFD session in red Up", func(row bfdInstanceFRRRow) error {
		return requireBFDInstanceFRRState(row, bfdSharedUp)
	})
	if err != nil {
		return fail(1, err)
	}
	if err := waitFRRInstanceBFDState(ctx, check.Lab, zeAddr, bfdSharedUp); err != nil {
		return fail(1, err)
	}
	if err := waitZeTableRoute(ctx, check.Lab, true); err != nil {
		return fail(1, err)
	}

	// Assertion 2. Delete VRF device `red`: Ze session goes Down (stays listed),
	// FRR session goes Down, and 10.99.0.0/24 leaves kernel table 1001.
	if err := runZeIP(ctx, check.Lab, "ip link del dev "+bfdInstanceName); err != nil {
		return fail(2, err)
	}
	down, err := waitBFDInstanceFRRRow(ctx, check.Lab, frrAddr, "Ze BFD session in red Down", func(row bfdInstanceFRRRow) error {
		return requireBFDInstanceFRRState(row, bfdSharedDown)
	})
	if err != nil {
		return fail(2, err)
	}
	if err := waitFRRInstanceBFDState(ctx, check.Lab, zeAddr, bfdSharedDown); err != nil {
		return fail(2, err)
	}
	if err := waitZeTableRoute(ctx, check.Lab, false); err != nil {
		return fail(2, err)
	}

	// Assertion 3. Recreate VRF device `red` and re-enslave eth0 without a commit:
	// Ze session returns Up with the SAME local discriminator, FRR returns Up
	// with 1 session, and 10.99.0.0/24 returns to kernel table 1001.
	for _, command := range []string{
		"ip link add " + bfdInstanceName + " type vrf table " + bfdInstanceFRRTable,
		"ip link set dev " + bfdInstanceName + " up",
		"ip link set dev " + containerInterface + " master " + bfdInstanceName,
	} {
		if err := runZeIP(ctx, check.Lab, command); err != nil {
			return fail(3, err)
		}
	}
	if _, err := waitBFDInstanceFRRRow(ctx, check.Lab, frrAddr, "same Ze BFD session Up after VRF recreate", func(row bfdInstanceFRRRow) error {
		return requireBFDInstanceFRRBack(before, down, row)
	}); err != nil {
		return fail(3, err)
	}
	if err := waitFRRInstanceBFDState(ctx, check.Lab, zeAddr, bfdSharedUp); err != nil {
		return fail(3, err)
	}
	if err := waitZeTableRoute(ctx, check.Lab, true); err != nil {
		return fail(3, err)
	}

	// Assertion 4 (control). Reload ze-reload.conf (removes `bfd` from the static
	// route): Ze releases the session (absent, or refcount 0 in admin-down while
	// FRR keeps probing under RFC 5880 Section 6.8.1), FRR goes Down, and the
	// static route remains installed in table 1001 without BFD.
	if err := applyZeReload(ctx, check.Lab, zeMountedReloadConfig); err != nil {
		return fail(4, fmt.Errorf("reload without static bfd: %w", err))
	}
	if err := waitPeerVerdict(ctx, check.Lab, "ze", zeCommand(zeShowBFDSessions), bfdInstanceWait, time.Second,
		"Ze released the static BFD session after removing static bfd", requireZeBFDSessionReleased); err != nil {
		return fail(4, err)
	}
	if err := waitFRRInstanceBFDState(ctx, check.Lab, zeAddr, bfdSharedDown); err != nil {
		return fail(4, err)
	}
	if err := waitZeTableRoute(ctx, check.Lab, true); err != nil {
		return fail(4, err)
	}
	return nil
}

func waitBFDInstanceFRRRow(ctx context.Context, lab interoplab.CheckerLab, neighbor, description string, verdict func(bfdInstanceFRRRow) error) (bfdInstanceFRRRow, error) {
	var row bfdInstanceFRRRow
	err := waitPeerVerdict(ctx, lab, "ze", zeCommand(zeShowBFDSessions), bfdInstanceWait, time.Second, description,
		func(output string) error {
			read, err := parseBFDInstanceFRRRow(output, neighbor)
			if err != nil {
				return err
			}
			row = read
			return verdict(row)
		})
	return row, err
}

func waitFRRInstanceBFDState(ctx context.Context, lab interoplab.CheckerLab, zeAddr, wantState string) error {
	return waitPeerVerdict(ctx, lab, peerFRR, []string{cmdVtysh, "-c", "show bfd peers json"}, bfdInstanceWait, time.Second,
		"FRR BFD peer "+zeAddr+" "+wantState,
		func(output string) error {
			return requireFRROneBFDSession(output, zeAddr, wantState)
		})
}

func waitZeTableRoute(ctx context.Context, lab interoplab.CheckerLab, present bool) error {
	description := "Ze kernel table " + bfdInstanceFRRTable + " lacks " + bfdInstanceFRRPrefix
	if present {
		description = "Ze kernel table " + bfdInstanceFRRTable + " holds " + bfdInstanceFRRPrefix
	}
	return waitPeerVerdict(ctx, lab, "ze", []string{"ip", "-4", "route", "show", "table", bfdInstanceFRRTable}, bfdInstanceWait, time.Second, description,
		func(output string) error {
			return requireKernelRouteState(output, present)
		})
}

// parseBFDInstanceFRRRow decodes Ze's `show bfd` JSON and requires exactly one
// session to neighbor in network instance `red` with refcount 1.
func parseBFDInstanceFRRRow(output, neighbor string) (bfdInstanceFRRRow, error) {
	var rows []bfdInstanceFRRRow
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return bfdInstanceFRRRow{}, fmt.Errorf("decode Ze BFD sessions: %w; output: %s", err, strings.TrimSpace(output))
	}
	if len(rows) != 1 {
		return bfdInstanceFRRRow{}, fmt.Errorf("the daemon holds %d BFD sessions, want 1: %s", len(rows), strings.TrimSpace(output))
	}
	if rows[0].Peer != neighbor {
		return bfdInstanceFRRRow{}, fmt.Errorf("the session of Ze has peer %s, want %s", rows[0].Peer, neighbor)
	}
	if rows[0].Instance != bfdInstanceName {
		return bfdInstanceFRRRow{}, fmt.Errorf("the session of Ze is in network instance %q, want %q", rows[0].Instance, bfdInstanceName)
	}
	if rows[0].Refcount != 1 {
		return bfdInstanceFRRRow{}, fmt.Errorf("the session of Ze has refcount %d, want 1", rows[0].Refcount)
	}
	return rows[0], nil
}

func requireBFDInstanceFRRState(row bfdInstanceFRRRow, want string) error {
	if row.State != want {
		return fmt.Errorf("the session of Ze is %s, want %s", row.State, want)
	}
	return nil
}

func requireBFDInstanceFRRBack(before, down, now bfdInstanceFRRRow) error {
	if err := requireBFDInstanceFRRState(now, bfdSharedUp); err != nil {
		return err
	}
	if now.LocalDiscr == 0 {
		return errors.New("the session of Ze has local discriminator 0")
	}
	if now.LocalDiscr != before.LocalDiscr {
		return fmt.Errorf("the session of Ze has local discriminator %d, want %d as before", now.LocalDiscr, before.LocalDiscr)
	}
	if now.RxPackets < down.RxPackets+bfdInstanceNewPackets {
		return fmt.Errorf("the session of Ze received %d packets, want at least %d", now.RxPackets, down.RxPackets+bfdInstanceNewPackets)
	}
	return nil
}

// requireZeBFDSessionReleased verifies Ze holds no active BFD client session
// after removing `bfd` from the static route: either `show bfd` is empty or
// the single released row is preserved in `admin-down` with refcount 0 while
// FRR still transmits (RFC 5880 Section 6.8.1).
func requireZeBFDSessionReleased(output string) error {
	var rows []bfdInstanceFRRRow
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return fmt.Errorf("decode Ze BFD sessions: %w; output: %s", err, strings.TrimSpace(output))
	}
	if len(rows) == 0 {
		return nil
	}
	if len(rows) == 1 && rows[0].Refcount == 0 && rows[0].State == "admin-down" {
		return nil
	}
	return fmt.Errorf("the daemon still holds active BFD session(s), want empty or refcount=0 admin-down: %s", strings.TrimSpace(output))
}

// requireFRROneBFDSession requires FRR's `show bfd peers json` to hold exactly
// one session, to zeAddr, in wantState.
func requireFRROneBFDSession(output, zeAddr, wantState string) error {
	var peers []frrInstanceBFDPeer
	if err := json.Unmarshal([]byte(output), &peers); err != nil {
		return fmt.Errorf("decode FRR BFD peers JSON: %w; output: %s", err, strings.TrimSpace(output))
	}
	if len(peers) != 1 {
		return fmt.Errorf("FRR holds %d BFD sessions, want 1: %s", len(peers), strings.TrimSpace(output))
	}
	if peers[0].Peer != zeAddr {
		return fmt.Errorf("FRR BFD session peer is %s, want %s", peers[0].Peer, zeAddr)
	}
	if peers[0].Status != wantState {
		return fmt.Errorf("FRR BFD session status is %q, want %q", peers[0].Status, wantState)
	}
	return nil
}

func requireKernelRouteState(output string, present bool) error {
	found := false
	for line := range strings.Lines(output) {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == bfdInstanceFRRPrefix {
			found = true
			break
		}
	}
	if found != present {
		return fmt.Errorf("kernel route %s present=%t, want %t; table output: %s", bfdInstanceFRRPrefix, found, present, strings.TrimSpace(output))
	}
	return nil
}
