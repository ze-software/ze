// Design: docs/architecture/cli/output-and-pipes.md -- structured envelopes and pipe views for show isis*
// Related: register.go -- OnExecuteCommand dispatches here; commandDecls and pipeDecls declare these views
// Related: cmd_show.go -- builtin RPC proxies forwarding show isis* and clear isis*
// Related: show.go -- interface, hostname, and SPF-log snapshot producers
// Related: circuits.go -- neighborSnapshot producer
// Related: lsdb_wiring.go -- databaseSnapshot and databaseDetailSnapshot producers
// Related: spf_wiring.go -- routeSnapshot and routeSnapshotV6 producers

package isis

import (
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/isis/lsdb"
	"github.com/ze-software/ze/internal/plugins/isis/spf"
	"github.com/ze-software/ze/internal/plugins/isis/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	shapeDoc = "doc"
	shapeTab = "tab"

	pipeOpStatus    = "status"
	pipeOpSummary   = "summary"
	pipeOpDepth     = "depth"
	pipeOpRecursive = "recursive"
	pipeOpLimit     = "limit"

	pipeArgNone  = "none"
	pipeArgText  = "text"
	pipeArgCount = "count"

	limitKeyFamily = "family"

	routeFamilyIPv4Unicast = "ipv4/unicast"
	routeFamilyIPv6Unicast = "ipv6/unicast"
	routeFamilyIPv4Hyphen  = "ipv4-unicast"
	routeFamilyIPv6Hyphen  = "ipv6-unicast"

	colSystemID  = "system-id"
	colLevel     = "level"
	colIPv4      = "ipv4"
	colIPv6      = "ipv6"
	colNextHop   = "next-hop"
	colInterface = "interface"

	// The count keys the summary and status views answer, which the command
	// declarations also name as columns.
	keyInterfacesTotal  = "interfaces-total"
	keyInterfacesActive = "interfaces-active"
	keyAdjacenciesUp    = "adjacencies-up"
	keyLSPsL1           = "lsps-l1"
	keyLSPsL2           = "lsps-l2"
	keyRoutesIPv4       = "routes-ipv4"
	keyRoutesIPv6       = "routes-ipv6"

	tokenLevel1  = "l1"
	tokenLevel2  = "l2"
	tokenStateUp = "up"

	// retiredWordDetail is the word of the retired `show isis database
	// detail`, declared as a retired spelling of `show isis database`.
	retiredWordDetail = "detail"
	// whyRetiredDatabaseDetail is the why its refusal gives.
	whyRetiredDatabaseDetail = "TLV detail expansion moved onto show isis database via | depth 2 or | recursive"
)

// isisOverview is the bare `show isis` speaker overview document.
type isisOverview struct {
	Configured         bool     `json:"configured"`
	SystemID           string   `json:"system-id"`
	Hostname           string   `json:"hostname"`
	Level              string   `json:"level"`
	NETs               []string `json:"nets"`
	MetricStyle        string   `json:"metric-style"`
	Overload           bool     `json:"overload"`
	Draining           bool     `json:"draining"`
	LSPLifetime        uint16   `json:"lsp-lifetime"`
	LSPRefreshInterval uint16   `json:"lsp-refresh-interval"`
	InterfacesTotal    int      `json:"interfaces-total"`
	InterfacesActive   int      `json:"interfaces-active"`
	AdjacenciesTotal   int      `json:"adjacencies-total"`
	AdjacenciesUp      int      `json:"adjacencies-up"`
	LSPsL1             int      `json:"lsps-l1"`
	LSPsL2             int      `json:"lsps-l2"`
	RoutesIPv4         int      `json:"routes-ipv4"`
	RoutesIPv6         int      `json:"routes-ipv6"`
	SPFRuns            int      `json:"spf-runs"`
}

