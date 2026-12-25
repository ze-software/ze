// Design: docs/architecture/testing/interop.md -- dual-stack L1/L2 IS-IS inside a Linux VRF against FRR.
// Related: register_ni_isis_frr.go -- checker and kernel-capability registration.
// Related: prepare_ni_isis_frr.go -- FRR VRF and passive loopback setup.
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
	niISISWaitTimeout = 90 * time.Second

	ipOptionProto = "proto"
	ipOptionTable = "table"
	ipTableMain   = "main"
	ipProtoZe     = "250"

	frrShowISISVRFRedNeighbor = "show isis vrf " + niISISInstanceName + " neighbor"
	frrShowISISVRFRedDatabase = "show isis vrf " + niISISInstanceName + " database"
	frrShowIPRouteVRFRedISIS  = "show ip route vrf " + niISISInstanceName + " isis"
	frrShowIPv6RouteVRFRed    = "show ipv6 route vrf " + niISISInstanceName + " isis"

	zeShowNIISISNeighbor = "show network instance " + niISISInstanceName + " isis neighbor"
	zeShowNIISISDatabase = "show network instance " + niISISInstanceName + " isis database"
	zeShowNIRIBISIS      = "show network instance " + niISISInstanceName + " rib isis"
)

// niISISNeighborRow is the part of one IS-IS adjacency row this checker judges.
type niISISNeighborRow struct {
	SystemID  string `json:"system-id"`
	Interface string `json:"interface"`
	State     string `json:"state"`
}

// niISISDatabaseRow is the part of one LSDB summary row this checker judges.
type niISISDatabaseRow struct {
	LSPID string `json:"lsp-id"`
	Level string `json:"level"`
}

// niISISRIBEnvelope decodes the JSON answer of `show network instance red rib isis`.
type niISISRIBEnvelope struct {
	Routes []niISISRIBRow `json:"routes"`
}

// niISISRIBRow is one route row returned by the IS-IS RIB provider for a named instance.
type niISISRIBRow struct {
	Prefix     string            `json:"prefix"`
	Table      string            `json:"table"`
	Attributes niISISRIBRowAttrs `json:"attributes"`
}

// niISISRIBRowAttrs holds the instance table ID reported under `attributes`.
type niISISRIBRowAttrs struct {
	TableID *uint32 `json:"table-id"`
}

