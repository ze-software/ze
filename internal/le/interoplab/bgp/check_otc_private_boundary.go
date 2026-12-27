// Design: docs/architecture/testing/interop.md -- RFC 9234 Section 5 Internet-facing OTC boundary against FRR.
// Related: check_special.go -- registry that dispatches this checker for both internal and forked scenarios.
package bgp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	otcPrivateBoundaryScenario       = "bgp-role-otc-private-boundary-frr"
	otcPrivateBoundaryForkedScenario = "bgp-role-otc-private-boundary-frr-forked"

	// otcPrivateBoundaryPrivatePrefix carries OTC 64512 (RFC 6996 Private Use)
	// and must be withheld from FRR on the public-to-public eBGP boundary.
	otcPrivateBoundaryPrivatePrefix = "10.10.1.0/24"
	// otcPrivateBoundaryControlPrefix carries no OTC and must arrive at FRR
	// stamped with Ze's Internet-facing local ASN (64497).
	otcPrivateBoundaryControlPrefix = "10.10.2.0/24"

	otcPrivateBoundaryLocalAS       = uint64(64497)
	otcPrivateBoundaryInjectorHost  = uint8(9)
	otcPrivateBoundaryAbsenceWindow = 30 * time.Second
	otcPrivateBoundaryPollInterval  = 2 * time.Second
	otcPrivateBoundaryMetricsWait   = 15 * time.Second

	otcPrivateBoundaryShowIPv4Prefix = "show bgp ipv4 unicast "
	otcPrivateBoundaryShowReceived   = "show rib bgp | received"
	otcPrivateBoundaryShowMetrics    = "show metrics values"

	otcPrivateBoundarySuppressionsMetric = "ze_role_route_suppressions_total"
	otcPrivateBoundaryReasonLabel        = "private-otc"
	otcPrivateBoundaryDefaultInstance    = "default"
)

// RFC 9234 Section 5: "On egress from the Internet-facing AS, the OTC Attribute MUST NOT contain a value other than the Internet-facing ASN."
// RFC requirement: RFC9234-5-9 negative -- on an Internet-facing eBGP session
// between two public ASNs (Ze AS 64497, FRR Customer AS 64498), a route carrying
// a Private Use OTC (64512) accepted into Ze's RIB is withheld from FRR across a
// 30-second window and counted under private-otc, while an unmarked control route
// from the same injector reaches FRR stamped with Ze's public ASN (64497).
func checkOTCPrivateBoundary(ctx context.Context, check *interoplab.CheckContext) error {
	const (
		// The scenario literal, which the conformance recorder reads to pick
		// the scenario a break of this checker runs (rfc-conformance-gates.md).
		name = "bgp-role-otc-private-boundary-frr"
	)
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("private OTC boundary scenario has no selected IPv4 network"))
	}
	zeAddress := networkHostAddress(check.Network, zeHostNumber)
	injectorAddress := networkHostAddress(check.Network, otcPrivateBoundaryInjectorHost)

	// Assertion 1. FRR's eBGP session with Ze reaches Established.
	session := operation{kind: opFRRSession, argument: zeAddress, timeout: 90 * time.Second}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(1, err)
	}

	// Assertion 2. The unmarked control prefix P2 reaches FRR, proving the
	// injector fired and Ze relays routes over this session.
	control := operation{kind: opFRRRoute, argument: otcPrivateBoundaryControlPrefix, timeout: 90 * time.Second}
	if err := runOperation(ctx, check.Network, check.Lab, &control); err != nil {
		return fail(2, err)
	}

	// Assertion 3. FRR decoded OTC equal to Ze's Internet-facing ASN (64497)
	// on P2. FRR has no local-role configured, so the OTC it prints came off
	// Ze's wire.
	controlDetail, err := check.Lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", otcPrivateBoundaryShowIPv4Prefix + otcPrivateBoundaryControlPrefix}, nil)
	if err != nil {
		return fail(3, err)
	}
	controlOTC, err := parseOTCValue(controlDetail)
	if err != nil {
		return fail(3, interoplab.WithSearchedOutput(err, controlDetail))
	}
	if controlOTC != otcPrivateBoundaryLocalAS {
		return fail(3, interoplab.WithSearchedOutput(
			fmt.Errorf("FRR reports OTC %d on %s, want Internet-facing local AS %d", controlOTC, otcPrivateBoundaryControlPrefix, otcPrivateBoundaryLocalAS),
			controlDetail,
		))
	}

	// Assertion 4. Ze's own BGP RIB holds both injected prefixes (P1 and P2)
	// from the injector, proving Ze accepted P1 on ingress (A-1) so its
	// absence at FRR is the egress boundary's verdict.
	if err := waitZeReceivedPrefixes(ctx, check.Lab, injectorAddress, otcPrivateBoundaryPrivatePrefix, otcPrivateBoundaryControlPrefix); err != nil {
		return fail(4, err)
	}

	// Assertion 5. P1 stays absent from FRR's IPv4 unicast table across a
	// 30-second window while control P2 remains present in the same table
	// read. On a leak (including the AC-6 discrimination red), this fails at
	// once and attaches FRR's route detail (showing OTC 64512) and Ze's
	// private-otc counter reading.
	if err := holdFRRRouteWithheld(ctx, check.Lab, otcPrivateBoundaryPrivatePrefix, otcPrivateBoundaryControlPrefix, otcPrivateBoundaryAbsenceWindow, otcPrivateBoundaryPollInterval); err != nil {
		return fail(5, err)
	}

	// Assertion 6. FRR's BGP session is still Established after the 30-second
	// absence window (R-1).
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(6, err)
	}

	// Assertion 7. Ze's Prometheus metrics report at least 1 suppression under
	// ze_role_route_suppressions_total{reason="private-otc"} (AC-4, AC-5).
	// Polled briefly so a forked plugin's 5-second metrics publisher can flush
	// even under heavy load.
	if err := waitRolePrivateOTCSuppression(ctx, check.Lab, otcPrivateBoundaryMetricsWait); err != nil {
		return fail(7, err)
	}
	return nil
}

