// Design: docs/architecture/testing/interop.md -- concurrent state validation.
// Related: checkers.go -- registry entry for the load scenario.
package bgp

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	ribLoadRoutes  = 256
	ribLoadWalkers = 8
	ribLoadWindow  = 45 * time.Second
)

var specialCheckers = map[string]interoplab.Checker{
	rpkiReloadScenario:                         checkRPKIPolicyReload,
	ospfVirtualLinkScenario:                    checkOSPFVirtualLink,
	ospfv3VirtualLinkScenario:                  checkOSPFVirtualLink,
	"bfd-frr":                                  checkBFDFailover,
	bfdLinkLocalScenario:                       checkBFDLinkLocal,
	ldpKeepaliveExpiryScenario:                 checkLDPKeepaliveExpiry,
	ldpInitUnknownTLVScenario:                  checkLDPInitUnknownTLV,
	ldpBackoffClearScenario:                    checkLDPBackoffClear,
	rapidReconnectScenario:                     checkRapidReconnectInitialSync,
	bfdProfileEditScenario:                     checkBFDProfileEditLive,
	attachReceiveOnlyLiveScenario:              checkAttachReceiveOnlyLive,
	bfdEnableLiveScenario:                      checkBFDEnableLive,
	bfdDynamicEnableLiveScenario:               checkBFDDynamicEnableLive,
	"frr-software-version":                     checkSoftwareVersionFRR,
	"show-rib-under-frr-load":                  checkShowRIBUnderFRRLoad,
	"bgp-addpath-rail-agreement-speaker":       checkAddPathRailAgreement,
	"bgp-addpath-readvertise-collision-frr":    checkAddPathReadvertiseCollision,
	routeServerReplacementScenario:             checkRouteServerReplacement,
	pathsLimitScenario:                         checkPathsLimitFRR,
	clusterListScenario:                        checkClusterListLengthTieBreak,
	"bgp-attribute-default-localpref-gobgp":    checkAttributeDefaultLocalPref,
	"bgp-local-pref-strip-gobgp":               checkLocalPrefStrip,
	"bgp-med-across-as-gobgp":                  checkMEDAcrossAS,
	scenarioRPKIOVEBGPBoundary:                 checkRPKIOVEBGPBoundary,
	"bgp-med-increment-gobgp":                  checkMEDIncrementFromRouteValue,
	"bgp-med-remove-configured-gobgp":          checkMEDRemovalConfiguration,
	scenarioWireEditAPIOriginBIRD:              checkWireEditAPIOriginBIRD,
	"bgp-relay-withdraw-reflector-frr":         checkReflectorWithdrawal,
	"bgp-relay-withdraw-shape-frr":             checkRelayWithdrawalShape,
	"bgp-linklocal-only-multihop-withdraw-frr": checkLinkLocalOnlyMultihopWithdraw,
	labeledWithdrawScenario:                    checkLabeledWithdrawCompatibility,
	vpnWithheldScenario:                        checkVPNWithheldWithdraw,
	"bgp-rfc2545-linklocal-nexthop-frr":        checkRFC2545NextHops,
	scenarioVPNFRR:                             checkVPNFRR,
	"bgp-rfc7606-relay-shape-frr":              checkRFC7606MixedUpdate,
	"bgp-rfc7606-typed-nlri-discard":           checkRFC7606TypedNLRIDiscard,
	mupDSDGoBGPScenario:                        checkMUPDSDGoBGP,
	"bgp-rfc7999-blackhole-frr":                checkRFC7999Blackhole,
	"bgp-role-otc-withdraw-frr":                checkOTCWithdrawal,
	// The same FRR assertions with bgp-role forked: only ze.conf's plugin block
	// differs, so one checker judges both (failures name the internal scenario).
	"bgp-role-otc-withdraw-frr-forked": checkOTCWithdrawal,
	"bgp-route-server-frr":             checkRouteServerASPath,
	routeServerFilteredScenario:        checkRouteServerFilteredAdjRIBIn,
	"bgp-self-nexthop-withheld-frr":    checkSelfNextHopWithheld,
	srv6ResolvabilityScenario:          checkSRv6ResolvabilityFRR,
	"bgp-wellknown-noexport-frr":       checkNoExportBoundary,
	"bgp-holdtime-deadpeer-frr":        checkHoldtimeDeadPeer,
	"isis-max-metric-frr":              checkISISMaxLinkMetric,
	"isis-p2p-frr":                     checkISISDynamicHostname,
	"isis-per-level-hello-frr":         checkISISPerLevelHelloTimers,
	"isis-purge-reorig-frr":            checkISISOwnLSPPurge,
	"no-family-peer-eor-frr":           checkNoFamilyEndOfRIB,
	"ospf-lfa-frr":                     checkOSPFLFA,
	"ospf-stub-nssa-frr":               checkNSSADefault,
	"ospf-ti-lfa-frr":                  checkOSPFTILFA,
	"ospf-te-frr":                      checkOSPFTEBGPLS,
	"ospf-te-interas-frr":              checkOSPFInterASBGPLS,
	"bgp-max-prefix-per-family-frr":    checkMaxPrefixPerFamily,
	"gtsm-related-icmp-ttl":            checkGTSMRelatedICMPTTL,
}

