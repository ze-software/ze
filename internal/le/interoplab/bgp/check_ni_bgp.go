// Design: docs/architecture/testing/interop.md -- dual-VRF BGP (MD5, BFD, GR, overlapping IPs/prefixes) against FRR.
// Related: register_ni_bgp_frr.go -- checker, VLAN links, and kernel capability registration.
// Related: prepare_ni_bgp_frr.go -- FRR VRF setup and Ze writable runtime config path.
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
	niBGPWaitTimeout = 90 * time.Second
	niBGPStopTimeout = 45 * time.Second

	niBGPRedPeerName    = "customer-red"
	niBGPBluePeerName   = "customer-blue"
	niBGPRedRemoteAS    = uint32(65010)
	niBGPBlueRemoteAS   = uint32(65020)
	niBGPGRMarkerPhrase = "GR restart marker applied"
	niBGPShowBFDPeers   = "show bfd peers json"
	niBGPRequestRestart = "request restart"
)

// niBGPZePeerRow is the part of one Ze `show network instance <name> bgp peer | json` row judged here.
type niBGPZePeerRow struct {
	Name        string `json:"name"`
	Address     string `json:"address"`
	RemoteAS    uint32 `json:"remote-as"`
	State       string `json:"state"`
	Established uint64 `json:"connections-established"`
}

// niBGPZeRIBEnvelope decodes Ze's `show network instance <name> rib bgp | best | json`.
type niBGPZeRIBEnvelope struct {
	Routes []niBGPZeRIBRow `json:"routes"`
}

// niBGPZeRIBRow is one best route returned by Ze for a named VRF.
type niBGPZeRIBRow struct {
	Prefix   string `json:"prefix"`
	NextHop  string `json:"next-hop"`
	Table    string `json:"table"`
	Selected bool   `json:"selected"`
}

// niBGPFRRNeighborCaps is the capability summary in FRR's neighbor JSON.
type niBGPFRRNeighborCaps struct {
	GracefulRestart string `json:"gracefulRestart"`
}

// niBGPFRRNeighbor is the part of FRR's `show bgp vrf <name> neighbors <ip> json` entry judged here.
type niBGPFRRNeighbor struct {
	BGPState               string               `json:"bgpState"`
	RemoteAS               uint32               `json:"remoteAs"`
	ConnectionsEstablished uint64               `json:"connectionsEstablished"`
	Capabilities           niBGPFRRNeighborCaps `json:"neighborCapabilities"`
}

// niBGPFRRTableEnvelope decodes FRR's `show bgp vrf <name> ipv4 unicast json`.
type niBGPFRRTableEnvelope struct {
	Routes map[string]json.RawMessage `json:"routes"`
}

// niBGPFRRBFDPeer is one row of FRR's `show bfd peers json`.
type niBGPFRRBFDPeer struct {
	VRF    string `json:"vrf"`
	Peer   string `json:"peer"`
	Status string `json:"status"`
}

// niBGPZeBFDRow is one row of Ze's `show bfd | json`.
type niBGPZeBFDRow struct {
	Peer     string `json:"peer"`
	Instance string `json:"network-instance"`
	State    string `json:"state"`
}

