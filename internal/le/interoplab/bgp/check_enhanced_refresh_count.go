// Design: docs/architecture/testing/interop.md -- a peer's received route count across an FRR enhanced route refresh.
// Related: check_enhanced_refresh_count_predicate.go -- the pure decisions this runner applies.
// Related: check_enhanced_refresh_count_wire.go -- the captured exchange, judged behind ze_bgp.
// Related: check_packet_capture.go -- the native capture this checker runs on Ze's eth0.
// Related: check_delayopen_wire.go -- delayOpenHistory, which decodes the captured session.
// Related: register_enhanced_refresh_count.go -- registration and the capture prestart.
package bgp

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	enhancedRefreshCountScenario = "bgp-enhanced-refresh-received-count-frr"
	// enhancedRefreshCountGroup is the Ze group of the FRR peer in ze.conf:
	// `request bgp reset peer-group soft in` is the operator command that asks
	// a peer for a route refresh, and it selects peers by group.
	enhancedRefreshCountGroup = "refresh-peers"
	// enhancedRefreshCountMaximum is ipv4/unicast's `prefix maximum` in ze.conf.
	enhancedRefreshCountMaximum = 10
)

// enhancedRefreshCapture is the bgp-route-refresh-frr capture with a longer
// bound: this scenario adds stages after the refresh, and tcpdump ending on
// its time bound would leave them out of the joined capture.
var enhancedRefreshCapture = packetCapture{base: "/tmp/bgp-enhanced-refresh", filter: bgpIPv4CaptureFilter, seconds: 300, packets: delayOpenPacketLimit}

var (
	// enhancedRefreshKept are the prefixes frr.conf originates that TO-ZE
	// keeps permitting after the checker adds its deny entry.
	enhancedRefreshKept = []netip.Prefix{
		netip.MustParsePrefix("10.74.0.0/24"), netip.MustParsePrefix("10.74.1.0/24"),
		netip.MustParsePrefix("10.74.2.0/24"), netip.MustParsePrefix("10.74.3.0/24"),
		netip.MustParsePrefix("10.74.4.0/24"), netip.MustParsePrefix("10.74.5.0/24"),
		netip.MustParsePrefix("10.74.6.0/24"),
	}
	// enhancedRefreshDenied are the prefixes frr.conf originates and lists in
	// REFRESH-DENIED, which the added deny entry stops sending.
	enhancedRefreshDenied = []netip.Prefix{
		netip.MustParsePrefix("10.74.7.0/24"), netip.MustParsePrefix("10.74.8.0/24"),
		netip.MustParsePrefix("10.74.9.0/24"),
	}
	// enhancedRefreshAdded are the prefixes the checker has FRR originate after
	// the refresh, which TO-ZE permits.
	enhancedRefreshAdded = []netip.Prefix{
		netip.MustParsePrefix("10.74.10.0/24"), netip.MustParsePrefix("10.74.11.0/24"),
		netip.MustParsePrefix("10.74.12.0/24"),
	}
)

// checkEnhancedRefreshCountFRR proves that the routes-received count of a peer
// follows an RFC 7313 enhanced route refresh FRR answers, and that the
// refresh never makes an `installed` family refuse an UPDATE at its maximum.
//
// FRR 10.7.1 sends 10 routes; the outbound route-map then gains a deny for 3
// of them, which with `bgp route-map delay-timer 0` re-announces nothing; Ze
// asks FRR for a route refresh, and FRR answers with a BoRR, an explicit
// withdrawal of each denied route, the 7 others again, and an EoRR
// (bgp_route_refresh_receive, subgroup_announce_table,
// bgp_adj_out_unset_subgroup, bgp_generate_updgrp_packets). Ze's
// routes-received must then equal FRR's own advertised count, 7, and after
// FRR originates 3 more permitted routes, 10, the family's maximum, with the
// one session never torn down. The capture is judged whatever the stages
// answered, so a red names the Cease or the closed session a stage only timed
// out on.
func checkEnhancedRefreshCountFRR(ctx context.Context, check *interoplab.CheckContext) error {
	if !check.Network.IPv4.IsValid() {
		return errors.New("enhanced refresh count lab has no selected IPv4 network")
	}
	ze := networkHostAddress(check.Network, 2)
	frr := networkHostAddress(check.Network, 3)
	stages := runEnhancedRefreshCountStages(ctx, check, ze, frr)
	if stages == nil {
		stages = waitEnhancedRefreshExchange(ctx, func(probe context.Context) ([]*delayOpenConnection, error) {
			return readEnhancedRefreshHistory(probe, check.Lab, ze, frr)
		})
	}
	return errors.Join(stages, judgeEnhancedRefreshCountCapture(ctx, check.Lab, ze, frr))
}

