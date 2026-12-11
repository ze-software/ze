// Design: docs/architecture/testing/interop.md -- RFC evidence executed by the native lab action.
// Related: check_special.go -- registry that dispatches these scenario-specific checkers.
package bgp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/test/labconfig"
)

// RFC requirement: RFC7911-2-2 positive -- a BGP speaker that re-advertises a route
// generates its own Path Identifier and does not relay the received one. Asserted at
// FRR, a foreign daemon holding the RIB Ze filled, because the loss this requirement
// prevents happens at a RECEIVER: RFC 7911 Section 5 keys replacement on (prefix,
// Path Identifier), so two paths sharing one identifier collapse into one route, and
// nothing in Ze's own view of what it sent would show it.
func checkAddPathReadvertiseCollision(ctx context.Context, check *interoplab.CheckContext) error {
	const name = "bgp-addpath-readvertise-collision-frr"
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("ADD-PATH collision scenario has no selected IPv4 network"))
	}
	zeAddress := networkHostAddress(check.Network, 2)
	sessions := []operation{
		{kind: opFRRSession, argument: zeAddress},
		{kind: opGoBGPSession, argument: zeAddress},
	}
	for index := range sessions {
		if err := runOperation(ctx, check.Network, check.Lab, &sessions[index]); err != nil {
			return fail(index+1, err)
		}
	}

	// Assertion 3. Without ADD-PATH on the ze to FRR session, FRR keeps one path for
	// a reason that has nothing to do with the Path Identifier, and every assertion
	// below reads a table whose shape the capability decided.
	neighbor, err := check.Lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", "show bgp neighbor " + zeAddress + " json"}, nil)
	if err != nil {
		return fail(3, err)
	}
	if !addPathReceiveNegotiated(neighbor) {
		return fail(3, errors.New("FRR did not negotiate ADD-PATH receive with ze"))
	}

	// Assertion 4. BIRD announces the same prefix when its session comes up, so
	// injecting GoBGP's path here makes the two paths reach FRR by different rails:
	// BIRD's through the peer-up replay, GoBGP's through the live forward.
	if _, err := check.Lab.Exec(ctx, peerGoBGP, []string{
		cmdGoBGP, gobgpGlobal, gobgpRIB, gobgpAdd, peerPrefixFirst, "-a", gobgpFamilyIPv4,
		gobgpNextHop, networkHostAddress(check.Network, 5),
	}, nil); err != nil {
		return fail(4, err)
	}
	live, err := waitAddPathState(ctx, check.Lab)
	if err != nil {
		return fail(5, err)
	}

	// Assertions 6 to 9. The identifier belongs to the path, not to the delivery, so
	// the replay after a reset must repeat it. FRR's lifetime established count
	// detects the new session even when ze reconnects before the next poll.
	before, err := queryFRRSessionGeneration(ctx, check.Lab, zeAddress)
	if err != nil {
		return fail(6, err)
	}
	if _, err := check.Lab.Exec(ctx, peerFRR, []string{cmdVtysh, "-c", "clear bgp " + zeAddress}, nil); err != nil {
		return fail(7, err)
	}
	if err := waitFRRNewSession(ctx, check.Lab, zeAddress, before); err != nil {
		return fail(8, err)
	}
	replayed, err := waitAddPathState(ctx, check.Lab)
	if err != nil {
		return fail(9, err)
	}
	if !samePathIdentifiers(live, replayed) {
		return fail(10, fmt.Errorf("replayed Path Identifiers differ from live identifiers: live=%v replayed=%v", live, replayed))
	}
	for index := range sessions {
		if err := runOperation(ctx, check.Network, check.Lab, &sessions[index]); err != nil {
			return fail(index+11, err)
		}
	}
	return nil
}

// RFC requirement: RFC4271-5.1.5-2 positive -- "A BGP speaker MUST NOT include
// this attribute in UPDATE messages it sends to external peers, except in the
// case of BGP Confederations [RFC3065]." Ze has no confederation configuration
// surface, so the exception cannot apply to either session here.
func checkLocalPrefStrip(ctx context.Context, check *interoplab.CheckContext) error {
	const (
		name = "bgp-local-pref-strip-gobgp"
		// inject.msg announces these three, each carrying one attribute block:
		// ORIGIN, AS_PATH [65004], NEXT_HOP 172.30.0.9 and LOCAL_PREF 200. The
		// first two travel the initial burst and the third follows the End-of-RIB,
		// so at least one of them reaches both destinations after the End-of-RIB,
		// through bgp-rib's live export to sessions already Established, the path
		// this scenario exists to measure.
		relayedFirst  = "10.54.0.0/24"
		relayedSecond = "10.54.1.0/24"
		relayedThird  = "10.54.2.0/24"
		// The injected AS_PATH, read back at GoBGP as proof that the route it holds
		// is the injected one ze relayed, not a route from some other source.
		sourceAS = "65004"
		// The NEXT_HOP GoBGP must hold: Ze's own address. The injector's UPDATEs
		// carry 172.30.0.9, but bgp-rib exports with next-hop auto, which
		// intentUsesSelf (reactor/peer_forward_facts.go) resolves to self toward
		// an eBGP peer that is not a route-server client, as RFC 4271 Section
		// 5.1.3 permits.
		relayedNextHop = zeLabAddress
	)
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}

	// Assertion 1. The injected NEXT_HOP is raw hex in inject.msg (AC1E0009), and
	// renderScenario rewrites text rather than hex, so those octets name the
	// injector on the base network alone. On any other selected network the
	// injected routes carry a next hop belonging to nobody, which Ze's connected {}
	// cannot resolve for selection, and every assertion below would read a
	// renumbered lab as an egress defect.
	// Say which it is. The zero Network is not the base network either, so this one
	// guard also covers it, and every address below is a constant BECAUSE it holds.
	baseNetwork := netip.MustParseAddr(baseIPv4Prefix + "0")
	if check.Network.IPv4.Addr() != baseNetwork {
		return fail(1, fmt.Errorf("scenario runs on network %s, and the injected NEXT_HOP octets name a peer only on %s", check.Network.IPv4, baseNetwork))
	}

	// Assertions 2 and 3. Both destination sessions, read from the two daemons
	// themselves. GoBGP's original connection carries the wire assertion.
	// FRR also must accept the stripped UPDATE without a NOTIFICATION and
	// install the route.
	sessions := []operation{
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opGoBGPSession, argument: baseIPv4Prefix + "10"},
	}
	for index := range sessions {
		if err := runOperation(ctx, check.Network, check.Lab, &sessions[index]); err != nil {
			return fail(index+2, err)
		}
	}

	// Assertion 16, numbered after the fifteen it precedes so their numbers
	// stay those earlier failure reports cite. Release the injector only now.
	// bgp-rib's selected-route export refuses a destination Ze does not hold
	// Established (selectedDestination, reactor/reactor_api_selected.go), so a
	// burst sent before both sessions are up reaches GoBGP, if at all, through
	// bgp-rib's peer-up replay rather than the live export under test.
	if err := releaseLocalPrefInjector(ctx, check.Lab, localPrefReleaseTimeout); err != nil {
		return fail(16, err)
	}

	// Assertions 4 to 9. Every prefix at both destinations. This is what stops the
	// absence assertions from being vacuous: "GoBGP carries no LOCAL_PREF" is
	// satisfied just as well by "GoBGP carries nothing at all".
	relayed := []string{relayedFirst, relayedSecond, relayedThird}
	arrivals := make([]operation, 0, 2*len(relayed))
	for _, prefix := range relayed {
		arrivals = append(arrivals,
			operation{kind: opFRRRoute, argument: prefix, timeout: 120 * time.Second},
			operation{kind: opGoBGPRoute, argument: prefix, timeout: 120 * time.Second},
		)
	}
	for index := range arrivals {
		if err := runOperation(ctx, check.Network, check.Lab, &arrivals[index]); err != nil {
			return fail(index+4, err)
		}
	}

	// Assertions 10 to 12 retain GoBGP's source-block controls, one per prefix.
	// Neither daemon's RIB proves wire absence: RFC 4271 Section 5.1.5 requires
	// an externally received LOCAL_PREF to be ignored. GoBGP v4.11.0's
	// internal/pkg/table/table_manager.go ProcessMessage removes it before
	// storage for external non-RouteServerClient peers, including this peer.
	// Assertion 13 instead checks the complete declared original-connection
	// interval through all three subjects and the later FIFO fence, plus the
	// reverse KEEPALIVE barrier. Later session traffic is outside that interval.
	for index, prefix := range relayed {
		route, err := check.Lab.Query(ctx, peerGoBGP, []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4, prefix}, nil)
		if err != nil {
			return fail(index+10, err)
		}
		if err := requireGoBGPSourceBlock(route, prefix, sourceAS, relayedNextHop); err != nil {
			return fail(index+10, err)
		}
	}
	if err := waitLocalPrefWire(ctx, check.Lab); err != nil {
		return fail(13, err)
	}

	// Assertions 14 and 15. Both sessions survived. Withholding an attribute is a
	// decision about egress, and a peer that answered the relay with a NOTIFICATION
	// would hold no route to read an attribute off.
	for index := range sessions {
		if err := runOperation(ctx, check.Network, check.Lab, &sessions[index]); err != nil {
			return fail(index+14, err)
		}
	}
	return nil
}