// checkNIBGPFRR proves dual-VRF BGP between Ze and FRR (`red` table 1001 and
// `blue` table 1002) with overlapping peer IPs (`192.0.2.1` <-> `192.0.2.2`),
// distinct TCP-MD5 keys per VRF (A-2), single-hop BFD in each VRF (AC-18),
// overlapping prefix `10.0.0.0/8` installed with distinct next hops
// (`192.0.2.10` in table 1001, `192.0.2.20` in table 1002, zero leak into
// `main`), per-VRF static redistribution into FRR (AC-21), and planned
// Graceful Restart via `ZGR3` (`request restart` -> container restart ->
// `GR restart marker applied` -> full re-convergence).
//
// MUTATION: remove `Device` binding on named-instance BGP sockets or route
// both VRFs into `locrib.Default()`: either TCP-MD5 sessions fail to establish
// (assertion 1) or `10.0.0.0/8` fails to install with distinct next hops in
// tables 1001 and 1002 (assertion 4).
func checkNIBGPFRR(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, niBGPFRRScenario, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("the scenario has no selected IPv4 network"))
	}

	// Assertion 1. Both overlapping VRF BGP sessions establish with distinct
	// TCP-MD5 keys on FRR and Ze.
	if err := waitNIBGPFRRBothEstablished(ctx, check.Lab, 1); err != nil {
		return fail(1, err)
	}
	if err := waitNIBGPZeBothEstablished(ctx, check.Lab, 1); err != nil {
		return fail(1, err)
	}

	// Assertion 2. Single-hop BFD reaches Up in both VRFs on both Ze and FRR.
	if err := waitNIBGPBothBFDUp(ctx, check.Lab); err != nil {
		return fail(2, err)
	}

	// Assertion 3. FRR learns Ze's redistributed static prefix strictly in its
	// own VRF (`198.51.100.0/24` in `red`, `203.0.113.0/24` in `blue`).
	if err := waitNIBGPFRRRoutesIsolated(ctx, check.Lab); err != nil {
		return fail(3, err)
	}

	// Assertion 4. Ze installs the overlapping prefix `10.0.0.0/8` with
	// distinct next hops in `red` (192.0.2.10, table 1001) and `blue`
	// (192.0.2.20, table 1002), and leaks nothing into kernel `main`.
	if err := waitNIBGPZeRoutesAndTables(ctx, check.Network, check.Lab); err != nil {
		return fail(4, err)
	}
	if err := requireNIBGPMainTableClean(ctx, check.Lab); err != nil {
		return fail(5, err)
	}

	// Assertion 6. Planned Graceful Restart (`ZGR3`): `request restart` writes
	// the ZGR3 marker and exits Ze cleanly; restarting Ze consumes ZGR3
	// (`GR restart marker applied`) and re-establishes both MD5+BFD VRF sessions
	// and kernel routes.
	if err := restartNIBGPZe(ctx, check.Lab); err != nil {
		return fail(6, err)
	}
	if err := waitNIBGPZeGRMarkerLog(ctx, check.Network, check.Lab); err != nil {
		return fail(6, err)
	}
	if err := waitNIBGPFRRBothEstablished(ctx, check.Lab, 2); err != nil {
		return fail(7, err)
	}
	if err := waitNIBGPBothBFDUp(ctx, check.Lab); err != nil {
		return fail(7, err)
	}
	if err := waitNIBGPZeRoutesAndTables(ctx, check.Network, check.Lab); err != nil {
		return fail(7, err)
	}
	return nil
}

func waitNIBGPFRRBothEstablished(ctx context.Context, lab interoplab.CheckerLab, minEstablished uint64) error {
	if err := waitPeerVerdict(ctx, lab, peerFRR,
		[]string{cmdVtysh, "-c", frrShowVRFNeighborJSON(niBGPRedName, niBGPZeIP)},
		niBGPWaitTimeout, time.Second, "FRR VRF red BGP session Established",
		func(output string) error {
			return requireFRRNIBGPNeighborEstablished(output, 65001, minEstablished)
		}); err != nil {
		return err
	}
	return waitPeerVerdict(ctx, lab, peerFRR,
		[]string{cmdVtysh, "-c", frrShowVRFNeighborJSON(niBGPBlueName, niBGPZeIP)},
		niBGPWaitTimeout, time.Second, "FRR VRF blue BGP session Established",
		func(output string) error {
			return requireFRRNIBGPNeighborEstablished(output, 65002, minEstablished)
		})
}