// waitEnhancedRefreshExchange waits until the capture that read answers holds
// the whole exchange the judge requires. Ze counting a route does not mean the
// capture holds its UPDATE: the kernel hands tcpdump its packets up to a second
// late, and stopping tcpdump before that leaves them out of the file. This
// proves presence only: the stopped capture decides what FRR did not send.
func waitEnhancedRefreshExchange(ctx context.Context, read func(context.Context) ([]*delayOpenConnection, error)) error {
	var verdict error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: 20 * time.Second, Interval: 500 * time.Millisecond, Description: "the whole refresh exchange captured"},
		func(probe context.Context) (bool, error) {
			history, err := read(probe)
			if err != nil {
				return false, err
			}
			verdict = requireEnhancedRefreshCountExchange(history[0].Ze, history[0].FRR)
			return verdict == nil, nil
		},
		func(whole bool) bool { return whole })
	if err == nil {
		return nil
	}
	if verdict == nil {
		return err
	}
	return fmt.Errorf("%w: %w", err, verdict)
}

func runEnhancedRefreshCountStages(ctx context.Context, check *interoplab.CheckContext, ze, frr string) error {
	session := operation{kind: opFRRSession, argument: ze}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return err
	}
	initial := uint64(len(enhancedRefreshKept) + len(enhancedRefreshDenied))
	if err := waitEnhancedRefreshCounts(ctx, check.Lab, ze, frr, initial, "the routes FRR originates"); err != nil {
		return fmt.Errorf("assertion 1: %w", err)
	}
	if err := configureFRR(ctx, check.Lab, "route-map TO-ZE deny 10", "match ip address prefix-list REFRESH-DENIED"); err != nil {
		return fmt.Errorf("assertion 2: deny the refresh prefixes: %w", err)
	}
	var request textbuf.Buffer
	command := zeCommand(request.Str("request bgp reset peer-group soft in ").Str(enhancedRefreshCountGroup).Str(" ipv4 unicast").String())
	answer, err := check.Lab.Query(ctx, "ze", command, queryEnvironment("ze", command))
	if err != nil {
		return fmt.Errorf("assertion 3: Ze route refresh request: %w", err)
	}
	if err := enhancedRefreshRequested(answer, frr); err != nil {
		return fmt.Errorf("assertion 3: %w", err)
	}
	if err := waitEnhancedRefreshEoRR(ctx, check.Lab, ze, frr); err != nil {
		return fmt.Errorf("assertion 4: %w", err)
	}
	if err := waitEnhancedRefreshCounts(ctx, check.Lab, ze, frr, uint64(len(enhancedRefreshKept)), "the routes FRR re-sent inside the refresh"); err != nil {
		return fmt.Errorf("assertion 5: %w", err)
	}
	networks := []string{frrRouterBGP65002, frrAddressFamilyIPv4Unicast}
	for _, prefix := range enhancedRefreshAdded {
		networks = append(networks, "network "+prefix.String())
	}
	if err := configureFRR(ctx, check.Lab, networks...); err != nil {
		return fmt.Errorf("assertion 6: originate the added prefixes: %w", err)
	}
	if err := waitEnhancedRefreshCounts(ctx, check.Lab, ze, frr, enhancedRefreshCountMaximum, "the family's maximum"); err != nil {
		return fmt.Errorf("assertion 6: %w", err)
	}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fmt.Errorf("assertion 7: %w", err)
	}
	return nil
}

// configureFRR applies configuration lines to FRR in one vtysh session, under
// `configure terminal`, and refuses a command vtysh did not accept.
func configureFRR(ctx context.Context, lab interoplab.CheckerLab, lines ...string) error {
	argv := make([]string, 0, 3+2*len(lines))
	argv = append(argv, cmdVtysh, "-c", frrConfigureTerminal)
	for _, line := range lines {
		argv = append(argv, "-c", line)
	}
	result, err := lab.Exec(ctx, peerFRR, argv, nil)
	if err != nil {
		return err
	}
	if result.ExitCode != 0 {
		return fmt.Errorf("vtysh exited %d: stdout=%q stderr=%q", result.ExitCode, result.Stdout, result.Stderr)
	}
	return nil
}

