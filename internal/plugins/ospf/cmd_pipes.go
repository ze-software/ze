// Design: docs/architecture/cli/output-and-pipes.md -- Stage 4 structured envelopes and pipes for OSPF
// Related: register.go -- wires commandDecls, pipeDecls, and executeOSPFCommand
// Related: cmd_show.go -- surviving command path constants and child boundaries
// Related: debug_wiring.go -- OSPFv3 multi-AF view dispatch

package ospf

import (
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	ospfneighbor "github.com/ze-software/ze/internal/plugins/ospf/neighbor"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	ospfStatusDone  = "done"
	ospfStatusError = "error"

	ospfPipeStatus    = "status"
	ospfPipeSummary   = "summary"
	ospfPipeLimit     = "limit"
	ospfPipeDepth     = "depth"
	ospfPipeRecursive = "recursive"

	ospfPipeArgNone  = "none"
	ospfPipeArgText  = "text"
	ospfPipeArgCount = "count"

	ospfLimitKeyType  = "type"
	ospfLimitKeyScope = "scope"

	ospfV3TypeExtended = "extended"

	ospfDescLimitAF    = "Narrow output to one running OSPFv3 address family"
	ospfDescDepth      = "Expand nested OSPF details up to depth N"
	ospfDescRecursive  = "Expand full OSPF details recursively"
	ospfV3ScopeList    = "link, area, as"
	ospfV3TypeListText = "router, network, inter-area-prefix, inter-area-router, as-external, nssa, link, intra-area-prefix, grace, extended"
)

// ospfStatusView is the `show ospf | status` health document.
type ospfStatusView struct {
	RouterID         string `json:"router-id"`
	ABR              bool   `json:"abr"`
	ASBR             bool   `json:"asbr"`
	AreaCount        int    `json:"area-count"`
	InterfaceCount   int    `json:"interface-count"`
	NeighborCount    int    `json:"neighbor-count"`
	FullNeighbors    int    `json:"full-neighbors"`
	StubRouterActive bool   `json:"stub-router-active"`
}

// ospfCompactSummaryView is the `show ospf | summary` overview document.
type ospfCompactSummaryView struct {
	RouterID       string `json:"router-id"`
	ABR            bool   `json:"abr"`
	ASBR           bool   `json:"asbr"`
	AreaCount      int    `json:"area-count"`
	InterfaceCount int    `json:"interface-count"`
	NeighborCount  int    `json:"neighbor-count"`
}

// ospfv3StatusView is the `show ospf ipv6 | status` health document.
type ospfv3StatusView struct {
	InstanceCount   int      `json:"instance-count"`
	AddressFamilies []string `json:"address-families"`
	TotalInterfaces int      `json:"total-interfaces"`
	TotalNeighbors  int      `json:"total-neighbors"`
}

// ospfv3CompactSummaryView is the `show ospf ipv6 | summary` overview document.
type ospfv3CompactSummaryView struct {
	InstanceCount   int `json:"instance-count"`
	TotalInterfaces int `json:"total-interfaces"`
	TotalNeighbors  int `json:"total-neighbors"`
}

// ospfInstancesEnvelope wraps `show ospf instance` rows in a named JSON object.
type ospfInstancesEnvelope struct {
	Instances []any `json:"instances"`
}

// ospfNeighborsEnvelope wraps `show ospf neighbor` and `show ospf ipv6 neighbor` rows.
type ospfNeighborsEnvelope struct {
	Neighbors []any `json:"neighbors"`
}

// ospfInterfacesEnvelope wraps `show ospf interface` and `show ospf ipv6 interface` rows.
type ospfInterfacesEnvelope struct {
	Interfaces []any `json:"interfaces"`
}

// ospfDatabaseEnvelope wraps `show ospf database` LSDB sections and optional opaque decodes.
type ospfDatabaseEnvelope struct {
	Areas            []ospflsdb.AreaSnapshot `json:"areas"`
	ASExternal       []ospflsdb.LSASnapshot  `json:"as-external"`
	ASOpaque         []ospflsdb.LSASnapshot  `json:"as-opaque,omitempty"`
	Links            []ospflsdb.LinkSnapshot `json:"links,omitempty"`
	TE               []teDecodedLSA          `json:"te,omitempty"`
	ExtendedPrefix   []extPrefixDecodedLSA   `json:"extended-prefix,omitempty"`
	ExtendedLink     []extLinkDecodedLSA     `json:"extended-link,omitempty"`
	ResolvedPrefixes []extResolvedRow        `json:"resolved-prefixes,omitempty"`
	OpaqueDetail     []opaqueDetailLSA       `json:"opaque-detail,omitempty"`
}

