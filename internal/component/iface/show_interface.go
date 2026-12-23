// Design: docs/architecture/api/commands.md -- one producer behind both routes of `show interface`
// Related: backend.go -- ListInterfaces and GetInterface, which the answer reads
//
// `show interface` has two routes: the daemon's RPC (cmd/show_interface.go,
// handleShowInterface) and the plain local command `ze show interface`
// (cli/register.go). Both judge the line's pipe operations into one
// ShowInterfaceQuery and answer it here, so the one-word shorthand, its pipe
// form and either route give one answer (AC-9 of
// spec-cli-command-rationalization-families). A route that projected a view
// itself would be a second producer, free to drift from this one.

package iface

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ShowInterfaceCommand is the path of `show interface` on both routes.
const ShowInterfaceCommand = "show interface"

// The pipe operations and `| limit` keys of `show interface`, declared once:
// the registration in cmd/show_interface.go declares them to the dispatcher,
// and NewShowInterfaceQuery reads them.
const (
	ShowInterfaceOpLimit     = "limit"
	ShowInterfaceOpSummary   = "summary"
	ShowInterfaceOpStatus    = "status"
	ShowInterfaceOpErrors    = "errors"
	ShowInterfaceOpCounters  = "counters"
	ShowInterfaceOpExtensive = "extensive"
	ShowInterfaceOpRecursive = "recursive"
	ShowInterfaceKeyName     = "name"
	ShowInterfaceKeyType     = "type"
)

// Keys of the answer's rows and envelope.
const (
	showIfaceFieldInterfaces = "interfaces"
	showIfaceFieldName       = "name"
	showIfaceFieldState      = "state"
	showIfaceFieldType       = "type"
	showIfaceFieldMTU        = "mtu"
	showIfaceFieldAlias      = "alias"
	showIfaceFieldAddress    = "address"
	showIfaceFieldCount      = "count"
	showIfaceFieldStats      = "stats"
)

// Fixes and reasons the refusals of `show interface` share.
const (
	showIfaceFixLimitName = "show interface | limit name <name>"
	showIfaceFixDoctor    = "ze show doctor"
	showIfaceWhyBackend   = "the interface backend returned an error"
)

// interfaceNamesListedMax bounds how many names an unknown-interface refusal
// lists, so a host with thousands of interfaces gives a readable refusal.
const interfaceNamesListedMax = 32

// showInterfaceView is the projection a `show interface` line asks for.
type showInterfaceView uint8

const (
	showIfaceViewDefault showInterfaceView = iota
	showIfaceViewSummary
	showIfaceViewStatus
	showIfaceViewErrors
	showIfaceViewCounters
)

// ShowInterfaceQuery is what one `show interface` line asks: the interface
// and the type it narrows to, the view it projects, and whether the default
// view is expanded. NewShowInterfaceQuery is its only constructor, so a held
// query names at most one interface, one type and one view.
type ShowInterfaceQuery struct {
	names    []string // `| limit name` values: none or one
	types    []string // `| limit type` values: none or one
	views    []showInterfaceView
	expanded bool // `| extensive` or `| recursive`: keep stats and QoS maps
}

// NewShowInterfaceQuery judges the pipe operations of one `show interface`
// line. Every operation is applied or refused: one the query does not know,
// a `| limit` that is not a known key and a value, and a second name or type
// are refused with problem, why and fix, never dropped. Two different views,
// which the dispatcher never hands, are refused as an internal fault.
// The dispatcher has already judged each `| limit` value by its key's kind.
func NewShowInterfaceQuery(ops []command.PipeOperation) (ShowInterfaceQuery, *opererr.Error) {
	var query ShowInterfaceQuery
	for _, op := range ops {
		switch strings.ToLower(op.Name) {
		case ShowInterfaceOpLimit:
			if refusal := query.addLimit(op.Args); refusal != nil {
				return ShowInterfaceQuery{}, refusal
			}
		case ShowInterfaceOpSummary:
			query.addView(showIfaceViewSummary)
		case ShowInterfaceOpStatus:
			query.addView(showIfaceViewStatus)
		case ShowInterfaceOpErrors:
			query.addView(showIfaceViewErrors)
		case ShowInterfaceOpCounters:
			query.addView(showIfaceViewCounters)
		case ShowInterfaceOpExtensive, ShowInterfaceOpRecursive:
			query.expanded = true
		default:
			var problem, why textbuf.Buffer
			problem.Str("show interface: | ").Str(op.Name).Str(" is not an operation of show interface")
			why.Str("show interface answers only the pipe operations it declares, and | ").Str(op.Name).Str(" is not one of them")
			return ShowInterfaceQuery{}, opererr.New(problem.String(), why.String(), ShowInterfaceCommand)
		}
	}
	if len(query.names) > 1 {
		return ShowInterfaceQuery{}, opererr.New(
			"show interface: multiple limit name filters are not supported",
			"show interface narrows to one interface name at a time",
			showIfaceFixLimitName,
		)
	}
	if len(query.types) > 1 {
		return ShowInterfaceQuery{}, opererr.New(
			"show interface: multiple limit type filters are not supported",
			"show interface narrows to one interface type at a time",
			"show interface | limit type <type>",
		)
	}
	// Each of `| summary`, `| status`, `| errors` and `| counters` replaces the
	// answer, so the dispatcher's partition hands the command nothing typed
	// after one: two views are a fault between the two, never a line an
	// operator typed.
	if len(query.views) > 1 {
		return ShowInterfaceQuery{}, command.TwoViewsFault(ShowInterfaceCommand,
			query.views[0].operation(), query.views[1].operation())
	}
	return query, nil
}