// localPrefRelease is the file bgp-local-pref-strip-gobgp/inject.msg names in
// its option=await-file. The injector sends nothing until it exists, and
// releaseLocalPrefInjector is its only writer.
const localPrefRelease = "/tmp/local-pref-strip-destinations-established"

// localPrefReleaseTimeout bounds each wait for Ze to hold one destination
// Established after that destination's daemon reports its session.
const localPrefReleaseTimeout = 60 * time.Second

// releaseLocalPrefInjector writes localPrefRelease in the injector's container
// once Ze holds both destination peers Established: FRR at .3 and the
// GoBGP-facing relay at .10. The daemons' own Established, which the caller
// has already read, is not enough: Peer.runOnce publishes the forwarding facts
// the egress pipeline reads before it publishes PeerStateEstablished, and
// bgp-rib's selected-route export refuses a destination short of it, so Ze's
// peer state is the barrier the export obeys (waitZePeerState). Nothing is
// written when either wait fails, and the injector's own bound then fails it.
func releaseLocalPrefInjector(ctx context.Context, lab interoplab.CheckerLab, timeout time.Duration) error {
	for _, destination := range []string{baseIPv4Prefix + "3", baseIPv4Prefix + "10"} {
		if err := waitZePeerState(ctx, lab, destination, timeout); err != nil {
			return fmt.Errorf("ze never held destination %s Established, so the injector stays held: %w", destination, err)
		}
	}
	result, err := lab.Exec(ctx, peerInject, []string{"sh", "-c", ": > " + localPrefRelease}, nil)
	if err != nil {
		return fmt.Errorf("write the injector release %s: %w", localPrefRelease, err)
	}
	if result.ExitCode != 0 {
		return fmt.Errorf("write the injector release %s exited %d, stderr %q", localPrefRelease, result.ExitCode, result.Stderr)
	}
	return nil
}

// RFC requirement: RFC4271-5.1.4-1 positive -- "The MULTI_EXIT_DISC attribute
// received from a neighboring AS MUST NOT be propagated to other neighboring
// ASes" (Section 5.1.4). AS 65004's metric reaches neither AS 65002 nor AS
// 65003.
// RFC requirement: RFC4271-5.1.4-1 negative -- the MUST NOT covers a RECEIVED
// value and nothing else. Ze's own metric of 42 arrives at AS 65003 intact,
// judged by that daemon's RIB.
func checkMEDAcrossAS(ctx context.Context, check *interoplab.CheckContext) error {
	const (
		name = "bgp-med-across-as-gobgp"
		// inject.msg announces these three from AS 65004, each carrying ORIGIN,
		// AS_PATH [65004], NEXT_HOP 172.30.0.9 and MULTI_EXIT_DISC 100. Their metric
		// is the one Section 5.1.4 stops at ze.
		relayedFirst  = "10.60.0.0/24"
		relayedSecond = "10.60.1.0/24"
		relayedThird  = "10.60.2.0/24"
		// The route ze ORIGINATES itself, through the announce rail rather than the
		// forward transform (announcementPlan, helper.go). Its metric is ze's own,
		// so Section 5.1.4 says nothing about it and it must arrive intact.
		originated = "10.60.9.0/24"
		// The metric ze sets on that route. 42 rather than 0 or 100: GoBGP's own
		// rendering shows an absent metric by omitting the item, and the injected
		// value is 100, so 42 can have come from nowhere but ze's own announce.
		originatedMetric = "42"
		// The injected AS_PATH, and ze's own AS, each read back at GoBGP as proof
		// that the route it holds came from the source this assertion names.
		sourceAS = "65004"
		zeAS     = "65001"
		// The injector, and the NEXT_HOP its UPDATEs carry.
		injectorAddress = baseIPv4Prefix + "9"
	)
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}

	// Assertion 1. The injected NEXT_HOP is raw hex in inject.msg (AC1E0009) and
	// renderScenario rewrites text rather than hex, so those octets name the
	// injector on the base network alone. The announce rail's next hop is a
	// constant too (announcementPlan, helper.go). On any other selected network
	// both peers refuse the relayed routes as unreachable, and every assertion
	// below would read a renumbered lab as an egress defect. Say which it is. The
	// zero Network is not the base network either, so this one guard also covers
	// it, and every address below is a constant BECAUSE it holds.
	baseNetwork := netip.MustParseAddr(baseIPv4Prefix + "0")
	if check.Network.IPv4.Addr() != baseNetwork {
		return fail(1, fmt.Errorf("scenario runs on network %s, and the injected NEXT_HOP octets name a peer only on %s", check.Network.IPv4, baseNetwork))
	}

	// Assertions 2 and 3. Both destination sessions. GoBGP carries every attribute
	// assertion below, and FRR carries the other half of the job: a conforming peer
	// accepts both UPDATEs, sends no NOTIFICATION, and installs the routes.
	sessions := []operation{
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opGoBGPSession, argument: zeLabAddress},
	}
	for index := range sessions {
		if err := runOperation(ctx, check.Network, check.Lab, &sessions[index]); err != nil {
			return fail(index+2, err)
		}
	}

	// Assertions 4 to 11. Every prefix at both destinations, the originated route
	// included. This is what stops the absence assertions from being vacuous:
	// "GoBGP carries no MED" is satisfied just as well by "GoBGP carries nothing".
	relayed := []string{relayedFirst, relayedSecond, relayedThird}
	arrivals := make([]operation, 0, 2*(len(relayed)+1))
	for _, prefix := range append(append([]string(nil), relayed...), originated) {
		arrivals = append(arrivals,
			operation{kind: opFRRRoute, argument: prefix, timeout: 120 * time.Second},
			operation{kind: opGoBGPRoute, argument: prefix, timeout: 120 * time.Second},
		)
	}
	for index := range arrivals {
		if err := runOperation(ctx, check.Network, check.Lab, &arrivals[index]); err != nil {
			return fail(index+4, err)
		}
	}

	// Assertions 12 to 14. The prohibition, read from the daemon that keeps the
	// RECEIVED attribute list on the path and prints it. AS 65004's metric reaches
	// neither AS 65002 nor AS 65003, and the injected AS and next hop on the same
	// line say the route GoBGP holds is the relayed one.
	for index, prefix := range relayed {
		route, err := check.Lab.Query(ctx, peerGoBGP, []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4, prefix}, nil)
		if err != nil {
			return fail(index+12, err)
		}
		if err := requireGoBGPSourceBlock(route, prefix, sourceAS, injectorAddress); err != nil {
			return fail(index+12, err)
		}
		if err := requireGoBGPAttributeAbsent(route, prefix, gobgpMEDAttribute); err != nil {
			return fail(index+12, err)
		}
	}

	// Assertion 15. The permission, and the half a blanket strip of attribute 4
	// fails. The MUST NOT covers a RECEIVED value and nothing else, so ze's own
	// metric of 42 arrives at AS 65003 intact. Without this polarity a daemon that
	// deleted attribute 4 from every external session would satisfy every assertion
	// above and break MULTI_EXIT_DISC as a feature.
	route, err := check.Lab.Query(ctx, peerGoBGP, []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4, originated}, nil)
	if err != nil {
		return fail(15, err)
	}
	if err := requireGoBGPSourceBlock(route, originated, zeAS, zeLabAddress); err != nil {
		return fail(15, err)
	}
	if err := requireGoBGPAttributeValue(route, originated, gobgpMEDAttribute, originatedMetric); err != nil {
		return fail(15, err)
	}

	// Assertions 16 and 17. Both sessions survived. Withholding an attribute is a
	// decision about egress, and a peer that answered the relay with a NOTIFICATION
	// would hold no route to read an attribute off.
	for index := range sessions {
		if err := runOperation(ctx, check.Network, check.Lab, &sessions[index]); err != nil {
			return fail(index+16, err)
		}
	}
	return nil
}