func checkBFDFailover(ctx context.Context, check *interoplab.CheckContext) (resultErr error) {
	if !check.Network.IPv4.IsValid() {
		return errors.New("BFD scenario has no selected IPv4 network")
	}
	neighbor := networkHostAddress(check.Network, 2)
	var command textbuf.Buffer
	session := []string{
		cmdVtysh,
		"-c",
		command.Str("show bgp neighbor ").Str(neighbor).String(),
	}
	if err := waitContains(ctx, check.Lab, peerFRR, session, 90*time.Second, "BGP state = Established"); err != nil {
		return err
	}
	if err := waitContains(ctx, check.Lab, peerFRR, []string{cmdVtysh, "-c", frrShowBFDPeers}, 90*time.Second, neighbor, bfdStatusUp); err != nil {
		return err
	}

	// Status up is reached at the slow-start intervals: RFC 5880 Section 6.8.3
	// keeps bfd.DesiredMinTxInterval at one second or more until Up, and the
	// Poll Sequence that moves both ends to the configured 300ms runs after
	// it. A break before that Poll completes measures a 3s slow-start
	// Detection Time against a budget sized for the 900ms operating one, so
	// the break waits until ze advertises its configured intervals to FRR.
	var jsonCommand textbuf.Buffer
	operating := []string{cmdVtysh, "-c", jsonCommand.Str("show bfd peer ").Str(neighbor).Str(" json").String()}
	if err := waitJSONFields(ctx, check.Lab, peerFRR, operating, 30*time.Second, bfdOperatingTimers, nil); err != nil {
		return fmt.Errorf("BFD never left the slow-start intervals: %w", err)
	}

	// The timers both ends negotiated, read before the break, so a teardown
	// over budget names its cause rather than only a number.
	var peerCommand textbuf.Buffer
	timers, err := check.Lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", peerCommand.Str("show bfd peer ").Str(neighbor).String()}, nil)
	if err != nil {
		return fmt.Errorf("read BFD timers: %w", err)
	}

	// FRR's reset counter, read before the break. ze's Cease takes the session
	// down and FRR reconnects at once, since BFD gates nothing on FRR's side,
	// so the down window can be shorter than one probe: a sampled state of
	// Established proves nothing, and the counter moving does.
	before, err := check.Lab.Query(ctx, peerFRR, session, nil)
	if err != nil {
		return fmt.Errorf("read BGP resets: %w", err)
	}
	droppedBefore, ok := bgpConnectionsDropped(before)
	if !ok {
		return fmt.Errorf("FRR reports no dropped-connection count:\n%s", strings.TrimSpace(before))
	}

	// ze's own record of BFD Down Ceases, read before the break, so only a
	// Cease logged after it counts as the one this break caused.
	logsBefore, err := check.Lab.Logs(ctx, "ze", bfdLogLinesMax)
	if err != nil {
		return fmt.Errorf("read ze log before the BFD break: %w", err)
	}
	if !logsBefore.Available {
		return errors.New("ze's log is not readable, so a BFD Down Cease could not be tied to the break")
	}

	// The break is ze's inbound BFD Control traffic, dropped in a table of
	// ze's own container, so ze's detection timer is what expires and ze is
	// what tears the session down. The FRR image ships no iptables, and the
	// table is outside the ze_ prefix, so ze's firewall never sweeps it.
	started := time.Now()
	for _, argv := range [][]string{
		{cmdNft, nftActionAdd, nftObjectTable, nftFamilyInet, bfdLabTable},
		{cmdNft, nftActionAdd, nftObjectChain, nftFamilyInet, bfdLabTable, bfdLabChain, "{ type filter hook input priority -300; policy accept; }"},
		{cmdNft, nftActionAdd, nftObjectRule, nftFamilyInet, bfdLabTable, bfdLabChain, nftProtocolUDP, "dport", bfdControlPort, "drop"},
	} {
		if _, err := check.Lab.Exec(ctx, "ze", argv, nil); err != nil {
			return fmt.Errorf("drop BFD traffic: %w", err)
		}
	}
	restored := false
	restore := []string{cmdNft, nftActionDelete, nftObjectTable, nftFamilyInet, bfdLabTable}
	defer func() {
		if restored {
			return
		}
		_, restoreErr := check.Lab.Exec(context.WithoutCancel(ctx), "ze", restore, nil)
		if restoreErr != nil && resultErr == nil {
			resultErr = fmt.Errorf("restore BFD traffic: %w", restoreErr)
		}
	}()

	reset, report, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     5 * time.Second,
		Interval:    100 * time.Millisecond,
		Description: "BGP teardown after BFD failure",
	}, func(probeCtx context.Context) (string, error) {
		return check.Lab.Query(probeCtx, peerFRR, session, nil)
	}, func(output string) bool {
		return bgpSessionReset(output, droppedBefore)
	})
	if err != nil {
		after, queryErr := check.Lab.Query(ctx, peerFRR, operating, nil)
		if queryErr != nil {
			after = queryErr.Error()
		}
		return fmt.Errorf("BGP session not reset 5.0s after BFD link break; FRR BFD peer before the break:\n%s\nand after it:\n%s",
			strings.TrimSpace(timers), strings.TrimSpace(after))
	}
	elapsed := time.Since(started)
	elapsed = max(elapsed, report.Elapsed)
	if err := requireBFDTeardownBudget(elapsed); err != nil {
		return fmt.Errorf("%w; FRR BFD peer before the break:\n%s", err, strings.TrimSpace(timers))
	}
	// The reset has to be the one BFD caused: ze's Cease with subcode BFD Down
	// (RFC 9384), and not a reset some other fault produced inside the window.
	// FRR's neighbor view forgets the reason once the session is back up, so
	// the evidence is ze's own record of the NOTIFICATION it sent.
	logs, err := check.Lab.Logs(ctx, "ze", bfdLogLinesMax)
	if err != nil {
		return fmt.Errorf("read ze log for the BFD Down Cease: %w", err)
	}
	if !logs.Available {
		return fmt.Errorf("BGP reset, but ze's log is not readable, so its cause is unproven; FRR shows:\n%s", strings.TrimSpace(reset))
	}
	if !bfdCeaseLoggedSince(logsBefore.Text, logs.Text) {
		return fmt.Errorf("BGP reset, but ze logged no BFD Down Cease after the break; FRR shows:\n%s", strings.TrimSpace(reset))
	}
	if _, err := check.Lab.Exec(ctx, "ze", restore, nil); err != nil {
		return fmt.Errorf("restore BFD traffic: %w", err)
	}
	restored = true
	return nil
}

// bfdOperatingTimers are the session state and the intervals ze's profile
// "fast" configures, in the milliseconds FRR reports them in, as FRR reads
// them from ze's packets.
var bfdOperatingTimers = map[string]string{
	"status":                   "up",
	"remote-receive-interval":  "300",
	"remote-transmit-interval": "300",
}

// bfdCeaseLog is the field ze's session log writes when it sends a Cease
// NOTIFICATION with subcode 10, BFD Down.
const bfdCeaseLog = `subcode="BFD Down"`

// bfdLogLinesMax bounds each read of ze's log in the BFD scenario. The whole
// scenario logs a few hundred lines, so both reads hold every Cease ze sent,
// and the count comparison in bfdCeaseLoggedSince sees the complete history.
const bfdLogLinesMax = 20000

// bfdCeaseLoggedSince reports whether ze logged a BFD Down Cease after the
// log was read as before: after holds more of them than before did. A Cease
// logged before the break appears in both reads, so it cannot pass.
func bfdCeaseLoggedSince(before, after string) bool {
	return strings.Count(after, bfdCeaseLog) > strings.Count(before, bfdCeaseLog)
}

var bgpDroppedPattern = regexp.MustCompile(`Connections established \d+; dropped (\d+)`)

// bgpConnectionsDropped reads FRR's count of dropped BGP connections from
// `show bgp neighbor`, and reports false when the line is absent.
func bgpConnectionsDropped(output string) (int, bool) {
	match := bgpDroppedPattern.FindStringSubmatch(output)
	if match == nil {
		return 0, false
	}
	dropped, err := strconv.Atoi(match[1])
	if err != nil {
		return 0, false
	}
	return dropped, true
}

// bgpSessionReset reports whether the session went down since the count
// droppedBefore was read: it is down now, or it went down and came back.
func bgpSessionReset(output string, droppedBefore int) bool {
	if !strings.Contains(output, "BGP state = Established") {
		return true
	}
	dropped, ok := bgpConnectionsDropped(output)
	if !ok {
		return false
	}
	return dropped > droppedBefore
}

func requireBFDTeardownBudget(elapsed time.Duration) error {
	if elapsed >= 2*time.Second {
		return fmt.Errorf("BGP teardown took %.3fs, expected < 2.0s", elapsed.Seconds())
	}
	return nil
}

// RFC requirement: RFC4456-8-1 positive -- Ze sets ORIGINATOR_ID on a route it reflects between two clients, observed on the wire by the receiving peer, so the identifier is set when a route IS reflected.
// RFC requirement: RFC4456-8-1 negative -- Ze creates no ORIGINATOR_ID on the withdrawal of that same route, asserted byte-exact on the wire, because the clause's condition ("reflects a route") is not met.
// RFC requirement: RFC4456-8-2 positive -- the same reflected route carries a CLUSTER_LIST, prepended with Ze's configured cluster-id.
// RFC requirement: RFC4456-8-2 negative -- and the withdrawal carries none, for the same reason, in the same byte-exact assertion.
func checkReflectorWithdrawal(ctx context.Context, check *interoplab.CheckContext) error {
	if !check.Network.IPv4.IsValid() {
		return errors.New("route-reflector scenario has no selected IPv4 network")
	}
	zeAddress := networkHostAddress(check.Network, 2)
	var command textbuf.Buffer
	session := []string{
		cmdVtysh,
		"-c",
		command.Str("show bgp neighbor ").Str(zeAddress).String(),
	}
	if err := waitContains(
		ctx,
		check.Lab,
		peerFRR,
		session,
		90*time.Second,
		"BGP state = Established",
	); err != nil {
		return err
	}
	originator, cluster := reflectorAttributeTokens(check.Network)
	logs, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     90 * time.Second,
		Interval:    2 * time.Second,
		Description: "reflected ORIGINATOR_ID and CLUSTER_LIST",
	}, func(probeCtx context.Context) (string, error) {
		answer, logErr := check.Lab.Logs(probeCtx, peerInject, 4000)
		if logErr != nil {
			return "", logErr
		}
		if !answer.Available {
			return "", errors.New("injector logs were not read")
		}
		return strings.ToUpper(answer.Text), nil
	}, func(output string) bool {
		return strings.Contains(output, originator) && strings.Contains(output, cluster)
	})
	if err != nil {
		return err
	}
	const withdrawal = ":02:0004180A14000000"
	if err := requireNoEarlyReflectorWithdrawal(logs); err != nil {
		return err
	}
	if _, err := check.Lab.Exec(ctx, peerFRR, []string{
		cmdVtysh, "-c", frrConfigureTerminal, "-c", "router bgp 65000",
		"-c", frrAddressFamilyIPv4Unicast, "-c", "no network 10.20.0.0/24",
	}, nil); err != nil {
		return err
	}
	if err := waitLogContains(ctx, check.Lab, peerInject, 90*time.Second, withdrawal); err != nil {
		return err
	}
	output, err := check.Lab.Query(ctx, peerFRR, session, nil)
	if err != nil {
		return err
	}
	if !strings.Contains(output, "BGP state = Established") {
		return interoplab.WithSearchedOutput(errors.New("FRR session dropped during the reflected withdrawal"), output)
	}
	return nil
}