// ospfRoutesEnvelope wraps `show ospf route`, `show ospf route fast-reroute`, and
// `show ospf ipv6 route` rows.
type ospfRoutesEnvelope struct {
	Routes []any `json:"routes"`
}

// ospfVirtualLinksEnvelope wraps `show ospf virtual-links` rows.
type ospfVirtualLinksEnvelope struct {
	VirtualLinks []any `json:"virtual-links"`
}

// ospfBorderRoutersEnvelope wraps `show ospf border-routers` rows.
type ospfBorderRoutersEnvelope struct {
	BorderRouters []any `json:"border-routers"`
}

// ospfSPFEnvelope wraps `show ospf spf` and `show ospf ipv6 spf` run history and
// optional per-prefix explanations when expanded with `| depth 2` or `| recursive`.
type ospfSPFEnvelope struct {
	Runs    []any            `json:"runs"`
	Explain []spfExplainView `json:"explain,omitempty"`
}

// ospfLDPSyncEnvelope wraps `show ospf ldp-sync` interface rows.
type ospfLDPSyncEnvelope struct {
	Interfaces []any `json:"interfaces"`
}

// ospfv3InstancesSummaryEnvelope wraps `show ospf ipv6` AF instance summaries.
type ospfv3InstancesSummaryEnvelope struct {
	Instances []afInstanceView `json:"instances"`
}

// ospfv3InstanceListingEnvelope wraps `show ospf ipv6 instance` rows.
type ospfv3InstanceListingEnvelope struct {
	Instances []v3InstanceRow `json:"instances"`
}

// ospfv3GracefulRestartEnvelope wraps `show ospf ipv6 graceful-restart` per-AF rows.
type ospfv3GracefulRestartEnvelope struct {
	Instances []any `json:"instances"`
}

// ospfv3SegmentRoutingEnvelope wraps `show ospf ipv6 segment-routing` per-AF rows.
type ospfv3SegmentRoutingEnvelope struct {
	Instances []any `json:"instances"`
}

// ospfv3DatabaseEnvelope wraps `show ospf ipv6 database` per-AF LSDB documents.
type ospfv3DatabaseEnvelope struct {
	Databases []any `json:"databases"`
}

// ospfLimitFilter holds parsed `| limit <key> <value>` constraints for one OSPF command.
type ospfLimitFilter struct {
	addressFamily string
	lsaType       string
	scope         string
}

// ospfV3DatabaseTypeMap maps operator `| limit type <type>` tokens on
// `show ospf ipv6 database` to the v3TypeMatches filter spelling.
var ospfV3DatabaseTypeMap = map[string]string{
	dbTypeRouter:           dbTypeRouter,
	dbTypeNetwork:          dbTypeNetwork,
	"inter-area-prefix":    lsaNameSummaryNetwork,
	lsaNameSummaryNetwork:  lsaNameSummaryNetwork,
	dbTypeSummary:          lsaNameSummaryNetwork,
	"inter-area-router":    lsaNameSummaryASBR,
	lsaNameSummaryASBR:     lsaNameSummaryASBR,
	dbTypeASBRSummary:      lsaNameSummaryASBR,
	extRouteNameASExternal: extRouteNameASExternal,
	dbTypeExternal:         extRouteNameASExternal,
	lsaNameNSSA:            lsaNameNSSA,
	dbTypeNSSAExternal:     lsaNameNSSA,
	extRegistryLink:        "link",
	lsaNameIntraAreaPrefix: lsaNameIntraAreaPrefix,
	lsaNameGrace:           lsaNameGrace,
	ospfV3TypeExtended:     ospfV3TypeExtended,
}

