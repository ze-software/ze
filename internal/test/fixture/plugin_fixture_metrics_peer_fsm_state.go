// Design: docs/plugin-development/metrics.md -- BGP FSM gauge exposition.
// Related: test/plugin/metrics-peer-fsm-state.ci -- daemon scrape and BGP wire fence.

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	peerFSMMetric           = "ze_peer_fsm_state"
	peerFSMIdleValue        = 1
	peerFSMEstablishedValue = 6
)

func metricsPeerFSMStateDriver(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("metrics-peer-fsm-state requires the test's BGP and Prometheus ports")
	}
	peerPort, err := lsRequirePort(args[0])
	if err != nil {
		return fmt.Errorf("BGP port: %w", err)
	}
	metricsPort, err := lsRequirePort(args[1])
	if err != nil {
		return fmt.Errorf("Prometheus port: %w", err)
	}
	peerLabel := lsHostPort(peerPort)
	return Observe(ctx, "metrics-peer-fsm-state", nil, func(ctx context.Context, plugin *sdk.Plugin) error {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()

		if err := waitPeerFSMMetric(ctx, metricsPort, peerLabel, peerFSMIdleValue); err != nil {
			return fmt.Errorf("before enable: %w", err)
		}
		status, err := Dispatch(ctx, plugin, "request peer peer1 enable", nil)
		if err != nil {
			return fmt.Errorf("enable peer1: %w", err)
		}
		if status != statusDone {
			return fmt.Errorf("enable peer1 returned status %q", status)
		}
		if err := waitPeerFSMMetric(ctx, metricsPort, peerLabel, peerFSMEstablishedValue); err != nil {
			return fmt.Errorf("after enable: %w", err)
		}
		// Observe requests shutdown when the scenario returns. The check peer
		// still needs the initial EOR even if the gauge has already advanced.
		if err := fixture10WaitEOR(ctx, plugin, "peer1", 30); err != nil {
			return err
		}
		var report textbuf.Buffer
		report.Str("metrics-peer-fsm-state: scraped Idle ").Int(peerFSMIdleValue).
			Str(" then Established ").Int(peerFSMEstablishedValue).
			Str(" for ").Str(peerLabel).Byte('\n')
		_, err = os.Stderr.WriteString(report.String())
		return err
	})
}

func waitPeerFSMMetric(ctx context.Context, metricsPort, peerLabel string, want int) error {
	lastErr := errors.New("no Prometheus response observed")
	if Poll(ctx, 45, 200*time.Millisecond, func() bool {
		body, err := lsScrapePrometheus(ctx, metricsPort)
		if err != nil {
			lastErr = err
			return false
		}
		value, found, err := liMetricValue(body, peerFSMMetric, "peer", peerLabel)
		if err != nil {
			lastErr = err
			return false
		}
		if !found {
			lastErr = errors.New("series missing from scrape")
			return false
		}
		if value != float64(want) {
			lastErr = fmt.Errorf("sample value was %g", value)
			return false
		}
		return true
	}) {
		return nil
	}
	return fmt.Errorf("%s{peer=%q} never reached %d: %w", peerFSMMetric, peerLabel, want, errors.Join(lastErr, ctx.Err()))
}