func reflectorAttributeTokens(network interoplab.Network) (originator, cluster string) {
	octets := network.IPv4.Addr().As4()
	var token textbuf.Buffer
	originator = token.Str("800904").HexUpper(octets[:3]).Str("03").String()
	cluster = token.Reset().Str("800A04").HexUpper(octets[:3]).Str("02").String()
	return originator, cluster
}

func requireNoEarlyReflectorWithdrawal(logs string) error {
	if strings.Contains(strings.ToUpper(logs), ":02:0004180A14000000") {
		return interoplab.WithSearchedOutput(errors.New("withdraw-shaped UPDATE reached the peer before FRR was asked to withdraw"), logs)
	}
	return nil
}
func checkWireEditAPIOriginBIRD(ctx context.Context, check *interoplab.CheckContext) error {
	timeout, err := wireEditSessionTimeout(check)
	if err != nil {
		return err
	}
	if err := observerFailure(ctx, check.Lab); err != nil {
		return err
	}
	if err := waitContains(ctx, check.Lab, peerBIRD, []string{cmdBirdc, birdcShowProtocols}, timeout, birdZeProtocol, stateEstablished); err != nil {
		return err
	}
	var command textbuf.Buffer
	for _, prefix := range []string{"10.55.0.0/24", "10.55.1.0/24"} {
		argv := []string{
			cmdBirdc,
			command.Str("show route for ").Str(prefix).String(),
		}
		if err := waitContains(ctx, check.Lab, peerBIRD, argv, timeout, prefix); err != nil {
			return err
		}
		if err := checkBIRDAPICommunities(ctx, check.Lab, prefix); err != nil {
			return err
		}
		command.Reset()
	}
	if err := observerFailure(ctx, check.Lab); err != nil {
		return err
	}
	logs, err := check.Lab.Logs(ctx, peerBIRD, 2000)
	if err != nil {
		return err
	}
	if !logs.Available {
		return errors.New("BIRD logs were not read, so session stability was not measured")
	}
	const established = "ze_peer: State changed to up"
	if count := strings.Count(logs.Text, established); count != 1 {
		return interoplab.WithSearchedOutput(fmt.Errorf("BIRD session reached up %d times, expected exactly one", count), logs.Text)
	}
	return nil
}

func wireEditSessionTimeout(check *interoplab.CheckContext) (time.Duration, error) {
	data, err := os.ReadFile(filepath.Join(check.Source.Directory, "bird.conf"))
	if err != nil {
		return 0, fmt.Errorf("read BIRD establishment barrier: %w", err)
	}
	match := regexp.MustCompile(`(?m)^\s*connect delay time\s+(\d+)\s*;`).FindSubmatch(data)
	if len(match) != 2 {
		return 0, errors.New("bird.conf states no `connect delay time`; the queue-rail barrier is unmeasured")
	}
	delaySeconds, err := strconv.Atoi(string(match[1]))
	if err != nil {
		return 0, fmt.Errorf("parse BIRD establishment barrier: %w", err)
	}
	timeout := interoplab.ReadEnvironment(interoplab.EnvironmentOptions{}).SessionTimeout
	floor := time.Duration(delaySeconds+10) * time.Second
	if timeout < floor {
		return 0, fmt.Errorf("SESSION_TIMEOUT=%s cannot cover BIRD's %ds connect delay; minimum is %s", timeout, delaySeconds, floor)
	}
	return timeout, nil
}

func observerFailure(ctx context.Context, lab interoplab.CheckerLab) error {
	logs, err := lab.Logs(ctx, "ze", 2000)
	if err != nil {
		return err
	}
	if !logs.Available {
		return errors.New("ze logs were not read, so observer success was not measured")
	}
	for line := range strings.SplitSeq(logs.Text, "\n") {
		if strings.Contains(line, "ZE-OBSERVER-FAIL") {
			return fmt.Errorf("process plugin failed: %s", strings.TrimSpace(line))
		}
	}
	return nil
}

func checkBIRDAPICommunities(ctx context.Context, lab interoplab.CheckerLab, prefix string) error {
	var command textbuf.Buffer
	output, err := lab.Query(
		ctx,
		peerBIRD,
		[]string{
			cmdBirdc,
			command.Str("show route for ").Str(prefix).Str(" all").String(),
		},
		nil,
	)
	if err != nil {
		return err
	}
	if !strings.Contains(output, prefix) {
		return interoplab.WithSearchedOutput(fmt.Errorf("BIRD has no route dump for %s", prefix), output)
	}
	standard, standardOK := birdAttributeLine(output, "bgp_community:")
	if !standardOK {
		return fmt.Errorf("BIRD route %s has no bgp_community line", prefix)
	}
	if err := requireContains(standard, "(65001,100)", "(65001,200)"); err != nil {
		return fmt.Errorf("BIRD route %s standard communities: %w", prefix, err)
	}
	large, largeOK := birdAttributeLine(output, "bgp_large_community:")
	if !largeOK {
		return fmt.Errorf("BIRD route %s has no bgp_large_community line", prefix)
	}
	if err := requireContains(large, "(65001, 0, 1)"); err != nil {
		return fmt.Errorf("BIRD route %s large community: %w", prefix, err)
	}
	return nil
}

func birdAttributeLine(output, attribute string) (string, bool) {
	for line := range strings.SplitSeq(output, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), attribute) {
			return line, true
		}
	}
	return "", false
}
func checkMaxPrefixPerFamily(ctx context.Context, check *interoplab.CheckContext) error {
	if !check.Network.IPv4.IsValid() {
		return errors.New("max-prefix scenario has no selected IPv4 network")
	}
	neighbor := networkHostAddress(check.Network, 2)
	var command textbuf.Buffer
	session := []string{
		cmdVtysh,
		"-c",
		command.Str("show bgp neighbor ").Str(neighbor).String(),
	}
	if err := waitContains(ctx, check.Lab, peerFRR, session, 90*time.Second, "BGP state = Established"); err != nil {
		return err
	}
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     90 * time.Second,
		Interval:    time.Second,
		Description: "ipv4/unicast prefix-limit decision",
	}, func(probeCtx context.Context) (string, error) {
		logs, logErr := check.Lab.Logs(probeCtx, "ze", 200)
		if logErr != nil {
			return "", logErr
		}
		if !logs.Available {
			return "", errors.New("ze logs were not read")
		}
		for line := range strings.SplitSeq(logs.Text, "\n") {
			if strings.Contains(line, "prefix count exceeded maximum") {
				return line, nil
			}
		}
		return "", nil
	}, maxPrefixWarnOnlyDecision); err != nil {
		return err
	}

	deadline := time.NewTimer(20 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		output, err := check.Lab.Query(ctx, peerFRR, session, nil)
		if err != nil {
			return err
		}
		if !strings.Contains(output, "BGP state = Established") {
			return interoplab.WithSearchedOutput(errors.New("warn-only ipv4/unicast prefix limit tore the session down"), output)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return nil
		case <-ticker.C:
		}
	}
}

func maxPrefixWarnOnlyDecision(line string) bool {
	if strings.ContainsAny(line, "\r\n") {
		return false
	}
	return strings.Contains(line, "prefix count exceeded maximum") &&
		strings.Contains(line, "family=ipv4/unicast") &&
		strings.Contains(line, "teardown=false")
}

// The nft table, chain and rule that silence FRR toward ze: every segment ze
// sends FRR advertises a zero receive window. nftables fixes the TCP checksum,
// and the nft tool joins its arguments into one rule.
const (
	deadPeerLabTable   = "bgplab"
	deadPeerLabChain   = "output"
	deadPeerChainSpec  = "{ type filter hook output priority -300; policy accept; }"
	deadPeerZeroWindow = "tcp window set 0"
)