// RFC requirement: RFC4271-5.1.4-4 positive -- "A BGP speaker MUST implement a
// mechanism (based on local configuration) that allows the MULTI_EXIT_DISC
// attribute to be removed from a route." The configured prefix reaches GoBGP
// carrying the injected AS_PATH and NEXT_HOP but no MED.
// RFC requirement: RFC4271-5.1.4-4 negative -- the mechanism is what an operator
// selects, not an unconditional strip. The control prefix from the same peer,
// outside the configured match, reaches GoBGP with MED 100 intact.
func checkMEDRemovalConfiguration(ctx context.Context, check *interoplab.CheckContext) error {
	const (
		name = "bgp-med-remove-configured-gobgp"
		// frr.conf redistributes two static routes, both with `set metric 100`.
		// MED_ROUTES also puts community 65005:1 on the first one, which is the
		// condition the DROP-MED import policy matches, so only that route loses
		// its metric.
		removedPrefix = "10.61.0.0/24"
		// The in-run positive control. Same session, same route-server rail, same
		// policy chain, outside the match container, so it keeps what FRR set.
		controlPrefix = "10.61.1.0/24"
		// What FRR puts on the wire for both. 100 rather than 0: GoBGP renders an
		// absent metric by omitting the item, so a check for 0 could not tell a
		// removed attribute from one carrying the value zero.
		sourceMetric = "100"
		// FRR's AS, read back at GoBGP as proof that the route it holds is the
		// relayed one. ze is a route server here, so it leaves the path alone.
		sourceAS = "65005"
	)
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}

	// Assertion 1. networkHostAddress reads the selected network's octets, and it
	// panics on the zero Addr rather than answering.
	//
	// No base-network guard is owed here, unlike the two scenarios above. FRR is the
	// source, its address and ze's are both derived from the selected network, and
	// the prefixes are announced ones rather than lab addresses. The scenario
	// directory does carry an inject.msg with a raw-hex NEXT_HOP, but ze.conf
	// declares no peer at 172.30.0.9, so nothing ze relays comes from it.
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("configured MED removal scenario has no selected IPv4 network"))
	}
	zeAddress := networkHostAddress(check.Network, 2)
	sourceAddress := networkHostAddress(check.Network, 3)

	// Assertions 2 and 3. Both sessions, read from the two daemons themselves. The
	// source session must be up for the routes to exist at all, and the destination
	// session is what every assertion below reads.
	sessions := []operation{
		{kind: opFRRSession, argument: zeAddress},
		{kind: opGoBGPSession, argument: zeAddress},
	}
	for index := range sessions {
		if err := runOperation(ctx, check.Network, check.Lab, &sessions[index]); err != nil {
			return fail(index+2, err)
		}
	}

	// Assertions 4 and 5. Both prefixes at the destination, which is what stops the
	// removal assertion from being vacuous: "GoBGP carries no MED" is satisfied just
	// as well by "GoBGP carries nothing at all".
	arrivals := []operation{
		{kind: opGoBGPRoute, argument: removedPrefix, timeout: 120 * time.Second},
		{kind: opGoBGPRoute, argument: controlPrefix, timeout: 120 * time.Second},
	}
	for index := range arrivals {
		if err := runOperation(ctx, check.Network, check.Lab, &arrivals[index]); err != nil {
			return fail(index+4, err)
		}
	}

	// Assertion 6. The mechanism ran on the route the operator's policy named. The
	// destination is INTERNAL to ze, and ze's automatic Section 5.1.4 strip fires
	// toward a different neighboring AS alone (medPropagationAllowedTo,
	// reactor/forward_med.go), so nothing removes attribute 4 on this session
	// unless an operator asked for it. That is what makes the absence mean the
	// configured mechanism rather than the automatic rule.
	removed, err := check.Lab.Query(ctx, peerGoBGP, []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4, removedPrefix}, nil)
	if err != nil {
		return fail(6, err)
	}
	if err := requireGoBGPSourceBlock(removed, removedPrefix, sourceAS, sourceAddress); err != nil {
		return fail(6, err)
	}
	if err := requireGoBGPAttributeAbsent(removed, removedPrefix, gobgpMEDAttribute); err != nil {
		return fail(6, err)
	}

	// Assertion 7. The mechanism is what an operator selects and never a default.
	// This route travels the same session, the same rail and the same policy chain,
	// and it keeps the metric FRR set. Without this polarity an unconditional strip
	// would satisfy assertion 6 and pass as the configured removal.
	control, err := check.Lab.Query(ctx, peerGoBGP, []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4, controlPrefix}, nil)
	if err != nil {
		return fail(7, err)
	}
	if err := requireGoBGPSourceBlock(control, controlPrefix, sourceAS, sourceAddress); err != nil {
		return fail(7, err)
	}
	if err := requireGoBGPAttributeValue(control, controlPrefix, gobgpMEDAttribute, sourceMetric); err != nil {
		return fail(7, err)
	}

	// Assertions 8 and 9. Both sessions survived. Removing an attribute is a
	// decision on the import chain, and a peer that answered the relay with a
	// NOTIFICATION would hold no route to read an attribute off.
	for index := range sessions {
		if err := runOperation(ctx, check.Network, check.Lab, &sessions[index]); err != nil {
			return fail(index+8, err)
		}
	}
	return nil
}

// RFC requirement: RFC4271-5.1.2-3 positive -- an independent conforming receiver (FRR 10.3.1) reports AS_PATH "65001 65004" on a route ze relays to it as an ordinary external peer, so the local AS is prepended when a route IS advertised.
// RFC requirement: RFC4271-5.1.2-3 negative -- the same receiver accepts ze's withdrawal of that route with no attribute error, because the clause's condition ("advertises the route") is not met and no AS_PATH is created. RFC 4271 Section 6.3 makes the opposite a Missing Well-known Attribute error.
func checkRelayWithdrawalShape(ctx context.Context, check *interoplab.CheckContext) error {
	const (
		name   = "bgp-relay-withdraw-shape-frr"
		prefix = injectPrefixFirst
	)
	// ze.conf gives ze AS 65001 and the injector AS 65004, and neither peer is
	// an RS client, so zeInjectorASPath places Ze ahead of the injector.
	// FRR's enforce-first-as independently rejects a lost prepend.
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("relay withdrawal scenario has no selected IPv4 network"))
	}
	// FRR names the peer that sent an UPDATE at the head of every decode line, so
	// the two log assertions below read ze's address on the scenario's own network.
	zeAddress := networkHostAddress(check.Network, 2)

	// Assertions 1 and 2. The session, then the relayed advertisement. The prefix
	// is read back out of the operation that waited for it, so the wait and the
	// AS_PATH assertion can never name two routes. Each number is written out,
	// so a discrimination record can cite it (interopCitationState).
	session := operation{kind: opFRRSession, argument: zeAddress}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(1, err)
	}
	announced := operation{kind: opFRRRoute, argument: prefix, timeout: 60 * time.Second}
	if err := runOperation(ctx, check.Network, check.Lab, &announced); err != nil {
		return fail(2, err)
	}

	// Assertion 3. RFC 4271 Section 5.1.2 b) conditions the prepend on advertising
	// the route, and this is the half where the condition HOLDS. An independent
	// receiver decodes the path ze built.
	route, err := queryFRRIPv4Route(ctx, check.Lab, announced.argument)
	if err != nil {
		return fail(3, err)
	}
	if err := requireFRRASPath(route, zeInjectorASPath); err != nil {
		return fail(3, err)
	}

	// Assertion 4. The injector withdraws the prefix two KEEPALIVEs after it
	// announces it (inject.msg, BARRIER 2), so assertion 3 has already had its
	// window. FRR dropping the route is the barrier the log assertions below read.
	withdrawn := operation{kind: opFRRRouteAbsent, argument: prefix, timeout: 90 * time.Second}
	if err := runOperation(ctx, check.Network, check.Lab, &withdrawn); err != nil {
		return fail(4, err)
	}

	// Assertion 5. FRR's own decode of the withdrawal. A routing table cannot tell
	// "FRR parsed the withdrawal" from "FRR refused the UPDATE and withdrew the
	// route as the RFC 7606 treat-as-withdraw fallback", because both remove the
	// prefix. FRR writes each line as it parses, so the read is polled rather than
	// raced.
	frrLog, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     20 * time.Second,
		Interval:    time.Second,
		Description: "FRR decode of the relayed withdrawal",
	}, func(probeCtx context.Context) (string, error) {
		return check.Lab.Query(probeCtx, peerFRR, []string{cmdCat, frrLogPath}, nil)
	}, func(text string) bool {
		return frrDecodedWithdrawal(text, zeAddress, withdrawn.argument)
	})
	if err != nil {
		return fail(5, err)
	}

	// Assertion 6. The negative half of the tag: the clause's condition is not met,
	// no AS_PATH is created, and the receiver states no verdict against the
	// attributes. A lone AS_PATH on a withdraw-only UPDATE leaves a well-known set
	// that is incomplete by construction, which RFC 4271 Section 6.3 makes a
	// Missing Well-known Attribute error.
	if err := requireNoAttributeError(frrLog, zeAddress, withdrawn.argument); err != nil {
		return fail(6, err)
	}

	// Assertion 7. The session survived the withdrawal. RFC 7606 Section 5.2 lets a
	// receiver answer an UPDATE that carries attributes but encodes no reachable
	// NLRI with a session reset, so acceptance is only proven on a live session.
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(7, err)
	}
	return nil
}

