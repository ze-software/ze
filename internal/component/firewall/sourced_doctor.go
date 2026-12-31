// Design: docs/architecture/doctor-and-health-checks.md -- Runtime doctor check and report-bus sync for sourced address-groups
// Related: register_doctor_codes.go -- diagnostic and event code registrations
// Related: sourced_reader.go -- runtime state reported by this check

package firewall

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	checkFirewallSourcedGroups = "firewall-sourced-groups"
	orderFirewallSourcedGroups = 746
	severityWarning            = "warning"
)

// issueReporter is the report-bus subset of *sdk.Plugin used by sourcedReader.
type issueReporter interface {
	RaiseIssue(ctx context.Context, issue sdk.Issue) error
	ClearIssue(ctx context.Context, code, subject string) error
}

type sourcedIssueKey struct {
	code    string
	subject string
}

type sourcedIssueEntry struct {
	message string
	fix     string
}

func sourcedGroupsDoctorCheckDecl() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name:  checkFirewallSourcedGroups,
		Phase: rpc.DoctorPhaseRuntime,
		Order: orderFirewallSourcedGroups,
		Codes: []string{
			codeSourcedGroupPending,
			codeSourcedGroupUnreadable,
			codeSourcedGroupApplyFailed,
		},
	}
}

func (r *sourcedReader) answerDoctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != checkFirewallSourcedGroups {
		return nil, nil
	}
	issues := r.snapshotDesiredIssues()
	keys := make([]sourcedIssueKey, 0, len(issues))
	for k := range issues {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, compareSourcedIssueKey)
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(keys))
	for _, key := range keys {
		entry := issues[key]
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     key.code,
			Severity: severityWarning,
			Message:  entry.message,
			Fix:      entry.fix,
		})
	}
	return findings, nil
}

func (r *sourcedReader) snapshotDesiredIssues() map[sourcedIssueKey]sourcedIssueEntry {
	r.stateMu.RLock()
	defer r.stateMu.RUnlock()

	desired := make(map[sourcedIssueKey]sourcedIssueEntry)
	var identities map[string]policygroup.SourceIdentity
	if r.cfg != nil {
		identities = r.cfg.SourcedIdentities
	}

	for _, table := range slices.Sorted(maps.Keys(r.heldTables)) {
		groups := r.heldTables[table]
		if len(groups) == 0 {
			continue
		}
		key := sourcedIssueKey{
			code:    codeSourcedGroupPending,
			subject: "table " + table,
		}
		desired[key] = sourcedIssueEntry{
			message: pendingTableMessage(table, groups),
			fix:     pendingTableFix(groups, identities),
		}
	}

	for _, group := range slices.Sorted(maps.Keys(r.unreadableGroups)) {
		errText := r.unreadableGroups[group]
		key := sourcedIssueKey{
			code:    codeSourcedGroupUnreadable,
			subject: "group " + group,
		}
		desired[key] = sourcedIssueEntry{
			message: unreadableGroupMessage(group, errText),
			fix:     unreadableGroupFix(group),
		}
	}

	for _, table := range slices.Sorted(maps.Keys(r.applyErrors)) {
		errText := r.applyErrors[table]
		key := sourcedIssueKey{
			code:    codeSourcedGroupApplyFailed,
			subject: "table " + table,
		}
		desired[key] = sourcedIssueEntry{
			message: applyFailedMessage(table, errText),
			fix:     applyFailedFix(table),
		}
	}

	return desired
}

