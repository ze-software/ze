package cmd

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
)

// These cover the `show interface` family, moved here with the handlers from
// internal/component/cmd/show. Most skip when no iface backend is loaded (the
// unit-test default), exercising the read paths when one is.
//
// The dispatch half of the contract -- that the daemon hands each handler the
// tokens the operator typed -- is NOT provable here: these call the handlers
// directly, so they pass whatever args the test chooses. It is proven end to end
// by test/plugin/interface-type-show.ci and test/plugin/interface-errors-show.ci
// (ai/rules/evidence.md, "drive the guard from the entry point").

// skipWithoutBackend skips when the response is the no-backend refusal.
func skipWithoutBackend(t *testing.T, resp *plugin.Response) {
	t.Helper()
	if resp.Status == plugin.StatusError && strings.Contains(resp.Error, iface.ErrNoBackendLoaded.Error()) {
		t.Skip("iface backend not available in test environment")
	}
}

func TestHandleShowInterface(t *testing.T) {
	resp, err := handleShowInterface(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)
	skipWithoutBackend(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "show interface response should be a named envelope map, got %T", resp.Data)
	_, hasInterfaces := data[fieldInterfaces]
	assert.True(t, hasInterfaces, "response should carry the interfaces key")
}

// TestHandleShowInterfaceRejectsStrayToken pins the bare handler's contract: it
// owns the no-argument form only (narrowed through `| limit` and shaped through
// view pipes). A leftover token is a typo or retired form and must be refused
// with pipe guidance rather than silently listing every interface.
func TestHandleShowInterfaceRejectsStrayToken(t *testing.T) {
	for _, arg := range []string{"lo", "brief", "errors", "counters", "type", "rate", "name"} {
		resp, err := handleShowInterface(nil, commandtest.Args(arg))
		require.NoError(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusError, resp.Status, "stray token %q must not be served", arg)
		assert.Contains(t, resp.Error, "| limit name")
	}
}

// TestHandleShowInterfaceBrief verifies `show interface | summary` returns the
// compact shape, not the full InterfaceInfo list.
//
// VALIDATES: show interface | summary reaches formatShowInterfaceSummary.
// PREVENTS: summary falling back to the full-detail listing.
func TestHandleShowInterfaceBrief(t *testing.T) {
	resp, err := handleShowInterface(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpSummary},
	}))
	require.NoError(t, err)
	require.NotNil(t, resp)
	skipWithoutBackend(t, resp)
	require.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "summary response should be a map, got %T", resp.Data)
	require.Contains(t, data, "interfaces")
	require.Contains(t, data, "count")

	rows, ok := data["interfaces"].([]map[string]any)
	require.True(t, ok, "interfaces should be rows, got %T", data["interfaces"])
	for _, row := range rows {
		// The summary row carries name/state/mtu (+ optional address) and nothing
		// else. A full InterfaceInfo would bring index, type and stats with it.
		assert.Contains(t, row, "name")
		assert.NotContains(t, row, "stats", "summary must not carry full detail")
		assert.NotContains(t, row, "index", "summary must not carry full detail")
	}
}

// TestHandleShowInterfaceTypeNeedsAType checks the fail-closed half: with no
// type value after `| limit type` (or retired positional `show interface type`),
// the command is refused rather than answering with the unfiltered list.
func TestHandleShowInterfaceTypeNeedsAType(t *testing.T) {
	line, err := command.ReadDispatchLine("show interface | limit type")
	require.NoError(t, err)
	require.Error(t, line.ResidualRefusal())
	assert.Contains(t, line.ResidualRefusal().Error(), "limit")

	resp, err := handleShowInterface(nil, commandtest.Args("type"))
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "| limit type")
}