// RFC requirement: RFC2545-3-2 positive -- an independent conforming receiver (FRR
// 10.3.1) decodes a Length of Next Hop Network Address octet of 32 on the on-link
// route, reporting one global-scope and one link-local-scope next hop, and an octet
// of 16 on the off-link route, reporting the global-scope entry alone. The two
// routes cross the same IPv6 session; their prefixes and global next hops differ.
// RFC requirement: RFC2545-3-3 positive -- the link-local address IS included when
// the speaker shares a common subnet with BOTH the entity named by the global next
// hop and the peer the route is advertised to. Ze's global next hop and FRR's
// session address lie on the selected lab /64. FRR reports Ze's topology-owned
// link-local address as the second next hop for 2001:db8:5601::/48 and installs
// the route via it, so the receiver both parsed and used the second address.
// RFC requirement: RFC2545-3-3 negative -- the link-local address is NOT included
// when the speaker shares no subnet with the entity named by the global next hop,
// even though the peer half of the condition holds and the same `link-local` leaf
// is configured. FRR reports 2001:db8:ffff::1 as the sole next hop of
// 2001:db8:5602::/48, with no link-local-scope entry. A leaf that decided inclusion
// by itself would put Ze's link-local on this route too, and this assertion
// fails when it does.
func checkRFC2545NextHops(ctx context.Context, check *interoplab.CheckContext) error {
	const (
		name           = "bgp-rfc2545-linklocal-nexthop-frr"
		onLinkPrefix   = "2001:db8:5601::/48"
		offLinkPrefix  = "2001:db8:5602::/48"
		offLinkNextHop = "2001:db8:ffff::1"
	)
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("RFC 2545 scenario has no selected IPv4 network"))
	}
	if !check.Network.IPv6.IsValid() {
		return fail(1, errors.New("RFC 2545 scenario has no selected IPv6 network"))
	}
	// Every assertion below reads its prefix back out of the operation that waited
	// for the route, so the wait and the assertion can never name two routes.
	session := operation{kind: opFRRSession, argument: networkHostAddress6(check.Network, 2)}
	onLinkRoute := operation{kind: opFRRRoute, argument: onLinkPrefix, family: frrFamilyIPv6Unicast, timeout: 60 * time.Second}
	offLinkRoute := operation{kind: opFRRRoute, argument: offLinkPrefix, family: frrFamilyIPv6Unicast, timeout: 60 * time.Second}
	for index, step := range []*operation{&session, &onLinkRoute, &offLinkRoute} {
		if err := runOperation(ctx, check.Network, check.Lab, step); err != nil {
			return fail(index+1, err)
		}
	}

	// Assertion 4. ze.conf names fd00:1e:0::2 as the on-link global next hop, which
	// the harness rewrites onto the selected IPv6 network: host 2 on that /64.
	expectedGlobal := check.Network.IPv6.Masked().Addr().Next().Next()
	// The renderer and startup provisioner use this same topology-owned address.
	// Both assertions therefore require the next hop owned by Ze's eth0.
	linkLocal := labconfig.LinkLocalAt(check.Network.IPv6, zeHostNumber)
	onLink, err := queryFRRNextHops(ctx, check.Lab, onLinkRoute.argument)
	if err != nil {
		return fail(4, err)
	}
	if err := requireNextHopShape(onLink, expectedGlobal, linkLocal); err != nil {
		return fail(4, fmt.Errorf("on-link route: %w", err))
	}

	// Assertion 5. FRR forwards through the link-local address, so the second next
	// hop was not merely parsed but used. Without this half the RFC2545-3-3 positive
	// tag claims an installation that nothing reads.
	routes, err := check.Lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", "show ipv6 route bgp json"}, nil)
	if err != nil {
		return fail(5, err)
	}
	if err := requireRouteInstalledVia(routes, onLinkRoute.argument, linkLocal.String(), "bgp"); err != nil {
		return fail(5, err)
	}

	// Assertion 6. The same session, the same `link-local` leaf, and a global next
	// hop on no locally connected prefix: the link-local address is absent.
	offLink, err := queryFRRNextHops(ctx, check.Lab, offLinkRoute.argument)
	if err != nil {
		return fail(6, err)
	}
	if err := requireNextHopShape(offLink, netip.MustParseAddr(offLinkNextHop), netip.Addr{}); err != nil {
		return fail(6, fmt.Errorf("off-link route: %w", err))
	}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(7, err)
	}
	return nil
}

// RFC requirement: RFC4659-3.2.1.1-3 positive -- an independent receiver (BIRD 2.15.1) holds the VPN-IPv6 route 2001:db8:4659::/48, whose global next hop is Ze's own address on the lab /64 BIRD's session address shares, with exactly two next-hop addresses, Ze's global then Ze's topology-owned link-local, so Ze sent the 48-octet Next Hop field; BIRD refuses that field when either of its two RDs is non-zero, so holding the route also shows both RDs zero.
// RFC requirement: RFC4659-3.2.1.1-3 negative -- on the same sessions with the same `link-local` leaf, the VPN-IPv6 route 2001:db8:465a::/48 whose global 2001:db8:ffff::1 is no address of Ze's (a third party's, whose link-local Ze does not learn) reaches both BIRD and FRR with that global as its sole next hop and no link-local entry.
//
// FRR keeps the VPN-IPv4 half and the off-link route. It cannot carry the
// positive: FRR 10.3.1 prints the link-local of an IPv6 next hop only for a
// 32-octet field (bgpd/bgp_route.c), so its answer for the on-link route is the
// global alone whether Ze sent 24 octets or 48. BIRD prints both addresses of a
// 48-octet VPN field (proto/bgp/packets.c, bgp_decode_next_hop_vpn).
func checkVPNFRR(ctx context.Context, check *interoplab.CheckContext) error {
	const (
		// The scenario literal, which the conformance recorder reads to pick the
		// scenario a break of this checker runs (rfc-conformance-gates.md).
		name           = "bgp-vpn-frr"
		rd             = "65001:100"
		onLinkPrefix   = "2001:db8:4659::/48"
		offLinkPrefix  = "2001:db8:465a::/48"
		offLinkNextHop = "2001:db8:ffff::1"
		birdProtocol   = "ze_vpn6"
		birdShowVPN6   = "show route table vpntab6 all"
	)
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}
	// Assertions 1 to 5. The VPN-IPv4 half of the scenario: the session, both
	// VPN-IPv4 routes, the negotiated ipv4Vpn capability, and the session still
	// up after them.
	vpnIPv4 := []operation{
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: peerPrefixFirst, family: frrFamilyIPv4VPN},
		{kind: opFRRRoute, argument: peerPrefixSecond, family: frrFamilyIPv4VPN},
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowZeNeighborJSON}, contains: []string{"ipv4Vpn", frrCapabilityNegotiated}},
	}
	for index := range vpnIPv4 {
		if err := runOperation(ctx, check.Network, check.Lab, &vpnIPv4[index]); err != nil {
			return fail(index+1, err)
		}
	}
	if !check.Network.IPv6.IsValid() {
		return fail(6, errors.New("bgp-vpn-frr has no selected IPv6 network"))
	}
	offLinkGlobal := netip.MustParseAddr(offLinkNextHop)

	// Assertion 6. The FRR IPv6 session.
	frrSession := operation{kind: opFRRSession, argument: networkHostAddress6(check.Network, 2)}
	if err := runOperation(ctx, check.Network, check.Lab, &frrSession); err != nil {
		return fail(6, err)
	}

	// Assertion 7. FRR decodes the off-link route with its global alone.
	frrOffLink, err := untilDecoded(ctx, func() ([]nextHop, error) {
		output, err := check.Lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", "show bgp ipv6 vpn rd " + rd + " " + offLinkPrefix + " json"}, nil)
		if err != nil {
			return nil, err
		}
		return parseFRRVPNNextHops(output, rd)
	})
	if err != nil {
		return fail(7, fmt.Errorf("FRR %s: %w", offLinkPrefix, err))
	}
	if err := requireNextHopShape(frrOffLink, offLinkGlobal, netip.Addr{}); err != nil {
		return fail(7, fmt.Errorf("FRR off-link VPN-IPv6 route: %w", err))
	}

	// Assertion 8. The BIRD IPv6 session.
	birdSession := operation{kind: opBIRDSession, argument: birdProtocol}
	if err := runOperation(ctx, check.Network, check.Lab, &birdSession); err != nil {
		return fail(8, err)
	}
	birdNextHops := func(prefix string) ([]netip.Addr, error) {
		return untilDecoded(ctx, func() ([]netip.Addr, error) {
			output, err := check.Lab.Query(ctx, peerBIRD, []string{cmdBirdc, birdShowVPN6}, nil)
			if err != nil {
				return nil, err
			}
			return birdVPNNextHops(output, rd, prefix)
		})
	}

	// Assertion 9. ze.conf names fd00:1e:0::2 as the on-link global next hop,
	// which the harness rewrites onto the selected IPv6 network: host 2 on that
	// /64. BIRD shows it, then the link-local the renderer and the startup
	// provisioner give Ze's eth0.
	onLink, err := birdNextHops(onLinkPrefix)
	if err != nil {
		return fail(9, err)
	}
	expectedGlobal := check.Network.IPv6.Masked().Addr().Next().Next()
	if err := requireBIRDNextHops(onLink, expectedGlobal, labconfig.LinkLocalAt(check.Network.IPv6, zeHostNumber)); err != nil {
		return fail(9, fmt.Errorf("on-link VPN-IPv6 route: %w", err))
	}

	// Assertion 10. The off-link route reaches BIRD with its global alone.
	offLink, err := birdNextHops(offLinkPrefix)
	if err != nil {
		return fail(10, err)
	}
	if err := requireBIRDNextHops(offLink, offLinkGlobal, netip.Addr{}); err != nil {
		return fail(10, fmt.Errorf("off-link VPN-IPv6 route: %w", err))
	}

	// Assertion 11. Both IPv6 sessions are still up after the routes.
	if err := runOperation(ctx, check.Network, check.Lab, &frrSession); err != nil {
		return fail(11, err)
	}
	if err := runOperation(ctx, check.Network, check.Lab, &birdSession); err != nil {
		return fail(11, err)
	}
	return nil
}