func (r *sourcedReader) syncReportIssues(ctx context.Context) {
	if r.reporter == nil {
		return
	}
	desired := r.snapshotDesiredIssues()

	r.issueMu.Lock()
	if r.raisedIssues == nil {
		r.raisedIssues = make(map[sourcedIssueKey]sourcedIssueEntry)
	}
	var toClear []sourcedIssueKey
	for key := range r.raisedIssues {
		if _, keep := desired[key]; !keep {
			toClear = append(toClear, key)
		}
	}
	var toRaise []sourcedIssueKey
	for key, entry := range desired {
		if prev, ok := r.raisedIssues[key]; !ok || prev != entry {
			toRaise = append(toRaise, key)
		}
	}
	r.issueMu.Unlock()

	slices.SortFunc(toClear, compareSourcedIssueKey)
	for _, key := range toClear {
		if err := r.reporter.ClearIssue(ctx, key.code, key.subject); err != nil {
			r.warnReportBusFailure("firewall: failed to clear sourced address-group warning on report bus", key, err)
			continue
		}
		r.issueMu.Lock()
		delete(r.raisedIssues, key)
		r.issueMu.Unlock()
	}

	slices.SortFunc(toRaise, compareSourcedIssueKey)
	for _, key := range toRaise {
		entry := desired[key]
		err := r.reporter.RaiseIssue(ctx, sdk.Issue{
			Severity: rpc.ReportWarning,
			Code:     key.code,
			Subject:  key.subject,
			Message:  entry.message,
			Fix:      reportBusFix(entry.fix),
		})
		if err != nil {
			r.warnReportBusFailure("firewall: failed to raise sourced address-group warning on report bus", key, err)
			continue
		}
		r.issueMu.Lock()
		r.raisedIssues[key] = entry
		r.issueMu.Unlock()
	}
}

func (r *sourcedReader) warnReportBusFailure(msg string, key sourcedIssueKey, err error) {
	switch key.code {
	case codeSourcedGroupPending:
		r.log.Warn(msg, "code", codeSourcedGroupPending, "subject", key.subject, "error", err)
	case codeSourcedGroupUnreadable:
		r.log.Warn(msg, "code", codeSourcedGroupUnreadable, "subject", key.subject, "error", err)
	default:
		r.log.Warn(msg, "code", codeSourcedGroupApplyFailed, "subject", key.subject, "error", err)
	}
}

func compareSourcedIssueKey(a, b sourcedIssueKey) int {
	if cmp := strings.Compare(a.code, b.code); cmp != 0 {
		return cmp
	}
	return strings.Compare(a.subject, b.subject)
}

func pendingTableMessage(table string, groups []string) string {
	var tb textbuf.Buffer
	return tb.Str("firewall table ").Str(table).Str(" is held back because sourced policy address-group ").
		Join(groups, ", ").Str(" has no stored members for its current source yet; other firewall tables remain programmed").String()
}

// reportBusFix answers fix when the report bus can carry it. The bus refuses a
// longer one and the warning with it, so the warning then names the command
// that prints the finding with its whole fix.
func reportBusFix(fix string) string {
	if len(fix) <= rpc.ReportFixMax {
		return fix
	}
	return "show doctor"
}

// pendingTableFix names what fills the first missing group of a held table. A
// group whose source is not fully written cannot be fetched, so its owner's
// commands come instead of an update that would be refused.
func pendingTableFix(groups []string, identities map[string]policygroup.SourceIdentity) string {
	partial := identities[groups[0]].Partial
	if partial != nil && partial.Fix != "" {
		return partial.Fix
	}
	var tb textbuf.Buffer
	return tb.Str("update policy address-group ").Str(groups[0]).String()
}

func unreadableGroupMessage(group, errText string) string {
	var tb textbuf.Buffer
	return tb.Str("stored dataset for policy address-group ").Str(group).
		Str(" is unreadable (").Str(errText).Str("); previously enforced firewall tables stay unchanged").String()
}

func unreadableGroupFix(group string) string {
	var tb textbuf.Buffer
	return tb.Str("clear policy address-group ").Str(group).Str(", then update policy address-group ").Str(group).String()
}

func applyFailedMessage(table, errText string) string {
	var tb textbuf.Buffer
	return tb.Str("firewall table ").Str(table).Str(" could not apply refreshed sourced address-group members: ").
		Str(errText).Str("; previously enforced rules stay active and retry is scheduled").String()
}

func applyFailedFix(table string) string {
	var tb textbuf.Buffer
	return tb.Str("show policy address-group; show firewall ruleset | limit name ").Str(table).String()
}