// isisStatus is the `show isis | status` health document.
type isisStatus struct {
	Configured       bool   `json:"configured"`
	Healthy          bool   `json:"healthy"`
	SystemID         string `json:"system-id"`
	Level            string `json:"level"`
	Overload         bool   `json:"overload"`
	Draining         bool   `json:"draining"`
	InterfacesTotal  int    `json:"interfaces-total"`
	InterfacesActive int    `json:"interfaces-active"`
	AdjacenciesTotal int    `json:"adjacencies-total"`
	AdjacenciesUp    int    `json:"adjacencies-up"`
	LSPsL1           int    `json:"lsps-l1"`
	LSPsL2           int    `json:"lsps-l2"`
	RoutesIPv4       int    `json:"routes-ipv4"`
	RoutesIPv6       int    `json:"routes-ipv6"`
}

// isisSummary is the `show isis | summary` compact totals document.
type isisSummary struct {
	Configured      bool   `json:"configured"`
	SystemID        string `json:"system-id"`
	Level           string `json:"level"`
	InterfacesTotal int    `json:"interfaces-total"`
	AdjacenciesUp   int    `json:"adjacencies-up"`
	LSPsTotal       int    `json:"lsps-total"`
	RoutesTotal     int    `json:"routes-total"`
	SPFRuns         int    `json:"spf-runs"`
}

// isisRouteRow is one row in the unified `show isis route` envelope carrying
// its address family alongside the SPF snapshot fields.
type isisRouteRow struct {
	Prefix         string                 `json:"prefix"`
	Family         string                 `json:"family"`
	Metric         uint64                 `json:"metric"`
	Level          string                 `json:"level"`
	UpDown         bool                   `json:"up-down,omitempty"`
	External       bool                   `json:"external,omitempty"`
	ExternalMetric bool                   `json:"external-metric,omitempty"`
	InternalMetric uint64                 `json:"internal-metric,omitempty"`
	NextHops       []spf.RouteSnapshotHop `json:"next-hops"`
}

// executeCommand dispatches the surviving `show isis*` and `clear isis*`
// commands with their declared pipe operations. It is handed no word typed
// after the command: no IS-IS command declares a leaf, so the daemon judged
// every such word before the command reached this process (a lone view word or
// a declared default selector's value rewritten into its pipe
// stage, the retired `show isis database detail` answered by its declared
// retired spelling, every other word refused), on the dispatcher's route and
// on ForwardToPlugin's alike (command.ValidateModelArgs).
func (e *engine) executeCommand(cmd string, pipes []sdk.PipeOperation) (string, any, error) {
	switch cmd {
	case cmdShowISIS:
		return e.showISIS(pipes)
	case cmdShowNeighbor:
		return e.showNeighbor(pipes)
	case cmdShowDatabase:
		return e.showDatabase(pipes)
	case cmdShowRoute:
		return e.showRoute(pipes)
	case cmdShowInterface:
		return e.showInterface(pipes)
	case cmdShowHostname:
		return e.showHostname(pipes)
	case cmdShowSPFLog:
		return e.showSPFLog(pipes)
	case cmdClearAdjacency:
		n := e.clearAdjacencies()
		return rpc.StatusDone, clearResult{Action: cmdClearAdjacency, Cleared: n}, nil
	case cmdClearCounters:
		e.clearCounters()
		return rpc.StatusDone, clearResult{Action: cmdClearCounters, Cleared: 0}, nil
	default:
		return rpc.StatusError, "", opererr.New(
			"unknown command: "+cmd,
			"The IS-IS plugin does not provide this command.",
			"ze help command isis",
		)
	}
}

func toCommandPipeOps(operations []sdk.PipeOperation) []command.PipeOperation {
	if len(operations) == 0 {
		return nil
	}
	out := make([]command.PipeOperation, len(operations))
	for i, op := range operations {
		out[i] = command.PipeOperation{Name: op.Name, Args: op.Args}
	}
	return out
}

