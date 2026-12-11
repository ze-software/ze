// Design: docs/guide/command-reference.md -- `show route` operational command.
// Owned by the iface component: `show route` reads the kernel routing table
// through the iface backend (iface.ListKernelRoutes). See
// ai/rules/plugins.md and
// docs/architecture/cli/command-namespacing.md (object-rooted commands).

package cmd

import (
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	cmdShowRoute = "show route"

	pipeOpFirst    = "first"
	limitKeyPrefix = "prefix"

	// showRouteLimitRetiredWhy and fixShowRouteFirst answer the retired
	// `show route limit <n>`: the row cap is the `| first` pipe operation.
	showRouteLimitRetiredWhy = "the row cap of show route moved to the first pipe operation"
	fixShowRouteFirst        = cmdShowRoute + " | " + pipeOpFirst + " <n>"
)

// defaultRouteLimit caps the number of entries returned by `show route`
// so an operator on a full DFZ does not turn a single read into a
// multi-hundred-megabyte RPC response. Callers who want a different cap
// use `| first <n>`; when the kernel FIB has more rows than the cap the
// handler trims the response and sets `truncated: true, limit: N` in the
// envelope.
const defaultRouteLimit = 100_000

func init() {
	// Confine `show route` pipes, shape, columns, and address-fields so
	// `show route lookup` never inherits them via longest-prefix lookup.
	command.RegisterChildBoundary(cmdShowRoute, nil)

	command.RegisterShape([]string{cmdShowRoute}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowRoute},
		command.ColumnOrder{"destination", "nexthop", fieldDevice, fieldProtocol, "metric", "family"},
	)
	command.RegisterAddressFields([]string{cmdShowRoute}, "destination", "nexthop")
	command.RegisterPipeFilters([]string{cmdShowRoute},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Filter kernel routes by CIDR prefix or default",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyPrefix},
			KeyKinds:    map[string]string{limitKeyPrefix: valueKindRoutePrefix},
		},
		command.PipeFilter{
			Name:        pipeOpFirst,
			Description: "Cap the number of kernel routes read",
			Argument:    command.ArgCount,
		},
	)
	// One word after the command is the prefix it narrows to
	// (`show route 10.0.0.0/8` runs as `show route | limit prefix 10.0.0.0/8`);
	// the dispatcher rewrites it and refuses any other word.
	command.RegisterDefaultSelector([]string{cmdShowRoute}, command.SelectByKey(limitKeyPrefix))
	// The retired positional row cap `limit <n>` (`show route limit 5`), which
	// the handler once refused, is declared so the dispatcher answers it with
	// the pipe that replaced it. The count is never copied into the fix: it
	// binds no `| limit` key, and `| first` judges it.
	command.RegisterRetiredSpellings([]string{cmdShowRoute},
		command.RetiredSpelling{Pattern: pipeOpLimit + " *", Why: showRouteLimitRetiredWhy, Replacement: fixShowRouteFirst},
	)

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-iface:show-route",
			Handler:    handleShowRoute,
		},
	)
}

// handleShowRoute returns the kernel routing table wrapped in `{"routes": [...]}`.
// Narrow to one CIDR prefix (or `"default"`) via `| limit prefix <cidr>` and
// cap rows via `| first <n>`. It reads pipes only: before this runs, the
// dispatcher rewrites one word typed after the command into `| limit prefix`,
// answers the retired `limit <n>` with `| first <n>`, refuses any other word,
// and judges the prefix by its route-prefix kind; a flag such as the retired
// `--limit` never reaches it either, because the daemon dispatcher refuses
// every flag (flagRefusal in internal/component/plugin/server).
func handleShowRoute(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	ops := validated.PipeOperations()
	filter, filterErr := parseRoutePrefixFilter(ops)
	if filterErr != nil {
		return plugin.OperatorErrorResponse(filterErr), nil //nolint:nilerr // operational error in Response
	}
	limit, limitErr := parseRouteFirstLimit(ops, defaultRouteLimit)
	if limitErr != nil {
		return plugin.OperatorErrorResponse(limitErr), nil //nolint:nilerr // operational error in Response
	}

	// Ask the backend for one more than `limit` so we can detect truncation
	// without a separate count call; the backend stops populating the slice
	// once the cap is hit.
	routes, err := iface.ListKernelRoutes(filter, limit+1)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // operational error via Response
	}
	if routes == nil {
		routes = []iface.KernelRoute{}
	}
	truncated := false
	if len(routes) > limit {
		routes = routes[:limit]
		truncated = true
	}
	data := map[string]any{"routes": routes}
	if truncated {
		data["truncated"] = true
		data["limit"] = limit
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(data)}, nil
}

func parseRoutePrefixFilter(ops []command.PipeOperation) (string, *opererr.Error) {
	prefixes := command.PipeKeyValues(ops, pipeOpLimit, limitKeyPrefix)
	if len(prefixes) > 1 {
		return "", opererr.New(
			"show route: multiple limit prefix filters are not supported",
			"show route narrows to one prefix at a time",
			"show route | limit prefix <cidr>",
		)
	}
	if len(prefixes) == 0 {
		return "", nil
	}
	// The route-prefix kind accepted the value (an IP prefix or default) and
	// answered its canonical spelling, which the backends compare as text.
	return prefixes[0], nil
}

func parseRouteFirstLimit(ops []command.PipeOperation, defaultLimit int) (int, *opererr.Error) {
	limit := defaultLimit
	hasFirst := false
	for _, op := range ops {
		if !strings.EqualFold(op.Name, pipeOpFirst) {
			continue
		}
		if len(op.Args) != 1 {
			return 0, opererr.New(
				"show route: first requires a single positive integer",
				"provide one positive route count after | first",
				"show route | first 50",
			)
		}
		n, err := strconv.Atoi(op.Args[0])
		if err != nil {
			var tb textbuf.Buffer
			tb.Str("show route: invalid first value ").Quoted(op.Args[0])
			return 0, opererr.New(
				tb.String(),
				"first requires a positive integer",
				"show route | first 50",
			)
		}
		if n <= 0 {
			var tb textbuf.Buffer
			tb.Str("show route: invalid first value ").Quoted(op.Args[0])
			return 0, opererr.New(
				tb.String(),
				"first requires a positive integer",
				"show route | first 50",
			)
		}
		if !hasFirst {
			limit = n
			hasFirst = true
			continue
		}
		limit = min(limit, n)
	}
	return limit, nil
}