// checkHoldtimeDeadPeer brings the session up, silences FRR toward ze, and
// requires ze's hold timer to expire, ze to say so, FRR to record a RECEIVED
// Hold Timer Expired NOTIFICATION, and the session to come back.
//
// Why a zero window and not a frozen FRR: the two ends share one Hold Time (RFC
// 4271 Section 4.2 takes the smaller proposal), so an FRR frozen until ze's
// timer expired can be past its own when it wakes. Two of its threads then
// race. The I/O thread queues ze's unread KEEPALIVEs and NOTIFICATION, and the
// main thread runs the expired timer: FRR 10.7.1's bgp_holdtime_timer restarts
// the timer when the input queue holds a message, and otherwise ends in
// bgp_fsm_holdtime_expire, which sends FRR's own NOTIFICATION and records "BGP
// Notification send" without reading ze's. The frozen form passed on 2026-12-17
// and recorded "send" on 2026-12-18.
//
// A zero window advertised by ze leaves FRR's kernel holding its KEEPALIVEs
// while it still acknowledges ze's segments, which is what ze sees of a peer
// whose daemon died. FRR keeps reading ze's KEEPALIVEs and each restarts FRR's
// timer, so only ze's can expire and "BGP Notification receive" proves that ze
// tore the session down. checkLDPKeepaliveExpiry breaks an LDP session the same
// way, and says why dropping FRR's segments does not work.
func checkHoldtimeDeadPeer(ctx context.Context, check *interoplab.CheckContext) (resultErr error) {
	if !check.Network.IPv4.IsValid() {
		return errors.New("holdtime scenario has no selected IPv4 network")
	}
	neighbor := networkHostAddress(check.Network, 2)
	var command textbuf.Buffer
	session := []string{
		cmdVtysh,
		"-c",
		command.Str("show bgp neighbor ").Str(neighbor).String(),
	}
	if err := waitContains(
		ctx,
		check.Lab,
		peerFRR,
		session,
		90*time.Second,
		"BGP state = Established",
	); err != nil {
		return err
	}
	for _, argv := range [][]string{
		{cmdNft, nftActionAdd, nftObjectTable, nftFamilyInet, deadPeerLabTable},
		{cmdNft, nftActionAdd, nftObjectChain, nftFamilyInet, deadPeerLabTable, deadPeerLabChain, deadPeerChainSpec},
		{cmdNft, nftActionAdd, nftObjectRule, nftFamilyInet, deadPeerLabTable, deadPeerLabChain, "ip", nftFieldDaddr, networkHostAddress(check.Network, frrHostNumber), deadPeerZeroWindow},
	} {
		if _, err := check.Lab.Exec(ctx, "ze", argv, nil); err != nil {
			return fmt.Errorf("silence FRR toward ze: %w", err)
		}
	}
	restore := []string{cmdNft, nftActionDelete, nftObjectTable, nftFamilyInet, deadPeerLabTable}
	restored := false
	defer func() {
		if restored {
			return
		}
		_, restoreErr := check.Lab.Exec(context.WithoutCancel(ctx), "ze", restore, nil)
		if restoreErr != nil && resultErr == nil {
			resultErr = fmt.Errorf("let FRR speak to ze again during cleanup: %w", restoreErr)
		}
	}()
	// The short interval keeps the elapsed time judged below close to the
	// expiry: FRR can land one more KEEPALIVE before ze's next segment closes
	// the window, which already spends up to 3 s of the bound.
	_, report, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: 90 * time.Second, Interval: 250 * time.Millisecond, Description: "Hold Timer Expired NOTIFICATION"}, func(probeCtx context.Context) (string, error) {
		logs, logErr := check.Lab.Logs(probeCtx, "ze", 400)
		if logErr != nil {
			return "", logErr
		}
		if !logs.Available {
			return "", errors.New("ze logs were not read")
		}
		return logs.Text, nil
	}, holdNotificationSeen)
	if _, restoreErr := check.Lab.Exec(context.WithoutCancel(ctx), "ze", restore, nil); restoreErr != nil {
		return fmt.Errorf("let FRR speak to ze again: %w", restoreErr)
	}
	restored = true
	if err != nil {
		return err
	}
	if report.Elapsed < 6*time.Second || report.Elapsed >= 13500*time.Millisecond {
		return fmt.Errorf("hold timer expired after %s, expected 6s <= elapsed < 13.5s", report.Elapsed)
	}
	jsonSession := []string{
		cmdVtysh,
		"-c",
		command.Reset().Str("show bgp neighbor ").Str(neighbor).Str(" json").String(),
	}
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: 60 * time.Second, Interval: time.Second, Description: "FRR received Hold Timer Expired"}, func(probeCtx context.Context) (map[string]any, error) {
		output, queryErr := check.Lab.Query(probeCtx, peerFRR, jsonSession, nil)
		if queryErr != nil {
			return nil, queryErr
		}
		var document map[string]map[string]any
		if jsonErr := json.Unmarshal([]byte(output), &document); jsonErr != nil {
			return nil, jsonErr
		}
		return document[neighbor], nil
	}, frrReceivedHoldExpiry); err != nil {
		return err
	}
	return waitContains(
		ctx,
		check.Lab,
		peerFRR,
		session,
		90*time.Second,
		"BGP state = Established",
	)
}
func holdNotificationSeen(logs string) bool {
	for line := range strings.SplitSeq(logs, "\n") {
		lower := strings.ToLower(line)
		if strings.Contains(lower, "notification sent") && strings.Contains(lower, "hold timer expired") {
			return true
		}
	}
	return false
}

func frrReceivedHoldExpiry(peer map[string]any) bool {
	dueTo := strings.ToLower(fmt.Sprint(peer["lastResetDueTo"]))
	reason := strings.ToLower(fmt.Sprint(peer["lastNotificationReason"]))
	return strings.Contains(dueTo, "receive") && strings.Contains(reason, "hold timer expired")
}

type isisLSPRow struct {
	sequence uint64
	holdtime int
	pduLen   int
}

func checkISISOwnLSPPurge(ctx context.Context, check *interoplab.CheckContext) error {
	return checkISISOwnLSPPurgeWith(ctx, check, interoplab.SendFrameInContainer)
}

func checkISISOwnLSPPurgeWith(ctx context.Context, check *interoplab.CheckContext, send interoplab.FrameSender) error {
	if err := waitContains(ctx, check.Lab, peerFRR, []string{cmdVtysh, "-c", frrShowISISNeighbor}, 90*time.Second, "Up"); err != nil {
		return err
	}
	before, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: 60 * time.Second, Interval: time.Second, Description: "live Ze LSP before purge"}, func(probeCtx context.Context) (isisLSPRow, error) {
		return queryISISLSP(probeCtx, check.Lab)
	}, func(row isisLSPRow) bool { return row.holdtime > 0 && row.pduLen > isisPurgePDULength })
	if err != nil {
		return err
	}
	if before.sequence >= isisClaimedSequence {
		return fmt.Errorf("ze LSP sequence %d already reached purge claim %d", before.sequence, isisClaimedSequence)
	}
	if err := injectISISOwnLSPPurge(ctx, check.Lab, send); err != nil {
		return err
	}
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: 60 * time.Second, Interval: time.Second, Description: "Ze LSP re-originated above purge"}, func(probeCtx context.Context) (isisLSPRow, error) {
		return queryISISLSP(probeCtx, check.Lab)
	}, func(row isisLSPRow) bool {
		return row.sequence > isisClaimedSequence && row.holdtime > 0 && row.pduLen > isisPurgePDULength
	}); err != nil {
		return err
	}
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: 60 * time.Second, Interval: time.Second, Description: "Ze in FRR Level-1 topology"}, func(probeCtx context.Context) (string, error) {
		return check.Lab.Query(probeCtx, peerFRR, []string{cmdVtysh, "-c", "show isis topology level-1"}, nil)
	}, func(output string) bool {
		return strings.Contains(output, "ze-purge") || strings.Contains(output, "0000.0000.0002")
	}); err != nil {
		return err
	}
	stability := time.NewTimer(5 * time.Second)
	defer stability.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-stability.C:
	}
	output, err := check.Lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", frrShowISISNeighbor}, nil)
	if err != nil {
		return err
	}
	if !strings.Contains(output, "Up") {
		return interoplab.WithSearchedOutput(errors.New("the IS-IS adjacency dropped while answering the purge"), output)
	}
	return nil
}