// statusSummaryFlags reports whether cmdOps, the operations handed cmd, carry
// `| status` and `| summary`. The dispatcher's partition hands a command one
// of them at most: each replaces the answer, so one typed after the other runs
// as the catalog's generic over the first one's answer and never reaches this
// plugin. Both handed anyway are a fault between the dispatcher and this
// plugin, answered as one (command.TwoViewsFault) rather than with one view
// dropped.
func statusSummaryFlags(cmd string, cmdOps []command.PipeOperation) (wantStatus, wantSummary bool, err error) {
	wantStatus = command.HasPipeOperation(cmdOps, pipeOpStatus)
	wantSummary = command.HasPipeOperation(cmdOps, pipeOpSummary)
	if wantStatus {
		if wantSummary {
			return false, false, command.TwoViewsFault(cmd, pipeOpStatus, pipeOpSummary)
		}
	}
	return wantStatus, wantSummary, nil
}

// showISIS renders bare `show isis`, `show isis | status`, and `show isis | summary`.
func (e *engine) showISIS(pipes []sdk.PipeOperation) (string, any, error) {
	cmdOps := toCommandPipeOps(pipes)
	wantStatus, wantSummary, err := statusSummaryFlags(cmdShowISIS, cmdOps)
	if err != nil {
		return rpc.StatusError, "", err
	}

	e.mu.Lock()
	cfg := e.cfg
	e.mu.Unlock()

	draining := e.draining.Load()
	overload := cfg.Overload || draining

	nets := make([]string, 0, len(cfg.NETs))
	for _, n := range cfg.NETs {
		nets = append(nets, n.String())
	}

	interfacesTotal := 0
	for _, ic := range cfg.Interfaces {
		if ic.Enabled {
			interfacesTotal++
		}
	}

	e.circuitsMu.RLock()
	interfacesActive := len(e.circuitByName)
	adjacenciesTotal := 0
	adjacenciesUp := 0
	for _, c := range e.circuitByName {
		adjacenciesTotal += len(c.Table().Snapshot())
		adjacenciesUp += c.Table().UpCount()
	}
	e.circuitsMu.RUnlock()

	lspsL1 := 0
	lspsL2 := 0
	if e.lsdb != nil {
		lspsL1 = e.lsdb.Len(lsdb.Level1)
		lspsL2 = e.lsdb.Len(lsdb.Level2)
	}

	routesV4 := len(e.routeSnapshot())
	routesV6 := len(e.routeSnapshotV6())
	spfRuns := len(e.spfLogSnapshot())

	systemID := ""
	if cfg.Present() {
		systemID = cfg.SystemID.String()
	}

	if wantStatus {
		return rpc.StatusDone, isisStatus{
			Configured:       cfg.Present(),
			Healthy:          cfg.Present() && !overload && !draining,
			SystemID:         systemID,
			Level:            cfg.Level.String(),
			Overload:         overload,
			Draining:         draining,
			InterfacesTotal:  interfacesTotal,
			InterfacesActive: interfacesActive,
			AdjacenciesTotal: adjacenciesTotal,
			AdjacenciesUp:    adjacenciesUp,
			LSPsL1:           lspsL1,
			LSPsL2:           lspsL2,
			RoutesIPv4:       routesV4,
			RoutesIPv6:       routesV6,
		}, nil
	}
	if wantSummary {
		return rpc.StatusDone, isisSummary{
			Configured:      cfg.Present(),
			SystemID:        systemID,
			Level:           cfg.Level.String(),
			InterfacesTotal: interfacesTotal,
			AdjacenciesUp:   adjacenciesUp,
			LSPsTotal:       lspsL1 + lspsL2,
			RoutesTotal:     routesV4 + routesV6,
			SPFRuns:         spfRuns,
		}, nil
	}

	return rpc.StatusDone, isisOverview{
		Configured:         cfg.Present(),
		SystemID:           systemID,
		Hostname:           cfg.Hostname,
		Level:              cfg.Level.String(),
		NETs:               nets,
		MetricStyle:        cfg.MetricStyle.String(),
		Overload:           overload,
		Draining:           draining,
		LSPLifetime:        cfg.LSPLifetime,
		LSPRefreshInterval: cfg.LSPRefreshInterval,
		InterfacesTotal:    interfacesTotal,
		InterfacesActive:   interfacesActive,
		AdjacenciesTotal:   adjacenciesTotal,
		AdjacenciesUp:      adjacenciesUp,
		LSPsL1:             lspsL1,
		LSPsL2:             lspsL2,
		RoutesIPv4:         routesV4,
		RoutesIPv6:         routesV6,
		SPFRuns:            spfRuns,
	}, nil
}