// pipeDecls declares every plugin-owned pipe operation for OSPF commands.
// Both registry.Registration (registerOSPF) and sdk.Registration (runOSPFEngine) call
// this single helper so Stage 1 and the compiled registry stay identical.
// Total entries: 30 (within Stage 1's maxPipes = 32 bound).
func pipeDecls() []rpc.PipeDecl {
	return []rpc.PipeDecl{
		// show ospf (2).
		{Command: cmdShowProcess, Name: ospfPipeStatus, Description: "Show OSPFv2 health, role, and neighbor rollups", Argument: ospfPipeArgNone},
		{Command: cmdShowProcess, Name: ospfPipeSummary, Description: "Show compact OSPFv2 process summary counts", Argument: ospfPipeArgNone},
		// show ospf neighbor (2).
		{Command: cmdShowNeighbor, Name: ospfPipeDepth, Description: ospfDescDepth, Argument: ospfPipeArgCount},
		{Command: cmdShowNeighbor, Name: ospfPipeRecursive, Description: ospfDescRecursive, Argument: ospfPipeArgNone},
		// show ospf interface (2).
		{Command: cmdShowInterface, Name: ospfPipeDepth, Description: ospfDescDepth, Argument: ospfPipeArgCount},
		{Command: cmdShowInterface, Name: ospfPipeRecursive, Description: ospfDescRecursive, Argument: ospfPipeArgNone},
		// show ospf spf (2).
		{Command: cmdShowSPF, Name: ospfPipeDepth, Description: ospfDescDepth, Argument: ospfPipeArgCount},
		{Command: cmdShowSPF, Name: ospfPipeRecursive, Description: ospfDescRecursive, Argument: ospfPipeArgNone},
		// show ospf database (3).
		{Command: cmdShowDatabase, Name: ospfPipeLimit, Description: "Narrow OSPFv2 LSAs by LSA type", Argument: ospfPipeArgText, Keys: []string{ospfLimitKeyType}},
		{Command: cmdShowDatabase, Name: ospfPipeDepth, Description: ospfDescDepth, Argument: ospfPipeArgCount},
		{Command: cmdShowDatabase, Name: ospfPipeRecursive, Description: ospfDescRecursive, Argument: ospfPipeArgNone},
		// show ospf database router-information (1).
		{Command: cmdShowDatabaseRI, Name: ospfPipeLimit, Description: ospfDescLimitAF, Argument: ospfPipeArgText, Keys: []string{keywordAddressFamily}},
		// show ospf ipv6 (2).
		{Command: cmdShowIPv6, Name: ospfPipeStatus, Description: "Show OSPFv3 running address families and neighbor totals", Argument: ospfPipeArgNone},
		{Command: cmdShowIPv6, Name: ospfPipeSummary, Description: "Show compact OSPFv3 instance and neighbor counts", Argument: ospfPipeArgNone},
		// show ospf ipv6 interface (3).
		{Command: cmdShowIPv6Interface, Name: ospfPipeLimit, Description: ospfDescLimitAF, Argument: ospfPipeArgText, Keys: []string{keywordAddressFamily}},
		{Command: cmdShowIPv6Interface, Name: ospfPipeDepth, Description: ospfDescDepth, Argument: ospfPipeArgCount},
		{Command: cmdShowIPv6Interface, Name: ospfPipeRecursive, Description: ospfDescRecursive, Argument: ospfPipeArgNone},
		// show ospf ipv6 neighbor (3).
		{Command: cmdShowIPv6Neighbor, Name: ospfPipeLimit, Description: ospfDescLimitAF, Argument: ospfPipeArgText, Keys: []string{keywordAddressFamily}},
		{Command: cmdShowIPv6Neighbor, Name: ospfPipeDepth, Description: ospfDescDepth, Argument: ospfPipeArgCount},
		{Command: cmdShowIPv6Neighbor, Name: ospfPipeRecursive, Description: ospfDescRecursive, Argument: ospfPipeArgNone},
		// show ospf ipv6 spf (3).
		{Command: cmdShowIPv6SPF, Name: ospfPipeLimit, Description: ospfDescLimitAF, Argument: ospfPipeArgText, Keys: []string{keywordAddressFamily}},
		{Command: cmdShowIPv6SPF, Name: ospfPipeDepth, Description: ospfDescDepth, Argument: ospfPipeArgCount},
		{Command: cmdShowIPv6SPF, Name: ospfPipeRecursive, Description: ospfDescRecursive, Argument: ospfPipeArgNone},
		// show ospf ipv6 database (3).
		{Command: cmdShowIPv6Database, Name: ospfPipeLimit, Description: "Narrow OSPFv3 LSAs by address-family, type, or scope", Argument: ospfPipeArgText, Keys: []string{keywordAddressFamily, ospfLimitKeyType, ospfLimitKeyScope}},
		{Command: cmdShowIPv6Database, Name: ospfPipeDepth, Description: ospfDescDepth, Argument: ospfPipeArgCount},
		{Command: cmdShowIPv6Database, Name: ospfPipeRecursive, Description: ospfDescRecursive, Argument: ospfPipeArgNone},
		// show ospf ipv6 database router-information (1).
		{Command: cmdShowIPv6DatabaseRI, Name: ospfPipeLimit, Description: ospfDescLimitAF, Argument: ospfPipeArgText, Keys: []string{keywordAddressFamily}},
		// show ospf ipv6 graceful-restart (1).
		{Command: cmdShowIPv6GracefulRestart, Name: ospfPipeLimit, Description: ospfDescLimitAF, Argument: ospfPipeArgText, Keys: []string{keywordAddressFamily}},
		// show ospf ipv6 segment-routing (1).
		{Command: cmdShowIPv6SegmentRouting, Name: ospfPipeLimit, Description: ospfDescLimitAF, Argument: ospfPipeArgText, Keys: []string{keywordAddressFamily}},
		// show ospf ipv6 route (1).
		{Command: cmdShowIPv6Route, Name: ospfPipeLimit, Description: ospfDescLimitAF, Argument: ospfPipeArgText, Keys: []string{keywordAddressFamily}},
	}
}

