// Design: docs/architecture/testing/interop.md -- dual-stack OSPFv2 and OSPFv3 inside a Linux VRF against FRR.
// Related: register_ni_ospf_frr.go -- checker and kernel-capability registration.
// Related: prepare_ni_ospf_frr.go -- FRR VRF and passive loopback setup.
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
	niOSPFWaitTimeout     = 90 * time.Second
	niOSPFStateFull       = "full"
	niOSPFv3AFIPv6Unicast = "ipv6-unicast"
	niOSPFLSATypeRouter   = "router"

	frrShowOSPFVRFRedNeighbor  = "show ip ospf vrf " + niOSPFInstanceName + " neighbor"
	frrShowOSPF6VRFRedNeighbor = "show ipv6 ospf6 vrf " + niOSPFInstanceName + " neighbor"
	frrShowOSPFVRFRedDatabase  = "show ip ospf vrf " + niOSPFInstanceName + " database"
	frrShowOSPF6VRFRedDatabase = "show ipv6 ospf6 vrf " + niOSPFInstanceName + " database"
	frrShowIPRouteVRFRedOSPF   = "show ip route vrf " + niOSPFInstanceName + " ospf"
	frrShowIPv6RouteVRFRedOSPF = "show ipv6 route vrf " + niOSPFInstanceName + " ospf6"

	zeShowNIOSPFNeighbor   = "show network instance " + niOSPFInstanceName + " ospf neighbor"
	zeShowNIOSPFv3Neighbor = "show network instance " + niOSPFInstanceName + " ospf ipv6 neighbor"
	zeShowNIOSPFDatabase   = "show network instance " + niOSPFInstanceName + " ospf database"
	zeShowNIOSPFv3Database = "show network instance " + niOSPFInstanceName + " ospf ipv6 database"
	zeShowNIRIBOSPF        = "show network instance " + niOSPFInstanceName + " rib ospf"
)

// niOSPFNeighborRow is the part of one OSPFv2 neighbor row this checker judges.
type niOSPFNeighborRow struct {
	RouterID  string `json:"router-id"`
	Interface string `json:"interface"`
	State     string `json:"state"`
}

// niOSPFv3NeighborRow is the part of one OSPFv3 neighbor row this checker judges.
type niOSPFv3NeighborRow struct {
	AddressFamily string `json:"address-family"`
	RouterID      string `json:"router-id"`
	Interface     string `json:"interface"`
	State         string `json:"state"`
}

// niOSPFDatabaseEnvelope decodes Ze's `show network instance red ospf database | json`.
type niOSPFDatabaseEnvelope struct {
	Areas      []niOSPFAreaSnapshot `json:"areas"`
	ASExternal []niOSPFLSASnapshot  `json:"as-external"`
}

// niOSPFAreaSnapshot is one area entry of niOSPFDatabaseEnvelope.
// Ze's `show ospf database | json` encodes AreaID as a 4-byte JSON array (`[0,0,0,0]`).
type niOSPFAreaSnapshot struct {
	Area json.RawMessage     `json:"area"`
	LSAs []niOSPFLSASnapshot `json:"lsas"`
}

// niOSPFLSASnapshot is one OSPFv2 LSA summary entry inside an area or AS-external list.
type niOSPFLSASnapshot struct {
	Type              string `json:"type"`
	LinkStateID       string `json:"link-state-id"`
	AdvertisingRouter string `json:"advertising-router"`
}

// niOSPFv3LSASnapshot is one OSPFv3 LSA entry matching v3DetailLSA in `show ospf ipv6 database | json`.
type niOSPFv3LSASnapshot struct {
	LSType            string `json:"ls-type"`
	AdvertisingRouter string `json:"advertising-router"`
}

// niOSPFv3DatabaseEntry is one address-family entry of `show network instance red ospf ipv6 database | json`.
type niOSPFv3DatabaseEntry struct {
	AddressFamily string                `json:"address-family"`
	LSAs          []niOSPFv3LSASnapshot `json:"lsas"`
}

// niOSPFRIBEnvelope decodes the JSON answer of `show network instance red rib ospf`.
type niOSPFRIBEnvelope struct {
	Routes []niOSPFRIBRow `json:"routes"`
}

