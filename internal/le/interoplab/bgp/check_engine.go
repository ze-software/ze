// Design: docs/architecture/testing/interop.md -- fail-closed peer assertions.
// Related: checkers.go -- scenario-specific ordered operations.
package bgp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

type operationKind uint8

const (
	opUnspecified operationKind = iota
	opFRRSession
	opBIRDSession
	opGoBGPSession
	opFRRRoute
	opFRRRouteAbsent
	opBIRDRoute
	opBIRDRouteAbsent
	opGoBGPRoute
	opFRRCommunity
	opFRRNoAS
	// opFRREmptyASPath requires FRR to hold the route with an empty AS_PATH on
	// every path, the form a native iBGP route carries (RFC 4271 Section
	// 5.1.2 b). opFRRNoAS cannot judge it: an empty path lists no ASN to read.
	opFRREmptyASPath
	opWaitContains
	opRequireContains
	opRequireAbsent
	opExec
	opSignal
	opStart
	opWaitLogFields
	opWaitLogContains
	opWaitAbsent
	opRequireJSONFields
	opWaitJSONFields
	opWaitContainsAny
	opDelayRequireContains
	opWaitRPKI
	// opStop stops a peer's container and returns once Docker reports it stopped,
	// so an opStart after it restarts the process rather than racing a container
	// that is still shutting down. timeout is the grace period before SIGKILL.
	opStop
	// opZeOpenRefusedWarn requires ze's log to carry the WARN line for a
	// NOTIFICATION that refused its OPEN (requireZeWarnsOpenRefused): argument
	// is the refusing peer's address and contains[0] the exact code and subcode
	// attributes the line must carry, such as badPeerASRefusalCodes.
	opZeOpenRefusedWarn
)

type operation struct {
	kind     operationKind
	peer     string
	argument string
	family   string
	command  []string
	contains []string
	absent   []string
	proof    []string
	fields   map[string]string
	minimum  map[string]int
	delay    time.Duration
	timeout  time.Duration
}

func checkScenario(ctx context.Context, check *interoplab.CheckContext, name string) error {
	operations, ok := scenarioOperations[name]
	if !ok || len(operations) == 0 {
		return fmt.Errorf("scenario %s has no typed assertions", name)
	}
	operations = append(append([]operation(nil), operations...), scenarioExtras[name]...)
	for index := range operations {
		if err := runOperation(ctx, check.Network, check.Lab, &operations[index]); err != nil {
			return checkerFailure(ctx, check.Lab, name, index+1, fmt.Errorf("selected networks IPv4=%s IPv6=%s: %w", check.Network.IPv4, check.Network.IPv6, err))
		}
	}
	return nil
}

// scenarioFailure is the report checkerFailure answers: the scenario, the
// assertion, the cause and the peer logs. Its type marks the cause as already
// reported, so a caller that wraps a checker (specialChecker) does not name
// the scenario a second time or read the peer logs again.
type scenarioFailure struct{ err error }

func (f *scenarioFailure) Error() string { return f.err.Error() }
func (f *scenarioFailure) Unwrap() error { return f.err }

// checkerFailure reports cause as the failure of assertion in scenario name,
// with the tail of every peer's log, pmacct's message log, and each speaker's
// extended relay files (extendedRelayDump). A cause that is already such a
// report is answered unchanged.
func checkerFailure(ctx context.Context, lab interoplab.CheckerLab, name string, assertion int, cause error) error {
	if _, reported := errors.AsType[*scenarioFailure](cause); reported {
		return cause
	}
	var diagnostics textbuf.Buffer
	for _, peer := range []string{"ze", peerFRR, peerFRRSink, peerFRRTransit, peerBIRD, peerGoBGP, peerInject, peerSpeaker, peerSpeaker2, peerSpeaker3, peerPMACCT, peerDnsmasq, peerDnsmasqB, peerKea, peerKnot, peerUnbound, peerDNSClient, peerNginx, peerTeraplane} {
		logs, err := lab.Logs(ctx, peer, 80)
		if err != nil {
			continue
		}
		if !logs.Available {
			continue
		}
		if peer == peerPMACCT {
			output, queryErr := lab.Query(ctx, peer, []string{"tail", "-n", "80", pmacctMsgLogPath}, nil)
			diagnostics.Str("\n--- pmacct msglog (last 80 rows) ---\n")
			if queryErr == nil {
				diagnostics.Str(output)
			} else {
				diagnostics.Str(queryErr.Error())
			}
		}
		if peer == peerSpeaker || peer == peerSpeaker2 {
			// A relay that stopped on a transport error may have logged
			// nothing, so its verdict file and capture tails are read here,
			// before the empty-log skip below.
			diagnostics.Str(extendedRelayDump(ctx, lab, peer))
		}
		if strings.TrimSpace(logs.Text) == "" {
			continue
		}
		if peer == "ze" {
			for line := range strings.SplitSeq(logs.Text, "\n") {
				if strings.Contains(line, "ZE-OBSERVER-FAIL") {
					return &scenarioFailure{err: fmt.Errorf("scenario %s assertion %d: %w; process plugin failed: %s", name, assertion, cause, strings.TrimSpace(line))}
				}
			}
		}
		fmt.Fprintf(&diagnostics, "\n--- %s logs ---\n%s", peer, strings.TrimSpace(logs.Text))
	}
	if diagnostics.Len() != 0 {
		return &scenarioFailure{err: fmt.Errorf("scenario %s assertion %d: %w%s", name, assertion, cause, diagnostics.String())}
	}
	return &scenarioFailure{err: fmt.Errorf("scenario %s assertion %d: %w", name, assertion, cause)}
}

