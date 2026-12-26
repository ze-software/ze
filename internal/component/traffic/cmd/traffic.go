// Design: docs/architecture/api/commands.md -- show verb RPC registration
// Related: show.go -- FormatQoS / FormatQoSMap CLI formatting helpers
// Related: show_test.go -- formatting unit tests

package cmd

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	cmdShowTrafficControl = "show traffic control"
	pipeOpLimit           = "limit"
	limitKeyName          = "name"
	fixShowTrafficControl = "ze show traffic control | limit name <interface>"
	keyInterface          = "interface"
	keyQdisc              = "qdisc"
	keyHandle             = "handle"
	keyRateBps            = "rate-bps"
	keyClassCount         = "class-count"
	keyDefaultClass       = "default-class"
	keyStats              = "stats"
)

func init() {
	command.RegisterShape([]string{cmdShowTrafficControl}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowTrafficControl},
		command.ColumnOrder{
			keyInterface, keyQdisc, keyHandle, keyRateBps, keyClassCount, "filter-count",
			"bytes", "packets", "drops", "overlimits", "qlen", "backlog", "requeues",
		},
	)
	command.RegisterAddressFields([]string{cmdShowTrafficControl})
	command.RegisterPipeFilters([]string{cmdShowTrafficControl}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Show the full qdisc and class breakdown of one interface",
		Argument:    command.ArgText,
		Keys:        []string{limitKeyName},
		KeyKinds:    map[string]string{limitKeyName: command.ValueKindName},
	})
	// `show traffic control eth0` runs as `show traffic control | limit name
	// eth0` (the 2026-12-09 ruling): the dispatcher rewrites the word, so the
	// handler reads no positional word.
	command.RegisterDefaultSelector([]string{cmdShowTrafficControl}, command.SelectByKey(limitKeyName))

	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-traffic:show-traffic",
			Handler:    handleShowTraffic,
		},
	)
}

// handleShowTraffic lists every interface's qdisc summary, or the full qdisc
// and class breakdown of the one interface `| limit name <interface>` names.
// A word typed after the command reaches it already rewritten into that pipe
// form by the dispatcher (the command's default selector), which also judged
// the value by the name kind.
func handleShowTraffic(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	names := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyName)
	if len(names) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show traffic control: multiple limit name filters are not supported",
			"show traffic control narrows to one interface at a time",
			fixShowTrafficControl,
		)), nil
	}

	if len(names) == 1 {
		qos, qErr := traffic.ReadQdiscs(names[0])
		if errors.Is(qErr, traffic.ErrNoBackendAvailable) {
			return &plugin.Response{Status: plugin.StatusError, Error: qErr.Error()}, nil //nolint:nilerr // operational error in Response
		}
		if qErr != nil {
			return plugin.OperatorErrorResponse(unreadInterfaceRefusal(names[0], qErr)), nil
		}
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   buildTrafficDetail(qos),
		}, nil
	}

	list, err := traffic.ReadAllQdiscs()
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // operational error in Response
	}

	rows := make([]map[string]any, 0, len(list))
	for i := range list {
		rows = append(rows, buildTrafficSummaryRow(&list[i]))
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{"interfaces": rows, "count": len(rows)},
	}, nil
}

// unreadInterfaceRefusal refuses `| limit name <name>` when the backend could
// not read that interface, the answer to a name traffic control does not hold,
// and lists the interfaces it does hold so the operator need not ask twice.
// The backend's error stays the cause: a read failure on a known interface
// reads as itself rather than as a missing name.
func unreadInterfaceRefusal(name string, cause error) *opererr.Error {
	var problem, why textbuf.Buffer
	problem.Str("show traffic control: cannot read interface ").Quoted(name)
	all, listErr := traffic.ReadAllQdiscs()
	switch {
	case listErr != nil:
		why.Str("the interface list could not be read either: ").Str(listErr.Error())
	case len(all) == 0:
		why.Str("traffic control holds no interface")
	default:
		held := make([]string, 0, len(all))
		for i := range all {
			held = append(held, all[i].Interface)
		}
		slices.Sort(held)
		why.Str("traffic control holds the interfaces ").Str(textbuf.Join(held, ", "))
	}
	return opererr.Wrap(cause, problem.String(), why.String(), cmdShowTrafficControl)
}

func buildTrafficDetail(qos traffic.InterfaceQoS) plugin.Map {
	classes := make([]map[string]any, len(qos.Qdisc.Classes))
	for i := range qos.Qdisc.Classes {
		cls := &qos.Qdisc.Classes[i]
		entry := map[string]any{
			"name":     cls.Name,
			keyHandle:  cls.Handle,
			keyRateBps: cls.Rate,
			"ceil-bps": cls.Ceil,
			"priority": cls.Priority,
		}
		if cls.Stats != nil {
			entry[keyStats] = qdiscStatsMap(cls.Stats)
		}
		classes[i] = entry
	}

	data := plugin.Map{
		keyInterface:    qos.Interface,
		keyQdisc:        qos.Qdisc.KindName(),
		keyHandle:       qos.Qdisc.Handle,
		keyRateBps:      qos.Qdisc.RateBps,
		keyClassCount:   len(qos.Qdisc.Classes),
		keyDefaultClass: qos.Qdisc.DefaultClass,
		"classes":       classes,
	}
	if qos.Qdisc.Stats != nil {
		data[keyStats] = qdiscStatsMap(qos.Qdisc.Stats)
	}
	return data
}

func buildTrafficSummaryRow(qos *traffic.InterfaceQoS) map[string]any {
	filterCount := 0
	for j := range qos.Qdisc.Classes {
		filterCount += len(qos.Qdisc.Classes[j].Filters)
	}
	row := map[string]any{
		keyInterface:   qos.Interface,
		keyQdisc:       qos.Qdisc.KindName(),
		keyHandle:      qos.Qdisc.Handle,
		keyRateBps:     qos.Qdisc.RateBps,
		keyClassCount:  len(qos.Qdisc.Classes),
		"filter-count": filterCount,
	}
	if qos.Qdisc.Stats != nil {
		addQdiscStatsFields(row, qos.Qdisc.Stats)
	}
	return row
}

// addQdiscStatsFields writes the seven live qdisc/class statistic keys into
// dst. Caller MUST pass a non-nil s; nil stats are omitted so backends without
// Linux egress queue telemetry never report synthetic zeros.
func addQdiscStatsFields(dst map[string]any, s *traffic.QdiscStats) {
	dst["bytes"] = s.Bytes
	dst["packets"] = s.Packets
	dst["qlen"] = s.Qlen
	dst["backlog"] = s.Backlog
	dst["drops"] = s.Drops
	dst["overlimits"] = s.Overlimits
	dst["requeues"] = s.Requeues
}

func qdiscStatsMap(s *traffic.QdiscStats) map[string]any {
	m := make(map[string]any, 7)
	addQdiscStatsFields(m, s)
	return m
}