// showNeighbor renders `show isis neighbor` wrapped in `{"neighbors": [...]}`.
func (e *engine) showNeighbor(pipes []sdk.PipeOperation) (string, any, error) {
	cmdOps := toCommandPipeOps(pipes)
	wantStatus, wantSummary, err := statusSummaryFlags(cmdShowNeighbor, cmdOps)
	if err != nil {
		return rpc.StatusError, "", err
	}

	systemID, err := identityLimit(cmdShowNeighbor, colSystemID, cmdOps)
	if err != nil {
		return rpc.StatusError, "", err
	}
	if systemID != "" {
		id, parseErr := types.ParseSystemID(systemID)
		if parseErr != nil {
			return rpc.StatusError, "", opererr.New("invalid IS-IS system ID in | limit system-id",
				"the dispatcher sent an invalid system ID", cmdShowNeighbor+" | limit system-id "+exampleSystemID)
		}
		systemID = id.String()
	}
	rows := e.neighborSnapshot(systemID)
	upCount := 0
	l1Count := 0
	l2Count := 0
	for _, raw := range rows {
		row, ok := raw.(neighborRow)
		if !ok {
			continue
		}
		if row.State == tokenStateUp {
			upCount++
		}
		if row.Level == tokenLevel1 {
			l1Count++
		}
		if row.Level == tokenLevel2 {
			l2Count++
		}
	}

	if wantStatus {
		return rpc.StatusDone, map[string]any{
			"neighbors-total": len(rows),
			"neighbors-up":    upCount,
			"neighbors-l1":    l1Count,
			"neighbors-l2":    l2Count,
			"neighbors":       rows,
		}, nil
	}
	if wantSummary {
		return rpc.StatusDone, map[string]any{
			"neighbors-total": len(rows),
			"neighbors-up":    upCount,
			"neighbors-l1":    l1Count,
			"neighbors-l2":    l2Count,
		}, nil
	}
	return rpc.StatusDone, map[string]any{"neighbors": rows}, nil
}

// showDatabase renders `show isis database` wrapped in `{"lsps": [...]}`.
// TLVs are decoded lazily only when `| depth N` (N >= 2) or `| recursive` is requested.
func (e *engine) showDatabase(pipes []sdk.PipeOperation) (string, any, error) {
	cmdOps := toCommandPipeOps(pipes)
	wantStatus, wantSummary, err := statusSummaryFlags(cmdShowDatabase, cmdOps)
	if err != nil {
		return rpc.StatusError, "", err
	}
	if err := validateISISDepthOps(pipes); err != nil {
		return rpc.StatusError, "", err
	}

	depthVal, recursive := command.PipeDepth(cmdOps)
	expandDetail := recursive || depthVal >= 2

	value, err := identityLimit(cmdShowDatabase, colLSPID, cmdOps)
	if err != nil {
		return rpc.StatusError, "", err
	}
	var ids []types.LSPID
	if value != "" {
		id, parseErr := types.ParseLSPID(value)
		if parseErr != nil {
			return rpc.StatusError, "", opererr.New("invalid IS-IS LSP ID in | limit lsp-id",
				"the dispatcher sent an invalid LSP ID", cmdShowDatabase+" | limit lsp-id "+exampleLSPID)
		}
		ids = append(ids, id)
	}
	var rows []any
	if expandDetail && !wantSummary {
		rows = e.databaseDetailSnapshot(ids...)
	} else {
		rows = e.databaseSnapshot(ids...)
	}

	l1Count, l2Count, ownCount, overloadCount, purgedCount := countLSPRows(rows)
	if wantStatus {
		return rpc.StatusDone, map[string]any{
			"lsps-total":      len(rows),
			keyLSPsL1:         l1Count,
			keyLSPsL2:         l2Count,
			"lsps-own":        ownCount,
			"lsps-overloaded": overloadCount,
			"lsps-purged":     purgedCount,
			"lsps":            rows,
		}, nil
	}
	if wantSummary {
		return rpc.StatusDone, map[string]any{
			"lsps-total":      len(rows),
			keyLSPsL1:         l1Count,
			keyLSPsL2:         l2Count,
			"lsps-own":        ownCount,
			"lsps-overloaded": overloadCount,
			"lsps-purged":     purgedCount,
		}, nil
	}
	return rpc.StatusDone, map[string]any{"lsps": rows}, nil
}