func runOperation(ctx context.Context, network interoplab.Network, lab interoplab.CheckerLab, current *operation) error {
	rewriteOperation(network, current)
	var command textbuf.Buffer
	switch current.kind {
	case opUnspecified:
		return errors.New("checker operation is unspecified")
	case opFRRSession:
		return waitContains(
			ctx,
			lab,
			peerFRR,
			[]string{
				cmdVtysh,
				"-c",
				command.Str("show bgp neighbor ").Str(current.argument).String(),
			},
			current.timeout,
			"BGP state = Established",
		)
	case opBIRDSession:
		return waitContains(ctx, lab, peerBIRD, []string{cmdBirdc, birdcShowProtocols}, current.timeout, current.argument, stateEstablished)
	case opGoBGPSession:
		return waitContainsFold(ctx, lab, peerGoBGP, []string{cmdGoBGP, gobgpNeighbor, current.argument}, current.timeout, peerStateEstablished)
	case opFRRRoute:
		return waitFRRRoute(ctx, lab, current.argument, current.family, current.timeout, true)
	case opFRRRouteAbsent:
		return waitFRRRoute(ctx, lab, current.argument, current.family, current.timeout, false)
	case opBIRDRoute:
		return waitContains(
			ctx,
			lab,
			peerBIRD,
			[]string{
				cmdBirdc,
				command.Str("show route for ").Str(current.argument).String(),
			},
			current.timeout,
			current.argument,
		)
	case opBIRDRouteAbsent:
		// The whole table is read, and not `show route for <prefix>`. BIRD
		// answers a lookup for a network it does not hold with "Network not
		// found", and birdc exits 1, so Lab.Query returns a command failure in
		// the exact state this operation exists to observe. A failed query is
		// never absence, so the operation asks a question BIRD answers either
		// way and reads the absence out of the answer.
		output, err := lab.Query(ctx, peerBIRD, []string{cmdBirdc, birdShowRoute}, nil)
		if err != nil {
			return err
		}
		return requireAbsentWithProof(output, []string{current.argument}, current.proof)
	case opGoBGPRoute:
		afi := strings.Fields(current.family)
		family := gobgpFamilyIPv4
		if len(afi) > 0 {
			family = afi[0]
		}
		return waitContains(ctx, lab, peerGoBGP, []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", family, current.argument, "-j"}, current.timeout, current.argument)
	case opFRRCommunity:
		output, err := lab.Query(
			ctx,
			peerFRR,
			[]string{
				cmdVtysh,
				"-c",
				command.Str("show bgp ipv4 unicast ").Str(current.argument).String(),
			},
			nil,
		)
		if err != nil {
			return err
		}
		comma := strings.ReplaceAll(current.contains[0], ":", ",")
		comma = command.Reset().Byte('(').Str(comma).Byte(')').String()
		if strings.Contains(output, current.contains[0]) || strings.Contains(output, comma) {
			return nil
		}
		return interoplab.WithSearchedOutput(fmt.Errorf("FRR route %s is missing community %s", current.argument, current.contains[0]), output)
	case opFRRNoAS:
		return requireASAbsent(
			ctx,
			lab,
			peerFRR,
			[]string{
				cmdVtysh,
				"-c",
				command.Str("show bgp ipv4 unicast ").Str(current.argument).Str(" json").String(),
			},
			current.argument,
			current.absent[0],
		)
	case opFRREmptyASPath:
		output, err := lab.Query(
			ctx,
			peerFRR,
			[]string{
				cmdVtysh,
				"-c",
				command.Str("show bgp ipv4 unicast ").Str(current.argument).Str(" json").String(),
			},
			nil,
		)
		if err != nil {
			return err
		}
		if err := emptyASPathVerdict(output, current.argument); err != nil {
			return interoplab.WithSearchedOutput(err, output)
		}
		return nil
	case opWaitContains:
		return waitContains(ctx, lab, current.peer, current.command, current.timeout, current.contains...)
	case opRequireContains:
		output, err := lab.Query(ctx, current.peer, current.command, queryEnvironment(current.peer, current.command))
		if err != nil {
			return err
		}
		return requireContains(output, current.contains...)
	case opRequireAbsent:
		output, err := lab.Query(ctx, current.peer, current.command, queryEnvironment(current.peer, current.command))
		if err != nil {
			return err
		}
		return requireAbsentWithProof(output, current.absent, current.proof)
	case opRequireJSONFields:
		output, err := lab.Query(ctx, current.peer, current.command, queryEnvironment(current.peer, current.command))
		if err != nil {
			return err
		}
		return requireJSONFields(output, current.fields, current.minimum)
	case opWaitAbsent:
		return waitAbsent(ctx, lab, current.peer, current.command, current.timeout, current.absent, current.proof)
	case opWaitJSONFields:
		return waitJSONFields(ctx, lab, current.peer, current.command, current.timeout, current.fields, current.minimum)
	case opWaitRPKI:
		_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
			Timeout: current.timeout, Interval: time.Second, Description: "RPKI route retention and eligibility",
		}, func(probeCtx context.Context) (string, error) {
			return lab.Query(probeCtx, current.peer, current.command, nil)
		}, func(output string) bool {
			return requireRPKIResult(output) == nil
		})
		return err
	case opExec:
		_, err := lab.Exec(ctx, current.peer, current.command, queryEnvironment(current.peer, current.command))
		return err
	case opSignal:
		return lab.Signal(ctx, current.peer, current.argument)
	case opStart:
		return lab.Start(ctx, current.peer)
	case opStop:
		return lab.Stop(ctx, current.peer, int(current.timeout/time.Second))
	case opWaitLogFields:
		return waitLogFields(ctx, lab, current.peer, current.timeout, current.fields, current.minimum)
	case opWaitLogContains:
		return waitLogContains(ctx, lab, current.peer, current.timeout, current.contains...)
	case opZeOpenRefusedWarn:
		if len(current.contains) != 1 {
			return errors.New("open-refused WARN operation names no single code and subcode run")
		}
		return requireZeWarnsOpenRefused(ctx, lab, current.argument, current.contains[0], current.timeout)
	case opWaitContainsAny:
		return waitContainsAny(ctx, lab, current.peer, current.command, current.timeout, current.contains...)
	case opDelayRequireContains:
		return delayRequireContains(ctx, lab, current.peer, current.command, current.delay, current.contains...)
	default:
		panic("BUG: checker has an unknown operation kind")
	}
}