func queryISISLSP(ctx context.Context, lab interoplab.CheckerLab) (isisLSPRow, error) {
	output, err := lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", frrShowISISDatabase}, nil)
	if err != nil {
		return isisLSPRow{}, err
	}
	for line := range strings.SplitSeq(output, "\n") {
		tokens := strings.Fields(line)
		if len(tokens) < 5 || (tokens[0] != "0000.0000.0002.00-00" && tokens[0] != "ze-purge.00-00") {
			continue
		}
		for index, token := range tokens {
			if len(token) != 10 || !strings.HasPrefix(token, "0x") {
				continue
			}
			sequence, parseErr := strconv.ParseUint(token[2:], 16, 32)
			if parseErr != nil || index < 1 || index+2 >= len(tokens) {
				continue
			}
			pduLen, pduErr := strconv.Atoi(tokens[index-1])
			if pduErr != nil {
				continue
			}
			holdToken := tokens[index+2]
			holdtime := 0
			if !strings.HasPrefix(holdToken, "(") {
				holdtime, parseErr = strconv.Atoi(holdToken)
				if parseErr != nil {
					continue
				}
			}
			return isisLSPRow{sequence: sequence, holdtime: holdtime, pduLen: pduLen}, nil
		}
	}
	return isisLSPRow{}, errors.New("FRR database has no parseable Ze LSP row")
}

// checkOSPFLFA and checkOSPFTILFA prove that Ze pre-computes a backup over the
// second link, and that it reaches FRR's loopback again once the first is cut.
// That recovery is OSPF's reconvergence, not local repair: no FIB writer
// activates a backup yet (spec-fib-lfa-backup-takeover).
func checkOSPFLFA(ctx context.Context, check *interoplab.CheckContext) error {
	return checkOSPFFastReroute(ctx, check, false)
}

func checkOSPFTILFA(ctx context.Context, check *interoplab.CheckContext) error {
	return checkOSPFFastReroute(ctx, check, true)
}

func checkOSPFFastReroute(ctx context.Context, check *interoplab.CheckContext, tiLFA bool) (resultErr error) {
	if !check.Network.IPv4.IsValid() {
		return errors.New("LFA scenario has no selected IPv4 network")
	}
	primary, err := check.Member(peerFRR, ospfFastReroutePrimaryLink)
	if err != nil {
		return err
	}
	backup, err := check.Member(peerFRR, ospfFastRerouteBackupLink)
	if err != nil {
		return err
	}
	var backupText textbuf.Buffer
	backupAddress := backupText.Addr(backup.IPv4).String()
	if err := waitContains(ctx, check.Lab, peerFRR, []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, 90*time.Second, ospfStateFull); err != nil {
		return err
	}
	if tiLFA {
		if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: 60 * time.Second, Interval: 2 * time.Second, Description: "TI-LFA SR programming"}, func(probeCtx context.Context) (map[string]any, error) {
			command := zeCommand("show ospf segment-routing")
			output, queryErr := check.Lab.Query(probeCtx, "ze", command, queryEnvironment("ze", command))
			if queryErr != nil {
				return nil, queryErr
			}
			var state map[string]any
			if jsonErr := json.Unmarshal([]byte(output), &state); jsonErr != nil {
				return nil, jsonErr
			}
			return state, nil
		}, func(state map[string]any) bool {
			var prefix textbuf.Buffer
			nodePrefix := prefix.Str(networkHostAddress(check.Network, 2)).Str("/32").String()
			return srProgrammedFor(state, nodePrefix)
		}); err != nil {
			return err
		}
	}
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: 60 * time.Second, Interval: 2 * time.Second, Description: "pre-computed fast-reroute backup"}, func(probeCtx context.Context) ([]map[string]any, error) {
		command := zeCommand(zeShowRIBOSPFFastReroute)
		output, queryErr := check.Lab.Query(probeCtx, "ze", command, queryEnvironment("ze", command))
		if queryErr != nil {
			return nil, queryErr
		}
		return ospfFastRerouteRows(output)
	}, func(rows []map[string]any) bool {
		return fastRerouteProtected(rows, backupAddress, tiLFA)
	}); err != nil {
		return err
	}
	// The cut is the declared primary alone. Both links are VLANs over eth0, so
	// taking eth0 down would cut the backup with it.
	if _, err := check.Lab.Exec(ctx, peerFRR, []string{"ip", ipObjectLink, ipActionSet, primary.Device, linkDown}, nil); err != nil {
		return err
	}
	restored := false
	defer func() {
		if restored {
			return
		}
		_, restoreErr := check.Lab.Exec(context.WithoutCancel(ctx), peerFRR, []string{"ip", ipObjectLink, ipActionSet, primary.Device, "up"}, nil)
		if restoreErr != nil && resultErr == nil {
			resultErr = fmt.Errorf("restore LFA primary link: %w", restoreErr)
		}
	}()
	failurePropagation := time.NewTimer(2 * time.Second)
	defer failurePropagation.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-failurePropagation.C:
	}
	if err := waitPingSuccess(ctx, check.Lab, "172.30.255.3", 12*time.Second); err != nil {
		return err
	}
	if _, err := check.Lab.Exec(ctx, peerFRR, []string{"ip", ipObjectLink, ipActionSet, primary.Device, "up"}, nil); err != nil {
		return err
	}
	restored = true
	return nil
}
func waitPingSuccess(ctx context.Context, lab interoplab.CheckerLab, address string, timeout time.Duration) error {
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: timeout, Interval: time.Second, Description: "LFA forwarding"}, func(probeCtx context.Context) (string, error) {
		return lab.Query(probeCtx, "ze", []string{cmdPing, "-c", "1", "-W", "1", address}, nil)
	}, func(output string) bool {
		return strings.Contains(output, "1 received") || strings.Contains(output, "1 packets received")
	})
	return err
}

func srProgrammed(state map[string]any) bool {
	return srProgrammedFor(state, "172.30.0.2/32")
}

func srProgrammedFor(state map[string]any, nodePrefix string) bool {
	enabled, _ := state["enabled"].(bool)
	if !enabled {
		return false
	}
	srgbOK := false
	for _, row := range anyRows(state["srgb"]) {
		if row["lower-bound"] == float64(16000) && row["upper-bound"] == float64(23999) {
			srgbOK = true
		}
	}
	sidOK := false
	for _, row := range anyRows(state["prefix-sids"]) {
		if row["prefix"] == nodePrefix && row["index"] == float64(200) {
			sidOK = true
		}
	}
	return srgbOK && sidOK
}

// zeShowRIBOSPF is Ze's OSPF route table: the ospf provider of show rib, which
// answers the routes every OSPFv2 and OSPFv3 engine computed, one row per
// primary next hop, each row naming its family, protocol and prefix.
const zeShowRIBOSPF = "show rib ospf"

// zeShowRIBOSPFFastReroute is Ze's OSPF route table with the backup SPF
// computed for each primary next hop, the backup fields under the row's
// attributes.
const zeShowRIBOSPFFastReroute = zeShowRIBOSPF + " | fast-reroute"

// ospfFastRerouteAnswer is the part of the show rib ospf | fast-reroute answer
// the LFA checker reads. Routes is a pointer so an answer with no routes list
// is told apart from an empty table.
type ospfFastRerouteAnswer struct {
	Routes *[]map[string]any `json:"routes"`
}

// ospfFastRerouteRows reads the show rib ospf | fast-reroute answer into its
// rows, refusing output that is not that answer rather than reading it as a
// table with no protected primary.
func ospfFastRerouteRows(output string) ([]map[string]any, error) {
	var answer ospfFastRerouteAnswer
	if err := json.Unmarshal([]byte(output), &answer); err != nil {
		return nil, errors.New("decode the " + zeShowRIBOSPFFastReroute + " answer: " + err.Error())
	}
	if answer.Routes == nil {
		return nil, errors.New("the " + zeShowRIBOSPFFastReroute + " answer holds no routes list: " + strings.TrimSpace(output))
	}
	return *answer.Routes, nil
}

// fastRerouteProtected answers whether a row of 172.30.255.3/32, one primary
// next hop of that route, is protected by the next hop backupAddress, and, when
// validateRepairLabels is set, whether every repair label of that backup is a
// 20-bit MPLS label (RFC 3032 Section 2.1).
func fastRerouteProtected(rows []map[string]any, backupAddress string, validateRepairLabels bool) bool {
	for _, row := range rows {
		if row["prefix"] != "172.30.255.3/32" {
			continue
		}
		attributes, _ := row["attributes"].(map[string]any)
		protected, _ := attributes["protected"].(bool)
		backup, _ := attributes["backup"].(string)
		if !protected {
			continue
		}
		if backup != backupAddress {
			continue
		}
		if validateRepairLabels {
			for _, label := range anyValues(attributes["repair-labels"]) {
				number, ok := label.(float64)
				if !ok {
					return false
				}
				if number < 0 {
					return false
				}
				if number > 0xfffff {
					return false
				}
			}
		}
		return true
	}
	return false
}