// executeOSPFCommand executes one OSPF plugin command with its parsed Stage 3/4 pipes.
func executeOSPFCommand(e *engine, inst *instanceManager, v6 *v6EngineSet, cmd string, cmdArgs []string, pipes []sdk.PipeOperation) (string, any, error) {
	if e == nil {
		return ospfStatusError, "", opererr.New("OSPF engine not started",
			"The OSPF plugin has not completed startup configuration yet.",
			"ze show status")
	}
	if strings.HasPrefix(cmd, "show ") && len(cmdArgs) > 0 {
		return ospfStatusError, "", refuseRetiredOSPFArgs(cmd, cmdArgs)
	}
	switch cmd {
	case cmdShowProcess:
		return executeShowOSPFProcess(e, pipes)
	case cmdShowIPv6:
		return executeShowOSPFIPv6(v6, pipes)
	case cmdShowInstance:
		return ospfStatusDone, ospfInstancesEnvelope{Instances: nonNilAnySlice(inst.instanceSnapshot())}, nil
	case cmdShowNeighbor:
		if ospfPipeDetailRequested(pipes) {
			return ospfStatusDone, ospfNeighborsEnvelope{Neighbors: nonNilAnySlice(e.neighborDetailSnapshot())}, nil
		}
		return ospfStatusDone, ospfNeighborsEnvelope{Neighbors: nonNilAnySlice(e.neighborSnapshot())}, nil
	case cmdShowInterface:
		if ospfPipeDetailRequested(pipes) {
			return ospfStatusDone, ospfInterfacesEnvelope{Interfaces: nonNilAnySlice(e.interfaceDetailSnapshot())}, nil
		}
		return ospfStatusDone, ospfInterfacesEnvelope{Interfaces: nonNilAnySlice(e.interfaceSnapshot())}, nil
	case cmdShowDatabase:
		return executeShowOSPFDatabase(e, pipes)
	case cmdShowDatabaseRI:
		return executeShowOSPFDatabaseRI(e, v6, cmd, pipes)
	case cmdShowTEDatabase:
		return ospfStatusDone, e.teDatabaseViewSnapshot(), nil
	case cmdShowRoute:
		return ospfStatusDone, ospfRoutesEnvelope{Routes: nonNilAnySlice(e.routeSnapshot())}, nil
	case cmdShowRouteFastReroute:
		return ospfStatusDone, ospfRoutesEnvelope{Routes: nonNilAnySlice(e.fastRerouteSnapshot())}, nil
	case cmdShowVirtualLinks:
		return ospfStatusDone, ospfVirtualLinksEnvelope{VirtualLinks: nonNilAnySlice(e.virtualLinkSnapshot())}, nil
	case cmdShowBorderRouters:
		return ospfStatusDone, ospfBorderRoutersEnvelope{BorderRouters: nonNilAnySlice(e.borderRouterSnapshot())}, nil
	case cmdShowSPF:
		return executeShowOSPFSPF(e, pipes)
	case cmdShowLDPSync:
		return ospfStatusDone, ospfLDPSyncEnvelope{Interfaces: nonNilAnySlice(e.ldpSyncSnapshot())}, nil
	case cmdShowGracefulRestart:
		return ospfStatusDone, e.grSnapshot(), nil
	case cmdShowSegmentRouting:
		return ospfStatusDone, e.srSnapshot(interfaceFamilyIPv4), nil
	case cmdShowIPv6DatabaseRI:
		return executeShowOSPFV3DatabaseRI(v6, cmd, pipes)
	case cmdShowIPv6Instance:
		rows := v6.instanceListing()
		if rows == nil {
			rows = []v3InstanceRow{}
		}
		return ospfStatusDone, ospfv3InstanceListingEnvelope{Instances: rows}, nil
	case cmdClearProcess:
		return ospfStatusDone, clearResult{Action: cmdClearProcess, Cleared: e.clearProcess()}, nil
	case cmdClearNeighbor:
		return ospfStatusDone, clearResult{Action: cmdClearNeighbor, Cleared: e.clearNeighbors()}, nil
	case cmdClearCounters:
		e.clearCounters()
		return ospfStatusDone, clearResult{Action: cmdClearCounters, Cleared: 0}, nil
	case cmdGRPrepare:
		return ospfStatusDone, e.grPrepare(), nil
	case cmdDebugInjectEnable:
		setDebugInjectEnabled(true)
		return ospfStatusDone, debugEnableResult{Action: "enable", Enabled: true}, nil
	case cmdDebugInjectDisable:
		setDebugInjectEnabled(false)
		return ospfStatusDone, debugEnableResult{Action: "disable", Enabled: false}, nil
	case cmdDebugInjectOpaque:
		res, err := e.debugInjectOpaque(cmdArgs)
		if err != nil {
			return ospfStatusError, "", err
		}
		return ospfStatusDone, res, nil
	case cmdDebugInjectLSA:
		res, err := v6.debugInjectIntoAF(cmdArgs)
		if err != nil {
			return ospfStatusError, "", err
		}
		return ospfStatusDone, res, nil
	default:
		if view, ok := v3Views[cmd]; ok {
			answer, err := view(v6, e, cmd, pipes)
			if err != nil {
				return ospfStatusError, "", err
			}
			return ospfStatusDone, answer, nil
		}
		return ospfStatusError, "", refuseUnknownOSPFCommand(cmd)
	}
}