// niOSPFRIBRow is one route row returned by the OSPF RIB provider for a named instance.
type niOSPFRIBRow struct {
	Prefix     string            `json:"prefix"`
	Table      string            `json:"table"`
	Attributes niOSPFRIBRowAttrs `json:"attributes"`
}

// niOSPFRIBRowAttrs holds the OSPF version and instance table ID under `attributes`.
type niOSPFRIBRowAttrs struct {
	Version uint8   `json:"version"`
	TableID *uint32 `json:"table-id"`
}

// checkNIOSPFFRR proves dual-stack OSPFv2 and OSPFv3 inside Linux VRF `red`
// (table 1001) against FRR `router ospf vrf red` and `router ospf6 vrf red`
// (spec-vrf-4f AC-1, AC-2, AC-4, A-1): raw IPv4/IPv6 proto-89 adjacencies on
// VRF-enslaved links, OSPFv2 and OSPFv3 LSDB exchange in both directions,
// dual-stack prefix installation on FRR and in Ze's Linux kernel table 1001
// (`proto 250`), and zero leakage into Ze's kernel `main` table.
//
// MUTATION: bind named-instance SPF in internal/plugins/ospf/spf_wiring.go to
// locrib.Default() instead of the instance's table: assertions 4 and 5 fail
// because table 1001 holds neither FRR prefix and routes leak into main.
func checkNIOSPFFRR(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, niOSPFFRRScenario, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("the scenario has no selected IPv4 network"))
	}
	zeRouterID := networkHostAddress(check.Network, zeHostNumber)
	frrRouterID := networkHostAddress(check.Network, frrHostNumber)

	// Assertion 1. Both OSPFv2 and OSPFv3 adjacencies reach Full inside VRF `red` on FRR and Ze.
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, []string{cmdVtysh, "-c", frrShowOSPFVRFRedNeighbor},
		niOSPFWaitTimeout, time.Second, "FRR OSPFv2 neighbor Full in VRF red",
		func(output string) error { return requireFRRNIOSPFNeighborFull(output, zeRouterID) }); err != nil {
		return fail(1, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, []string{cmdVtysh, "-c", frrShowOSPF6VRFRedNeighbor},
		niOSPFWaitTimeout, time.Second, "FRR OSPFv3 neighbor Full in VRF red",
		func(output string) error { return requireFRRNIOSPFNeighborFull(output, zeRouterID) }); err != nil {
		return fail(1, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, "ze", zeCommand(zeShowNIOSPFNeighbor),
		niOSPFWaitTimeout, time.Second, "Ze OSPFv2 neighbor Full in network instance red",
		func(output string) error { return requireZeNIOSPFNeighborFull(output, frrRouterID) }); err != nil {
		return fail(1, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, "ze", zeCommand(zeShowNIOSPFv3Neighbor),
		niOSPFWaitTimeout, time.Second, "Ze OSPFv3 neighbor Full in network instance red",
		func(output string) error { return requireZeNIOSPFv3NeighborFull(output, frrRouterID) }); err != nil {
		return fail(1, err)
	}

	// Assertion 2. OSPFv2 and OSPFv3 LSDB exchange succeeds in both directions inside VRF `red`.
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, []string{cmdVtysh, "-c", frrShowOSPFVRFRedDatabase},
		niOSPFWaitTimeout, time.Second, "Ze Router-LSA and External-LSA in FRR VRF red OSPFv2 database",
		func(output string) error { return requireFRRNIOSPFDatabaseHasZe(output, zeRouterID) }); err != nil {
		return fail(2, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, []string{cmdVtysh, "-c", frrShowOSPF6VRFRedDatabase},
		niOSPFWaitTimeout, time.Second, "Ze Router-LSA in FRR VRF red OSPFv3 database",
		func(output string) error { return requireTextContains(output, zeRouterID) }); err != nil {
		return fail(2, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, "ze", zeCommand(zeShowNIOSPFDatabase),
		niOSPFWaitTimeout, time.Second, "FRR Router-LSA and Ze External-LSA in Ze network instance red OSPFv2 database",
		func(output string) error { return requireZeNIOSPFDatabaseHasFRR(output, frrRouterID) }); err != nil {
		return fail(2, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, "ze", zeCommand(zeShowNIOSPFv3Database),
		niOSPFWaitTimeout, time.Second, "FRR Router-LSA in Ze network instance red OSPFv3 database",
		func(output string) error { return requireZeNIOSPFv3DatabaseHasFRR(output, frrRouterID) }); err != nil {
		return fail(2, err)
	}

	// Assertion 3. FRR installs Ze's redistributed IPv4 and IPv6 prefixes inside VRF `red`.
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, []string{cmdVtysh, "-c", frrShowIPRouteVRFRedOSPF},
		niOSPFWaitTimeout, time.Second, "FRR IPv4 OSPF route for Ze prefix in VRF red",
		func(output string) error { return requireTextContains(output, niOSPFZePrefixV4) }); err != nil {
		return fail(3, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, []string{cmdVtysh, "-c", frrShowIPv6RouteVRFRedOSPF},
		niOSPFWaitTimeout, time.Second, "FRR IPv6 OSPFv3 route for Ze prefix in VRF red",
		func(output string) error { return requireTextContains(output, niOSPFZePrefixV6) }); err != nil {
		return fail(3, err)
	}

	// Assertion 4. Ze installs FRR's IPv4 and IPv6 prefixes in `show network instance red rib ospf`
	// and in Linux kernel routing table 1001 (`proto 250`).
	if err := waitPeerVerdict(ctx, check.Lab, "ze", zeCommand(zeShowNIRIBOSPF),
		niOSPFWaitTimeout, time.Second, "Ze network instance red OSPF RIB holds FRR IPv4 and IPv6 prefixes",
		requireZeNIOSPFRIBHasFRRPrefixes); err != nil {
		return fail(4, err)
	}
	kernelV4 := operation{
		kind:     opWaitContains,
		peer:     "ze",
		command:  []string{"ip", "-N", "-4", ipObjectRoute, ipActionShow, ipOptionTable, niOSPFTableIDText, ipOptionExact, niOSPFFRRPrefixV4, ipOptionProto, ipProtoZe},
		contains: []string{niOSPFFRRHostV4, "via " + frrRouterID + " dev " + containerInterface},
		timeout:  niOSPFWaitTimeout,
	}
	if err := runOperation(ctx, check.Network, check.Lab, &kernelV4); err != nil {
		return fail(4, fmt.Errorf("ze kernel table 1001 IPv4 route: %w", err))
	}
	kernelV6 := operation{
		kind:     opWaitContains,
		peer:     "ze",
		command:  []string{"ip", "-N", "-6", ipObjectRoute, ipActionShow, ipOptionTable, niOSPFTableIDText, ipOptionExact, niOSPFFRRPrefixV6, ipOptionProto, ipProtoZe},
		contains: []string{niOSPFFRRHostV6, "dev " + containerInterface},
		timeout:  niOSPFWaitTimeout,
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
	if err := requireNIOSPFMainExcludes(mainV4.Stdout, niOSPFFRRHostV4); err != nil {
		return fail(5, err)
	}
	mainV6, err := check.Lab.Exec(ctx, "ze", []string{"ip", "-N", "-6", ipObjectRoute, ipActionShow, ipOptionTable, ipTableMain}, nil)
	if err != nil {
		return fail(5, fmt.Errorf("read ze kernel main IPv6 table: %w", err))
	}
	if mainV6.ExitCode != 0 {
		return fail(5, fmt.Errorf("read ze kernel main IPv6 table exited %d: %s", mainV6.ExitCode, strings.TrimSpace(mainV6.Stderr)))
	}
	if err := requireNIOSPFMainExcludes(mainV6.Stdout, niOSPFFRRHostV6); err != nil {
		return fail(5, err)
	}
	return nil
}

// requireFRRNIOSPFNeighborFull checks that FRR's VRF `red` OSPFv2 or OSPFv3
// neighbor table reports Ze's router ID in Full state on `eth0`.
func requireFRRNIOSPFNeighborFull(output, zeRouterID string) error {
	if !strings.Contains(output, zeRouterID) {
		return fmt.Errorf("FRR VRF %s OSPF neighbor table lacks Ze router-id %s: %s",
			niOSPFInstanceName, zeRouterID, strings.TrimSpace(output))
	}
	if !strings.Contains(output, ospfStateFull) {
		return fmt.Errorf("FRR VRF %s OSPF neighbor is not Full: %s",
			niOSPFInstanceName, strings.TrimSpace(output))
	}
	if !strings.Contains(output, containerInterface) {
		return fmt.Errorf("FRR VRF %s OSPF neighbor is not on %s: %s",
			niOSPFInstanceName, containerInterface, strings.TrimSpace(output))
	}
	return nil
}

// requireZeNIOSPFNeighborFull checks that Ze's unwrapped `show network instance
// red ospf neighbor | json` array reports FRR's router ID Full on `eth0`.
func requireZeNIOSPFNeighborFull(output, frrRouterID string) error {
	var rows []niOSPFNeighborRow
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return fmt.Errorf("decode ze network instance %s OSPFv2 neighbors: %w; output: %s",
			niOSPFInstanceName, err, strings.TrimSpace(output))
	}
	for _, row := range rows {
		if row.RouterID != frrRouterID {
			continue
		}
		if row.Interface != containerInterface {
			continue
		}
		if row.State == niOSPFStateFull {
			return nil
		}
	}
	return fmt.Errorf("ze network instance %s has no Full OSPFv2 neighbor %s on %s: %s",
		niOSPFInstanceName, frrRouterID, containerInterface, strings.TrimSpace(output))
}

// requireZeNIOSPFv3NeighborFull checks that Ze's unwrapped `show network
// instance red ospf ipv6 neighbor | json` array reports FRR's router ID Full
// on `eth0` in `ipv6-unicast`.
func requireZeNIOSPFv3NeighborFull(output, frrRouterID string) error {
	var rows []niOSPFv3NeighborRow
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return fmt.Errorf("decode ze network instance %s OSPFv3 neighbors: %w; output: %s",
			niOSPFInstanceName, err, strings.TrimSpace(output))
	}
	for _, row := range rows {
		if row.AddressFamily != niOSPFv3AFIPv6Unicast {
			continue
		}
		if row.RouterID != frrRouterID {
			continue
		}
		if row.Interface != containerInterface {
			continue
		}
		if row.State == niOSPFStateFull {
			return nil
		}
	}
	return fmt.Errorf("ze network instance %s has no Full OSPFv3 neighbor %s on %s: %s",
		niOSPFInstanceName, frrRouterID, containerInterface, strings.TrimSpace(output))
}

// requireFRRNIOSPFDatabaseHasZe checks that FRR's VRF `red` OSPFv2 LSDB holds
// Ze's Router-LSA and Ze's redistributed AS-External LSA.
func requireFRRNIOSPFDatabaseHasZe(output, zeRouterID string) error {
	if !strings.Contains(output, zeRouterID) {
		return fmt.Errorf("FRR VRF %s OSPFv2 database lacks Ze router-id %s: %s",
			niOSPFInstanceName, zeRouterID, strings.TrimSpace(output))
	}
	if !strings.Contains(output, niOSPFZePrefixV4LSA) {
		return fmt.Errorf("FRR VRF %s OSPFv2 database lacks Ze external LSA %s: %s",
			niOSPFInstanceName, niOSPFZePrefixV4LSA, strings.TrimSpace(output))
	}
	return nil
}

// requireZeNIOSPFDatabaseHasFRR checks that Ze's `show network instance red
// ospf database | json` object holds FRR's Router-LSA and Ze's redistributed
// AS-External LSA.
func requireZeNIOSPFDatabaseHasFRR(output, frrRouterID string) error {
	var env niOSPFDatabaseEnvelope
	if err := json.Unmarshal([]byte(output), &env); err != nil {
		return fmt.Errorf("decode ze network instance %s OSPFv2 database: %w; output: %s",
			niOSPFInstanceName, err, strings.TrimSpace(output))
	}
	hasFRRRouter := false
	for _, area := range env.Areas {
		for _, lsa := range area.LSAs {
			if lsa.Type == niOSPFLSATypeRouter && lsa.AdvertisingRouter == frrRouterID {
				hasFRRRouter = true
			}
		}
	}
	if !hasFRRRouter {
		return fmt.Errorf("ze network instance %s OSPFv2 LSDB lacks FRR Router-LSA %s: %s",
			niOSPFInstanceName, frrRouterID, strings.TrimSpace(output))
	}
	hasZeExt := false
	for _, lsa := range env.ASExternal {
		if lsa.LinkStateID == niOSPFZePrefixV4LSA {
			hasZeExt = true
		}
	}
	if !hasZeExt {
		return fmt.Errorf("ze network instance %s OSPFv2 LSDB lacks external LSA %s: %s",
			niOSPFInstanceName, niOSPFZePrefixV4LSA, strings.TrimSpace(output))
	}
	return nil
}

// requireZeNIOSPFv3DatabaseHasFRR checks that Ze's unwrapped `show network
// instance red ospf ipv6 database | json` array holds FRR's Router-LSA in
// `ipv6-unicast`.
func requireZeNIOSPFv3DatabaseHasFRR(output, frrRouterID string) error {
	var dbs []niOSPFv3DatabaseEntry
	if err := json.Unmarshal([]byte(output), &dbs); err != nil {
		return fmt.Errorf("decode ze network instance %s OSPFv3 database: %w; output: %s",
			niOSPFInstanceName, err, strings.TrimSpace(output))
	}
	for _, db := range dbs {
		if db.AddressFamily != niOSPFv3AFIPv6Unicast {
			continue
		}
		for _, lsa := range db.LSAs {
			if lsa.LSType == niOSPFLSATypeRouter && lsa.AdvertisingRouter == frrRouterID {
				return nil
			}
		}
	}
	return fmt.Errorf("ze network instance %s OSPFv3 LSDB lacks FRR Router-LSA %s: %s",
		niOSPFInstanceName, frrRouterID, strings.TrimSpace(output))
}

// requireZeNIOSPFRIBHasFRRPrefixes checks that Ze's `show network instance red
// rib ospf` reports both FRR prefixes (OSPFv2 version 2 IPv4 and OSPFv3
// version 3 IPv6) in table `red` with `attributes.table-id` 1001.
func requireZeNIOSPFRIBHasFRRPrefixes(output string) error {
	var env niOSPFRIBEnvelope
	if err := json.Unmarshal([]byte(output), &env); err != nil {
		return fmt.Errorf("decode ze network instance %s OSPF RIB: %w; output: %s",
			niOSPFInstanceName, err, strings.TrimSpace(output))
	}
	hasV4 := false
	hasV6 := false
	for _, row := range env.Routes {
		if row.Table != niOSPFInstanceName {
			return fmt.Errorf("ze network instance %s OSPF RIB returned route for table %q: %s",
				niOSPFInstanceName, row.Table, strings.TrimSpace(output))
		}
		if row.Attributes.TableID == nil {
			return fmt.Errorf("ze network instance %s OSPF RIB route %s omits attributes.table-id",
				niOSPFInstanceName, row.Prefix)
		}
		if *row.Attributes.TableID != niOSPFTableID {
			return fmt.Errorf("ze network instance %s OSPF RIB route %s has table-id %d, want %d",
				niOSPFInstanceName, row.Prefix, *row.Attributes.TableID, niOSPFTableID)
		}
		if row.Prefix == niOSPFFRRPrefixV4 && row.Attributes.Version == 2 {
			hasV4 = true
		}
		if row.Prefix == niOSPFFRRPrefixV6 && row.Attributes.Version == 3 {
			hasV6 = true
		}
	}
	if !hasV4 {
		return fmt.Errorf("ze network instance %s OSPF RIB lacks IPv4 OSPFv2 prefix %s: %s",
			niOSPFInstanceName, niOSPFFRRPrefixV4, strings.TrimSpace(output))
	}
	if !hasV6 {
		return fmt.Errorf("ze network instance %s OSPF RIB lacks IPv6 OSPFv3 prefix %s: %s",
			niOSPFInstanceName, niOSPFFRRPrefixV6, strings.TrimSpace(output))
	}
	return nil
}

// requireNIOSPFMainExcludes verifies that a VRF route did not leak into the
// kernel main routing table.
func requireNIOSPFMainExcludes(output, prefix string) error {
	if strings.Contains(output, prefix) {
		return fmt.Errorf("VRF %s prefix %s leaked into kernel main table: %s",
			niOSPFInstanceName, prefix, strings.TrimSpace(output))
	}
	return nil
}