func validateISISDepthOps(pipes []sdk.PipeOperation) error {
	for _, op := range pipes {
		if !strings.EqualFold(op.Name, pipeOpDepth) {
			continue
		}
		if len(op.Args) != 1 {
			return opererr.New(
				"show isis database | depth requires a positive integer depth",
				"specify how many levels of detail to expand (use 2 to expand decoded TLVs)",
				"ze "+cmdShowDatabase+" | depth 2",
			)
		}
		n, err := strconv.Atoi(op.Args[0])
		if err != nil {
			return opererr.New(
				"invalid depth value for show isis database: "+op.Args[0],
				"depth must be a positive whole number such as 1 or 2",
				"ze "+cmdShowDatabase+" | depth 2",
			)
		}
		if n <= 0 {
			return opererr.New(
				"invalid depth value for show isis database: "+op.Args[0],
				"depth must be a positive whole number greater than zero",
				"ze "+cmdShowDatabase+" | depth 2",
			)
		}
	}
	return nil
}

func countLSPRows(rows []any) (l1Count, l2Count, ownCount, overloadCount, purgedCount int) {
	for _, raw := range rows {
		switch row := raw.(type) {
		case lspRow:
			if row.Level == tokenLevel1 {
				l1Count++
			}
			if row.Level == tokenLevel2 {
				l2Count++
			}
			if row.Own {
				ownCount++
			}
			if row.Overload {
				overloadCount++
			}
			if row.Purged {
				purgedCount++
			}
		case lspDetail:
			if row.Level == tokenLevel1 {
				l1Count++
			}
			if row.Level == tokenLevel2 {
				l2Count++
			}
			if row.Own {
				ownCount++
			}
			if row.Overload {
				overloadCount++
			}
			if row.Purged {
				purgedCount++
			}
		}
	}
	return l1Count, l2Count, ownCount, overloadCount, purgedCount
}