func executeShowOSPFProcess(e *engine, pipes []sdk.PipeOperation) (string, any, error) {
	wantStatus := ospfHasPipeOp(pipes, ospfPipeStatus)
	wantSummary := ospfHasPipeOp(pipes, ospfPipeSummary)
	if wantStatus && wantSummary {
		return ospfStatusError, "", opererr.New(
			"cannot combine | status and | summary on show ospf",
			"status and summary are mutually exclusive views",
			"show ospf | status",
		)
	}
	proc := e.processSummary()
	if wantStatus {
		ifaces := e.interfaceSnapshot()
		nbrs := e.neighborSnapshot()
		full := countFullNeighbors(nbrs)
		return ospfStatusDone, ospfStatusView{
			RouterID:         proc.RouterID,
			ABR:              proc.ABR,
			ASBR:             proc.ASBR,
			AreaCount:        proc.AreaCount,
			InterfaceCount:   len(ifaces),
			NeighborCount:    len(nbrs),
			FullNeighbors:    full,
			StubRouterActive: proc.StubRouter.Active,
		}, nil
	}
	if wantSummary {
		return ospfStatusDone, ospfCompactSummaryView{
			RouterID:       proc.RouterID,
			ABR:            proc.ABR,
			ASBR:           proc.ASBR,
			AreaCount:      proc.AreaCount,
			InterfaceCount: len(e.interfaceSnapshot()),
			NeighborCount:  len(e.neighborSnapshot()),
		}, nil
	}
	return ospfStatusDone, proc, nil
}

func executeShowOSPFIPv6(v6 *v6EngineSet, pipes []sdk.PipeOperation) (string, any, error) {
	wantStatus := ospfHasPipeOp(pipes, ospfPipeStatus)
	wantSummary := ospfHasPipeOp(pipes, ospfPipeSummary)
	if wantStatus && wantSummary {
		return ospfStatusError, "", opererr.New(
			"cannot combine | status and | summary on show ospf ipv6",
			"status and summary are mutually exclusive views",
			"show ospf ipv6 | status",
		)
	}
	instances := v6.afSummary()
	if instances == nil {
		instances = []afInstanceView{}
	}
	if wantStatus {
		families := make([]string, 0, len(instances))
		totalIfaces := 0
		totalNbrs := 0
		for _, inst := range instances {
			families = append(families, inst.AddressFamily)
			totalIfaces += inst.Interfaces
			totalNbrs += inst.Neighbors
		}
		return ospfStatusDone, ospfv3StatusView{
			InstanceCount:   len(instances),
			AddressFamilies: families,
			TotalInterfaces: totalIfaces,
			TotalNeighbors:  totalNbrs,
		}, nil
	}
	if wantSummary {
		totalIfaces := 0
		totalNbrs := 0
		for _, inst := range instances {
			totalIfaces += inst.Interfaces
			totalNbrs += inst.Neighbors
		}
		return ospfStatusDone, ospfv3CompactSummaryView{
			InstanceCount:   len(instances),
			TotalInterfaces: totalIfaces,
			TotalNeighbors:  totalNbrs,
		}, nil
	}
	return ospfStatusDone, ospfv3InstancesSummaryEnvelope{Instances: instances}, nil
}