// untilDecoded retries read once a second until it decodes an answer, for at
// most 60 seconds, and returns the last error when it never does. A receiver
// installs a route some time after the session comes up, so the first read
// failing says nothing yet.
func untilDecoded[T any](ctx context.Context, read func() (T, error)) (T, error) {
	deadline := time.Now().Add(60 * time.Second)
	for {
		answer, err := read()
		if err == nil {
			return answer, nil
		}
		if time.Now().After(deadline) {
			return answer, err
		}
		select {
		case <-ctx.Done():
			return answer, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// RFC requirement: RFC7606-5.1-3 positive -- ONE UPDATE mixing Withdrawn Routes with NLRI is
// ACCEPTED on receive, relayed, and installed by a real FRR. Section 5.1's second bullet forbids
// any conforming SENDER to produce that shape, so a raw injector is the only carrier that can
// drive the third bullet's "MUST still be prepared to receive these fields in any position or
// combination" clause against a foreign peer. The existing unit binding
// (message/rfc7606_test.go) proves the "any position" clause only; its own audit note says so.
func checkRFC7606MixedUpdate(ctx context.Context, check *interoplab.CheckContext) error {
	return checkMixedUpdateWire(ctx, check)
}

// RFC requirement: RFC7606-5.4-1 positive -- an independent peer receives the assigned EVPN route type and never the unassigned one ze was sent in the same attribute.
func checkRFC7606TypedNLRIDiscard(ctx context.Context, check *interoplab.CheckContext) error {
	const name = "bgp-rfc7606-typed-nlri-discard"
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}

	// Assertion 1. The speaker's own end-of-run report, polled out of its container
	// log. The speaker runs for the duration speaker-args names and prints the
	// report when that run ends, so the wait is for the report to EXIST and asserts
	// nothing about what it says: a wrong verdict must read as a wrong verdict
	// rather than as a timeout.
	//
	// The speaker is the observer here and neither FRR nor GoBGP could be: a
	// conforming daemon discards the unassigned route type itself, so its route
	// table cannot separate "ze discarded it" from "the peer discarded it". The
	// speaker decodes the MP_REACH bytes ze put on the wire.
	//
	// No address is read, so no network guard is owed. The injected NEXT_HOP inside
	// the MP_REACH is raw hex that renderScenario does not rewrite, but ze relays
	// the EVPN NLRI verbatim as a route server and the speaker's oracle reads route
	// types, so a renumbered lab changes nothing this body asserts.
	report, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     150 * time.Second,
		Interval:    3 * time.Second,
		Description: "speaker EVPN verdict",
	}, func(probeCtx context.Context) (string, error) {
		logs, logErr := check.Lab.Logs(probeCtx, peerSpeaker, 200)
		if logErr != nil {
			return "", logErr
		}
		if !logs.Available {
			return "", errors.New("the speaker's logs were not read")
		}
		return logs.Text, nil
	}, speakerReportPrinted)
	if err != nil {
		return fail(1, err)
	}

	// Assertion 2. The full requested capture belongs to an actual valid OPEN
	// and Established session. The independent wire witness must contain exactly
	// the fixture's assigned type-2 NLRI, and no other EVPN announcement or
	// withdrawal. Counts alone cannot prove which assigned route survived.
	if err := requireSpeakerEVPNDiscard(report); err != nil {
		return fail(2, err)
	}
	return nil
}

// RFC requirement: RFC7999-3.3-1 positive -- "The announced prefix is covered by an equal or shorter prefix that the neighboring network is authorized to advertise" (RFC 7999 Section 3.3, first condition). FRR 10.3.1 announces 10.100.0.1/32 carrying 65535:666, inside the 10.100.0.0/24 that peer is authorized for, and the Linux FIB in the ze container holds `blackhole 10.100.0.1`. The condition holds and the announcement is honored, asserted on kernel state rather than on a Ze table.
// RFC requirement: RFC7999-3.3-1 negative -- the same FRR session announces 198.51.100.1/32 with the same community, outside every entry of that peer's blackhole `prefixes`. The kernel holds an ordinary `via` route for it and no discard route, so the first condition failing withholds honoring. Without this polarity the check passes equally when the community alone grants a discard.
// RFC requirement: RFC7999-3.3-2 positive -- "The receiving party agreed to honor the BLACKHOLE community on the particular BGP session" (RFC 7999 Section 3.3, second condition). The FRR session names that community in its blackhole `communities`, which is that agreement, and the same 10.100.0.1/32 reaches the kernel as a discard route. Both conditions of the one MUST sentence hold on this session, which is why one outcome is positive evidence for both.
// RFC requirement: RFC7999-3.3-2 negative -- BIRD announces 10.200.0.1/32 carrying 65535:666, inside the 10.200.0.0/24 that peer IS authorized for, on a session whose blackhole `communities` names 65001:666 alone. The kernel forwards it. The authorization is present and the session agreed to a DIFFERENT community, so this isolates the second condition rather than testing an absent config block, and it also pins that a stated community list is taken exactly: the well-known value is never added to it.
func checkRFC7999Blackhole(ctx context.Context, check *interoplab.CheckContext) error {
	const (
		name = "bgp-rfc7999-blackhole-frr"
		// The three host routes the two peers announce, every one of them tagged
		// 65535:666 by its own daemon. renderScenario never rewrites them: they are
		// announced prefixes rather than lab addresses, so they read the same on
		// every network the suite selects. The verdict each one owes differs in the
		// scenario's configuration alone.
		blackholedAddress = "10.100.0.1"   // FRR, inside the authorized 10.100.0.0/24, community agreed.
		uncoveredAddress  = "198.51.100.1" // FRR, outside every prefix that peer is authorized for.
		unagreedAddress   = "10.200.0.1"   // BIRD, inside its authorized 10.200.0.0/24, 65535:666 not agreed.
	)
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("blackhole scenario has no selected IPv4 network"))
	}
	// FRR names its neighbor by address, while BIRD names ze by the protocol
	// bird.conf declares, so the two session assertions read different identities.
	zeAddress := networkHostAddress(check.Network, 2)

	// Assertions 1 and 2. Both sessions, read from the two peers themselves. The
	// FIB assertions below need both, because one prefix arrives over each session.
	sessions := []operation{
		{kind: opFRRSession, argument: zeAddress},
		{kind: opBIRDSession, argument: birdZeProtocol},
	}
	for index := range sessions {
		if err := runOperation(ctx, check.Network, check.Lab, &sessions[index]); err != nil {
			return fail(index+1, err)
		}
	}

	// Assertion 3. The Linux FIB inside the ze container, which is what an operator
	// reads and the only place a wrong netlink message shows up: Linux refuses
	// RTN_BLACKHOLE carrying a gateway, and every BGP path resolves one. Every test
	// above this one reads a Ze table instead.
	//
	// The poll waits for all three destinations to REACH the FIB, and asserts
	// nothing about their shape. Waiting for the shapes would turn a wrong verdict
	// into a timeout, and a timeout says which prefixes never arrived rather than
	// which one ze decided wrongly.
	blackholed := netip.MustParseAddr(blackholedAddress)
	uncovered := netip.MustParseAddr(uncoveredAddress)
	unagreed := netip.MustParseAddr(unagreedAddress)
	showKernelRoutes := []string{"ip", "-4", ipObjectRoute, ipActionShow}
	table, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     90 * time.Second,
		Interval:    2 * time.Second,
		Description: "ip route show in the ze container",
	}, func(probeCtx context.Context) (string, error) {
		return check.Lab.Query(probeCtx, "ze", showKernelRoutes, nil)
	}, func(text string) bool {
		for _, destination := range []netip.Addr{blackholed, uncovered, unagreed} {
			if kernelRouteFor(text, destination) == kernelRouteUnspecified {
				return false
			}
		}
		return true
	})
	if err != nil {
		return fail(3, err)
	}

	// Assertion 4. Both conditions of the one MUST sentence hold on the FRR
	// session, so the announcement is honored and the kernel discards the traffic.
	if verdict := kernelRouteFor(table, blackholed); verdict != kernelRouteDiscard {
		return fail(4, fmt.Errorf("the kernel holds %s for the covered %s announced on the agreed session, want a discard route:\n%s", verdict, blackholed, table))
	}

	// Assertion 5. The first condition fails: this prefix is outside every entry of
	// that peer's blackhole `prefixes`. Forwarding is asserted positively rather
	// than as the absence of a discard route, so a prefix that reached neither the
	// FIB nor a discard route cannot pass as honored-correctly. Without this
	// polarity the check passes equally when the community alone grants a discard.
	if verdict := kernelRouteFor(table, uncovered); verdict != kernelRouteForwarded {
		return fail(5, fmt.Errorf("the kernel holds %s for the uncovered %s, want it forwarded through a gateway:\n%s", verdict, uncovered, table))
	}

	// Assertion 6. The second condition fails: the BIRD session names 65001:666 in
	// its blackhole `communities` and nothing else, so it carries the authorization
	// and withholds THIS agreement. That isolates the session-agreement condition
	// rather than testing an absent config block, and it pins that a stated
	// community list is taken exactly: the well-known value is never added to it.
	if verdict := kernelRouteFor(table, unagreed); verdict != kernelRouteForwarded {
		return fail(6, fmt.Errorf("the kernel holds %s for %s, which BIRD tagged on a session that agreed a different community, want it forwarded through a gateway:\n%s", verdict, unagreed, table))
	}
	return nil
}