func rewriteOperation(network interoplab.Network, current *operation) {
	current.command = append([]string(nil), current.command...)
	current.contains = append([]string(nil), current.contains...)
	current.absent = append([]string(nil), current.absent...)
	current.proof = append([]string(nil), current.proof...)
	// Registry maps are shared across runs, so rendering MUST own this copy.
	current.fields = maps.Clone(current.fields)
	var rendered textbuf.Buffer
	ipv4Prefix := ""
	if network.IPv4.IsValid() {
		octets := network.IPv4.Addr().As4()
		addr := netip.AddrFrom4([4]byte{octets[0], octets[1], octets[2], 0})
		ipv4Prefix = strings.TrimSuffix(rendered.Addr(addr).String(), "0")
	}
	ipv6Prefix := ""
	if network.IPv6.IsValid() {
		ipv6Prefix = rendered.Reset().Str(
			strings.TrimSuffix(network.IPv6.Addr().String(), "::"),
		).Str("::").String()
	}
	rewrite := func(value string) string {
		if ipv4Prefix != "" {
			value = strings.ReplaceAll(value, baseIPv4Prefix, ipv4Prefix)
		}
		if ipv6Prefix != "" {
			value = strings.ReplaceAll(value, baseIPv6Prefix, ipv6Prefix)
		}
		return value
	}
	current.argument = rewrite(current.argument)
	for index := range current.command {
		current.command[index] = rewrite(current.command[index])
	}
	for index := range current.contains {
		current.contains[index] = rewrite(current.contains[index])
	}
	for index := range current.absent {
		current.absent[index] = rewrite(current.absent[index])
	}
	for index := range current.proof {
		current.proof[index] = rewrite(current.proof[index])
	}
	for key, value := range current.fields {
		current.fields[key] = rewrite(value)
	}
}