func executeShowOSPFDatabase(e *engine, pipes []sdk.PipeOperation) (string, any, error) {
	typeToken, err := parseOSPFV2DatabaseLimit(pipes)
	if err != nil {
		return ospfStatusError, "", err
	}
	detail := ospfPipeDetailRequested(pipes)
	var snap ospflsdb.Snapshot
	if typeToken == "" {
		if e.lsdb != nil {
			snap = e.lsdb.Snapshot()
		}
	} else {
		lsType, ok := ospfDatabaseTypeMap[typeToken]
		if !ok {
			return ospfStatusError, "", opererr.New(
				"unknown LSA type "+strconv.Quote(typeToken)+" in | limit type",
				"valid OSPFv2 LSA types are: "+ospfDatabaseTypeList,
				"show ospf database | limit type router",
			)
		}
		snap = e.databaseFilteredSnapshot(lsType)
	}
	env := newOSPFDatabaseEnvelope(snap)
	switch typeToken {
	case dbTypeOpaqueArea:
		populateOpaqueScopeDecodes(e, &env, OpaqueScopeArea, detail)
	case dbTypeOpaqueAS:
		populateOpaqueScopeDecodes(e, &env, OpaqueScopeAS, detail)
	case dbTypeOpaqueLink:
		if detail {
			env.OpaqueDetail = e.opaqueDetailRows(OpaqueScopeLink)
		}
	case "":
		if detail {
			var all []opaqueDetailLSA
			for _, scope := range []OpaqueScope{OpaqueScopeLink, OpaqueScopeArea, OpaqueScopeAS} {
				all = append(all, e.opaqueDetailRows(scope)...)
			}
			env.OpaqueDetail = all
		}
	}
	return ospfStatusDone, env, nil
}

func populateOpaqueScopeDecodes(e *engine, env *ospfDatabaseEnvelope, scope OpaqueScope, detail bool) {
	if decoded := e.teOpaqueAreaDecode(scope); len(decoded) > 0 {
		env.TE = decoded
	}
	ext := e.extOpaqueDecode(scope)
	if len(ext.ExtendedPrefix) > 0 {
		env.ExtendedPrefix = ext.ExtendedPrefix
	}
	if len(ext.ExtendedLink) > 0 {
		env.ExtendedLink = ext.ExtendedLink
	}
	if len(ext.ResolvedPrefixes) > 0 {
		env.ResolvedPrefixes = ext.ResolvedPrefixes
	}
	if detail {
		env.OpaqueDetail = e.opaqueDetailRows(scope)
	}
}

func newOSPFDatabaseEnvelope(snap ospflsdb.Snapshot) ospfDatabaseEnvelope {
	areas := snap.Areas
	if areas == nil {
		areas = []ospflsdb.AreaSnapshot{}
	}
	asExt := snap.ASExternal
	if asExt == nil {
		asExt = []ospflsdb.LSASnapshot{}
	}
	return ospfDatabaseEnvelope{
		Areas:      areas,
		ASExternal: asExt,
		ASOpaque:   snap.ASOpaque,
		Links:      snap.Links,
	}
}

func executeShowOSPFDatabaseRI(e *engine, v6 *v6EngineSet, cmd string, pipes []sdk.PipeOperation) (string, any, error) {
	view, err := routerInformationView(v6, e, cmd, pipes)
	if err != nil {
		return ospfStatusError, "", err
	}
	return ospfStatusDone, view, nil
}

func executeShowOSPFV3DatabaseRI(v6 *v6EngineSet, cmd string, pipes []sdk.PipeOperation) (string, any, error) {
	view, err := v3RouterInformationView(v6, nil, cmd, pipes)
	if err != nil {
		return ospfStatusError, "", err
	}
	return ospfStatusDone, view, nil
}