// checkNIISISFRR proves dual-stack Level 1/2 IS-IS inside Linux VRF `red`
// (table 1001) against FRR `router isis RED vrf red` (spec-vrf-4g AC-24, A-1):
// raw AF_PACKET Layer-2 adjacencies on VRF-enslaved links, L1 and L2 LSP
// exchange in both directions, dual-stack prefix installation on FRR and in
// Ze's Linux kernel table 1001 (proto 250), and zero leakage into Ze's kernel
// main table.
//
// MUTATION: bind named-instance SPF in internal/plugins/isis/spf_wiring.go to
// locrib.Default() instead of the instance's table: assertions 4 and 5 fail
// because table 1001 holds neither FRR prefix and routes leak into main.
func checkNIISISFRR(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, niISISFRRScenario, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("the scenario has no selected IPv4 network"))
	}
	frrHop := networkHostAddress(check.Network, frrHostNumber)

	// Assertion 1. Dual-stack L1/L2 adjacency reaches Up inside VRF `red` on both FRR and Ze.
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, []string{cmdVtysh, "-c", frrShowISISVRFRedNeighbor},
		niISISWaitTimeout, time.Second, "FRR IS-IS adjacency Up in VRF red",
		requireFRRNIISISNeighborUp); err != nil {
		return fail(1, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, "ze", zeCommand(zeShowNIISISNeighbor),
		niISISWaitTimeout, time.Second, "Ze IS-IS adjacency Up in network instance red",
		requireZeNIISISNeighborUp); err != nil {
		return fail(1, err)
	}

	// Assertion 2. LSP exchange succeeds in both directions across both Level 1 and Level 2.
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, []string{cmdVtysh, "-c", frrShowISISVRFRedDatabase},
		niISISWaitTimeout, time.Second, "Ze LSP in FRR VRF red IS-IS database",
		requireFRRNIISISDatabaseHasZe); err != nil {
		return fail(2, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, "ze", zeCommand(zeShowNIISISDatabase),
		niISISWaitTimeout, time.Second, "FRR L1 and L2 LSPs in Ze network instance red IS-IS database",
		requireZeNIISISDatabaseHasFRR); err != nil {
		return fail(2, err)
	}

	// Assertion 3. FRR installs Ze's redistributed IPv4 and IPv6 prefixes inside VRF `red`.
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, []string{cmdVtysh, "-c", frrShowIPRouteVRFRedISIS},
		niISISWaitTimeout, time.Second, "FRR IPv4 IS-IS route for Ze prefix in VRF red",
		func(output string) error { return requireTextContains(output, niISISZePrefixV4) }); err != nil {
		return fail(3, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, []string{cmdVtysh, "-c", frrShowIPv6RouteVRFRed},
		niISISWaitTimeout, time.Second, "FRR IPv6 IS-IS route for Ze prefix in VRF red",
		func(output string) error { return requireTextContains(output, niISISZePrefixV6) }); err != nil {
		return fail(3, err)
	}

	// Assertion 4. Ze installs FRR's IPv4 and IPv6 prefixes in `show network instance red rib isis`
	// and in Linux kernel routing table 1001 (`proto 250`).
	if err := waitPeerVerdict(ctx, check.Lab, "ze", zeCommand(zeShowNIRIBISIS),
		niISISWaitTimeout, time.Second, "Ze network instance red IS-IS RIB holds FRR IPv4 and IPv6 prefixes",
		requireZeNIISISRIBHasFRRPrefixes); err != nil {
		return fail(4, err)
	}
	kernelV4 := operation{
		kind:     opWaitContains,
		peer:     "ze",
		command:  []string{"ip", "-N", "-4", ipObjectRoute, ipActionShow, ipOptionTable, niISISTableIDText, ipOptionExact, niISISFRRPrefixV4, ipOptionProto, ipProtoZe},
		contains: []string{niISISFRRHostV4, "via " + frrHop + " dev " + containerInterface},
		timeout:  niISISWaitTimeout,
	}
	if err := runOperation(ctx, check.Network, check.Lab, &kernelV4); err != nil {
		return fail(4, fmt.Errorf("ze kernel table 1001 IPv4 route: %w", err))
	}
	kernelV6 := operation{
		kind:     opWaitContains,
		peer:     "ze",
		command:  []string{"ip", "-N", "-6", ipObjectRoute, ipActionShow, ipOptionTable, niISISTableIDText, ipOptionExact, niISISFRRPrefixV6, ipOptionProto, ipProtoZe},
		contains: []string{niISISFRRHostV6, "dev " + containerInterface},
		timeout:  niISISWaitTimeout,
	}
	if err := runOperation(ctx, check.Network, check.Lab, &kernelV6); err != nil {
		return fail(4, fmt.Errorf("ze kernel table 1001 IPv6 route: %w", err))
	}

	// Assertion 5. Neither FRR prefix leaks into Ze's Linux kernel `main` routing table.
	// Use Exec rather than Query because an empty `main` table (when every
	// interface belongs to VRF `red`) legitimately exits 0 with empty stdout.
	mainV4, err := check.Lab.Exec(ctx, "ze", []string{"ip", "-N", "-4", ipObjectRoute, ipActionShow, ipOptionTable, ipTableMain}, nil)
	if err != nil {
		return fail(5, fmt.Errorf("read ze kernel main IPv4 table: %w", err))
	}
	if mainV4.ExitCode != 0 {
		return fail(5, fmt.Errorf("read ze kernel main IPv4 table exited %d: %s", mainV4.ExitCode, strings.TrimSpace(mainV4.Stderr)))
	}
	if err := requireKernelMainExcludes(mainV4.Stdout, niISISFRRHostV4); err != nil {
		return fail(5, err)
	}
	mainV6, err := check.Lab.Exec(ctx, "ze", []string{"ip", "-N", "-6", ipObjectRoute, ipActionShow, ipOptionTable, ipTableMain}, nil)
	if err != nil {
		return fail(5, fmt.Errorf("read ze kernel main IPv6 table: %w", err))
	}
	if mainV6.ExitCode != 0 {
		return fail(5, fmt.Errorf("read ze kernel main IPv6 table exited %d: %s", mainV6.ExitCode, strings.TrimSpace(mainV6.Stderr)))
	}
	if err := requireKernelMainExcludes(mainV6.Stdout, niISISFRRHostV6); err != nil {
		return fail(5, err)
	}
	return nil
}

// requireFRRNIISISNeighborUp checks that FRR's VRF `red` IS-IS neighbor table
// reports an Up adjacency on `eth0`.
func requireFRRNIISISNeighborUp(output string) error {
	if !isisAdjacencyUp(output) {
		return fmt.Errorf("FRR VRF %s has no Up IS-IS adjacency: %s", niISISInstanceName, strings.TrimSpace(output))
	}
	if !strings.Contains(output, containerInterface) {
		return fmt.Errorf("FRR VRF %s IS-IS adjacency is not on %s: %s", niISISInstanceName, containerInterface, strings.TrimSpace(output))
	}
	return nil
}