// waitZeReceivedPrefixes waits until Ze's `show rib bgp | received` holds both
// first and second from peer over ipv4/unicast.
func waitZeReceivedPrefixes(ctx context.Context, lab interoplab.CheckerLab, peer, first, second string) error {
	command := zeCommand(otcPrivateBoundaryShowReceived)
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     30 * time.Second,
		Interval:    time.Second,
		Description: "ze received BGP RIB holding both injected prefixes",
	}, func(probeCtx context.Context) (string, error) {
		return lab.Query(probeCtx, "ze", command, queryEnvironment("ze", command))
	}, func(output string) bool {
		return requireZeReceivedPrefixes(output, peer, first, second) == nil
	})
	return err
}

// requireZeReceivedPrefixes verifies that Ze's `show rib bgp | received`
// answer holds ipv4/unicast received rows from peer for both first and second.
func requireZeReceivedPrefixes(routesJSON, peer, first, second string) error {
	rows, err := decodeZeBGPRoutes(routesJSON, zePipeReceived)
	if err != nil {
		return fmt.Errorf("decode ze received BGP routes: %w", err)
	}
	seenFirst := false
	seenSecond := false
	for index := range rows {
		row := &rows[index]
		if row.Attributes.Peer != peer {
			continue
		}
		if row.Attributes.Direction != rpc.DirectionReceived {
			continue
		}
		if row.Family != zeIPv4Unicast {
			continue
		}
		switch row.Prefix {
		case first:
			seenFirst = true
		case second:
			seenSecond = true
		}
	}
	if !seenFirst {
		return fmt.Errorf("ze received BGP RIB from %s is missing %s", peer, first)
	}
	if !seenSecond {
		return fmt.Errorf("ze received BGP RIB from %s is missing %s", peer, second)
	}
	return nil
}

// holdFRRRouteWithheld verifies that withheld stays absent from FRR's IPv4
// unicast table while control stays present across window, polling every
// interval and once more when window ends. A leak fails immediately rather
// than waiting out the window.
func holdFRRRouteWithheld(ctx context.Context, lab interoplab.CheckerLab, withheld, control string, window, interval time.Duration) error {
	if err := checkFRRRouteWithheldOnce(ctx, lab, withheld, control); err != nil {
		return err
	}
	if window <= 0 {
		return nil
	}
	if interval <= 0 {
		interval = time.Second
	}
	deadline := time.NewTimer(window)
	defer deadline.Stop()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := checkFRRRouteWithheldOnce(ctx, lab, withheld, control); err != nil {
				return err
			}
		case <-deadline.C:
			return checkFRRRouteWithheldOnce(ctx, lab, withheld, control)
		}
	}
}

// checkFRRRouteWithheldOnce reads FRR's IPv4 unicast table once and confirms
// control is present while withheld is absent. When withheld leaked to FRR, it
// enriches the error with FRR's detail for withheld (including any OTC value)
// and Ze's current private-otc suppression count.
func checkFRRRouteWithheldOnce(ctx context.Context, lab interoplab.CheckerLab, withheld, control string) error {
	table, err := lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", showTableJSON}, nil)
	if err != nil {
		return err
	}
	verdictErr := requireRouteWithheld(table, withheld, control)
	if verdictErr == nil {
		return nil
	}
	hasWithheld, parseErr := frrTableHasPrefix(table, withheld)
	if parseErr != nil {
		return interoplab.WithSearchedOutput(verdictErr, table)
	}
	if !hasWithheld {
		return interoplab.WithSearchedOutput(verdictErr, table)
	}
	return describePrivateOTCLeak(ctx, lab, withheld, table)
}

// frrTableHasPrefix reports whether FRR's `show bgp ipv4 unicast json` output
// contains an entry keyed by prefix.
func frrTableHasPrefix(tableJSON, prefix string) (bool, error) {
	var document frrTableDocument
	if err := json.Unmarshal([]byte(tableJSON), &document); err != nil {
		return false, err
	}
	_, ok := document.Routes[prefix]
	return ok, nil
}