func executeShowOSPFSPF(e *engine, pipes []sdk.PipeOperation) (string, any, error) {
	env := ospfSPFEnvelope{Runs: nonNilAnySlice(e.spfSnapshot())}
	if ospfPipeDetailRequested(pipes) {
		env.Explain = e.spfExplainViews()
	}
	return ospfStatusDone, env, nil
}

func selectV6InstancesForFilter(v6 *v6EngineSet, cmd, afName string) ([]afInstance, error) {
	if afName == "" {
		return v6.selectInstances(cmd, nil)
	}
	return v6.selectInstances(cmd, []string{keywordAddressFamily, afName})
}

func parseOSPFV2DatabaseLimit(pipes []sdk.PipeOperation) (string, error) {
	lsaType := ""
	for _, op := range pipes {
		if !strings.EqualFold(op.Name, ospfPipeLimit) {
			continue
		}
		if len(op.Args) != 2 {
			return "", opererr.New(
				"show ospf database | limit requires <key> <value>",
				"valid limit key for show ospf database is type ("+ospfDatabaseTypeList+")",
				"show ospf database | limit type router",
			)
		}
		key := strings.ToLower(op.Args[0])
		if key != ospfLimitKeyType {
			return "", opererr.New(
				"unknown | limit key "+strconv.Quote(op.Args[0])+" for show ospf database",
				"valid limit key for show ospf database is type",
				"show ospf database | limit type router",
			)
		}
		val := strings.ToLower(op.Args[1])
		if _, ok := ospfDatabaseTypeMap[val]; !ok {
			return "", opererr.New(
				"unknown LSA type "+strconv.Quote(op.Args[1])+" in | limit type",
				"valid OSPFv2 LSA types are: "+ospfDatabaseTypeList,
				"show ospf database | limit type router",
			)
		}
		lsaType = val
	}
	return lsaType, nil
}

func parseOSPFV3SimpleLimit(cmd string, pipes []sdk.PipeOperation) (ospfLimitFilter, error) {
	var filter ospfLimitFilter
	for _, op := range pipes {
		if !strings.EqualFold(op.Name, ospfPipeLimit) {
			continue
		}
		if len(op.Args) != 2 {
			return ospfLimitFilter{}, opererr.New(
				cmd+" | limit requires <key> <value>",
				"valid limit key is "+keywordAddressFamily+" ("+afNameList(afRangeOrder)+")",
				cmd+" | limit address-family ipv6-unicast",
			)
		}
		key := strings.ToLower(op.Args[0])
		if key != keywordAddressFamily {
			return ospfLimitFilter{}, opererr.New(
				"unknown | limit key "+strconv.Quote(op.Args[0])+" for "+cmd,
				"valid limit key is "+keywordAddressFamily,
				cmd+" | limit address-family ipv6-unicast",
			)
		}
		filter.addressFamily = strings.ToLower(op.Args[1])
	}
	return filter, nil
}

func parseOSPFV3DatabaseLimits(cmd string, pipes []sdk.PipeOperation) (ospfLimitFilter, error) {
	var filter ospfLimitFilter
	for _, op := range pipes {
		if !strings.EqualFold(op.Name, ospfPipeLimit) {
			continue
		}
		if len(op.Args) != 2 {
			return ospfLimitFilter{}, opererr.New(
				cmd+" | limit requires <key> <value>",
				"valid limit keys for "+cmd+" are address-family, type, and scope",
				cmd+" | limit scope area",
			)
		}
		key := strings.ToLower(op.Args[0])
		val := strings.ToLower(op.Args[1])
		switch key {
		case keywordAddressFamily:
			filter.addressFamily = val
		case ospfLimitKeyType:
			mapped, ok := ospfV3DatabaseTypeMap[val]
			if !ok {
				return ospfLimitFilter{}, opererr.New(
					"unknown OSPFv3 LSA type "+strconv.Quote(op.Args[1])+" in | limit type",
					"valid OSPFv3 LSA types are: "+ospfV3TypeListText,
					cmd+" | limit type router",
				)
			}
			filter.lsaType = mapped
		case ospfLimitKeyScope:
			if _, err := v3ScopeSelector(val); err != nil {
				return ospfLimitFilter{}, opererr.New(
					"unknown OSPFv3 flooding scope "+strconv.Quote(op.Args[1])+" in | limit scope",
					"valid OSPFv3 flooding scopes are: "+ospfV3ScopeList,
					cmd+" | limit scope area",
				)
			}
			filter.scope = val
		default:
			return ospfLimitFilter{}, opererr.New(
				"unknown | limit key "+strconv.Quote(op.Args[0])+" for "+cmd,
				"valid limit keys for "+cmd+" are address-family, type, and scope",
				cmd+" | limit scope area",
			)
		}
	}
	return filter, nil
}