// queryAnswered runs a positive wait's probe. A command that ran to its end and
// printed nothing is a measured empty answer, not a failed probe: FRR's vtysh
// prints nothing for an empty "show ipv6 route ospf6", so a route that never
// arrives must time out naming the empty answer ("last output: (the peer
// printed nothing)"), not as "never measured peer state", which reads as a
// peer that never answered. An exec that failed or was cut short stays an
// error. Only a positive wait may do this: its ready predicate also requires
// answered output, so an empty answer can never pass it, and a negative wait
// (waitAbsent) keeps Query's refusal, where empty would read as absence.
func queryAnswered(ctx context.Context, lab interoplab.CheckerLab, peer string, command []string) (string, error) {
	output, err := lab.Query(ctx, peer, command, queryEnvironment(peer, command))
	if _, empty := errors.AsType[*interoplab.EmptyAnswerError](err); empty {
		return "", nil
	}
	return output, err
}

// answered reports whether a probe printed anything. It guards the positive
// waits' ready predicates: queryAnswered hands them an empty answer as a
// measured value, and an empty answer satisfies no positive wait, even one
// with no needle.
func answered(output string) bool {
	return strings.TrimSpace(output) != ""
}

func waitContains(ctx context.Context, lab interoplab.CheckerLab, peer string, command []string, timeout time.Duration, needles ...string) error {
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	var description textbuf.Buffer
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    2 * time.Second,
		Description: description.Str(peer).Str(" output").String(),
	}, func(probeCtx context.Context) (string, error) {
		return queryAnswered(probeCtx, lab, peer, command)
	}, func(output string) bool {
		return answered(output) && containsAll(output, needles)
	})
	return err
}

func waitContainsFold(ctx context.Context, lab interoplab.CheckerLab, peer string, command []string, timeout time.Duration, needles ...string) error {
	lower := make([]string, len(needles))
	for index, needle := range needles {
		lower[index] = strings.ToLower(needle)
	}
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	var description textbuf.Buffer
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    2 * time.Second,
		Description: description.Str(peer).Str(" output").String(),
	}, func(probeCtx context.Context) (string, error) {
		return queryAnswered(probeCtx, lab, peer, command)
	}, func(output string) bool {
		return answered(output) && containsAll(strings.ToLower(output), lower)
	})
	return err
}

func waitContainsAny(ctx context.Context, lab interoplab.CheckerLab, peer string, command []string, timeout time.Duration, needles ...string) error {
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	var description textbuf.Buffer
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    2 * time.Second,
		Description: description.Str(peer).Str(" output alternatives").String(),
	}, func(probeCtx context.Context) (string, error) {
		return queryAnswered(probeCtx, lab, peer, command)
	}, func(output string) bool {
		if !answered(output) {
			return false
		}
		for _, needle := range needles {
			if strings.Contains(output, needle) {
				return true
			}
		}
		return false
	})
	return err
}

func delayRequireContains(ctx context.Context, lab interoplab.CheckerLab, peer string, command []string, delay time.Duration, needles ...string) error {
	if delay <= 0 {
		return errors.New("delayed assertion requires a positive delay")
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
	}
	output, err := lab.Query(ctx, peer, command, queryEnvironment(peer, command))
	if err != nil {
		return err
	}
	return requireContains(output, needles...)
}

func waitAbsent(ctx context.Context, lab interoplab.CheckerLab, peer string, command []string, timeout time.Duration, absent, proof []string) error {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	var description textbuf.Buffer
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    time.Second,
		Description: description.Str(peer).Str(" negative state").String(),
	}, func(probeCtx context.Context) (string, error) {
		return lab.Query(probeCtx, peer, command, queryEnvironment(peer, command))
	}, func(output string) bool {
		return absenceVerdict(output, absent, proof) == nil
	})
	return err
}
func queryEnvironment(peer string, command []string) []interoplab.EnvironmentVariable {
	switch peer {
	case "ze", peerZePeer:
	default:
		return nil
	}
	if len(command) < 2 {
		return nil
	}
	if command[0] != "ze" {
		return nil
	}
	switch command[1] {
	case zeCLICommand, zeSignalCommand:
		return []interoplab.EnvironmentVariable{{Name: "ZE_SSH_PASSWORD", Value: "testpass"}}
	default:
		return nil
	}
}