// operation answers the pipe operation that selects view. The default view
// has none: no operation adds it to a query (addView).
func (v showInterfaceView) operation() string {
	switch v {
	case showIfaceViewSummary:
		return ShowInterfaceOpSummary
	case showIfaceViewStatus:
		return ShowInterfaceOpStatus
	case showIfaceViewErrors:
		return ShowInterfaceOpErrors
	case showIfaceViewCounters:
		return ShowInterfaceOpCounters
	case showIfaceViewDefault:
		panic("BUG: iface: the default show interface view has no operation")
	default:
		panic("BUG: iface: unknown show interface view")
	}
}

// addLimit records one `| limit <key> <value>` operation.
func (q *ShowInterfaceQuery) addLimit(args []string) *opererr.Error {
	if len(args) == 2 {
		switch strings.ToLower(args[0]) {
		case ShowInterfaceKeyName:
			q.names = append(q.names, args[1])
			return nil
		case ShowInterfaceKeyType:
			q.types = append(q.types, args[1])
			return nil
		}
	}
	var problem textbuf.Buffer
	problem.Str("show interface: | limit ").Join(args, " ").Str(" is not a key of show interface and its value")
	return opererr.New(problem.String(),
		"show interface narrows by | limit name <name> or | limit type <type>",
		showIfaceFixLimitName)
}

// addView records one view operation; the same view typed twice is one view.
func (q *ShowInterfaceQuery) addView(view showInterfaceView) {
	if !slices.Contains(q.views, view) {
		q.views = append(q.views, view)
	}
}

// Name answers the interface the query narrows to, and whether it names one.
func (q ShowInterfaceQuery) Name() (name string, named bool) {
	if len(q.names) == 0 {
		return "", false
	}
	return q.names[0], true
}

// view answers the one view the query projects: the default when it names none.
func (q ShowInterfaceQuery) view() showInterfaceView {
	if len(q.views) == 0 {
		return showIfaceViewDefault
	}
	return q.views[0]
}

// Answer reads the active backend and answers the query as the payload both
// routes return: the matched interfaces, projected into the query's view.
// A refusal is the operator's answer (an unknown interface, a word that names no
// type, a name and type that do not match, a backend error), never an empty
// answer in its place. A type Ze knows that no interface has, and a view with
// nothing to show of the matched interfaces (`| errors` on a clean host), are
// answers with no rows.
func (q ShowInterfaceQuery) Answer() (plugin.Map, *opererr.Error) {
	matched, refusal := q.matched()
	if refusal != nil {
		return nil, refusal
	}
	switch q.view() {
	case showIfaceViewSummary:
		return showInterfaceSummary(matched), nil
	case showIfaceViewStatus:
		return showInterfaceStatus(matched), nil
	case showIfaceViewErrors:
		return showInterfaceErrors(matched), nil
	case showIfaceViewCounters:
		return showInterfaceCounters(matched), nil
	case showIfaceViewDefault:
		return showInterfaceEnvelope(matched, q.expanded), nil
	default:
		panic("BUG: iface: unknown show interface view")
	}
}

