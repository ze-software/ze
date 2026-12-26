// Design: docs/architecture/api/commands.md -- show audit handler

package show

import (
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	zeaudit "github.com/ze-software/ze/internal/core/audit"
)

var auditProvider struct {
	sync.RWMutex
	fn func(zeaudit.Filter) []zeaudit.Entry
}

// RegisterAuditProvider sets the provider used by show audit.
func RegisterAuditProvider(fn func(zeaudit.Filter) []zeaudit.Entry) {
	auditProvider.Lock()
	auditProvider.fn = fn
	auditProvider.Unlock()
}

// handleShowAudit answers the audit log narrowed by its pipes. A word typed
// after the command is its `| limit actor` value, rewritten by the dispatcher
// (the default selector in register_limit_kinds.go), and the dispatcher judged
// every `| limit` value by its key's kind before the handler runs.
func handleShowAudit(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	filter, refusal := parseAuditPipeFilter(validated)
	if refusal != nil {
		return refusal, nil
	}
	auditProvider.RLock()
	fn := auditProvider.fn
	auditProvider.RUnlock()
	entries := []zeaudit.Entry{}
	if fn != nil {
		if refusal := unheldAuditName(fn, filter); refusal != nil {
			return refusal, nil
		}
		entries = fn(filter)
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{diagnosticsKeyEntries: entries, keyCount: len(entries)}}, nil
}

func parseAuditPipeFilter(validated command.ValidatedArgs) (zeaudit.Filter, *plugin.Response) {
	var filter zeaudit.Filter
	ops := validated.PipeOperations()

	opID, _, refusal := extractLimitOperationTarget(validated, "ze show audit | limit operation <id>")
	if refusal != nil {
		return filter, refusal
	}
	filter.OpID = opID

	action, _, refusal := extractLimitKeyValue(ops, limitKeyAction, "ze show audit | limit action <type>")
	if refusal != nil {
		return filter, refusal
	}
	filter.Action = action

	actor, _, refusal := extractLimitKeyValue(ops, limitKeyActor, "ze show audit | limit actor <name>")
	if refusal != nil {
		return filter, refusal
	}
	filter.Actor = actor

	surface, _, refusal := extractLimitKeyValue(ops, limitKeySurface, "ze show audit | limit surface <name>")
	if refusal != nil {
		return filter, refusal
	}
	filter.Surface = surface

	sinceRaw, hasSince, refusal := extractLimitKeyValue(ops, limitKeySince, "ze show audit | limit since 2026-09-15T08:00:00Z")
	if refusal != nil {
		return filter, refusal
	}
	if hasSince {
		parsed, refusal := auditInstant(limitKeySince, sinceRaw)
		if refusal != nil {
			return filter, refusal
		}
		filter.Since = parsed
	}

	untilRaw, hasUntil, refusal := extractLimitKeyValue(ops, limitKeyUntil, "ze show audit | limit until 2026-09-15T18:00:00Z")
	if refusal != nil {
		return filter, refusal
	}
	if hasUntil {
		parsed, refusal := auditInstant(limitKeyUntil, untilRaw)
		if refusal != nil {
			return filter, refusal
		}
		filter.Until = parsed
	}

	limit, refusal := extractFirstPipeCount(ops, 0, 0, cmdShowAudit, "ze show audit | first 20")
	if refusal != nil {
		return filter, refusal
	}
	filter.Limit = limit

	return filter, nil
}

// auditInstant converts a `| limit since` or `| limit until` value the
// audit-time kind already accepted. A value it cannot parse never came
// through the dispatcher, so it is an internal fault, not an operator error.
func auditInstant(key, value string) (time.Time, *plugin.Response) {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, &plugin.Response{
			Status: plugin.StatusError,
			Error:  "show audit: internal fault: | limit " + key + " value " + value + " passed the audit-time kind and is not RFC 3339: " + err.Error(),
		}
	}
	return parsed, nil
}

// unheldAuditName refuses a `| limit actor` or `| limit operation` value the
// audit log holds no entry for, listing the ones it holds, judged against the
// whole log rather than the filtered answer.
func unheldAuditName(fn func(zeaudit.Filter) []zeaudit.Entry, filter zeaudit.Filter) *plugin.Response {
	if filter.Actor == "" {
		if filter.OpID == "" {
			return nil
		}
	}
	all := fn(zeaudit.Filter{})
	// A client chooses the actor of a refused login by trying to log in, so the
	// fix is built only from an actor that another record names.
	actors := make([]string, 0, len(all))
	knownActors := make([]string, 0, len(all))
	opIDs := make([]string, 0, len(all))
	for i := range all {
		actors = append(actors, all[i].Actor)
		opIDs = append(opIDs, all[i].OpID)
		if all[i].Action != zeaudit.ActionAuthFail {
			knownActors = append(knownActors, all[i].Actor)
		}
	}
	if filter.Actor != "" {
		if refusal := unheldNameRefusalWithFix(cmdShowAudit, limitKeyActor, filter.Actor, actors, knownActors, false); refusal != nil {
			return refusal
		}
	}
	if filter.OpID != "" {
		return unheldNameRefusal(cmdShowAudit, limitKeyOperation, filter.OpID, opIDs, false)
	}
	return nil
}