func waitJSONFields(ctx context.Context, lab interoplab.CheckerLab, peer string, command []string, timeout time.Duration, fields map[string]string, minimum map[string]int) error {
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	var description textbuf.Buffer
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    2 * time.Second,
		Description: description.Str(peer).Str(" JSON state").String(),
	}, func(probeCtx context.Context) (string, error) {
		return lab.Query(probeCtx, peer, command, queryEnvironment(peer, command))
	}, func(output string) bool {
		return jsonFieldsVerdict(output, fields, minimum) == nil
	})
	return err
}

func waitFRRRoute(ctx context.Context, lab interoplab.CheckerLab, prefix, family string, timeout time.Duration, present bool) error {
	if family == "" {
		family = frrIPv4Unicast
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	var text textbuf.Buffer
	query := text.Str("show bgp ").Str(family)
	if present {
		query.Byte(' ').Str(prefix)
	}
	command := []string{cmdVtysh, "-c", query.Str(" json").String()}
	description := text.Reset().Str("FRR route ").Str(prefix).String()
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    2 * time.Second,
		Description: description,
	}, func(probeCtx context.Context) (string, error) {
		return lab.Query(probeCtx, peerFRR, command, nil)
	}, func(output string) bool {
		var hasRoute, measured bool
		if frrVPNFamily(family) {
			hasRoute, measured = jsonHasVPNRoute(output, prefix, present)
		} else {
			hasRoute, measured = jsonHasRoute(output, prefix)
		}
		return measured && hasRoute == present
	})
	return err
}

// frrVPNFamily reports whether FRR keys its answer for family by route
// distinguisher, the shape jsonHasVPNRoute reads and jsonHasRoute does not.
func frrVPNFamily(family string) bool {
	if family == frrFamilyIPv4VPN {
		return true
	}
	return family == "ipv6 vpn"
}

// jsonHasVPNRoute recognizes FRR 10.7.1's RD-keyed VPN exact-prefix answer
// (`{"65001:1":{"prefix":"10.0.3.0/24","paths":[...]}}`) when checking
// presence and its measured VPN table (`routes.routeDistinguishers`) when
// checking absence. Empty `{}` is never accepted as absence proof.
func jsonHasVPNRoute(output, prefix string, present bool) (bool, bool) {
	want, err := netip.ParsePrefix(prefix)
	if err != nil {
		return false, false
	}
	if present {
		var byRD map[string]struct {
			Prefix string      `json:"prefix"`
			Paths  []*struct{} `json:"paths"`
		}
		if err := json.Unmarshal([]byte(output), &byRD); err != nil {
			return false, false
		}
		for _, entry := range byRD {
			got, parseErr := netip.ParsePrefix(entry.Prefix)
			if parseErr != nil {
				continue
			}
			if got != want {
				continue
			}
			if len(entry.Paths) == 0 {
				continue
			}
			allNonNil := true
			for _, path := range entry.Paths {
				if path == nil {
					allNonNil = false
					break
				}
			}
			if allNonNil {
				return true, true
			}
		}
		return false, false
	}
	var table struct {
		RouterID    string          `json:"routerId"`
		TotalRoutes *int            `json:"totalRoutes"`
		Error       json.RawMessage `json:"error"`
		Routes      struct {
			RDs map[string]map[string][]*struct{} `json:"routeDistinguishers"`
		} `json:"routes"`
	}
	if err := json.Unmarshal([]byte(output), &table); err != nil {
		return false, false
	}
	if table.Error != nil {
		return false, false
	}
	if table.TotalRoutes == nil {
		return false, false
	}
	if table.Routes.RDs == nil {
		return false, false
	}
	routerID, err := netip.ParseAddr(table.RouterID)
	if err != nil {
		return false, false
	}
	if !routerID.Is4() {
		return false, false
	}
	found := false
	for _, prefixes := range table.Routes.RDs {
		for route, paths := range prefixes {
			got, parseErr := netip.ParsePrefix(route)
			if parseErr != nil {
				return false, false
			}
			if got.Addr().Is4() != want.Addr().Is4() {
				return false, false
			}
			if paths == nil {
				return false, false
			}
			for _, path := range paths {
				if path == nil {
					return false, false
				}
			}
			if got == want && len(paths) > 0 {
				found = true
			}
		}
	}
	return found, true
}