// matched answers the interfaces the query narrows to.
func (q ShowInterfaceQuery) matched() ([]InterfaceInfo, *opererr.Error) {
	if name, named := q.Name(); named {
		return q.matchedByName(name)
	}
	ifaces, err := ListInterfaces()
	if err != nil {
		return nil, opererr.Wrap(err, "show interface: could not list interfaces", showIfaceWhyBackend, showIfaceFixDoctor)
	}
	if len(q.types) == 0 {
		if ifaces == nil {
			return []InterfaceInfo{}, nil
		}
		return ifaces, nil
	}
	wanted := q.types[0]
	filtered := filterInterfacesByType(ifaces, wanted)
	if len(filtered) != 0 {
		return filtered, nil
	}
	if slices.Contains(KnownInterfaceTypes(), strings.ToLower(wanted)) {
		return filtered, nil
	}
	return nil, absentInterfaceTypeRefusal(wanted)
}

// matchedByName answers the one interface called name, refused when the
// backend does not hold it or when its type is not the one the query asks for.
func (q ShowInterfaceQuery) matchedByName(name string) ([]InterfaceInfo, *opererr.Error) {
	info, err := GetInterface(name)
	if errors.Is(err, ErrInterfaceNotFound) {
		return nil, unknownInterfaceRefusal(name)
	}
	if err != nil {
		return nil, opererr.Wrap(err, "show interface: could not read interface "+name, showIfaceWhyBackend, ShowInterfaceCommand)
	}
	if len(q.types) == 1 && !hasShownType(info, q.types[0]) {
		var tb textbuf.Buffer
		tb.Str("interface ").Quoted(name).Str(" has type ").Quoted(info.Type).Str(", not ").Quoted(q.types[0])
		return nil, opererr.New(
			tb.String(),
			"the requested name and type limits do not match the same interface",
			"show interface | limit name "+name,
		)
	}
	return []InterfaceInfo{*info}, nil
}

// hasShownType reports whether info is an interface of the type wanted (HasInterfaceType), or
// a port of a configured cross-connect when that is the type. The kernel calls such a port a
// veth, so only the running config tells the two apart.
func hasShownType(info *InterfaceInfo, wanted string) bool {
	if HasInterfaceType(info, wanted) {
		return true
	}
	if !strings.EqualFold(zeTypeCrossConnect, wanted) {
		return false
	}
	running := runningConfig.Load()
	return running != nil && running.ifaceType(info.Name) == zeTypeCrossConnect
}

// filterInterfacesByType keeps the interfaces of the type wanted (hasShownType).
func filterInterfacesByType(ifaces []InterfaceInfo, wanted string) []InterfaceInfo {
	filtered := make([]InterfaceInfo, 0, len(ifaces))
	for i := range ifaces {
		if hasShownType(&ifaces[i], wanted) {
			filtered = append(filtered, ifaces[i])
		}
	}
	return filtered
}

// unknownInterfaceRefusal refuses `| limit name <name>` for an interface the
// backend does not hold, listing the ones it holds: a name kind's owner
// refuses a name it does not hold, so an unknown interface never answers no
// rows (AC-13 of spec-cli-command-rationalization-families).
func unknownInterfaceRefusal(name string) *opererr.Error {
	ifaces, err := ListInterfaces()
	if err != nil {
		return opererr.Wrap(err, "show interface: could not list interfaces", showIfaceWhyBackend, showIfaceFixDoctor)
	}
	names := make([]string, 0, len(ifaces))
	for i := range ifaces {
		names = append(names, ifaces[i].Name)
	}
	slices.Sort(names)
	var problem textbuf.Buffer
	problem.Str("show interface: unknown interface ").Quoted(name)
	if len(names) == 0 {
		return opererr.New(problem.String(), "the interface backend lists no interface on this host", ShowInterfaceCommand)
	}
	var why textbuf.Buffer
	why.Str("the interfaces on this host are ").Join(names[:min(len(names), interfaceNamesListedMax)], ", ")
	if len(names) > interfaceNamesListedMax {
		why.Str(" and ").Int(int64(len(names) - interfaceNamesListedMax)).Str(" more")
	}
	return opererr.New(problem.String(), why.String(), "show interface | limit name "+names[0])
}

// absentInterfaceTypeRefusal refuses `| limit type <wanted>` when Ze knows no
// type of that name and no listed interface has it, in the words of the key's
// own type: the interface-type kind refuses such a value when the dispatcher
// judges the line, but it accepts any word while no backend is loaded, and both
// routes load theirs after that judgment. The list can be read now, so the kind
// is asked again, and a line gets one answer, whether or not a backend was
// loaded when it was typed. `| limit type` reaches a query only through the
// declaration that names the kind (cmd/show_interface.go), so the kind always
// judges it.
func absentInterfaceTypeRefusal(wanted string) *opererr.Error {
	_, verdict, refusal := command.JudgeKeyValue(ShowInterfaceCommand, ShowInterfaceCommand,
		ShowInterfaceOpLimit, ShowInterfaceKeyType, wanted)
	if verdict == command.KeyValueRefused {
		return refusal
	}
	// The kind reads the list itself, so an interface of the type that came up
	// since the query read its own makes the kind accept the value.
	fix := "show interface | limit type " + wanted
	return opererr.New(
		"show interface: the interfaces changed while ze read them",
		"no interface had the type asked for when ze listed them, and the list is no longer the same",
		fix)
}

