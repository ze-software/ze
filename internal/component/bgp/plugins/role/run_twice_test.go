// Design: docs/architecture/meta/role.md -- the state of one run of the plugin
// Related: run.go -- roleRun, the state two runs must not share
// Related: ../../../../test/pluginengine/pluginengine.go -- the engine side of each connection

package role

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// The callbacks the engine sends a running plugin (ze-plugin-callback.yang);
// the SDK keeps its own copies unexported.
const (
	twiceConfigVerify    = "ze-plugin-callback:config-verify"
	twiceConfigApply     = "ze-plugin-callback:config-apply"
	twiceConfigCommitted = "ze-plugin-callback:config-committed"
	twiceValidateOpen    = "ze-plugin-callback:validate-open"
	twiceFilterUpdate    = "ze-plugin-callback:filter-update"

	twiceExitWait = 5 * time.Second
)

// roleCopy is one run of the real plugin, started through RunRolePlugin on a
// connection of its own.
type roleCopy struct {
	t      *testing.T
	name   string
	engine *pluginengine.Engine
	exited chan int
}

// startRoleCopy starts one run and returns once it passed the five startup
// stages.
func startRoleCopy(t *testing.T, transport pluginengine.Transport, name string) *roleCopy {
	t.Helper()
	c := &roleCopy{t: t, name: name, exited: make(chan int, 1)}
	c.engine = pluginengine.Start(t, transport, func(conn net.Conn) int {
		code := RunRolePlugin(conn)
		c.exited <- code
		return code
	})
	return c
}

// call sends one callback on this run's connection and decodes the answer into
// out, which is nil for a callback that answers nothing.
func (c *roleCopy) call(method string, params, out any) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), twiceExitWait)
	defer cancel()
	raw, err := c.engine.Callback(ctx, method, params)
	require.NoError(c.t, err, "%s: %s", c.name, method)
	if out == nil {
		return
	}
	require.NoError(c.t, json.Unmarshal(raw, out), "%s: %s", c.name, method)
}

// commit runs verify, apply and committed for a config whose peer edge
// (192.0.2.2, AS 65002) has the local role, and returns the Role capability
// payload the verify answer declares for that peer.
func (c *roleCopy) commit(role string) string {
	c.t.Helper()
	bgp := `{"bgp":{"peer":{"edge":{"connection":{"remote":{"ip":"192.0.2.2"}},` +
		`"session":{"asn":{"remote":"65002"}},"role":{"import":"` + role + `"}}}}}`
	var verified rpc.ConfigVerifyOutput
	c.call(twiceConfigVerify, &rpc.ConfigVerifyInput{
		Sections: []rpc.ConfigSection{{Root: configRootBGP, Data: bgp}},
	}, &verified)
	require.Empty(c.t, verified.Error, "%s: verify", c.name)
	require.NotNil(c.t, verified.Capabilities, "%s: the verify answer declares the capabilities", c.name)
	require.Len(c.t, verified.Capabilities.Capabilities, 1, c.name)

	var applied rpc.ConfigApplyOutput
	c.call(twiceConfigApply, &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRootBGP, Changed: bgp}},
	}, &applied)
	require.Empty(c.t, applied.Error, "%s: apply", c.name)
	c.call(twiceConfigCommitted, map[string]string{"transaction-id": "1"}, nil)
	return verified.Capabilities.Capabilities[0].Payload
}

// open sends edge's OPEN with the wire value of its Role capability.
func (c *roleCopy) open(value uint8, provisional bool) rpc.ValidateOpenOutput {
	c.t.Helper()
	input := openWithRole("edge", value)
	input.Provisional = provisional
	input.Generation = 1
	var out rpc.ValidateOpenOutput
	c.call(twiceValidateOpen, input, &out)
	return out
}

// filter sends one route to one filter of the run.
func (c *roleCopy) filter(route *rpc.FilterUpdateInput) *rpc.FilterUpdateOutput {
	c.t.Helper()
	var out rpc.FilterUpdateBatchOutput
	c.call(twiceFilterUpdate, &rpc.FilterUpdateBatchInput{Routes: []rpc.FilterUpdateInput{*route}}, &out)
	require.Len(c.t, out.Verdicts, 1, c.name)
	require.Empty(c.t, out.Verdicts[0].Error, c.name)
	return &out.Verdicts[0]
}