// RFC requirement: RFC9234-5-4 positive -- an independent conforming receiver (FRR 10.7.1) reports the OTC Attribute carrying ze's local AS on a route ze advertises to it as a Customer.
// RFC requirement: RFC9234-5-4 negative -- the same receiver raises no attribute error over ze's withdrawal of that route and keeps the session up. RFC 7606 Section 5.2 makes the opposite a session-reset hazard, so this is the polarity a peer can actually punish. Stamping a withdrawal produces the error (measured, see the docstring); the emitted bytes themselves are pinned by test/plugin/role-otc-fwd-withdraw.ci.
func checkOTCWithdrawal(ctx context.Context, check *interoplab.CheckContext) error {
	const (
		name   = "bgp-role-otc-withdraw-frr"
		prefix = injectPrefixFirst
	)
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}
	positive := []operation{
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: prefix, timeout: 60 * time.Second},
	}
	for index := range positive {
		if err := runOperation(ctx, check.Network, check.Lab, &positive[index]); err != nil {
			return checkerFailure(ctx, check.Lab, name, index+1, err)
		}
	}
	output, err := check.Lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", "show bgp ipv4 unicast " + prefix}, nil)
	if err != nil {
		return fail(3, err)
	}
	value, err := parseOTCValue(output)
	if err != nil {
		return fail(3, err)
	}
	if value != 65001 {
		return fail(3, fmt.Errorf("FRR reports OTC %d, want local AS 65001", value))
	}
	extras := relayWithdrawalExtras(prefix)
	negative := make([]operation, 0, len(extras)+3)
	negative = append(negative,
		operation{kind: opFRRRouteAbsent, argument: prefix, timeout: 90 * time.Second},
		operation{kind: opFRRSession, argument: zeLabAddress},
	)
	negative = append(negative, extras...)
	negative = append(negative, operation{kind: opFRRSession, argument: zeLabAddress})
	for index := range negative {
		if err := runOperation(ctx, check.Network, check.Lab, &negative[index]); err != nil {
			return checkerFailure(ctx, check.Lab, name, index+4, err)
		}
	}
	return nil
}

// RFC requirement: RFC7947-x-1 positive -- a route server does not prepend its own AS to a
// relayed route. Asserted at BIRD, a foreign daemon parsing the wire Ze emitted, rather than
// from Ze's own RIB view: an AS-path transparency claim read back out of the speaker that
// built the path proves the least interesting half of it.
func checkRouteServerASPath(ctx context.Context, check *interoplab.CheckContext) error {
	const (
		name   = "bgp-route-server-frr"
		prefix = peerPrefixFirst
		// frr.conf originates the prefix in AS 65002 and both peers are RS clients,
		// so the path BIRD owes is the originating client's AS alone. ze.conf gives
		// ze AS 65001, and `rs-client true` on both peers is the only leaf that
		// selects the non-prepending rail.
		clientASPath = "65002"
	)
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("route server scenario has no selected IPv4 network"))
	}
	// FRR names its neighbor by address, while BIRD names ze by the protocol
	// bird.conf declares, so the two session assertions read different identities.
	zeAddress := networkHostAddress(check.Network, 2)

	// Assertions 1 to 3. Both sessions, then the relayed route at the FAR side.
	// FRR originates the prefix, so BIRD holding it is what proves the relay ran.
	relay := []operation{
		{kind: opFRRSession, argument: zeAddress},
		{kind: opBIRDSession, argument: birdZeProtocol},
		{kind: opBIRDRoute, argument: prefix, timeout: 60 * time.Second},
	}
	for index := range relay {
		if err := runOperation(ctx, check.Network, check.Lab, &relay[index]); err != nil {
			return fail(index+1, err)
		}
	}

	// Assertion 4. The AS_PATH a SECOND foreign daemon decoded off the wire ze
	// emitted. Reading the same claim out of ze's own RIB would prove the least
	// interesting half of it: the transparency this requirement asks for is a
	// property of what the receiver parses.
	route, err := check.Lab.Query(ctx, peerBIRD, []string{cmdBirdc, "show route for " + prefix + " all"}, nil)
	if err != nil {
		return fail(4, err)
	}
	if err := requireBIRDASPath(route, prefix, clientASPath); err != nil {
		return fail(4, err)
	}

	// Assertions 5 and 6. Both sessions survived the relay. A route server that
	// suppressed its own AS and then dropped the session would satisfy every
	// assertion above, and BIRD refusing an UPDATE whose leftmost AS is not the
	// sender's is exactly the compatibility case RFC 7947 Section 2.2.2.2 names.
	for index := range relay[:2] {
		if err := runOperation(ctx, check.Network, check.Lab, &relay[index]); err != nil {
			return fail(index+5, err)
		}
	}
	return nil
}

// RFC requirement: RFC4271-5.1.3-1 positive -- FRR, a conforming implementation, never decodes an announcement of 10.11.0.0/24 using NEXT_HOP 172.30.0.3, FRR's own address. A withdrawal of that prefix remains permitted. The assertion is on FRR's own per-UPDATE log rather than on its table, because FRR applies Section 6.3(a) itself and would drop such a route either way.
// RFC requirement: RFC4271-5.1.3-1 negative -- the same session, one message later, receives 10.12.0.0/24 with the third-party NEXT_HOP 172.30.0.9 and installs it with that address. Section 5.1.3 case 2 permits a third-party next hop, so a relay that withheld everything would be a different violation, and this half is what stops the absence above from passing vacuously.
func checkSelfNextHopWithheld(ctx context.Context, check *interoplab.CheckContext) error {
	const (
		name = "bgp-self-nexthop-withheld-frr"
		// inject.msg (1), NEXT_HOP AC1E0003, which is FRR's own address. Ze must
		// withhold it. It is sent FIRST, so by the time FRR decodes the control
		// route below, this one has already been through the same rail and the
		// same fan-out.
		withheldPrefix = "10.11.0.0/24"
		// inject.msg (2), NEXT_HOP AC1E0009, the injector. Ze must relay it.
		controlPrefix   = "10.12.0.0/24"
		injectorAddress = baseIPv4Prefix + "9"
	)
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("self next-hop scenario has no selected IPv4 network"))
	}
	// FRR names the peer that sent an UPDATE at the head of every decode line, so
	// the two log assertions below read ze's address on the scenario's own network.
	zeAddress := networkHostAddress(check.Network, 2)

	// Assertion 1. The session, read from FRR.
	session := operation{kind: opFRRSession, argument: zeAddress}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(1, err)
	}

	// Assertion 2. Both injected NEXT_HOPs are raw hex in inject.msg, and
	// renderScenario rewrites text rather than hex, so those octets name FRR and
	// the injector on the base network alone. On any other selected network they
	// name a third party, ze relays both routes correctly, and this scenario cannot
	// assert Section 5.1.3 at all. Say that, rather than read a renumbered lab as a
	// Ze defect. Every address below is a constant BECAUSE this assertion holds.
	baseNetwork := netip.MustParseAddr(baseIPv4Prefix + "0")
	if check.Network.IPv4.Addr() != baseNetwork {
		return fail(2, fmt.Errorf("scenario runs on network %s, and the injected NEXT_HOP octets name a peer only on %s", check.Network.IPv4, baseNetwork))
	}

	// Assertion 3. FRR's own decode of the control route. The assertion is on the
	// log rather than on the table because FRR applies RFC 4271 Section 6.3(a)
	// itself: a route naming FRR's own address would be absent from its table
	// whether ze withheld it or sent it, and only `debug bgp updates in` says which
	// prefixes reached the wire.
	frrLog, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     90 * time.Second,
		Interval:    time.Second,
		Description: "FRR decode of the control route",
	}, func(probeCtx context.Context) (string, error) {
		return check.Lab.Query(probeCtx, peerFRR, []string{cmdCat, frrLogPath}, nil)
	}, func(text string) bool {
		return frrDecodedAnnouncement(text, zeAddress, controlPrefix)
	})
	if err != nil {
		return fail(3, err)
	}

	// Assertion 4. The control route is installed carrying the injector's address,
	// so ze relays a third-party NEXT_HOP rather than withholding everything. RFC
	// 4271 Section 5.1.3 case 2 permits that address, and a relay that withheld it
	// too would be a different violation wearing this scenario's green bar.
	control := operation{kind: opFRRRoute, argument: controlPrefix, timeout: 60 * time.Second}
	if err := runOperation(ctx, check.Network, check.Lab, &control); err != nil {
		return fail(4, err)
	}
	route, err := queryFRRIPv4Route(ctx, check.Lab, control.argument)
	if err != nil {
		return fail(4, err)
	}
	entries, err := parseFRRNextHops(route)
	if err != nil {
		return fail(4, err)
	}
	if err := requireSoleNextHop(entries, netip.MustParseAddr(injectorAddress)); err != nil {
		return fail(4, err)
	}

	// Assertion 5. The withheld route has no announcement decode in the SAME
	// log text the control announcement was found in. A denied announcement
	// still reached FRR; a legitimate withdrawal is not advertising the route.
	if frrDecodedAnnouncement(frrLog, zeAddress, withheldPrefix) {
		return fail(5, fmt.Errorf("FRR decoded an announcement of %s using NEXT_HOP %s, FRR's own address", withheldPrefix, frrLabAddress))
	}

	// Assertion 6. Withholding one route must not disturb the session: Section
	// 5.1.3 states a prohibition on advertising, and RFC 4271 Section 6.3 says a
	// NOTIFICATION SHOULD NOT be sent over a semantically incorrect NEXT_HOP.
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(6, err)
	}
	if err := checkRawOriginatedNextHop(ctx, check); err != nil {
		return fail(7, err)
	}
	return nil
}