// waitEnhancedRefreshCounts waits until Ze's routes-received for FRR and FRR's
// own count of the routes it advertises to Ze both equal want, on the first
// and only Established session.
func waitEnhancedRefreshCounts(ctx context.Context, lab interoplab.CheckerLab, ze, frr string, want uint64, what string) error {
	zeQuery := zeCommand("show bgp peer")
	frrQuery := []string{cmdVtysh, "-c", "show bgp ipv4 unicast neighbors " + ze + " advertised-routes json"}
	var description textbuf.Buffer
	description.Str("routes-received ").Uint(want).Str(", ").Str(what).Str(", equal to FRR's advertised count")
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: 60 * time.Second, Interval: time.Second, Description: description.String()},
		func(probe context.Context) (enhancedRefreshCounts, error) {
			zeAnswer, err := lab.Query(probe, "ze", zeQuery, queryEnvironment("ze", zeQuery))
			if err != nil {
				return enhancedRefreshCounts{}, err
			}
			row, err := decodeEnhancedRefreshZeRow(zeAnswer, frr)
			if err != nil {
				return enhancedRefreshCounts{}, err
			}
			frrAnswer, err := lab.Query(probe, peerFRR, frrQuery, nil)
			if err != nil {
				return enhancedRefreshCounts{}, err
			}
			advertised, err := decodeFRRAdvertisedCount(frrAnswer)
			if err != nil {
				return enhancedRefreshCounts{}, err
			}
			return enhancedRefreshCounts{Ze: row, FRRAdvertised: advertised}, nil
		},
		func(counts enhancedRefreshCounts) bool { return counts.verdict(want) == nil })
	return err
}

// readEnhancedRefreshHistory decodes the capture of the one BGP connection
// between Ze and FRR, as far as tcpdump has written it.
func readEnhancedRefreshHistory(ctx context.Context, lab interoplab.CheckerLab, ze, frr string) ([]*delayOpenConnection, error) {
	text, err := lab.Query(ctx, "ze", []string{cmdBase64, enhancedRefreshCapture.file()}, nil)
	if err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
	if err != nil {
		return nil, err
	}
	history, err := delayOpenHistory(raw, netip.MustParseAddr(ze))
	if err != nil {
		return nil, err
	}
	if len(history) == 0 {
		return nil, errors.New("the refresh capture holds no BGP connection")
	}
	if history[0].Flow.TargetAddr != netip.MustParseAddr(frr) {
		return nil, fmt.Errorf("the captured session connected to %s, want FRR at %s", history[0].Flow.TargetAddr, frr)
	}
	return history, nil
}

// waitEnhancedRefreshEoRR waits until the capture holds FRR's EoRR, so the
// prefixes FRR originates next cannot fall inside the refresh bracket.
func waitEnhancedRefreshEoRR(ctx context.Context, lab interoplab.CheckerLab, ze, frr string) error {
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: 30 * time.Second, Interval: 500 * time.Millisecond, Description: "FRR EoRR captured"},
		func(probe context.Context) (bool, error) {
			history, err := readEnhancedRefreshHistory(probe, lab, ze, frr)
			if err != nil {
				return false, err
			}
			return enhancedRefreshEoRRSent(history[0].FRR)
		},
		func(sent bool) bool { return sent })
	return err
}

// judgeEnhancedRefreshCountCapture stops tcpdump, proves it lost no packet,
// and judges the whole captured session.
func judgeEnhancedRefreshCountCapture(ctx context.Context, lab interoplab.CheckerLab, ze, frr string) error {
	if _, err := lab.Exec(ctx, "ze", stopPacketCaptureCommand(), nil); err != nil {
		return err
	}
	if err := enhancedRefreshCapture.waitCompleted(ctx, lab, "ze", "0", 5*time.Second); err != nil {
		return err
	}
	log, err := lab.Query(ctx, "ze", []string{cmdCat, enhancedRefreshCapture.log()}, nil)
	if err != nil {
		return err
	}
	packets, err := packetCaptureComplete(log, enhancedRefreshCapture.packets)
	if err != nil {
		return err
	}
	history, err := readEnhancedRefreshHistory(ctx, lab, ze, frr)
	if err != nil {
		return err
	}
	connection := history[0]
	// The exchange is judged first: a Cease inside the refresh is the cause of
	// the closed connection and of any reconnection after it.
	if err := requireEnhancedRefreshCountExchange(connection.Ze, connection.FRR); err != nil {
		return fmt.Errorf("assertion 8: %w", err)
	}
	if len(history) != 1 {
		return fmt.Errorf("assertion 8: the refresh capture holds %d TCP connections, want the one session", len(history))
	}
	if !connection.Closed.IsZero() {
		return fmt.Errorf("assertion 8: the session closed at %s", connection.Closed)
	}
	if connection.Packets != packets {
		return fmt.Errorf("assertion 8: tcpdump reported %d packets but the decoded history holds %d", packets, connection.Packets)
	}
	return nil
}