// markedRoute sends the otc-ingress filter a route from edge that carries an
// OTC Attribute.
func (c *roleCopy) markedRoute() *rpc.FilterUpdateOutput {
	c.t.Helper()
	return c.filter(&rpc.FilterUpdateInput{
		Filter: otcIngressFilterName, Direction: "import", Peer: "192.0.2.2", PeerAS: 65002,
		Fields: json.RawMessage(`{"peer-name":"edge","peer-address":"192.0.2.2","peer-as":65002}`),
		Raw:    buildTestPayload(buildTestAttrs(65099), []byte{24, 10, 2, 2}),
	})
}

// pathThroughEdge sends the upstream-asn filter a route from AS 65050 whose
// path holds edge's AS.
func (c *roleCopy) pathThroughEdge() rpc.FilterAction {
	c.t.Helper()
	return c.filter(&rpc.FilterUpdateInput{
		Filter: upstreamFilterName, Direction: "import", Peer: "192.0.2.50", PeerAS: 65050,
		Fields: json.RawMessage(`{"as-path":[65050,65002]}`),
	}).Action
}

// findings is the codes the run's runtime doctor check answers.
func (c *roleCopy) findings() []string {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), twiceExitWait)
	defer cancel()
	diagnostics, err := c.engine.DoctorCheck(ctx, roleRuntimeDoctorName)
	require.NoError(c.t, err, c.name)
	codes := make([]string, 0, len(diagnostics))
	for _, finding := range diagnostics {
		codes = append(codes, finding.Code)
	}
	return codes
}

// reports counts the issues the run reported to its engine.
func (c *roleCopy) reports() int {
	count := 0
	for _, call := range c.engine.RPCs() {
		if call.Method == rpc.MethodReportIssue {
			count++
		}
	}
	return count
}

// deliverUnreadableEvent makes the run report one internal defect.
func (c *roleCopy) deliverUnreadableEvent() {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), twiceExitWait)
	defer cancel()
	require.NoError(c.t, c.engine.Deliver(ctx, "{"), c.name)
}

// end removes the run the way a reload does and waits for RunRolePlugin to
// return.
func (c *roleCopy) end() {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), twiceExitWait)
	defer cancel()
	require.NoError(c.t, c.engine.Bye(ctx, "removed"), c.name)
	select {
	case code := <-c.exited:
		require.Zero(c.t, code, "%s: exit code", c.name)
	case <-ctx.Done():
		c.t.Fatalf("%s: the run did not return after the bye", c.name)
	}
}

// srcRole is the src-role metadata a filter answer sets, or "".
func srcRole(t *testing.T, out *rpc.FilterUpdateOutput) string {
	t.Helper()
	for _, set := range out.Sets {
		if set.Field != fieldSrcRole.String() {
			continue
		}
		var role string
		require.NoError(t, json.Unmarshal(set.Value, &role))
		return role
	}
	return ""
}

