// Design: docs/architecture/firewall/backend-command-dispatch.md -- show vpp trace start
// Related: cmd_show.go -- parseTraceStart, handleVPPTraceStart

package ifacevpp

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"

	_ "github.com/ze-software/ze/internal/plugins/iface/vpp/yang" // The model the dispatcher judges the lines against.
)

// armedTrace is one capture the handler asked VPP for.
type armedTrace struct {
	node  string
	count int
}

// traceDispatcher answers a dispatcher loaded the way the daemon loads its
// builtins, and the captures its show vpp trace start arms.
func traceDispatcher(t *testing.T) (*plugindispatch.Dispatcher, *[]armedTrace) {
	t.Helper()
	armed := new([]armedTrace)
	saved := traceStart
	traceStart = func(node string, count int) (string, error) {
		*armed = append(*armed, armedTrace{node, count})
		return "", nil
	}
	t.Cleanup(func() { traceStart = saved })
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load the embedded YANG modules")
	d := plugindispatch.NewDispatcher()
	require.NoError(t, plugindispatch.LoadBuiltins(d, yang.WireMethodToPath(loader),
		yang.PathToDescription(loader), yang.PathToHelp(loader), yang.PathToArgDefs(loader), yang.BuildCommandTree(loader)))
	return d, armed
}

// TestTraceStartArmsTheTypedCapture dispatches show vpp trace start and reads
// the capture VPP is asked for.
//
// VALIDATES: node and packets reach VPP in either order, with dpdk-input and
// 100 when absent.
// PREVENTS: the dispatcher refusing the two keywords the handler reads.
func TestTraceStartArmsTheTypedCapture(t *testing.T) {
	d, armed := traceDispatcher(t)
	for _, tc := range []struct {
		words string
		want  armedTrace
	}{
		{"", armedTrace{"dpdk-input", 100}},
		{" node ip4-input", armedTrace{"ip4-input", 100}},
		{" packets 1", armedTrace{"dpdk-input", 1}},
		{" node ip4-input packets 50", armedTrace{"ip4-input", 50}},
		{" packets 10000 node ip4-input", armedTrace{"ip4-input", 10000}},
	} {
		*armed = nil
		resp, err := d.Dispatch(&plugindispatch.CommandContext{}, "show vpp trace start"+tc.words)
		require.NoError(t, err, "words %q", tc.words)
		require.Equal(t, plugin.StatusDone, resp.Status, "words %q: %s", tc.words, resp.Error)
		assert.Equal(t, []armedTrace{tc.want}, *armed, "words %q", tc.words)
	}
}

// TestTraceStartRefusesABadCapture dispatches values VPP must not be asked for.
//
// VALIDATES: a packets value outside 1 to 10000, a bad node name, a keyword
// with no value and a bare word are refused, and nothing is captured.
// PREVENTS: a bad value silently capturing 100 packets, or 10000.
func TestTraceStartRefusesABadCapture(t *testing.T) {
	d, armed := traceDispatcher(t)
	for _, words := range []string{
		"packets 0", "packets abc", "packets 10001", "packets", "node", "node a.b", "ip4-input", "50",
	} {
		resp, err := d.Dispatch(&plugindispatch.CommandContext{}, "show vpp trace start "+words)
		if err == nil {
			require.NotNil(t, resp, "words %q", words)
			assert.Equal(t, plugin.StatusError, resp.Status, "words %q were accepted", words)
		}
	}
	assert.Empty(t, *armed, "a refused line started a capture")
}