// jsonHasRoute recognizes FRR 10.7.1's exact-prefix answer or default-VRF
// table. A prefix query's {} also means "no BGP process", so only a measured
// table can establish absence (bgp_route.c:bgp_show_route, bgp_show_table).
//
// An exact-prefix answer whose every path is `removed` shows no route: FRR prints a
// path that it is removing until it is gone (interop.md, Facts). In a table such a path
// still counts, so a caller that wants the route absent waits until FRR has removed it.
func jsonHasRoute(output, prefix string) (bool, bool) {
	want, err := netip.ParsePrefix(prefix)
	if err != nil {
		return false, false
	}
	var document struct {
		Prefix string `json:"prefix"`
		Paths  []*struct {
			Removed bool `json:"removed"`
		} `json:"paths"`
		Routes       map[string][]*struct{} `json:"routes"`
		VRFID        *uint32                `json:"vrfId"`
		VRFName      string                 `json:"vrfName"`
		TableVersion *uint64                `json:"tableVersion"`
		RouterID     string                 `json:"routerId"`
		Error        json.RawMessage        `json:"error"`
	}
	if err := json.Unmarshal([]byte(output), &document); err != nil || document.Error != nil {
		return false, false
	}
	if document.Routes == nil {
		got, err := netip.ParsePrefix(document.Prefix)
		if err != nil || got != want || len(document.Paths) == 0 {
			return false, false
		}
		held := false
		for _, path := range document.Paths {
			if path == nil {
				return false, false
			}
			held = held || !path.Removed
		}
		return held, held
	}
	routerID, err := netip.ParseAddr(document.RouterID)
	if document.VRFID == nil || *document.VRFID != 0 || document.VRFName != "default" ||
		document.TableVersion == nil || err != nil || !routerID.Is4() {
		return false, false
	}
	for route, paths := range document.Routes {
		got, err := netip.ParsePrefix(route)
		if err != nil || got.Addr().Is4() != want.Addr().Is4() || paths == nil {
			return false, false
		}
		for _, path := range paths {
			if path == nil {
				return false, false
			}
		}
	}
	return len(document.Routes[prefix]) > 0, true
}

// requireJSONFields is the one-shot JSON assertion; its failure carries the answer
// it searched.
func requireJSONFields(output string, fields map[string]string, minimum map[string]int) error {
	if err := jsonFieldsVerdict(output, fields, minimum); err != nil {
		return interoplab.WithSearchedOutput(err, output)
	}
	return nil
}

// jsonFieldsVerdict judges a JSON answer without quoting it, so a wait can poll it
// and quote only the last answer, once, on timeout.
func jsonFieldsVerdict(output string, fields map[string]string, minimum map[string]int) error {
	var document any
	if err := json.Unmarshal([]byte(output), &document); err != nil {
		return fmt.Errorf("peer output is not JSON: %w", err)
	}
	for key, expected := range fields {
		value, ok := findJSONField(document, key)
		if !ok {
			return fmt.Errorf("peer JSON is missing %q", key)
		}
		if fmt.Sprint(value) != expected {
			return fmt.Errorf("peer JSON field %q is %v, expected %s", key, value, expected)
		}
	}
	for key, threshold := range minimum {
		value, ok := findJSONField(document, key)
		if !ok {
			return fmt.Errorf("peer JSON is missing %q", key)
		}
		number, ok := value.(float64)
		if !ok || number < float64(threshold) {
			return fmt.Errorf("peer JSON field %q is %v, expected at least %d", key, value, threshold)
		}
	}
	return nil
}

func findJSONField(value any, key string) (any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		if answer, ok := typed[key]; ok {
			return answer, true
		}
		for _, child := range typed {
			if answer, ok := findJSONField(child, key); ok {
				return answer, true
			}
		}
	case []any:
		for _, child := range typed {
			if answer, ok := findJSONField(child, key); ok {
				return answer, true
			}
		}
	}
	return nil, false
}

// requireContains is the one-shot assertion that output holds every needle; its
// failure names the first missing needle and carries the answer it searched.
func requireContains(output string, needles ...string) error {
	if err := missingNeedle(output, needles); err != nil {
		return interoplab.WithSearchedOutput(err, output)
	}
	return nil
}

// missingNeedle names the first needle output lacks, without quoting output.
func missingNeedle(output string, needles []string) error {
	for _, needle := range needles {
		if !strings.Contains(output, needle) {
			return fmt.Errorf("peer output is missing %q", needle)
		}
	}
	return nil
}

func containsAll(output string, needles []string) bool {
	return missingNeedle(output, needles) == nil
}

// requireAbsentWithProof is the one-shot absence assertion; a failure over an
// answer it read carries that answer.
func requireAbsentWithProof(output string, absent, proof []string) error {
	if err := absenceVerdict(output, absent, proof); err != nil {
		return interoplab.WithSearchedOutput(err, output)
	}
	return nil
}

