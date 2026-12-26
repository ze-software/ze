package cmd

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestShowNeighbor_RegisteredWireMethods verifies the object-rooted
// `ze-iface:show-neighbor` and `ze-iface:show-arp` RPCs are installed and the pre-reorg
// `ze-show:ip-arp` / `ze-show:neighbors` methods are gone.
func TestShowNeighbor_RegisteredWireMethods(t *testing.T) {
	want := map[string]bool{"ze-iface:show-neighbor": false, "ze-iface:show-arp": false}
	for _, r := range plugindispatch.AllBuiltinRPCs() {
		switch r.WireMethod {
		case "ze-iface:show-neighbor", "ze-iface:show-arp":
			require.NotNil(t, r.Handler, "%s handler must not be nil", r.WireMethod)
			want[r.WireMethod] = true
		case "ze-show:ip-arp", "ze-show:neighbors":
			t.Errorf("retired wire method %q is still registered after the object-rooting reorg", r.WireMethod)
		}
	}
	for wm, seen := range want {
		require.True(t, seen, "%s not registered via pluginserver.RegisterRPCs", wm)
	}
}

// An unknown family in `| limit family` and a word typed after the command
// are judged by the dispatcher before the handler runs, by the neighbor-family
// kind and the default selector (tail_judgment_test.go); the kind is
// case-sensitive, as the handler was.

// TestHandleShowNeighbor_TooManyArgsRejects verifies repeated `| limit family`
// filters are refused rather than silently ignored.
func TestHandleShowNeighbor_TooManyArgsRejects(t *testing.T) {
	multiResp, err := handleShowNeighbor(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyFamily, "ipv4"}},
		{Name: pipeOpLimit, Args: []string{limitKeyFamily, "ipv6"}},
	}))
	require.NoError(t, err)
	require.NotNil(t, multiResp)
	assert.Equal(t, plugin.StatusError, multiResp.Status)
	assert.Contains(t, multiResp.Error, "multiple limit family")
}

// TestHandleShowNeighbor_UnreadableFamilyIsOperatorError verifies a family
// the dispatcher's kind check passed but iface.ParseNeighborFamily refuses
// (a Ze defect) still reaches the operator with a why and a working fix.
//
// VALIDATES: the error is an *opererr.Error naming the value, and its fix is
// the unfiltered `show neighbor`, which never reaches the family parser.
// PREVENTS: a plain error that names an internal function and no fix.
func TestHandleShowNeighbor_UnreadableFamilyIsOperatorError(t *testing.T) {
	resp, err := handleShowNeighbor(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyFamily, "ipv9"}},
	}))
	require.Nil(t, resp)
	require.Error(t, err)
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal, "the refusal is an operator error")
	require.Contains(t, refusal.Problem(), `"ipv9"`)
	require.Contains(t, refusal.Why(), "Ze defect")
	require.Equal(t, cmdShowNeighbor, refusal.Fix())
}

// TestHandleShowNeighbor_DispatchShape verifies the handler dispatches to the
// backend and wraps the result under the `neighbors` key.
func TestHandleShowNeighbor_DispatchShape(t *testing.T) {
	resp, err := handleShowNeighbor(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)

	if resp.Status == plugin.StatusError {
		assert.True(t,
			strings.Contains(resp.Error, "no backend") ||
				strings.Contains(resp.Error, "ListNeighbors") ||
				strings.Contains(resp.Error, "neigh"),
			"error should name the missing capability: %q", resp.Error,
		)
		return
	}

	assert.Equal(t, plugin.StatusDone, resp.Status)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "Data should be map[string]any, got %T", resp.Data)
	_, hasNeighbors := data["neighbors"]
	assert.True(t, hasNeighbors, "response should carry the neighbors key")
}

// TestHandleShowArp_RejectsArgs verifies the IPv4 alias takes no argument and
// points the operator at `show neighbor` for family selection.
func TestHandleShowArp_RejectsArgs(t *testing.T) {
	resp, err := handleShowArp(nil, commandtest.Args("ipv6"))
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "unexpected argument")
	assert.Contains(t, resp.Error, "neighbor")
}

// TestHandleShowArp_DispatchShape verifies `show arp` dispatches to the backend
// (forcing the IPv4 family) and wraps the result under the `neighbors` key.
func TestHandleShowArp_DispatchShape(t *testing.T) {
	resp, err := handleShowArp(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)

	if resp.Status == plugin.StatusError {
		assert.True(t,
			strings.Contains(resp.Error, "no backend") ||
				strings.Contains(resp.Error, "ListNeighbors") ||
				strings.Contains(resp.Error, "neigh"),
			"error should name the missing capability: %q", resp.Error,
		)
		return
	}

	assert.Equal(t, plugin.StatusDone, resp.Status)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "Data should be map[string]any, got %T", resp.Data)
	_, hasNeighbors := data["neighbors"]
	assert.True(t, hasNeighbors, "response should carry the neighbors key")
}