func anyRows(value any) []map[string]any {
	values, _ := value.([]any)
	rows := make([]map[string]any, 0, len(values))
	for _, value := range values {
		if row, ok := value.(map[string]any); ok {
			rows = append(rows, row)
		}
	}
	return rows
}

func anyValues(value any) []any {
	values, _ := value.([]any)
	return values
}

func checkAddPathRailAgreement(ctx context.Context, check *interoplab.CheckContext) error {
	if !check.Network.IPv4.IsValid() {
		return errors.New("ADD-PATH rail scenario has no selected IPv4 network")
	}
	speaker1 := networkHostAddress(check.Network, 10)
	speaker2 := networkHostAddress(check.Network, 11)
	if err := waitZePeerState(ctx, check.Lab, speaker1, 60*time.Second); err != nil {
		return err
	}
	zeAddress := networkHostAddress(check.Network, 2)
	if err := waitContainsFold(ctx, check.Lab, peerGoBGP, []string{cmdGoBGP, gobgpNeighbor, zeAddress}, 90*time.Second, peerStateEstablished); err != nil {
		return err
	}
	if _, err := check.Lab.Exec(ctx, peerGoBGP, []string{
		cmdGoBGP, gobgpGlobal, gobgpRIB, gobgpAdd, peerPrefixFirst, "-a", gobgpFamilyIPv4,
		gobgpNextHop, networkHostAddress(check.Network, 5),
	}, nil); err != nil {
		return err
	}
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: 90 * time.Second, Interval: time.Second, Description: "stored ADD-PATH route"}, func(probeCtx context.Context) (int, error) {
		return zeRIBCount(probeCtx, check.Lab)
	}, func(count int) bool { return count >= 1 }); err != nil {
		return err
	}
	state, err := zePeerState(ctx, check.Lab, speaker2)
	if err != nil {
		return err
	}
	if state == peerStateEstablished {
		return errors.New("speaker2 joined before the route was stored, so the replay rail was not exercised")
	}
	live, err := waitSpeakerUpdate(ctx, check.Lab, peerSpeaker, 150*time.Second)
	if err != nil {
		return err
	}
	replayed, err := waitSpeakerUpdate(ctx, check.Lab, peerSpeaker2, 150*time.Second)
	if err != nil {
		return err
	}
	if !bytes.Equal(live, replayed) {
		return fmt.Errorf("live and replay UPDATE bodies differ: live=%s replay=%s", hex.EncodeToString(live), hex.EncodeToString(replayed))
	}
	return nil
}

func waitZePeerState(ctx context.Context, lab interoplab.CheckerLab, address string, timeout time.Duration) error {
	var description textbuf.Buffer
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    2 * time.Second,
		Description: description.Str("ze peer ").Str(address).String(),
	}, func(probeCtx context.Context) (string, error) {
		return zePeerState(probeCtx, lab, address)
	}, func(state string) bool { return state == peerStateEstablished })
	return err
}

// zePeerState reads the peer lifecycle. Established in the session FSM can
// precede publication of the peer's encoding contexts and forwarding facts.
func zePeerState(ctx context.Context, lab interoplab.CheckerLab, address string) (string, error) {
	command := zeCommand("show bgp peer")
	output, err := lab.Query(ctx, "ze", command, queryEnvironment("ze", command))
	if err != nil {
		return "", err
	}
	type peerRow struct {
		Address   string `json:"address"`
		PeerState string `json:"peer-state"`
	}
	rows, err := decodeZePeerRows[peerRow](output)
	if err != nil {
		return "", fmt.Errorf("show bgp peer did not answer its peer rows: %w", err)
	}
	for _, peer := range rows {
		if peer.Address != address {
			continue
		}
		if peer.PeerState == "" {
			return "", fmt.Errorf("show bgp peer has no peer-state for %s", address)
		}
		return peer.PeerState, nil
	}
	return "absent", nil
}

func waitSpeakerUpdate(ctx context.Context, lab interoplab.CheckerLab, peer string, timeout time.Duration) ([]byte, error) {
	var description textbuf.Buffer
	output, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    3 * time.Second,
		Description: description.Str(peer).Str(" UPDATE verdict").String(),
	}, func(probeCtx context.Context) (string, error) {
		logs, logErr := lab.Logs(probeCtx, peer, 200)
		if logErr != nil {
			return "", logErr
		}
		if !logs.Available {
			return "", errors.New("speaker logs were not read")
		}
		return logs.Text, nil
	}, func(logs string) bool {
		return strings.Contains(logs, "result:")
	})
	if err != nil {
		return nil, err
	}
	return speakerRouteUpdate(output, peer)
}

func speakerRouteUpdate(logs, peer string) ([]byte, error) {
	if established, ok := logField(logs, fieldEstablished); !ok || established != logValueYes {
		return nil, fmt.Errorf("%s never reached Established with Ze", peer)
	}
	updates := speakerUpdateHexes(logs)
	if len(updates) != 1 {
		return nil, fmt.Errorf("%s logged %d route-bearing UPDATEs, expected exactly one", peer, len(updates))
	}
	body, err := hex.DecodeString(updates[0])
	if err != nil {
		return nil, fmt.Errorf("%s UPDATE is not hexadecimal: %w", peer, err)
	}
	nlri, err := updateNLRI(body)
	if err != nil {
		return nil, fmt.Errorf("%s UPDATE framing: %w", peer, err)
	}
	prefix := []byte{24, 10, 99, 0}
	if len(nlri) != 8 || !bytes.Equal(nlri[4:], prefix) {
		return nil, fmt.Errorf("%s NLRI %s is not four ADD-PATH identifier octets followed by %s", peer, hex.EncodeToString(nlri), hex.EncodeToString(prefix))
	}
	_ = binary.BigEndian.Uint32(nlri[:4])
	return body, nil
}

func updateNLRI(body []byte) ([]byte, error) {
	if len(body) < 4 {
		return nil, errors.New("body is shorter than the UPDATE length fields")
	}
	withdrawn := int(binary.BigEndian.Uint16(body[:2]))
	attributesOffset := 2 + withdrawn
	if attributesOffset+2 > len(body) {
		return nil, errors.New("withdrawn-routes length exceeds the UPDATE body")
	}
	attributes := int(binary.BigEndian.Uint16(body[attributesOffset : attributesOffset+2]))
	nlriOffset := attributesOffset + 2 + attributes
	if nlriOffset > len(body) {
		return nil, errors.New("path-attributes length exceeds the UPDATE body")
	}
	return body[nlriOffset:], nil
}

func speakerUpdateHexes(logs string) []string {
	const token = "note: update-hex:" // #nosec G101 -- protocol log marker, not an authentication credential.
	var updates []string
	for line := range strings.SplitSeq(logs, "\n") {
		_, update, found := strings.Cut(line, token)
		if found {
			updates = append(updates, strings.TrimSpace(update))
		}
	}
	return updates
}

