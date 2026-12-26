// Design: docs/architecture/api/commands.md -- show l2tp health handler
// Detail: observer.go -- LoginSummary struct and LoginSummaries method

package l2tp

import (
	"cmp"
	"slices"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

const cmdShowL2TPHealth = "show l2tp health"

func init() {
	command.RegisterShape([]string{cmdShowL2TPHealth}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowL2TPHealth}, command.ColumnOrder{
		"login", "last-state", "loss-ratio", "echo-count", "avg-rtt-ms", "bucket-count",
	})
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-l2tp:show-health", Handler: handleShowL2TPHealth},
	)
}

// compareEchoLoss orders the logins by echo loss, worst first. A login whose
// loss is unknown comes after every login whose loss is known, a loss of zero
// included.
func compareEchoLoss(a, b LoginSummary) int {
	if a.LossRatio == nil {
		if b.LossRatio == nil {
			return 0
		}
		return 1
	}
	if b.LossRatio == nil {
		return -1
	}
	return cmp.Compare(*b.LossRatio, *a.LossRatio)
}

// handleShowL2TPHealth answers one row for each tracked login, the worst echo
// loss first. Logins of equal loss keep the login order LoginSummaries gives
// them. A row whose loss is unknown carries no loss-ratio.
func handleShowL2TPHealth(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	svc := LookupService()
	if svc == nil {
		return ServiceUnavailableResponse(ctx), nil
	}
	summaries := svc.LoginSummaries()
	if summaries == nil {
		return &plugin.Response{Status: plugin.StatusError, Error: "observer not enabled (CQM disabled)"}, nil
	}
	slices.SortStableFunc(summaries, compareEchoLoss)
	rows := make([]map[string]any, 0, len(summaries))
	degraded := 0
	for i := range summaries {
		s := &summaries[i]
		row := map[string]any{
			"login":        s.Login,
			"last-state":   s.LastState,
			"echo-count":   s.EchoCount,
			"avg-rtt-ms":   float64(s.AvgRTT.Microseconds()) / 1000.0,
			"bucket-count": s.BucketCount,
		}
		if s.LossRatio != nil {
			row["loss-ratio"] = *s.LossRatio
		}
		rows = append(rows, row)
		if s.LastState != bucketStateEstablishedStr {
			degraded++
		}
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{"logins": rows, "count": len(rows), "degraded": degraded},
	}, nil
}