// RFC requirement: RFC1997-Well-1 positive -- "All routes received carrying a communities attribute containing this value [NO_EXPORT] MUST NOT be advertised outside a BGP confederation boundary" (RFC 1997, Well-known Communities). An independent conforming receiver (FRR) never learns 10.10.0.0/24, while it does learn 10.11.0.0/24 relayed by the same Ze over the same session in the same run.
// RFC requirement: RFC1997-Well-1 negative -- the clause's condition is "outside a BGP confederation boundary", and Ze runs a stand-alone AS, which RFC 1997 says to consider a confederation itself. A second independent receiver INSIDE that boundary (BIRD, AS 65001) learns the same 10.10.0.0/24, so the prohibition is scoped rather than a blanket refusal.
func checkNoExportBoundary(ctx context.Context, check *interoplab.CheckContext) error {
	const (
		name = "bgp-wellknown-noexport-frr"
		// inject.msg (1): 10.10.0.0/24 carrying COMMUNITY 0xFFFFFF01, which is
		// NO_EXPORT. The external observer must never learn it.
		noExportPrefix = injectPrefixFirst
		// inject.msg (2): the same shape carrying the ordinary community
		// 64985:100, sent AFTER the tagged route. It must reach both observers, and
		// its arrival at FRR is what proves ze had already decided the tagged one.
		controlPrefix = "10.11.0.0/24"
	)
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}

	// Assertion 1. The injected NEXT_HOP is raw hex in inject.msg (AC1E0009), and
	// renderScenario rewrites text rather than hex, so those octets name the
	// injector on the base network alone. On any other selected network both
	// observers refuse the relayed routes as unreachable, and every assertion below
	// would read a renumbered lab as an egress defect. Say which it is. The zero
	// Network is not the base network either, so this one guard also covers it, and
	// every address below is a constant BECAUSE it holds.
	baseNetwork := netip.MustParseAddr(baseIPv4Prefix + "0")
	if check.Network.IPv4.Addr() != baseNetwork {
		return fail(1, fmt.Errorf("scenario runs on network %s, and the injected NEXT_HOP octets name a peer only on %s", check.Network.IPv4, baseNetwork))
	}

	// Assertions 2 to 5. Both sessions, then the CONTROL route at both observers.
	// Everything after this is an assertion about one prefix being withheld from
	// one observer, and an absence proves nothing until this run is shown to
	// deliver routes over that very session.
	observers := []operation{
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: birdZeProtocol},
		{kind: opFRRRoute, argument: controlPrefix, timeout: 90 * time.Second},
		{kind: opBIRDRoute, argument: controlPrefix, timeout: 90 * time.Second},
	}
	for index := range observers {
		if err := runOperation(ctx, check.Network, check.Lab, &observers[index]); err != nil {
			return fail(index+2, err)
		}
	}

	// Assertion 6. The INTERNAL half. RFC 1997 scopes the prohibition to a
	// confederation boundary, and ze runs a stand-alone AS, which that same
	// sentence says to consider a confederation itself. BIRD is inside it, peering
	// with ze in AS 65001 on both sides, so it MUST still learn the tagged route: a
	// build that suppressed the route everywhere is a different defect wearing this
	// scenario's green bar.
	internal := operation{kind: opBIRDRoute, argument: noExportPrefix, timeout: 90 * time.Second}
	if err := runOperation(ctx, check.Network, check.Lab, &internal); err != nil {
		return fail(6, err)
	}

	// Assertion 7. The EXTERNAL half, read from ONE answer: FRR's whole IPv4
	// unicast table must hold the control prefix and must not hold the tagged one.
	// Requiring both of one query is what makes the absence evidence, because a
	// query that answered nothing holds no tagged route either.
	table, err := check.Lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", showTableJSON}, nil)
	if err != nil {
		return fail(7, err)
	}
	if err := requireRouteWithheld(table, noExportPrefix, controlPrefix); err != nil {
		return fail(7, err)
	}

	// Assertions 8 and 9. Both sessions survived. Withholding a route is a decision
	// about egress, and a peer that answered the relay with a NOTIFICATION would
	// also never learn the prefix.
	for index := range observers[:2] {
		if err := runOperation(ctx, check.Network, check.Lab, &observers[index]); err != nil {
			return fail(index+8, err)
		}
	}
	return nil
}

// RFC requirement: RFC5301-3-4 positive -- "The Dynamic hostname TLV is
// defined here as TLV type 137" (RFC 5301 Section 3). FRR resolves the name
// only by decoding type 137, so a different type would leave a raw system ID
// in its database.
// RFC requirement: RFC5301-3-6 positive -- "Value - a string of 1 to 255
// bytes" (RFC 5301 Section 3). FRR reads the whole configured name, so the
// length octet framed the value FRR then rendered.
func checkISISDynamicHostname(ctx context.Context, check *interoplab.CheckContext) error {
	const name = "isis-p2p-frr"
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}
	neighbors := func(probeCtx context.Context) (string, error) {
		return check.Lab.Query(probeCtx, peerFRR, []string{cmdVtysh, "-c", frrShowISISNeighbor}, nil)
	}

	// Assertion 1. The point-to-point adjacency reaches Up, which takes the RFC 5303
	// three-way handshake completing on both sides.
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     90 * time.Second,
		Interval:    2 * time.Second,
		Description: descFRRISISAdjacencyUp,
	}, neighbors, isisAdjacencyUp); err != nil {
		return fail(1, err)
	}

	// Assertion 2. FRR renders ze's LSP by the NAME ze advertises rather than by its
	// system ID, and it prints a name there only after decoding TLV 137. This is an
	// independent implementation reading ze's Dynamic Hostname off the wire. The
	// 7-bit ASCII rule (RFC5301-3-7) is NOT provable here, because a conforming peer
	// accepts the octets it is given; it is enforced and proven at the config
	// boundary instead (test/isis/isis-hostname-ascii.ci).
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     60 * time.Second,
		Interval:    2 * time.Second,
		Description: "ze dynamic hostname in the FRR IS-IS database",
	}, func(probeCtx context.Context) (string, error) {
		return check.Lab.Query(probeCtx, peerFRR, []string{cmdVtysh, "-c", frrShowISISDatabase}, nil)
	}, isisDatabaseNamesZe); err != nil {
		return fail(2, err)
	}

	// Assertion 3. The adjacency is still Up after a settle, so the name above was
	// read from a stable adjacency rather than from one that flapped.
	settle := time.NewTimer(5 * time.Second)
	defer settle.Stop()
	select {
	case <-ctx.Done():
		return fail(3, ctx.Err())
	case <-settle.C:
	}
	adjacencies, err := neighbors(ctx)
	if err != nil {
		return fail(3, err)
	}
	if !isisAdjacencyUp(adjacencies) {
		return fail(3, errors.New("the point-to-point IS-IS adjacency did not stay Up"))
	}
	return nil
}