func checkShowRIBUnderFRRLoad(ctx context.Context, check *interoplab.CheckContext) error {
	if !check.Network.IPv4.IsValid() {
		return errors.New("load scenario has no selected IPv4 network")
	}
	neighbor := networkHostAddress(check.Network, 2)
	var command textbuf.Buffer
	session := []string{
		cmdVtysh,
		"-c",
		command.Str("show bgp neighbor ").Str(neighbor).String(),
	}
	if err := waitContains(
		ctx,
		check.Lab,
		peerFRR,
		session,
		90*time.Second,
		"BGP state = Established",
	); err != nil {
		return err
	}
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: 90 * time.Second, Interval: time.Second, Description: "ze RIB reaching 256 routes"}, func(probeCtx context.Context) (int, error) {
		return zeRIBCount(probeCtx, check.Lab)
	}, func(count int) bool { return count >= ribLoadRoutes }); err != nil {
		return err
	}
	count, err := zeRIBDocumentCount(ctx, check.Lab)
	if err != nil {
		return err
	}
	if count < ribLoadRoutes {
		return fmt.Errorf("show rib bgp | sent-received dumped %d routes, expected at least %d", count, ribLoadRoutes)
	}
	rows, err := zeRIBBestRows(ctx, check.Lab)
	if err != nil {
		return err
	}
	if rows != 50 {
		return fmt.Errorf("show rib bgp | best | first 50 carried %d rows, expected 50", rows)
	}

	counts, walks, err := runRIBLoad(ctx, check.Lab)
	if err != nil {
		return err
	}
	if walks == 0 {
		return errors.New("no RIB walk answered while FRR changed the table")
	}
	if len(counts) < 2 {
		return fmt.Errorf("every RIB count walk saw the same route total %v", counts)
	}
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: 90 * time.Second, Interval: time.Second, Description: "ze RIB returning to 256 routes"}, func(probeCtx context.Context) (int, error) {
		return zeRIBCount(probeCtx, check.Lab)
	}, func(count int) bool { return count >= ribLoadRoutes }); err != nil {
		return err
	}
	return waitContains(
		ctx,
		check.Lab,
		peerFRR,
		session,
		90*time.Second,
		"BGP state = Established",
	)
}

func runRIBLoad(ctx context.Context, lab interoplab.CheckerLab) (map[int]struct{}, uint64, error) {
	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	timer := time.NewTimer(ribLoadWindow)
	defer timer.Stop()

	errorsFound := make(chan error, ribLoadWalkers+1)
	var group sync.WaitGroup
	var countsMu sync.Mutex
	counts := make(map[int]struct{})
	var walks atomic.Uint64
	var stop atomic.Bool

	// Every worker is bounded by the timer and workerCtx. This function MUST
	// stop and wait for all workers before it returns, so no checker query
	// outlives its scenario.
	group.Go(func() {
		enabled := false
		for !stop.Load() && workerCtx.Err() == nil {
			if err := setFRRRedistribution(workerCtx, lab, enabled); err != nil {
				recordLoadError(errorsFound, err)
				cancel()
				return
			}
			enabled = !enabled
		}
	})
	for walker := range ribLoadWalkers {
		document := walker == 0
		group.Go(func() {
			for !stop.Load() && workerCtx.Err() == nil {
				if document {
					if _, err := zeRIBDocumentCount(workerCtx, lab); err != nil {
						recordLoadError(errorsFound, err)
						cancel()
						return
					}
					walks.Add(1)
					continue
				}
				count, err := zeRIBCount(workerCtx, lab)
				if err != nil {
					recordLoadError(errorsFound, err)
					cancel()
					return
				}
				countsMu.Lock()
				counts[count] = struct{}{}
				countsMu.Unlock()
				walks.Add(1)
			}
		})
	}

	var workerErr error
	select {
	case <-timer.C:
		stop.Store(true)
		cancel()
	case workerErr = <-errorsFound:
		cancel()
	case <-ctx.Done():
		workerErr = ctx.Err()
		cancel()
	}
	group.Wait()
	if workerErr != nil {
		return nil, walks.Load(), workerErr
	}
	if err := setFRRRedistribution(ctx, lab, true); err != nil {
		return nil, walks.Load(), err
	}
	return counts, walks.Load(), nil
}

func recordLoadError(destination chan<- error, err error) {
	select {
	case destination <- err:
	default:
	}
}

func setFRRRedistribution(ctx context.Context, lab interoplab.CheckerLab, enabled bool) error {
	verb := "no redistribute static"
	if enabled {
		verb = "redistribute static"
	}
	_, err := lab.Exec(ctx, peerFRR, []string{
		cmdVtysh, "-c", frrConfigureTerminal, "-c", frrRouterBGP65002,
		"-c", frrAddressFamilyIPv4Unicast, "-c", verb,
	}, nil)
	return err
}

func zeRIBCount(ctx context.Context, lab interoplab.CheckerLab) (int, error) {
	output, err := lab.Query(ctx, "ze", zeCommand("show rib bgp | sent-received | count"), queryEnvironment("ze", zeCommand("show rib bgp | sent-received | count")))
	if err != nil {
		return 0, err
	}
	var answer struct {
		Count json.Number `json:"count"`
	}
	if err := json.Unmarshal([]byte(output), &answer); err != nil {
		return 0, fmt.Errorf("show rib bgp | sent-received | count did not answer JSON: %w", err)
	}
	if answer.Count == "" {
		return 0, errors.New("show rib bgp | sent-received | count answered without a count field")
	}
	count, err := strconv.Atoi(answer.Count.String())
	if err != nil {
		return 0, fmt.Errorf("show rib bgp | sent-received | count is not an integer: %w", err)
	}
	return count, nil
}

func zeRIBDocumentCount(ctx context.Context, lab interoplab.CheckerLab) (int, error) {
	command := zeCommand("show rib bgp | sent-received")
	output, err := lab.Query(ctx, "ze", command, queryEnvironment("ze", command))
	if err != nil {
		return 0, err
	}
	// One row per route, from every peer and in both directions (showRows,
	// internal/component/bgp/plugins/rib).
	var rows []json.RawMessage
	if err := decodeZePipedRows(output, zeRIBRowsKey, zePipeSentReceived, &rows); err != nil {
		return 0, fmt.Errorf("show rib bgp | sent-received did not answer its rows: %w", err)
	}
	return len(rows), nil
}

func zeRIBBestRows(ctx context.Context, lab interoplab.CheckerLab) (int, error) {
	command := zeCommand("show rib bgp | best | first 50")
	output, err := lab.Query(ctx, "ze", command, queryEnvironment("ze", command))
	if err != nil {
		return 0, err
	}
	var rows []struct {
		Prefix string `json:"prefix"`
	}
	if err := decodeZePipedRows(output, zeRIBRowsKey, zePipeFirst, &rows); err != nil {
		return 0, fmt.Errorf("show rib bgp | best | first 50 did not answer rows: %w", err)
	}
	for _, row := range rows {
		if row.Prefix == "" {
			return 0, errors.New("show rib bgp | best answered a row without a prefix")
		}
	}
	return len(rows), nil
}

// checkMEDIncrementFromRouteValue proves `increment { med 50 }` computes from
// the metric the route arrived with, judged at a foreign RIB.
//
// A policy statement rule compiles `increment { med 50 }` in process
// (policychain/statement.go), and the policy chain resolves it against the
// route's own metric. A resolution that misses that metric starts the arithmetic
// from the RFC 4271 Section 9.1.2.2 absent base of 0, so the increment writes
// 50 where the route carried 100.
// The three outcomes are three different numbers, which is why the injected
// metric is 100 rather than 0: 150 is the arithmetic on the route's value, 50
// is the arithmetic on a substituted base, and 100 is no arithmetic at all.
//
// This is not an RFC carrier. `increment` is a ze policy operation, and the
// only RFC text in reach is the absent base the arithmetic must NOT use here.
func checkMEDIncrementFromRouteValue(ctx context.Context, check *interoplab.CheckContext) error {
	const (
		name = "bgp-med-increment-gobgp"
		// inject.msg announces both prefixes with MULTI_EXIT_DISC 100. Only this
		// one carries community 65005:1, which is the condition the INC-MED
		// import policy matches.
		incrementedPrefix = "10.63.0.0/24"
		// The in-run positive control. Same session, same route-server rail,
		// same policy chain, outside the match container, so it keeps the metric
		// the injector put on the wire.
		controlPrefix = "10.63.1.0/24"
		// What the injector sends for both, and what the control keeps.
		sourceMetric = "100"
		// 100 + 50. The resolution reads the route's metric, 100.
		incrementedMetric = "150"
		// The injector's AS, read back at GoBGP as proof that the route it holds
		// is the relayed one rather than something ze rebuilt.
		sourceAS = "65005"
	)
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}

	// Assertion 1. networkHostAddress reads the selected network's octets, and
	// it panics on the zero Addr rather than answering.
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("MED increment scenario has no selected IPv4 network"))
	}
	zeAddress := networkHostAddress(check.Network, 2)
	sourceAddress := networkHostAddress(check.Network, 9)

	// Assertion 2. The destination session, read from GoBGP itself. Every
	// assertion below reads that daemon's RIB, so a session that never came up
	// would make each of them fail for a reason unrelated to the arithmetic.
	session := operation{kind: opGoBGPSession, argument: zeAddress}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(2, err)
	}

	// Assertions 3 and 4. Both prefixes arrived. An attribute assertion over a
	// RIB that holds nothing is satisfied by the relay being broken.
	arrivals := []operation{
		{kind: opGoBGPRoute, argument: incrementedPrefix, timeout: 120 * time.Second},
		{kind: opGoBGPRoute, argument: controlPrefix, timeout: 120 * time.Second},
	}
	for index := range arrivals {
		if err := runOperation(ctx, check.Network, check.Lab, &arrivals[index]); err != nil {
			return fail(index+3, err)
		}
	}

	// Assertion 5. The arithmetic ran on the metric the route carried. The
	// destination is INTERNAL to ze, so ze's automatic Section 5.1.4 strip does
	// not fire (medPropagationAllowedTo, reactor/forward_med.go) and the value
	// GoBGP decodes is the one the import chain computed.
	incremented, err := check.Lab.Query(ctx, peerGoBGP, []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4, incrementedPrefix}, nil)
	if err != nil {
		return fail(5, err)
	}
	if err := requireGoBGPSourceBlock(incremented, incrementedPrefix, sourceAS, sourceAddress); err != nil {
		return fail(5, err)
	}
	if err := requireGoBGPAttributeValue(incremented, incrementedPrefix, gobgpMEDAttribute, incrementedMetric); err != nil {
		return fail(5, err)
	}

	// Assertion 6. The operation is what an operator selects and never a
	// blanket rewrite. This route travels the same session, the same rail and
	// the same policy chain, and it keeps what the injector sent. Without this
	// polarity a ze that set every relayed metric to 150 would satisfy
	// assertion 5.
	control, err := check.Lab.Query(ctx, peerGoBGP, []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4, controlPrefix}, nil)
	if err != nil {
		return fail(6, err)
	}
	if err := requireGoBGPSourceBlock(control, controlPrefix, sourceAS, sourceAddress); err != nil {
		return fail(6, err)
	}
	if err := requireGoBGPAttributeValue(control, controlPrefix, gobgpMEDAttribute, sourceMetric); err != nil {
		return fail(6, err)
	}

	// Assertion 7. The session survived. Rewriting an attribute on the import
	// chain rebuilds the UPDATE payload, and a peer that answered a malformed
	// rebuild with a NOTIFICATION would hold no route to read a metric off.
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(7, err)
	}
	return nil
}

