// Design: docs/architecture/doctor-and-health-checks.md -- a route with no routing table reaches the daemon.
// Related: redistribute.go -- handleBatch offers a route only to the consumers of its table
// Related: withdrawal_diagnostic.go -- the queue this report shares with the withdrawal reports

package redistribute

import (
	"context"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// noTableCode is registered from register.go's init with noTableMeta.
const noTableCode = "doctor-redistribute-no-table"
const noTableFix = "ze show diagnostic doctor-redistribute-no-table"

// noTableMeta describes noTableCode to doctor.
var noTableMeta = diagnostic.CodeMeta{
	Code:        noTableCode,
	Title:       "Redistribution dropped a route that names no routing table",
	Description: "A source announced or withdrew a route and did not state its routing table, so Ze gave the change to no destination. A new route is then missing at the destinations, and a withdrawn one stays there. Each source states the table of its routes, 254 for the main table, so this is a defect in the source that the event names. If that source is a plugin of your own, state the table on each announcement, replay and withdrawal. Otherwise report the event to the Ze maintainers. Restart Ze with the corrected source to read its routes again.",
	Examples:    []string{noTableFix, "ze show errors"},
}

// reportNoTable reports the entries of one batch from source that state no
// routing table, once for the batch. No consumer belongs to table 0, so the
// caller offers such an entry to nobody, an announcement and a withdrawal alike:
// Ze does not guess the main table, because the route could be of a network
// instance. The report goes through the original SDK queue, as that of
// reportUnknownWithdrawal does. The caller MUST NOT hold the held set's lock.
func reportNoTable(ctx context.Context, source string, fam family.Family, entries []redistevents.RouteChangeEntry) {
	first, dropped := 0, 0
	for i := range entries {
		if entries[i].Table != 0 {
			continue
		}
		if dropped == 0 {
			first = i
		}
		dropped++
	}
	if dropped == 0 {
		return
	}
	action, prefix := entries[first].Action, entries[first].Prefix
	queue, _ := ctx.Value(redistributionIssuesKey{}).(*issuequeue.Queue)
	var text textbuf.Buffer
	text.Str("Redistribution dropped route changes of ").Str(fam.String()).Str(" from source ").Str(source).
		Str(" that name no routing table, and the destinations did not get them. Number dropped: ").Int(int64(dropped)).
		Str(". First: ").Str(action.String()).Str(" of ").Prefix(prefix).Str(".")
	message := report.FitMessage(text.String())
	failed := func(err error) {
		logger().Warn("The daemon did not accept the redistribution report on a route with no routing table",
			"code", noTableCode, "source", source, "prefix", prefix, "error", err, "fix", noTableFix)
	}
	err := queue.RaiseError(noTableCode, "route redistribution", message, noTableFix, failed)
	logger().Warn("Redistribution dropped route changes that name no routing table",
		"code", noTableCode, "source", source, "family", fam.String(), "routes", dropped,
		"action", action.String(), "prefix", prefix, "fix", noTableFix, issuequeue.Outcome(err))
}