// RFC 4724 Section 4: "The End-of-RIB marker MUST be sent by a BGP speaker to its peer once it completes the initial routing update (including the case when there is no update to send) for an address family after the BGP session is established."
// RFC requirement: RFC4724-4-1 positive -- FRR decodes Ze's IPv4-unicast
// End-of-RIB on the original session after receiving the route. Ze advertises
// no Multiprotocol capability; FRR advertises IPv4 unicast. The declared FRR
// default is 10.7.1; bgp_update_receive and bgp_update_receive_eor determine
// this native receive event. This assertion is not a recovered historical run.
func checkNoFamilyEndOfRIB(ctx context.Context, check *interoplab.CheckContext) error {
	const name = "no-family-peer-eor-frr"
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("no-family End-of-RIB scenario has no selected IPv4 network"))
	}
	zeAddress := networkHostAddress(check.Network, 2)
	session := operation{kind: opFRRSession, argument: zeAddress}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(1, err)
	}
	identity, err := readNoFamilyEORIdentity(ctx, check.Lab, zeAddress)
	if err != nil {
		return fail(1, err)
	}

	// Assertion 2. Require actual IPv4 route arrival independently of EOR.
	route := operation{kind: opFRRRoute, argument: injectPrefixFirst, timeout: 60 * time.Second}
	if err := runOperation(ctx, check.Network, check.Lab, &route); err != nil {
		return fail(2, err)
	}

	// Assertion 3. Preserve asymmetric capability inputs: FRR advertises MP,
	// Ze does not. Changing the OPEN would test a different negotiation path.
	neighbor, err := check.Lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", "show bgp neighbor " + zeAddress + " json"}, nil)
	if err != nil {
		return fail(3, err)
	}
	if err := requireMultiprotocolAdvertisedOnly(neighbor, zeAddress); err != nil {
		return fail(3, err)
	}

	// Assertion 4. RFC 4724 Section 4: read the pinned peer's actual receive
	// decoder, not a routing-table or GR-capability surrogate. A native startup
	// fences the log; exact sender/family/VRF and the original daemon/session
	// identity must survive both sides of the read. An identity read the
	// window's end cut short is the probe's error, not a failure, so a window
	// with no decode ends with Wait's not-ready verdict quoting the last FRR
	// log (noFamilyEORObservation.String), never the expired context.
	//
	// Each complete probe runs nine queries: four for each identity read and
	// one for the log. A 3s interval keeps that rate below what stalled one
	// exec past its bound. Every fact the probe reads is cumulative, so
	// spacing the probes loses no decode and no identity change.
	observed, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     60 * time.Second,
		Interval:    3 * time.Second,
		Description: "FRR current-session decode of the End-of-RIB marker",
	}, func(probeCtx context.Context) (noFamilyEORObservation, error) {
		before, err := probeNoFamilyEORIdentity(probeCtx, check.Lab, zeAddress, identity, "")
		if err != nil {
			return before, err
		}
		if before.failure != nil {
			return before, nil //nolint:nilerr // before.failure is the probe's verdict, carried in the observation, not a probe error
		}
		log, err := check.Lab.Query(probeCtx, peerFRR, []string{cmdCat, frrLogPath}, nil)
		if err != nil {
			return noFamilyEORObservation{}, err
		}
		return probeNoFamilyEORIdentity(probeCtx, check.Lab, zeAddress, identity, log)
	}, func(current noFamilyEORObservation) bool {
		return current.failure != nil || endOfRIBDecoded(current.log, zeAddress)
	})
	if err != nil {
		return fail(4, err)
	}
	if observed.failure != nil {
		return fail(4, observed.failure)
	}

	// Assertion 5. Keep the original Established check and prove that its
	// daemon, log inode and original connection still match the receive read.
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(5, err)
	}
	if err := requireNoFamilyEORIdentity(ctx, check.Lab, zeAddress, identity); err != nil {
		return fail(5, err)
	}
	return nil
}

// RFC requirement: RFC3101-2.4-5 positive -- the NSSA border router
// originates a default into every directly attached NSSA without a config gate.
func checkNSSADefault(ctx context.Context, check *interoplab.CheckContext) (resultErr error) {
	const (
		name         = "ospf-stub-nssa-frr"
		defaultRoute = "0.0.0.0/0"
		// The two vtysh commands this scenario alone runs. FRR takes one after
		// each -c flag, as the shared commands in names.go do.
		showOSPFRoute   = "show ip route ospf json"
		showExternalLSA = "show ip ospf database external"
	)
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("NSSA default scenario has no selected IPv4 network"))
	}
	proof, err := adoptNSSAFirstEpochCapture(ctx, check)
	if err != nil {
		return fail(3, err)
	}
	defer func() { resultErr = proof.finish(ctx, resultErr) }()

	// Assertion 1. The adjacency forms only when the two N-bit options agree, so
	// reaching Full is itself the option-match assertion.
	if err := waitContains(ctx, check.Lab, peerFRR, []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, 90*time.Second, ospfStateFull); err != nil {
		return fail(1, err)
	}

	// Assertion 2. FRR is NSSA internal, so the default it installs is the Type 7 one
	// the NSSA border router originates. ze.conf carries no `default-originate` leaf,
	// so nothing gates that origination on an operator. The border router is required
	// in the SAME selected, installed JSON route entry as the prefix: a default
	// reaching FRR from anywhere else cannot satisfy the assertion.
	borderRouter := networkHostAddress(check.Network, 2)
	// Docker gives the FRR container a default route of its own, which wins
	// selection over OSPF's (administrative distance 110), so the Type 7
	// default FRR learns would never be the selected, installed entry the
	// assertion reads. Removing it leaves OSPF as the only default source,
	// which is the topology the scenario describes.
	if err := removeContainerDefaultRoute(ctx, check.Lab, peerFRR); err != nil {
		return fail(2, err)
	}
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     60 * time.Second,
		Interval:    2 * time.Second,
		Description: "NSSA default route from the border router",
	}, func(probeCtx context.Context) (string, error) {
		return check.Lab.Query(probeCtx, peerFRR, []string{cmdVtysh, "-c", showOSPFRoute}, nil)
	}, func(routes string) bool {
		return requireRouteInstalledVia(routes, defaultRoute, borderRouter, "ospf") == nil
	}); err != nil {
		return fail(2, nssaDefaultDiagnostic(ctx, check.Lab, err))
	}

	// Assertion 3 retains FRR's receiver database observation as an ancillary check.
	// FRR discards incoming Type5 in NSSA, so only the complete first-epoch wire
	// proof joined above can establish that Ze did not flood Type5.
	database, err := check.Lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", showExternalLSA}, nil)
	if err != nil {
		return fail(3, err)
	}
	if err := requireNoExternalLSA(database); err != nil {
		return fail(3, err)
	}
	return nil
}

func waitAddPathState(ctx context.Context, lab interoplab.CheckerLab) (map[string]uint64, error) {
	state, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: 60 * time.Second, Interval: 2 * time.Second, Description: "two re-advertised paths with distinct Path Identifiers"}, func(probeCtx context.Context) (map[string]uint64, error) {
		output, err := lab.Query(probeCtx, peerFRR, []string{cmdVtysh, "-c", "show bgp ipv4 unicast detail json"}, nil)
		if err != nil {
			return nil, err
		}
		return parseAddPathState(output)
	}, func(state map[string]uint64) bool { return len(state) == 2 })
	return state, err
}

// queryFRRSessionGeneration identifies an established session within the lifetime
// of FRR's configured peer. FRR 10.3.1 bgp_establish() increments peer->established
// on each establishment, and bgp_show_peer() exports it as connectionsEstablished.
// Its bgpTimerUpEstablishedEpoch instead mixes wall and monotonic clock seconds
// on each query, so that derived timestamp can change without a new session.
func queryFRRSessionGeneration(ctx context.Context, lab interoplab.CheckerLab, neighbor string) (uint64, error) {
	output, err := lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", "show bgp neighbor " + neighbor + " json"}, nil)
	if err != nil {
		return 0, err
	}
	return parseFRRSessionGeneration(output, neighbor)
}

func parseFRRSessionGeneration(output, neighbor string) (uint64, error) {
	var peers map[string]struct {
		State                  string `json:"bgpState"`
		ConnectionsEstablished uint64 `json:"connectionsEstablished"`
	}
	if err := json.Unmarshal([]byte(output), &peers); err != nil {
		return 0, fmt.Errorf("decode FRR neighbor JSON: %w", err)
	}
	peer := peers[neighbor]
	if peer.State != stateEstablished || peer.ConnectionsEstablished == 0 {
		return 0, fmt.Errorf("FRR neighbor %s has no established session generation: %+v", neighbor, peer)
	}
	return peer.ConnectionsEstablished, nil
}

func waitFRRNewSession(ctx context.Context, lab interoplab.CheckerLab, neighbor string, previous uint64) error {
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: 90 * time.Second, Interval: 2 * time.Second, Description: "FRR session re-establishment"}, func(probeCtx context.Context) (uint64, error) {
		return queryFRRSessionGeneration(probeCtx, lab, neighbor)
	}, func(generation uint64) bool { return generation > previous })
	return err
}

// queryFRRIPv4Route returns FRR's own decode of one IPv4 unicast prefix, as the
// JSON its CLI renders. The restored relay checkers read the AS_PATH and the next
// hops out of it, so each one asserts what a FOREIGN daemon parsed off ze's wire
// rather than ze's own view of what it sent.
func queryFRRIPv4Route(ctx context.Context, lab interoplab.CheckerLab, prefix string) (string, error) {
	return lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", "show bgp ipv4 unicast " + prefix + " json"}, nil)
}

func queryFRRNextHops(ctx context.Context, lab interoplab.CheckerLab, prefix string) ([]nextHop, error) {
	output, err := lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", "show bgp ipv6 unicast " + prefix + " json"}, nil)
	if err != nil {
		return nil, err
	}
	return parseFRRNextHops(output)
}