// TestRoleRunsTwiceInOneProcess runs the real plugin twice in one process, on
// two connections. Both configure the peer edge at 192.0.2.2: it is a Customer
// in the first run (local role provider) and a Provider in the second (local
// role customer).
//
// VALIDATES: AC-29 and assumption A-1 (spec-vrf-4e-1-plugin-by-instance): the
// capability, the check of an OPEN, both filters, the doctor check, a commit
// and a report each use the run whose connection they arrived on, and the end
// of one run leaves the other as it was.
// PREVENTS: a second copy of bgp-role replacing the roles of the first, so
// that a leaked route of one network instance is judged by another instance.
//
// MUTATION: in RunRolePlugin (role.go), serve one package-level roleRun in
// place of newRoleRun(logger()): the commit of the second run then replaces
// edge's role in the first, and the provisional OPEN of the first is refused.
func TestRoleRunsTwiceInOneProcess(t *testing.T) {
	for _, transport := range pluginengine.Transports() {
		t.Run(transport.String(), func(t *testing.T) {
			first := startRoleCopy(t, transport, "first")
			second := startRoleCopy(t, transport, "second")

			// RFC 9234 Section 4.1, Table 1: Provider is 0, Customer 3, Peer 4.
			require.Equal(t, "00", first.commit(roleProvider))
			require.Equal(t, "03", second.commit(roleCustomer))

			// One OPEN, from a Customer, judged by each run's own role.
			require.True(t, first.open(3, true).Accept, "Provider and Customer correspond")
			refused := second.open(3, true)
			require.False(t, refused.Accept, "Customer and Customer do not correspond")
			require.Equal(t, []uint8{2, 11}, []uint8{refused.NotifyCode, refused.NotifySubcode})

			// Each run learns another role for the one peer.
			require.True(t, first.open(3, false).Accept)
			require.True(t, second.open(0, false).Accept)

			requireFirst := func(when string) {
				t.Helper()
				require.Equal(t, sdk.FilterWithdraw, first.markedRoute().Action, "%s: OTC from a Customer is a leak", when)
				require.Equal(t, sdk.FilterAccept, first.pathThroughEdge(), "%s: edge is no upstream here", when)
				require.Equal(t, []string{codeDoctorBGPRoleRoutesDropped}, first.findings(), when)
			}
			requireSecond := func(when, role string, path rpc.FilterAction) {
				t.Helper()
				marked := second.markedRoute()
				require.Equal(t, sdk.FilterModify, marked.Action, "%s: OTC from a Provider is no leak", when)
				require.Equal(t, role, srcRole(t, marked), when)
				require.Equal(t, path, second.pathThroughEdge(), when)
				require.Empty(t, second.findings(), "%s: the drop is of the other run", when)
			}
			requireFirst("both run")
			requireSecond("both run", roleCustomer, sdk.FilterReject)

			// A commit reaches the run it was sent to, and no other.
			require.Equal(t, "04", second.commit(rolePeer))
			requireSecond("after its commit", rolePeer, sdk.FilterAccept)
			requireFirst("after the commit of the other run")

			// A report leaves on the connection of the run that made it.
			first.deliverUnreadableEvent()
			require.Eventually(t, func() bool { return first.reports() == 1 }, twiceExitWait, time.Millisecond)
			require.Zero(t, second.reports(), "the report is of the first run")

			second.end()
			requireFirst("after the other run ended")
			require.True(t, first.open(3, true).Accept)
			first.deliverUnreadableEvent()
			require.Eventually(t, func() bool { return first.reports() == 2 }, twiceExitWait, time.Millisecond)
		})
	}
}

// processValues is every package variable the plugin may have, with the reason
// two runs can use one. A value a run writes belongs in roleRun (run.go).
var processValues = map[string]string{
	"loggerPtr":                   "the logger the host hands over before a run starts, which the run then keeps",
	"roleMetricsPtr":              "the counters of the process: the registry takes a metric name once",
	"otcEgressMeta":               "a pool of emptied maps, which holds nothing of a route",
	"otcReaders":                  "the readers of the route fields, resolved at init",
	"fieldSrcRole":                "a route field, registered at init",
	"fieldSrcPeerRole":            "a route field, registered at init",
	"fieldOTC":                    "a route field, registered at init",
	"doctorDiagnosticCodes":       "a constant table",
	"dropIsIngress":               "a constant table",
	"dropReasonLabels":            "a constant table",
	"exportDefaults":              "a constant table",
	"peerRoleComplement":          "a constant table",
	"roleNames":                   "a constant table",
	"roleValues":                  "a constant table",
	"upstreamExportRoles":         "a constant table",
	"upstreamImportRoles":         "a constant table",
	"validExportTokens":           "a constant table",
	"validRolePairs":              "a constant table",
	"verifyLogger":                "the logger of the config check, which runs with no plugin started",
	"errEmptyRoleCapability":      "an error value",
	"errNoSuchRoleFilter":         "an error value",
	"errRoleInvalidBGPConfigJSON": "an error value",
	"errUpstreamPathUnread":       "an error value",
}