func waitNIBGPZeBothEstablished(ctx context.Context, lab interoplab.CheckerLab, minEstablished uint64) error {
	if err := waitPeerVerdict(ctx, lab, "ze", zeCommand("show network instance "+niBGPRedName+" bgp peer"),
		niBGPWaitTimeout, time.Second, "Ze network instance red BGP peer Established",
		func(output string) error {
			return requireZeNIBGPPeerEstablished(output, niBGPRedPeerName, niBGPFRRIP, niBGPRedRemoteAS, minEstablished)
		}); err != nil {
		return err
	}
	return waitPeerVerdict(ctx, lab, "ze", zeCommand("show network instance "+niBGPBlueName+" bgp peer"),
		niBGPWaitTimeout, time.Second, "Ze network instance blue BGP peer Established",
		func(output string) error {
			return requireZeNIBGPPeerEstablished(output, niBGPBluePeerName, niBGPFRRIP, niBGPBlueRemoteAS, minEstablished)
		})
}

func waitNIBGPBothBFDUp(ctx context.Context, lab interoplab.CheckerLab) error {
	if err := waitPeerVerdict(ctx, lab, "ze", zeCommand(zeShowBFDSessions),
		niBGPWaitTimeout, time.Second, "Ze BFD sessions Up in red and blue",
		requireZeNIBGPBothBFDUp); err != nil {
		return err
	}
	return waitPeerVerdict(ctx, lab, peerFRR, []string{cmdVtysh, "-c", niBGPShowBFDPeers},
		niBGPWaitTimeout, time.Second, "FRR BFD peers Up in red and blue",
		requireFRRNIBGPBothBFDUp)
}

func waitNIBGPFRRRoutesIsolated(ctx context.Context, lab interoplab.CheckerLab) error {
	if err := waitPeerVerdict(ctx, lab, peerFRR,
		[]string{cmdVtysh, "-c", frrShowVRFTableJSON(niBGPRedName)},
		niBGPWaitTimeout, time.Second, "FRR VRF red holds Ze red static prefix alone",
		func(output string) error {
			return requireFRRNIBGPTableIsolated(output, niBGPRedName, niBGPRedZePrefix, niBGPBlueZePrefix)
		}); err != nil {
		return err
	}
	return waitPeerVerdict(ctx, lab, peerFRR,
		[]string{cmdVtysh, "-c", frrShowVRFTableJSON(niBGPBlueName)},
		niBGPWaitTimeout, time.Second, "FRR VRF blue holds Ze blue static prefix alone",
		func(output string) error {
			return requireFRRNIBGPTableIsolated(output, niBGPBlueName, niBGPBlueZePrefix, niBGPRedZePrefix)
		})
}

func waitNIBGPZeRoutesAndTables(ctx context.Context, network interoplab.Network, lab interoplab.CheckerLab) error {
	if err := waitPeerVerdict(ctx, lab, "ze", zeCommand("show network instance "+niBGPRedName+" rib bgp | best"),
		niBGPWaitTimeout, time.Second, "Ze red BGP RIB holds 10.0.0.0/8 via 192.0.2.10",
		func(output string) error {
			return requireZeNIBGPRIBBest(output, niBGPRedName, niBGPRedNextHop)
		}); err != nil {
		return err
	}
	if err := waitPeerVerdict(ctx, lab, "ze", zeCommand("show network instance "+niBGPBlueName+" rib bgp | best"),
		niBGPWaitTimeout, time.Second, "Ze blue BGP RIB holds 10.0.0.0/8 via 192.0.2.20",
		func(output string) error {
			return requireZeNIBGPRIBBest(output, niBGPBlueName, niBGPBlueNextHop)
		}); err != nil {
		return err
	}
	redKernel := operation{
		kind:     opWaitContains,
		peer:     "ze",
		command:  []string{"ip", "-N", "-4", ipObjectRoute, ipActionShow, ipOptionTable, niBGPRedTable, ipOptionExact, niBGPOverlapPrefix, ipOptionProto, ipProtoZe},
		contains: []string{niBGPOverlapPrefix, "via " + niBGPRedNextHop + " dev " + niBGPRedDev},
		timeout:  niBGPWaitTimeout,
	}
	if err := runOperation(ctx, network, lab, &redKernel); err != nil {
		return fmt.Errorf("ze kernel table %s route: %w", niBGPRedTable, err)
	}
	blueKernel := operation{
		kind:     opWaitContains,
		peer:     "ze",
		command:  []string{"ip", "-N", "-4", ipObjectRoute, ipActionShow, ipOptionTable, niBGPBlueTable, ipOptionExact, niBGPOverlapPrefix, ipOptionProto, ipProtoZe},
		contains: []string{niBGPOverlapPrefix, "via " + niBGPBlueNextHop + " dev " + niBGPBlueDev},
		timeout:  niBGPWaitTimeout,
	}
	if err := runOperation(ctx, network, lab, &blueKernel); err != nil {
		return fmt.Errorf("ze kernel table %s route: %w", niBGPBlueTable, err)
	}
	return nil
}