// showInterfaceEnvelope is the default view: every field of each interface,
// with the counters and QoS maps kept only when expanded.
func showInterfaceEnvelope(ifaces []InterfaceInfo, expanded bool) plugin.Map {
	out := make([]InterfaceInfo, len(ifaces))
	copy(out, ifaces)
	if !expanded {
		for i := range out {
			out[i].Stats = nil
			out[i].CounterGeneration = 0
			out[i].IngressQoSMap = nil
			out[i].EgressQoSMap = nil
		}
	}
	return plugin.Map{showIfaceFieldInterfaces: out}
}

// showInterfaceSummary is `| summary`: one compact row per interface.
func showInterfaceSummary(ifaces []InterfaceInfo) plugin.Map {
	rows := make([]map[string]any, 0, len(ifaces))
	for i := range ifaces {
		row := map[string]any{
			showIfaceFieldName:  ifaces[i].Name,
			showIfaceFieldState: ifaces[i].State,
			showIfaceFieldMTU:   ifaces[i].MTU,
		}
		if len(ifaces[i].Addresses) > 0 {
			row[showIfaceFieldAddress] = ifaces[i].Addresses[0].Address + textbuf.StrInt("/", int64(ifaces[i].Addresses[0].PrefixLength))
		}
		rows = append(rows, row)
	}
	return plugin.Map{
		showIfaceFieldInterfaces: rows,
		showIfaceFieldCount:      len(rows),
	}
}

// showInterfaceStatus is `| status`: the operational state of each interface
// and the up and down totals.
func showInterfaceStatus(ifaces []InterfaceInfo) plugin.Map {
	rows := make([]map[string]any, 0, len(ifaces))
	up := 0
	down := 0
	for i := range ifaces {
		if strings.EqualFold(ifaces[i].State, LinkStateUp) {
			up++
		} else {
			down++
		}
		row := map[string]any{
			showIfaceFieldName:  ifaces[i].Name,
			showIfaceFieldState: ifaces[i].State,
			showIfaceFieldType:  ifaces[i].Type,
			showIfaceFieldMTU:   ifaces[i].MTU,
		}
		if ifaces[i].Alias != "" {
			row[showIfaceFieldAlias] = ifaces[i].Alias
		}
		rows = append(rows, row)
	}
	return plugin.Map{
		showIfaceFieldInterfaces: rows,
		"total":                  len(rows),
		"up":                     up,
		"down":                   down,
	}
}

// showInterfaceErrors is `| errors`: the interfaces with a non-zero error or
// drop counter.
func showInterfaceErrors(ifaces []InterfaceInfo) plugin.Map {
	rows := make([]map[string]any, 0, len(ifaces))
	for i := range ifaces {
		s := ifaces[i].Stats
		if s == nil {
			continue
		}
		if s.RxErrors == 0 && s.RxDropped == 0 && s.TxErrors == 0 && s.TxDropped == 0 {
			continue
		}
		rows = append(rows, map[string]any{
			showIfaceFieldName: ifaces[i].Name,
			"rx-errors":        s.RxErrors,
			"rx-dropped":       s.RxDropped,
			"tx-errors":        s.TxErrors,
			"tx-dropped":       s.TxDropped,
		})
	}
	return plugin.Map{showIfaceFieldInterfaces: rows}
}

// showInterfaceCounters is `| counters`: the Rx and Tx counters of each
// interface.
func showInterfaceCounters(ifaces []InterfaceInfo) plugin.Map {
	rows := make([]map[string]any, 0, len(ifaces))
	for i := range ifaces {
		rows = append(rows, interfaceCountersRow(&ifaces[i]))
	}
	return plugin.Map{showIfaceFieldInterfaces: rows}
}

func interfaceCountersRow(info *InterfaceInfo) map[string]any {
	if info.Stats == nil {
		return map[string]any{
			showIfaceFieldName:  info.Name,
			showIfaceFieldStats: "no counters available",
		}
	}
	return map[string]any{
		showIfaceFieldName:  info.Name,
		showIfaceFieldStats: info.Stats,
	}
}