// TestHandleShowInterfaceTypeRejectsUnknown checks that an unmatched `| limit type`
// is refused and that the refusal derives the valid list from the running set
// (ai/rules/evidence.md, derive never hardcode).
func TestHandleShowInterfaceTypeRejectsUnknown(t *testing.T) {
	all, err := handleShowInterface(nil, commandtest.Args())
	require.NoError(t, err)
	skipWithoutBackend(t, all)

	args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyType, "zz-not-an-interface-type"}},
	})
	resp, err := handleShowInterface(nil, args)
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "unknown interface type")
	assert.True(t,
		strings.Contains(resp.Error, "valid types:") ||
			strings.Contains(resp.Error, "no interfaces have a classified type"),
		"refusal must say what is valid, got %q", resp.Error)
}

type classKStubBackend struct {
	iface.Backend
	ifs []iface.InterfaceInfo
}

func (b *classKStubBackend) ListInterfaces() ([]iface.InterfaceInfo, error) {
	return append([]iface.InterfaceInfo(nil), b.ifs...), nil
}

func (b *classKStubBackend) GetInterface(name string) (*iface.InterfaceInfo, error) {
	for i := range b.ifs {
		if b.ifs[i].Name == name {
			info := b.ifs[i]
			return &info, nil
		}
	}
	return nil, errors.New("interface not found: " + name)
}

func (b *classKStubBackend) Close() error { return nil }

var (
	classKBackendOnce sync.Once
	classKBackendStub *classKStubBackend
)

func installClassKStubBackend(t *testing.T, ifs []iface.InterfaceInfo) {
	t.Helper()
	const name = "class-k-limit-test"
	classKBackendStub = &classKStubBackend{ifs: ifs}
	classKBackendOnce.Do(func() {
		if err := iface.RegisterBackend(name, func() (iface.Backend, error) {
			return classKBackendStub, nil
		}); err != nil {
			panic("BUG: register test backend: " + err.Error())
		}
	})
	prev := iface.ActiveBackendName()
	require.NoError(t, iface.LoadBackend(name))
	t.Cleanup(func() {
		if prev == "" {
			assert.NoError(t, iface.CloseBackend())
			return
		}
		assert.NoError(t, iface.LoadBackend(prev))
	})
}