func requireNIBGPMainTableClean(ctx context.Context, lab interoplab.CheckerLab) error {
	mainV4, err := lab.Exec(ctx, "ze", []string{"ip", "-N", "-4", ipObjectRoute, ipActionShow, ipOptionTable, ipTableMain}, nil)
	if err != nil {
		return fmt.Errorf("read ze kernel main IPv4 table: %w", err)
	}
	if mainV4.ExitCode != 0 {
		return fmt.Errorf("read ze kernel main IPv4 table exited %d: %s", mainV4.ExitCode, strings.TrimSpace(mainV4.Stderr))
	}
	return requireNIBGPMainExcludes(mainV4.Stdout)
}

// restartNIBGPZe dispatches `request restart` so Ze writes its ZGR3 restart
// record and exits cleanly, waits until the container has stopped, then starts
// the container again so Ze consumes ZGR3 on boot.
func restartNIBGPZe(ctx context.Context, lab interoplab.CheckerLab) error {
	cmd := zeCommand(niBGPRequestRestart)
	result, err := lab.Exec(ctx, "ze", cmd, queryEnvironment("ze", cmd))
	if err != nil {
		return fmt.Errorf("request restart on ze: %w", err)
	}
	if result.ExitCode != 0 {
		return fmt.Errorf("request restart on ze exited %d: %s%s", result.ExitCode, result.Stdout, result.Stderr)
	}
	_, _, err = interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     niBGPStopTimeout,
		Interval:    time.Second,
		Description: "ze container exited after request restart",
	}, func(probe context.Context) (bool, error) {
		_, queryErr := lab.Query(probe, "ze", []string{"true"}, nil)
		return queryErr != nil, nil
	}, func(exited bool) bool {
		return exited
	})
	if err != nil {
		return fmt.Errorf("wait for ze container exit after request restart: %w", err)
	}
	if err := lab.Start(ctx, "ze"); err != nil {
		return fmt.Errorf("restart ze container: %w", err)
	}
	return nil
}

func waitNIBGPZeGRMarkerLog(ctx context.Context, network interoplab.Network, lab interoplab.CheckerLab) error {
	op := operation{
		kind:     opWaitLogContains,
		peer:     "ze",
		contains: []string{niBGPGRMarkerPhrase, "network-instance=" + niBGPRedName, "network-instance=" + niBGPBlueName},
		timeout:  niBGPWaitTimeout,
	}
	return runOperation(ctx, network, lab, &op)
}

func frrShowVRFNeighborJSON(vrf, neighbor string) string {
	return "show bgp vrf " + vrf + " neighbors " + neighbor + frrJSONSuffix
}

func frrShowVRFTableJSON(vrf string) string {
	return "show bgp vrf " + vrf + " ipv4 unicast json"
}

