// Design: docs/architecture/api/commands.md -- show l2tp health handler
// Detail: observer.go -- LoginSummary struct and LoginSummaries method

package l2tp

import (
	"sort"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

const cmdShowL2TPHealth = "show l2tp health"

func init() {
	command.RegisterShape([]string{cmdShowL2TPHealth}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowL2TPHealth}, command.ColumnOrder{
		"login", "last-state", "echo-count", "avg-rtt-ms", "bucket-count",
	})
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:show-health", Handler: handleShowL2TPHealth},
	)
}

func handleShowL2TPHealth(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	svc := LookupService()
	if svc == nil {
		return ServiceUnavailableResponse(ctx), nil
	}
	summaries := svc.LoginSummaries()
	if summaries == nil {
		return &plugin.Response{Status: plugin.StatusError, Error: "observer not enabled (CQM disabled)"}, nil
	}
	rows := make([]map[string]any, 0, len(summaries))
	for i := range summaries {
		s := &summaries[i]
		rows = append(rows, map[string]any{
			"login":        s.Login,
			"last-state":   s.LastState,
			"echo-count":   s.EchoCount,
			"avg-rtt-ms":   float64(s.AvgRTT.Microseconds()) / 1000.0,
			"bucket-count": s.BucketCount,
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		ri, _ := rows[i]["avg-rtt-ms"].(float64)
		rj, _ := rows[j]["avg-rtt-ms"].(float64)
		return ri > rj
	})
	degraded := 0
	for _, r := range rows {
		if st, _ := r["last-state"].(string); st != "established" {
			degraded++
		}
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{"logins": rows, "count": len(rows), "degraded": degraded},
	}, nil
}