// TestClassKDisplayCommandsLimitByKey proves `show interface` and `show interface rate`
// register keyed `| limit` filters (and view/expansion pipes on `show interface` only),
// isolate sibling subcommands from longest-prefix inheritance via child boundaries,
// answer all items bare in a named envelope, narrow server-side by `name` and `type`,
// and refuse unknown keys and retired forms.
//
// VALIDATES: Class K nodes #19, #20, #21 (`show interface`, `show interface rate`).
// PREVENTS: `extensive` or `type` leaking onto `show interface rate` or sibling commands.
func TestClassKDisplayCommandsLimitByKey(t *testing.T) {
	// 1. Pipe-filter declarations and inheritance isolation.
	showFilters := command.PipeFiltersForCommand(cmdShowInterface)
	require.Len(t, showFilters, 7)
	assert.Equal(t, pipeOpCounters, showFilters[0].Name)
	assert.Equal(t, command.ArgNone, showFilters[0].Argument)
	assert.Equal(t, pipeOpErrors, showFilters[1].Name)
	assert.Equal(t, command.ArgNone, showFilters[1].Argument)
	assert.Equal(t, pipeOpExtensive, showFilters[2].Name)
	assert.Equal(t, command.ArgNone, showFilters[2].Argument)
	assert.Equal(t, pipeOpLimit, showFilters[3].Name)
	assert.Equal(t, command.ArgText, showFilters[3].Argument)
	assert.Equal(t, []string{fieldName, limitKeyType}, showFilters[3].Keys)
	assert.Equal(t, pipeOpRecursive, showFilters[4].Name)
	assert.Equal(t, command.ArgNone, showFilters[4].Argument)
	assert.Equal(t, pipeOpStatus, showFilters[5].Name)
	assert.Equal(t, command.ArgNone, showFilters[5].Argument)
	assert.Equal(t, pipeOpSummary, showFilters[6].Name)
	assert.Equal(t, command.ArgNone, showFilters[6].Argument)

	rateFilters := command.PipeFiltersForCommand(cmdShowInterfaceRate)
	require.Len(t, rateFilters, 1)
	assert.Equal(t, pipeOpLimit, rateFilters[0].Name)
	assert.Equal(t, command.ArgText, rateFilters[0].Argument)
	assert.Equal(t, []string{fieldName}, rateFilters[0].Keys)

	for _, sibling := range []string{
		cmdShowInterfaceScan,
		cmdShowInterfacePPPoEClient,
		cmdShowInterfaceDelegatedPrefix,
	} {
		assert.Empty(t, command.PipeFiltersForCommand(sibling), "sibling %q must not inherit limit/extensive", sibling)
	}

	// 2. Partitioning accepts valid pipes and refuses leaked/unknown ones.
	line, err := command.ReadDispatchLine("show interface | limit name eth0 | extensive")
	require.NoError(t, err)
	require.Len(t, line.DeclaredOperations(), 2)
	assert.Equal(t, pipeOpLimit, line.DeclaredOperations()[0].Name)
	assert.True(t, slices.Equal(line.DeclaredOperations()[0].Args, []string{fieldName, "eth0"}))
	assert.Equal(t, pipeOpExtensive, line.DeclaredOperations()[1].Name)

	badKeyLine, err := command.ReadDispatchLine("show interface | limit bogus eth0")
	require.NoError(t, err)
	require.Error(t, badKeyLine.ResidualRefusal())
	badExtLine, err := command.ReadDispatchLine("show interface rate | extensive")
	require.NoError(t, err)
	require.Error(t, badExtLine.ResidualRefusal())
	badTypeLine, err := command.ReadDispatchLine("show interface rate | limit type bridge")
	require.NoError(t, err)
	require.Error(t, badTypeLine.ResidualRefusal())

	// 3. Handler behavior for bare, limit name, limit type, extensive, and counters.
	installClassKStubBackend(t, []iface.InterfaceInfo{
		{Name: "eth0", Index: 1, Type: "ethernet", State: "up", MTU: 1500, Stats: &iface.InterfaceStats{RxPackets: 10, TxPackets: 20}},
		{Name: "br0", Index: 2, Type: "bridge", State: "up", MTU: 1500},
	})

	bareResp, err := handleShowInterface(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, bareResp.Status)
	bareMap, ok := bareResp.Data.(plugin.Map)
	require.True(t, ok)
	all, ok := bareMap[fieldInterfaces].([]iface.InterfaceInfo)
	require.True(t, ok)
	require.Len(t, all, 2)
	assert.Nil(t, all[0].Stats, "bare show interface must omit nested stats")

	nameExtResp, err := handleShowInterface(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{fieldName, "eth0"}},
		{Name: pipeOpExtensive},
	}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, nameExtResp.Status)
	nameExtMap, ok := nameExtResp.Data.(plugin.Map)
	require.True(t, ok)
	oneList, ok := nameExtMap[fieldInterfaces].([]iface.InterfaceInfo)
	require.True(t, ok)
	require.Len(t, oneList, 1)
	assert.Equal(t, "eth0", oneList[0].Name)
	require.NotNil(t, oneList[0].Stats, "| extensive must include stats")

	typeResp, err := handleShowInterface(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyType, "bridge"}},
	}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, typeResp.Status)
	typeMap, ok := typeResp.Data.(plugin.Map)
	require.True(t, ok)
	bridges, ok := typeMap[fieldInterfaces].([]iface.InterfaceInfo)
	require.True(t, ok)
	require.Len(t, bridges, 1)
	assert.Equal(t, "br0", bridges[0].Name)

	countersAllResp, err := handleShowInterface(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpCounters},
	}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, countersAllResp.Status)
	countersAllMap, ok := countersAllResp.Data.(plugin.Map)
	require.True(t, ok)
	counterRows, ok := countersAllMap[fieldInterfaces].([]map[string]any)
	require.True(t, ok)
	assert.Len(t, counterRows, 2)

	countersOneResp, err := handleShowInterface(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{fieldName, "eth0"}},
		{Name: pipeOpCounters},
	}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, countersOneResp.Status)
	countersOneMap, ok := countersOneResp.Data.(plugin.Map)
	require.True(t, ok)
	counterOneRows, ok := countersOneMap[fieldInterfaces].([]map[string]any)
	require.True(t, ok)
	require.Len(t, counterOneRows, 1)
	assert.Equal(t, "eth0", counterOneRows[0][fieldName])

	retiredCountersResp, err := handleShowInterface(nil, commandtest.Args("counters"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, retiredCountersResp.Status)
	assert.Contains(t, retiredCountersResp.Error, "| counters")
}

