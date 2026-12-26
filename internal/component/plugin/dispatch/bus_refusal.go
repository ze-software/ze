// Design: docs/architecture/api/process-protocol.md -- bus send refusal counter, reporting, and CLI send-rule lookup
// Related: command.go -- SenderCLIToAll, PermitSenderPeer, RefuseSenderAllPeers
// Related: ../server/bus_op_gate.go -- engine-op bus send gate
// Related: ../busgraph/bus_filter.go -- CompiledBus and CompiledParticipantFilter

package dispatch

import (
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

type busSendRefusedKey struct {
	participant string
	message     string
}

type busSendRefusedMetrics struct {
	counter metrics.CounterVec // labels: participant, message
}

var (
	busSendRefusedMetricsPtr atomic.Pointer[busSendRefusedMetrics]
	busSendRefusedCountsMu   sync.Mutex
	busSendRefusedCounts     = make(map[busSendRefusedKey]uint64)
)

// SetBusSendRefusedMetrics wires the Prometheus counter
// ze_bus_send_refused_total{participant, message} onto reg. Safe for concurrent
// use. A nil registry leaves the Prometheus sink unset while in-process counts
// remain readable through BusSendRefusedCount.
func SetBusSendRefusedMetrics(reg metrics.Registry) {
	if reg == nil {
		busSendRefusedMetricsPtr.Store(nil)
		return
	}
	busSendRefusedMetricsPtr.Store(&busSendRefusedMetrics{
		counter: reg.CounterVec(
			"ze_bus_send_refused_total",
			"Bus messages refused by the compiled bus filter, by participant and message.",
			[]string{"participant", "message"},
		),
	})
}

// RecordBusSendRefused increments ze_bus_send_refused_total for (participant,
// message). Safe for concurrent use.
func RecordBusSendRefused(participant, message string) {
	if m := busSendRefusedMetricsPtr.Load(); m != nil {
		m.counter.With(participant, message).Inc()
	}
	busSendRefusedCountsMu.Lock()
	busSendRefusedCounts[busSendRefusedKey{participant: participant, message: message}]++
	busSendRefusedCountsMu.Unlock()
}

// BusSendRefusedCount returns the cumulative recorded send refusals for
// (participant, message) in this process. Safe for concurrent use.
func BusSendRefusedCount(participant, message string) uint64 {
	busSendRefusedCountsMu.Lock()
	count := busSendRefusedCounts[busSendRefusedKey{participant: participant, message: message}]
	busSendRefusedCountsMu.Unlock()
	return count
}

// ReportBusSendRefusal records a bus send refusal on the single refusal
// counter, logs WARN with CodeDoctorPluginRequestRefused, and raises the
// bounded doctor-plugin-request-refused event on the report bus.
func ReportBusSendRefusal(participant, message, reason, fix string) {
	RecordBusSendRefused(participant, message)
	logger().Warn("bus send refused",
		"participant", participant,
		"message", message,
		"reason", reason,
		"fix", fix,
		"code", diagnostic.CodeDoctorPluginRequestRefused)
	var detail textbuf.Buffer
	detail.Str("participant ").Str(participant).Str(" refused sending ").Str(message).Str(": ").Str(reason)
	if fix != "" {
		detail.Str("; fix: ").Str(fix)
	}
	refusePluginRequestWithFix(participant, detail.String(), fix)
}

// FormatBusTargetRefusal builds the Reason 3 refusal when a send > to or
// receive > from list does not cover delivery of msg from senderPath to
// targetPath.
func FormatBusTargetRefusal(senderPath, targetPath, msg, listSource string) *opererr.Error {
	var problem, why, fix textbuf.Buffer
	problem.Str("participant ").Str(senderPath).Str(" cannot send ").Str(msg).Str(" to ").Str(targetPath)
	if listSource == "" {
		why.Str("the compiled send > to or receive > from list does not cover delivery of ").
			Str(msg).Str(" from ").Str(senderPath).Str(" to ").Str(targetPath)
		fix.Str("update send > to on ").Str(senderPath).Str(" or receive > from on ").Str(targetPath)
	} else {
		why.Str("the target list at ").Str(listSource).Str(" does not cover delivery of ").
			Str(msg).Str(" from ").Str(senderPath).Str(" to ").Str(targetPath)
		fix.Str("update ").Str(listSource).Str(" to cover ").Str(targetPath)
	}
	return opererr.New(problem.String(), why.String(), fix.String())
}

// FirstOriginSource returns the first recorded source string of origin, or "".
func FirstOriginSource(origin busgraph.BusRuleOrigin) string {
	if len(origin.Sources) == 0 {
		return ""
	}
	return origin.Sources[0]
}

// LongestMatchingCLISendRule returns the longest declared cli: send rule in f
// covering matchMsg (case-insensitive at word boundaries), or nil when none
// covers matchMsg.
func LongestMatchingCLISendRule(f *busgraph.CompiledParticipantFilter, matchMsg string) *busgraph.BusCompiledSendRule {
	if f == nil {
		return nil
	}
	var best *busgraph.BusCompiledSendRule
	bestLen := -1
	for declMsg, rule := range f.SendRules {
		if !strings.HasPrefix(declMsg, busgraph.CLIPrefix) {
			continue
		}
		if rule == nil {
			continue
		}
		if !CLIPrefixMatchesFold(declMsg, matchMsg) {
			continue
		}
		if len(declMsg) > bestLen {
			bestLen = len(declMsg)
			best = rule
		}
	}
	return best
}

// CLIPrefixMatchesFold mirrors authz.Entry.matches: case-insensitive match at
// a word boundary (exact match or followed by a single space).
func CLIPrefixMatchesFold(prefix, full string) bool {
	lp := strings.ToLower(prefix)
	lf := strings.ToLower(full)
	return cliPrefixMatches(lp, lf)
}

// cliPrefixMatches reports whether prefix ("cli:show route") covers full
// ("cli:show route" or "cli:show route detail") at a word boundary.
func cliPrefixMatches(prefix, full string) bool {
	if prefix == full {
		return true
	}
	if len(full) <= len(prefix) {
		return false
	}
	return strings.HasPrefix(full, prefix) && full[len(prefix)] == ' '
}