// describePrivateOTCLeak builds a failure naming the leaked prefix, the OTC
// FRR decoded on it, and Ze's current private-otc suppression count so a red
// run shows the leaked wire attribute and zero counter directly.
func describePrivateOTCLeak(ctx context.Context, lab interoplab.CheckerLab, withheld, table string) error {
	detail, detailErr := lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", otcPrivateBoundaryShowIPv4Prefix + withheld}, nil)
	searched := table
	var notes textbuf.Buffer
	if detailErr == nil {
		searched = detail
		if otc, parseErr := parseOTCValue(detail); parseErr == nil {
			notes.Str("OTC ").Uint(otc)
		} else {
			notes.Str("no OTC decoded")
		}
	}
	metricsCmd := zeCommand(otcPrivateBoundaryShowMetrics)
	if metricsOut, metricsErr := lab.Query(ctx, "ze", metricsCmd, queryEnvironment("ze", metricsCmd)); metricsErr == nil {
		if count, countErr := rolePrivateOTCSuppressionCount(metricsOut); countErr == nil {
			if notes.Len() > 0 {
				notes.Str(", ")
			}
			notes.Str(otcPrivateBoundaryReasonLabel).Str(" suppressions ").Int(int64(count))
		}
	}
	if notes.Len() > 0 {
		return interoplab.WithSearchedOutput(
			fmt.Errorf("FRR learned %s (%s), which ze must withhold from this peer", withheld, notes.String()),
			searched,
		)
	}
	return interoplab.WithSearchedOutput(
		fmt.Errorf("FRR learned %s, which ze must withhold from this peer", withheld),
		searched,
	)
}

// waitRolePrivateOTCSuppression polls Ze's `show metrics values` until
// ze_role_route_suppressions_total{reason="private-otc"} is at least 1.
func waitRolePrivateOTCSuppression(ctx context.Context, lab interoplab.CheckerLab, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = otcPrivateBoundaryMetricsWait
	}
	command := zeCommand(otcPrivateBoundaryShowMetrics)
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    time.Second,
		Description: otcPrivateBoundarySuppressionsMetric + `{reason="` + otcPrivateBoundaryReasonLabel + `"} >= 1`,
	}, func(probeCtx context.Context) (string, error) {
		return lab.Query(probeCtx, "ze", command, queryEnvironment("ze", command))
	}, func(output string) bool {
		return requireRolePrivateOTCSuppression(output) == nil
	})
	return err
}

// requireRolePrivateOTCSuppression verifies that Ze's `show metrics values`
// reply reports at least 1 private-otc route suppression.
func requireRolePrivateOTCSuppression(metricsJSON string) error {
	count, err := rolePrivateOTCSuppressionCount(metricsJSON)
	if err != nil {
		return err
	}
	if count < 1 {
		return fmt.Errorf("%s{reason=%q} is %d, want at least 1", otcPrivateBoundarySuppressionsMetric, otcPrivateBoundaryReasonLabel, count)
	}
	return nil
}

// rolePrivateOTCSuppressionCount reads the counter value of
// ze_role_route_suppressions_total for reason="private-otc" (in the default
// network instance or unlabeled) from Ze's `show metrics values` JSON reply.
// An absent or unstepped series returns 0; an unreadable or empty metrics
// reply returns an error.
func rolePrivateOTCSuppressionCount(metricsJSON string) (int, error) {
	var envelope struct {
		Metrics string `json:"metrics"`
	}
	if err := json.Unmarshal([]byte(metricsJSON), &envelope); err != nil {
		return 0, fmt.Errorf("decode metrics reply: %w", err)
	}
	if envelope.Metrics == "" {
		return 0, fmt.Errorf("metrics reply contains no Prometheus text: %s", metricsJSON)
	}
	parser := expfmt.NewTextParser(model.UTF8Validation)
	families, err := parser.TextToMetricFamilies(strings.NewReader(envelope.Metrics))
	if err != nil {
		return 0, fmt.Errorf("parse metrics: %w", err)
	}
	family, present := families[otcPrivateBoundarySuppressionsMetric]
	// refuse-by-default: guards requireRolePrivateOTCSuppression -- no route has triggered a role suppression yet, so the private-otc count is zero.
	if !present {
		return 0, nil
	}
	total := 0
	matched := false
	for _, metric := range family.Metric {
		labels := make(map[string]string, len(metric.Label))
		for _, label := range metric.Label {
			labels[label.GetName()] = label.GetValue()
		}
		if labels["reason"] != otcPrivateBoundaryReasonLabel {
			continue
		}
		if instance, hasInstance := labels["network_instance"]; hasInstance {
			if instance != otcPrivateBoundaryDefaultInstance {
				continue
			}
		}
		if metric.Counter == nil {
			return 0, fmt.Errorf("%s{reason=%q} is not a counter", otcPrivateBoundarySuppressionsMetric, otcPrivateBoundaryReasonLabel)
		}
		total += int(metric.Counter.GetValue())
		matched = true
	}
	// refuse-by-default: guards requireRolePrivateOTCSuppression -- the metric holds other reasons only, so private-otc has not been incremented.
	if !matched {
		return 0, nil
	}
	return total, nil
}