// TestTwoRunsOfRoleShareNoState fills one run's state and reads another run,
// then reads the source of the package for a variable two runs could share.
//
// VALIDATES: a run holds its configuration, learned roles, refusals, drops,
// warning latches and upstream set itself.
// PREVENTS: a package variable added later that two copies of the plugin would
// overwrite in turn.
//
// MUTATION: move one field of roleRun (run.go), filterRemoteRoles for example,
// back to a package variable: the source check names it, and the second run
// answers the first one's learned role.
func TestTwoRunsOfRoleShareNoState(t *testing.T) {
	filled, empty := newRoleRun(slogutil.DiscardLogger()), newRoleRun(slogutil.DiscardLogger())
	filled.publishRoleConfig(roleConfig{
		peers:    map[string]*peerRoleConfig{"192.0.2.2": {role: roleProvider}},
		nameToIP: map[string]string{"edge": "192.0.2.2"},
		peerKeys: map[string]struct{}{"edge": {}, "192.0.2.2": {}},
		upstream: upstreamSet{65002},
	})
	filled.pruneLearnedRoles()
	filled.recordLearnedRole("edge", "", roleCustomer, 1)
	filled.recordRoleMismatch("edge", "", roleProvider, roleProvider, "role mismatch", 1)
	filled.recordDrop(dropLeak, netip.MustParseAddr("192.0.2.2"), roleCustomer)

	config, learned := filled.getFilterConfig("192.0.2.2", "edge", "")
	require.NotNil(t, config, "control: the first run holds the configuration")
	require.Equal(t, roleCustomer, learned, "control: the first run holds the learned role")
	require.Len(t, filled.runtimeDoctorCheck(), 2, "control: the first run reports the refusal and the drop")

	config, learned = empty.getFilterConfig("192.0.2.2", "edge", "")
	assert.Nil(t, config)
	assert.Empty(t, learned)
	assert.False(t, empty.remoteRoleRecorded("192.0.2.2", "edge"))
	assert.Equal(t, roleConfig{}, empty.installedRoleConfig())
	assert.Empty(t, empty.prunedPeerKeys)
	assert.Empty(t, empty.runtimeDoctorCheck())
	assert.False(t, empty.dropWarned[dropLeak].Load(), "the second run still warns of its first drop")

	declared := packageVariables(t)
	for _, name := range declared {
		assert.Contains(t, processValues, name, "a package variable two runs would share: move it into roleRun (run.go)")
	}
	assert.Len(t, declared, len(processValues), "processValues names a variable the package no longer has")
}

// TestOTCAttrHandlerReportsWithNoRun drives the one entry of the registration
// the engine calls with no run: the handler that writes the OTC Attribute.
//
// VALIDATES: a refused suppression reaches the daemon's report bus while no run
// of the plugin exists in the process.
// PREVENTS: the handler needing a run, and so a package variable that holds
// one, or a refusal nobody can see when the plugin runs forked.
//
// MUTATION: remove the report.RaiseErrorFixOnce call of otcAttrModHandler
// (otc.go): the bus holds no error.
func TestOTCAttrHandlerReportsWithNoRun(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	source := buildOTCAttr(65001)
	kept, ok := planOTCBytes(source[:], []filterapi.AttrOp{{Code: otcAttrCode, Action: filterapi.AttrModSuppress}})
	require.True(t, ok)
	require.Equal(t, source[:], kept)

	raised := report.Errors(0)
	require.Len(t, raised, 1)
	require.Equal(t, rolePluginName, raised[0].Source)
	require.Equal(t, diagnostic.CodeDoctorInternalDefect, raised[0].Code)
	require.Equal(t, "otc/suppress", raised[0].Subject)
	require.Equal(t, fixShowErrors, raised[0].Fix)

	// The filter runs for each route, so a second refusal inside the minute
	// MUST NOT add an event. MUTATION: raise with report.RaiseErrorFix in
	// otcAttrModHandler: the bus holds two.
	_, ok = planOTCBytes(source[:], []filterapi.AttrOp{{Code: otcAttrCode, Action: filterapi.AttrModSuppress}})
	require.True(t, ok)
	require.Len(t, report.Errors(0), 1)
}

// packageVariables is the name of every package variable in the Go files of
// this package, tests apart.
func packageVariables(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	require.NoError(t, err)
	var names []string
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		if strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), entry.Name(), nil, parser.SkipObjectResolution)
		require.NoError(t, err)
		for _, declaration := range file.Decls {
			group, isGroup := declaration.(*ast.GenDecl)
			if !isGroup {
				continue
			}
			if group.Tok != token.VAR {
				continue
			}
			for _, spec := range group.Specs {
				values, isValues := spec.(*ast.ValueSpec)
				require.True(t, isValues, "a var declaration holds value specs")
				for _, name := range values.Names {
					names = append(names, name.Name)
				}
			}
		}
	}
	return names
}