func ospfHasPipeOp(pipes []sdk.PipeOperation, name string) bool {
	for _, op := range pipes {
		if strings.EqualFold(op.Name, name) {
			return true
		}
	}
	return false
}

func ospfPipeDetailRequested(pipes []sdk.PipeOperation) bool {
	for _, op := range pipes {
		if strings.EqualFold(op.Name, ospfPipeRecursive) {
			return true
		}
		if strings.EqualFold(op.Name, ospfPipeDepth) && len(op.Args) == 1 {
			if n, err := strconv.Atoi(op.Args[0]); err == nil && n >= 2 {
				return true
			}
		}
	}
	return false
}

func nonNilAnySlice(in []any) []any {
	if in == nil {
		return []any{}
	}
	return in
}

func countFullNeighbors(rows []any) int {
	full := 0
	for _, row := range rows {
		snap, ok := row.(ospfneighbor.Snapshot)
		if !ok {
			continue
		}
		if strings.EqualFold(snap.State, "full") {
			full++
		}
	}
	return full
}

// refuseRetiredOSPFArgs builds an actionable operator error when a caller supplies
// positional tokens (retired subcommands or removed address-family path leaves) to a
// surviving OSPF show command.
func refuseRetiredOSPFArgs(cmd string, args []string) *opererr.Error {
	first := strings.ToLower(args[0])
	if first == keywordAddressFamily {
		fix := cmd + " | limit address-family ipv6-unicast"
		if len(args) > 1 && args[1] != "" {
			fix = cmd + " | limit address-family " + args[1]
		}
		return opererr.New(
			cmd+" no longer accepts the address-family path keyword",
			"OSPFv3 address-family narrowing moved onto the | limit address-family <af> pipe",
			fix,
		)
	}
	if first == "detail" {
		return opererr.New(
			strconv.Quote(cmd+" detail")+" is retired",
			"detail expansion moved onto | depth 2 and | recursive",
			cmd+" | recursive",
		)
	}
	switch cmd {
	case cmdShowDatabase:
		if _, isType := ospfDatabaseTypeMap[first]; isType {
			fix := cmdShowDatabase + " | limit type " + first
			if len(args) > 1 && strings.EqualFold(args[1], "detail") {
				fix += " | recursive"
			}
			return opererr.New(
				strconv.Quote(cmd+" "+strings.Join(args, " "))+" is retired",
				"OSPFv2 LSA-type views moved onto | limit type <type> (compose with | recursive for opaque detail)",
				fix,
			)
		}
	case cmdShowIPv6Database:
		switch first {
		case ospfLimitKeyScope:
			val := scopeAreaName
			if len(args) > 1 && args[1] != "" {
				val = strings.ToLower(args[1])
			}
			return opererr.New(
				strconv.Quote(cmd+" scope "+val)+" is retired",
				"OSPFv3 flooding-scope views moved onto | limit scope <link|area|as>",
				cmdShowIPv6Database+" | limit scope "+val,
			)
		case ospfV3TypeExtended:
			return opererr.New(
				strconv.Quote(cmd+" extended")+" is retired",
				"OSPFv3 extended LSAs moved onto | limit type extended",
				cmdShowIPv6Database+" | limit type extended",
			)
		case dbTypeRouter:
			return opererr.New(
				strconv.Quote(cmd+" "+strings.Join(args, " "))+" is retired",
				"OSPFv3 Router-LSA views moved onto | limit type router",
				cmdShowIPv6Database+" | limit type router | recursive",
			)
		case "segment-routing":
			return opererr.New(
				strconv.Quote(cmd+" segment-routing")+" is retired",
				"use the canonical show ospf ipv6 segment-routing command instead of the duplicate database view",
				cmdShowIPv6SegmentRouting,
			)
		}
	}
	var problem textbuf.Buffer
	problem.Str(cmd).Str(" does not accept positional arguments ").Quoted(strings.Join(args, " "))
	return opererr.New(
		problem.String(),
		"use pipe operators (| limit, | status, | summary, | depth, | recursive) after the command",
		cmd,
	)
}

func refuseUnknownOSPFCommand(cmd string) *opererr.Error {
	return opererr.New(
		"unknown OSPF command: "+cmd,
		"the command is not a registered OSPF command (retired detail, LSA-type, scope, and duplicate subcommands moved onto pipes)",
		cmdShowProcess,
	)
}