// requireZeNIISISNeighborUp checks that Ze's `show network instance red isis
// neighbor` JSON reports FRR's system ID Up on `eth0`.
func requireZeNIISISNeighborUp(output string) error {
	var rows []niISISNeighborRow
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return fmt.Errorf("decode Ze network instance %s IS-IS neighbors: %w; output: %s",
			niISISInstanceName, err, strings.TrimSpace(output))
	}
	for _, row := range rows {
		if row.SystemID != niISISFRRSystemID {
			continue
		}
		if row.Interface != containerInterface {
			continue
		}
		if row.State == "up" {
			return nil
		}
	}
	return fmt.Errorf("ze network instance %s has no Up adjacency to %s on %s: %s",
		niISISInstanceName, niISISFRRSystemID, containerInterface, strings.TrimSpace(output))
}

// requireFRRNIISISDatabaseHasZe checks that FRR's VRF `red` LSDB contains Ze's
// dynamic hostname `ze-ni-red`.
func requireFRRNIISISDatabaseHasZe(output string) error {
	if !strings.Contains(output, niISISZeHostname) {
		return fmt.Errorf("FRR VRF %s IS-IS database does not list %s: %s",
			niISISInstanceName, niISISZeHostname, strings.TrimSpace(output))
	}
	return nil
}

// requireZeNIISISDatabaseHasFRR checks that Ze's `show network instance red
// isis database` holds FRR's router LSP (`0000.0000.0002.00-00`) at both Level
// 1 and Level 2.
func requireZeNIISISDatabaseHasFRR(output string) error {
	var rows []niISISDatabaseRow
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return fmt.Errorf("decode Ze network instance %s IS-IS database: %w; output: %s",
			niISISInstanceName, err, strings.TrimSpace(output))
	}
	hasL1 := false
	hasL2 := false
	for _, row := range rows {
		if row.LSPID != niISISFRRLSPID {
			continue
		}
		if row.Level == "l1" {
			hasL1 = true
		}
		if row.Level == "l2" {
			hasL2 = true
		}
	}
	if !hasL1 {
		return fmt.Errorf("ze network instance %s LSDB lacks FRR L1 LSP %s: %s",
			niISISInstanceName, niISISFRRLSPID, strings.TrimSpace(output))
	}
	if !hasL2 {
		return fmt.Errorf("ze network instance %s LSDB lacks FRR L2 LSP %s: %s",
			niISISInstanceName, niISISFRRLSPID, strings.TrimSpace(output))
	}
	return nil
}

// requireZeNIISISRIBHasFRRPrefixes checks that Ze's `show network instance red
// rib isis` reports both FRR prefixes in table `red` with `attributes.table-id`
// 1001.
func requireZeNIISISRIBHasFRRPrefixes(output string) error {
	var env niISISRIBEnvelope
	if err := json.Unmarshal([]byte(output), &env); err != nil {
		return fmt.Errorf("decode Ze network instance %s IS-IS RIB: %w; output: %s",
			niISISInstanceName, err, strings.TrimSpace(output))
	}
	hasV4 := false
	hasV6 := false
	for _, row := range env.Routes {
		if row.Table != niISISInstanceName {
			return fmt.Errorf("ze network instance %s IS-IS RIB returned route for table %q: %s",
				niISISInstanceName, row.Table, strings.TrimSpace(output))
		}
		if row.Attributes.TableID == nil {
			return fmt.Errorf("ze network instance %s IS-IS RIB route %s omits attributes.table-id",
				niISISInstanceName, row.Prefix)
		}
		if *row.Attributes.TableID != niISISTableID {
			return fmt.Errorf("ze network instance %s IS-IS RIB route %s has table-id %d, want %d",
				niISISInstanceName, row.Prefix, *row.Attributes.TableID, niISISTableID)
		}
		if row.Prefix == niISISFRRPrefixV4 {
			hasV4 = true
		}
		if row.Prefix == niISISFRRPrefixV6 {
			hasV6 = true
		}
	}
	if !hasV4 {
		return fmt.Errorf("ze network instance %s IS-IS RIB lacks IPv4 prefix %s: %s",
			niISISInstanceName, niISISFRRPrefixV4, strings.TrimSpace(output))
	}
	if !hasV6 {
		return fmt.Errorf("ze network instance %s IS-IS RIB lacks IPv6 prefix %s: %s",
			niISISInstanceName, niISISFRRPrefixV6, strings.TrimSpace(output))
	}
	return nil
}

// requireTextContains checks that output contains token.
func requireTextContains(output, token string) error {
	if !strings.Contains(output, token) {
		return fmt.Errorf("output does not contain %q: %s", token, strings.TrimSpace(output))
	}
	return nil
}

// requireKernelMainExcludes verifies that a VRF route did not leak into the
// kernel main routing table.
func requireKernelMainExcludes(output, prefix string) error {
	if strings.Contains(output, prefix) {
		return fmt.Errorf("VRF %s prefix %s leaked into kernel main table: %s",
			niISISInstanceName, prefix, strings.TrimSpace(output))
	}
	return nil
}
