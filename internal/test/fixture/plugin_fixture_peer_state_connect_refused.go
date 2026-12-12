// Design: docs/architecture/behavior/peer-lifecycle.md -- peer status and retry.
// Related: test/plugin/peer-state-connect-refused.ci -- live refused dial.

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const refusedPeerAddress = "127.0.0.1"

func peerStateConnectRefusedDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("peer-state-connect-refused observer takes no arguments")
	}
	return Observe(ctx, "peer-state-connect-refused", nil, observeConnectRefused)
}

type refusedPeerRow struct {
	Address      string `json:"address"`
	State        string `json:"state"`
	StateReason  string `json:"state-reason"`
	ReasonDetail string `json:"reason-detail"`
	NextRetry    string `json:"next-retry"`
}

func observeConnectRefused(ctx context.Context, plugin *sdk.Plugin) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var lastMismatch error
	var dispatchErr error
	var listRow, summaryRow refusedPeerRow
	found := Poll(ctx, 60, 200*time.Millisecond, func() bool {
		// The `| peers` alias expands to `| select peers` (registerAliases,
		// internal/component/bgp/plugins/cmd/peer/peer.go), which keeps the
		// `peers` key of the answer and drops the aggregates: the rows arrive
		// under `peers`, and only `| json` would unwrap that single key.
		var answer struct {
			Peers []refusedPeerRow `json:"peers"`
		}
		status, err := Dispatch(ctx, plugin, "show bgp | peers", &answer)
		peers := answer.Peers
		observedAt := time.Now().UTC()
		if err != nil {
			dispatchErr = fmt.Errorf("show bgp | peers: %w", err)
			return true
		}
		if status != statusDone {
			dispatchErr = fmt.Errorf("show bgp | peers returned status %q", status)
			return true
		}
		present := false
		for _, row := range peers {
			if row.Address != refusedPeerAddress {
				continue
			}
			if err := checkConnectRefusedPeer(row, observedAt); err != nil {
				lastMismatch = fmt.Errorf("show bgp | peers: %w", err)
				return false
			}
			listRow = row
			present = true
			break
		}
		if !present {
			lastMismatch = fmt.Errorf("show bgp | peers omitted %s", refusedPeerAddress)
			return false
		}

		var summary struct {
			Peers []refusedPeerRow `json:"peers"`
		}
		status, err = Dispatch(ctx, plugin, "show bgp", &summary)
		observedAt = time.Now().UTC()
		if err != nil {
			dispatchErr = fmt.Errorf("show bgp: %w", err)
			return true
		}
		if status != statusDone {
			dispatchErr = fmt.Errorf("show bgp returned status %q", status)
			return true
		}
		for _, row := range summary.Peers {
			if row.Address != refusedPeerAddress {
				continue
			}
			if err := checkConnectRefusedPeer(row, observedAt); err != nil {
				lastMismatch = fmt.Errorf("show bgp: %w", err)
				return false
			}
			summaryRow = row
			return true
		}
		lastMismatch = fmt.Errorf("show bgp omitted %s", refusedPeerAddress)
		return false
	})
	if dispatchErr != nil {
		return dispatchErr
	}
	if !found {
		if lastMismatch != nil {
			return fmt.Errorf("peer never reported a refused dial with a future retry in both answers: %w", lastMismatch)
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("peer status observation did not complete: %w", err)
		}
		return errors.New("no peer status observation completed")
	}
	var report textbuf.Buffer
	report.Str("peer-state-connect-refused: list and summary verified (list ").
		Str(listRow.State).Byte(' ').Str(listRow.StateReason).Byte(' ').Str(listRow.NextRetry).
		Str(", summary ").Str(summaryRow.State).Byte(' ').Str(summaryRow.StateReason).
		Byte(' ').Str(summaryRow.NextRetry).Str(")\n")
	_, err := os.Stderr.WriteString(report.String())
	return err
}

func checkConnectRefusedPeer(row refusedPeerRow, observedAt time.Time) error {
	switch row.State {
	case "idle", "connect":
	default:
		return fmt.Errorf("state %q, want idle or connect", row.State)
	}
	if row.StateReason != "connect-refused" {
		return fmt.Errorf("state-reason %q, want connect-refused", row.StateReason)
	}
	if !strings.Contains(row.ReasonDetail, syscall.ECONNREFUSED.Error()) {
		return fmt.Errorf("reason-detail %q does not contain the OS connection refusal", row.ReasonDetail)
	}
	nextRetry, err := time.Parse(time.RFC3339, row.NextRetry)
	if err != nil {
		return fmt.Errorf("next-retry must be RFC3339: %w", err)
	}
	if !nextRetry.After(observedAt) {
		return fmt.Errorf("next-retry %q is not after %s", row.NextRetry, observedAt.Format(time.RFC3339Nano))
	}
	return nil
}