// checkAttributeDefaultLocalPref proves the base an operator configures in
// bgp { defaults { attribute { local-preference } } } is the value the modifier
// arithmetic starts from for a route that carries no LOCAL_PREF.
//
// RFC 4271 Section 9.1.1 supplies no number for the degree of preference: "The
// exact nature of this policy information, and the computation involved, is a
// local matter." Ze declares 100 in ze-bgp-conf.yang and lets an operator move
// it, and this lab is what proves the operator's number reaches the policy
// chain bases (parseAttributeBases, bgp/config/library_chains.go) rather than
// stopping at the config tree.
//
// The two outcomes are twenty apart on purpose. The chain adds 50 to whatever
// base applies: 130 is the configured 80, and 150 is the schema's declared 100,
// which is what a build whose plumbing never reaches the plugin computes.
//
// This is not an RFC carrier. Section 9.1.1 is why the value is configurable
// rather than fixed, and it states no requirement this lab can enforce.
func checkAttributeDefaultLocalPref(ctx context.Context, check *interoplab.CheckContext) error {
	const (
		name = "bgp-attribute-default-localpref-gobgp"
		// inject.msg announces both prefixes with no LOCAL_PREF. Only this one
		// carries community 65005:1, which is the condition the INC-LP import
		// policy matches.
		configuredPrefix = "10.64.0.0/24"
		// The in-run control. Same session, same route-server rail, same policy
		// chain, outside the match container.
		controlPrefix = "10.64.1.0/24"
		// 80 + 50, where 80 is the base ze.conf configures.
		configuredPreference = "130"
		// What the control carries. RFC 4271 Section 5.1.5: "LOCAL_PREF is a
		// well-known attribute that SHALL be included in all UPDATE messages
		// that a given BGP speaker sends to other internal peers." The forward
		// rail adds 100 to a relayed route that has none (applyFactsLocalPref),
		// and the configured base of 80 governs the policy arithmetic alone
		// (ze-bgp-conf.yang, defaults attribute). 130 or 150 here is a blanket
		// rewrite, and 80 is the arithmetic base leaking onto the wire.
		internalPreference = "100"
		// The injector's AS, read back at GoBGP as proof that the route it holds
		// is the relayed one rather than something ze rebuilt.
		sourceAS = "65005"
		// The injector, and the NEXT_HOP its UPDATEs carry. inject.msg writes
		// those octets as raw hex, so they name a peer on the base network
		// alone.
		injectorAddress = baseIPv4Prefix + "9"
	)
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}

	// Assertion 1. renderScenario rewrites text rather than hex, so on any other
	// selected network the relayed routes carry a next hop belonging to nobody,
	// GoBGP refuses them, and every assertion below would read a renumbered lab
	// as an arithmetic defect. The zero Network is not the base network either,
	// so this one guard covers it too.
	baseNetwork := netip.MustParseAddr(baseIPv4Prefix + "0")
	if check.Network.IPv4.Addr() != baseNetwork {
		return fail(1, fmt.Errorf("scenario runs on network %s, and the injected NEXT_HOP octets name a peer only on %s", check.Network.IPv4, baseNetwork))
	}

	// Assertion 2. The destination session, read from GoBGP itself. Every
	// assertion below reads that daemon's RIB, so a session that never came up
	// would make each of them fail for a reason unrelated to the arithmetic.
	session := operation{kind: opGoBGPSession, argument: zeLabAddress}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(2, err)
	}

	// Assertions 3 and 4. Both prefixes arrived. An attribute assertion over a
	// RIB that holds nothing is satisfied by the relay being broken, and the
	// control's assertion is an ABSENCE, which an empty RIB satisfies best of
	// all.
	arrivals := []operation{
		{kind: opGoBGPRoute, argument: configuredPrefix, timeout: 120 * time.Second},
		{kind: opGoBGPRoute, argument: controlPrefix, timeout: 120 * time.Second},
	}
	for index := range arrivals {
		if err := runOperation(ctx, check.Network, check.Lab, &arrivals[index]); err != nil {
			return fail(index+3, err)
		}
	}

	// Assertion 5. The arithmetic started from the configured base. The
	// destination is INTERNAL to ze, so RFC 4271 Section 5.1.5's prohibition
	// does not fire (applyFactsLocalPref, reactor/forward_local_pref.go) and the
	// value GoBGP decodes is the one the import chain computed.
	configured, err := check.Lab.Query(ctx, peerGoBGP, []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4, configuredPrefix}, nil)
	if err != nil {
		return fail(5, err)
	}
	if err := requireGoBGPSourceBlock(configured, configuredPrefix, sourceAS, injectorAddress); err != nil {
		return fail(5, err)
	}
	if err := requireGoBGPAttributeValue(configured, configuredPrefix, gobgpLocalPrefAttribute, configuredPreference); err != nil {
		return fail(5, err)
	}

	// Assertion 6. The operation is what an operator selects and never a blanket
	// rewrite. This route travels the same session, the same rail and the same
	// policy chain, and the policy leaves it alone, so the only LOCAL_PREF it
	// carries is the one the forward rail adds toward an internal peer
	// (applyFactsLocalPref, reactor/forward_local_pref.go), which is the fixed
	// 100 the originating rails write and never the configured arithmetic base.
	// Without this polarity a ze that wrote the computed preference onto every
	// relayed route would satisfy assertion 5.
	control, err := check.Lab.Query(ctx, peerGoBGP, []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4, controlPrefix}, nil)
	if err != nil {
		return fail(6, err)
	}
	if err := requireGoBGPSourceBlock(control, controlPrefix, sourceAS, injectorAddress); err != nil {
		return fail(6, err)
	}
	if err := requireGoBGPAttributeValue(control, controlPrefix, gobgpLocalPrefAttribute, internalPreference); err != nil {
		return fail(6, err)
	}

	// Assertion 7. The session survived. Writing an attribute on the import
	// chain rebuilds the UPDATE payload, and a peer that answered a malformed
	// rebuild with a NOTIFICATION would hold no route to read a preference off.
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(7, err)
	}
	return nil
}