// requireFRRNIBGPNeighborEstablished validates FRR's `show bgp vrf <vrf>
// neighbors <ip> json` reports niBGPZeIP Established with remoteAS and at
// least minEstablished completed sessions.
func requireFRRNIBGPNeighborEstablished(output string, remoteAS uint32, minEstablished uint64) error {
	var peers map[string]niBGPFRRNeighbor
	if err := json.Unmarshal([]byte(output), &peers); err != nil {
		return fmt.Errorf("decode FRR VRF BGP neighbor JSON: %w; output: %s", err, strings.TrimSpace(output))
	}
	row, ok := peers[niBGPZeIP]
	if !ok {
		return fmt.Errorf("FRR VRF neighbor JSON lacks %s: %s", niBGPZeIP, strings.TrimSpace(output))
	}
	if row.BGPState != stateEstablished {
		return fmt.Errorf("FRR VRF neighbor %s state is %q, want %s", niBGPZeIP, row.BGPState, stateEstablished)
	}
	if row.RemoteAS != remoteAS {
		return fmt.Errorf("FRR VRF neighbor %s remoteAs is %d, want %d", niBGPZeIP, row.RemoteAS, remoteAS)
	}
	if row.ConnectionsEstablished < minEstablished {
		return fmt.Errorf("FRR VRF neighbor %s connectionsEstablished is %d, want >= %d", niBGPZeIP, row.ConnectionsEstablished, minEstablished)
	}
	if row.Capabilities.GracefulRestart != frrCapabilityNegotiated {
		return fmt.Errorf("FRR VRF neighbor %s gracefulRestart capability is %q, want %s",
			niBGPZeIP, row.Capabilities.GracefulRestart, frrCapabilityNegotiated)
	}
	return nil
}

// requireZeNIBGPPeerEstablished validates Ze's `show network instance <vrf>
// bgp peer | json` holds exactly one peer matching name, address, remoteAS,
// Established state, and at least minEstablished sessions.
func requireZeNIBGPPeerEstablished(output, name, address string, remoteAS uint32, minEstablished uint64) error {
	rows, err := decodeZePeerRows[niBGPZePeerRow](output)
	if err != nil {
		return fmt.Errorf("decode ze VRF BGP peer rows: %w", err)
	}
	for _, row := range rows {
		if row.Name != name {
			continue
		}
		if row.Address != address {
			return fmt.Errorf("ze peer %s address is %q, want %s", name, row.Address, address)
		}
		if row.RemoteAS != remoteAS {
			return fmt.Errorf("ze peer %s remote-as is %d, want %d", name, row.RemoteAS, remoteAS)
		}
		if row.State != peerStateEstablished {
			return fmt.Errorf("ze peer %s state is %q, want %s", name, row.State, peerStateEstablished)
		}
		if row.Established < minEstablished {
			return fmt.Errorf("ze peer %s connections-established is %d, want >= %d", name, row.Established, minEstablished)
		}
		return nil
	}
	return fmt.Errorf("ze VRF BGP peer output lacks %s: %s", name, strings.TrimSpace(output))
}

// requireZeNIBGPBothBFDUp validates Ze's `show bfd | json` holds Up sessions
// to 192.0.2.2 in both `red` and `blue`.
func requireZeNIBGPBothBFDUp(output string) error {
	var rows []niBGPZeBFDRow
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return fmt.Errorf("decode ze BFD sessions JSON: %w; output: %s", err, strings.TrimSpace(output))
	}
	var hasRed, hasBlue bool
	for _, row := range rows {
		if row.Peer != niBGPFRRIP {
			continue
		}
		if row.State != bfdSharedUp {
			continue
		}
		switch row.Instance {
		case niBGPRedName:
			hasRed = true
		case niBGPBlueName:
			hasBlue = true
		}
	}
	if !hasRed {
		return fmt.Errorf("ze BFD lacks Up session to %s in %s: %s", niBGPFRRIP, niBGPRedName, strings.TrimSpace(output))
	}
	if !hasBlue {
		return fmt.Errorf("ze BFD lacks Up session to %s in %s: %s", niBGPFRRIP, niBGPBlueName, strings.TrimSpace(output))
	}
	return nil
}

