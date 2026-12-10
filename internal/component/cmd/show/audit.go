// Design: docs/architecture/api/commands.md -- show audit handler

package show

import (
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zeaudit "github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
)

const showAuditExample = "ze show audit | limit action <type> | first 20"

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

func handleShowAudit(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if len(validated.Tokens()) > 0 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show audit: unexpected positional argument",
			"narrow audit entries through | limit <key> <value> and | first <n>",
			showAuditExample,
		)), nil
	}
	filter, refusal := parseAuditPipeFilter(validated)
	if refusal != nil {
		return refusal, nil
	}
	auditProvider.RLock()
	fn := auditProvider.fn
	auditProvider.RUnlock()
	entries := []zeaudit.Entry{}
	if fn != nil {
		entries = fn(filter)
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{triageKeyEntries: entries, keyCount: len(entries)}}, nil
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
		parsed, err := time.Parse(time.RFC3339, sinceRaw)
		if err != nil {
			return filter, plugin.OperatorErrorResponse(opererr.Wrap(
				err,
				"show audit: invalid since timestamp",
				"since must be an RFC 3339 timestamp such as 2026-09-15T08:00:00Z",
				"ze show audit | limit since 2026-09-15T08:00:00Z",
			))
		}
		filter.Since = parsed
	}

	untilRaw, hasUntil, refusal := extractLimitKeyValue(ops, limitKeyUntil, "ze show audit | limit until 2026-09-15T18:00:00Z")
	if refusal != nil {
		return filter, refusal
	}
	if hasUntil {
		parsed, err := time.Parse(time.RFC3339, untilRaw)
		if err != nil {
			return filter, plugin.OperatorErrorResponse(opererr.Wrap(
				err,
				"show audit: invalid until timestamp",
				"until must be an RFC 3339 timestamp such as 2026-09-15T18:00:00Z",
				"ze show audit | limit until 2026-09-15T18:00:00Z",
			))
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