// absenceVerdict judges an absence without quoting the answer, so a wait can poll it.
func absenceVerdict(output string, absent, proof []string) error {
	if len(proof) == 0 {
		return errors.New("absence assertion names no positive state proving the mechanism ran")
	}
	if err := missingNeedle(output, proof); err != nil {
		return fmt.Errorf("absence assertion was not exercised: %w", err)
	}
	for _, needle := range absent {
		if strings.Contains(output, needle) {
			return fmt.Errorf("peer output unexpectedly contains %q", needle)
		}
	}
	return nil
}

func requireASAbsent(ctx context.Context, lab interoplab.CheckerLab, peer string, command []string, prefix, asn string) error {
	output, err := lab.Query(ctx, peer, command, nil)
	if err != nil {
		return err
	}
	if !strings.Contains(output, prefix) {
		return interoplab.WithSearchedOutput(fmt.Errorf("route %s was not present to prove AS_PATH filtering ran", prefix), output)
	}
	if err := asAbsentVerdict(output, prefix, asn); err != nil {
		return interoplab.WithSearchedOutput(err, output)
	}
	return nil
}

// frrASPathRoute is the part of FRR's `show bgp ipv4 unicast <prefix> json`
// answer the AS-absence check reads. FRR's paths[i].aspath object is built
// by aspath_make_str_count (bgpd/bgp_aspath.c), whose segments[].list holds
// one element per ASN: a JSON number, or an "X.Y" string under asdot+
// notation, or under asdot notation for an ASN from 65535 up
// (lib/asn.c asn_asn2json_array).
type frrASPathRoute struct {
	Paths []struct {
		ASPath *struct {
			Segments []struct {
				List []json.RawMessage `json:"list"`
			} `json:"segments"`
		} `json:"aspath"`
	} `json:"paths"`
}

// asAbsentVerdict decodes the FRR route and refuses it when any path's
// AS_PATH segment list holds absentASN. It fails closed: an answer it cannot decode,
// a route with no path, a path with no AS_PATH or one listing no ASN is an
// error, because none of them shows which ASNs the path carries.
func asAbsentVerdict(output, prefix, absentASN string) error {
	absent, err := asn.Parse(absentASN)
	if err != nil {
		return fmt.Errorf("absent AS %q is not an ASN: %w", absentASN, err)
	}
	var route frrASPathRoute
	if err := json.Unmarshal([]byte(output), &route); err != nil {
		return fmt.Errorf("route %s answer is not FRR route JSON: %w", prefix, err)
	}
	if len(route.Paths) == 0 {
		return fmt.Errorf("route %s answer carries no paths to read the AS_PATH from", prefix)
	}
	for index, path := range route.Paths {
		if path.ASPath == nil {
			return fmt.Errorf("route %s path %d carries no aspath object", prefix, index)
		}
		if len(path.ASPath.Segments) == 0 {
			return fmt.Errorf("route %s path %d aspath carries no segments", prefix, index)
		}
		listed := 0
		for _, segment := range path.ASPath.Segments {
			for _, element := range segment.List {
				number, elementErr := frrASPathElement(element)
				if elementErr != nil {
					return fmt.Errorf("route %s path %d: %w", prefix, index, elementErr)
				}
				if number == absent {
					return fmt.Errorf("route %s AS_PATH contains AS %s", prefix, absentASN)
				}
				listed++
			}
		}
		if listed == 0 {
			return fmt.Errorf("route %s path %d aspath segments list no ASN", prefix, index)
		}
	}
	return nil
}

// frrEmptyASPathRoute is the part of FRR's `show bgp ipv4 unicast <prefix>
// json` answer the empty-AS_PATH check reads. Every aspath field is a pointer
// so the check can tell a missing field from an empty one.
type frrEmptyASPathRoute struct {
	Paths []struct {
		ASPath *struct {
			String   *string            `json:"string"`
			Segments *[]json.RawMessage `json:"segments"`
			Length   *int               `json:"length"`
		} `json:"aspath"`
	} `json:"paths"`
}

// frrEmptyASPathString is what FRR prints as the string of an AS_PATH with no
// segment.
const frrEmptyASPathString = "Local"