// TestHandleShowInterfaceErrorsShape checks `show interface | errors` returns
// the wrapper the table renderer unwraps, and that every row carries all four
// counters.
func TestHandleShowInterfaceErrorsShape(t *testing.T) {
	resp, err := handleShowInterface(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpErrors},
	}))
	require.NoError(t, err)
	require.NotNil(t, resp)
	skipWithoutBackend(t, resp)
	require.Equal(t, "done", resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "errors response should be a map, got %T", resp.Data)
	rows, ok := data["interfaces"].([]map[string]any)
	require.True(t, ok, "interfaces should be rows, got %T", data["interfaces"])
	for _, row := range rows {
		for _, key := range []string{"name", "rx-errors", "rx-dropped", "tx-errors", "tx-dropped"} {
			assert.Contains(t, row, key)
		}
	}
}

// TestHandleShowInterfaceRateNamedFormUsesTheName drives the handler the
// dispatcher registers for `ze-iface:show-interface-rate` with `| limit name`,
// which nothing exercised before: test/plugin/interface-rate-show.ci and
// test/plugin/iface-rate-json.ci both send the bare `show interface rate`.
//
// VALIDATES: `show interface rate | limit name <name>` reaches iface.GetRate
// with the name the operator typed, and an unknown name is refused with a
// message naming it rather than crashing or answering with the whole list;
// retired positional `show interface rate <name>` is refused pointing to
// `| limit name`.
// PREVENTS: the named form losing its argument. The bare form answers
// "rate tracker not running" (or the full list once a tracker is up), so an
// argument dropped anywhere between the wire method and handleShowInterfaceRate
// changes this exact string -- which is why the assertion is on the string and
// not merely on the error status.
func TestHandleShowInterfaceRateNamedFormUsesTheName(t *testing.T) {
	const name = "zz-not-an-interface0"

	// The rates live in the iface plugin's process (interface_rate.go), so the
	// lookup is the plugin's: the stand-in refuses the name exactly as the
	// plugin's rateAnswer does, and only when the name arrived intact.
	standInPlugin(t, func(_ string, args []string) *plugin.Response {
		if len(args) == 1 && args[0] == name {
			return &plugin.Response{Status: plugin.StatusError, Error: "interface not found: " + name}
		}
		return &plugin.Response{Status: plugin.StatusError, Error: "rate tracker not running"}
	})

	resp, err := handleShowInterfaceRateCmd(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{fieldName, name}},
	}))
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Equal(t, plugin.StatusError, resp.Status)
	assert.Equal(t, "interface not found: "+name, resp.Error)
	assert.Nil(t, resp.Data, "a refused lookup must carry no rate payload")

	strayResp, err := handleShowInterfaceRateCmd(nil, commandtest.Args(name))
	require.NoError(t, err)
	require.NotNil(t, strayResp)
	require.Equal(t, plugin.StatusError, strayResp.Status)
	assert.Contains(t, strayResp.Error, "| limit name")
}