// showRoute renders `show isis route` wrapped in `{"routes": [...]}`.
// Bare invocation includes both IPv4 and IPv6 routes tagged with `family`;
// `| limit family ipv4` and `| limit family ipv6` narrow server-side, as does
// the one word the dispatcher rewrites into that pipe (`show isis route ipv6`).
func (e *engine) showRoute(pipes []sdk.PipeOperation) (string, any, error) {
	cmdOps := toCommandPipeOps(pipes)
	wantStatus, wantSummary, err := statusSummaryFlags(cmdShowRoute, cmdOps)
	if err != nil {
		return rpc.StatusError, "", err
	}
	allowV4, allowV6, err := parseISISRouteFamilyFilter(pipes)
	if err != nil {
		return rpc.StatusError, "", err
	}

	rows := make([]isisRouteRow, 0)
	v4Count := 0
	v6Count := 0
	l1Count := 0
	l2Count := 0
	if allowV4 {
		for _, r := range e.routeSnapshot() {
			v4Count++
			if r.Level == tokenLevel1 {
				l1Count++
			}
			if r.Level == tokenLevel2 {
				l2Count++
			}
			rows = append(rows, routeRowWithFamily(r, familyIPv4))
		}
	}
	if allowV6 {
		for _, r := range e.routeSnapshotV6() {
			v6Count++
			if r.Level == tokenLevel1 {
				l1Count++
			}
			if r.Level == tokenLevel2 {
				l2Count++
			}
			rows = append(rows, routeRowWithFamily(r, familyIPv6))
		}
	}

	if wantStatus {
		return rpc.StatusDone, map[string]any{
			"routes-total": len(rows),
			keyRoutesIPv4:  v4Count,
			keyRoutesIPv6:  v6Count,
			"routes-l1":    l1Count,
			"routes-l2":    l2Count,
			"routes":       rows,
		}, nil
	}
	if wantSummary {
		return rpc.StatusDone, map[string]any{
			"routes-total": len(rows),
			keyRoutesIPv4:  v4Count,
			keyRoutesIPv6:  v6Count,
			"routes-l1":    l1Count,
			"routes-l2":    l2Count,
		}, nil
	}
	return rpc.StatusDone, map[string]any{"routes": rows}, nil
}

func routeRowWithFamily(r spf.RouteSnapshotEntry, family string) isisRouteRow {
	return isisRouteRow{
		Prefix:         r.Prefix,
		Family:         family,
		Metric:         r.Metric,
		Level:          r.Level,
		UpDown:         r.UpDown,
		External:       r.External,
		ExternalMetric: r.ExternalMetric,
		InternalMetric: r.InternalMetric,
		NextHops:       r.NextHops,
	}
}

// parseISISRouteFamilyFilter converts the `| limit family` values into the
// families the answer keeps. The dispatcher has judged each value by the
// isis-route-family kind before the command runs (route_family_kind.go), so
// this only converts: a value the kind's table does not hold reached the
// handler unjudged, a Ze defect refused as such, never a second operator
// judgment of the value.
func parseISISRouteFamilyFilter(pipes []sdk.PipeOperation) (allowV4, allowV6 bool, err error) {
	allowV4 = true
	allowV6 = true
	for _, op := range pipes {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		if len(op.Args) != 2 {
			return false, false, opererr.New(
				"show isis route | limit requires <key> <value>",
				"valid limit key for show isis route is family (ipv4 or ipv6)",
				"ze "+cmdShowRoute+" | limit family ipv6",
			)
		}
		if !strings.EqualFold(op.Args[0], limitKeyFamily) {
			return false, false, opererr.New(
				"unknown | limit key for show isis route: "+op.Args[0],
				"valid limit key for show isis route is family (ipv4 or ipv6)",
				"ze "+cmdShowRoute+" | limit family ipv6",
			)
		}
		family, judged := routeFamilySpellings[strings.ToLower(strings.TrimSpace(op.Args[1]))]
		if !judged {
			return false, false, unjudgedRouteFamily(op.Args[1])
		}
		if family == familyIPv4 {
			allowV6 = false
		}
		if family == familyIPv6 {
			allowV4 = false
		}
	}
	return allowV4, allowV6, nil
}

// unjudgedRouteFamily refuses a `| limit family` value that reached the
// handler without the dispatcher's judgment by the isis-route-family kind.
func unjudgedRouteFamily(value string) *opererr.Error {
	return opererr.New(
		"internal error: show isis route | limit family "+strconv.Quote(value)+" was not judged before the command ran",
		"the dispatcher judges this value by the "+valueKindRouteFamily+" kind first; reaching the handler unjudged is a Ze defect",
		"ze "+cmdShowRoute+" | limit family ipv6",
	)
}