// emptyASPathVerdict decodes the FRR route and requires every path's AS_PATH
// to be empty, in the form FRR 10.7.1 prints for one: aspath_make_str_count
// (bgpd/bgp_aspath.c), in its `!as->segments` branch, sets "string":"Local",
// "segments":[] and "length":0. It fails closed: an answer it cannot decode,
// a route with no path, or a path missing any of the three fields is an
// error, because none of them shows the path is empty.
//
// RFC 4271 Section 5.1.2: "b) When a given BGP speaker originates a route
// and the BGP speaker originates the route to internal peers, the
// originating speaker includes an empty AS_PATH attribute in all UPDATE
// messages sent to internal peers."
func emptyASPathVerdict(output, prefix string) error {
	var route frrEmptyASPathRoute
	if err := json.Unmarshal([]byte(output), &route); err != nil {
		return fmt.Errorf("route %s answer is not FRR route JSON: %w", prefix, err)
	}
	if len(route.Paths) == 0 {
		return fmt.Errorf("route %s answer carries no paths to read the AS_PATH from", prefix)
	}
	for index, path := range route.Paths {
		aspath := path.ASPath
		switch {
		case aspath == nil:
			return fmt.Errorf("route %s path %d carries no aspath object", prefix, index)
		case aspath.Segments == nil:
			return fmt.Errorf("route %s path %d aspath carries no segments field", prefix, index)
		case aspath.Length == nil:
			return fmt.Errorf("route %s path %d aspath carries no length field", prefix, index)
		case aspath.String == nil:
			return fmt.Errorf("route %s path %d aspath carries no string field", prefix, index)
		case len(*aspath.Segments) != 0:
			return fmt.Errorf("route %s path %d AS_PATH is not empty: segment count %d", prefix, index, len(*aspath.Segments))
		case *aspath.Length != 0:
			return fmt.Errorf("route %s path %d AS_PATH is not empty: length %d", prefix, index, *aspath.Length)
		case *aspath.String != frrEmptyASPathString:
			return fmt.Errorf("route %s path %d AS_PATH is not empty: string %q, want %q", prefix, index, *aspath.String, frrEmptyASPathString)
		}
	}
	return nil
}

// frrASPathElement reads one segments[].list element: a JSON number, or an
// asdot "X.Y" string (lib/asn.c asn_asn2json_array).
func frrASPathElement(element json.RawMessage) (uint32, error) {
	if len(element) == 0 {
		return 0, errors.New("empty aspath list element is not an ASN")
	}
	if element[0] == '"' {
		var spelled string
		if err := json.Unmarshal(element, &spelled); err != nil {
			return 0, fmt.Errorf("aspath list element %s is not a string: %w", element, err)
		}
		return asn.Parse(spelled)
	}
	// Numeric JSON must not enter the text parser: 1.2 is a fraction here,
	// not asdot. A pointer keeps null distinct from the valid AS number zero.
	var number *uint32
	if err := json.Unmarshal(element, &number); err != nil {
		return 0, fmt.Errorf("aspath list element %s is not an ASN: %w", element, err)
	}
	if number == nil {
		return 0, errors.New("null aspath list element is not an ASN")
	}
	return *number, nil
}
func waitLogContains(ctx context.Context, lab interoplab.CheckerLab, peer string, timeout time.Duration, needles ...string) error {
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	var description textbuf.Buffer
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    2 * time.Second,
		Description: description.Str(peer).Str(" log evidence").String(),
	}, func(probeCtx context.Context) (string, error) {
		logs, logErr := lab.Logs(probeCtx, peer, 80)
		if logErr != nil {
			return "", logErr
		}
		if !logs.Available {
			return "", errors.New("peer logs were not read")
		}
		return logs.Text, nil
	}, func(output string) bool {
		return containsAll(output, needles)
	})
	return err
}

func waitLogFields(ctx context.Context, lab interoplab.CheckerLab, peer string, timeout time.Duration, fields map[string]string, minimum map[string]int) error {
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	var description textbuf.Buffer
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    2 * time.Second,
		Description: description.Str(peer).Str(" verdict").String(),
	}, func(probeCtx context.Context) (string, error) {
		logs, logErr := lab.Logs(probeCtx, peer, 80)
		if logErr != nil {
			return "", logErr
		}
		if !logs.Available {
			return "", errors.New("peer logs were not read")
		}
		return logs.Text, nil
	}, func(output string) bool {
		for key, want := range fields {
			got, present := logField(output, key)
			if !present || got != want {
				return false
			}
		}
		for key, want := range minimum {
			got, present := logField(output, key)
			if !present {
				return false
			}
			number, parseErr := strconv.Atoi(got)
			if parseErr != nil || number < want {
				return false
			}
		}
		return true
	})
	return err
}

func logField(output, key string) (string, bool) {
	var field textbuf.Buffer
	token := field.Str(key).Byte(':').String()
	for line := range strings.SplitSeq(output, "\n") {
		_, value, found := strings.Cut(line, token)
		if found {
			return strings.TrimSpace(value), true
		}
	}
	return "", false
}
