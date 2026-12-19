// Design: docs/architecture/testing/interop.md -- typed scenario registry.
// Related: checkers.go -- registers ospfSelfLSAFlushOperations for ospf-self-lsa-flush-frr.
// Related: check_engine.go -- opStop, the container stop this sequence restarts Ze with.
package bgp

import "time"

// ospfSelfLSAFlushOperations is the interop proof of D-8 (commit 19de202493):
// a self-originated LSA that Ze receives after it withdrew its own copy is
// flushed and not left alive in the routing domain.
//
// RFC 2328 Section 13.4: "It may be the case the router no longer wishes to
// originate the received LSA. Possible examples include: 1) the LSA is a
// summary-LSA or AS-external-LSA and the router no longer has an (advertisable)
// route to the destination, [...] In all these cases, instead of updating the
// LSA, the LSA should be flushed from the routing domain by incrementing the
// received LSA's LS age to MaxAge and reflooding (see Section 14.1)."
//
// The condition needs a neighbor that holds an instance Ze no longer originates
// and that heard no flush of it, and only a restart makes Ze forget its own:
//
//  1. Ze originates its default AS-external-LSA (metric 4711). Two reloads
//     (4242, then 4711 again) leave FRR holding it at 0x80000003 or later:
//     every body change takes a new sequence number.
//  2. FRR's eth0 goes down, so FRR keeps Ze's LSA but hears no flush from Ze.
//  3. Ze stops and starts. It holds no record of its old instance and
//     originates the default again at InitialSequenceNumber 0x80000001.
//  4. ze-reload-withdraw.conf drops default-information. flushSelfLSA ages
//     Ze's own copy to MaxAge. No neighbor is left to acknowledge it, so the
//     copy leaves Ze's LSDB at the next aging tick, and step 4 waits for that.
//     RFC 2328 Section 14: "A MaxAge LSA must be removed immediately from the
//     router's link state database as soon as both a) it is no longer contained
//     on any neighbor Link state retransmission lists and b) none of the
//     router's neighbors are in states Exchange or Loading."
//  5. FRR's eth0 comes up. In the database exchange FRR lists its 0x80000003,
//     of which Ze holds no copy, so Ze requests it and handleSelfReceived
//     (internal/plugins/ospf/lsdb/origination.go) receives it.
//
// Ze holds no copy, so handleSelfReceived calls flushReceivedSelfLSA: Ze
// installs the received instance at MaxAge with the received sequence and
// refloods it, FRR takes it as more recent, and the LSA and FRR's OSPF default
// route disappear. A Ze that ignores the received instance leaves both in FRR,
// and the final absences time out. A Ze that keeps its flushed copy fails
// step 4. The branch of handleSelfReceived for a copy still held at MaxAge is
// not reached here: TestRFC2328SelfOriginatedNoLongerWantedIsFlushed
// (internal/plugins/ospf/lsdb) proves that one.
//
// FRR decides with ospf_lsa_more_recent (ospfd/ospf_lsa.c, FRR 10.3.1), called
// from ospf_ls_upd step (5), "if (current == NULL || (ret =
// ospf_lsa_more_recent(current, lsa)) < 0)" then "ospf_flood(...)":
//
//	/* compare LS sequence number. */
//	x = (int)ntohl(l1->data->ls_seqnum);
//	y = (int)ntohl(l2->data->ls_seqnum);
//	if (x > y)
//		return 1;
//	...
//	/* compare LS checksum. */
//	r = ntohs(l1->data->checksum) - ntohs(l2->data->checksum);
//	...
//	/* compare LS age. */
//	if (IS_LSA_MAXAGE(l1) && !IS_LSA_MAXAGE(l2))
//		return 1;
//
// Ze's flush carries FRR's own sequence and body, so the checksum is equal and
// the MaxAge comparison makes it the more recent instance; FRR then removes it
// through ospf_lsa_maxage and ospf_maxage_lsa_remover.
//
// FRR prints the "OSPF Router with ID" heading whether or not it holds an
// AS-external-LSA, which is the proof each database absence ran.
var ospfSelfLSAFlushOperations = []operation{
	// Step 1. FRR holds Ze's default at 0x80000003 or later.
	{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	{kind: opWaitContains, peer: peerFRR, command: ospfSelfFlushFRRDefaultLSA, contains: []string{ospfSelfFlushZeAdvertises, ospfSelfFlushMetricBoot}, timeout: 60 * time.Second},
	{kind: opExec, peer: "ze", command: []string{"sh", "-c", "cp " + zeMountedReloadConfig + " " + zeRunningConfig}},
	{kind: opSignal, peer: "ze", argument: signalHUP},
	{kind: opWaitContains, peer: peerFRR, command: ospfSelfFlushFRRDefaultLSA, contains: []string{ospfSelfFlushZeAdvertises, ospfSelfFlushMetricReload}, timeout: 60 * time.Second},
	{kind: opExec, peer: "ze", command: []string{"sh", "-c", "cp " + zeMountedConfig + " " + zeRunningConfig}},
	{kind: opSignal, peer: "ze", argument: signalHUP},
	{kind: opWaitContains, peer: peerFRR, command: ospfSelfFlushFRRDefaultLSA, contains: []string{ospfSelfFlushZeAdvertises, ospfSelfFlushMetricBoot}, timeout: 60 * time.Second},
	{kind: opWaitContains, peer: peerFRR, command: ospfSelfFlushFRRRoutes, contains: []string{ospfSelfFlushDefaultPrefix}, timeout: 60 * time.Second},
	// Step 2. FRR is cut off and keeps Ze's LSA.
	{kind: opExec, peer: peerFRR, command: []string{"ip", ipObjectLink, ipActionSet, containerInterface, linkDown}},
	{kind: opWaitAbsent, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, absent: []string{ospfStateFull}, proof: []string{ospfNeighborHeading}, timeout: 60 * time.Second},
	// Step 3. Ze restarts from ze.conf and originates the default at 0x80000001.
	{kind: opStop, peer: "ze", timeout: 30 * time.Second},
	{kind: opStart, peer: "ze"},
	{kind: opWaitContains, peer: "ze", command: ospfSelfFlushZeExternals, contains: []string{ospfSelfFlushZeRouter, ospfSelfFlushZeInitialSequence}, timeout: 90 * time.Second},
	{kind: opRequireContains, peer: peerFRR, command: ospfSelfFlushFRRDefaultLSA, contains: []string{ospfSelfFlushZeAdvertises, ospfSelfFlushMetricBoot}},
	// Step 4. Ze withdraws the default, and its own flushed copy leaves its LSDB.
	{kind: opExec, peer: "ze", command: []string{"sh", "-c", "cp " + zeMountedStepReloadConfig(ospfSelfFlushWithdrawConfig) + " " + zeRunningConfig}},
	{kind: opSignal, peer: "ze", argument: signalHUP},
	{kind: opWaitAbsent, peer: "ze", command: ospfSelfFlushZeExternals, absent: []string{ospfSelfFlushZeRouter}, proof: []string{ospfSelfFlushZeExternalsKey}, timeout: 30 * time.Second},
	// Step 5. FRR returns and hands Ze the instance it still holds in the exchange.
	{kind: opExec, peer: peerFRR, command: []string{"ip", ipObjectLink, ipActionSet, containerInterface, linkUp}},
	{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	// The verdict. FRR's maxage remover runs on a timer, so the LSDB absence gets
	// two minutes; an instance nobody flushes stays for the rest of its hour.
	{kind: opWaitAbsent, peer: peerFRR, command: ospfSelfFlushFRRDefaultLSA, absent: []string{ospfSelfFlushZeAdvertises}, proof: []string{ospfSelfFlushFRRHeading}, timeout: 120 * time.Second},
	{kind: opWaitAbsent, peer: peerFRR, command: ospfSelfFlushFRRRoutes, absent: []string{ospfSelfFlushDefaultPrefix}, proof: []string{ospfSelfFlushFRRRouteJSONClose}, timeout: 30 * time.Second},
	// A refresh or a late re-origination would bring it back; it stays gone.
	{kind: opExec, peer: peerFRR, command: []string{cmdSleep, "15"}},
	{kind: opRequireAbsent, peer: peerFRR, command: ospfSelfFlushFRRDefaultLSA, absent: []string{ospfSelfFlushZeAdvertises}, proof: []string{ospfSelfFlushFRRHeading}},
	{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}},
}

const (
	// ospfSelfFlushWithdrawConfig is the scenario's reload that drops default-information.
	ospfSelfFlushWithdrawConfig = "ze-reload-withdraw.conf"
	// ospfSelfFlushZeAdvertises ties an FRR LSDB entry to Ze, the only router
	// in the lab that originates a default.
	ospfSelfFlushZeAdvertises = "Advertising Router: " + zeLabAddress
	ospfSelfFlushFRRHeading   = "OSPF Router with ID"
	// ospfSelfFlushMetricBoot is the metric of ze.conf, the config Ze restarts
	// from; ospfSelfFlushMetricReload is ze-reload.conf's, which forces the extra
	// sequence number.
	ospfSelfFlushMetricBoot   = "Metric: 4711"
	ospfSelfFlushMetricReload = "Metric: 4242"
	// FRR's OSPF route table holds only Ze's default, so once the default is
	// gone the text form prints nothing at all, and an empty answer is never
	// read as an absence. The JSON form prints "{}" for the empty table, so the
	// closing brace proves the query answered, and the default is its quoted
	// prefix key.
	ospfSelfFlushFRRRouteJSONClose = "}"
	ospfSelfFlushDefaultPrefix     = `"0.0.0.0/0"`
	ospfSelfFlushZeRouter          = `"advertising-router": "` + zeLabAddress + `"`
	// Ze prints an LS sequence number as a signed 32-bit integer:
	// 0x80000001 is -2147483647.
	ospfSelfFlushZeInitialSequence = `"sequence": "-2147483647"`
	// ospfSelfFlushZeExternalsKey is the key of the AS-external-LSAs in the answer to
	// ospfSelfFlushZeExternals. Ze prints it over an empty list too, so it proves that the
	// query answered.
	ospfSelfFlushZeExternalsKey = `"as-external"`
)

var (
	ospfSelfFlushZeExternals   = zeCommand("show ospf database | limit type external")
	ospfSelfFlushFRRDefaultLSA = []string{cmdVtysh, "-c", "show ip ospf database external 0.0.0.0"}
	ospfSelfFlushFRRRoutes     = []string{cmdVtysh, "-c", "show ip route ospf json"}
)