// showInterface renders `show isis interface` wrapped in `{"interfaces": [...]}`.
func (e *engine) showInterface(pipes []sdk.PipeOperation) (string, any, error) {
	cmdOps := toCommandPipeOps(pipes)
	wantStatus, wantSummary, err := statusSummaryFlags(cmdShowInterface, cmdOps)
	if err != nil {
		return rpc.StatusError, "", err
	}

	name, err := identityLimit(cmdShowInterface, colName, cmdOps)
	if err != nil {
		return rpc.StatusError, "", err
	}
	rows, err := selectInterface(e.interfaceSnapshot(), name)
	if err != nil {
		return rpc.StatusError, "", err
	}
	passiveCount := 0
	adjUp := 0
	for _, raw := range rows {
		row, ok := raw.(interfaceRow)
		if !ok {
			continue
		}
		if row.Passive {
			passiveCount++
		}
		adjUp += row.AdjacenciesUp
	}
	activeCount := len(rows) - passiveCount

	if wantStatus {
		return rpc.StatusDone, map[string]any{
			keyInterfacesTotal:   len(rows),
			keyInterfacesActive:  activeCount,
			"interfaces-passive": passiveCount,
			keyAdjacenciesUp:     adjUp,
			"interfaces":         rows,
		}, nil
	}
	if wantSummary {
		return rpc.StatusDone, map[string]any{
			keyInterfacesTotal:   len(rows),
			keyInterfacesActive:  activeCount,
			"interfaces-passive": passiveCount,
			keyAdjacenciesUp:     adjUp,
		}, nil
	}
	return rpc.StatusDone, map[string]any{"interfaces": rows}, nil
}

// showHostname renders `show isis hostname` wrapped in `{"hostnames": [...]}`.
func (e *engine) showHostname(pipes []sdk.PipeOperation) (string, any, error) {
	cmdOps := toCommandPipeOps(pipes)
	wantStatus, wantSummary, err := statusSummaryFlags(cmdShowHostname, cmdOps)
	if err != nil {
		return rpc.StatusError, "", err
	}

	rows := e.hostnameSnapshot()
	l1Count := 0
	l2Count := 0
	for _, raw := range rows {
		row, ok := raw.(hostnameRow)
		if !ok {
			continue
		}
		if row.Level == tokenLevel1 {
			l1Count++
		}
		if row.Level == tokenLevel2 {
			l2Count++
		}
	}

	if wantStatus {
		return rpc.StatusDone, map[string]any{
			"hostnames-total": len(rows),
			"hostnames-l1":    l1Count,
			"hostnames-l2":    l2Count,
			"hostnames":       rows,
		}, nil
	}
	if wantSummary {
		return rpc.StatusDone, map[string]any{
			"hostnames-total": len(rows),
			"hostnames-l1":    l1Count,
			"hostnames-l2":    l2Count,
		}, nil
	}
	return rpc.StatusDone, map[string]any{"hostnames": rows}, nil
}

// showSPFLog renders `show isis spf-log` wrapped in `{"entries": [...]}`.
func (e *engine) showSPFLog(pipes []sdk.PipeOperation) (string, any, error) {
	cmdOps := toCommandPipeOps(pipes)
	wantStatus, wantSummary, err := statusSummaryFlags(cmdShowSPFLog, cmdOps)
	if err != nil {
		return rpc.StatusError, "", err
	}

	rows := e.spfLogView()
	l1Count := 0
	l2Count := 0
	for _, raw := range rows {
		row, ok := raw.(spf.SPFLogEntry)
		if !ok {
			continue
		}
		if row.Level == tokenLevel1 {
			l1Count++
		}
		if row.Level == tokenLevel2 {
			l2Count++
		}
	}

	if wantStatus {
		return rpc.StatusDone, map[string]any{
			"runs-total": len(rows),
			"runs-l1":    l1Count,
			"runs-l2":    l2Count,
			"entries":    rows,
		}, nil
	}
	if wantSummary {
		return rpc.StatusDone, map[string]any{
			"runs-total": len(rows),
			"runs-l1":    l1Count,
			"runs-l2":    l2Count,
		}, nil
	}
	return rpc.StatusDone, map[string]any{"entries": rows}, nil
}