// requireFRRNIBGPBothBFDUp validates FRR's `show bfd peers json` holds Up
// sessions to 192.0.2.1 in both `red` and `blue`.
func requireFRRNIBGPBothBFDUp(output string) error {
	var rows []niBGPFRRBFDPeer
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return fmt.Errorf("decode FRR BFD peers JSON: %w; output: %s", err, strings.TrimSpace(output))
	}
	var hasRed, hasBlue bool
	for _, row := range rows {
		if row.Peer != niBGPZeIP {
			continue
		}
		if row.Status != bfdSharedUp {
			continue
		}
		switch row.VRF {
		case niBGPRedName:
			hasRed = true
		case niBGPBlueName:
			hasBlue = true
		}
	}
	if !hasRed {
		return fmt.Errorf("FRR BFD lacks Up session to %s in %s: %s", niBGPZeIP, niBGPRedName, strings.TrimSpace(output))
	}
	if !hasBlue {
		return fmt.Errorf("FRR BFD lacks Up session to %s in %s: %s", niBGPZeIP, niBGPBlueName, strings.TrimSpace(output))
	}
	return nil
}

// requireFRRNIBGPTableIsolated checks that FRR's VRF BGP table holds wantPrefix
// and excludes leakedPrefix.
func requireFRRNIBGPTableIsolated(output, vrf, wantPrefix, leakedPrefix string) error {
	var env niBGPFRRTableEnvelope
	if err := json.Unmarshal([]byte(output), &env); err != nil {
		return fmt.Errorf("decode FRR VRF %s BGP table JSON: %w; output: %s", vrf, err, strings.TrimSpace(output))
	}
	if _, ok := env.Routes[wantPrefix]; !ok {
		return fmt.Errorf("FRR VRF %s BGP table lacks %s: %s", vrf, wantPrefix, strings.TrimSpace(output))
	}
	if _, leaked := env.Routes[leakedPrefix]; leaked {
		return fmt.Errorf("FRR VRF %s BGP table leaked foreign prefix %s: %s", vrf, leakedPrefix, strings.TrimSpace(output))
	}
	return nil
}

// requireZeNIBGPRIBBest verifies Ze's `show network instance <vrf> rib bgp | best | json`
// reports niBGPOverlapPrefix selected with nextHop in table vrf.
func requireZeNIBGPRIBBest(output, vrf, nextHop string) error {
	var env niBGPZeRIBEnvelope
	if err := json.Unmarshal([]byte(output), &env); err != nil {
		return fmt.Errorf("decode ze network instance %s BGP RIB: %w; output: %s", vrf, err, strings.TrimSpace(output))
	}
	for _, row := range env.Routes {
		if row.Table != vrf {
			return fmt.Errorf("ze network instance %s BGP RIB returned route for table %q", vrf, row.Table)
		}
		if row.Prefix != niBGPOverlapPrefix {
			continue
		}
		if !row.Selected {
			return fmt.Errorf("ze network instance %s BGP RIB route %s is not selected", vrf, niBGPOverlapPrefix)
		}
		if row.NextHop != nextHop {
			return fmt.Errorf("ze network instance %s BGP RIB route %s next-hop is %q, want %s", vrf, niBGPOverlapPrefix, row.NextHop, nextHop)
		}
		return nil
	}
	return fmt.Errorf("ze network instance %s BGP RIB lacks %s via %s: %s", vrf, niBGPOverlapPrefix, nextHop, strings.TrimSpace(output))
}

// requireNIBGPMainExcludes verifies the overlapping VRF prefix did not leak
// into Ze's kernel `main` routing table.
func requireNIBGPMainExcludes(output string) error {
	if strings.Contains(output, niBGPOverlapPrefix) {
		return fmt.Errorf("VRF prefix %s leaked into kernel main table: %s", niBGPOverlapPrefix, strings.TrimSpace(output))
	}
	return nil
}
